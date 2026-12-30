package content

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/refusal_reason"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/recommendation"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/car_recommendations"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/inspection_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/recommendation_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/reminder_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	_recommendations = "car_recommendations"
	// _shown is how many recommendations one answer holds.
	_shown = 500
)

// WorkOrderRecommendations records what the workshop suggests for a later visit.
var WorkOrderRecommendations = registry.AddPart[work_order.WorkOrder, work_order_automotive.Recommendation](Name, "recommendations", "Рекомендации").NoCopy()

// recommendationRequest selects the list, the same for the screen and the
// paper, or names one recommendation.
type recommendationRequest struct {
	VehicleID *id.ID                   `json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	RequestID *id.ID                   `json:"requestId,omitempty" meta:"label:Заявка на ремонт,ref:repair_request"`
	State     recommendation.Selection `json:"state,omitempty" meta:"label:Состояние"`
	Source    recommendation.Origin    `json:"source,omitempty" meta:"label:Источник"`
	Urgent    bool                     `json:"urgent,omitempty" meta:"label:Только срочные"`
	From      *types.Date              `json:"from,omitempty" meta:"label:С даты"`
	To        *types.Date              `json:"to,omitempty" meta:"label:По дату"`

	RecommendationID *id.ID `json:"recommendationId,omitempty" meta:"label:Рекомендация,type:id"`
	RefusalReasonID  *id.ID `json:"refusalReasonId,omitempty" meta:"label:Причина отказа,ref:refusal_reason"`
	Comment          string `json:"comment,omitempty" meta:"label:Комментарий" binding:"max=500"`
}

type documentLink struct {
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
}

type recommendationView struct {
	ID          id.ID                `json:"id"`
	State       recommendation.State `json:"state"`
	StateLabel  string               `json:"stateLabel"`
	Vehicle     *documentLink        `json:"vehicle,omitempty"`
	ReasonID    *id.ID               `json:"reasonId,omitempty"`
	Reason      string               `json:"reason,omitempty"`
	ItemID      *id.ID               `json:"itemId,omitempty"`
	Item        string               `json:"item,omitempty"`
	Description string               `json:"description,omitempty"`
	Quantity    types.Quantity       `json:"quantity"`
	Done        types.Quantity       `json:"done"`
	Urgent      bool                 `json:"urgent"`
	Since       types.Date           `json:"since"`
	Source      documentLink         `json:"source"`
	// Document is where the work is offered, agreed, done or declined.
	Document      *documentLink `json:"document,omitempty"`
	RefusalReason string        `json:"refusalReason,omitempty"`
	Comment       string        `json:"comment,omitempty"`
	// Taken marks the recommendations the request already has.
	Taken bool `json:"taken"`
	// Offerable ones can be put into a request.
	Offerable bool `json:"offerable"`
	// RemindOn is an optional explicit follow-up date for deferred work reminders.
	RemindOn *types.Date `json:"remindOn,omitempty"`
}

type recommendationList struct {
	Rows []recommendationView `json:"rows"`
	// More tells that the filter lets through more than is shown.
	More bool `json:"more"`
	// CarKnown is false for a request that does not name its car yet.
	CarKnown bool `json:"carKnown"`
}

type recommendationChange struct {
	At            time.Time      `json:"at"`
	Actor         string         `json:"actor,omitempty"`
	Manual        bool           `json:"manual"`
	State         string         `json:"state"`
	Done          types.Quantity `json:"done"`
	Document      *documentLink  `json:"document,omitempty"`
	RefusalReason string         `json:"refusalReason,omitempty"`
	Comment       string         `json:"comment,omitempty"`
}

// speaking are the documents recommendations come from and the fields one must
// see to be shown what they say.
var speaking = map[string]struct {
	entity.Definition
	label  string
	fields []string
}{
	customer_order.Definition.Name: {customer_order.Definition, "Заказ клиента", []string{"recommendations.item_id", "recommendations.description", "recommendations.quantity"}},
	work_order.Definition.Name:     {work_order.Definition, "Заказ-наряд", []string{"recommendations.item_id", "recommendations.description", "recommendations.quantity"}},
	request.Definition.Name:        {request.Definition, "Заявка на ремонт", []string{"lines.item_id", "lines.quantity", "lines.decision"}},
	inspection.Definition.Name:     {inspection.Definition, "Акт осмотра", []string{"findings.reason_id", "findings.description"}},
}

// syncRecommendations derives the recommendations of the car after every write
// of a document that suggests, offers or does its work.
func syncRecommendations[T interface {
	comparable
	GetID() id.ID
	IsPosted() bool
}](on func(domain.HookEvent, func(context.Context, T) error), name string) {
	remEngine := NewReminderEngine(
		func(ctx context.Context) (bool, error) { return optionEnabledDB(ctx, AutoService.Key()) },
		func(ctx context.Context) (bool, error) { return optionEnabledDB(ctx, trade.ResourceScheduling.Key()) },
	)
	sync := func(ctx context.Context, doc T) error {
		if err := recommendation_repo.Sync(ctx, entity.NewTypedRef(name, doc.GetID())); err != nil {
			return err
		}
		recIDs, err := reminder_repo.ListRecommendationIDsForDocument(ctx, doc.GetID())
		if err != nil {
			return err
		}
		for _, rid := range recIDs {
			if err := remEngine.SyncRecommendation(ctx, rid); err != nil {
				return err
			}
		}
		return nil
	}
	for _, event := range []domain.HookEvent{domain.TransactionCreate, domain.TransactionUpdate} {
		on(event, func(ctx context.Context, doc T) error {
			if doc.IsPosted() {
				return nil // TransactionPost follows
			}
			return sync(ctx, doc)
		})
	}
	for _, event := range []domain.HookEvent{domain.TransactionPost, domain.TransactionUnpost,
		domain.TransactionSetDeletionMark, domain.TransactionClearDeletionMark, domain.TransactionDelete} {
		on(event, sync)
	}
}

func registerRecommendations(reg *registry.Registry, requests *requestDocuments, reminders *ReminderEngine) {
	registerChoices(recommendation.States)
	registerChoices(recommendation.Selections)
	registerChoices(recommendation.Origins)
	reg.RegisterInformation(car_recommendations.Register)
	reg.RegisterCatalog(registry.Catalog[refusal_reason.RefusalReason](registry.Presentation{
		Singular: "Причина отказа", Plural: "Причины отказа", NewLabel: "Новая причина отказа", Genitive: "причину отказа", GenitivePlural: "причин отказа",
		Description: "Почему клиент отказался от предложенной работы. Если он вернётся к ней позже, работу откладывают, а не отклоняют.",
	}))

	desk := recommendationDesk{requests: requests}
	decide := func(state recommendation.State, message string) processing.Handler[recommendationRequest] {
		return func(ctx context.Context, p recommendationRequest) (processing.Result, error) {
			if err := security.GetDataScope(ctx).CanMutate(); err != nil {
				return processing.Result{}, err
			}
			entry, _, err := desk.one(ctx, p.RecommendationID)
			if err != nil {
				return processing.Result{}, err
			}
			reason := id.Nil()
			if state == recommendation.Declined {
				if p.RefusalReasonID == nil || id.IsNil(*p.RefusalReasonID) {
					return processing.Result{}, apperror.NewValidation("Укажите причину отказа").WithDetail("field", "refusalReasonId")
				}
				reason = *p.RefusalReasonID
				refs := references{}
				refs.add(refusal_reason.Definition.Key, &reason)
				if err := refs.check(ctx, "Выберите доступную причину отказа"); err != nil {
					return processing.Result{}, err
				}
			}
			if err := recommendation_repo.Decide(ctx, entry.ID, state, reason, strings.TrimSpace(p.Comment)); err != nil {
				return processing.Result{}, err
			}
			if reminders != nil {
				if err := reminders.SyncRecommendation(ctx, entry.ID); err != nil {
					return processing.Result{}, err
				}
			}
			return processing.Result{Message: message}, nil
		}
	}
	reg.RegisterProcessing(registry.Processing[recommendationRequest]{
		Key: _recommendations, Label: "Рекомендации автомобилям", Subsystem: "Продажи", Option: AutoService.Key(),
		Description: "Что предложить клиенту: работы из заказов, осмотров и отложенных смет. Состояние меняется само вслед за документами.",
		Commands: []processing.Command[recommendationRequest]{
			{Key: "list", Label: "Показать", Preview: func(ctx context.Context, p recommendationRequest) (processing.Result, error) {
				list, err := desk.list(ctx, p)
				if err != nil {
					return processing.Result{}, err
				}
				return processing.Output("Рекомендации", list)
			}},
			{Key: "print", Label: "Напечатать", Preview: desk.print},
			{Key: "history", Label: "Показать историю", Preview: func(ctx context.Context, p recommendationRequest) (processing.Result, error) {
				changes, err := desk.history(ctx, p.RecommendationID)
				if err != nil {
					return processing.Result{}, err
				}
				return processing.Output("История рекомендации", struct {
					Rows []recommendationChange `json:"rows"`
				}{changes})
			}},
			{Key: "decline", Label: "Записать отказ", Restricted: true, Run: decide(recommendation.Declined, "Отказ клиента записан")},
			{Key: "restore", Label: "Вернуть в актуальные", Restricted: true, Run: decide(recommendation.Actual, "Рекомендация снова актуальна")},
		},
	})
}

// recommendationDesk shows a user the recommendations of the documents the
// user may read.
type recommendationDesk struct{ requests *requestDocuments }

// selection finds what the filter is about: a car, a request with its car or,
// with a nil car, all the cars.
func (d recommendationDesk) selection(ctx context.Context, p recommendationRequest) (*recommendation.Car, *request.RepairRequest, error) {
	if p.RequestID != nil {
		r, err := d.requests.ReadForProcessing(ctx, _recommendations, *p.RequestID, false)
		if err != nil {
			return nil, nil, err
		}
		order, err := vehicle_repo.OrderOf(ctx, r)
		if err != nil {
			return nil, nil, err
		}
		car, err := requestCar(ctx, r, order)
		return &car, r, err
	}
	if p.VehicleID == nil {
		return nil, nil, nil
	}
	if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, p.VehicleID) {
		return nil, nil, apperror.NewForbidden("Нет доступа к карточке автомобиля")
	}
	card, err := vehicle_repo.CardOf(ctx, *p.VehicleID)
	return &recommendation.Car{VehicleID: *p.VehicleID, VIN: card.VIN}, nil, err
}

func (d recommendationDesk) list(ctx context.Context, p recommendationRequest) (recommendationList, error) {
	result := recommendationList{Rows: []recommendationView{}}
	if p.State != "" && !recommendation.Selections.Has(p.State) || p.Source != "" && !recommendation.Origins.Has(p.Source) {
		return result, apperror.NewValidation("Проверьте отбор рекомендаций")
	}
	car, r, err := d.selection(ctx, p)
	if err != nil {
		return result, err
	}
	result.CarKnown = car == nil || car.Known()
	if !result.CarKnown {
		return result, nil
	}
	found, links, err := d.read(ctx, recommendation_repo.Filter{Car: car, States: p.State.States(), Origin: p.Source, Urgent: p.Urgent, From: p.From, To: p.To}, _shown+1)
	if err != nil {
		return result, err
	}
	if len(found) > _shown {
		found, result.More = found[:_shown], true
	}
	taken := map[id.ID]request.Link{}
	if r != nil {
		if taken, err = r.Links(); err != nil {
			return result, err
		}
	}
	names, err := recommendationNames(ctx, found)
	if err != nil {
		return result, err
	}
	recIDs := make([]id.ID, len(found))
	for i, e := range found {
		recIDs[i] = e.ID
	}
	remindDates, err := reminder_repo.RecommendationRemindDates(ctx, recIDs)
	if err != nil {
		return result, err
	}
	for _, e := range found {
		_, has := taken[e.ID]
		view := recommendationView{ID: e.ID, State: e.State, StateLabel: recommendation.States.Label(e.State), Description: e.Description, Quantity: e.Quantity, Done: e.DoneQuantity,
			Urgent: e.Urgent, Since: e.Since, Source: links.of(e.Source), RefusalReason: names[e.RefusalReasonID], Comment: e.Comment, Taken: has, Offerable: e.State.Offerable(), RemindOn: remindDates[e.ID]}
		if !id.IsNil(e.ItemID) {
			view.ItemID, view.Item = &e.ItemID, names[e.ItemID]
		}
		if !id.IsNil(e.ReasonID) {
			view.ReasonID, view.Reason = &e.ReasonID, names[e.ReasonID]
		}
		if !e.Document.IsZero() {
			view.Document = new(links.of(e.Document))
		}
		if name := names[e.VehicleID]; name != "" {
			view.Vehicle = &documentLink{Label: name, URL: "/catalogs/" + vehicle.Definition.Route + "/" + e.VehicleID.String()}
		} else if e.VIN != "" && car == nil && id.IsNil(e.VehicleID) {
			view.Vehicle = &documentLink{Label: "VIN " + e.VIN}
		}
		result.Rows = append(result.Rows, view)
	}
	return result, nil
}

// read pages through the recommendations until enough of them are the user's
// to see: one is shown to the reader of any document it is told by.
func (recommendationDesk) read(ctx context.Context, f recommendation_repo.Filter, limit int) ([]recommendation_repo.Entry, documentLinks, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, nil, apperror.NewForbidden("Нет доступа к рекомендациям")
	}
	var visible []recommendation_repo.Entry
	links := documentLinks{}
	zone, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, nil, err
	}
	for offset := 0; len(visible) < limit; offset += _shown {
		page, err := recommendation_repo.List(ctx, f, _shown, offset)
		if err != nil {
			return nil, nil, err
		}
		var documents []entity.TypedRef
		for _, e := range page {
			documents = append(documents, e.Documents...)
		}
		if err := links.read(ctx, reads, documents, zone); err != nil {
			return nil, nil, err
		}
		for _, e := range page {
			if slices.ContainsFunc(e.Documents, links.speaks) {
				visible = append(visible, e)
			}
		}
		if len(page) < _shown {
			break
		}
	}
	return visible[:min(len(visible), limit)], links, nil
}

// one finds a recommendation the user may see.
func (d recommendationDesk) one(ctx context.Context, key *id.ID) (recommendation_repo.Entry, documentLinks, error) {
	if key == nil {
		return recommendation_repo.Entry{}, nil, apperror.NewValidation("Выберите рекомендацию")
	}
	found, links, err := d.read(ctx, recommendation_repo.Filter{Recommendation: key, States: recommendation.SelectAll.States()}, 1)
	if err != nil {
		return recommendation_repo.Entry{}, nil, err
	}
	if len(found) == 0 {
		return recommendation_repo.Entry{}, nil, apperror.NewNotFound("Рекомендация", key.String())
	}
	return found[0], links, nil
}

func (d recommendationDesk) history(ctx context.Context, key *id.ID) ([]recommendationChange, error) {
	entry, links, err := d.one(ctx, key)
	if err != nil {
		return nil, err
	}
	changes, err := recommendation_repo.History(ctx, entry.ID)
	if err != nil {
		return nil, err
	}
	reads, _ := readaccess.FromContext(ctx) // checked by one
	zone, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	var documents []entity.TypedRef
	var actors, reasons []id.ID
	for _, c := range changes {
		if !c.Document.IsZero() {
			documents = append(documents, c.Document)
		}
		if c.Actor != nil {
			actors = append(actors, *c.Actor)
		}
		if c.RefusalReasonID != nil {
			reasons = append(reasons, *c.RefusalReasonID)
		}
	}
	if err := links.read(ctx, reads, documents, zone); err != nil {
		return nil, err
	}
	cards, err := postgres.UserCards(ctx, actors)
	if err != nil {
		return nil, err
	}
	names, err := readableNames(ctx, reads, refusal_reason.Definition.Key, reasons)
	if err != nil {
		return nil, err
	}
	rows := make([]recommendationChange, len(changes))
	for i, c := range changes {
		rows[i] = recommendationChange{At: c.At, Manual: c.Manual, State: recommendation.States.Label(c.State), Done: c.Done, Comment: c.Comment}
		if c.Actor != nil {
			rows[i].Actor = cards[*c.Actor].DisplayName
		}
		if c.RefusalReasonID != nil {
			rows[i].RefusalReason = names[*c.RefusalReasonID]
		}
		if !c.Document.IsZero() {
			rows[i].Document = new(links.of(c.Document))
		}
	}
	return rows, nil
}

func (d recommendationDesk) print(ctx context.Context, p recommendationRequest) (processing.Result, error) {
	list, err := d.list(ctx, p)
	if err != nil {
		return processing.Result{}, err
	}
	if len(list.Rows) == 0 {
		return processing.Result{}, apperror.NewValidation("По этому отбору рекомендаций нет")
	}
	if list.More {
		return processing.Result{}, apperror.NewValidation("Рекомендаций слишком много для печати. Уточните отбор")
	}
	state := p.State
	if state == "" {
		state = recommendation.SelectOpen
	}
	conditions := []string{"Состояние: " + strings.ToLower(recommendation.Selections.Label(state))}
	if p.Source != "" {
		conditions = append(conditions, "источник: "+strings.ToLower(recommendation.Origins.Label(p.Source)))
	}
	if p.Urgent {
		conditions = append(conditions, "только срочные")
	}
	const day = "02.01.2006"
	if p.From != nil {
		conditions = append(conditions, "с "+p.From.Format(day))
	}
	if p.To != nil {
		conditions = append(conditions, "по "+p.To.Format(day))
	}
	car := ""
	if p.VehicleID != nil || p.RequestID != nil {
		if v := list.Rows[0].Vehicle; v != nil {
			car = v.Label
		} else {
			car = "По документам клиента"
		}
	}
	rows := make([]printforms.RecommendationRow, len(list.Rows))
	for i, r := range list.Rows {
		rows[i] = printforms.RecommendationRow{Text: joinText(joinText(r.Reason, r.Item), r.Description), State: r.StateLabel, Source: r.Source.Label,
			Since: r.Since.Format(day), Quantity: r.Quantity, Done: r.Done, Urgent: r.Urgent, Note: joinText(r.RefusalReason, r.Comment)}
		if r.Vehicle != nil {
			rows[i].Car = r.Vehicle.Label
		}
	}
	renderer, err := render.NewRenderer()
	if err != nil {
		return processing.Result{}, err
	}
	var page strings.Builder
	if err := renderer.Render(&page, printing.TableTemplate, printforms.Recommendations(car, strings.Join(conditions, ", "), rows)); err != nil {
		return processing.Result{}, err
	}
	return processing.Result{Message: "Рекомендации", Page: page.String()}, nil
}

// recommendationNames are the names of the records the user may read.
func recommendationNames(ctx context.Context, list []recommendation_repo.Entry) (map[id.ID]string, error) {
	reads, _ := readaccess.FromContext(ctx) // checked by read
	keys := map[string][]id.ID{}
	add := func(key string, value id.ID) {
		if !id.IsNil(value) {
			keys[key] = append(keys[key], value)
		}
	}
	for _, e := range list {
		add("item", e.ItemID)
		add("repair_reason", e.ReasonID)
		add(refusal_reason.Definition.Key, e.RefusalReasonID)
		add(vehicle.Definition.Key, e.VehicleID)
	}
	names := map[id.ID]string{}
	for key, values := range keys {
		found, err := readableNames(ctx, reads, key, values)
		if err != nil {
			return nil, err
		}
		for k, v := range found {
			names[k] = v
		}
	}
	return names, nil
}

// documentLinks are the documents looked up so far: what the user reads of
// them and whether that includes the suggested work.
type documentLinks map[entity.TypedRef]readableDocument

type readableDocument struct {
	documentLink
	speaks bool
}

func (l documentLinks) read(ctx context.Context, reads *readaccess.Service, documents []entity.TypedRef, zone *time.Location) error {
	wanted := map[string][]id.ID{}
	for _, d := range documents {
		if _, known := l[d]; !known {
			l[d] = readableDocument{}
			wanted[d.Type] = append(wanted[d.Type], d.ID)
		}
	}
	for name, keys := range wanted {
		kind, ok := speaking[name]
		if !ok {
			continue
		}
		rows, err := reads.ReadIDsWithDeletionMarked(ctx, kind.Key, keys)
		if apperror.IsForbidden(err) {
			continue
		}
		if err != nil {
			return err
		}
		speaks := reads.RequireFields(ctx, kind.Key, kind.fields...) == nil
		for _, row := range rows {
			label := kind.label
			if number, _ := row.Fields["number"].(string); number != "" {
				label += " № " + number
			}
			if date, ok := row.Fields["date"].(time.Time); ok {
				label += " от " + date.In(zone).Format("02.01.2006")
			}
			l[entity.NewTypedRef(name, row.ID)] = readableDocument{documentLink{Label: label, URL: "/documents/" + kind.Route + "/" + row.ID.String()}, speaks}
		}
	}
	return nil
}

func (l documentLinks) speaks(d entity.TypedRef) bool { return l[d].speaks }

// of names the document, without its number for one the user may not read.
func (l documentLinks) of(d entity.TypedRef) documentLink {
	if link := l[d]; link.URL != "" {
		return link.documentLink
	}
	return documentLink{Label: speaking[d.Type].label}
}

// requestCar is the car of a request: that of its order, of its last signed
// inspection, the chosen one or the owner of the whole VIN.
func requestCar(ctx context.Context, r *request.RepairRequest, order *vehicle_repo.Order) (recommendation.Car, error) {
	car := r.VehicleID
	if order != nil && order.VehicleID != nil {
		car = order.VehicleID
	} else {
		act, err := vehicle_repo.LastInspection(ctx, r, order)
		if err != nil {
			return recommendation.Car{}, err
		}
		if act != nil {
			car = &act.VehicleID
		}
	}
	if car == nil {
		var err error
		if car, err = inspection_repo.VehicleByVIN(ctx, r.VIN); err != nil {
			return recommendation.Car{}, err
		}
	}
	if car == nil {
		if vehicle.IsVIN(r.VIN) {
			return recommendation.Car{VIN: r.VIN}, nil
		}
		return recommendation.Car{}, nil
	}
	card, err := vehicle_repo.CardOf(ctx, *car)
	return recommendation.Car{VehicleID: *car, VIN: card.VIN}, err
}
