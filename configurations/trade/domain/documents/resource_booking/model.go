// Package resource_booking manages simultaneous bookings of one or more
// resources over time intervals, enforcing shifts, exceptions, qualifications
// and capacity under pessimistic resource locking.
package resource_booking

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Status represents the booking lifecycle stage.
type Status string

const (
	StatusDraft      Status = "draft"
	StatusConfirmed  Status = "confirmed"
	StatusInProgress Status = "in_progress"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
	StatusNoShow     Status = "no_show"
)

var StatusValues = []entity.StatusValue{
	{Value: string(StatusDraft), Label: "Черновик"},
	{Value: string(StatusConfirmed), Label: "Подтверждена"},
	{Value: string(StatusInProgress), Label: "В работе"},
	{Value: string(StatusCompleted), Label: "Завершена"},
	{Value: string(StatusCancelled), Label: "Отменена"},
	{Value: string(StatusNoShow), Label: "Неявка"},
}

var Definition = entity.Definition{
	Key: "resource_booking", Name: "ResourceBooking", Route: "resource-booking", Table: "doc_resource_bookings",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "БР"},
	RLSDimensions: map[string]string{"organization": "organization_id"},
	Parts:         []entity.Part{{Key: "allocations", Field: "allocations"}},
	Statuses: entity.StatusModel{
		Column: "status", Initial: string(StatusDraft), Values: StatusValues,
		Transitions: []entity.StatusTransition{
			{From: []string{"draft"}, To: "confirmed"},
			{From: []string{"draft", "confirmed", "in_progress"}, To: "cancelled"},
			{From: []string{"confirmed"}, To: "draft"},
			{From: []string{"confirmed"}, To: "in_progress"},
			{From: []string{"confirmed", "in_progress"}, To: "completed"},
			{From: []string{"confirmed"}, To: "no_show"},
			{From: []string{"completed", "cancelled", "no_show"}, To: "confirmed", Permission: "reopen", Label: "Возобновление бронирования"},
		},
	},
}

type ResourceBooking struct {
	entity.Document
	OrganizationID *id.ID           `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	Status         Status           `db:"status" json:"status" meta:"label:Статус,default:draft"`
	Subject        string           `db:"subject" json:"subject" meta:"label:Назначение брони" binding:"omitempty,max=250"`
	CustomerID     *id.ID           `db:"customer_id" json:"customerId,omitempty" meta:"label:Контрагент,ref:counterparty"`
	WorkOrderID    *id.ID           `db:"work_order_id" json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order,option:work_orders"`
	StartsAt       time.Time        `db:"starts_at" json:"startsAt" meta:"label:Начало,readOnly:true"`
	EndsAt         time.Time        `db:"ends_at" json:"endsAt" meta:"label:Окончание,readOnly:true"`
	TimeZone       string           `db:"time_zone" json:"timeZone" meta:"label:Часовой пояс (IANA)" binding:"omitempty,max=64"`
	CancelReason   string           `db:"cancel_reason" json:"cancelReason" meta:"label:Причина отмены" binding:"omitempty,max=300"`
	Allocations    []AllocationLine `db:"-" json:"allocations" meta:"label:Ресурсы и интервалы"`
}

