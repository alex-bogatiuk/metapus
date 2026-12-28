package month_closing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/costing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// stockKey is an item at a warehouse.
type stockKey struct{ warehouse, item id.ID }

// batch is a quantity with its cost.
type batch struct {
	quantity types.Quantity
	cost     types.MinorUnits
}

func (b *batch) add(quantity types.Quantity, cost types.MinorUnits) {
	b.quantity, b.cost = b.quantity+quantity, b.cost+cost
}

// take splits quantity off the batch with its part of the cost. The last to
// take gets what is left, so the parts add up to the batch.
func (b *batch) take(quantity types.Quantity) (batch, error) {
	if quantity.IsZero() {
		return batch{}, nil
	}
	cost, err := proportion.Of(b.cost, quantity, b.quantity)
	if err != nil {
		return batch{}, err
	}
	b.add(-quantity, -cost)
	return batch{quantity, cost}, nil
}

// A work code is only unique within one order. A commercial sale of goods
// has no code, but may still belong to a work order.
type workLine struct {
	order id.ID
	code  string
}

type sale struct {
	workLine
	customer, item id.ID
}

// stock is what the month does to an item at a warehouse.
type stock struct {
	opening, bought, found batch
	// received and sent are the transfers from and to other warehouses.
	received, sent batch
	// returned came back from the workshop, given in earlier months. piles are
	// what the workshop has and had of the stock.
	returned   batch
	piles      []*pile
	writtenOff types.Quantity
	// A sale takes either the goods sold or the materials of a work.
	sold         map[sale]types.Quantity
	destinations []sale
}

func (s *stock) deliver(to sale, quantity types.Quantity) {
	if _, ok := s.sold[to]; !ok {
		s.destinations = append(s.destinations, to)
	}
	s.sold[to] += quantity
}

// came is what the warehouse had at the month's start and what came to it from
// outside the warehouses.
func (s *stock) came() batch {
	came := s.opening
	for _, b := range []batch{s.bought, s.found, s.returned} {
		came.add(b.quantity, b.cost)
	}
	return came
}

// disposed is what was sold and written off.
func (s *stock) disposed() types.Quantity {
	disposed := s.writtenOff
	for _, quantity := range s.sold {
		disposed += quantity
	}
	return disposed
}

// gone is what left the warehouses: disposed of or given to the workshop, which
// did not return it in the month.
func (s *stock) gone() types.Quantity {
	gone := s.disposed()
	for _, p := range s.piles {
		gone += p.kept()
	}
	return gone
}

// month is the calculation of one closing.
type month struct {
	closing *MonthClosing
	at      time.Time
	stocks  map[stockKey]*stock
	order   []stockKey
	piles   map[pileKey]*pile
	// used is what the closed work orders took from the workshop. goods and works
	// are the sales that bear its cost: of a work order's goods and of a work.
	used  map[use]types.Quantity
	goods map[id.ID]sale
	works map[workLine]sale
	// transfers are the month's transfers by item, in the order first moved.
	transfers map[id.ID][]costing.Transfer
	moved     []id.ID
}

func newMonth(closing *MonthClosing, at time.Time) *month {
	return &month{
		closing: closing, at: at, stocks: map[stockKey]*stock{}, piles: map[pileKey]*pile{},
		used: map[use]types.Quantity{}, goods: map[id.ID]sale{}, works: map[workLine]sale{},
	}
}

func (m *month) stock(warehouse, item id.ID) *stock {
	key := stockKey{warehouse, item}
	s, ok := m.stocks[key]
	if !ok {
		s = &stock{sold: map[sale]types.Quantity{}}
		m.stocks[key] = s
		m.order = append(m.order, key)
	}
	return s
}

