package month_closing

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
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

// _adjusted are the kinds of warehouse operations of returns and corrections.
var _adjusted = []stock_operations.Kind{stock_operations.SalesReturn, stock_operations.SalesCorrection, stock_operations.PurchaseReturn, stock_operations.PurchaseCorrection}

// _kinds tell by the document that wrote a row what operation of the warehouse
// it is. A retail return has none: its receipt writes no operation.
var _kinds = map[string]stock_operations.Kind{
	sales_return.Definition.Name:        stock_operations.SalesReturn,
	sales_correction.Definition.Name:    stock_operations.SalesCorrection,
	purchase_return.Definition.Name:     stock_operations.PurchaseReturn,
	purchase_correction.Definition.Name: stock_operations.PurchaseCorrection,
}

// origin is the invoice an adjustment changes: its month and where the goods
// of each item went from or came to.
type origin struct {
	from, to   time.Time
	at         time.Time
	warehouses map[itemKey]id.ID
}

func (m *month) originOf(ref entity.TypedRef, period time.Time) *origin {
	day := types.DateOf(period, m.loc)
	o := &origin{from: day.MonthStart().Start(m.loc), to: day.NextMonthStart().Start(m.loc), at: period, warehouses: map[itemKey]id.ID{}}
	m.origins[ref] = o
	return o
}

func (m *month) saleOf(ctx context.Context, ref entity.TypedRef) (*origin, error) {
	if o, ok := m.origins[ref]; ok {
		return o, nil
	}
	rows, err := sales.Register.Movements(ctx, ref.ID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, apperror.NewValidation("Проверьте движения возвратов: не найдена продажа, которую возвращают")
	}
	o := m.originOf(ref, rows[0].Period)
	for _, r := range rows {
		if !id.IsNil(r.WarehouseID) {
			o.warehouses[itemKey{r.ItemID, r.CharacteristicID}] = r.WarehouseID
		}
	}
	return o, nil
}

func (m *month) receiptOf(ctx context.Context, ref entity.TypedRef) (*origin, error) {
	if o, ok := m.origins[ref]; ok {
		return o, nil
	}
	rows, err := purchases.Register.Movements(ctx, ref.ID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, apperror.NewValidation("Проверьте движения корректировок: не найдено поступление, которое они меняют")
	}
	o := m.originOf(ref, rows[0].Period)
	for _, r := range rows {
		o.warehouses[itemKey{r.ItemID, r.CharacteristicID}] = r.WarehouseID
	}
	return o, nil
}

// requireClosed refuses to take a cost from a month no closing has costed.
func (m *month) requireClosed(ctx context.Context, o *origin) error {
	costed, err := inventory_cost.Register.MovementsBetween(ctx, o.from, o.to, accumulation.Filter{"organization_id": *m.closing.OrganizationID})
	if err != nil {
		return err
	}
	if len(costed) == 0 {
		return apperror.NewBusinessRule(CodeOriginOpen, fmt.Sprintf(
			"В месяце есть возвраты или корректировки по накладным за %s, а этот месяц не закрыт. Сначала закройте его: из него берётся себестоимость", o.from.Format("01.2006")))
	}
	return nil
}

// customerReturn is goods a customer gave back.
type customerReturn struct {
	key  stockKey // where they came to
	to   sale
	kind stock_operations.Kind // "" for a retail receipt
	batch
}

