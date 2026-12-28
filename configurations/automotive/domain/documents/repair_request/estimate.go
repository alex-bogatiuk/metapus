package repair_request

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func (r *RepairRequest) SaleHeader() *customer_order.CustomerOrder {
	return &customer_order.CustomerOrder{Document: r.Document, OrganizationID: r.OrganizationID, WarehouseID: r.WarehouseID, CurrencyID: r.CurrencyID, PriceTypeID: r.PriceTypeID, VATMode: r.VATMode}
}

func (r *RepairRequest) bill() *customer_order.CustomerOrder {
	if r == nil {
		return nil
	}
	o := r.SaleHeader()
	o.Goods = make([]customer_order.GoodsLine, len(r.Lines))
	for i, l := range r.Lines {
		o.Goods[i] = customer_order.GoodsLine{LineID: l.LineID, ItemID: l.ItemID, Quantity: l.Quantity, Unit: l.Unit, TimeNorm: l.TimeNorm, Price: l.Price, VATRateID: l.VATRateID}
	}
	return o
}

// Calculate uses sale terms without requiring a buyer or reserving any goods.
// Input amounts are never authoritative, even on a copied estimate.
func (r *RepairRequest) Calculate(ctx context.Context, old *RepairRequest, s Sources) error {
	return r.calculate(ctx, old, s, nil)
}

func (r *RepairRequest) calculate(ctx context.Context, old *RepairRequest, s Sources, preview map[int][]Rate) error {
	if err := r.AssignReasons(old); err != nil {
		return err
	}
	o := r.bill()
	lines := o.SaleLines()
	for i := range lines {
		l := &r.Lines[i]
		l.WorkClassID, l.NormSource, l.Tariff = nil, "", 0
		lines[i].WorkNorm = &l.TimeNorm
	}
	stored := old.bill().SaleLines()
	if !r.sameTerms(old) {
		stored = nil
	}
	if err := pricing.PrepareSale(ctx, s.Items, lines, stored, nil); err != nil {
		return err
	}
	var last *id.ID
	previous := map[id.ID]Line{}
	if old != nil {
		last = old.PriceTypeID
		for _, l := range old.Lines {
			previous[l.LineID] = l
		}
	}
	pt, err := customer_order.ApplyPriceType(ctx, s.Prices, o, old == nil && preview == nil, last)
	if err != nil {
		return err
	}
	r.PriceTypeID = o.PriceTypeID
	if err = r.applyTerms(ctx, s, o, pt, old, previous, preview); err != nil {
		return err
	}
	if err = customer_order.CalculateSale(ctx, o, pt, s.Taxes, s.Pricer); err != nil {
		return err
	}
	r.PriceTypeID, r.VATMode, r.TotalAmount, r.AgreedAmount = o.PriceTypeID, o.VATMode, 0, 0
	for i, v := range o.Goods {
		l := &r.Lines[i]
		l.ItemKind, l.Unit = v.ItemKind, v.Unit
		if v.Tariff > 0 {
			l.Tariff = v.Tariff
		}
		l.Price, l.Amount, l.VATRateID, l.VATAmount, l.Total = v.Price, v.Amount, v.VATRateID, v.VATAmount, v.Total
		if prev := previous[l.LineID]; prev.answered() && l.answered() && (old.CurrencyID != r.CurrencyID || prev.ReasonCode != l.ReasonCode || prev.ItemID != l.ItemID || prev.Quantity != l.Quantity || prev.Price != l.Price || prev.Total != l.Total || prev.ItemKind != l.ItemKind) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d. Условия изменились, поэтому прежнее решение клиента не действует. Запишите смету без решения и согласуйте её заново", i+1))
		}
		// All lines are nonnegative, and CalculateSale checked the grand total.
		if l.Decision != Declined && l.Decision != Deferred {
			r.TotalAmount += l.Total
		}
		if l.Decision == Agreed {
			r.AgreedAmount += l.Total
		}
	}
	return nil
}

// answered is false for a line the client has not decided on, a new one too.
func (l Line) answered() bool {
	return l.Decision == Agreed || l.Decision == Declined || l.Decision == Deferred
}