// read collects the stock's cost at the month's start and what the documents
// of the month moved.
func (m *month) read(ctx context.Context, from, to time.Time, own accumulation.Filter) error {
	currency := m.closing.CurrencyID
	opening, err := inventory_cost.Register.BalancesAt(ctx, from, own)
	if err != nil {
		return err
	}
	for _, b := range opening {
		if b.CurrencyID != currency {
			return apperror.NewBusinessRule(CodeOtherCurrency, "Себестоимость запасов на начало месяца ведётся в другой валюте учёта")
		}
		if b.InWorkshop() {
			m.pile(b.WarehouseID, b.ItemID, b.WorkOrderID, b.LineCode).opening.add(b.Quantity, b.Amount)
			continue
		}
		m.stock(b.WarehouseID, b.ItemID).opening.add(b.Quantity, b.Amount)
	}
	if err := m.readWorkshop(ctx, from, to, own); err != nil {
		return err
	}
	bought, err := purchases.Register.Turnovers(ctx, from, to, own)
	if err != nil {
		return err
	}
	for _, p := range bought {
		if p.CurrencyID != currency {
			return apperror.NewBusinessRule(CodeOtherCurrency, "В месяце есть поступления в другой валюте: себестоимость считается в одной валюте учёта")
		}
		m.stock(p.WarehouseID, p.ItemID).bought.add(p.Quantity, p.Amount)
	}
	sold, err := sales.Register.Turnovers(ctx, from, to, own)
	if err != nil {
		return err
	}
	for _, s := range sold {
		if !s.Quantity.IsPositive() {
			continue // cost-only rows from the previous closing
		}
		to := sale{workLine{s.WorkOrderID, s.WorkCode}, s.CustomerID, s.ItemID}
		if !id.IsNil(s.WarehouseID) {
			from := use{stockKey{s.WarehouseID, s.ItemID}, to.workLine}
			if beside := m.besideWorkshop(from, s.Quantity); beside.IsPositive() {
				m.stock(s.WarehouseID, s.ItemID).deliver(to, beside)
			}
			m.goods[s.WorkOrderID] = to
		} else if s.WorkCode != "" {
			m.works[to.workLine] = to
		}
	}
	operations, err := stock_operations.Register.Turnovers(ctx, from, to, own)
	if err != nil {
		return err
	}
	return m.readOperations(operations)
}

// readOperations sorts out the warehouse documents of the month. The rows may
// also hold the cost an earlier posting of the closing wrote: it is not read.
func (m *month) readOperations(operations []stock_operations.Movement) error {
	type route struct{ from, to, item id.ID }
	sent := map[route]types.Quantity{}
	var routes []route
	for _, o := range operations {
		if !o.Quantity.IsPositive() {
			continue
		}
		switch o.Kind {
		case stock_operations.Surplus:
			if o.CurrencyID != m.closing.CurrencyID {
				return apperror.NewBusinessRule(CodeOtherCurrency, "В месяце есть оприходования в другой валюте: себестоимость считается в одной валюте учёта")
			}
			m.stock(o.WarehouseID, o.ItemID).found.add(o.Quantity, o.Cost)
		case stock_operations.Consumption:
			if o.CurrencyID != m.closing.CurrencyID {
				return apperror.NewBusinessRule(CodeOtherCurrency, "У материалов заказ-наряда другая валюта учёта")
			}
			work := workLine{o.WorkOrderID, o.WorkCode}
			to, ok := m.works[work]
			if !ok {
				return apperror.NewValidation("Проверьте движения заказ-наряда. Для расхода материала нет реализации работы в этом месяце")
			}
			if beside := m.besideWorkshop(use{stockKey{o.WarehouseID, o.ItemID}, work}, o.Quantity); beside.IsPositive() {
				m.stock(o.WarehouseID, o.ItemID).deliver(to, beside)
			}
		case stock_operations.WriteOff:
			m.stock(o.WarehouseID, o.ItemID).writtenOff += o.Quantity
		case stock_operations.Transfer:
			m.stock(o.WarehouseID, o.ItemID)
			m.stock(o.ToWarehouseID, o.ItemID)
			r := route{o.WarehouseID, o.ToWarehouseID, o.ItemID}
			if _, ok := sent[r]; !ok {
				routes = append(routes, r)
			}
			sent[r] += o.Quantity
		}
	}
	m.transfers = map[id.ID][]costing.Transfer{}
	for _, r := range routes {
		if _, ok := m.transfers[r.item]; !ok {
			m.moved = append(m.moved, r.item)
		}
		m.transfers[r.item] = append(m.transfers[r.item], costing.Transfer{From: r.from, To: r.to, Quantity: sent[r]})
	}
	return nil
}