// readCustomerReturns takes back what customers returned. Goods sold in this
// month are not sold after all; brought to another warehouse, they moved
// there. Goods of an earlier month come at the cost of their sale.
func (m *month) readCustomerReturns(ctx context.Context, from, to time.Time, own accumulation.Filter) error {
	rows, err := sales.Register.MovementsBetween(ctx, from, to, own)
	if err != nil {
		return err
	}
	lots := map[lotKey]bool{}
	for _, r := range rows {
		if !r.Quantity.IsNegative() || id.IsNil(r.WarehouseID) {
			continue
		}
		source, err := m.saleOf(ctx, r.SourceDocument)
		if err != nil {
			return err
		}
		quantity := -r.Quantity
		ik := itemKey{r.ItemID, r.CharacteristicID}
		given := customerReturn{
			key:   stockKey{r.WarehouseID, r.ItemID, r.CharacteristicID},
			to:    sale{customer: r.CustomerID, item: r.ItemID, char: r.CharacteristicID},
			kind:  _kinds[r.RecorderType],
			batch: batch{quantity: quantity},
		}
		if source.from.Before(from) {
			lots[lotKey{source.from, stockKey{source.warehouses[ik], r.ItemID, r.CharacteristicID}, r.CustomerID}] = true
			continue
		}
		sold := stockKey{source.warehouses[ik], r.ItemID, r.CharacteristicID}
		s := m.stock(sold.warehouse, sold.item, sold.char)
		if s.sold[given.to] -= quantity; s.sold[given.to].IsNegative() {
			return stockShort(ctx, sold)
		}
		if sold == given.key {
			if given.kind != "" {
				b := s.undone[given.kind]
				b.add(quantity, 0)
				s.undone[given.kind] = b
			}
			continue
		}
		way := route{sold.warehouse, given.key.warehouse, r.ItemID, r.CharacteristicID}
		m.send(way, quantity)
		m.elsewhere[way] = append(m.elsewhere[way], given)
	}
	keys := make([]lotKey, 0, len(lots))
	for key := range lots {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b lotKey) int {
		return cmp.Or(
			a.month.Compare(b.month),
			cmp.Compare(a.warehouse.String(), b.warehouse.String()),
			cmp.Compare(a.item.String(), b.item.String()),
			cmp.Compare(a.char.String(), b.char.String()),
			cmp.Compare(a.customer.String(), b.customer.String()),
		)
	})
	for _, key := range keys {
		if err := m.restore(ctx, key, from, to); err != nil {
			return err
		}
	}
	return nil
}

// lotKey is what a customer took of an item from a warehouse in a month: the
// closing costed it as a whole.
type lotKey struct {
	month time.Time
	stockKey
	customer id.ID
}

// restore costs the returns of one lot. All its returns take their parts of the
// lot's cost in the order of their dates, those of earlier months first, so a lot
// returned in any number of parts gives back exactly what it cost.
func (m *month) restore(ctx context.Context, key lotKey, from, to time.Time) error {
	end := types.DateOf(key.month, m.loc).NextMonthStart().Start(m.loc)
	if err := m.requireClosed(ctx, &origin{from: key.month, to: end}); err != nil {
		return err
	}
	rows, err := sales.Register.MovementsBetween(ctx, key.month, to, accumulation.Filter{
		"organization_id": *m.closing.OrganizationID, "item_id": key.item, "characteristic_id": key.char, "customer_id": key.customer, "work_order_id": id.Nil(),
	})
	if err != nil {
		return err
	}
	var lot batch
	var given []sales.Movement
	for _, r := range rows {
		if r.Quantity.IsNegative() {
			if id.IsNil(r.WarehouseID) {
				continue
			}
			source, err := m.saleOf(ctx, r.SourceDocument)
			if err != nil {
				return err
			}
			if !source.from.Equal(key.month) || source.warehouses[itemKey{key.item, key.char}] != key.warehouse {
				continue
			}
			if r.Period.Before(end) {
				lot.quantity += r.Quantity // the lot was costed without it
			} else {
				given = append(given, r)
			}
			continue
		}
		if r.Period.Before(end) && r.WarehouseID == key.warehouse && (r.Quantity.IsPositive() || r.CostKind == sales.CostSold) {
			lot.add(r.Quantity, r.Cost)
		}
	}
	slices.SortStableFunc(given, func(a, b sales.Movement) int {
		return cmp.Or(a.Period.Compare(b.Period), cmp.Compare(a.RecorderID.String(), b.RecorderID.String()))
	})
	for _, r := range given {
		if -r.Quantity > lot.quantity {
			return stockShort(ctx, key.stockKey)
		}
		part, err := lot.take(-r.Quantity)
		if err != nil {
			return fmt.Errorf("cost of a customer's return: %w", err)
		}
		if r.Period.Before(from) {
			continue
		}
		m.stock(r.WarehouseID, r.ItemID, r.CharacteristicID).salesReturned.add(part.quantity, part.cost)
		m.returns = append(m.returns, customerReturn{
			key:   stockKey{r.WarehouseID, r.ItemID, r.CharacteristicID},
			to:    sale{customer: r.CustomerID, item: r.ItemID, char: r.CharacteristicID},
			kind:  _kinds[r.RecorderType],
			batch: part,
		})
	}
	return nil
}

