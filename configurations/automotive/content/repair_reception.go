package content

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	service "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/recommendation_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/reminder_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	_reception = "repair_reception"
	_estimates = "estimate_versions"
)

type requestDocuments = registry.AutoDocument[request.RepairRequest, *request.RepairRequest]

// checkRequestBasis keeps a request with the organization and the car of its
// work order.
func checkRequestBasis(ctx context.Context, r, old *request.RepairRequest, order *vehicle_repo.Order) error {
	if order != nil && !order.Linked(r) {
		if order.Request != nil {
			return apperror.NewConflict("По заказ-наряду № " + order.Number + " уже есть заявка № " + order.RequestNumber + ". Добавьте работы в неё")
		}
		if order.OrganizationID != nil && r.OrganizationID != nil && *order.OrganizationID != *r.OrganizationID {
			return apperror.NewValidation("Организация заявки отличается от организации заказ-наряда").WithDetail("field", "organizationId")
		}
	}
	if order != nil && order.VehicleID != nil {
		// The car of the order decides: it may have been corrected there.
		if r.VehicleID != nil && *r.VehicleID != *order.VehicleID && (old == nil || old.VehicleID == nil || *old.VehicleID != *r.VehicleID) {
			return apperror.NewValidation("Автомобиль заявки отличается от автомобиля заказ-наряда № "+order.Number).WithDetail("field", "vehicleId")
		}
		r.VehicleID = order.VehicleID
	}
	return nil
}

// takeRecommendations checks the recommendations added to a request and marks
// where their reasons come from.
func takeRecommendations(ctx context.Context, r, old *request.RepairRequest, order *vehicle_repo.Order) error {
	links, err := r.Links()
	if err != nil || len(links) == 0 {
		return err
	}
	car, err := requestCar(ctx, r, order)
	if err != nil {
		return err
	}
	var before map[id.ID]request.Link
	moved := false
	if old != nil {
		if before, err = old.Links(); err != nil {
			return err
		}
		was, err := requestCar(ctx, old, order)
		if err != nil {
			return err
		}
		moved = !was.Same(car)
	}
	var offers []recommendation_repo.Offer
	for key, link := range links {
		prev, kept := before[key]
		if kept && !moved && prev.ItemID() == link.ItemID() {
			continue
		}
		offer := recommendation_repo.Offer{Recommendation: key}
		if item := link.ItemID(); !id.IsNil(item) {
			offer.ItemID = &item
		}
		offers = append(offers, offer)
	}
	return recommendation_repo.CheckOffers(ctx, r.ID, car, offers)
}

