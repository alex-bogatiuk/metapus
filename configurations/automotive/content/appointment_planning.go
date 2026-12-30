package content

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/appointment"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/appointment_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type proposal struct {
	Key       string           `json:"key"`
	Intervals appointment.Plan `json:"intervals"`
}

type choices struct {
	Norm     int        `json:"normMinutes"`
	Duration int        `json:"durationMinutes"`
	Options  []proposal `json:"options"`
}

func replanError() error {
	return apperror.NewConflict("Для изменения назначений снова подберите время и подтвердите вариант")
}

func permitted(ctx context.Context, permission string) bool {
	user := appctx.GetUser(ctx)
	return user != nil && (user.IsAdmin || slices.Contains(user.Permissions, permission))
}

func (s *appointments) suggest(ctx context.Context, p appointmentParams) (processing.Result, error) {
	view, _, err := s.proposals(ctx, &p, false)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Варианты записи", view)
}

// Only a freshly recomputed choice can replace the lines of a planned visit.
type confirmingPlan struct{}

func (s *appointments) confirm(ctx context.Context, p appointmentParams) (processing.Result, error) {
	view, d, err := s.proposals(ctx, &p, true)
	if err != nil {
		return processing.Result{}, err
	}
	for _, option := range view.Options {
		if option.Key != p.Proposal {
			continue
		}
		ctx = context.WithValue(ctx, confirmingPlan{}, true)
		lines := option.Intervals.Allocations()
		if p.BookingID == nil {
			return s.createVisit(ctx, p, d, lines, p.SpecializationID)
		}
		return s.change(ctx, p, "Назначения изменены", func(doc *resource_booking.ResourceBooking) error {
			s.visitOf(doc).SpecializationID = p.SpecializationID
			doc.TimeZone = p.TimeZone
			return doc.Reschedule(resource_booking.Change{Allocations: lines})
		})
	}
	return processing.Result{}, apperror.NewConflict("Условия записи изменились. Подберите время заново")
}

func (s *appointments) planningSource(ctx context.Context, reads *readaccess.Service, p *appointmentParams, lock bool) (visitDraft, error) {
	var d visitDraft
	action := "book"
	if p.BookingID != nil {
		action = "reschedule"
	}
	if !permitted(ctx, "processing:"+ServiceAppointments+":"+action) {
		return d, apperror.NewForbidden("Нет права на запись или перенос")
	}
	if p.BookingID != nil {
		if err := reads.RequireFields(ctx, "resource_booking", "organization_id", "work_order_id", "repair_request", "status", "posted", "specialization_id"); err != nil {
			return d, err
		}
		b, err := s.bookings.ReadForProcessing(ctx, ServiceAppointments, *p.BookingID, lock)
		if err != nil {
			return d, err
		}
		if b.Version != p.Version || p.Version <= 0 || !b.Posted || b.DeletionMark || b.Status != resource_booking.StatusConfirmed {
			return d, apperror.NewConflict("Проверьте версию и состояние записи. Перенести можно только подтверждённый визит")
		}
		v := s.readVisit(b)
		if v.Empty() && b.WorkOrderID == nil {
			return d, apperror.NewValidation("Выберите запись в сервис")
		}
		if p.WorkOrderID != nil || p.RepairRequestID != nil {
			return d, apperror.NewValidation("Для переноса достаточно ссылки на запись")
		}
		p.WorkOrderID, p.RepairRequestID = b.WorkOrderID, v.RepairRequestID()
		p.OrganizationID = b.OrganizationID
	}
	if p.WorkOrderID == nil && p.RepairRequestID == nil {
		return d, nil
	}
	if p.WorkOrderID != nil {
		if err := reads.RequireFields(ctx, "work_order", "organization_id", "workshop_id", "department_id", "works.quantity", "works.time_norm"); err != nil {
			return d, err
		}
	} else if err := reads.RequireFields(ctx, "repair_request", "organization_id", "workshop_id", "department_id", "lines.quantity", "lines.time_norm", "lines.decision"); err != nil {
		return d, err
	}
	d, err := s.source(ctx, *p, lock)
	if err != nil {
		return d, err
	}
	if p.BookingID == nil && d.Booked != "" {
		return d, apperror.NewConflict("По документу уже есть запись. Откройте её для переноса")
	}
	if p.RepairRequestID != nil && (d.RepairRequestID == nil || *d.RepairRequestID != *p.RepairRequestID) {
		return d, apperror.NewConflict("Проверьте связь заявки и наряда")
	}
	for _, pair := range []struct {
		target **id.ID
		source *id.ID
	}{{&p.OrganizationID, d.OrganizationID}, {&p.DepartmentID, d.DepartmentID}, {&p.WorkshopID, d.WorkshopID}} {
		if pair.source == nil {
			continue
		}
		if *pair.target != nil && **pair.target != *pair.source {
			return d, apperror.NewValidation("Организация, подразделение и цех должны соответствовать документу")
		}
		*pair.target = pair.source
	}
	return d, nil
}

