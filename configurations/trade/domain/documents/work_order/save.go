package work_order

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/contract_trade"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/line_codes"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_order_history"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

type States interface {
	StatusOf(context.Context, id.ID) (state.Status, error)
	CheckPeople(context.Context, *WorkOrder) error
}

type Sources struct {
	States    States
	Items     item.Reader
	Prices    price_type.Reader
	Contracts contract_trade.Reader
	Taxes     vat.Reader
	Pricer    pricing.LinePricer
	Codes     line_codes.Source
}

func (e *WorkOrder) Prepare(ctx context.Context, s Sources, stored *WorkOrder, now time.Time) error {
	if e.StateID == nil {
		if stored == nil {
			e.StateID = new(state.Initial)
		} else {
			e.StateID = stored.StateID
		}
	}
	status, err := s.States.StatusOf(ctx, *e.StateID)
	if err != nil {
		return err
	}
	e.Status = status
	if stored != nil {
		if stored.Status == state.Closed && status == state.Closed {
			return apperror.NewValidation("Для изменения закрытого заказ-наряда возобновите его")
		}
		e.StartedAt, e.CompletedAt, e.ClosedAt = stored.StartedAt, stored.CompletedAt, stored.ClosedAt
	}
	switch status {
	case state.Working:
		if e.StartedAt == nil {
			e.StartedAt = &now
		}
		e.CompletedAt, e.ClosedAt = nil, nil
	case state.Completed:
		if e.CompletedAt == nil {
			e.CompletedAt = &now
		}
	case state.Closed:
		e.ClosedAt = &now
	}
	if err := e.assignCodes(stored); err != nil {
		return err
	}
	if err := line_codes.Assign(ctx, s.Codes, e.lineCodes()); err != nil {
		return err
	}
	if err := s.States.CheckPeople(ctx, e); err != nil {
		return err
	}
	return e.price(ctx, s, stored)
}

func (e *WorkOrder) lineCodes() []*int {
	lines := e.StockLines()
	codes := make([]*int, len(lines))
	for i, line := range lines {
		codes[i] = line.Code
	}
	return codes
}

// SaleHeader gives the picker the same sale terms as the final calculation.
func (e *WorkOrder) SaleHeader() *customer_order.CustomerOrder {
	return &customer_order.CustomerOrder{Document: e.Document, CustomerID: e.CustomerID, OrganizationID: e.OrganizationID,
		ContractID: e.ContractID, PayerID: e.PayerID, WarehouseID: e.WarehouseID, CurrencyID: e.CurrencyID, PriceTypeID: e.PriceTypeID, VATMode: e.VATMode}
}

// bill projects only billable lines onto the existing sale calculation.
// Materials enter cost at closing and never contribute to customer VAT.
func (e *WorkOrder) bill() *customer_order.CustomerOrder {
	if e == nil {
		return nil
	}
	o := e.SaleHeader()
	o.Goods = make([]customer_order.GoodsLine, 0, len(e.Works)+len(e.Goods))
	for _, w := range e.Works {
		o.Goods = append(o.Goods, customer_order.GoodsLine{LineID: w.LineID, ItemID: w.ItemID, LineNo: w.LineNo,
			Quantity: w.Quantity, Unit: w.Unit, TimeNorm: w.TimeNorm, Tariff: w.Tariff, Price: w.Price, Amount: w.Amount, VATRateID: w.VATRateID})
	}
	for _, g := range e.Goods {
		o.Goods = append(o.Goods, customer_order.GoodsLine{LineID: g.LineID, ItemID: g.ItemID, LineNo: g.LineNo,
			Quantity: g.Quantity, Unit: g.Unit, Price: g.Price, Amount: g.Amount, VATRateID: g.VATRateID})
	}
	return o
}