// registerRequestBasis opens an estimate from what is already there: the order
// of a car taken without a request, or the act of its inspection.
func registerRequestBasis(reg *registry.Registry, visit func(*work_order.WorkOrder) *service.Reception) {
	fill := func(ctx context.Context, r *request.RepairRequest, order *vehicle_repo.Order, car, customer *id.ID) error {
		if order != nil {
			if order.Request != nil {
				return apperror.NewConflict("По заказ-наряду № " + order.Number + " уже есть заявка № " + order.RequestNumber + ". Добавьте работы в неё")
			}
			if !order.Open() {
				return apperror.NewValidation("Верните заказ-наряд в работу, чтобы согласовать дополнительные работы")
			}
			reads, ok := readaccess.FromContext(ctx)
			if !ok || reads.RequireFields(ctx, work_order.Definition.Key, "organization_id", "currency_id", "price_type_id", "vat_mode", "warehouse_id",
				"repair_kind_id", "department_id", "workshop_id", "advisor_id", "promised_at") != nil {
				return apperror.NewForbidden("Нет доступа к условиям заказ-наряда")
			}
			if err := vehicle_repo.CopyOrderTerms(ctx, order.ID, r); err != nil {
				return err
			}
		}
		if vehicle_repo.Readable(ctx, "vehicle", car, "name", "vin", "model_id", "trim_id") {
			card, err := vehicle_repo.CardOf(ctx, *car)
			if err != nil {
				return err
			}
			r.VehicleID, r.Model, r.VIN, r.ModelID, r.TrimID = car, card.Name, card.VIN, card.ModelID, card.TrimID
		}
		if vehicle_repo.Readable(ctx, "counterparty", customer, "name", "phone") {
			name, phone, err := vehicle_repo.Contact(ctx, *customer)
			if err != nil {
				return err
			}
			r.Phone = phone
			if r.ClientName == "" {
				r.ClientName = name
			}
		}
		return nil
	}
	reg.RegisterBasis(registry.Basis("Заявка на дополнительные работы", func(ctx context.Context, o *work_order.WorkOrder, r *request.RepairRequest) error {
		order, err := vehicle_repo.OrderByID(ctx, o.ID)
		if err != nil {
			return err
		}
		return fill(ctx, r, order, visit(o).VehicleID, &o.CustomerID)
	}))
	reg.RegisterBasis(registry.Basis("Заявка на ремонт", func(ctx context.Context, act *inspection.VehicleInspection, r *request.RepairRequest) error {
		if act.Basis.Type == request.Definition.Name {
			return apperror.NewConflict("Осмотр проведён по заявке. Откройте её и добавьте выявленные работы")
		}
		if !act.IsPosted() {
			return apperror.NewValidation("Проведите акт, чтобы подписать его, и затем создайте заявку")
		}
		r.OrganizationID, r.AdvisorID, r.ClientName = act.OrganizationID, act.AdvisorID, act.ClientName
		var order *vehicle_repo.Order
		if act.Basis.Type == work_order.Definition.Name {
			if !vehicle_repo.Readable(ctx, work_order.Definition.Key, &act.Basis.ID) {
				return apperror.NewForbidden("Нет доступа к заказ-наряду этого осмотра")
			}
			var err error
			if order, err = vehicle_repo.OrderByID(ctx, act.Basis.ID); err != nil {
				return err
			}
		}
		if err := fill(ctx, r, order, act.VehicleID, act.CustomerID); err != nil {
			return err
		}
		findings, err := freeFindings(ctx, r, order)
		if err != nil {
			return err
		}
		for i, f := range findings {
			r.Reasons = append(r.Reasons, request.Reason{LineID: id.New(), LineNo: i + 1, ReasonCode: i + 1, ReasonID: f.ReasonID, Complaint: f.Description, Source: request.FromInspection, RecommendationID: &f.recommendation})
		}
		return nil
	}))
}

// findingView is a reason the form can add to the request.
type findingView struct {
	RecommendationID id.ID  `json:"recommendationId"`
	ReasonID         *id.ID `json:"reasonId,omitempty"`
	Reason           string `json:"reason"`
	Complaint        string `json:"complaint"`
	Act              string `json:"act"`
}

type receptionView struct {
	// OrderID is the order the work of the request goes to; Linked is false
	// until the first transfer into an order the request was made for.
	OrderID *id.ID `json:"orderId,omitempty"`
	Number  string `json:"number,omitempty"`
	Linked  bool   `json:"linked"`
	Open    bool   `json:"open"`
	// Waiting counts agreed lines that are not in the order yet.
	Waiting       int             `json:"waiting"`
	WaitingAmount string          `json:"waitingAmount"`
	Moved         []id.ID         `json:"moved,omitempty"`
	Lines         []request.Trace `json:"lines,omitempty"`
	Findings      []findingView   `json:"findings,omitempty"`
	VehicleID     *id.ID          `json:"vehicleId,omitempty"`
	CustomerID    *id.ID          `json:"customerId,omitempty"`
}

// requestAcceptor creates the work order of a request or adds the newly agreed
// work to it inside the command of the processing key, and returns the order.
type requestAcceptor func(ctx context.Context, key string, p request.Reception) (id.ID, error)

