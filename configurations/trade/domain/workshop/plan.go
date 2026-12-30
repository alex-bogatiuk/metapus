package workshop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Plan is how an issue or a return moves the goods: which of them belong to the
// supplying order. It is made when the document is posted (Prepare), from what
// the registers hold then. Posting the document again keeps the plan of its
// movements and changes only what the document has changed: an order made for
// the rest meanwhile does not take over goods that were given beside it.
type Plan struct {
	parts   []work_in_progress.Movement
	awaited []customer_orders.Movement
	stock   []stock.Movement
}

// codeSeries identifies a work order line and one series/batch of it.
type codeSeries struct {
	code   int
	series id.ID
}

// codeOrder identifies a work order line and one supplying customer order.
type codeOrder struct {
	code  int
	order id.ID
}

// source is the goods of a line and series that came under an order, or beside any.
type source struct {
	code   int
	series id.ID
	order  id.ID
}

// stockTuple identifies an item, characteristic and series in warehouse stock.
type stockTuple struct {
	item, char, series id.ID
}

// held is a quantity of an item/characteristic/series an order holds in the stock.
type held struct {
	order              id.ID
	item, char, series id.ID
}

// Prepare locks the work order and the order that supplies it and gives the
// document its plan. It writes nothing.
func Prepare(ctx context.Context, reader Reader, doc Document) error {
	op := doc.Operation()
	if op.WorkOrder == nil {
		return apperror.NewValidation("Выберите заказ-наряд").WithDetail("field", "workOrderId")
	}
	if err := reader.LockFor(ctx, op.Document, op.WorkOrder); err != nil {
		return err
	}
	need, err := reader.WorkOrder(ctx, *op.WorkOrder)
	if err != nil {
		return err
	}
	if need == nil {
		return unknownWorkOrder()
	}
	p := planner{op: op, need: need, reader: reader, lines: map[id.ID]map[int]work_supply.OrderLine{}}
	if op.Organization == nil || *op.Organization == nil || **op.Organization != need.OrganizationID {
		return otherOrganization()
	}
	if err := p.read(ctx); err != nil {
		return err
	}
	if !p.unchanged() {
		if err := NotInWork(need); err != nil {
			return err
		}
	}
	calculate := p.issue
	if op.Return {
		calculate = p.takeBack
	}
	plan, err := calculate(ctx)
	if err != nil {
		return err
	}
	doc.Follow(plan)
	return nil
}

// Move writes the movements of an issue or, the other way round, of a return.
func Move(op Operation, plan *Plan, out *accumulation.Movements) error {
	if plan == nil || op.Organization == nil || *op.Organization == nil {
		return apperror.NewInternal(errors.New("an issue or a return is posted without its plan"))
	}
	inWorkshop, inOrders, inStock, inBins := work_in_progress.Register.Receipt, customer_orders.Register.Expense, stock.Register.Expense, bin_stock.Register.Expense
	if op.Return {
		inWorkshop, inOrders, inStock, inBins = work_in_progress.Register.Expense, customer_orders.Register.Receipt, stock.Register.Receipt, bin_stock.Register.Receipt
	}
	for _, m := range plan.parts {
		inWorkshop(out, m)
	}
	for _, m := range plan.awaited {
		inOrders(out, m)
	}
	for _, m := range plan.stock {
		inStock(out, m)
	}
	for _, line := range op.Lines {
		inBins(out, bin_stock.Movement{
			OrganizationID:   **op.Organization,
			WarehouseID:      op.Warehouse,
			ItemID:           line.ItemID,
			CharacteristicID: analytics.RefOf(line.CharacteristicID),
			SeriesID:         analytics.RefOf(line.SeriesID),
			BinID:            bin_stock.BinOf(line.BinID),
			Quantity:         line.Quantity,
		})
	}
	return nil
}