func (s *appointments) proposals(ctx context.Context, p *appointmentParams, lock bool) (choices, visitDraft, error) {
	out := choices{Options: []proposal{}}
	var d visitDraft
	if err := s.enabled(ctx); err != nil {
		return out, d, err
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return out, d, apperror.NewForbidden("Нет доступа к подбору")
	}
	d, err := s.planningSource(ctx, reads, p, lock)
	if err != nil {
		return out, d, err
	}
	if p.StartsAt == nil || p.StartsAt.IsZero() || p.StartsAt.Nanosecond() != 0 || p.StartsAt.Second() != 0 || first(p.OrganizationID) == nil || first(p.SpecializationID) == nil {
		return out, d, apperror.NewValidation("Выберите организацию, специализацию и начало поиска с точностью до минуты")
	}
	if p.Days == 0 {
		p.Days = 7
	}
	if p.Mechanics == 0 {
		p.Mechanics = 1
	}
	if p.Days < 1 || p.Days > 30 || p.Mechanics < 1 || p.Mechanics > 10 || p.Equipment < 0 || p.Equipment > 10 || p.DurationMinutes < 0 || p.DurationMinutes > 43200 || p.Equipment == 0 && p.EquipmentSkillID != nil {
		return out, d, apperror.NewValidation("Проверьте горизонт (1–30 дней), длительность и состав команды (до 10 механиков и 10 единиц оборудования)")
	}
	out.Norm, out.Duration = d.NormMinutes, p.DurationMinutes
	if out.Duration == 0 {
		out.Duration = d.FittedMinutes
	}
	if out.Duration <= 0 {
		return out, d, apperror.NewValidation("Укажите длительность работ в минутах")
	}
	if !permitted(ctx, "register:resource_qualifications:read") {
		return out, d, apperror.NewForbidden("Нет доступа к квалификациям ресурсов")
	}
	if err := reads.RequireFields(ctx, "resource", "name", "kind", "organization_id", "employee_id", "department_id", "workshop_id", "service_bay_id", "schedule_id", "capacity", "time_zone"); err != nil {
		return out, d, err
	}
	for _, ref := range []struct {
		key   string
		value *id.ID
	}{{"organization", p.OrganizationID}, {"qualification", p.SpecializationID}, {"qualification", p.EquipmentSkillID}} {
		if ref.value != nil {
			if _, err := reads.ReadOne(ctx, ref.key, *ref.value); err != nil {
				return out, d, err
			}
		}
	}
	tenant, err := postgres.TenantLocation(ctx)
	if err != nil {
		return out, d, err
	}
	loc, err := scheduling.ResolveLocation(p.TimeZone, "", tenant)
	if err != nil {
		return out, d, err
	}
	from := p.StartsAt.UTC()
	to := from.In(loc).AddDate(0, 0, p.Days).UTC()
	resources, err := candidates(ctx, reads, *p, from, to)
	if err != nil {
		return out, d, err
	}
	need := appointment.Need{Mechanics: p.Mechanics, Equipment: p.Equipment, Duration: time.Duration(out.Duration) * time.Minute, Split: p.Split}
	for _, plan := range need.Search(resources) {
		// The key selects an exact server-generated option. It is never authority
		// to write client-supplied allocations. Recompute it on every confirmation.
		input := *p
		input.Proposal = ""
		raw, err := json.MarshalDeterministic(struct {
			Params        appointmentParams
			Version, Norm int
			Plan          appointment.Plan
		}{input, d.sourceVersion, d.NormMinutes, plan})
		if err != nil {
			return out, d, err
		}
		digest := sha256.Sum256(raw)
		out.Options = append(out.Options, proposal{hex.EncodeToString(digest[:]), plan})
	}
	return out, d, nil
}