func registerRepairReception(reg *registry.Registry, docs *requestDocuments, visit func(*work_order.WorkOrder) *service.Reception) requestAcceptor {
	hold := registry.HoldOption(reg, AutoService)
	orders := registry.DocumentOutputs[work_order.WorkOrder](reg, AutoService)
	read := func(ctx context.Context, key string, p request.Reception, lock bool) (*readaccess.Service, *request.RepairRequest, *vehicle_repo.Order, error) {
		reads, ok := readaccess.FromContext(ctx)
		if !ok || reads.RequireFields(ctx, "work_order", "id", "repair_request") != nil ||
			reads.RequireFields(ctx, "repair_request",
				"id", "version", "deletion_mark", "basis", "advisor_id", "due_at", "organization_id",
				"currency_id", "warehouse_id", "price_type_id", "vat_mode", "agreed_amount",
				"lines.line_id", "lines.decision", "lines.item_id", "lines.item_kind", "lines.quantity",
				"department_id", "workshop_id", "repair_kind_id", "lines.unit", "lines.time_norm", "lines.tariff", "lines.coefficient",
				"lines.price", "lines.amount", "lines.vat_rate_id", "lines.total") != nil {
			return nil, nil, nil, apperror.NewForbidden("Нет доступа к составу сметы или заказ-наряду")
		}
		r, err := docs.ReadForProcessing(ctx, key, p.RequestID, lock)
		if err != nil {
			return nil, nil, nil, err
		}
		order, err := vehicle_repo.OrderOf(ctx, r)
		return reads, r, order, err
	}
	// inspected is the car and the mileage the client has signed for.
	inspected := func(ctx context.Context, reads *readaccess.Service, r *request.RepairRequest, order *vehicle_repo.Order) (*vehicle_repo.Inspected, error) {
		act, err := vehicle_repo.LastInspection(ctx, r, order)
		if err != nil || act == nil {
			return nil, err
		}
		if reads.RequireFields(ctx, inspection.Definition.Key, "vehicle_id", "mileage", "customer_id") != nil {
			return nil, apperror.NewForbidden("Нет доступа к акту осмотра автомобиля")
		}
		return act, nil
	}
	create := func(ctx context.Context, key string, reads *readaccess.Service, p request.Reception, r *request.RepairRequest) (id.ID, error) {
		if r.VehicleID != nil && *r.VehicleID != p.VehicleID {
			return id.Nil(), apperror.NewConflict("Выбран не тот автомобиль, который указан в заявке")
		}
		o, origins, err := r.Draft(p)
		if err != nil {
			return id.Nil(), err
		}
		v := service.Reception{DepartmentID: r.DepartmentID, WorkshopID: r.WorkshopID, RepairKindID: r.RepairKindID, AdvisorID: r.AdvisorID,
			VehicleID: &p.VehicleID, PromisedAt: r.DueAt, RepairRequest: entity.NewTypedRef(request.Definition.Name, r.ID)}
		act, err := inspected(ctx, reads, r, nil)
		if err != nil {
			return id.Nil(), err
		}
		if act != nil {
			if act.VehicleID != p.VehicleID {
				return id.Nil(), apperror.NewConflict("Выбран не тот автомобиль, который указан в подписанном акте осмотра")
			}
			v.Mileage = act.Mileage
		}
		*visit(o) = v
		audit.EnrichCreatedByDirect(ctx, &o.CreatedBy, &o.UpdatedBy)
		if err := orders.CreateDraftForProcessing(ctx, key, o); err != nil {
			return id.Nil(), err
		}
		if o.TotalAmount != r.AgreedAmount {
			return id.Nil(), apperror.NewConflict("Итог наряда изменился. Проверьте согласованные цены и НДС")
		}
		if err := vehicle_repo.LinkOrder(ctx, r, o.ID); err != nil {
			return id.Nil(), err
		}
		if err := reminder_repo.RecordRepairRequestStage(ctx, r.ID, "received", time.Now().UTC(), parseUserID(appctx.GetUserID(ctx))); err != nil {
			return id.Nil(), err
		}
		return o.ID, vehicle_repo.RecordOrigins(ctx, r, origins)
	}
	// extend adds the work agreed after the reception to the order.
	extend := func(ctx context.Context, key string, p request.Reception, r *request.RepairRequest, order *vehicle_repo.Order) error {
		moved, err := vehicle_repo.ReceptionOrigins(ctx, r.ID)
		if err != nil {
			return err
		}
		waiting, amount := r.Unmoved(moved)
		if waiting == 0 && order.Linked(r) {
			return nil // a repeated command
		}
		var before types.MinorUnits
		var target *work_order.WorkOrder
		if err := orders.UpdateForProcessing(ctx, key, order.ID, func(o *work_order.WorkOrder) error {
			before, target = o.TotalAmount, o
			// The order is locked now: a transfer of another request may have come first.
			now, err := vehicle_repo.OrderByID(ctx, o.ID)
			if err != nil {
				return err
			}
			if now.Request == nil {
				if err := vehicle_repo.LinkOrder(ctx, r, o.ID); err != nil {
					return err
				}
				visit(o).RepairRequest = entity.NewTypedRef(request.Definition.Name, r.ID)
			} else if *now.Request != r.ID {
				return apperror.NewConflict("По заказ-наряду уже есть заявка № " + now.RequestNumber + ". Добавьте работы в неё")
			}
			origins, err := r.Extend(p, o, moved)
			if err != nil {
				return err
			}
			return vehicle_repo.RecordOrigins(ctx, r, origins)
		}); err != nil {
			return err
		}
		if target.TotalAmount != before+amount {
			return apperror.NewConflict("Итог наряда отличается от согласованного. Проверьте цены и НДС")
		}
		return nil
	}
	transfer := func(ctx context.Context, processingKey string, p request.Reception) (id.ID, error) {
		reads, r, order, err := read(ctx, processingKey, p, true)
		if err != nil {
			return id.Nil(), err
		}
		on, err := hold(ctx)
		if err != nil {
			return id.Nil(), err
		}
		if !on {
			return id.Nil(), apperror.NewValidation("Включите автосервис")
		}
		var key id.ID
		if order == nil {
			key, err = create(ctx, processingKey, reads, p, r)
		} else {
			key, err = order.ID, extend(ctx, processingKey, p, r, order)
		}
		if err != nil {
			return id.Nil(), err
		}
		if _, err := orders.ReadForProcessing(ctx, processingKey, key, false); err != nil {
			return id.Nil(), err
		}
		// The car and the lines of the order are linked to the request only now.
		return key, recommendation_repo.Sync(ctx, entity.NewTypedRef(work_order.Definition.Name, key))
	}
	accept := func(ctx context.Context, p request.Reception) (processing.Result, error) {
		key, err := transfer(ctx, _reception, p)
		if err != nil {
			return processing.Result{}, err
		}
		return processing.Output("Заказ-наряд по заявке", receptionView{OrderID: &key, Linked: true, Open: true})
	}
	status := func(ctx context.Context, p request.Reception) (processing.Result, error) {
		reads, r, order, err := read(ctx, _reception, p, false)
		if err != nil {
			return processing.Result{}, err
		}
		view := receptionView{Linked: order.Linked(r), Open: order == nil || order.Open()}
		moved := map[id.ID]id.ID{}
		if view.Linked {
			if moved, err = vehicle_repo.ReceptionOrigins(ctx, r.ID); err != nil {
				return processing.Result{}, err
			}
			for line := range moved {
				view.Moved = append(view.Moved, line)
			}
		}
		waiting, amount := r.Unmoved(moved)
		view.Waiting, view.WaitingAmount = waiting, strconv.FormatInt(int64(amount), 10)
		if order != nil {
			o, err := orders.ReadForProcessing(ctx, _reception, order.ID, false)
			if err != nil {
				return processing.Result{}, err
			}
			view.OrderID, view.Number = &order.ID, order.Number
			if view.Linked && reads.RequireFields(ctx, "work_order", "works.line_id", "works.line_no", "goods.line_id", "goods.line_no") == nil && reads.RequireFields(ctx, "repair_request", "lines.line_no", "lines.reason_code") == nil {
				view.Lines = r.Trace(o, moved)
			}
		}
		if reads.RequireFields(ctx, inspection.Definition.Key, "number", "vehicle_id", "customer_id", "mileage", "findings.line_id", "findings.reason_id", "findings.description") == nil {
			if view.Findings, err = newFindings(ctx, reads, r, order); err != nil {
				return processing.Result{}, err
			}
			act, err := inspected(ctx, reads, r, order)
			if err != nil {
				return processing.Result{}, err
			}
			if act != nil {
				view.VehicleID, view.CustomerID = &act.VehicleID, act.Customer
			}
		}
		return processing.Output("Приёмка по заявке", view)
	}
	reg.RegisterProcessing(registry.Processing[request.Reception]{
		Key: _reception, Label: "Приёмка по заявке", Subsystem: "Продажи", Option: AutoService.Key(), Description: "Согласованные работы и детали переносятся в заказ-наряд.",
		Commands: []processing.Command[request.Reception]{
			{Key: "status", Label: "Проверить приёмку", Preview: status},
			{Key: "accept", Label: "Перенести согласованное в заказ-наряд", Restricted: true, Run: accept},
		},
	})
	return transfer
}

