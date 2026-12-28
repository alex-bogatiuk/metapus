package content

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/qualification"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_schedule"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/resource_qualifications"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_exceptions"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_shifts"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/scheduling_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// ResourceScheduling is the functional option «Планирование ресурсов» (T10).
// A shop without resource scheduling runs with it disabled.
var ResourceScheduling = registry.NewOption(qualification.Option, "Планирование ресурсов",
	registry.OptionCanDisable(scheduling.CanDisable(scheduling_repo.ActiveBookingNumbers)))

// ResourceSchedule is the processing key for resource availability,
// simultaneous multi-resource booking, and conflict-safe rescheduling.
const ResourceSchedule = "resource_schedule"

const _maxAvailabilitySpan = 31 * 24 * time.Hour

type resourceScheduleParams struct {
	// Availability filters
	From               *time.Time          `json:"from,omitempty" meta:"label:Начало периода"`
	To                 *time.Time          `json:"to,omitempty" meta:"label:Окончание периода"`
	TimeZone           string              `json:"timeZone,omitempty" meta:"label:Часовой пояс (IANA)" binding:"omitempty,max=64"`
	OrganizationID     *id.ID              `json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	Kind               resource.Kind       `json:"kind,omitempty" meta:"label:Вид ресурса"`
	Resources          []resourceFilterRow `json:"resources,omitempty" meta:"label:Выбранные ресурсы"`
	QualificationID    *id.ID              `json:"qualificationId,omitempty" meta:"label:Квалификация,ref:qualification"`
	MinDurationMinutes int                 `json:"minDurationMinutes,omitempty" meta:"label:Мин. длительность (мин)"`
	ExcludeBookingID   *id.ID              `json:"excludeBookingId,omitempty" meta:"label:Исключить бронь,ref:resource_booking"`

	// Book / Reschedule inputs
	BookingID        *id.ID                  `json:"bookingId,omitempty" meta:"label:Бронирование,ref:resource_booking"`
	LineID           *id.ID                  `json:"lineId,omitempty" meta:"label:Строка бронирования,type:id"`
	TargetResourceID *id.ID                  `json:"targetResourceId,omitempty" meta:"label:Новый ресурс,ref:resource"`
	Version          int                     `json:"version,omitempty" meta:"label:Версия документа"`
	Subject          string                  `json:"subject,omitempty" meta:"label:Назначение брони" binding:"omitempty,max=250"`
	CustomerID       *id.ID                  `json:"customerId,omitempty" meta:"label:Контрагент,ref:counterparty"`
	WorkOrderID      *id.ID                  `json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order,option:work_orders"`
	StartsAt         *time.Time              `json:"startsAt,omitempty" meta:"label:Начало интервала"`
	EndsAt           *time.Time              `json:"endsAt,omitempty" meta:"label:Окончание интервала"`
	Units            int                     `json:"units,omitempty" meta:"label:Слотов"`
	Note             string                  `json:"note,omitempty" meta:"label:Комментарий" binding:"omitempty,max=300"`
	Allocations      []bookingAllocationSpec `json:"allocations,omitempty" meta:"label:Ресурсы и интервалы"`
}

type resourceFilterRow struct {
	ResourceID id.ID `json:"resourceId" meta:"label:Ресурс,ref:resource"`
}

type bookingAllocationSpec struct {
	ResourceID      id.ID     `json:"resourceId" meta:"label:Ресурс,ref:resource"`
	QualificationID *id.ID    `json:"qualificationId,omitempty" meta:"label:Квалификация,ref:qualification"`
	StartsAt        time.Time `json:"startsAt" meta:"label:Начало"`
	EndsAt          time.Time `json:"endsAt" meta:"label:Окончание"`
	Units           int       `json:"units,omitempty" meta:"label:Слотов"`
	Note            string    `json:"note,omitempty" meta:"label:Комментарий" binding:"omitempty,max=300"`
}

// Availability is the answer of ResourceAvailability; times are UTC and
// TimeZone is the zone the period was taken in.
type Availability struct {
	From              time.Time           `json:"from"`
	To                time.Time           `json:"to"`
	TimeZone          string              `json:"timeZone"`
	Resources         []AvailableResource `json:"resources"`
	CommonFreeWindows []scheduling.Window `json:"commonFreeWindows"`
}

// AvailableResource is a resource with its working windows in the period,
// its bookings and what is left free of them.
type AvailableResource struct {
	ID             id.ID                   `json:"id"`
	Code           string                  `json:"code"`
	Name           string                  `json:"name"`
	OrganizationID *id.ID                  `json:"organizationId,omitempty"`
	Kind           resource.Kind           `json:"kind"`
	Color          resource.Color          `json:"color"`
	TimeZone       string                  `json:"timeZone"`
	Capacity       int                     `json:"capacity"`
	ScheduleID     *id.ID                  `json:"scheduleId,omitempty"`
	Qualifications []ResourceQualification `json:"qualifications"`
	WorkingWindows []scheduling.Window     `json:"workingWindows"`
	Bookings       []BookingSlot           `json:"bookings"`
	FreeWindows    []scheduling.FreeWindow `json:"freeWindows"`
}

