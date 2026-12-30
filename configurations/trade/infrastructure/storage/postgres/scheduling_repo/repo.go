// Package scheduling_repo implements PostgreSQL reads and deterministic locks
// for resource scheduling (T10) inside the caller's context transaction.
package scheduling_repo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_exceptions"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var _psql = squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)

// Reader implements resource_booking.Reader and availability queries.
type Reader struct{}

// LockResources acquires FOR NO KEY UPDATE locks on cat_resources in
// deterministic ID order to serialize concurrent bookings without deadlocks.
func (Reader) LockResources(ctx context.Context, ids []id.ID) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id FROM cat_resources WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE`, ids)
	if err != nil {
		return fmt.Errorf("lock resources: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ignored id.ID
		if err := rows.Scan(&ignored); err != nil {
			return fmt.Errorf("lock resources scan: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("lock resources rows: %w", err)
	}
	return nil
}

// Resources reads resource metadata by IDs.
func (Reader) Resources(ctx context.Context, ids []id.ID) (map[id.ID]resource_booking.ResourceInfo, error) {
	out := make(map[id.ID]resource_booking.ResourceInfo, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, name, organization_id, kind, schedule_id, time_zone, capacity, active, deletion_mark, is_folder
		FROM cat_resources
		WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("read resources: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var info resource_booking.ResourceInfo
		var kind string
		if err := rows.Scan(
			&info.ID, &info.Name, &info.OrganizationID, &kind, &info.ScheduleID,
			&info.TimeZone, &info.Capacity, &info.Active, &info.Deleted, &info.IsFolder,
		); err != nil {
			return nil, fmt.Errorf("scan resource: %w", err)
		}
		info.Kind = resource.Kind(kind)
		out[info.ID] = info
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read resources rows: %w", err)
	}
	return out, nil
}

// Schedules reads cyclic work schedules by IDs.
func (Reader) Schedules(ctx context.Context, ids []id.ID) (map[id.ID]scheduling.ScheduleSpec, error) {
	out := make(map[id.ID]scheduling.ScheduleSpec, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, time_zone, cycle_days, anchor_date
		FROM cat_work_schedules
		WHERE id = ANY($1) AND NOT deletion_mark`, ids)
	if err != nil {
		return nil, fmt.Errorf("read work schedules: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s scheduling.ScheduleSpec
		var anchor time.Time
		if err := rows.Scan(&s.ID, &s.TimeZone, &s.CycleDays, &anchor); err != nil {
			return nil, fmt.Errorf("scan work schedule: %w", err)
		}
		s.AnchorDate = types.DateOf(anchor, time.UTC)
		out[s.ID] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read work schedules rows: %w", err)
	}
	return out, nil
}

// Shifts reads shift definitions for the given work schedules.
func (Reader) Shifts(ctx context.Context, scheduleIDs []id.ID) (map[id.ID][]scheduling.ShiftSpec, error) {
	out := make(map[id.ID][]scheduling.ShiftSpec, len(scheduleIDs))
	if len(scheduleIDs) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT schedule_id, day_of_cycle, start_time, end_time, break_start, break_end
		FROM reg_schedule_shifts
		WHERE schedule_id = ANY($1)
		ORDER BY schedule_id, day_of_cycle, shift_no`, scheduleIDs)
	if err != nil {
		return nil, fmt.Errorf("read schedule shifts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var schedID id.ID
		var dayStr string
		var sh scheduling.ShiftSpec
		if err := rows.Scan(&schedID, &dayStr, &sh.StartTime, &sh.EndTime, &sh.BreakStart, &sh.BreakEnd); err != nil {
			return nil, fmt.Errorf("scan schedule shift: %w", err)
		}
		day, err := strconv.Atoi(dayStr)
		if err != nil || day < 1 {
			continue
		}
		sh.DayOfCycle = day
		out[schedID] = append(out[schedID], sh)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read schedule shifts rows: %w", err)
	}
	return out, nil
}

// ScheduleExceptions reads schedule-level calendar overrides within [from, to].
func (Reader) ScheduleExceptions(ctx context.Context, scheduleIDs []id.ID, from, to types.Date) (map[id.ID][]scheduling.ExceptionSpec, error) {
	out := make(map[id.ID][]scheduling.ExceptionSpec, len(scheduleIDs))
	if len(scheduleIDs) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT schedule_id, work_date, kind, start_time, end_time, break_start, break_end, reason
		FROM reg_schedule_exceptions
		WHERE schedule_id = ANY($1) AND resource_id = $2 AND work_date BETWEEN $3 AND $4
		ORDER BY work_date`, scheduleIDs, id.Nil(), from.Start(time.UTC), to.Start(time.UTC))
	if err != nil {
		return nil, fmt.Errorf("read schedule exceptions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var schedID id.ID
		var workDate time.Time
		var kind string
		var ex scheduling.ExceptionSpec
		if err := rows.Scan(&schedID, &workDate, &kind, &ex.StartTime, &ex.EndTime, &ex.BreakStart, &ex.BreakEnd, &ex.Reason); err != nil {
			return nil, fmt.Errorf("scan schedule exception: %w", err)
		}
		ex.WorkDate = types.DateOf(workDate, time.UTC)
		ex.Kind = schedule_exceptions.Kind(kind)
		out[schedID] = append(out[schedID], ex)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read schedule exceptions rows: %w", err)
	}
	return out, nil
}