type freeFinding struct {
	vehicle_repo.Finding
	recommendation id.ID
}

// freeFindings are the findings of the signed inspections of this visit that
// neither the request nor another open one has taken over.
func freeFindings(ctx context.Context, r *request.RepairRequest, order *vehicle_repo.Order) ([]freeFinding, error) {
	findings, err := vehicle_repo.Findings(ctx, r, order)
	if err != nil || len(findings) == 0 {
		return nil, err
	}
	links, err := r.Links()
	if err != nil {
		return nil, err
	}
	lines := make([]id.ID, len(findings))
	for i, f := range findings {
		lines[i] = f.ID
	}
	made, err := recommendation_repo.OfLines(ctx, lines)
	if err != nil {
		return nil, err
	}
	records, err := recommendation_repo.Records(ctx, slices.Collect(maps.Values(made)))
	if err != nil {
		return nil, err
	}
	var free []freeFinding
	seen := map[id.ID]bool{}
	for _, f := range findings {
		key := made[f.ID]
		record, ok := records[key]
		if _, taken := links[key]; taken || !ok || !record.State.Offerable() || seen[key] {
			continue
		}
		seen[key] = true
		free = append(free, freeFinding{f, key})
	}
	return free, nil
}

// newFindings are the free findings the user may see.
func newFindings(ctx context.Context, reads *readaccess.Service, r *request.RepairRequest, order *vehicle_repo.Order) ([]findingView, error) {
	if reads.RequireFields(ctx, "repair_request", "reasons.recommendation_id") != nil {
		return nil, nil
	}
	findings, err := freeFindings(ctx, r, order)
	if err != nil {
		return nil, err
	}
	var acts, reasons []id.ID
	for _, f := range findings {
		acts = append(acts, f.Act)
		if f.ReasonID != nil {
			reasons = append(reasons, *f.ReasonID)
		}
	}
	visible, err := reads.ReadIDs(ctx, inspection.Definition.Key, acts)
	if err != nil {
		return nil, err
	}
	readable := make(map[id.ID]bool, len(visible))
	for _, act := range visible {
		readable[act.ID] = true
	}
	names, err := readableNames(ctx, reads, "repair_reason", reasons)
	if err != nil {
		return nil, err
	}
	var views []findingView
	for _, f := range findings {
		if !readable[f.Act] {
			continue
		}
		view := findingView{RecommendationID: f.recommendation, ReasonID: f.ReasonID, Complaint: f.Description, Act: f.ActNumber}
		if f.ReasonID != nil {
			view.Reason = names[*f.ReasonID]
		}
		views = append(views, view)
	}
	return views, nil
}