func candidates(ctx context.Context, reads *readaccess.Service, p appointmentParams, from, to time.Time) ([]appointment.Candidate, error) {
	places, err := appointment_repo.Resources(ctx, p.DepartmentID, p.WorkshopID)
	if err != nil || len(places) == 0 {
		return nil, err
	}
	byID := make(map[id.ID]appointment_repo.Resource, len(places))
	ids := make([]id.ID, 0, len(places))
	refs := map[string][]id.ID{}
	for _, place := range places {
		if place.WorkshopID == nil || place.DepartmentID == nil {
			continue
		}
		byID[place.ID] = place
		ids = append(ids, place.ID)
		for key, ref := range map[string]*id.ID{"department": place.DepartmentID, "workshop": place.WorkshopID, "service_bay": place.ServiceBayID, "employee": place.EmployeeID} {
			if ref != nil {
				refs[key] = append(refs[key], *ref)
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	allowed := map[string]map[id.ID]readaccess.Projection{}
	for key, list := range refs {
		allowed[key], err = readableRows(ctx, reads, key, list)
		if err != nil {
			return nil, err
		}
	}
	data, err := trade.ResourceAvailability(ctx, trade.AvailabilityQuery{ResourceIDs: ids, From: &from, To: &to, TimeZone: p.TimeZone, OrganizationID: p.OrganizationID, ExcludeBookingID: p.BookingID})
	if err != nil {
		return nil, err
	}
	pool := make([]appointment.Candidate, 0, len(data.Resources))
	for _, r := range data.Resources {
		place := byID[r.ID]
		if r.ScheduleID == nil || text(allowed["department"][*place.DepartmentID], "name") == "" || text(allowed["workshop"][*place.WorkshopID], "name") == "" {
			continue
		}
		c := appointment.Candidate{ID: r.ID, Kind: r.Kind, Name: r.Name, Workshop: *place.WorkshopID, Qualification: *p.SpecializationID}
		if place.ServiceBayID != nil {
			c.Bay = *place.ServiceBayID
			if text(allowed["service_bay"][c.Bay], "name") == "" {
				continue
			}
		}
		if r.Kind == resource.KindEmployee {
			if place.EmployeeID == nil {
				continue
			}
			c.Employee = *place.EmployeeID
			c.Name = text(allowed["employee"][c.Employee], "name")
			if c.Name == "" {
				continue
			}
		}
		if r.Kind == resource.KindEquipment {
			if p.Equipment == 0 {
				continue
			}
			if p.EquipmentSkillID != nil {
				c.Qualification = *p.EquipmentSkillID
			}
		}
		for _, q := range r.Qualifications {
			if q.QualificationID != c.Qualification {
				continue
			}
			c.Level, c.Priority = q.Level, q.Priority
			until := to
			if q.ValidUntil != "" {
				date, err := types.ParseDate(q.ValidUntil)
				if err != nil {
					return nil, err
				}
				loc, err := time.LoadLocation(r.TimeZone)
				if err != nil {
					return nil, err
				}
				until = date.AddDays(1).Start(loc).UTC()
			}
			for _, w := range r.FreeWindows {
				end := w.EndsAt
				if end.After(until) {
					end = until
				}
				if w.StartsAt.Before(end) {
					c.Free = append(c.Free, scheduling.Window{StartsAt: w.StartsAt, EndsAt: end})
				}
			}
			c.Free = scheduling.MergeWindows(c.Free)
			if len(c.Free) > 0 {
				pool = append(pool, c)
			}
			break
		}
	}
	return pool, nil
}