// ResourceExceptions reads resource-level calendar overrides within [from, to].
func (Reader) ResourceExceptions(ctx context.Context, resourceIDs []id.ID, from, to types.Date) (map[id.ID][]scheduling.ExceptionSpec, error) {
	out := make(map[id.ID][]scheduling.ExceptionSpec, len(resourceIDs))
	if len(resourceIDs) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT resource_id, work_date, kind, start_time, end_time, break_start, break_end, reason
		FROM reg_schedule_exceptions
		WHERE resource_id = ANY($1) AND schedule_id = $2 AND work_date BETWEEN $3 AND $4
		ORDER BY work_date`, resourceIDs, id.Nil(), from.Start(time.UTC), to.Start(time.UTC))
	if err != nil {
		return nil, fmt.Errorf("read resource exceptions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var resID id.ID
		var workDate time.Time
		var kind string
		var ex scheduling.ExceptionSpec
		if err := rows.Scan(&resID, &workDate, &kind, &ex.StartTime, &ex.EndTime, &ex.BreakStart, &ex.BreakEnd, &ex.Reason); err != nil {
			return nil, fmt.Errorf("scan resource exception: %w", err)
		}
		ex.WorkDate = types.DateOf(workDate, time.UTC)
		ex.Kind = schedule_exceptions.Kind(kind)
		out[resID] = append(out[resID], ex)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read resource exceptions rows: %w", err)
	}
	return out, nil
}

// Qualifications reads qualifications assigned to the given resources.
func (Reader) Qualifications(ctx context.Context, resourceIDs []id.ID) (map[id.ID][]scheduling.QualificationGrant, error) {
	out := make(map[id.ID][]scheduling.QualificationGrant, len(resourceIDs))
	if len(resourceIDs) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT resource_id, qualification_id, level, priority, valid_until
		FROM reg_resource_qualifications
		WHERE resource_id = ANY($1) AND qualification_id IN (SELECT id FROM cat_qualifications WHERE NOT deletion_mark AND NOT is_folder)
		ORDER BY priority ASC, level DESC, qualification_id ASC`, resourceIDs)
	if err != nil {
		return nil, fmt.Errorf("read resource qualifications: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var resID id.ID
		var qualID id.ID
		var levelRaw, priorityRaw types.Quantity
		var validUntilStr string
		if err := rows.Scan(&resID, &qualID, &levelRaw, &priorityRaw, &validUntilStr); err != nil {
			return nil, fmt.Errorf("scan resource qualification: %w", err)
		}
		grant := scheduling.QualificationGrant{
			QualificationID: qualID,
			Level:           int(int64(levelRaw) / types.QuantityScale),
			Priority:        int(int64(priorityRaw) / types.QuantityScale),
		}
		if validUntilStr != "" {
			if d, err := types.ParseDate(validUntilStr); err == nil {
				grant.ValidUntil = &d
			}
		}
		out[resID] = append(out[resID], grant)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read resource qualifications rows: %w", err)
	}
	return out, nil
}