// ResourceQualification is a qualification granted to a resource.
type ResourceQualification struct {
	QualificationID id.ID  `json:"qualificationId"`
	Name            string `json:"name,omitempty"`
	Level           int    `json:"level"`
	Priority        int    `json:"priority"`
	ValidUntil      string `json:"validUntil,omitempty"`
}

// BookingSlot is a line of a posted booking that occupies the resource.
// Restricted hides everything but the time from a user who may not read it.
type BookingSlot struct {
	BookingID       id.ID                   `json:"bookingId,omitempty"`
	LineID          id.ID                   `json:"lineId,omitempty"`
	Number          string                  `json:"number,omitempty"`
	Version         int                     `json:"version,omitempty"`
	Status          resource_booking.Status `json:"status,omitempty"`
	Subject         string                  `json:"subject,omitempty"`
	CustomerID      *id.ID                  `json:"customerId,omitempty"`
	WorkOrderID     *id.ID                  `json:"workOrderId,omitempty"`
	QualificationID *id.ID                  `json:"qualificationId,omitempty"`
	StartsAt        time.Time               `json:"startsAt"`
	EndsAt          time.Time               `json:"endsAt"`
	Units           int                     `json:"units"`
	Note            string                  `json:"note,omitempty"`
	Restricted      bool                    `json:"restricted,omitempty"`
}

type bookingActionOutput struct {
	BookingID   id.ID                   `json:"bookingId"`
	Number      string                  `json:"number"`
	Version     int                     `json:"version"`
	Status      resource_booking.Status `json:"status"`
	Posted      bool                    `json:"posted"`
	Subject     string                  `json:"subject,omitempty"`
	StartsAt    time.Time               `json:"startsAt"`
	EndsAt      time.Time               `json:"endsAt"`
	TimeZone    string                  `json:"timeZone,omitempty"`
	Allocations []bookingAllocationView `json:"allocations"`
}

type bookingAllocationView struct {
	LineID          id.ID     `json:"lineId"`
	LineNo          int       `json:"lineNo"`
	ResourceID      id.ID     `json:"resourceId"`
	QualificationID *id.ID    `json:"qualificationId,omitempty"`
	StartsAt        time.Time `json:"startsAt"`
	EndsAt          time.Time `json:"endsAt"`
	Units           int       `json:"units"`
	Note            string    `json:"note,omitempty"`
}

