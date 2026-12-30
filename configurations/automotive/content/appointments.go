package content

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/appointment"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	service "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/workshop_place"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/appointment_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/supply_status"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// ServiceAppointments is the processing «Запись в сервис»: the bays and the
// equipment of a day, the visits booked on them and what is done with a visit
// from the booking to the reception.
const ServiceAppointments = "service_appointments"

// _codeVisitExists refuses a second open booking of one estimate or work order.
const _codeVisitExists = "AUTO_APPOINTMENT_EXISTS"

const _serviceGroup = "Автосервис"

type appointmentParams struct {
	// The day.
	Date         types.Date `json:"date,omitzero" meta:"label:Дата"`
	TimeZone     string     `json:"timeZone,omitempty" meta:"label:Часовой пояс (IANA)" binding:"omitempty,max=64"`
	DepartmentID *id.ID     `json:"departmentId,omitempty" meta:"label:Подразделение,ref:department"`
	WorkshopID   *id.ID     `json:"workshopId,omitempty" meta:"label:Цех,ref:workshop,ownedBy:departmentId"`

	// What a visit is booked for and the new booking.
	RepairRequestID *id.ID          `json:"repairRequestId,omitempty" meta:"label:Заявка на ремонт,ref:repair_request"`
	WorkOrderID     *id.ID          `json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order"`
	Resources       []appointmentRe `json:"resources,omitempty" meta:"label:Пост и оборудование"`
	StartsAt        *time.Time      `json:"startsAt,omitempty" meta:"label:Начало"`
	EndsAt          *time.Time      `json:"endsAt,omitempty" meta:"label:Окончание"`
	OrganizationID  *id.ID          `json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	CustomerID      *id.ID          `json:"customerId,omitempty" meta:"label:Клиент,ref:counterparty"`
	Subject         string          `json:"subject,omitempty" meta:"label:Причина визита" binding:"omitempty,max=250"`
	ClientName      string          `json:"clientName,omitempty" meta:"label:Имя клиента" binding:"omitempty,max=200"`
	Phone           string          `json:"phone,omitempty" meta:"label:Телефон" binding:"omitempty,max=50"`
	Model           string          `json:"model,omitempty" meta:"label:Марка и модель" binding:"omitempty,max=200"`
	VehicleID       *id.ID          `json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	VehicleModelID  *id.ID          `json:"vehicleModelId,omitempty" meta:"label:Модель для подбора,ref:vehicle_model"`
	AdvisorID       *id.ID          `json:"advisorId,omitempty" meta:"label:Мастер-приёмщик,ref:employee"`

	SpecializationID *id.ID `json:"specializationId,omitempty" meta:"label:Специализация,ref:qualification"`
	EquipmentSkillID *id.ID `json:"equipmentSkillId,omitempty" meta:"label:Назначение оборудования,ref:qualification"`
	Mechanics        int    `json:"mechanics,omitempty" meta:"label:Механиков одновременно"`
	Equipment        int    `json:"equipment,omitempty" meta:"label:Единиц оборудования"`
	DurationMinutes  int    `json:"durationMinutes,omitempty" meta:"label:Длительность в минутах"`
	Days             int    `json:"days,omitempty" meta:"label:Дней поиска"`
	Split            bool   `json:"split,omitempty" meta:"label:Разрешить перерывы и смену исполнителей"`
	Proposal         string `json:"proposal,omitempty" meta:"label:Вариант" binding:"omitempty,max=64"`

	// A stored visit.
	BookingID        *id.ID `json:"bookingId,omitempty" meta:"label:Запись,ref:resource_booking"`
	Version          int    `json:"version,omitempty" meta:"label:Версия записи"`
	LineID           *id.ID `json:"lineId,omitempty" meta:"label:Строка записи,type:id"`
	TargetResourceID *id.ID `json:"targetResourceId,omitempty" meta:"label:Новый пост или оборудование,ref:resource"`
	Reason           string `json:"reason,omitempty" meta:"label:Причина отмены" binding:"omitempty,max=300"`
}

type appointmentRe struct {
	ResourceID id.ID `json:"resourceId" meta:"label:Ресурс,ref:resource"`
}

// dayView is the day of the car service.
type dayView struct {
	Date          types.Date         `json:"date"`
	From          time.Time          `json:"from"`
	To            time.Time          `json:"to"`
	TimeZone      string             `json:"timeZone"`
	Resources     []dayResource      `json:"resources"`
	Common        []windowView       `json:"commonFreeWindows"`
	Visits        []visitView        `json:"visits"`
	ExpressOrders []expressOrderView `json:"expressOrders"`
	Hidden        int                `json:"hidden"`
}

// expressOrderView is a posted work order active in the workshop without an
// active resource booking (e.g. walk-in / express reception).
type expressOrderView struct {
	WorkOrderID    id.ID      `json:"workOrderId"`
	Number         string     `json:"number"`
	Version        int        `json:"version"`
	Date           time.Time  `json:"date"`
	Status         string     `json:"status"`
	OrganizationID *id.ID     `json:"organizationId,omitempty"`
	CustomerID     *id.ID     `json:"customerId,omitempty"`
	Customer       string     `json:"customer,omitempty"`
	VehicleID      *id.ID     `json:"vehicleId,omitempty"`
	Vehicle        string     `json:"vehicle,omitempty"`
	Plate          string     `json:"plate,omitempty"`
	AdvisorID      *id.ID     `json:"advisorId,omitempty"`
	Advisor        string     `json:"advisor,omitempty"`
	DepartmentID   *id.ID     `json:"departmentId,omitempty"`
	WorkshopID     *id.ID     `json:"workshopId,omitempty"`
	Workshop       string     `json:"workshop,omitempty"`
	ServiceBayID   *id.ID     `json:"serviceBayId,omitempty"`
	ServiceBay     string     `json:"serviceBay,omitempty"`
	PromisedAt     *time.Time `json:"promisedAt,omitempty"`
	NormMinutes    int        `json:"normMinutes"`
}

type windowView struct {
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
}

// dayResource is a bay or a piece of equipment with its place and its load.
type dayResource struct {
	Resource     trade.AvailableResource `json:"resource"`
	DepartmentID *id.ID                  `json:"departmentId,omitempty"`
	WorkshopID   *id.ID                  `json:"workshopId,omitempty"`
	Workshop     string                  `json:"workshop,omitempty"`
	ServiceBayID *id.ID                  `json:"serviceBayId,omitempty"`
	ServiceBay   string                  `json:"serviceBay,omitempty"`
	WorkMinutes  int                     `json:"workMinutes"`
	BusyMinutes  int                     `json:"busyMinutes"`
}