// Occupied reads active posted booking allocations overlapping [from, to)
// for the given resources, excluding excludeBooking (for repost/reschedule).
func (Reader) Occupied(ctx context.Context, resourceIDs []id.ID, from, to time.Time, excludeBooking id.ID) (map[id.ID][]scheduling.OccupiedSlot, error) {
	out := make(map[id.ID][]scheduling.OccupiedSlot, len(resourceIDs))
	if len(resourceIDs) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT a.resource_id, b.id, a.starts_at, a.ends_at, a.units
		FROM doc_resource_bookings__allocations a
		JOIN doc_resource_bookings b ON b.id = a.document_id
		WHERE a.resource_id = ANY($1)
		  AND b.id <> $2
		  AND b.posted
		  AND NOT b.deletion_mark
		  AND b.status IN ('confirmed', 'in_progress', 'completed')
		  AND a.starts_at < $4
		  AND a.ends_at > $3
		ORDER BY a.starts_at, b.id`, resourceIDs, excludeBooking, from, to)
	if err != nil {
		return nil, fmt.Errorf("read occupied resource slots: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var resID id.ID
		var slot scheduling.OccupiedSlot
		if err := rows.Scan(&resID, &slot.BookingID, &slot.StartsAt, &slot.EndsAt, &slot.Units); err != nil {
			return nil, fmt.Errorf("scan occupied slot: %w", err)
		}
		out[resID] = append(out[resID], slot)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read occupied slots rows: %w", err)
	}
	return out, nil
}

// TenantLocation returns the tenant's configured IANA time zone.
func (Reader) TenantLocation(ctx context.Context) (*time.Location, error) {
	return postgres.TenantLocation(ctx)
}

// ResourceCard is a resource record returned for the scheduling workbench.
type ResourceCard struct {
	ID             id.ID
	Code           string
	Name           string
	OrganizationID *id.ID
	Kind           resource.Kind
	EmployeeID     *id.ID
	ScheduleID     *id.ID
	TimeZone       string
	Capacity       int
	Active         bool
	Color          resource.Color
}

// ResourceFilter narrows candidate resources for availability queries.
type ResourceFilter struct {
	OrganizationID *id.ID
	Kind           resource.Kind
	ResourceIDs    []id.ID
	OnlyActive     bool
}

// ListResources returns non-folder, non-deleted resources matching filter.
func (Reader) ListResources(ctx context.Context, filter ResourceFilter) ([]ResourceCard, error) {
	b := _psql.Select(
		"id", "code", "name", "organization_id", "kind", "employee_id",
		"schedule_id", "time_zone", "capacity", "active", "color",
	).From("cat_resources").
		Where(squirrel.Eq{"deletion_mark": false, "is_folder": false}).
		OrderBy("name ASC", "id ASC")

	if filter.OnlyActive {
		b = b.Where(squirrel.Eq{"active": true})
	}
	if filter.OrganizationID != nil && !id.IsNil(*filter.OrganizationID) {
		b = b.Where(squirrel.Or{
			squirrel.Eq{"organization_id": nil},
			squirrel.Eq{"organization_id": *filter.OrganizationID},
		})
	}
	if filter.Kind != "" {
		b = b.Where(squirrel.Eq{"kind": string(filter.Kind)})
	}
	if len(filter.ResourceIDs) > 0 {
		b = b.Where("id = ANY(?)", filter.ResourceIDs)
	}

	sqlStr, args, err := b.ToSql()
	if err != nil {
		return nil, fmt.Errorf("build list resources query: %w", err)
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, fmt.Errorf("list resources: %w", err)
	}
	defer rows.Close()

	out := make([]ResourceCard, 0, 16)
	for rows.Next() {
		var c ResourceCard
		var kind, color string
		if err := rows.Scan(
			&c.ID, &c.Code, &c.Name, &c.OrganizationID, &kind, &c.EmployeeID,
			&c.ScheduleID, &c.TimeZone, &c.Capacity, &c.Active, &color,
		); err != nil {
			return nil, fmt.Errorf("scan resource card: %w", err)
		}
		c.Kind = resource.Kind(kind)
		c.Color = resource.Color(color)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list resources rows: %w", err)
	}
	return out, nil
}

// BookingAllocationDetail holds booking display fields for one occupied slot.
type BookingAllocationDetail struct {
	BookingID       id.ID
	LineID          id.ID
	Number          string
	Version         int
	OrganizationID  id.ID
	Status          resource_booking.Status
	Subject         string
	CustomerID      *id.ID
	WorkOrderID     *id.ID
	ResourceID      id.ID
	QualificationID *id.ID
	StartsAt        time.Time
	EndsAt          time.Time
	Units           int
	Note            string
}

// BookingDetails returns detailed posted allocations overlapping [from, to).
func (Reader) BookingDetails(ctx context.Context, resourceIDs []id.ID, from, to time.Time, excludeBooking id.ID) ([]BookingAllocationDetail, error) {
	if len(resourceIDs) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT b.id, a.line_id, b.number, b.version, b.organization_id, b.status, b.subject,
		       b.customer_id, b.work_order_id, a.resource_id, a.qualification_id,
		       a.starts_at, a.ends_at, a.units, a.note
		FROM doc_resource_bookings__allocations a
		JOIN doc_resource_bookings b ON b.id = a.document_id
		WHERE a.resource_id = ANY($1)
		  AND b.id <> $2
		  AND b.posted
		  AND NOT b.deletion_mark
		  AND b.status IN ('confirmed', 'in_progress', 'completed')
		  AND a.starts_at < $4
		  AND a.ends_at > $3
		ORDER BY a.starts_at, b.id, a.line_no`, resourceIDs, excludeBooking, from, to)
	if err != nil {
		return nil, fmt.Errorf("read booking details: %w", err)
	}
	defer rows.Close()

	out := make([]BookingAllocationDetail, 0, 16)
	for rows.Next() {
		var d BookingAllocationDetail
		var status string
		if err := rows.Scan(
			&d.BookingID, &d.LineID, &d.Number, &d.Version, &d.OrganizationID, &status, &d.Subject,
			&d.CustomerID, &d.WorkOrderID, &d.ResourceID, &d.QualificationID,
			&d.StartsAt, &d.EndsAt, &d.Units, &d.Note,
		); err != nil {
			return nil, fmt.Errorf("scan booking detail: %w", err)
		}
		d.Status = resource_booking.Status(status)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read booking details rows: %w", err)
	}
	return out, nil
}