// writeReturns takes the cost of the returns off the sales.
func (m *month) writeReturns(out *accumulation.Movements) {
	for _, r := range m.returns {
		m.writeReturn(out, r, r.cost)
	}
}

func (m *month) writeReturn(out *accumulation.Movements, r customerReturn, cost types.MinorUnits) {
	m.charge(out, r.key, r.to, -cost, sales.CostRestored)
	if r.kind != "" {
		m.writeOperation(out, stock_operations.Movement{Kind: r.kind, WarehouseID: r.key.warehouse, ItemID: r.key.item, CharacteristicID: r.key.char, Cost: cost})
	}
}

// writeElsewhere gives the goods sold in this month from one warehouse and
// returned to another their part of the cost of the way.
func (m *month) writeElsewhere(out *accumulation.Movements, way route, moved *batch) error {
	for _, r := range m.elsewhere[way] {
		part, err := moved.take(r.quantity)
		if err != nil {
			return fmt.Errorf("cost of a return to another warehouse: %w", err)
		}
		// The sale has its cost already without them: the two rows only show at
		// which warehouse it was sold and at which it is back.
		m.charge(out, stockKey{way.from, way.item, way.char}, r.to, part.cost, sales.CostRestored)
		m.writeReturn(out, r, part.cost)
	}
	return nil
}

// supplierReturn is what went back to a supplier in a later month than it came.
type supplierReturn struct {
	batch          // the cost is the receipt's
	takers []taker // of the receipt's goods
}

// readSupplierAdjustments takes back what the returns and corrections took off
// the receipts. In the month of the receipt they just undo it. Later the goods
// leave the opening at the cost they came at, as the purchases say, so that what
// was bought stays equal to what lies in the stock and what was disposed of.
func (m *month) readSupplierAdjustments(ctx context.Context, from, to time.Time, own accumulation.Filter) error {
	rows, err := purchases.Register.MovementsBetween(ctx, from, to, own)
	if err != nil {
		return err
	}
	var prices []purchases.Movement
	for _, r := range rows {
		if r.SourceDocument.IsZero() {
			continue
		}
		receipt, err := m.receiptOf(ctx, r.SourceDocument)
		if err != nil {
			return err
		}
		if !receipt.from.Before(from) && receipt.warehouses[itemKey{r.ItemID, r.CharacteristicID}] == r.WarehouseID {
			s, kind := m.stock(r.WarehouseID, r.ItemID, r.CharacteristicID), _kinds[r.RecorderType]
			s.bought.add(r.Quantity, r.Amount)
			if r.Quantity.IsNegative() {
				b := s.undone[kind]
				b.add(-r.Quantity, -r.Amount)
				s.undone[kind] = b
			}
			continue
		}
		if receipt.from.Before(from) {
			if err := m.requireClosed(ctx, receipt); err != nil {
				return err
			}
		}
		if !r.Quantity.IsNegative() {
			prices = append(prices, r) // after all the goods that went back
			continue
		}
		if err := m.giveBack(ctx, receipt, r); err != nil {
			return err
		}
	}
	for _, r := range prices {
		if err := m.revalue(ctx, m.origins[r.SourceDocument], r); err != nil {
			return err
		}
	}
	return nil
}

// giveBack takes the goods out of the opening at the receipt's cost. What the
// opening does not cover came this month and leaves at its average. The
// difference from the receipt's cost belongs to the goods that were taken
// instead of these.
func (m *month) giveBack(ctx context.Context, receipt *origin, r purchases.Movement) error {
	s, cost := m.stock(r.WarehouseID, r.ItemID, r.CharacteristicID), batch{-r.Quantity, -r.Amount}
	takers, err := m.takersOf(ctx, itemKey{r.ItemID, r.CharacteristicID}, receipt.from)
	if err != nil {
		return err
	}
	key := stockKey{r.WarehouseID, r.ItemID, r.CharacteristicID}
	m.operations = append(m.operations, stock_operations.Movement{Kind: _kinds[r.RecorderType], WarehouseID: r.WarehouseID, ItemID: r.ItemID, CharacteristicID: r.CharacteristicID, Cost: cost.cost})
	part, err := cost.take(min(cost.quantity, max(s.opening.quantity, 0)))
	if err != nil {
		return fmt.Errorf("cost of a return to the supplier: %w", err)
	}
	if part.quantity.IsPositive() {
		left := min(part.cost, s.opening.cost)
		if part.quantity == s.opening.quantity {
			left = s.opening.cost // an empty stock costs nothing
		}
		s.opening.add(-part.quantity, -left)
		s.back.add(part.quantity, left)
		m.revaluations = append(m.revaluations, revaluation{key: key, cost: left - part.cost, takers: takers})
	}
	if cost.quantity.IsPositive() {
		s.outgoing = append(s.outgoing, supplierReturn{batch: cost, takers: takers})
	}
	return nil
}