// AllocationLine reserves Units of ResourceID for [StartsAt, EndsAt).
type AllocationLine struct {
	LineID          id.ID     `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo          int       `db:"line_no" json:"lineNo" meta:"label:№"`
	ResourceID      id.ID     `db:"resource_id" json:"resourceId" meta:"label:Ресурс,ref:resource" binding:"required"`
	QualificationID *id.ID    `db:"qualification_id" json:"qualificationId,omitempty" meta:"label:Требуемая квалификация,ref:qualification"`
	StartsAt        time.Time `db:"starts_at" json:"startsAt" meta:"label:Начало" binding:"required"`
	EndsAt          time.Time `db:"ends_at" json:"endsAt" meta:"label:Окончание" binding:"required"`
	Units           int       `db:"units" json:"units" meta:"label:Слотов,default:1"`
	Note            string    `db:"note" json:"note" meta:"label:Комментарий" binding:"omitempty,max=300"`
}

func (ResourceBooking) EntityDefinition() entity.Definition { return Definition }
func (*ResourceBooking) GetDocumentType() string            { return Definition.Name }
func (b *ResourceBooking) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(b.OrganizationID)
}
func (b *ResourceBooking) SetOrganizationID(org id.ID) { b.OrganizationID = &org }
func (b *ResourceBooking) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: b.OrganizationID}
}

// Occupies reports whether a posted booking in this status holds resource capacity.
func (b *ResourceBooking) Occupies() bool {
	return b.Status == StatusConfirmed || b.Status == StatusInProgress || b.Status == StatusCompleted
}

// SyncBounds derives header StartsAt/EndsAt from allocations.
func (b *ResourceBooking) SyncBounds() {
	if len(b.Allocations) == 0 {
		return
	}
	minStart := b.Allocations[0].StartsAt
	maxEnd := b.Allocations[0].EndsAt
	for _, a := range b.Allocations[1:] {
		if a.StartsAt.Before(minStart) {
			minStart = a.StartsAt
		}
		if a.EndsAt.After(maxEnd) {
			maxEnd = a.EndsAt
		}
	}
	b.StartsAt = minStart
	b.EndsAt = maxEnd
}

func (b *ResourceBooking) Validate(ctx context.Context) error {
	if err := b.Document.Validate(ctx); err != nil {
		return err
	}
	b.Subject = strings.TrimSpace(b.Subject)
	b.TimeZone = strings.TrimSpace(b.TimeZone)
	b.CancelReason = strings.TrimSpace(b.CancelReason)
	if b.Status == "" {
		b.Status = StatusDraft
	}
	if b.TimeZone != "" {
		if _, err := time.LoadLocation(b.TimeZone); err != nil {
			return apperror.NewValidation("Укажите корректный часовой пояс IANA (например, Europe/Moscow или UTC)").WithDetail("field", "timeZone")
		}
	}
	if len(b.Allocations) == 0 {
		return apperror.NewValidation("Добавьте хотя бы один ресурс и интервал бронирования").WithDetail("field", "allocations")
	}
	for i := range b.Allocations {
		a := &b.Allocations[i]
		a.Note = strings.TrimSpace(a.Note)
		if a.Units == 0 {
			a.Units = 1
		}
		if a.Units < 1 {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество слотов должно быть не меньше 1", i+1)).WithDetail("field", fmt.Sprintf("allocations[%d].units", i))
		}
		if id.IsNil(a.ResourceID) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: выберите ресурс", i+1)).WithDetail("field", fmt.Sprintf("allocations[%d].resourceId", i))
		}
		if a.StartsAt.IsZero() || a.EndsAt.IsZero() || !a.EndsAt.After(a.StartsAt) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: окончание интервала должно быть позже начала", i+1)).WithDetail("field", fmt.Sprintf("allocations[%d].endsAt", i))
		}
	}
	b.SyncBounds()
	return nil
}

func (b *ResourceBooking) CanPost(ctx context.Context) error {
	if err := b.Document.CanPost(ctx); err != nil {
		return err
	}
	return b.Validate(ctx)
}

func (b *ResourceBooking) CanUnpost(context.Context) error { return nil }

// Closed reports whether the booking has reached a final status: it no
// longer moves and may be booked anew.
func (b *ResourceBooking) Closed() bool {
	return b.Status == StatusCompleted || b.Status == StatusCancelled || b.Status == StatusNoShow
}

// Change moves a booking. Allocations replace every line; otherwise LineID
// (or the only line) moves to TargetResourceID and the new interval, and
// without a line or a target the interval applies to every line.
type Change struct {
	Allocations      []AllocationLine
	LineID           *id.ID
	TargetResourceID *id.ID
	StartsAt         *time.Time
	EndsAt           *time.Time
	Units            int
	Note             string
}

// Reschedule applies c to the lines of an open booking. The resources,
// shifts and capacity are checked when the booking is posted anew.
func (b *ResourceBooking) Reschedule(c Change) error {
	if b.Closed() {
		return apperror.NewConflict("Нельзя перенести завершённое или отменённое бронирование")
	}
	if c.StartsAt != nil || c.EndsAt != nil {
		if c.StartsAt == nil || c.EndsAt == nil || !c.EndsAt.After(*c.StartsAt) {
			return apperror.NewValidation("Окончание нового интервала должно быть позже начала").WithDetail("field", "endsAt")
		}
	}
	note := strings.TrimSpace(c.Note)
	apply := func(a *AllocationLine) {
		if c.StartsAt != nil {
			a.StartsAt, a.EndsAt = c.StartsAt.UTC(), c.EndsAt.UTC()
		}
		if c.Units > 0 {
			a.Units = c.Units
		}
		if note != "" {
			a.Note = note
		}
	}
	lineGiven := c.LineID != nil && !id.IsNil(*c.LineID)
	targetGiven := c.TargetResourceID != nil && !id.IsNil(*c.TargetResourceID)
	switch {
	case len(c.Allocations) > 0:
		next := make([]AllocationLine, len(c.Allocations))
		copy(next, c.Allocations)
		b.Allocations = next
	case lineGiven || targetGiven:
		var idx int
		if lineGiven {
			idx = slices.IndexFunc(b.Allocations, func(a AllocationLine) bool { return a.LineID == *c.LineID })
			if idx < 0 {
				return apperror.NewValidation("Строка бронирования не найдена").WithDetail("field", "lineId")
			}
		} else if len(b.Allocations) == 1 {
			idx = 0
		} else {
			return apperror.NewValidation("Укажите строку бронирования для переноса на другой ресурс").WithDetail("field", "lineId")
		}
		next := make([]AllocationLine, len(b.Allocations))
		copy(next, b.Allocations)
		if targetGiven {
			next[idx].ResourceID = *c.TargetResourceID
		}
		apply(&next[idx])
		b.Allocations = next
	case c.StartsAt != nil:
		next := make([]AllocationLine, len(b.Allocations))
		copy(next, b.Allocations)
		for i := range next {
			apply(&next[i])
		}
		b.Allocations = next
	default:
		return apperror.NewValidation("Укажите новый интервал или список ресурсов и интервалов для переноса")
	}
	for i := range b.Allocations {
		b.Allocations[i].LineNo = i + 1
	}
	b.SyncBounds()
	return nil
}

// ResourceInfo is the stored state of a resource needed to verify a booking.
type ResourceInfo struct {
	ID             id.ID
	Name           string
	OrganizationID *id.ID
	Kind           resource.Kind
	ScheduleID     *id.ID
	TimeZone       string
	Capacity       int
	Active         bool
	Deleted        bool
	IsFolder       bool
}

// Reader is the storage port implemented by scheduling_repo.
type Reader interface {
	LockResources(ctx context.Context, ids []id.ID) error
	Resources(ctx context.Context, ids []id.ID) (map[id.ID]ResourceInfo, error)
	Schedules(ctx context.Context, ids []id.ID) (map[id.ID]scheduling.ScheduleSpec, error)
	Shifts(ctx context.Context, scheduleIDs []id.ID) (map[id.ID][]scheduling.ShiftSpec, error)
	ScheduleExceptions(ctx context.Context, scheduleIDs []id.ID, from, to types.Date) (map[id.ID][]scheduling.ExceptionSpec, error)
	ResourceExceptions(ctx context.Context, resourceIDs []id.ID, from, to types.Date) (map[id.ID][]scheduling.ExceptionSpec, error)
	Qualifications(ctx context.Context, resourceIDs []id.ID) (map[id.ID][]scheduling.QualificationGrant, error)
	Occupied(ctx context.Context, resourceIDs []id.ID, from, to time.Time, excludeBooking id.ID) (map[id.ID][]scheduling.OccupiedSlot, error)
	TenantLocation(ctx context.Context) (*time.Location, error)
}

// Enabled checks whether the resource_scheduling option is active.
type Enabled func(context.Context) (bool, error)

// CheckResources verifies qualifications, shift schedules, exceptions, and
// capacity for all allocations of a booking under deterministic resource locks.
func CheckResources(ctx context.Context, reader Reader, enabled Enabled, doc *ResourceBooking) error {
	on, err := enabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		return apperror.NewValidation("Включите планирование ресурсов в настройках")
	}
	if !doc.Occupies() || len(doc.Allocations) == 0 {
		return nil
	}

	resIDs := make([]id.ID, 0, len(doc.Allocations))
	seen := make(map[id.ID]bool, len(doc.Allocations))
	for _, a := range doc.Allocations {
		if !seen[a.ResourceID] {
			seen[a.ResourceID] = true
			resIDs = append(resIDs, a.ResourceID)
		}
	}
	// Deterministic lock order prevents deadlocks when booking (R1, R2) vs (R2, R1).
	slices.SortFunc(resIDs, func(a, b id.ID) int { return strings.Compare(a.String(), b.String()) })

	if err := reader.LockResources(ctx, resIDs); err != nil {
		return err
	}

	resources, err := reader.Resources(ctx, resIDs)
	if err != nil {
		return err
	}
	tenantLoc, err := reader.TenantLocation(ctx)
	if err != nil {
		return err
	}

	schedIDs := make([]id.ID, 0, len(resIDs))
	seenSched := make(map[id.ID]bool, len(resIDs))
	for _, rid := range resIDs {
		info, ok := resources[rid]
		if !ok || info.Deleted || info.IsFolder {
			return apperror.NewValidation("Выбранный ресурс недоступен или помечен на удаление")
		}
		if !info.Active {
			return apperror.NewBusinessRule(scheduling.CodeInactive, fmt.Sprintf("Ресурс «%s» отключён для записи", info.Name))
		}
		if info.OrganizationID != nil && (doc.OrganizationID == nil || *info.OrganizationID != *doc.OrganizationID) {
			return apperror.NewValidation(fmt.Sprintf("Ресурс «%s» относится к другой организации", info.Name))
		}
		if info.ScheduleID != nil && !seenSched[*info.ScheduleID] {
			seenSched[*info.ScheduleID] = true
			schedIDs = append(schedIDs, *info.ScheduleID)
		}
	}

	schedules, err := reader.Schedules(ctx, schedIDs)
	if err != nil {
		return err
	}
	shifts, err := reader.Shifts(ctx, schedIDs)
	if err != nil {
		return err
	}

	// Pad local date window by ±2 days to cover all time zones and overnight shifts.
	minDate := types.DateOf(doc.StartsAt, time.UTC).AddDays(-2)
	maxDate := types.DateOf(doc.EndsAt, time.UTC).AddDays(2)

	schedEx, err := reader.ScheduleExceptions(ctx, schedIDs, minDate, maxDate)
	if err != nil {
		return err
	}
	resEx, err := reader.ResourceExceptions(ctx, resIDs, minDate, maxDate)
	if err != nil {
		return err
	}
	quals, err := reader.Qualifications(ctx, resIDs)
	if err != nil {
		return err
	}
	occupied, err := reader.Occupied(ctx, resIDs, doc.StartsAt, doc.EndsAt, doc.ID)
	if err != nil {
		return err
	}

	// Group requested slots by resource to check both inter-booking and intra-booking capacity.
	requestedByRes := make(map[id.ID][]scheduling.OccupiedSlot, len(resIDs))
	for i, a := range doc.Allocations {
		info := resources[a.ResourceID]
		var schedPtr *scheduling.ScheduleSpec
		schedTZ := ""
		if info.ScheduleID != nil {
			if sc, ok := schedules[*info.ScheduleID]; ok {
				cp := sc
				schedPtr = &cp
				schedTZ = sc.TimeZone
			} else {
				return apperror.NewBusinessRule(scheduling.CodeOutsideSchedule, "График смен ресурса недоступен")
			}
		}
		loc, err := scheduling.ResolveLocation(info.TimeZone, schedTZ, tenantLoc)
		if err != nil {
			return err
		}

		// 1. Qualification check on the resource's local dates.
		if a.QualificationID != nil {
			fromD := types.DateOf(a.StartsAt, loc)
			toD := types.DateOf(a.EndsAt.Add(-time.Nanosecond), loc)
			if !scheduling.HasValidQualification(quals[a.ResourceID], *a.QualificationID, fromD, toD) {
				return apperror.NewBusinessRule(scheduling.CodeQualification,
					fmt.Sprintf("Строка %d: ресурс «%s» не имеет действующей требуемой квалификации на дату %s",
						i+1, info.Name, fromD.String()))
			}
		}

		// 2. Shift schedule & exception check in the resource's time zone.
		var sShifts []scheduling.ShiftSpec
		var sEx []scheduling.ExceptionSpec
		if schedPtr != nil {
			sShifts = shifts[schedPtr.ID]
			sEx = schedEx[schedPtr.ID]
		}
		windows := scheduling.WorkingWindows(a.StartsAt, a.EndsAt, loc, schedPtr, sShifts, sEx, resEx[a.ResourceID])
		if !scheduling.CoveredByWindows(a.StartsAt, a.EndsAt, windows) {
			return apperror.NewBusinessRule(scheduling.CodeOutsideSchedule,
				fmt.Sprintf("Строка %d: интервал %s–%s (%s) выходит за рабочие смены ресурса «%s» или попадает на перерыв/выходной",
					i+1, a.StartsAt.In(loc).Format("02.01.2006 15:04"), a.EndsAt.In(loc).Format("15:04"), loc.String(), info.Name))
		}

		requestedByRes[a.ResourceID] = append(requestedByRes[a.ResourceID], scheduling.OccupiedSlot{
			BookingID: doc.ID,
			StartsAt:  a.StartsAt,
			EndsAt:    a.EndsAt,
			Units:     a.Units,
		})
	}

	// 3. Capacity & overlap conflict check per resource.
	for _, rid := range resIDs {
		info := resources[rid]
		if conflict := scheduling.CheckCapacity(info.Capacity, occupied[rid], requestedByRes[rid]); conflict != nil {
			schedTZ := ""
			if info.ScheduleID != nil {
				schedTZ = schedules[*info.ScheduleID].TimeZone
			}
			loc, _ := scheduling.ResolveLocation(info.TimeZone, schedTZ, tenantLoc)
			return apperror.NewConflict(scheduling.FormatConflict(info.Name, *conflict, loc)).
				WithDetail("code", scheduling.CodeConflict).
				WithDetail("resourceId", rid.String())
		}
	}
	return nil
}