func registerScheduling(reg *registry.Registry) *registry.AutoDocument[resource_booking.ResourceBooking, *resource_booking.ResourceBooking] {
	registry.DeclareOption(reg, ResourceScheduling)
	hold := registry.HoldOption(reg, ResourceScheduling)

	registerSchedulingEnums()

	reg.RegisterCatalog(registry.Catalog[qualification.Qualification](registry.Presentation{
		Singular: "Квалификация", Plural: "Квалификации", NewLabel: "Новая квалификация", Genitive: "квалификацию",
		GenitivePlural: "квалификаций",
		Description:    "Навыки, допуски и специализации ресурсов (например, «Электрик», «Сход-развал», «Диагностика»).",
	}).Option(ResourceScheduling))

	reg.RegisterCatalog(registry.Catalog[work_schedule.WorkSchedule](registry.Presentation{
		Singular: "График смен", Plural: "Графики смен", NewLabel: "Новый график смен", Genitive: "график смен",
		GenitivePlural: "графиков смен",
		Description:    "Циклические шаблоны смен (5/2, 2/2, суточный) с привязкой к часовому поясу IANA.",
	}).Option(ResourceScheduling))

	reg.RegisterCatalog(registry.Catalog[resource.Resource](registry.Presentation{
		Singular: "Ресурс", Plural: "Ресурсы", NewLabel: "Новый ресурс", Genitive: "ресурс",
		GenitivePlural: "ресурсов",
		Description:    "Планируемые ресурсы: сотрудники, рабочие места, посты и оборудование с графиком смен и вместимостью.",
	}).Option(ResourceScheduling).
		MassEdit("parentId", "kind", "scheduleId", "timeZone", "active", "color").
		Configure(func(s *domain.CatalogService[*resource.Resource]) {
			check := func(ctx context.Context, r *resource.Resource) error {
				if r.IsFolder {
					return nil
				}
				if r.ScheduleID != nil && !id.IsNil(*r.ScheduleID) {
					_, ok, err := (scheduling_repo.Reader{}).ScheduleCycleDays(ctx, *r.ScheduleID)
					if err != nil {
						return err
					}
					if !ok {
						return apperror.NewValidation("Выбранный график смен не найден или помечен на удаление").WithDetail("field", "scheduleId")
					}
				}
				return nil
			}
			s.Hooks().OnBeforeCreate(check)
			s.Hooks().OnBeforeUpdate(check)
		}))

	reg.RegisterInformation(scheduleShiftsRegister{Declared: schedule_shifts.Register, hold: hold})
	reg.RegisterInformation(scheduleExceptionsRegister{Declared: schedule_exceptions.Register, hold: hold})
	reg.RegisterInformation(resourceQualificationsRegister{Declared: resource_qualifications.Register, hold: hold})

	bookingDoc := registry.Document[resource_booking.ResourceBooking](registry.Presentation{
		Singular: "Бронирование ресурсов", Plural: "Бронирования ресурсов", NewLabel: "Новое бронирование", Genitive: "бронирование ресурсов",
		GenitivePlural: "бронирований ресурсов",
		Description:    "Запись на один или несколько ресурсов одновременно с контролем смен, исключений, квалификаций и вместимости.",
	}).Option(ResourceScheduling).
		ListViews(bookingListViews()...).
		Configure(func(s *domain.BaseDocumentService[*resource_booking.ResourceBooking]) {
			configureSettlementHooks(s, settlement_parties_repo.Reader{})
			ensureOption := func(ctx context.Context) error {
				on, err := hold(ctx)
				if err != nil {
					return err
				}
				if !on {
					return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Чтобы работать с бронированием ресурсов, включите опцию «"+ResourceScheduling.Label()+"»")
				}
				return nil
			}
			s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc *resource_booking.ResourceBooking) error {
				if err := ensureOption(ctx); err != nil {
					return err
				}
				doc.SyncBounds()
				return nil
			})
			s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc *resource_booking.ResourceBooking) error {
				if err := ensureOption(ctx); err != nil {
					return err
				}
				doc.SyncBounds()
				stored, err := s.GetByIDForUpdate(ctx, doc.ID)
				if err != nil {
					return err
				}
				if stored.IsPosted() {
					return resource_booking.CheckResources(ctx, scheduling_repo.Reader{}, hold, doc)
				}
				return nil
			})
			s.GetHooks().On(domain.TransactionPost, func(ctx context.Context, doc *resource_booking.ResourceBooking) error {
				return resource_booking.CheckResources(ctx, scheduling_repo.Reader{}, hold, doc)
			})
			s.GetHooks().On(domain.TransactionClearDeletionMark, func(ctx context.Context, doc *resource_booking.ResourceBooking) error {
				if doc.IsPosted() {
					return resource_booking.CheckResources(ctx, scheduling_repo.Reader{}, hold, doc)
				}
				return nil
			})
		})
	reg.RegisterDocument(bookingDoc)

	svc := &resourceScheduleService{
		hold:     hold,
		bookings: bookingDoc,
	}

	reg.RegisterProcessing(registry.Processing[resourceScheduleParams]{
		Key: ResourceSchedule, Label: "Расписание и бронирование ресурсов", Subsystem: "Продажи",
		Description: "Доступность ресурсов с учётом смен, перерывов, исключений, квалификаций и часовых поясов; одновременное бронирование нескольких ресурсов и безопасный перенос.",
		Commands: []processing.Command[resourceScheduleParams]{
			{Key: "availability", Label: "Показать доступность", Preview: svc.availability},
			{Key: "book", Label: "Забронировать ресурсы", Restricted: true, Run: svc.book},
			{Key: "reschedule", Label: "Перенести бронирование", Restricted: true, Run: svc.reschedule},
		},
	})
	return bookingDoc
}

func registerSchedulingEnums() {
	kinds := make([]metadata.EnumValue, len(resource.KindValues))
	for i, v := range resource.KindValues {
		kinds[i] = metadata.EnumValue{Value: v.Value, Label: v.Label}
	}
	metadata.RegisterEnum[resource.Kind](kinds)

	colors := make([]metadata.EnumValue, len(resource.ColorValues))
	for i, v := range resource.ColorValues {
		colors[i] = metadata.EnumValue{Value: v.Value, Label: v.Label}
	}
	metadata.RegisterEnum[resource.Color](colors)

	exKinds := make([]metadata.EnumValue, len(schedule_exceptions.KindValues))
	for i, v := range schedule_exceptions.KindValues {
		exKinds[i] = metadata.EnumValue{Value: v.Value, Label: v.Label}
	}
	metadata.RegisterEnum[schedule_exceptions.Kind](exKinds)

	statuses := make([]metadata.EnumValue, len(resource_booking.StatusValues))
	for i, v := range resource_booking.StatusValues {
		statuses[i] = metadata.EnumValue{Value: v.Value, Label: v.Label}
	}
	metadata.RegisterEnum[resource_booking.Status](statuses)
}