// planner is what a plan is made from. Quantities of the registers include the
// document's own movements; own are those it can keep.
type planner struct {
	op     Operation
	need   *work_supply.Need
	reader Reader

	asked     map[codeSeries]types.Quantity // by work order line + series
	askedCode map[int]types.Quantity        // total by work order line
	items     map[int]id.ID
	chars     map[int]id.ID

	movements  []work_in_progress.Movement // the document's own
	own        map[source]types.Quantity
	ownAwaited map[codeOrder]types.Quantity
	ownHeld    map[held]types.Quantity
	// dropped is what the document moved at another warehouse and moves no more:
	// the registers still count it.
	dropped, droppedAwaited map[int]types.Quantity

	workshop map[int]types.Quantity    // all the workshop has of a line
	here     map[source]types.Quantity // of that, from the document's warehouse

	live     *work_supply.Order // the order that supplies the work order now
	awaited  map[int]types.Quantity
	reserved map[stockTuple]types.Quantity // of live, in the document's warehouse

	lines map[id.ID]map[int]work_supply.OrderLine // of an order, by the work order's line
}

func (p *planner) read(ctx context.Context) error {
	p.asked = map[codeSeries]types.Quantity{}
	p.askedCode = map[int]types.Quantity{}
	p.items = map[int]id.ID{}
	p.chars = map[int]id.ID{}
	for _, line := range p.op.Lines {
		if *line.Code == nil {
			return noCode(line)
		}
		code := **line.Code
		charID := analytics.RefOf(line.CharacteristicID)
		seriesID := analytics.RefOf(line.SeriesID)
		if known, ok := p.items[code]; ok {
			if known != line.ItemID {
				return anotherItem(line)
			}
			if p.chars[code] != charID {
				return anotherCharacteristic(line)
			}
		}
		p.asked[codeSeries{code, seriesID}] += line.Quantity
		p.askedCode[code] += line.Quantity
		p.items[code] = line.ItemID
		p.chars[code] = charID
	}
	balances, err := work_in_progress.Register.Balances(ctx, accumulation.Filter{"work_order_id": *p.op.WorkOrder})
	if err != nil {
		return err
	}
	p.workshop, p.here = map[int]types.Quantity{}, map[source]types.Quantity{}
	for _, b := range balances {
		code, err := codeOf(b)
		if err != nil {
			return err
		}
		p.workshop[code] += b.Quantity
		if known, asked := p.items[code]; asked {
			if known != b.ItemID {
				return apperror.NewValidation(fmt.Sprintf("В строке наряда %d другая номенклатура", code))
			}
			if p.chars[code] != b.CharacteristicID {
				return apperror.NewValidation(fmt.Sprintf("В строке наряда %d другая характеристика", code))
			}
		}
		if b.WarehouseID == p.op.Warehouse {
			p.here[source{code, b.SeriesID, b.CustomerOrderID}] += b.Quantity
		}
	}
	if err := p.readOwn(ctx); err != nil {
		return err
	}
	return p.readOrder(ctx)
}

// readOwn reads the document's own movements. One that moves to another
// warehouse keeps nothing: the other one has other goods for the order.
func (p *planner) readOwn(ctx context.Context) error {
	var err error
	if p.movements, err = work_in_progress.Register.Movements(ctx, p.op.Document); err != nil {
		return err
	}
	p.own, p.ownAwaited, p.ownHeld = map[source]types.Quantity{}, map[codeOrder]types.Quantity{}, map[held]types.Quantity{}
	p.dropped, p.droppedAwaited = map[int]types.Quantity{}, map[int]types.Quantity{}
	moved := false
	for _, m := range p.movements {
		code, err := codeOf(m)
		if err != nil {
			return err
		}
		if m.WarehouseID != p.op.Warehouse {
			moved = true
			p.dropped[code] += m.Quantity
			continue
		}
		p.own[source{code, m.SeriesID, m.CustomerOrderID}] += m.Quantity
	}
	awaited, err := customer_orders.Register.Movements(ctx, p.op.Document)
	if err != nil {
		return err
	}
	for _, m := range awaited {
		lines, err := p.orderLines(ctx, m.CustomerOrderID)
		if err != nil {
			return err
		}
		for code, line := range lines {
			if customer_orders.Line(line.Code) != m.OrderLine {
				continue
			}
			if moved {
				p.droppedAwaited[code] += m.Quantity
			} else {
				p.ownAwaited[codeOrder{code, m.CustomerOrderID}] += m.Quantity
			}
		}
	}
	taken, err := stock.Register.Movements(ctx, p.op.Document)
	if err != nil {
		return err
	}
	for _, m := range taken {
		if m.WarehouseID == p.op.Warehouse && m.CustomerOrderID != stock.Free() {
			p.ownHeld[held{m.CustomerOrderID, m.ItemID, m.CharacteristicID, m.SeriesID}] += m.Quantity
		}
	}
	return nil
}