// visitView is a booking of the day; a field the user may not read is empty.
type visitView struct {
	Mechanics        int                     `json:"mechanics"`
	Equipment        int                     `json:"equipment"`
	EquipmentSkillID *id.ID                  `json:"equipmentSkillId,omitempty"`
	SpecializationID *id.ID                  `json:"specializationId,omitempty"`
	OrganizationID   *id.ID                  `json:"organizationId,omitempty"`
	Planned          bool                    `json:"planned"`
	BookingID        id.ID                   `json:"bookingId"`
	Number           string                  `json:"number"`
	Version          int                     `json:"version"`
	Posted           bool                    `json:"posted"`
	Status           resource_booking.Status `json:"status"`
	StartsAt         time.Time               `json:"startsAt"`
	EndsAt           time.Time               `json:"endsAt"`
	Subject          string                  `json:"subject,omitempty"`
	CancelReason     string                  `json:"cancelReason,omitempty"`
	ClientName       string                  `json:"clientName,omitempty"`
	Phone            string                  `json:"phone,omitempty"`
	Model            string                  `json:"model,omitempty"`
	VehicleID        *id.ID                  `json:"vehicleId,omitempty"`
	Vehicle          string                  `json:"vehicle,omitempty"`
	Plate            string                  `json:"plate,omitempty"`
	CustomerID       *id.ID                  `json:"customerId,omitempty"`
	Customer         string                  `json:"customer,omitempty"`
	RepairRequestID  *id.ID                  `json:"repairRequestId,omitempty"`
	RepairRequest    string                  `json:"repairRequest,omitempty"`
	WorkOrderID      *id.ID                  `json:"workOrderId,omitempty"`
	WorkOrder        string                  `json:"workOrder,omitempty"`
	AdvisorID        *id.ID                  `json:"advisorId,omitempty"`
	Advisor          string                  `json:"advisor,omitempty"`
	Lines            []visitLineView         `json:"lines"`
	// The norm of the work order, or else of the estimate, and how the booked
	// time compares with it. NormSource is empty when there is no norm to read.
	NormSource    string `json:"normSource,omitempty"`
	NormMinutes   int    `json:"normMinutes"`
	BookedMinutes int    `json:"bookedMinutes"`
	FittedMinutes int    `json:"fittedMinutes"`
	NormDiffers   bool   `json:"normDiffers"`
}

type visitLineView struct {
	LineID     id.ID     `json:"lineId"`
	ResourceID id.ID     `json:"resourceId"`
	Resource   string    `json:"resource,omitempty"`
	StartsAt   time.Time `json:"startsAt"`
	EndsAt     time.Time `json:"endsAt"`
}

// visitDraft is what a new visit takes from its estimate or work order.
type visitDraft struct {
	sourceVersion   int
	OrganizationID  *id.ID `json:"organizationId,omitempty"`
	CustomerID      *id.ID `json:"customerId,omitempty"`
	RepairRequestID *id.ID `json:"repairRequestId,omitempty"`
	RepairRequest   string `json:"repairRequest,omitempty"`
	WorkOrderID     *id.ID `json:"workOrderId,omitempty"`
	WorkOrder       string `json:"workOrder,omitempty"`
	ClientName      string `json:"clientName,omitempty"`
	Phone           string `json:"phone,omitempty"`
	Model           string `json:"model,omitempty"`
	VehicleID       *id.ID `json:"vehicleId,omitempty"`
	VehicleModelID  *id.ID `json:"vehicleModelId,omitempty"`
	AdvisorID       *id.ID `json:"advisorId,omitempty"`
	DepartmentID    *id.ID `json:"departmentId,omitempty"`
	WorkshopID      *id.ID `json:"workshopId,omitempty"`
	Subject         string `json:"subject,omitempty"`
	NormMinutes     int    `json:"normMinutes"`
	FittedMinutes   int    `json:"fittedMinutes"`
	// Booked names the open booking the estimate or the work order already has.
	Booked string `json:"booked,omitempty"`
}

// visitResult is the visit after a command.
type visitResult struct {
	BookingID       id.ID                   `json:"bookingId"`
	Number          string                  `json:"number"`
	Version         int                     `json:"version"`
	Status          resource_booking.Status `json:"status"`
	StartsAt        time.Time               `json:"startsAt"`
	EndsAt          time.Time               `json:"endsAt"`
	RepairRequestID *id.ID                  `json:"repairRequestId,omitempty"`
	WorkOrderID     *id.ID                  `json:"workOrderId,omitempty"`
}

type appointments struct {
	execution           func(context.Context) (bool, error)
	supply              supply_status.Service
	service, scheduling func(context.Context) (bool, error)
	bookings            registry.DocumentOutput[resource_booking.ResourceBooking, *resource_booking.ResourceBooking]
	orders              registry.DocumentOutput[work_order.WorkOrder, *work_order.WorkOrder]
	requests            *requestDocuments
	accept              requestAcceptor
	visitOf             func(*resource_booking.ResourceBooking) *appointment.Visit
	readVisit           func(*resource_booking.ResourceBooking) appointment.Visit
	reception           func(*work_order.WorkOrder) *service.Reception
}

// registerAppointments adds the place to the base's resources, the visit to
// its bookings and the processing «Запись в сервис».
func registerAppointments(reg *registry.Registry, requests *requestDocuments, accept requestAcceptor, reception func(*work_order.WorkOrder) *service.Reception, reminders *ReminderEngine) {
	hold := registry.HoldOption(reg, AutoService)

	places := registry.Extend[resource.Resource, workshop_place.Place](Name, _serviceGroup)
	places.OnWrite(checkResourcePlace(places.Table, hold))
	reg.RegisterExtension(places)

	visits := registry.Extend[resource_booking.ResourceBooking, appointment.Visit](Name, _serviceGroup).
		Search("phone", nil).
		OnWrite(checkVisit(hold))
	if reminders != nil {
		syncBooking := func(ctx context.Context, b *resource_booking.ResourceBooking) error {
			return reminders.SyncAppointment(ctx, b.ID)
		}
		for _, ev := range []domain.HookEvent{
			domain.TransactionCreate, domain.TransactionUpdate,
			domain.TransactionPost, domain.TransactionUnpost,
			domain.TransactionSetDeletionMark, domain.TransactionClearDeletionMark,
			domain.TransactionDelete,
		} {
			visits.On(ev, syncBooking)
		}
	}
	reg.RegisterExtension(visits)

	s := &appointments{
		execution: registry.HoldOption(reg, trade.WorkExecution), supply: trade.OrderSupply(registry.HoldOption(reg, trade.WorkshopStock)),
		service: hold, scheduling: registry.HoldOption(reg, trade.ResourceScheduling),
		bookings: registry.DocumentOutputs[resource_booking.ResourceBooking](reg, AutoService),
		orders:   registry.DocumentOutputs[work_order.WorkOrder](reg, AutoService),
		requests: requests, accept: accept, visitOf: visits.Of, readVisit: visits.Read, reception: reception,
	}
	reg.RegisterProcessing(registry.Processing[appointmentParams]{
		Key: ServiceAppointments, Label: "Запись в сервис", Subsystem: "Продажи", Option: AutoService.Key(),
		Description: "Подбор поста, механиков и оборудования, монитор цеха с обеспеченностью, запись по телефону и модели, из заявки, наряда или свободной ячейки, перенос, отмена, неявка и переход в приёмку.",
		Commands: []processing.Command[appointmentParams]{
			{Key: "day", Label: "Показать день", Preview: s.day},
			{Key: "prefill", Label: "Заполнить по заявке или наряду", Preview: s.prefill},
			{Key: "suggest", Label: "Подобрать время и ресурсы", Restricted: true, Preview: s.suggest},
			{Key: "confirm", Label: "Подтвердить назначение", Restricted: true, Run: s.confirm},
			{Key: "monitor", Label: "Монитор цеха", Restricted: true, Preview: s.monitor},
			{Key: "book", Label: "Записать", Restricted: true, Run: s.book},
			{Key: "reschedule", Label: "Перенести", Restricted: true, Run: s.reschedule},
			{Key: "fit_norm", Label: "Привести к нормативу", Restricted: true, Run: s.fitNorm},
			{Key: "cancel", Label: "Отменить запись", Restricted: true, Run: s.cancel},
			{Key: "no_show", Label: "Отметить неявку", Restricted: true, Run: s.noShow},
			{Key: "receive", Label: "Принять автомобиль", Restricted: true, Run: s.receive},
			{Key: "estimate", Label: "Оформить заявку", Restricted: true, Run: s.estimate},
		},
	})
}