func bookingListViews() []registry.ListView {
	byStatus := func(key, name string, status resource_booking.Status) registry.ListView {
		return registry.ListView{Key: key, Name: name, Filters: map[string]registry.ListViewFilter{"status": {Operator: "eq", Value: status}}}
	}
	return []registry.ListView{
		byStatus("confirmed", "Подтверждённые", resource_booking.StatusConfirmed),
		byStatus("in_progress", "В работе", resource_booking.StatusInProgress),
		byStatus("draft", "Черновики", resource_booking.StatusDraft),
		byStatus("completed", "Завершённые", resource_booking.StatusCompleted),
		byStatus("cancelled", "Отменённые", resource_booking.StatusCancelled),
		byStatus("no_show", "Неявка", resource_booking.StatusNoShow),
	}
}

type scheduleShiftsRegister struct {
	information.Declared
	hold func(context.Context) (bool, error)
}

func (p scheduleShiftsRegister) Edit(ctx context.Context, original, record information.Record) error {
	if err := requireSchedulingOption(ctx, p.hold); err != nil {
		return err
	}
	if record != nil {
		r := record.(*schedule_shifts.Record)
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return apperror.NewForbidden("Нет доступа к сменам графиков работы")
		}
		if _, err := reads.ReadOne(ctx, work_schedule.Definition.Key, r.ScheduleID); err != nil {
			return err
		}
		cycleDays, found, err := (scheduling_repo.Reader{}).ScheduleCycleDays(ctx, r.ScheduleID)
		if err != nil {
			return err
		}
		if !found {
			return apperror.NewValidation("График смен не найден или помечен на удаление").WithDetail("field", "scheduleId")
		}
		if err := r.Validate(cycleDays); err != nil {
			return err
		}
	}
	return p.Declared.Edit(ctx, original, record)
}

type scheduleExceptionsRegister struct {
	information.Declared
	hold func(context.Context) (bool, error)
}

func (p scheduleExceptionsRegister) Edit(ctx context.Context, original, record information.Record) error {
	if err := requireSchedulingOption(ctx, p.hold); err != nil {
		return err
	}
	if record != nil {
		r := record.(*schedule_exceptions.Record)
		if err := r.Validate(); err != nil {
			return err
		}
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return apperror.NewForbidden("Нет доступа к исключениям графиков работы")
		}
		if !id.IsNil(r.ScheduleID) {
			if _, err := reads.ReadOne(ctx, work_schedule.Definition.Key, r.ScheduleID); err != nil {
				return err
			}
			_, found, err := (scheduling_repo.Reader{}).ScheduleCycleDays(ctx, r.ScheduleID)
			if err != nil {
				return err
			}
			if !found {
				return apperror.NewValidation("График смен не найден или помечен на удаление").WithDetail("field", "scheduleId")
			}
		}
		if !id.IsNil(r.ResourceID) {
			if _, err := reads.ReadOne(ctx, resource.Definition.Key, r.ResourceID); err != nil {
				return err
			}
			found, err := (scheduling_repo.Reader{}).ResourceExists(ctx, r.ResourceID)
			if err != nil {
				return err
			}
			if !found {
				return apperror.NewValidation("Ресурс не найден или помечен на удаление").WithDetail("field", "resourceId")
			}
		}
	}
	return p.Declared.Edit(ctx, original, record)
}

type resourceQualificationsRegister struct {
	information.Declared
	hold func(context.Context) (bool, error)
}

func (p resourceQualificationsRegister) Edit(ctx context.Context, original, record information.Record) error {
	if err := requireSchedulingOption(ctx, p.hold); err != nil {
		return err
	}
	if record != nil {
		r := record.(*resource_qualifications.Record)
		if err := r.Validate(); err != nil {
			return err
		}
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return apperror.NewForbidden("Нет доступа к квалификациям ресурсов")
		}
		if _, err := reads.ReadOne(ctx, resource.Definition.Key, r.ResourceID); err != nil {
			return err
		}
		if _, err := reads.ReadOne(ctx, qualification.Definition.Key, r.QualificationID); err != nil {
			return err
		}
		resOK, err := (scheduling_repo.Reader{}).ResourceExists(ctx, r.ResourceID)
		if err != nil {
			return err
		}
		if !resOK {
			return apperror.NewValidation("Ресурс не найден или помечен на удаление").WithDetail("field", "resourceId")
		}
		qualOK, err := (scheduling_repo.Reader{}).QualificationExists(ctx, r.QualificationID)
		if err != nil {
			return err
		}
		if !qualOK {
			return apperror.NewValidation("Квалификация не найдена или помечена на удаление").WithDetail("field", "qualificationId")
		}
	}
	return p.Declared.Edit(ctx, original, record)
}