// readableNames leaves out the names the user may not read.
func readableNames(ctx context.Context, reads *readaccess.Service, key string, ids []id.ID) (map[id.ID]string, error) {
	names := make(map[id.ID]string, len(ids))
	rows, err := reads.ReadIDsWithDeletionMarked(ctx, key, ids)
	if err != nil && !apperror.IsForbidden(err) {
		return nil, err
	}
	for _, row := range rows {
		names[row.ID], _ = row.Fields["name"].(string)
	}
	return names, nil
}

type estimateRequest struct {
	RequestID id.ID `json:"requestId" meta:"label:Заявка на ремонт,ref:repair_request" binding:"required"`
}

type estimateView struct {
	Version   int                `json:"version"`
	CreatedAt time.Time          `json:"createdAt"`
	Author    string             `json:"author"`
	Total     string             `json:"total"`
	Agreed    string             `json:"agreed"`
	Lines     []estimateLineView `json:"lines"`
}

type estimateLineView struct {
	Reason    string           `json:"reason"`
	Source    string           `json:"source"`
	Item      string           `json:"item"`
	Quantity  types.Quantity   `json:"quantity"`
	Unit      string           `json:"unit"`
	Price     string           `json:"price"`
	Total     string           `json:"total"`
	Decision  request.Decision `json:"decision"`
	DecidedAt *time.Time       `json:"decidedAt,omitempty"`
}

