package month_closing

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// pileKey is the goods of one line of a work order that one warehouse gave.
type pileKey struct {
	stockKey
	order id.ID
	line  string
}

// pile is what the month does to goods in the workshop.
//
// What is returned comes first out of what earlier months gave, at the cost it
// has: that is known before the month's averages, so it comes to the warehouse
// like a purchase. The rest is returned out of what this month gave, at the same
// average it was given at: together they change no average, and only what the
// month gave for good is among what left the warehouse. So goods that go to the
// workshop and back never make the averages depend on each other.
type pile struct {
	pileKey
	opening batch
	// revalued is what the new prices of earlier receipts add to the opening.
	revalued types.MinorUnits
	// issued, returned and consumed are the movements in the order of their dates.
	issued, returned, consumed []passage
	earlier                    batch          // returned of what earlier months gave
	again                      types.Quantity // returned of what this month gave
}

// passage is a quantity that went to the workshop or left it at a moment.
type passage struct {
	at       time.Time
	quantity types.Quantity
	workCode string // of the work a material was consumed by
}

func total(passages []passage) types.Quantity {
	var sum types.Quantity
	for _, p := range passages {
		sum += p.quantity
	}
	return sum
}

// kept is what of the month's issues did not come back within it.
func (p *pile) kept() types.Quantity { return total(p.issued) - p.again }

// use is what a closed work order took of an item of a warehouse: the goods it
// sold or, with a code, the materials of a work.
type use struct {
	stockKey
	workLine
}

func (m *month) pile(warehouse, item, char, order id.ID, line string) *pile {
	key := pileKey{stockKey{warehouse, item, char}, order, line}
	p, ok := m.piles[key]
	if !ok {
		p = &pile{pileKey: key}
		m.piles[key] = p
		s := m.stock(warehouse, item, char)
		s.piles = append(s.piles, p)
	}
	return p
}

// readWorkshop collects the issues, the returns and what the closed work orders
// consumed, whatever has become of the option since.
func (m *month) readWorkshop(ctx context.Context, from, to time.Time, own accumulation.Filter) error {
	movements, err := work_in_progress.Register.MovementsBetween(ctx, from, to, own)
	if err != nil {
		return err
	}
	for _, w := range movements {
		p, moved := m.pile(w.WarehouseID, w.ItemID, w.CharacteristicID, w.WorkOrderID, w.LineCode), passage{at: w.Period, quantity: w.Quantity, workCode: w.WorkCode}
		switch {
		case w.RecordType == entity.RecordTypeReceipt:
			p.issued = append(p.issued, moved)
		case w.RecorderID == w.WorkOrderID:
			p.consumed = append(p.consumed, moved)
			m.used[use{p.stockKey, workLine{w.WorkOrderID, w.WorkCode}}] += w.Quantity
		default:
			p.returned = append(p.returned, moved)
		}
	}
	return nil
}

// besideWorkshop is what of a work order's sale or material the warehouse
// itself gave: the rest came from the workshop, and an issue took it out of the
// warehouse before.
func (m *month) besideWorkshop(from use, quantity types.Quantity) types.Quantity {
	used := min(quantity, m.used[from])
	m.used[from] -= used
	return quantity - used
}

// settleReturns splits the returns between what earlier months gave and what
// this one did. It runs before the averages are known.
func (m *month) settleReturns(ctx context.Context) error {
	for from, left := range m.used {
		if left.IsPositive() {
			return apperror.NewValidation("Проверьте движения заказ-наряда. Для расхода из цеха нет реализации в этом месяце").WithDetail("workOrderId", from.order)
		}
	}
	for _, key := range m.order {
		s := m.stocks[key]
		for _, p := range s.piles {
			returned := total(p.returned)
			p.earlier.quantity = min(returned, p.opening.quantity)
			p.again = returned - p.earlier.quantity
			if p.kept().IsNegative() || total(p.consumed) > p.opening.quantity+total(p.issued)-returned {
				return pileShort(ctx, p)
			}
			var err error
			opening := p.opening
			if p.earlier, err = opening.take(p.earlier.quantity); err != nil {
				return fmt.Errorf("cost of what is returned from the workshop: %w", err)
			}
			s.returned.add(p.earlier.quantity, p.earlier.cost)
		}
	}
	return nil
}