// checkResourcePlace checks a new or changed place of a resource and keeps one
// bay resource per bay.
func checkResourcePlace(table func() string, hold func(context.Context) (bool, error)) func(context.Context, *resource.Resource, *workshop_place.Place) error {
	return func(ctx context.Context, r *resource.Resource, p *workshop_place.Place) error {
		if p.DepartmentID == nil && p.WorkshopID == nil && p.ServiceBayID == nil {
			return nil
		}
		if err := service.CheckPlaceChain(p.DepartmentID, p.WorkshopID, p.ServiceBayID); err != nil {
			return err
		}
		stored, exists, err := vehicle_repo.Reader{}.StoredPlace(ctx, table(), r.ID)
		if err != nil {
			return err
		}
		if !exists || !samePlace(stored, *p) {
			on, err := hold(ctx)
			if err != nil {
				return err
			}
			if !on {
				return apperror.NewValidation("Чтобы указать цех или пост ресурса, включите автосервис")
			}
			if err := (vehicle_repo.Reader{}).CheckPlace(ctx, p.DepartmentID, p.WorkshopID, p.ServiceBayID); err != nil {
				return err
			}
		}
		if p.ServiceBayID == nil || r.Kind != resource.KindWorkplace || r.DeletionMark {
			return nil
		}
		if err := appointment_repo.LockKey(ctx, *p.ServiceBayID); err != nil {
			return err
		}
		name, taken, err := appointment_repo.BayTaken(ctx, *p.ServiceBayID, r.ID)
		if err != nil || !taken {
			return err
		}
		return apperror.NewValidation("Пост уже назначен ресурсу «"+name+"»").WithDetail("field", "serviceBayId")
	}
}

func samePlace(a, b workshop_place.Place) bool {
	same := func(x, y *id.ID) bool { return x == y || x != nil && y != nil && *x == *y }
	return same(a.DepartmentID, b.DepartmentID) && same(a.WorkshopID, b.WorkshopID) && same(a.ServiceBayID, b.ServiceBayID)
}

// checkVisit completes a visit from the car's card, checks what it names and
// keeps one open booking per estimate and per work order.
func checkVisit(hold func(context.Context) (bool, error)) func(context.Context, *resource_booking.ResourceBooking, *appointment.Visit) error {
	return func(ctx context.Context, b *resource_booking.ResourceBooking, v *appointment.Visit) error {
		if v.SpecializationID != nil && ctx.Value(confirmingPlan{}) == nil {
			same, err := appointment_repo.MatchesPlan(ctx, b)
			if err != nil {
				return err
			}
			if !same {
				return replanError()
			}
		}
		if v.Empty() {
			return nil
		}
		on, err := hold(ctx)
		if err != nil {
			return err
		}
		if !on && !b.Closed() {
			return apperror.NewValidation("Чтобы записать автомобиль в сервис, включите автосервис")
		}
		refs := references{}
		if !b.Closed() {
			refs.add("qualification", v.SpecializationID)
		}
		refs.add("vehicle", v.VehicleID)
		refs.add("vehicle_model", v.VehicleModelID)
		refs.add("repair_request", v.RepairRequestID())
		refs.add("employee", v.AdvisorID)
		if err := refs.check(ctx, "Проверьте доступность автомобиля, модели, заявки и мастера записи"); err != nil {
			return err
		}
		if v.VehicleID != nil && (v.Model == "" || v.VehicleModelID == nil) && vehicle_repo.Readable(ctx, "vehicle", v.VehicleID, "name", "model_id") {
			card, err := vehicle_repo.CardOf(ctx, *v.VehicleID)
			if err != nil {
				return err
			}
			if v.Model == "" {
				v.Model = card.Name
			}
			if v.VehicleModelID == nil {
				v.VehicleModelID = card.ModelID
			}
		}
		if err := v.Check(b.WorkOrderID); err != nil {
			return err
		}
		if b.DeletionMark || !appointment.Active(b.Status) {
			return nil
		}
		if reqID := v.RepairRequestID(); reqID != nil {
			if err := holdsAlone(ctx, appointment_repo.LinkRequest, *reqID, b.ID, "заявке"); err != nil {
				return err
			}
		}
		if b.WorkOrderID != nil {
			return holdsAlone(ctx, appointment_repo.LinkWorkOrder, *b.WorkOrderID, b.ID, "заказ-наряду")
		}
		return nil
	}
}

func holdsAlone(ctx context.Context, link appointment_repo.Link, object, booking id.ID, what string) error {
	if err := appointment_repo.LockKey(ctx, object); err != nil {
		return err
	}
	number, found, err := appointment_repo.ActiveVisit(ctx, link, object, booking)
	if err != nil || !found {
		return err
	}
	return apperror.NewConflict("По "+what+" уже есть запись № "+number+". Перенесите её или отмените").WithDetail("code", _codeVisitExists)
}

// enabled requires both the car service and the planning of resources.
// Called inside each command's transaction so HoldOption can take a shared lock.
func (s *appointments) enabled(ctx context.Context) error {
	for _, check := range []struct {
		hold  func(context.Context) (bool, error)
		label string
	}{{s.service, AutoService.Label()}, {s.scheduling, trade.ResourceScheduling.Label()}} {
		on, err := check.hold(ctx)
		if err != nil {
			return err
		}
		if !on {
			return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Чтобы записывать в сервис, включите опцию «"+check.label+"»")
		}
	}
	return nil
}