// costTransfers finds what the transfers of each item cost.
func (m *month) costTransfers(ctx context.Context) error {
	places := map[id.ID][]costing.Stock{}
	for _, key := range m.order {
		if len(m.transfers[key.item]) == 0 {
			continue
		}
		s := m.stocks[key]
		came := s.came()
		places[key.item] = append(places[key.item], costing.Stock{Warehouse: key.warehouse, Quantity: came.quantity, Cost: came.cost, Gone: s.gone()})
	}
	for _, moved := range m.moved {
		transfers := m.transfers[moved]
		if err := costing.CostTransfers(places[moved], transfers); err != nil {
			if short, ok := errors.AsType[*costing.ShortError](err); ok {
				return stockShort(ctx, stockKey{short.Warehouse, moved})
			}
			return fmt.Errorf("cost of the month's transfers: %w", err)
		}
		for _, t := range transfers {
			m.stock(t.From, moved).sent.add(t.Quantity, t.Cost)
			m.stock(t.To, moved).received.add(t.Quantity, t.Cost)
		}
	}
	return nil
}

// write records the month. What was sold, written off and given to the workshop
// takes its part of the cost that is left after the transfers; they share it, and
// the last takes what is left, so the shares add up to it.
func (m *month) write(ctx context.Context, out *accumulation.Movements) error {
	for _, key := range m.order {
		if err := m.writeStock(ctx, out, key); err != nil {
			return err
		}
	}
	for _, moved := range m.moved {
		for _, t := range m.transfers[moved] {
			m.writeOperation(out, stock_operations.Movement{Kind: stock_operations.Transfer, WarehouseID: t.From, ToWarehouseID: t.To, ItemID: moved, Cost: t.Cost})
		}
	}
	return nil
}

func (m *month) writeStock(ctx context.Context, out *accumulation.Movements, key stockKey) error {
	s := m.stocks[key]
	movement := func(b batch) inventory_cost.Movement {
		return inventory_cost.Movement{
			MovementBase: entity.MovementBase{Period: m.at}, OrganizationID: *m.closing.OrganizationID, WarehouseID: key.warehouse, ItemID: key.item,
			CurrencyID: m.closing.CurrencyID, Quantity: b.quantity, Amount: b.cost,
		}
	}
	for _, came := range []batch{s.bought, s.found, s.received} {
		if came != (batch{}) {
			inventory_cost.Register.Receipt(out, movement(came))
		}
	}
	had := s.came()
	had.add(s.received.quantity, s.received.cost)
	left := had
	if s.sent != (batch{}) {
		inventory_cost.Register.Expense(out, movement(s.sent))
		left.add(-s.sent.quantity, -s.sent.cost)
	}
	if s.gone() > left.quantity {
		return stockShort(ctx, key)
	}
	gone, err := left.take(s.gone())
	if err != nil {
		return fmt.Errorf("cost of what left the warehouse: %w", err)
	}
	disposed := batch{quantity: s.disposed()}
	for _, to := range s.destinations {
		part, err := gone.take(s.sold[to])
		if err != nil {
			return fmt.Errorf("cost of a customer's sales: %w", err)
		}
		disposed.cost += part.cost
		m.charge(out, key, to, part.cost)
	}
	if !s.writtenOff.IsZero() {
		part, err := gone.take(s.writtenOff)
		if err != nil {
			return fmt.Errorf("cost of the write-offs: %w", err)
		}
		disposed.cost += part.cost
		m.writeOperation(out, stock_operations.Movement{Kind: stock_operations.WriteOff, WarehouseID: key.warehouse, ItemID: key.item, Cost: part.cost})
	}
	if !disposed.quantity.IsZero() {
		inventory_cost.Register.Expense(out, movement(disposed))
	}
	for _, p := range s.piles {
		kept, err := gone.take(p.kept())
		if err != nil {
			return fmt.Errorf("cost of what the workshop was given: %w", err)
		}
		var again types.MinorUnits
		if p.again.IsPositive() {
			if !had.quantity.IsPositive() {
				return stockShort(ctx, key)
			}
			if again, err = proportion.Of(had.cost, p.again, had.quantity); err != nil {
				return fmt.Errorf("cost of what the workshop was given and returned: %w", err)
			}
		}
		if err := m.writePile(out, p, kept.cost, again); err != nil {
			return err
		}
	}
	return nil
}