// writePile records what the pile did. kept is the cost of the goods the month
// gave for good, again of those it gave and took back. Each issue and return
// has a row in the workshop and the opposite one in the warehouse, at its own
// moment, so the workshop's cost is right on any day of a closed month.
func (m *month) writePile(out *accumulation.Movements, p *pile, kept, again types.MinorUnits) error {
	row := func(at time.Time, operation inventory_cost.Operation, b batch) (inWorkshop, inWarehouse inventory_cost.Movement) {
		inWarehouse = inventory_cost.Movement{
			MovementBase: entity.MovementBase{Period: at}, OrganizationID: *m.closing.OrganizationID,
			WarehouseID: p.warehouse, ItemID: p.item, CharacteristicID: p.char,
			CurrencyID: m.closing.CurrencyID, Operation: operation, Quantity: b.quantity, Amount: b.cost,
		}
		inWorkshop = inWarehouse
		inWorkshop.WorkOrderID, inWorkshop.LineCode = p.order, p.line
		return inWorkshop, inWarehouse
	}
	if p.revalued != 0 {
		inWorkshop, _ := row(m.at, "", batch{cost: max(p.revalued, -p.revalued)})
		inWorkshop.Period = m.from
		if p.revalued.IsPositive() {
			inventory_cost.Register.Receipt(out, inWorkshop)
		} else {
			inventory_cost.Register.Expense(out, inWorkshop)
		}
	}
	left := p.opening
	given := batch{total(p.issued), kept + again}
	for _, i := range p.issued {
		part, err := given.take(i.quantity)
		if err != nil {
			return fmt.Errorf("cost of an issue to the workshop: %w", err)
		}
		left.add(part.quantity, part.cost)
		inWorkshop, inWarehouse := row(i.at, inventory_cost.Issue, part)
		inventory_cost.Register.Expense(out, inWarehouse)
		inventory_cost.Register.Receipt(out, inWorkshop)
	}
	earlier, same := p.earlier, batch{p.again, again}
	for _, r := range p.returned {
		part, err := earlier.take(min(r.quantity, earlier.quantity))
		if err != nil {
			return fmt.Errorf("cost of a return from the workshop: %w", err)
		}
		rest, err := same.take(r.quantity - part.quantity)
		if err != nil {
			return fmt.Errorf("cost of a return from the workshop: %w", err)
		}
		part.add(rest.quantity, rest.cost)
		left.add(-part.quantity, -part.cost)
		inWorkshop, inWarehouse := row(r.at, inventory_cost.Return, part)
		inventory_cost.Register.Expense(out, inWorkshop)
		inventory_cost.Register.Receipt(out, inWarehouse)
	}
	for _, c := range p.consumed {
		part, err := left.take(c.quantity)
		if err != nil {
			return fmt.Errorf("cost of what a work order consumed: %w", err)
		}
		inWorkshop, _ := row(c.at, inventory_cost.Consumption, part)
		inventory_cost.Register.Expense(out, inWorkshop)
		to := m.goods[p.order]
		to.item, to.char = p.item, p.char
		if c.workCode != "" {
			to = m.works[workLine{p.order, c.workCode}]
		}
		m.charge(out, p.stockKey, to, part.cost, sales.CostSold)
	}
	return nil
}

// pileShort names the goods more of which left the workshop than the cost of
// what it was given covers.
func pileShort(ctx context.Context, p *pile) error {
	order := entity.NewTypedRef(work_order.Definition.Key, p.order)
	name, err := names(ctx, p.stockKey, order)
	if err != nil {
		return err
	}
	return apperror.NewBusinessRule(CodeStockShort, fmt.Sprintf(
		"Из цеха выбыло больше, чем учтено в себестоимости выданного: %s, %s, %s. Закройте по порядку месяцы, в которых детали выдавали",
		name(order, "заказ-наряд"), name(p.goods(), "номенклатура"), name(p.place(), "склад"))).
		WithDetail("workOrderId", p.order).WithDetail("warehouseId", p.warehouse).WithDetail("itemId", p.item)
}