// Decide dates the client's answers and numbers the estimate.
func (r *RepairRequest) Decide(old *RepairRequest, now time.Time) {
	previous := map[id.ID]Line{}
	if old != nil {
		for _, l := range old.Lines {
			previous[l.LineID] = l
		}
	}
	for i := range r.Lines {
		l := &r.Lines[i]
		if !l.answered() {
			l.Decision, l.DecidedAt = Pending, nil
			continue
		}
		l.DecidedAt = &now
		if prev := previous[l.LineID]; prev.Decision == l.Decision && prev.DecidedAt != nil {
			l.DecidedAt = prev.DecidedAt
		}
	}
	switch {
	case old == nil && len(r.Lines) == 0:
		r.EstimateVersion = 0
	case old == nil:
		r.EstimateVersion = 1
	case r.sameOffer(old):
		r.EstimateVersion = old.EstimateVersion
	default:
		r.EstimateVersion = old.EstimateVersion + 1
	}
}

// sameOffer tells whether the client would read the same estimate.
func (r *RepairRequest) sameOffer(old *RepairRequest) bool {
	if len(r.Lines) == 0 && len(old.Lines) == 0 {
		return true
	}
	if r.CurrencyID != old.CurrencyID || r.VATMode != old.VATMode {
		return false
	}
	return slices.EqualFunc(r.Lines, old.Lines, Line.sameOffer) && slices.EqualFunc(r.Reasons, old.Reasons, func(a, b Reason) bool {
		return a.ReasonCode == b.ReasonCode && value(a.ReasonID) == value(b.ReasonID) && a.Complaint == b.Complaint && a.Source == b.Source
	})
}

func (l Line) sameOffer(old Line) bool {
	return l.LineID == old.LineID && l.ReasonCode == old.ReasonCode && l.ItemID == old.ItemID && l.Quantity == old.Quantity && l.Unit == old.Unit &&
		l.Price == old.Price && value(l.VATRateID) == value(old.VATRateID) && l.VATAmount == old.VATAmount && l.Total == old.Total
}

// Grow checks an edit of a request whose agreed work is already in a work
// order: the lines moved there and the terms of the whole estimate stay, while
// further work can be offered and answered.
func (r *RepairRequest) Grow(old *RepairRequest, moved map[id.ID]id.ID) error {
	if r.Basis != old.Basis || r.VATMode != old.VATMode || !r.sameTerms(old) {
		return apperror.NewConflict("По заявке уже оформлен заказ-наряд. Основание, организация, автомобиль, валюта и условия цен не меняются")
	}
	current := make(map[id.ID]Line, len(r.Lines))
	for _, l := range r.Lines {
		current[l.LineID] = l
	}
	taken := func(r *RepairRequest, code int) id.ID {
		i := slices.IndexFunc(r.Reasons, func(v Reason) bool { return v.ReasonCode == code })
		if i < 0 {
			return id.Nil()
		}
		return value(r.Reasons[i].RecommendationID)
	}
	for i, l := range old.Lines {
		if _, ok := moved[l.LineID]; !ok {
			continue
		}
		if now, ok := current[l.LineID]; !ok || !now.sameOffer(l) || now.Decision != l.Decision ||
			value(now.RecommendationID) != value(l.RecommendationID) || taken(r, l.ReasonCode) != taken(old, l.ReasonCode) {
			return apperror.NewConflict(fmt.Sprintf("Строка %d уже перенесена в заказ-наряд. Измените её в наряде, а новую работу добавьте отдельной строкой", i+1))
		}
	}
	return nil
}

// Reception is a command on a particular version, never a client-supplied bill.
type Reception struct {
	RequestID id.ID `json:"requestId" meta:"label:Заявка на ремонт,ref:repair_request" binding:"required"`
	Version   int   `json:"version" meta:"label:Версия заявки" binding:"omitempty,gt=0"`
	// The client and the car are chosen for a new work order only.
	CustomerID id.ID `json:"customerId" meta:"label:Клиент,ref:counterparty"`
	VehicleID  id.ID `json:"vehicleId" meta:"label:Автомобиль,ref:vehicle"`
}

// Origin remains unambiguous when two reasons need the same item.
type Origin struct {
	Source, Target id.ID
}

func (r *RepairRequest) Draft(p Reception) (*work_order.WorkOrder, []Origin, error) {
	if r.DeletionMark || p.RequestID != r.ID || p.Version != r.Version {
		return nil, nil, apperror.NewConflict("Обновите заявку перед приёмкой")
	}
	if id.IsNil(p.CustomerID) || id.IsNil(p.VehicleID) {
		return nil, nil, apperror.NewValidation("Выберите клиента и автомобиль")
	}
	o := &work_order.WorkOrder{Document: entity.NewDocument(), OrganizationID: r.OrganizationID, CustomerID: p.CustomerID, WarehouseID: r.WarehouseID, CurrencyID: r.CurrencyID, PriceTypeID: r.PriceTypeID, VATMode: r.VATMode, ResponsibleID: r.AdvisorID}
	o.UseQuotedTerms()
	origins, err := r.move(o, nil)
	return o, origins, err
}