func (p *planner) readOrder(ctx context.Context) error {
	p.awaited, p.reserved = map[int]types.Quantity{}, map[stockTuple]types.Quantity{}
	order, err := p.reader.Order(ctx, *p.op.WorkOrder)
	if err != nil || order == nil || !order.Moves {
		return err
	}
	p.live = order
	lines := make(map[int]work_supply.OrderLine, len(order.Lines))
	for _, line := range order.Lines {
		lines[line.WorkOrderLine] = line
		p.awaited[line.WorkOrderLine] = line.Awaited()
	}
	p.lines[order.ID] = lines
	reserved, err := stock.Register.Balances(ctx, accumulation.Filter{
		"organization_id": order.OrganizationID, "warehouse_id": p.op.Warehouse, "customer_order_id": order.ID,
	})
	if err != nil {
		return err
	}
	for _, b := range reserved {
		p.reserved[stockTuple{b.ItemID, b.CharacteristicID, b.SeriesID}] += b.Quantity
	}
	return nil
}

func (p *planner) orderLines(ctx context.Context, order id.ID) (map[int]work_supply.OrderLine, error) {
	if lines, ok := p.lines[order]; ok {
		return lines, nil
	}
	stored, err := p.reader.OrderLines(ctx, order)
	if err != nil {
		return nil, err
	}
	lines := make(map[int]work_supply.OrderLine, len(stored))
	for _, line := range stored {
		lines[line.WorkOrderLine] = line
	}
	p.lines[order] = lines
	return lines, nil
}

// unchanged tells a document that is posted again as it was: it moves nothing,
// so the state of its work order does not matter.
func (p *planner) unchanged() bool {
	if len(p.movements) == 0 {
		return false
	}
	moved := map[codeSeries]types.Quantity{}
	for _, m := range p.movements {
		code, err := codeOf(m)
		if err != nil || m.WorkOrderID != *p.op.WorkOrder || m.WarehouseID != p.op.Warehouse ||
			p.items[code] != m.ItemID || p.chars[code] != m.CharacteristicID ||
			!m.Period.Truncate(time.Microsecond).Equal(p.op.Date.Truncate(time.Microsecond)) {
			return false
		}
		moved[codeSeries{code, m.SeriesID}] += m.Quantity
	}
	return maps.Equal(moved, p.asked)
}

func sourcesOf(quantities map[source]types.Quantity, cs codeSeries) []source {
	var found []source
	for s, q := range quantities {
		if s.code == cs.code && s.series == cs.series && q.IsPositive() {
			found = append(found, s)
		}
	}
	slices.SortFunc(found, func(a, b source) int { return cmp.Compare(a.order.String(), b.order.String()) })
	return found
}

func sortedCodeSeries(m map[codeSeries]types.Quantity) []codeSeries {
	keys := make([]codeSeries, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b codeSeries) int {
		return cmp.Or(cmp.Compare(a.code, b.code), cmp.Compare(a.series.String(), b.series.String()))
	})
	return keys
}