// charge gives a sale the cost of the goods it took: those sold, or the
// materials of a work.
func (m *month) charge(out *accumulation.Movements, key stockKey, to sale, cost types.MinorUnits) {
	if cost == 0 {
		return
	}
	warehouseID := key.warehouse
	if to.code != "" {
		// The warehouse operation names the material. The cost in sales
		// follows the work, which itself has no stock or warehouse.
		m.writeOperation(out, stock_operations.Movement{
			Kind: stock_operations.Consumption, WarehouseID: key.warehouse, ItemID: key.item, WorkOrderID: to.order, WorkCode: to.code, Cost: cost,
		})
		warehouseID = id.Nil()
	}
	sales.Register.Turnover(out, sales.Movement{
		MovementBase: entity.MovementBase{Period: m.at}, OrganizationID: *m.closing.OrganizationID, WarehouseID: warehouseID, ItemID: to.item,
		CustomerID: to.customer, CurrencyID: m.closing.CurrencyID, WorkOrderID: to.order, WorkCode: to.code, Cost: cost,
	})
}

func (m *month) writeOperation(out *accumulation.Movements, o stock_operations.Movement) {
	if o.Cost == 0 {
		return
	}
	o.Period, o.OrganizationID, o.CurrencyID = m.at, *m.closing.OrganizationID, m.closing.CurrencyID
	stock_operations.Register.Turnover(out, o)
}

func (k stockKey) goods() entity.TypedRef { return entity.NewTypedRef(item.Definition.Key, k.item) }

func (k stockKey) place() entity.TypedRef {
	return entity.NewTypedRef(warehouse.Definition.Key, k.warehouse)
}

// names names the stock's item and warehouse and the others for a message. An
// object the user may not read is named by its kind.
func names(ctx context.Context, key stockKey, others ...entity.TypedRef) (func(ref entity.TypedRef, kind string) string, error) {
	named, err := inventory_cost.Register.Present(ctx, append(others, key.goods(), key.place()))
	if err != nil {
		return nil, err
	}
	return func(ref entity.TypedRef, kind string) string {
		if name := named[ref].Presentation; name != "" {
			return kind + " «" + name + "»"
		}
		return kind
	}, nil
}

// stockShort names the goods more of which left the warehouse than the cost
// covers.
func stockShort(ctx context.Context, key stockKey) error {
	name, err := names(ctx, key)
	if err != nil {
		return err
	}
	return apperror.NewBusinessRule(CodeStockShort, fmt.Sprintf(
		"Выбыло больше, чем учтено в себестоимости запасов: %s, %s. Закройте предыдущие месяцы по порядку", name(key.goods(), "номенклатура"), name(key.place(), "склад"))).
		WithDetail("warehouseId", key.warehouse).WithDetail("itemId", key.item)
}
