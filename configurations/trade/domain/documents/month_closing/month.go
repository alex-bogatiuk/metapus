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
	writtenOff     types.Quantity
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

// gone is what left the warehouses: sold and written off.
func (s *stock) gone() types.Quantity {
	gone := s.writtenOff
	for _, quantity := range s.sold {
		gone += quantity
	}
	return gone
}

// month is the calculation of one closing.
type month struct {
	closing *MonthClosing
	at      time.Time
	stocks  map[stockKey]*stock
	order   []stockKey
	// transfers are the month's transfers by item, in the order first moved.
	transfers map[id.ID][]costing.Transfer
	moved     []id.ID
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
		m.stock(b.WarehouseID, b.ItemID).opening.add(b.Quantity, b.Amount)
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
	works := make(map[workLine]sale)
	for _, s := range sold {
		if !s.Quantity.IsPositive() {
			continue // cost-only rows from the previous closing
		}
		to := sale{workLine{s.WorkOrderID, s.WorkCode}, s.CustomerID, s.ItemID}
		if !id.IsNil(s.WarehouseID) {
			m.stock(s.WarehouseID, s.ItemID).deliver(to, s.Quantity)
		} else if s.WorkCode != "" {
			works[to.workLine] = to
		}
	}
	operations, err := stock_operations.Register.Turnovers(ctx, from, to, own)
	if err != nil {
		return err
	}
	return m.readOperations(operations, works)
}

// readOperations sorts out the warehouse documents of the month. The rows may
// also hold the cost an earlier posting of the closing wrote: it is not read.
func (m *month) readOperations(operations []stock_operations.Movement, works map[workLine]sale) error {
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
			to, ok := works[workLine{o.WorkOrderID, o.WorkCode}]
			if !ok {
				return apperror.NewValidation("Проверьте движения заказ-наряда. Для расхода материала нет реализации работы в этом месяце")
			}
			m.stock(o.WarehouseID, o.ItemID).deliver(to, o.Quantity)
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
		places[key.item] = append(places[key.item], costing.Stock{
			Warehouse: key.warehouse, Gone: s.gone(),
			Quantity: s.opening.quantity + s.bought.quantity + s.found.quantity,
			Cost:     s.opening.cost + s.bought.cost + s.found.cost,
		})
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

// write records the month. What was sold and written off takes its part of the
// cost that is left after the transfers; the buyers and the write-off share it,
// and the last takes what is left, so the shares add up to it.
func (m *month) write(ctx context.Context, out *accumulation.Movements) error {
	base := entity.MovementBase{Period: m.at}
	organization, currency := *m.closing.OrganizationID, m.closing.CurrencyID
	for _, key := range m.order {
		s := m.stocks[key]
		movement := func(b batch) inventory_cost.Movement {
			return inventory_cost.Movement{
				MovementBase: base, OrganizationID: organization, WarehouseID: key.warehouse, ItemID: key.item, CurrencyID: currency,
				Quantity: b.quantity, Amount: b.cost,
			}
		}
		left := s.opening
		for _, came := range []batch{s.bought, s.found, s.received} {
			if came != (batch{}) {
				inventory_cost.Register.Receipt(out, movement(came))
				left.add(came.quantity, came.cost)
			}
		}
		if s.sent != (batch{}) {
			inventory_cost.Register.Expense(out, movement(s.sent))
			left.add(-s.sent.quantity, -s.sent.cost)
		}
		gone := batch{quantity: s.gone()}
		if gone.quantity.IsZero() {
			continue
		}
		if gone.quantity > left.quantity {
			return stockShort(ctx, key)
		}
		var err error
		if gone.cost, err = proportion.Of(left.cost, gone.quantity, left.quantity); err != nil {
			return fmt.Errorf("cost of what left the warehouse: %w", err)
		}
		inventory_cost.Register.Expense(out, movement(gone))
		share := func(quantity types.Quantity) (types.MinorUnits, error) {
			part, err := proportion.Of(gone.cost, quantity, gone.quantity)
			gone.add(-quantity, -part)
			return part, err
		}
		for _, to := range s.destinations {
			cost, err := share(s.sold[to])
			if err != nil {
				return fmt.Errorf("cost of a customer's sales: %w", err)
			}
			if cost == 0 {
				continue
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
				MovementBase: base, OrganizationID: organization, WarehouseID: warehouseID, ItemID: to.item, CustomerID: to.customer, CurrencyID: currency,
				WorkOrderID: to.order, WorkCode: to.code, Cost: cost,
			})
		}
		if s.writtenOff.IsZero() {
			continue
		}
		cost, err := share(s.writtenOff)
		if err != nil {
			return fmt.Errorf("cost of the write-offs: %w", err)
		}
		m.writeOperation(out, stock_operations.Movement{Kind: stock_operations.WriteOff, WarehouseID: key.warehouse, ItemID: key.item, Cost: cost})
	}
	for _, moved := range m.moved {
		for _, t := range m.transfers[moved] {
			m.writeOperation(out, stock_operations.Movement{Kind: stock_operations.Transfer, WarehouseID: t.From, ToWarehouseID: t.To, ItemID: moved, Cost: t.Cost})
		}
	}
	return nil
}

func (m *month) writeOperation(out *accumulation.Movements, o stock_operations.Movement) {
	if o.Cost == 0 {
		return
	}
	o.Period, o.OrganizationID, o.CurrencyID = m.at, *m.closing.OrganizationID, m.closing.CurrencyID
	stock_operations.Register.Turnover(out, o)
}

// stockShort names the goods more of which left the warehouse than the cost
// covers. An object the user may not read is named by its kind.
func stockShort(ctx context.Context, key stockKey) error {
	goods, place := entity.NewTypedRef(item.Definition.Key, key.item), entity.NewTypedRef(warehouse.Definition.Key, key.warehouse)
	names, err := inventory_cost.Register.Present(ctx, []entity.TypedRef{goods, place})
	if err != nil {
		return err
	}
	name := func(ref entity.TypedRef, kind string) string {
		if named := names[ref].Presentation; named != "" {
			return kind + " «" + named + "»"
		}
		return kind
	}
	return apperror.NewBusinessRule(CodeStockShort, fmt.Sprintf(
		"Выбыло больше, чем учтено в себестоимости запасов: %s, %s. Закройте предыдущие месяцы по порядку", name(goods, "номенклатура"), name(place, "склад"))).
		WithDetail("warehouseId", key.warehouse).WithDetail("itemId", key.item)
}