// ActiveBookingNumbers returns numbers of active posted bookings (confirmed or
// in_progress) to guard disabling the resource_scheduling option.
func ActiveBookingNumbers(ctx context.Context, limit int) ([]string, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT COALESCE(NULLIF(number, ''), id::text)
		FROM doc_resource_bookings
		WHERE posted
		  AND NOT deletion_mark
		  AND status IN ('confirmed', 'in_progress')
		ORDER BY starts_at, id
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("read active resource bookings: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("collect active resource bookings: %w", err)
	}
	return names, nil
}

// ScheduleCycleDays returns CycleDays of a work schedule and whether it exists (not deleted).
func (Reader) ScheduleCycleDays(ctx context.Context, scheduleID id.ID) (int, bool, error) {
	var days int
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT cycle_days FROM cat_work_schedules WHERE id = $1 AND NOT deletion_mark`, scheduleID).Scan(&days)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("read work schedule cycle days: %w", err)
	}
	return days, true, nil
}

// ResourceExists checks whether a non-deleted, non-folder resource exists.
func (Reader) ResourceExists(ctx context.Context, resourceID id.ID) (bool, error) {
	var ok bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM cat_resources WHERE id = $1 AND NOT deletion_mark AND NOT is_folder)`, resourceID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check resource exists: %w", err)
	}
	return ok, nil
}

// QualificationExists checks whether a non-deleted, non-folder qualification exists.
func (Reader) QualificationExists(ctx context.Context, qualID id.ID) (bool, error) {
	var ok bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM cat_qualifications WHERE id = $1 AND NOT deletion_mark AND NOT is_folder)`, qualID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check qualification exists: %w", err)
	}
	return ok, nil
}

var _ resource_booking.Reader = Reader{}