func (s *appointments) day(ctx context.Context, p appointmentParams) (processing.Result, error) {
	if err := s.enabled(ctx); err != nil {
		return processing.Result{}, err
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к записи в сервис")
	}
	tenantLoc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	loc := tenantLoc
	if tz := strings.TrimSpace(p.TimeZone); tz != "" {
		if loc, err = time.LoadLocation(tz); err != nil {
			return processing.Result{}, apperror.NewValidation("Укажите корректный часовой пояс IANA").WithDetail("field", "timeZone")
		}
	}
	date := p.Date
	if date.IsZero() {
		date = types.DateOf(time.Now(), loc)
	}
	from, to := date.Start(loc).UTC(), date.AddDays(1).Start(loc).UTC()
	if err := reads.RequireFields(ctx, "resource", "name", "kind", "organization_id", "department_id", "workshop_id", "service_bay_id", "schedule_id", "capacity", "time_zone"); err != nil {
		return processing.Result{}, err
	}
	view := dayView{
		Date: date, From: from, To: to, TimeZone: loc.String(),
		Resources: []dayResource{}, Common: []windowView{}, Visits: []visitView{}, ExpressOrders: []expressOrderView{},
	}

	express, hiddenExpress, err := s.expressOrders(ctx, reads, p.DepartmentID, p.WorkshopID, from, to)
	if err != nil {
		return processing.Result{}, err
	}
	view.ExpressOrders = express
	view.Hidden += hiddenExpress

	candidates, err := appointment_repo.Resources(ctx, p.DepartmentID, p.WorkshopID)
	if err != nil {
		return processing.Result{}, err
	}
	if len(candidates) == 0 {
		return processing.Output("Запись в сервис", view)
	}
	ids := make([]id.ID, len(candidates))
	byID := make(map[id.ID]appointment_repo.Resource, len(candidates))
	for i, c := range candidates {
		ids[i], byID[c.ID] = c.ID, c
	}
	calendar, err := trade.ResourceAvailability(ctx, trade.AvailabilityQuery{From: &from, To: &to, TimeZone: loc.String(), ResourceIDs: ids})
	if err != nil {
		return processing.Result{}, err
	}
	view.From, view.To = calendar.From, calendar.To
	for _, w := range calendar.CommonFreeWindows {
		view.Common = append(view.Common, windowView{StartsAt: w.StartsAt, EndsAt: w.EndsAt})
	}
	var workshops, bays []id.ID
	shown := make([]id.ID, 0, len(calendar.Resources))
	for _, r := range calendar.Resources {
		c := byID[r.ID]
		shown = append(shown, r.ID)
		if c.WorkshopID != nil {
			workshops = append(workshops, *c.WorkshopID)
		}
		if c.ServiceBayID != nil {
			bays = append(bays, *c.ServiceBayID)
		}
	}
	workshopNames, err := readableNames(ctx, reads, "workshop", workshops)
	if err != nil {
		return processing.Result{}, err
	}
	bayNames, err := readableNames(ctx, reads, "service_bay", bays)
	if err != nil {
		return processing.Result{}, err
	}
	resourceNames := make(map[id.ID]string, len(calendar.Resources))
	showTeam := reads.RequireFields(ctx, "resource_booking", "allocations.resource_id", "allocations.starts_at", "allocations.ends_at", "status", "posted") == nil
	for _, r := range calendar.Resources {
		c := byID[r.ID]
		slots := make([]appointment.Slot, len(r.Bookings))
		for i, b := range r.Bookings {
			// Only the scoped visit projection supplies references and contact fields.
			r.Bookings[i].WorkOrderID = nil
			r.Bookings[i].CustomerID = nil
			r.Bookings[i].Note = ""
			r.Bookings[i].Subject = ""
			r.Bookings[i].QualificationID = nil
			if !showTeam {
				r.Bookings[i] = trade.BookingSlot{StartsAt: b.StartsAt, EndsAt: b.EndsAt, Units: b.Units, Restricted: true}
			}
			slots[i] = appointment.Slot{StartsAt: b.StartsAt, EndsAt: b.EndsAt, Units: b.Units}
		}
		work, busy := appointment.Load(r.WorkingWindows, r.Capacity, slots)
		row := dayResource{Resource: r, DepartmentID: c.DepartmentID, WorkshopID: c.WorkshopID, ServiceBayID: c.ServiceBayID,
			WorkMinutes: int(work / time.Minute), BusyMinutes: int(busy / time.Minute)}
		if c.WorkshopID != nil {
			row.Workshop = workshopNames[*c.WorkshopID]
		}
		if c.ServiceBayID != nil {
			row.ServiceBay = bayNames[*c.ServiceBayID]
		}
		resourceNames[r.ID] = r.Name
		view.Resources = append(view.Resources, row)
	}
	if !showTeam {
		return processing.Output("Запись в сервис", view)
	}
	var hiddenVisits int
	if view.Visits, hiddenVisits, err = s.visits(ctx, reads, shown, resourceNames, from, to); err != nil {
		return processing.Result{}, err
	}
	view.Hidden += hiddenVisits
	return processing.Output("Запись в сервис", view)
}

// expressOrders returns unbooked shop-floor work orders authorized under the
// caller's RBAC, RLS, and FLS policies.
func (s *appointments) expressOrders(ctx context.Context, reads *readaccess.Service, department, workshop *id.ID, from, to time.Time) ([]expressOrderView, int, error) {
	if reads.RequireFields(ctx, work_order.Definition.Key, "number", "status", "organization_id", "posted", "date") != nil {
		return []expressOrderView{}, 0, nil
	}
	stored, err := appointment_repo.ExpressWorkOrders(ctx, from, to, department, workshop)
	if err != nil || len(stored) == 0 {
		return []expressOrderView{}, 0, err
	}
	keys := make([]id.ID, len(stored))
	for i, o := range stored {
		keys[i] = o.WorkOrderID
	}
	rows, err := reads.ReadIDs(ctx, work_order.Definition.Key, keys)
	if err != nil && !apperror.IsForbidden(err) {
		return nil, 0, err
	}
	readable := make(map[id.ID]readaccess.Projection, len(rows))
	for _, row := range rows {
		readable[row.ID] = row
	}
	policy := security.GetFieldPolicy(ctx, work_order.Definition.Key, "read")
	sees := func(column string) bool { return policy == nil || policy.IsFieldAllowed(column) }

	var vehicles, customers, advisors, workshops, bays []id.ID
	for _, o := range stored {
		if _, ok := readable[o.WorkOrderID]; !ok {
			continue
		}
		cust := o.CustomerID
		appendRef(&vehicles, o.VehicleID, sees("vehicle_id"))
		appendRef(&customers, &cust, sees("customer_id"))
		appendRef(&advisors, o.AdvisorID, sees("advisor_id"))
		appendRef(&workshops, o.WorkshopID, sees("workshop_id"))
		appendRef(&bays, o.ServiceBayID, sees("service_bay_id"))
	}
	cars, err := readableRows(ctx, reads, "vehicle", vehicles)
	if err != nil {
		return nil, 0, err
	}
	clientNames, err := readableNames(ctx, reads, "counterparty", customers)
	if err != nil {
		return nil, 0, err
	}
	advisorNames, err := readableNames(ctx, reads, "employee", advisors)
	if err != nil {
		return nil, 0, err
	}
	workshopNames, err := readableNames(ctx, reads, "workshop", workshops)
	if err != nil {
		return nil, 0, err
	}
	bayNames, err := readableNames(ctx, reads, "service_bay", bays)
	if err != nil {
		return nil, 0, err
	}
	norms, err := s.norms(ctx, reads, readable, nil)
	if err != nil {
		return nil, 0, err
	}

	out := make([]expressOrderView, 0, len(readable))
	hidden := 0
	for _, o := range stored {
		row, ok := readable[o.WorkOrderID]
		if !ok {
			hidden++
			continue
		}
		view := expressOrderView{
			WorkOrderID: o.WorkOrderID,
			Number:      text(row, "number"),
			Version:     o.Version,
			Date:        o.Date.UTC(),
			Status:      o.Status,
		}
		if o.OrganizationID != nil && sees("organization_id") {
			view.OrganizationID = o.OrganizationID
		}
		if !id.IsNil(o.CustomerID) && sees("customer_id") {
			cust := o.CustomerID
			view.CustomerID, view.Customer = &cust, clientNames[cust]
		}
		if o.VehicleID != nil && sees("vehicle_id") {
			view.VehicleID = o.VehicleID
			if car, ok := cars[*o.VehicleID]; ok {
				view.Vehicle, view.Plate = text(car, "name"), text(car, "plate")
			}
		}
		if o.AdvisorID != nil && sees("advisor_id") {
			view.AdvisorID, view.Advisor = o.AdvisorID, advisorNames[*o.AdvisorID]
		}
		if o.DepartmentID != nil && sees("department_id") {
			view.DepartmentID = o.DepartmentID
		}
		if o.WorkshopID != nil && sees("workshop_id") {
			view.WorkshopID, view.Workshop = o.WorkshopID, workshopNames[*o.WorkshopID]
		}
		if o.ServiceBayID != nil && sees("service_bay_id") {
			view.ServiceBayID, view.ServiceBay = o.ServiceBayID, bayNames[*o.ServiceBayID]
		}
		if o.PromisedAt != nil && sees("promised_at") {
			promised := o.PromisedAt.UTC()
			view.PromisedAt = &promised
		}
		if norm, ok := norms[o.WorkOrderID]; ok {
			view.NormMinutes = int(norm / time.Minute)
		}
		out = append(out, view)
	}
	return out, hidden, nil
}