// issue takes the goods of each line/series first from what the document
// already moved, then from the reserve of the supplying order (matching the
// exact characteristic and series), then from the free stock for what nobody
// has ordered, then from the free stock instead of what the order awaits.
func (p *planner) issue(ctx context.Context) (*Plan, error) {
	if err := p.checkNeed(ctx); err != nil {
		return nil, err
	}
	given := map[source]types.Quantity{}
	extra := map[held]types.Quantity{} // from the reserve, over what is kept
	leftMap := map[codeSeries]types.Quantity{}
	keptTotal := map[int]types.Quantity{}
	keptLive := map[int]types.Quantity{}

	keys := sortedCodeSeries(p.asked)
	for _, cs := range keys {
		left := p.asked[cs]
		own := sourcesOf(p.own, cs)
		slices.Reverse(own) // the orders keep theirs, what was beside them goes first
		for _, s := range own {
			keep := min(left, p.own[s])
			if keep.IsPositive() {
				given[s] += keep
				keptTotal[cs.code] += keep
				if p.live != nil && s.order == p.live.ID {
					keptLive[cs.code] += keep
				}
				left -= keep
			}
		}
		if left.IsPositive() {
			leftMap[cs] = left
		}
	}

	// Any previous movement of this document that is not kept (because its
	// series was changed or reduced) frees room and awaited quantity on repost.
	ownCodeTotal := map[int]types.Quantity{}
	ownCodeLive := map[int]types.Quantity{}
	for s, q := range p.own {
		ownCodeTotal[s.code] += q
		if p.live != nil && s.order == p.live.ID {
			ownCodeLive[s.code] += q
		}
	}
	awaitedLeft := map[int]types.Quantity{}
	besideLeft := map[int]types.Quantity{}
	for code := range p.askedCode {
		freed := max(0, ownCodeTotal[code]-keptTotal[code])
		freedAwaited := max(0, ownCodeLive[code]-keptLive[code])
		aw := p.awaited[code] + p.droppedAwaited[code] + freedAwaited
		if p.live == nil {
			aw = 0
		}
		awaitedLeft[code] = aw
		required := types.Quantity(0)
		if line, ok := p.line(code); ok {
			required = line.Quantity
		}
		besideLeft[code] = max(0, required-(p.workshop[code]-p.dropped[code]-freed)-aw)
	}

	for _, cs := range keys {
		left := leftMap[cs]
		if !left.IsPositive() {
			continue
		}
		code, itemID, charID := cs.code, p.items[cs.code], p.chars[cs.code]
		tuple := stockTuple{itemID, charID, cs.series}
		var under types.Quantity
		if p.live != nil && awaitedLeft[code].IsPositive() {
			under = max(0, min(left, awaitedLeft[code], p.reserved[tuple]))
			p.reserved[tuple] -= under
			awaitedLeft[code] -= under
			extra[held{p.live.ID, itemID, charID, cs.series}] += under
			left -= under
		}
		beside := max(0, min(left, besideLeft[code]))
		besideLeft[code] -= beside
		if p.live != nil {
			if instead := min(left-beside, awaitedLeft[code]); instead.IsPositive() {
				under += instead
				awaitedLeft[code] -= instead
				left -= instead
			}
		}
		if p.live != nil && under.IsPositive() {
			given[source{code, cs.series, p.live.ID}] += under
		}
		if left.IsPositive() {
			given[source{code, cs.series, work_in_progress.Beside()}] += left
		}
	}
	awaited := map[source]types.Quantity{}
	for s, q := range given {
		if s.order != work_in_progress.Beside() {
			awaited[s] = q
		}
	}
	return p.plan(ctx, given, awaited, extra)
}

// takeBack returns the goods of each line/series in the opposite order: first
// what came beside the order, then what came under it, which the order holds
// and awaits again. An order that supplies the work order no more gets nothing back.
func (p *planner) takeBack(ctx context.Context) (*Plan, error) {
	given, awaited := map[source]types.Quantity{}, map[source]types.Quantity{}
	extra := map[held]types.Quantity{}
	ownAwaitedLeft := maps.Clone(p.ownAwaited)
	var lacking []codeSeries
	for _, cs := range sortedCodeSeries(p.asked) {
		left := p.asked[cs]
		for _, s := range sourcesOf(p.own, cs) {
			keep := min(left, p.own[s])
			if !keep.IsPositive() {
				continue
			}
			given[s] += keep
			co := codeOrder{s.code, s.order}
			aw := min(keep, ownAwaitedLeft[co])
			ownAwaitedLeft[co] -= aw
			if aw.IsPositive() {
				awaited[s] += aw
			}
			left -= keep
		}
		for _, s := range sourcesOf(p.here, cs) {
			take := min(left, p.here[s])
			if !take.IsPositive() {
				continue
			}
			given[s] += take
			left -= take
			if p.live == nil || s.order != p.live.ID {
				continue
			}
			if _, ok := p.lines[s.order][cs.code]; ok {
				awaited[s] += take
				extra[held{s.order, p.items[cs.code], p.chars[cs.code], cs.series}] += take
			}
		}
		if left.IsPositive() {
			lacking = append(lacking, cs)
		}
	}
	if len(lacking) > 0 {
		return nil, p.overReturned(ctx, lacking)
	}
	return p.plan(ctx, given, awaited, extra)
}