func requireSchedulingOption(ctx context.Context, hold func(context.Context) (bool, error)) error {
	on, err := hold(ctx)
	if err != nil {
		return err
	}
	if !on {
		return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Чтобы использовать планирование ресурсов, включите опцию «"+ResourceScheduling.Label()+"»")
	}
	return nil
}

type resourceScheduleService struct {
	hold     func(context.Context) (bool, error)
	bookings *registry.AutoDocument[resource_booking.ResourceBooking, *resource_booking.ResourceBooking]
}

func (s *resourceScheduleService) availability(ctx context.Context, p resourceScheduleParams) (processing.Result, error) {
	if err := requireSchedulingOption(ctx, s.hold); err != nil {
		return processing.Result{}, err
	}
	ids := make([]id.ID, 0, len(p.Resources))
	for _, row := range p.Resources {
		ids = append(ids, row.ResourceID)
	}
	out, err := ResourceAvailability(ctx, AvailabilityQuery{
		From: p.From, To: p.To, TimeZone: p.TimeZone, OrganizationID: p.OrganizationID, Kind: p.Kind,
		ResourceIDs: ids, QualificationID: p.QualificationID, MinDurationMinutes: p.MinDurationMinutes, ExcludeBookingID: p.ExcludeBookingID,
	})
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Доступность ресурсов", out)
}

// AvailabilityQuery selects the resources and the period of ResourceAvailability.
// Empty ResourceIDs take every active resource the user may read.
type AvailabilityQuery struct {
	From, To           *time.Time
	TimeZone           string
	OrganizationID     *id.ID
	Kind               resource.Kind
	ResourceIDs        []id.ID
	QualificationID    *id.ID
	MinDurationMinutes int
	ExcludeBookingID   *id.ID
}