// visits are the bookings of the day the user may read, with the fields the
// user may see, and how many are hidden.
func (s *appointments) visits(ctx context.Context, reads *readaccess.Service, resources []id.ID, names map[id.ID]string, from, to time.Time) ([]visitView, int, error) {
	stored, err := appointment_repo.Visits(ctx, resources, from, to)
	if err != nil || len(stored) == 0 {
		return []visitView{}, 0, err
	}
	keys := make([]id.ID, len(stored))
	for i, v := range stored {
		keys[i] = v.BookingID
	}
	rows, err := reads.ReadIDs(ctx, resource_booking.Definition.Key, keys)
	if err != nil && !apperror.IsForbidden(err) {
		return nil, 0, err
	}
	readable := make(map[id.ID]readaccess.Projection, len(rows))
	for _, row := range rows {
		readable[row.ID] = row
	}
	policy := security.GetFieldPolicy(ctx, resource_booking.Definition.Key, "read")
	sees := func(column string) bool { return policy == nil || policy.IsFieldAllowed(column) }

	var vehicles, customers, requests, orders, advisors []id.ID
	for _, v := range stored {
		if _, ok := readable[v.BookingID]; !ok {
			continue
		}
		appendRef(&vehicles, v.VehicleID, sees("vehicle_id"))
		appendRef(&customers, v.CustomerID, sees("customer_id"))
		appendRef(&requests, v.RepairRequestID(), sees("repair_request"))
		appendRef(&orders, v.WorkOrderID, sees("work_order_id"))
		appendRef(&advisors, v.AdvisorID, sees("advisor_id"))
	}
	cars, err := readableRows(ctx, reads, "vehicle", vehicles)
	if err != nil {
		return nil, 0, err
	}
	clientNames, err := readableNames(ctx, reads, "counterparty", customers)
	if err != nil {
		return nil, 0, err
	}
	advisorNames, err := readableNames(ctx, reads, "employee", advisors)
	if err != nil {
		return nil, 0, err
	}
	requestRows, err := readableRows(ctx, reads, request.Definition.Key, requests)
	if err != nil {
		return nil, 0, err
	}
	orderRows, err := readableRows(ctx, reads, work_order.Definition.Key, orders)
	if err != nil {
		return nil, 0, err
	}
	norms, err := s.norms(ctx, reads, orderRows, requestRows)
	if err != nil {
		return nil, 0, err
	}

	out := make([]visitView, 0, len(stored))
	hidden := 0
	for _, v := range stored {
		row, ok := readable[v.BookingID]
		if !ok {
			hidden++
			continue
		}
		view := visitView{BookingID: v.BookingID, Number: text(row, "number"), Version: v.Version, Posted: v.Posted, Status: v.Status,
			StartsAt: v.StartsAt.UTC(), EndsAt: v.EndsAt.UTC(), Subject: text(row, "subject"), CancelReason: text(row, "cancelReason"),
			Lines: make([]visitLineView, 0, len(v.Lines))}
		view.Planned = v.SpecializationID != nil
		if sees("specialization_id") {
			view.SpecializationID = v.SpecializationID
		}
		if sees("organization_id") {
			view.OrganizationID = &v.OrganizationID
		}
		if sees("client_name") {
			view.ClientName = v.ClientName
		}
		if sees("phone") {
			view.Phone = v.Phone
		}
		if sees("model") {
			view.Model = v.Model
		}
		if v.VehicleID != nil && sees("vehicle_id") {
			view.VehicleID = v.VehicleID
			if car, ok := cars[*v.VehicleID]; ok {
				view.Vehicle, view.Plate = text(car, "name"), text(car, "plate")
			}
		}
		if v.CustomerID != nil && sees("customer_id") {
			view.CustomerID, view.Customer = v.CustomerID, clientNames[*v.CustomerID]
		}
		if v.AdvisorID != nil && sees("advisor_id") {
			view.AdvisorID, view.Advisor = v.AdvisorID, advisorNames[*v.AdvisorID]
		}
		if reqID := v.RepairRequestID(); reqID != nil && sees("repair_request") {
			if r, ok := requestRows[*reqID]; ok {
				view.RepairRequestID = reqID
				view.RepairRequest = text(r, "number")
			}
		}
		if v.WorkOrderID != nil && sees("work_order_id") {
			if o, ok := orderRows[*v.WorkOrderID]; ok {
				view.WorkOrderID = v.WorkOrderID
				view.WorkOrder = text(o, "number")
			}
		}
		// The subject can contain the number or the reasons copied from the source.
		if v.WorkOrderID != nil && view.WorkOrder == "" || v.RepairRequestID() != nil && view.RepairRequest == "" {
			view.Subject = ""
		}
		windows := make([]scheduling.Window, 0, len(v.Lines))
		for _, l := range v.Lines {
			if names[l.ResourceID] == "" {
				continue
			}
			if l.StartsAt.Equal(v.StartsAt) {
				switch l.Kind {
				case resource.KindEmployee:
					view.Mechanics++
				case resource.KindEquipment:
					view.Equipment++
					if policy == nil || policy.IsTablePartFieldAllowed("allocations", "qualification_id") {
						view.EquipmentSkillID = l.QualificationID
					}
				}
			}
			windows = append(windows, scheduling.Window{StartsAt: l.StartsAt, EndsAt: l.EndsAt})
			view.Lines = append(view.Lines, visitLineView{LineID: l.LineID, ResourceID: l.ResourceID, Resource: names[l.ResourceID], StartsAt: l.StartsAt.UTC(), EndsAt: l.EndsAt.UTC()})
		}
		var booked time.Duration
		for _, w := range scheduling.MergeWindows(windows) {
			booked += w.EndsAt.Sub(w.StartsAt)
		}
		view.BookedMinutes = int(booked / time.Minute)
		source, norm := normFor(norms, view.WorkOrderID, view.RepairRequestID)
		if source != "" {
			view.NormSource, view.NormMinutes = source, int(norm/time.Minute)
			view.FittedMinutes = int(appointment.Fitted(norm) / time.Minute)
			view.NormDiffers = appointment.Differs(norm, booked)
		}
		out = append(out, view)
	}
	return out, hidden, nil
}

// norms are the norms of the readable work orders and estimates whose works
// the user may read.
func (s *appointments) norms(ctx context.Context, reads *readaccess.Service, orders, requests map[id.ID]readaccess.Projection) (map[id.ID]time.Duration, error) {
	var orderIDs, requestIDs []id.ID
	if reads.RequireFields(ctx, work_order.Definition.Key, "works.time_norm", "works.quantity") == nil {
		for key := range orders {
			orderIDs = append(orderIDs, key)
		}
	}
	if reads.RequireFields(ctx, request.Definition.Key, "lines.time_norm", "lines.quantity", "lines.decision") == nil {
		for key := range requests {
			requestIDs = append(requestIDs, key)
		}
	}
	lines, err := appointment_repo.Norms(ctx, orderIDs, requestIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]time.Duration, len(orderIDs)+len(requestIDs))
	for _, key := range slices.Concat(orderIDs, requestIDs) {
		out[key] = appointment.Norm(lines[key])
	}
	return out, nil
}