func (e *WorkOrder) price(ctx context.Context, s Sources, stored *WorkOrder) error {
	bill, old := e.bill(), stored.bill()
	lines := bill.SaleLines()
	previous := old.SaleLines()
	quoted := make(map[id.ID]WorkLine)
	known := make(map[id.ID]bool)
	if stored != nil {
		for _, w := range stored.Works {
			known[w.LineID] = true
			if w.Coefficient.IsPositive() {
				quoted[w.LineID] = w
			}
		}
		for _, g := range stored.Goods {
			known[g.LineID] = true
		}
	}
	if e.quoted {
		// Quoted lines are not stored yet. Supply the trusted snapshot as the
		// source for PrepareSale, retaining normal kind and stock checks.
		for _, l := range bill.SaleLines() {
			if !known[l.LineID] {
				previous = append(previous, l)
			}
		}
		for _, w := range e.Works {
			if !known[w.LineID] {
				quoted[w.LineID] = w
			}
		}
	}
	for i := range e.Works {
		w := &e.Works[i]
		w.Coefficient = 0
		lines[i].WorkNorm = &w.TimeNorm
		if q, ok := quoted[w.LineID]; ok && q.ItemID == w.ItemID && q.Price == w.Price && (w.Tariff == q.Tariff || w.Tariff == 0) {
			w.Coefficient = q.Coefficient
			// The agreed unit price already includes the coefficient and rounding.
			bill.Goods[i].Tariff = 0
		}
	}
	if err := pricing.PrepareSale(ctx, s.Items, lines, previous, nil); err != nil {
		return err
	}
	for i, l := range bill.Goods {
		if i < len(e.Works) && pricing.Stocked(l.ItemKind) {
			return apperror.NewValidation("В разделе работ выберите работу или услугу")
		}
		if i >= len(e.Works) && !pricing.Stocked(l.ItemKind) {
			return apperror.NewValidation("В разделе товаров выберите товар")
		}
	}
	materials := make([]id.ID, len(e.Materials))
	for i, m := range e.Materials {
		materials[i] = m.ItemID
	}
	if err := item.CheckGoods(ctx, s.Items, materials); err != nil {
		return err
	}
	if err := customer_order.ApplyContractPriceType(ctx, s.Contracts, bill, stored == nil); err != nil {
		return err
	}
	var last *id.ID
	if old != nil {
		last = old.PriceTypeID
	}
	pt, err := customer_order.ApplyPriceType(ctx, s.Prices, bill, stored == nil && !e.quoted, last)
	if err != nil {
		return err
	}
	if err := customer_order.CalculateSale(ctx, bill, pt, s.Taxes, s.Pricer); err != nil {
		return err
	}
	e.PriceTypeID, e.VATMode, e.TotalAmount = bill.PriceTypeID, bill.VATMode, bill.TotalAmount
	for i, l := range bill.Goods {
		if i < len(e.Works) {
			w := &e.Works[i]
			w.LineID, w.ItemKind, w.Unit, w.Tariff = l.LineID, l.ItemKind, l.Unit, l.Tariff
			if w.Coefficient.IsPositive() {
				w.Tariff = quoted[w.LineID].Tariff
			}
			w.Price, w.Amount, w.VATRateID, w.VATAmount, w.Total = l.Price, l.Amount, l.VATRateID, l.VATAmount, l.Total
		} else {
			g := &e.Goods[i-len(e.Works)]
			g.LineID, g.Unit = l.LineID, l.Unit
			g.Price, g.Amount, g.VATRateID, g.VATAmount, g.Total = l.Price, l.Amount, l.VATRateID, l.VATAmount, l.Total
		}
	}
	return nil
}

func (e *WorkOrder) BinPlaces() []bins.Place {
	out := make([]bins.Place, 0, len(e.Goods)+len(e.Materials))
	for i := range e.Goods {
		l := &e.Goods[i]
		out = append(out, bins.Place{LineNo: l.LineNo, Warehouse: e.Warehouse(), Bin: &l.BinID})
	}
	for i := range e.Materials {
		l := &e.Materials[i]
		out = append(out, bins.Place{LineNo: l.LineNo, Warehouse: e.Warehouse(), Bin: &l.BinID})
	}
	return out
}

// RecordState runs after saving the parts and before committing. A closed
// order must have been posted by this same transaction.
func RecordState(ctx context.Context, e *WorkOrder) error {
	if e.Status == state.Closed && !e.IsPosted() {
		return apperror.NewValidation("Чтобы закрыть заказ-наряд, проведите его")
	}
	at := time.Now()
	last, err := work_order_history.Register.SliceLast(ctx, at, information.Filter{"work_order_id": e.ID})
	if err != nil {
		return err
	}
	if len(last) > 0 && last[0].StateID == *e.StateID && last[0].Status == e.Status {
		return nil
	}
	author, _ := id.Parse(appctx.GetUserID(ctx))
	return work_order_history.Register.Set(ctx, work_order_history.Record{RecordBase: information.RecordBase{Period: at},
		WorkOrderID: e.ID, StateID: *e.StateID, Status: e.Status, AuthorID: author})
}