// ResourceAvailability is the working time, the bookings and the free windows
// of the active resources the user may read (RBAC and RLS), from From (the
// start of today) to To (a day later), at most 31 days. Bookings the user may
// not read keep their time with Restricted set and nothing else. The caller
// holds the option resource_scheduling.
func ResourceAvailability(ctx context.Context, p AvailabilityQuery) (Availability, error) {
	reader := scheduling_repo.Reader{}
	tenantLoc, err := reader.TenantLocation(ctx)
	if err != nil {
		return Availability{}, err
	}
	displayLoc, err := scheduling.ResolveLocation(strings.TrimSpace(p.TimeZone), "", tenantLoc)
	if err != nil {
		return Availability{}, err
	}

	var from, to time.Time
	if p.From != nil && !p.From.IsZero() {
		from = p.From.UTC()
	} else {
		today := types.DateOf(time.Now(), displayLoc)
		from = today.Start(displayLoc).UTC()
	}
	if p.To != nil && !p.To.IsZero() {
		to = p.To.UTC()
	} else {
		to = from.Add(24 * time.Hour)
	}
	if !to.After(from) {
		return Availability{}, apperror.NewValidation("Окончание периода должно быть позже начала").WithDetail("field", "to")
	}
	if to.Sub(from) > _maxAvailabilitySpan {
		return Availability{}, apperror.NewValidation("Период просмотра доступности не может превышать 31 день").WithDetail("field", "to")
	}
	if p.MinDurationMinutes < 0 {
		return Availability{}, apperror.NewValidation("Минимальная длительность не может быть отрицательной").WithDetail("field", "minDurationMinutes")
	}
	minDuration := time.Duration(p.MinDurationMinutes) * time.Minute

	filterResourceIDs := make([]id.ID, 0, len(p.ResourceIDs))
	for _, rid := range p.ResourceIDs {
		if !id.IsNil(rid) && !slices.Contains(filterResourceIDs, rid) {
			filterResourceIDs = append(filterResourceIDs, rid)
		}
	}

	cards, err := reader.ListResources(ctx, scheduling_repo.ResourceFilter{
		OrganizationID: p.OrganizationID,
		Kind:           p.Kind,
		ResourceIDs:    filterResourceIDs,
		OnlyActive:     true,
	})
	if err != nil {
		return Availability{}, err
	}

	// Enforce RBAC + RLS on resources.
	reads, hasReads := readaccess.FromContext(ctx)
	if hasReads {
		if _, err := reads.Require(ctx, resource.Definition.Key); err != nil {
			return Availability{}, err
		}
		if len(cards) > 0 {
			allIDs := make([]id.ID, len(cards))
			for i, c := range cards {
				allIDs[i] = c.ID
			}
			allowedRows, err := reads.ReadIDs(ctx, resource.Definition.Key, allIDs)
			if err != nil {
				return Availability{}, err
			}
			allowed := make(map[id.ID]bool, len(allowedRows))
			for _, row := range allowedRows {
				allowed[row.ID] = true
			}
			filtered := make([]scheduling_repo.ResourceCard, 0, len(allowed))
			for _, c := range cards {
				if allowed[c.ID] {
					filtered = append(filtered, c)
				}
			}
			cards = filtered
		}
	}

	if len(cards) == 0 {
		return Availability{
			From:              from,
			To:                to,
			TimeZone:          displayLoc.String(),
			Resources:         []AvailableResource{},
			CommonFreeWindows: []scheduling.Window{},
		}, nil
	}

	resIDs := make([]id.ID, len(cards))
	schedIDs := make([]id.ID, 0, len(cards))
	seenSched := make(map[id.ID]bool, len(cards))
	for i, c := range cards {
		resIDs[i] = c.ID
		if c.ScheduleID != nil && !seenSched[*c.ScheduleID] {
			seenSched[*c.ScheduleID] = true
			schedIDs = append(schedIDs, *c.ScheduleID)
		}
	}

	schedules, err := reader.Schedules(ctx, schedIDs)
	if err != nil {
		return Availability{}, err
	}
	shifts, err := reader.Shifts(ctx, schedIDs)
	if err != nil {
		return Availability{}, err
	}
	minDate := types.DateOf(from, time.UTC).AddDays(-2)
	maxDate := types.DateOf(to, time.UTC).AddDays(2)
	schedEx, err := reader.ScheduleExceptions(ctx, schedIDs, minDate, maxDate)
	if err != nil {
		return Availability{}, err
	}
	resEx, err := reader.ResourceExceptions(ctx, resIDs, minDate, maxDate)
	if err != nil {
		return Availability{}, err
	}
	qualsByRes, err := reader.Qualifications(ctx, resIDs)
	if err != nil {
		return Availability{}, err
	}

	// Collect qualification names for display (best-effort under read access).
	qualIDs := make([]id.ID, 0, len(qualsByRes)*2)
	seenQual := make(map[id.ID]bool)
	for _, list := range qualsByRes {
		for _, g := range list {
			if !seenQual[g.QualificationID] {
				seenQual[g.QualificationID] = true
				qualIDs = append(qualIDs, g.QualificationID)
			}
		}
	}
	qualNames, err := readableNames(ctx, qualification.Definition.Key, qualIDs)
	if err != nil && !apperror.IsForbidden(err) {
		return Availability{}, err
	}

	excludeID := id.Nil()
	if p.ExcludeBookingID != nil {
		excludeID = *p.ExcludeBookingID
	}
	details, err := reader.BookingDetails(ctx, resIDs, from, to, excludeID)
	if err != nil {
		return Availability{}, err
	}

	// Project readable bookings through RBAC + RLS + FLS so hidden fields/documents never leak.
	readableBookings := make(map[id.ID]readaccess.Projection)
	if hasReads && len(details) > 0 {
		bookingIDs := make([]id.ID, 0, len(details))
		seenB := make(map[id.ID]bool, len(details))
		for _, d := range details {
			if !seenB[d.BookingID] {
				seenB[d.BookingID] = true
				bookingIDs = append(bookingIDs, d.BookingID)
			}
		}
		rows, err := reads.ReadIDs(ctx, resource_booking.Definition.Key, bookingIDs)
		if err != nil && !apperror.IsForbidden(err) {
			return Availability{}, err
		}
		for _, row := range rows {
			readableBookings[row.ID] = row
		}
	}

	occupiedByRes := make(map[id.ID][]scheduling.OccupiedSlot, len(cards))
	slotsByRes := make(map[id.ID][]BookingSlot, len(cards))
	for _, d := range details {
		occupiedByRes[d.ResourceID] = append(occupiedByRes[d.ResourceID], scheduling.OccupiedSlot{
			BookingID: d.BookingID,
			StartsAt:  d.StartsAt,
			EndsAt:    d.EndsAt,
			Units:     d.Units,
		})
		slot := BookingSlot{
			StartsAt: d.StartsAt,
			EndsAt:   d.EndsAt,
			Units:    d.Units,
		}
		if !hasReads {
			slot.BookingID = d.BookingID
			slot.LineID = d.LineID
			slot.Number = d.Number
			slot.Version = d.Version
			slot.Status = d.Status
			slot.Subject = d.Subject
			slot.CustomerID = d.CustomerID
			slot.WorkOrderID = d.WorkOrderID
			slot.QualificationID = d.QualificationID
			slot.Note = d.Note
		} else if row, ok := readableBookings[d.BookingID]; ok {
			slot.BookingID = d.BookingID
			slot.LineID = d.LineID
			if v, ok := row.Fields["number"].(string); ok {
				slot.Number = v
			}
			slot.Version = d.Version
			if v, ok := row.Fields["status"].(string); ok {
				slot.Status = resource_booking.Status(v)
			} else if v, ok := row.Fields["status"].(resource_booking.Status); ok {
				slot.Status = v
			}
			if v, ok := row.Fields["subject"].(string); ok {
				slot.Subject = v
			}
			if _, ok := row.Fields["customerId"]; ok {
				slot.CustomerID = d.CustomerID
			}
			if _, ok := row.Fields["workOrderId"]; ok {
				slot.WorkOrderID = d.WorkOrderID
			}
			slot.QualificationID = d.QualificationID
			slot.Note = d.Note
		} else {
			slot.Restricted = true
		}
		slotsByRes[d.ResourceID] = append(slotsByRes[d.ResourceID], slot)
	}

	outResources := make([]AvailableResource, 0, len(cards))
	freeLists := make([][]scheduling.FreeWindow, 0, len(cards))
	for _, c := range cards {
		var schedPtr *scheduling.ScheduleSpec
		schedTZ := ""
		if c.ScheduleID != nil {
			if sc, ok := schedules[*c.ScheduleID]; ok {
				cp := sc
				schedPtr = &cp
				schedTZ = sc.TimeZone
			}
		}
		resLoc, err := scheduling.ResolveLocation(c.TimeZone, schedTZ, tenantLoc)
		if err != nil {
			return Availability{}, err
		}

		// Optional qualification filter: resource must hold the qualification on the query dates.
		grants := qualsByRes[c.ID]
		if p.QualificationID != nil && !id.IsNil(*p.QualificationID) {
			fromD := types.DateOf(from, resLoc)
			toD := types.DateOf(to.Add(-time.Nanosecond), resLoc)
			if !scheduling.HasValidQualification(grants, *p.QualificationID, fromD, toD) {
				continue
			}
		}

		var sShifts []scheduling.ShiftSpec
		var sEx []scheduling.ExceptionSpec
		if schedPtr != nil {
			sShifts = shifts[schedPtr.ID]
			sEx = schedEx[schedPtr.ID]
		}
		working := scheduling.WorkingWindows(from, to, resLoc, schedPtr, sShifts, sEx, resEx[c.ID])
		free := scheduling.FreeWindows(working, c.Capacity, occupiedByRes[c.ID], minDuration)

		qViews := make([]ResourceQualification, len(grants))
		for i, g := range grants {
			qv := ResourceQualification{
				QualificationID: g.QualificationID,
				Name:            qualNames[g.QualificationID],
				Level:           g.Level,
				Priority:        g.Priority,
			}
			if g.ValidUntil != nil {
				qv.ValidUntil = g.ValidUntil.String()
			}
			qViews[i] = qv
		}

		bookings := slotsByRes[c.ID]
		if bookings == nil {
			bookings = []BookingSlot{}
		}
		if working == nil {
			working = []scheduling.Window{}
		}
		if free == nil {
			free = []scheduling.FreeWindow{}
		}

		outResources = append(outResources, AvailableResource{
			ID:             c.ID,
			Code:           c.Code,
			Name:           c.Name,
			OrganizationID: c.OrganizationID,
			Kind:           c.Kind,
			Color:          c.Color,
			TimeZone:       resLoc.String(),
			Capacity:       c.Capacity,
			ScheduleID:     c.ScheduleID,
			Qualifications: qViews,
			WorkingWindows: working,
			Bookings:       bookings,
			FreeWindows:    free,
		})
		freeLists = append(freeLists, free)
	}

	common := scheduling.IntersectFreeWindows(freeLists, minDuration)
	if common == nil {
		common = []scheduling.Window{}
	}

	return Availability{
		From:              from,
		To:                to,
		TimeZone:          displayLoc.String(),
		Resources:         outResources,
		CommonFreeWindows: common,
	}, nil
}