// plan turns the goods by their sources into movements.
func (p *planner) plan(ctx context.Context, given, awaited map[source]types.Quantity, extra map[held]types.Quantity) (*Plan, error) {
	organization, workOrder := p.need.OrganizationID, *p.op.WorkOrder
	plan := &Plan{}
	order := func(a, b source) int {
		return cmp.Or(cmp.Compare(a.code, b.code), cmp.Compare(a.series.String(), b.series.String()), cmp.Compare(a.order.String(), b.order.String()))
	}
	total := map[stockTuple]types.Quantity{}
	for _, s := range slices.SortedFunc(maps.Keys(given), order) {
		if !given[s].IsPositive() {
			continue
		}
		itemID, charID := p.items[s.code], p.chars[s.code]
		plan.parts = append(plan.parts, work_in_progress.Movement{
			OrganizationID:   organization,
			WorkOrderID:      workOrder,
			LineCode:         work_in_progress.Line(s.code),
			ItemID:           itemID,
			CharacteristicID: charID,
			SeriesID:         s.series,
			WarehouseID:      p.op.Warehouse,
			CustomerOrderID:  s.order,
			Quantity:         given[s],
		})
		total[stockTuple{itemID, charID, s.series}] += given[s]
	}

	awaitedByOrder := map[codeOrder]types.Quantity{}
	now := map[held]types.Quantity{}
	for _, s := range slices.SortedFunc(maps.Keys(awaited), order) {
		if !awaited[s].IsPositive() {
			continue
		}
		awaitedByOrder[codeOrder{s.code, s.order}] += awaited[s]
		now[held{s.order, p.items[s.code], p.chars[s.code], s.series}] += awaited[s]
	}
	byCodeOrder := func(a, b codeOrder) int {
		return cmp.Or(cmp.Compare(a.code, b.code), cmp.Compare(a.order.String(), b.order.String()))
	}
	for _, co := range slices.SortedFunc(maps.Keys(awaitedByOrder), byCodeOrder) {
		lines, err := p.orderLines(ctx, co.order)
		if err != nil {
			return nil, err
		}
		line, ok := lines[co.code]
		if !ok {
			return nil, apperror.NewInternal(fmt.Errorf("customer order %s has no line for line %d of work order %s", co.order, co.code, workOrder))
		}
		plan.awaited = append(plan.awaited, customer_orders.Movement{
			OrganizationID:   organization,
			CustomerOrderID:  co.order,
			OrderLine:        customer_orders.Line(line.Code),
			ItemID:           p.items[co.code],
			CharacteristicID: p.chars[co.code],
			Quantity:         awaitedByOrder[co],
		})
	}

	byHeld := func(a, b held) int {
		return cmp.Or(
			cmp.Compare(a.item.String(), b.item.String()),
			cmp.Compare(a.char.String(), b.char.String()),
			cmp.Compare(a.series.String(), b.series.String()),
			cmp.Compare(a.order.String(), b.order.String()),
		)
	}
	for _, h := range slices.SortedFunc(maps.Keys(now), byHeld) {
		kept := min(p.ownHeld[h], now[h])
		reserve := min(now[h], kept+extra[h])
		if !reserve.IsPositive() {
			continue
		}
		plan.stock = append(plan.stock, stock.Movement{
			OrganizationID:   organization,
			WarehouseID:      p.op.Warehouse,
			ItemID:           h.item,
			CharacteristicID: h.char,
			SeriesID:         h.series,
			CustomerOrderID:  h.order,
			Quantity:         reserve,
		})
		total[stockTuple{h.item, h.char, h.series}] -= reserve
	}
	byTuple := func(a, b stockTuple) int {
		return cmp.Or(
			cmp.Compare(a.item.String(), b.item.String()),
			cmp.Compare(a.char.String(), b.char.String()),
			cmp.Compare(a.series.String(), b.series.String()),
		)
	}
	for _, t := range slices.SortedFunc(maps.Keys(total), byTuple) {
		if total[t].IsPositive() {
			plan.stock = append(plan.stock, stock.Movement{
				OrganizationID:   organization,
				WarehouseID:      p.op.Warehouse,
				ItemID:           t.item,
				CharacteristicID: t.char,
				SeriesID:         t.series,
				CustomerOrderID:  stock.Free(),
				Quantity:         total[t],
			})
		}
	}
	return plan, nil
}