// revaluation is a change of the cost of goods that have left the stock.
type revaluation struct {
	key    stockKey // where the receipt put them
	cost   types.MinorUnits
	takers []taker
}

// taker is what took goods of the item since the receipt.
type taker struct {
	key      stockKey
	to       sale
	writeOff bool
	quantity types.Quantity
}

// revalue divides the change of an earlier receipt's price between what is
// left of the item and what has left. The average does not tell one receipt's
// goods from another's, so what is left is counted as this receipt's first:
// at its warehouse, then at the others and in the workshop.
func (m *month) revalue(ctx context.Context, receipt *origin, r purchases.Movement) error {
	mine, err := m.netReceipt(ctx, receipt, r)
	if err != nil {
		return err
	}
	if !mine.IsPositive() {
		return apperror.NewValidation("Проверьте движения корректировок: по поступлению ничего не осталось")
	}
	change := batch{mine, r.Amount}
	put := func(opening *batch, revalued *types.MinorUnits) error {
		part, err := change.take(min(change.quantity, max(opening.quantity, 0)))
		if err != nil {
			return fmt.Errorf("new cost of the stock: %w", err)
		}
		// Goods never cost less than nothing: the rest goes to what has left.
		cost := max(part.cost, -opening.cost)
		change.cost += part.cost - cost
		opening.cost += cost
		*revalued += cost
		return nil
	}
	first := stockKey{r.WarehouseID, r.ItemID, r.CharacteristicID}
	m.stock(first.warehouse, first.item, first.char) // all of it may have left before the month
	keys := []stockKey{first}
	for _, key := range m.order {
		if key.item == r.ItemID && key.char == r.CharacteristicID && key != first {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys[1:], func(a, b stockKey) int { return cmp.Compare(a.warehouse.String(), b.warehouse.String()) })
	for _, key := range keys {
		s := m.stocks[key]
		if err := put(&s.opening, &s.revalued); err != nil {
			return err
		}
	}
	for _, key := range keys {
		piles := slices.Clone(m.stocks[key].piles)
		slices.SortFunc(piles, func(a, b *pile) int {
			return cmp.Or(cmp.Compare(a.order.String(), b.order.String()), cmp.Compare(a.line, b.line))
		})
		for _, p := range piles {
			if err := put(&p.opening, &p.revalued); err != nil {
				return err
			}
		}
	}
	if change.cost == 0 {
		return nil
	}
	v := revaluation{key: first, cost: change.cost}
	if v.takers, err = m.takersOf(ctx, itemKey{r.ItemID, r.CharacteristicID}, receipt.from); err != nil {
		return err
	}
	m.revaluations = append(m.revaluations, v)
	return nil
}

// netReceipt is what the receipt brought of the item (and characteristic) less
// what the documents before the correction took back.
func (m *month) netReceipt(ctx context.Context, receipt *origin, r purchases.Movement) (types.Quantity, error) {
	var net types.Quantity
	brought, err := purchases.Register.Movements(ctx, r.SourceDocument.ID)
	if err != nil {
		return 0, err
	}
	for _, b := range brought {
		if b.ItemID == r.ItemID && b.CharacteristicID == r.CharacteristicID {
			net += b.Quantity
		}
	}
	taken, err := purchases.Register.MovementsBetween(ctx, receipt.from, m.at, accumulation.Filter{
		"organization_id": *m.closing.OrganizationID, "item_id": r.ItemID, "characteristic_id": r.CharacteristicID, "source_document": r.SourceDocument,
	})
	if err != nil {
		return 0, err
	}
	for _, t := range taken {
		if t.Period.Before(r.Period) || t.RecorderID == r.RecorderID {
			net += t.Quantity
		}
	}
	return net, nil
}

// takersOf are the sales, the works and the write-offs that took the item
// (and characteristic) from the start of the receipt's month to that of this
// one, less what came back to them.
func (m *month) takersOf(ctx context.Context, ik itemKey, since time.Time) ([]taker, error) {
	own := accumulation.Filter{"organization_id": *m.closing.OrganizationID, "item_id": ik.item, "characteristic_id": ik.char}
	sold, err := sales.Register.Turnovers(ctx, since, m.from, own)
	if err != nil {
		return nil, err
	}
	type place struct {
		warehouse id.ID
		to        sale
	}
	quantities := map[place]types.Quantity{}
	var places []place
	for _, s := range sold {
		if id.IsNil(s.WarehouseID) || s.Quantity.IsZero() {
			continue
		}
		p := place{s.WarehouseID, sale{workLine{s.WorkOrderID, s.WorkCode}, s.CustomerID, s.ItemID, s.CharacteristicID}}
		if _, ok := quantities[p]; !ok {
			places = append(places, p)
		}
		quantities[p] += s.Quantity
	}
	var takers []taker
	for _, p := range places {
		if quantities[p].IsPositive() {
			takers = append(takers, taker{key: stockKey{p.warehouse, ik.item, ik.char}, to: p.to, quantity: quantities[p]})
		}
	}
	operations, err := stock_operations.Register.Turnovers(ctx, since, m.from, own)
	if err != nil {
		return nil, err
	}
	for _, o := range operations {
		if !o.Quantity.IsPositive() {
			continue
		}
		t := taker{key: stockKey{o.WarehouseID, ik.item, ik.char}, quantity: o.Quantity}
		switch o.Kind {
		case stock_operations.WriteOff:
			t.writeOff = true
		case stock_operations.Consumption:
			works, err := sales.Register.Turnovers(ctx, since, m.from, accumulation.Filter{
				"organization_id": *m.closing.OrganizationID, "work_order_id": o.WorkOrderID, "work_code": o.WorkCode,
			})
			if err != nil {
				return nil, err
			}
			i := slices.IndexFunc(works, func(s sales.Movement) bool { return s.Quantity.IsPositive() && id.IsNil(s.WarehouseID) })
			if i < 0 {
				continue
			}
			t.to = sale{workLine{o.WorkOrderID, o.WorkCode}, works[i].CustomerID, works[i].ItemID, works[i].CharacteristicID}
		default:
			continue
		}
		takers = append(takers, t)
	}
	slices.SortStableFunc(takers, func(a, b taker) int {
		return cmp.Or(cmp.Compare(a.key.warehouse.String(), b.key.warehouse.String()), cmp.Compare(a.to.order.String(), b.to.order.String()),
			cmp.Compare(a.to.code, b.to.code), cmp.Compare(a.to.customer.String(), b.to.customer.String()))
	})
	return takers, nil
}

// writeRevaluations gives those who took the goods the change of their price.
// Goods nobody took have gone back to suppliers: the change stays with the
// correction itself.
func (m *month) writeRevaluations(out *accumulation.Movements) error {
	for _, o := range m.operations {
		m.writeOperation(out, o)
	}
	for _, v := range m.revaluations {
		if v.cost == 0 {
			continue
		}
		left := batch{cost: v.cost}
		for _, t := range v.takers {
			left.quantity += t.quantity
		}
		for _, t := range v.takers {
			part, err := left.take(t.quantity)
			if err != nil {
				return fmt.Errorf("new cost of what was sold: %w", err)
			}
			if t.writeOff {
				m.writeOperation(out, stock_operations.Movement{Kind: stock_operations.WriteOff, WarehouseID: t.key.warehouse, ItemID: t.key.item, CharacteristicID: t.key.char, Cost: part.cost})
				continue
			}
			m.charge(out, t.key, t.to, part.cost, sales.CostRevalued)
		}
		m.writeOperation(out, stock_operations.Movement{Kind: stock_operations.PurchaseCorrection, WarehouseID: v.key.warehouse, ItemID: v.key.item, CharacteristicID: v.key.char, Cost: left.cost})
	}
	return nil
}