func (s *resourceScheduleService) book(ctx context.Context, p resourceScheduleParams) (processing.Result, error) {
	if err := requireSchedulingOption(ctx, s.hold); err != nil {
		return processing.Result{}, err
	}
	allocs, err := buildAllocationsFromParams(p)
	if err != nil {
		return processing.Result{}, err
	}

	doc := &resource_booking.ResourceBooking{
		Document:       entity.NewDocument(),
		OrganizationID: p.OrganizationID,
		Status:         resource_booking.StatusConfirmed,
		Subject:        strings.TrimSpace(p.Subject),
		CustomerID:     p.CustomerID,
		WorkOrderID:    p.WorkOrderID,
		TimeZone:       strings.TrimSpace(p.TimeZone),
		Allocations:    allocs,
	}
	doc.SyncBounds()
	audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)

	if err := s.bookings.CreateAndPostForProcessing(ctx, ResourceSchedule, doc); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Бронирование создано", bookingActionOutputFromDoc(doc))
}

func (s *resourceScheduleService) reschedule(ctx context.Context, p resourceScheduleParams) (processing.Result, error) {
	if err := requireSchedulingOption(ctx, s.hold); err != nil {
		return processing.Result{}, err
	}
	if p.BookingID == nil || id.IsNil(*p.BookingID) {
		return processing.Result{}, apperror.NewValidation("Укажите бронирование для переноса").WithDetail("field", "bookingId")
	}

	change := resource_booking.Change{LineID: p.LineID, TargetResourceID: p.TargetResourceID, StartsAt: p.StartsAt, EndsAt: p.EndsAt, Units: p.Units, Note: p.Note}
	if len(p.Allocations) > 0 || (len(p.Resources) > 0 && change.LineID == nil && change.TargetResourceID == nil) {
		allocs, err := buildAllocationsFromParams(p)
		if err != nil {
			return processing.Result{}, err
		}
		change = resource_booking.Change{Allocations: allocs}
	}
	var updated *resource_booking.ResourceBooking
	err := s.bookings.UpdateForProcessing(ctx, ResourceSchedule, *p.BookingID, func(doc *resource_booking.ResourceBooking) error {
		if p.Version > 0 && doc.Version != p.Version {
			return apperror.NewConcurrentModification(resource_booking.Definition.Name, doc.ID)
		}
		if err := doc.Reschedule(change); err != nil {
			return err
		}
		if tz := strings.TrimSpace(p.TimeZone); tz != "" {
			doc.TimeZone = tz
		}
		if subj := strings.TrimSpace(p.Subject); subj != "" {
			doc.Subject = subj
		}
		audit.EnrichUpdatedByDirect(ctx, &doc.UpdatedBy)
		updated = doc
		return nil
	})
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Бронирование перенесено", bookingActionOutputFromDoc(updated))
}