func (p *planner) line(code int) (work_supply.NeedLine, bool) {
	for _, line := range p.need.Lines {
		if line.Code == code {
			return line, true
		}
	}
	return work_supply.NeedLine{}, false
}

// checkNeed refuses to give a line more than it needs. The document's own
// movements, wherever they took the goods, are not in the workshop yet.
func (p *planner) checkNeed(ctx context.Context) error {
	own := map[int]types.Quantity{}
	for _, m := range p.movements {
		code, err := codeOf(m)
		if err != nil {
			return err
		}
		own[code] += m.Quantity
	}
	items := make([]id.ID, 0, len(p.items))
	for _, code := range sortedCodes(p.items) {
		items = append(items, p.items[code])
	}
	name, err := itemNames(ctx, items)
	if err != nil {
		return err
	}
	var over []string
	for _, code := range sortedCodes(p.askedCode) {
		line, ok := p.line(code)
		has := p.workshop[code] - own[code]
		if has+p.askedCode[code] <= line.Quantity {
			if ok && line.ItemID != p.items[code] {
				return apperror.NewBusinessRule(CodeOverIssued, fmt.Sprintf("В строке наряда %d другая номенклатура", code))
			}
			if ok && analytics.RefOf(line.CharacteristicID) != p.chars[code] {
				return apperror.NewBusinessRule(CodeOverIssued, fmt.Sprintf("В строке наряда %d другая характеристика", code))
			}
			continue
		}
		if !ok {
			return apperror.NewBusinessRule(CodeOverIssued, fmt.Sprintf("В заказ-наряде нет товара или материала с кодом строки %d", code))
		}
		over = append(over, fmt.Sprintf("строка наряда %d%s — нужно %s, уже в цехе %s, выдать можно не больше %s",
			code, name(p.items[code]), quantity(line.Quantity), quantity(has), quantity(max(0, line.Quantity-has))))
	}
	if len(over) == 0 {
		return nil
	}
	return apperror.NewBusinessRule(CodeOverIssued, "Выдаётся больше, чем нужно по наряду: "+listed(over)+". Если нужно больше, сначала измените количество в наряде")
}

// overReturned names what the workshop has of the lines and what has been
// returned already.
func (p *planner) overReturned(ctx context.Context, lacking []codeSeries) error {
	items, codes := make([]id.ID, len(lacking)), make([]string, len(lacking))
	for i, cs := range lacking {
		items[i], codes[i] = p.items[cs.code], work_in_progress.Line(cs.code)
	}
	name, err := itemNames(ctx, items)
	if err != nil {
		return err
	}
	short := make([]string, len(lacking))
	elsewhere := false
	for i, cs := range lacking {
		var here types.Quantity
		for _, s := range sourcesOf(p.here, cs) {
			here += p.here[s]
		}
		elsewhere = elsewhere || p.workshop[cs.code] > here
		var own types.Quantity
		for _, s := range sourcesOf(p.own, cs) {
			own += p.own[s]
		}
		short[i] = fmt.Sprintf("строка наряда %d%s — возвращается %s, а в цехе с этого склада %s", cs.code, name(p.items[cs.code]), quantity(p.asked[cs]), quantity(here+own))
	}
	message := "Возвращается больше, чем выдано: " + listed(short)
	if elsewhere {
		message += ". Остальное выдали с другого склада или по другой серии: проверьте склад и партию"
	}
	movers, err := p.reader.Movers(ctx, *p.op.WorkOrder, true, codes)
	if err != nil {
		return err
	}
	movers = slices.DeleteFunc(movers, func(ref entity.TypedRef) bool { return ref.ID == p.op.Document })
	return withMovers(ctx, CodeOverReturned, message, "Уже вернули", movers)
}

func codeOf(m work_in_progress.Movement) (int, error) {
	code, err := strconv.Atoi(m.LineCode)
	if err != nil {
		return 0, apperror.NewInternal(fmt.Errorf("line code of work order %s in the workshop: %w", m.WorkOrderID, err))
	}
	return code, nil
}