// normFor is the norm of the work order, or else of the estimate.
func normFor(norms map[id.ID]time.Duration, order, req *id.ID) (string, time.Duration) {
	if order != nil {
		if norm, ok := norms[*order]; ok {
			return "work_order", norm
		}
	}
	if req != nil {
		if norm, ok := norms[*req]; ok {
			return "repair_request", norm
		}
	}
	return "", 0
}

func appendRef(list *[]id.ID, ref *id.ID, visible bool) {
	if ref != nil && visible && !slices.Contains(*list, *ref) {
		*list = append(*list, *ref)
	}
}

// readableRows are the rows the user may read, by ID.
func readableRows(ctx context.Context, reads *readaccess.Service, key string, ids []id.ID) (map[id.ID]readaccess.Projection, error) {
	out := make(map[id.ID]readaccess.Projection, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := reads.ReadIDs(ctx, key, ids)
	if err != nil && !apperror.IsForbidden(err) {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}

func text(row readaccess.Projection, field string) string {
	switch v := row.Fields[field].(type) {
	case string:
		return v
	case resource_booking.Status:
		return string(v)
	}
	return ""
}

// prefill is what a new visit takes from its estimate or work order.
func (s *appointments) prefill(ctx context.Context, p appointmentParams) (processing.Result, error) {
	if err := s.enabled(ctx); err != nil {
		return processing.Result{}, err
	}
	draft, err := s.draft(ctx, p)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Запись по документу", draft)
}

func (s *appointments) draft(ctx context.Context, p appointmentParams) (visitDraft, error) {
	return s.source(ctx, p, false)
}
func (s *appointments) source(ctx context.Context, p appointmentParams, lock bool) (visitDraft, error) {
	var d visitDraft
	switch {
	case p.WorkOrderID != nil:
		o, err := s.orders.ReadForProcessing(ctx, ServiceAppointments, *p.WorkOrderID, lock)
		if err != nil {
			return d, err
		}
		if o.DeletionMark || !request.OpenForWork(o.Status) {
			return d, apperror.NewConflict("Заказ-наряд № " + o.Number + " уже выполнен или отменён")
		}
		visit := s.reception(o)
		customer := o.CustomerID
		d = visitDraft{sourceVersion: o.Version, OrganizationID: o.OrganizationID, CustomerID: &customer, WorkOrderID: &o.ID, WorkOrder: o.Number,
			VehicleID: visit.VehicleID, AdvisorID: visit.AdvisorID, DepartmentID: visit.DepartmentID, WorkshopID: visit.WorkshopID,
			Subject: "Заказ-наряд № " + o.Number}
		if visit.RepairRequest.Type == request.Definition.Name {
			key := visit.RepairRequest.ID
			d.RepairRequestID = &key
		}
		if vehicle_repo.Readable(ctx, "counterparty", &customer, "name", "phone") {
			if d.ClientName, d.Phone, err = vehicle_repo.Contact(ctx, customer); err != nil {
				return d, err
			}
		}
		lines := make([]appointment.NormLine, len(o.Works))
		for i, w := range o.Works {
			lines[i] = appointment.NormLine{TimeNorm: w.TimeNorm, Quantity: w.Quantity}
		}
		d.setNorm(appointment.Norm(lines))
	case p.RepairRequestID != nil:
		r, err := s.requests.ReadForProcessing(ctx, ServiceAppointments, *p.RepairRequestID, lock)
		if err != nil {
			return d, err
		}
		if r.DeletionMark {
			return d, apperror.NewConflict("Заявка № " + r.Number + " помечена на удаление")
		}
		d = visitDraft{sourceVersion: r.Version, OrganizationID: r.OrganizationID, RepairRequestID: &r.ID, RepairRequest: r.Number,
			ClientName: r.ClientName, Phone: r.Phone, Model: r.Model, VehicleID: r.VehicleID, VehicleModelID: r.ModelID,
			AdvisorID: r.AdvisorID, DepartmentID: r.DepartmentID, WorkshopID: r.WorkshopID, Subject: reasonsText(ctx, r)}
		order, err := vehicle_repo.OrderForRequest(ctx, r.ID)
		if err != nil {
			return d, err
		}
		if !id.IsNil(order) {
			if !vehicle_repo.Readable(ctx, "work_order", &order, "number") {
				return d, apperror.NewForbidden("Нет доступа к связанному заказ-наряду")
			}
			d.WorkOrderID = &order
		}
		lines := make([]appointment.NormLine, 0, len(r.Lines))
		for _, l := range r.Lines {
			if l.Decision != request.Declined && l.Decision != request.Deferred {
				lines = append(lines, appointment.NormLine{TimeNorm: l.TimeNorm, Quantity: l.Quantity})
			}
		}
		d.setNorm(appointment.Norm(lines))
	default:
		return d, apperror.NewValidation("Выберите заявку на ремонт или заказ-наряд")
	}
	var number string
	var found bool
	var err error
	if d.WorkOrderID != nil {
		number, found, err = appointment_repo.ActiveVisit(ctx, appointment_repo.LinkWorkOrder, *d.WorkOrderID, id.Nil())
	}
	if !found && err == nil && d.RepairRequestID != nil {
		number, found, err = appointment_repo.ActiveVisit(ctx, appointment_repo.LinkRequest, *d.RepairRequestID, id.Nil())
	}
	if found {
		d.Booked = number
	}
	return d, err
}

func (d *visitDraft) setNorm(norm time.Duration) {
	d.NormMinutes = int(norm / time.Minute)
	d.FittedMinutes = int(appointment.Fitted(norm) / time.Minute)
}

// reasonsText is what the client has come with, for the booking's subject.
func reasonsText(ctx context.Context, r *request.RepairRequest) string {
	var named []id.ID
	for _, v := range r.Reasons {
		if v.ReasonID != nil {
			named = append(named, *v.ReasonID)
		}
	}
	names := map[id.ID]string{}
	if reads, ok := readaccess.FromContext(ctx); ok {
		names, _ = readableNames(ctx, reads, "repair_reason", named)
	}
	parts := make([]string, 0, len(r.Reasons))
	for _, v := range r.Reasons {
		label := v.Complaint
		if v.ReasonID != nil {
			label = joinText(names[*v.ReasonID], v.Complaint)
		}
		if label != "" {
			parts = append(parts, label)
		}
	}
	subject := strings.Join(parts, "; ")
	if runes := []rune(subject); len(runes) > 250 {
		subject = string(runes[:249]) + "…"
	}
	return subject
}

func (s *appointments) book(ctx context.Context, p appointmentParams) (processing.Result, error) {
	if err := s.enabled(ctx); err != nil {
		return processing.Result{}, err
	}
	var d visitDraft
	if p.RepairRequestID != nil || p.WorkOrderID != nil {
		var err error
		if d, err = s.draft(ctx, p); err != nil {
			return processing.Result{}, err
		}
	}
	if p.StartsAt == nil || p.EndsAt == nil || !p.EndsAt.After(*p.StartsAt) {
		return processing.Result{}, apperror.NewValidation("Укажите время записи: окончание позже начала").WithDetail("field", "endsAt")
	}
	resources := make([]id.ID, 0, len(p.Resources))
	for _, row := range p.Resources {
		if !id.IsNil(row.ResourceID) && !slices.Contains(resources, row.ResourceID) {
			resources = append(resources, row.ResourceID)
		}
	}
	if len(resources) == 0 {
		return processing.Result{}, apperror.NewValidation("Выберите пост или оборудование").WithDetail("field", "resources")
	}
	lines := make([]resource_booking.AllocationLine, len(resources))
	for i, key := range resources {
		lines[i] = resource_booking.AllocationLine{LineID: id.New(), LineNo: i + 1, ResourceID: key, StartsAt: p.StartsAt.UTC(), EndsAt: p.EndsAt.UTC(), Units: 1}
	}
	return s.createVisit(ctx, p, d, lines, nil)
}
func (s *appointments) createVisit(ctx context.Context, p appointmentParams, d visitDraft, lines []resource_booking.AllocationLine, skill *id.ID) (processing.Result, error) {
	doc := &resource_booking.ResourceBooking{
		Document: entity.NewDocument(), OrganizationID: first(p.OrganizationID, d.OrganizationID), Status: resource_booking.StatusConfirmed,
		Subject: firstText(p.Subject, d.Subject), CustomerID: first(d.CustomerID, p.CustomerID), WorkOrderID: d.WorkOrderID,
		TimeZone: strings.TrimSpace(p.TimeZone), Allocations: lines,
	}
	visitVal := appointment.Visit{SpecializationID: skill,
		ClientName: firstText(p.ClientName, d.ClientName), Phone: firstText(p.Phone, d.Phone), Model: firstText(p.Model, d.Model),
		VehicleID: first(d.VehicleID, p.VehicleID), VehicleModelID: first(d.VehicleModelID, p.VehicleModelID),
		AdvisorID: first(p.AdvisorID, d.AdvisorID),
	}
	if d.RepairRequestID != nil {
		visitVal.RepairRequest = entity.NewTypedRef(request.Definition.Name, *d.RepairRequestID)
	}
	if err := visitVal.Check(doc.WorkOrderID); err != nil {
		return processing.Result{}, err
	}
	*s.visitOf(doc) = visitVal
	doc.SyncBounds()
	audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
	if err := s.bookings.CreateAndPostForProcessing(ctx, ServiceAppointments, doc); err != nil {
		return processing.Result{}, err
	}
	return s.result(ctx, "Автомобиль записан", doc)
}

func first(values ...*id.ID) *id.ID {
	for _, v := range values {
		if v != nil && !id.IsNil(*v) {
			return v
		}
	}
	return nil
}

func firstText(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func (s *appointments) result(ctx context.Context, message string, doc *resource_booking.ResourceBooking) (processing.Result, error) {
	req, order := s.readVisit(doc).RepairRequestID(), doc.WorkOrderID
	reads, ok := readaccess.FromContext(ctx)
	if !ok || reads.RequireFields(ctx, "resource_booking", "repair_request") != nil || !vehicle_repo.Readable(ctx, "repair_request", req, "number") {
		req = nil
	}
	if !ok || reads.RequireFields(ctx, "resource_booking", "work_order_id") != nil || !vehicle_repo.Readable(ctx, "work_order", order, "number") {
		order = nil
	}
	return processing.Output(message, visitResult{BookingID: doc.ID, Number: doc.Number, Version: doc.Version, Status: doc.Status,
		StartsAt: doc.StartsAt.UTC(), EndsAt: doc.EndsAt.UTC(), RepairRequestID: req, WorkOrderID: order})
}

// change locks the booking, checks the version the user has seen and saves
// what edit does; a posted booking is checked anew by the base.
func (s *appointments) change(ctx context.Context, p appointmentParams, message string, edit func(*resource_booking.ResourceBooking) error) (processing.Result, error) {
	if err := s.enabled(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.BookingID == nil || id.IsNil(*p.BookingID) {
		return processing.Result{}, apperror.NewValidation("Выберите запись").WithDetail("field", "bookingId")
	}
	var saved *resource_booking.ResourceBooking
	err := s.bookings.UpdateForProcessing(ctx, ServiceAppointments, *p.BookingID, func(doc *resource_booking.ResourceBooking) error {
		if p.Version > 0 && doc.Version != p.Version {
			return apperror.NewConcurrentModification(resource_booking.Definition.Name, doc.ID)
		}
		if doc.DeletionMark {
			return apperror.NewConflict("Запись № " + doc.Number + " помечена на удаление")
		}
		if err := edit(doc); err != nil {
			return err
		}
		audit.EnrichUpdatedByDirect(ctx, &doc.UpdatedBy)
		saved = doc
		return nil
	})
	if err != nil {
		return processing.Result{}, err
	}
	return s.result(ctx, message, saved)
}

// reschedule moves the visit: every line takes the new time, the line moved
// to another bay or equipment changes its resource.
func (s *appointments) reschedule(ctx context.Context, p appointmentParams) (processing.Result, error) {
	return s.change(ctx, p, "Запись перенесена", func(doc *resource_booking.ResourceBooking) error {
		if s.readVisit(doc).SpecializationID != nil {
			return replanError()
		}
		if p.TargetResourceID != nil && !id.IsNil(*p.TargetResourceID) {
			if err := doc.Reschedule(resource_booking.Change{LineID: p.LineID, TargetResourceID: p.TargetResourceID}); err != nil {
				return err
			}
		} else if p.StartsAt == nil {
			return apperror.NewValidation("Укажите новое время или пост").WithDetail("field", "startsAt")
		}
		if p.StartsAt != nil || p.EndsAt != nil {
			return doc.Reschedule(resource_booking.Change{StartsAt: p.StartsAt, EndsAt: p.EndsAt})
		}
		return nil
	})
}

// fitNorm makes the visit as long as the norm of its works, from its start.
func (s *appointments) fitNorm(ctx context.Context, p appointmentParams) (processing.Result, error) {
	return s.change(ctx, p, "Длительность записи приведена к нормативу", func(doc *resource_booking.ResourceBooking) error {
		if s.readVisit(doc).SpecializationID != nil {
			return replanError()
		}
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return apperror.NewForbidden("Нет доступа к нормативу работ")
		}
		v := s.readVisit(doc)
		var orders, requests map[id.ID]readaccess.Projection
		var err error
		if doc.WorkOrderID != nil {
			if orders, err = readableRows(ctx, reads, work_order.Definition.Key, []id.ID{*doc.WorkOrderID}); err != nil {
				return err
			}
		}
		reqID := v.RepairRequestID()
		if reqID != nil {
			if requests, err = readableRows(ctx, reads, request.Definition.Key, []id.ID{*reqID}); err != nil {
				return err
			}
		}
		norms, err := s.norms(ctx, reads, orders, requests)
		if err != nil {
			return err
		}
		_, norm := normFor(norms, doc.WorkOrderID, reqID)
		if norm <= 0 {
			return apperror.NewValidation("У работ записи нет норматива времени")
		}
		start := doc.StartsAt
		end := start.Add(appointment.Fitted(norm))
		return doc.Reschedule(resource_booking.Change{StartsAt: &start, EndsAt: &end})
	})
}

func (s *appointments) cancel(ctx context.Context, p appointmentParams) (processing.Result, error) {
	reason := strings.TrimSpace(p.Reason)
	if reason == "" {
		return processing.Result{}, apperror.NewValidation("Укажите причину отмены").WithDetail("field", "reason")
	}
	return s.change(ctx, p, "Запись отменена", func(doc *resource_booking.ResourceBooking) error {
		if doc.Status == resource_booking.StatusCompleted || doc.Status == resource_booking.StatusNoShow {
			return apperror.NewConflict("Запись № " + doc.Number + " уже закрыта")
		}
		doc.Status, doc.CancelReason = resource_booking.StatusCancelled, reason
		return nil
	})
}

// noShow records that the client has not come: once the visit has begun.
func (s *appointments) noShow(ctx context.Context, p appointmentParams) (processing.Result, error) {
	return s.change(ctx, p, "Отмечена неявка", func(doc *resource_booking.ResourceBooking) error {
		if doc.Status != resource_booking.StatusConfirmed {
			return apperror.NewConflict("Неявку можно отметить только у подтверждённой записи, которая ещё не принята")
		}
		if time.Now().Before(doc.StartsAt) {
			return apperror.NewValidation("Неявку можно отметить после начала записи")
		}
		doc.Status = resource_booking.StatusNoShow
		return nil
	})
}

// receive takes the car in: the visit's work order, the order of its
// estimate or a new work order with the visit's car and bay. The booking is
// then in progress and names the order.
func (s *appointments) receive(ctx context.Context, p appointmentParams) (processing.Result, error) {
	return s.change(ctx, p, "Автомобиль принят", func(doc *resource_booking.ResourceBooking) error {
		if doc.Status != resource_booking.StatusConfirmed && doc.Status != resource_booking.StatusInProgress {
			return apperror.NewConflict("Принять можно только подтверждённую запись")
		}
		v := s.visitOf(doc)
		if doc.WorkOrderID != nil && !vehicle_repo.Readable(ctx, "work_order", doc.WorkOrderID, "number") {
			return apperror.NewForbidden("Нет доступа к связанному заказ-наряду")
		}
		if doc.WorkOrderID == nil {
			order, err := s.orderFor(ctx, p, doc, v)
			if err != nil {
				return err
			}
			doc.WorkOrderID = &order
		}
		if doc.CustomerID == nil {
			doc.CustomerID = p.CustomerID
		}
		if v.VehicleID == nil {
			v.VehicleID = p.VehicleID
		}
		doc.Status = resource_booking.StatusInProgress
		return nil
	})
}

func (s *appointments) orderFor(ctx context.Context, p appointmentParams, doc *resource_booking.ResourceBooking, v *appointment.Visit) (id.ID, error) {
	car := first(v.VehicleID, p.VehicleID)
	if reqID := v.RepairRequestID(); reqID != nil {
		r, err := s.requests.ReadForProcessing(ctx, ServiceAppointments, *reqID, false)
		if err != nil {
			return id.Nil(), err
		}
		reception := request.Reception{RequestID: r.ID, Version: r.Version}
		if customer := first(p.CustomerID, doc.CustomerID); customer != nil {
			reception.CustomerID = *customer
		}
		if car != nil {
			reception.VehicleID = *car
		}
		return s.accept(ctx, ServiceAppointments, reception)
	}
	customer := first(p.CustomerID, doc.CustomerID)
	if customer == nil {
		return id.Nil(), apperror.NewValidation("Выберите клиента для заказ-наряда").WithDetail("field", "customerId")
	}
	currency, err := catalog_repo.AccountingCurrency(ctx)
	if err != nil {
		return id.Nil(), apperror.NewValidation("Настройте базовую валюту, чтобы оформить заказ-наряд")
	}
	o := &work_order.WorkOrder{Document: entity.NewDocument(), OrganizationID: doc.OrganizationID, CustomerID: *customer,
		CurrencyID: currency.ID, ResponsibleID: v.AdvisorID}
	o.Description = doc.Subject
	end := doc.EndsAt
	visit := service.Reception{VehicleID: car, AdvisorID: v.AdvisorID, PromisedAt: &end}
	place, err := s.placeOf(ctx, doc)
	if err != nil {
		return id.Nil(), err
	}
	visit.DepartmentID, visit.WorkshopID, visit.ServiceBayID = place.DepartmentID, place.WorkshopID, place.ServiceBayID
	*s.reception(o) = visit
	audit.EnrichCreatedByDirect(ctx, &o.CreatedBy, &o.UpdatedBy)
	if err := s.orders.CreateDraftForProcessing(ctx, ServiceAppointments, o); err != nil {
		return id.Nil(), err
	}
	return o.ID, nil
}

// placeOf is the place of the visit's bay, or of its first resource that has one.
func (s *appointments) placeOf(ctx context.Context, doc *resource_booking.ResourceBooking) (workshop_place.Place, error) {
	ids := make([]id.ID, len(doc.Allocations))
	for i, a := range doc.Allocations {
		ids[i] = a.ResourceID
	}
	places, err := appointment_repo.Places(ctx, ids)
	if err != nil {
		return workshop_place.Place{}, err
	}
	var found workshop_place.Place
	for _, key := range ids {
		p, ok := places[key]
		if !ok {
			continue
		}
		if p.ServiceBayID != nil {
			return p, nil
		}
		if found.DepartmentID == nil {
			found = p
		}
	}
	return found, nil
}

// estimate opens the estimate of a visit booked without one.
func (s *appointments) estimate(ctx context.Context, p appointmentParams) (processing.Result, error) {
	return s.change(ctx, p, "Заявка на ремонт оформлена", func(doc *resource_booking.ResourceBooking) error {
		v := s.visitOf(doc)
		if !v.RepairRequest.IsZero() {
			return nil
		}
		if doc.Closed() {
			return apperror.NewConflict("Запись № " + doc.Number + " уже закрыта")
		}
		if doc.WorkOrderID != nil {
			return apperror.NewConflict("Автомобиль уже принят в заказ-наряд. Создайте заявку на дополнительные работы в нём")
		}
		place, err := s.placeOf(ctx, doc)
		if err != nil {
			return err
		}
		starts, ends := doc.StartsAt, doc.EndsAt
		r := &request.RepairRequest{Document: entity.NewDocument(), ClientName: v.ClientName, Phone: v.Phone, Model: v.Model,
			VehicleID: v.VehicleID, ModelID: v.VehicleModelID, AdvisorID: v.AdvisorID, OrganizationID: doc.OrganizationID,
			DepartmentID: place.DepartmentID, WorkshopID: place.WorkshopID, PlannedAt: &starts, DueAt: &ends}
		if v.VehicleID != nil && vehicle_repo.Readable(ctx, "vehicle", v.VehicleID, "proprietor_id") {
			card, err := vehicle_repo.CardOf(ctx, *v.VehicleID)
			if err != nil {
				return err
			}
			owner := first(doc.CustomerID, card.Owner)
			if owner != nil && (r.ClientName == "" || r.Phone == "") && vehicle_repo.Readable(ctx, "counterparty", owner, "name", "phone") {
				name, phone, err := vehicle_repo.Contact(ctx, *owner)
				if err != nil {
					return err
				}
				r.ClientName, r.Phone = firstText(r.ClientName, name), firstText(r.Phone, phone)
			}
			r.Model = firstText(r.Model, card.Name)
		}
		if doc.Subject != "" {
			r.Reasons = []request.Reason{{LineID: id.New(), LineNo: 1, ReasonCode: 1, Complaint: doc.Subject, Source: request.FromClient}}
		}
		audit.EnrichCreatedByDirect(ctx, &r.CreatedBy, &r.UpdatedBy)
		if err := s.requests.CreateAndPostForProcessing(ctx, ServiceAppointments, r); err != nil {
			return err
		}
		v.RepairRequest = entity.NewTypedRef(request.Definition.Name, r.ID)
		return nil
	})
}