// Unmoved is the agreed work that is not in the work order yet.
func (r *RepairRequest) Unmoved(moved map[id.ID]id.ID) (lines int, total types.MinorUnits) {
	for _, l := range r.Lines {
		if _, ok := moved[l.LineID]; !ok && l.Decision == Agreed {
			lines++
			total += l.Total
		}
	}
	return lines, total
}

// Extend adds the newly agreed work to the work order of the request.
func (r *RepairRequest) Extend(p Reception, o *work_order.WorkOrder, moved map[id.ID]id.ID) ([]Origin, error) {
	if r.DeletionMark || p.RequestID != r.ID || p.Version != r.Version {
		return nil, apperror.NewConflict("Обновите заявку перед переносом в заказ-наряд")
	}
	if !OpenForWork(o.Status) || o.DeletionMark {
		return nil, apperror.NewConflict("Верните заказ-наряд в работу, чтобы добавить согласованные работы")
	}
	if o.CurrencyID != r.CurrencyID || o.VATMode != r.VATMode || value(o.OrganizationID) != value(r.OrganizationID) {
		return nil, apperror.NewConflict("Организация, валюта и НДС заявки и заказ-наряда должны совпадать")
	}
	if o.WarehouseID == nil {
		o.WarehouseID = r.WarehouseID
	}
	o.UseQuotedTerms()
	return r.move(o, moved)
}

// OpenForWork is when a work order accepts more work.
func OpenForWork(status state.Status) bool { return status == state.Draft || status == state.Working }

func (r *RepairRequest) move(o *work_order.WorkOrder, moved map[id.ID]id.ID) ([]Origin, error) {
	origins := make([]Origin, 0, len(r.Lines))
	for _, l := range r.Lines {
		if _, ok := moved[l.LineID]; ok || l.Decision != Agreed {
			continue
		}
		target := id.New()
		origins = append(origins, Origin{Source: l.LineID, Target: target})
		if l.ItemKind == item.Goods {
			if o.WarehouseID == nil {
				return nil, apperror.NewValidation("Для согласованных деталей укажите в заявке склад")
			}
			o.Goods = append(o.Goods, work_order.GoodsLine{LineID: target, Unit: l.Unit, LineNo: len(o.Goods) + 1, ItemID: l.ItemID, Quantity: l.Quantity, Price: l.Price, Amount: l.Amount, VATRateID: l.VATRateID})
		} else {
			o.Works = append(o.Works, work_order.WorkLine{LineID: target, Unit: l.Unit, TimeNorm: l.TimeNorm, Tariff: l.Tariff, Coefficient: l.Coefficient, LineNo: len(o.Works) + 1, ItemID: l.ItemID, Quantity: l.Quantity, Price: l.Price, Amount: l.Amount, VATRateID: l.VATRateID})
		}
	}
	if len(origins) == 0 {
		return nil, apperror.NewValidation("Отметьте согласованные работы или детали и запишите заявку")
	}
	return origins, nil
}

// Trace identifies the row numbers a reader can see today. A removed row
// retains its source, even if another row has since taken its position.
type Trace struct {
	Source int    `json:"source"`
	Reason int    `json:"reason"`
	Part   string `json:"part"`
	Target int    `json:"target"`
}

func (r *RepairRequest) Trace(o *work_order.WorkOrder, origins map[id.ID]id.ID) []Trace {
	targets := make(map[id.ID]int, len(o.Works)+len(o.Goods))
	for _, l := range o.Works {
		targets[l.LineID] = l.LineNo
	}
	for _, l := range o.Goods {
		targets[l.LineID] = l.LineNo
	}
	result := make([]Trace, 0, len(origins))
	for _, l := range r.Lines {
		key, ok := origins[l.LineID]
		if !ok {
			continue
		}
		part := "works"
		if l.ItemKind == item.Goods {
			part = "goods"
		}
		result = append(result, Trace{Source: l.LineNo, Reason: l.ReasonCode, Part: part, Target: targets[key]})
	}
	return result
}