func buildAllocationsFromParams(p resourceScheduleParams) ([]resource_booking.AllocationLine, error) {
	if len(p.Allocations) > 0 {
		out := make([]resource_booking.AllocationLine, len(p.Allocations))
		for i, a := range p.Allocations {
			units := a.Units
			if units == 0 {
				units = 1
			}
			out[i] = resource_booking.AllocationLine{
				LineID:          id.New(),
				LineNo:          i + 1,
				ResourceID:      a.ResourceID,
				QualificationID: a.QualificationID,
				StartsAt:        a.StartsAt.UTC(),
				EndsAt:          a.EndsAt.UTC(),
				Units:           units,
				Note:            strings.TrimSpace(a.Note),
			}
		}
		return out, nil
	}
	if len(p.Resources) == 0 {
		return nil, apperror.NewValidation("Выберите хотя бы один ресурс для бронирования").WithDetail("field", "resources")
	}
	if p.StartsAt == nil || p.EndsAt == nil || !p.EndsAt.After(*p.StartsAt) {
		return nil, apperror.NewValidation("Укажите корректный интервал бронирования (окончание позже начала)").WithDetail("field", "startsAt")
	}
	units := p.Units
	if units == 0 {
		units = 1
	}
	// Deduplicate resource IDs preserving input order.
	unique := make([]id.ID, 0, len(p.Resources))
	for _, row := range p.Resources {
		if !id.IsNil(row.ResourceID) && !slices.Contains(unique, row.ResourceID) {
			unique = append(unique, row.ResourceID)
		}
	}
	if len(unique) == 0 {
		return nil, apperror.NewValidation("Выберите хотя бы один ресурс для бронирования").WithDetail("field", "resources")
	}
	out := make([]resource_booking.AllocationLine, len(unique))
	for i, rid := range unique {
		out[i] = resource_booking.AllocationLine{
			LineID:          id.New(),
			LineNo:          i + 1,
			ResourceID:      rid,
			QualificationID: p.QualificationID,
			StartsAt:        p.StartsAt.UTC(),
			EndsAt:          p.EndsAt.UTC(),
			Units:           units,
			Note:            strings.TrimSpace(p.Note),
		}
	}
	return out, nil
}

func bookingActionOutputFromDoc(doc *resource_booking.ResourceBooking) bookingActionOutput {
	allocs := make([]bookingAllocationView, len(doc.Allocations))
	for i, a := range doc.Allocations {
		allocs[i] = bookingAllocationView{
			LineID:          a.LineID,
			LineNo:          a.LineNo,
			ResourceID:      a.ResourceID,
			QualificationID: a.QualificationID,
			StartsAt:        a.StartsAt,
			EndsAt:          a.EndsAt,
			Units:           a.Units,
			Note:            a.Note,
		}
	}
	return bookingActionOutput{
		BookingID:   doc.ID,
		Number:      doc.Number,
		Version:     doc.Version,
		Status:      doc.Status,
		Posted:      doc.Posted,
		Subject:     doc.Subject,
		StartsAt:    doc.StartsAt,
		EndsAt:      doc.EndsAt,
		TimeZone:    doc.TimeZone,
		Allocations: allocs,
	}
}