func registerEstimateVersions(reg *registry.Registry, docs *requestDocuments) {
	reg.RegisterProcessing(registry.Processing[estimateRequest]{
		Key: _estimates, Label: "Версии сметы", Subsystem: "Продажи", Option: AutoService.Key(), Description: "Что предлагали клиенту и что он ответил.",
		Commands: []processing.Command[estimateRequest]{{Key: "list", Label: "Показать версии", Preview: func(ctx context.Context, p estimateRequest) (processing.Result, error) {
			reads, ok := readaccess.FromContext(ctx)
			if !ok || reads.RequireFields(ctx, "repair_request", "estimate_version", "total_amount", "agreed_amount", "currency_id", "reasons.reason_id", "reasons.complaint", "reasons.source",
				"lines.item_id", "lines.quantity", "lines.unit", "lines.price", "lines.total", "lines.decision", "lines.decided_at") != nil {
				return processing.Result{}, apperror.NewForbidden("Нет доступа к составу сметы")
			}
			r, err := docs.ReadForProcessing(ctx, _estimates, p.RequestID, false)
			if err != nil {
				return processing.Result{}, err
			}
			versions, err := vehicle_repo.Estimates(ctx, r.ID)
			if err != nil {
				return processing.Result{}, err
			}
			var items, reasons, authors []id.ID
			for _, v := range versions {
				if v.CreatedBy != nil {
					authors = append(authors, *v.CreatedBy)
				}
				for _, l := range v.Lines {
					items = append(items, l.ItemID)
					if l.ReasonID != nil {
						reasons = append(reasons, *l.ReasonID)
					}
				}
			}
			itemNames, err := readableNames(ctx, reads, "item", items)
			if err != nil {
				return processing.Result{}, err
			}
			reasonNames, err := readableNames(ctx, reads, "repair_reason", reasons)
			if err != nil {
				return processing.Result{}, err
			}
			cards, err := postgres.UserCards(ctx, authors)
			if err != nil {
				return processing.Result{}, err
			}
			money := func(v types.MinorUnits) string { return strconv.FormatInt(int64(v), 10) }
			views := make([]estimateView, len(versions))
			for i, v := range versions {
				view := estimateView{Version: v.Version, CreatedAt: v.CreatedAt, Total: money(v.Total), Agreed: money(v.Agreed), Lines: make([]estimateLineView, len(v.Lines))}
				if v.CreatedBy != nil {
					view.Author = cards[*v.CreatedBy].DisplayName
				}
				for j, l := range v.Lines {
					reason := l.Complaint
					if l.ReasonID != nil {
						reason = joinText(reasonNames[*l.ReasonID], l.Complaint)
					}
					view.Lines[j] = estimateLineView{Reason: strconv.Itoa(l.ReasonCode) + ". " + reason, Source: request.SourceNames.Label(l.Source), Item: itemNames[l.ItemID],
						Quantity: l.Quantity, Unit: l.Unit, Price: money(l.Price), Total: money(l.Total), Decision: l.Decision, DecidedAt: l.DecidedAt}
				}
				views[i] = view
			}
			return processing.Output("Версии сметы", struct {
				Versions []estimateView `json:"versions"`
			}{views})
		}}},
	})
}

func joinText(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + " · " + b
}
