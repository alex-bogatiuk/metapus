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

// source is the goods of a line that came under an order, or beside any.
type source struct {
	code  int
	order id.ID
}

// held is a quantity of an item an order holds in the stock.
type held struct{ order, item id.ID }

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
			OrganizationID: **op.Organization, WarehouseID: op.Warehouse, ItemID: line.ItemID, BinID: bin_stock.BinOf(line.BinID), Quantity: line.Quantity,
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

	asked map[int]types.Quantity // by the work order's line
	items map[int]id.ID

	movements  []work_in_progress.Movement // the document's own
	own        map[source]types.Quantity
	ownAwaited map[source]types.Quantity
	ownHeld    map[held]types.Quantity
	// dropped is what the document moved at another warehouse and moves no more:
	// the registers still count it.
	dropped, droppedAwaited map[int]types.Quantity

	workshop map[int]types.Quantity    // all the workshop has of a line
	here     map[source]types.Quantity // of that, from the document's warehouse

	live     *work_supply.Order // the order that supplies the work order now
	awaited  map[int]types.Quantity
	reserved map[id.ID]types.Quantity // of live, in the document's warehouse

	lines map[id.ID]map[int]work_supply.OrderLine // of an order, by the work order's line
}

func (p *planner) read(ctx context.Context) error {
	p.asked, p.items = map[int]types.Quantity{}, map[int]id.ID{}
	for _, line := range p.op.Lines {
		if *line.Code == nil {
			return noCode(line)
		}
		code := **line.Code
		if known, ok := p.items[code]; ok && known != line.ItemID {
			return anotherItem(line)
		}
		p.asked[code] += line.Quantity
		p.items[code] = line.ItemID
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
		if known, asked := p.items[code]; asked && known != b.ItemID {
			return apperror.NewValidation(fmt.Sprintf("В строке наряда %d другая номенклатура", code))
		}
		if b.WarehouseID == p.op.Warehouse {
			p.here[source{code, b.CustomerOrderID}] += b.Quantity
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
	p.own, p.ownAwaited, p.ownHeld = map[source]types.Quantity{}, map[source]types.Quantity{}, map[held]types.Quantity{}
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
		p.own[source{code, m.CustomerOrderID}] += m.Quantity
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
				p.ownAwaited[source{code, m.CustomerOrderID}] += m.Quantity
			}
		}
	}
	taken, err := stock.Register.Movements(ctx, p.op.Document)
	if err != nil {
		return err
	}
	for _, m := range taken {
		if m.WarehouseID == p.op.Warehouse && m.CustomerOrderID != stock.Free() {
			p.ownHeld[held{m.CustomerOrderID, m.ItemID}] += m.Quantity
		}
	}
	return nil
}

func (p *planner) readOrder(ctx context.Context) error {
	p.awaited, p.reserved = map[int]types.Quantity{}, map[id.ID]types.Quantity{}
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
		p.reserved[b.ItemID] += b.Quantity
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
	moved := map[int]types.Quantity{}
	for _, m := range p.movements {
		code, err := codeOf(m)
		if err != nil || m.WorkOrderID != *p.op.WorkOrder || m.WarehouseID != p.op.Warehouse || p.items[code] != m.ItemID ||
			!m.Period.Truncate(time.Microsecond).Equal(p.op.Date.Truncate(time.Microsecond)) {
			return false
		}
		moved[code] += m.Quantity
	}
	return maps.Equal(moved, p.asked)
}

// ownOf are the sources of the line the document has moved already: what is
// beside any order first, then the orders by their IDs.
func (p *planner) ownOf(code int) []source { return sourcesOf(p.own, code) }

func sourcesOf(quantities map[source]types.Quantity, code int) []source {
	var found []source
	for s, q := range quantities {
		if s.code == code && q.IsPositive() {
			found = append(found, s)
		}
	}
	slices.SortFunc(found, func(a, b source) int { return cmp.Compare(a.order.String(), b.order.String()) })
	return found
}

// issue takes the goods of each line first from the reserve of the supplying
// order, then from the free stock for what nobody has ordered, then from the
// free stock instead of what the order awaits. A document that gives less than
// before gives back what was beside the order first.
func (p *planner) issue(ctx context.Context) (*Plan, error) {
	if err := p.checkNeed(ctx); err != nil {
		return nil, err
	}
	given := map[source]types.Quantity{}
	extra := map[held]types.Quantity{} // from the reserve, over what is kept
	for _, code := range sortedCodes(p.asked) {
		left, item := p.asked[code], p.items[code]
		var before types.Quantity
		own := p.ownOf(code)
		slices.Reverse(own) // the orders keep theirs, what was beside them goes first
		for _, s := range own {
			before += p.own[s]
			keep := min(left, p.own[s])
			given[s] += keep
			left -= keep
		}
		if !left.IsPositive() {
			continue
		}
		var under types.Quantity
		awaited := p.awaited[code]
		if p.live != nil {
			awaited += p.droppedAwaited[code]
			under = max(0, min(left, awaited, p.reserved[item]))
			p.reserved[item] -= under
			extra[held{p.live.ID, item}] += under
		}
		left -= under
		required := types.Quantity(0)
		if line, ok := p.line(code); ok {
			required = line.Quantity
		}
		beside := max(0, min(left, required-(p.workshop[code]-p.dropped[code])-awaited))
		if instead := min(left-beside, awaited-under); instead.IsPositive() {
			under += instead
			left -= instead
		}
		if p.live != nil && under.IsPositive() {
			given[source{code, p.live.ID}] += under
		}
		given[source{code, work_in_progress.Beside()}] += left
	}
	awaited := map[source]types.Quantity{}
	for s, q := range given {
		if s.order != work_in_progress.Beside() {
			awaited[s] = q
		}
	}
	return p.plan(ctx, given, awaited, extra)
}

// takeBack returns the goods of each line in the opposite order: first what
// came beside the order, then what came under it, which the order holds and
// awaits again. An order that supplies the work order no more gets nothing back.
func (p *planner) takeBack(ctx context.Context) (*Plan, error) {
	given, awaited := map[source]types.Quantity{}, map[source]types.Quantity{}
	extra := map[held]types.Quantity{}
	var lacking []int
	for _, code := range sortedCodes(p.asked) {
		left := p.asked[code]
		for _, s := range p.ownOf(code) {
			keep := min(left, p.own[s])
			given[s] += keep
			awaited[s] = min(keep, p.ownAwaited[s])
			left -= keep
		}
		for _, s := range sourcesOf(p.here, code) {
			take := min(left, p.here[s])
			given[s] += take
			left -= take
			if p.live == nil || s.order != p.live.ID {
				continue
			}
			if _, ok := p.lines[s.order][code]; ok && take.IsPositive() {
				awaited[s] += take
				extra[held{s.order, p.items[code]}] += take
			}
		}
		if left.IsPositive() {
			lacking = append(lacking, code)
		}
	}
	if len(lacking) > 0 {
		return nil, p.overReturned(ctx, lacking)
	}
	return p.plan(ctx, given, awaited, extra)
}

// plan turns the goods by their sources into movements. The reserve is held by
// item, so of what is kept it keeps as much as the lines together leave.
func (p *planner) plan(ctx context.Context, given, awaited map[source]types.Quantity, extra map[held]types.Quantity) (*Plan, error) {
	organization, workOrder := p.need.OrganizationID, *p.op.WorkOrder
	plan := &Plan{}
	order := func(a, b source) int {
		return cmp.Or(cmp.Compare(a.code, b.code), cmp.Compare(a.order.String(), b.order.String()))
	}
	total := map[id.ID]types.Quantity{}
	for _, s := range slices.SortedFunc(maps.Keys(given), order) {
		if !given[s].IsPositive() {
			continue
		}
		plan.parts = append(plan.parts, work_in_progress.Movement{
			OrganizationID: organization, WorkOrderID: workOrder, LineCode: work_in_progress.Line(s.code), ItemID: p.items[s.code],
			WarehouseID: p.op.Warehouse, CustomerOrderID: s.order, Quantity: given[s],
		})
		total[p.items[s.code]] += given[s]
	}
	now, before := map[held]types.Quantity{}, map[held]types.Quantity{}
	for _, s := range slices.SortedFunc(maps.Keys(awaited), order) {
		if !awaited[s].IsPositive() {
			continue
		}
		lines, err := p.orderLines(ctx, s.order)
		if err != nil {
			return nil, err
		}
		line, ok := lines[s.code]
		if !ok {
			return nil, apperror.NewInternal(fmt.Errorf("customer order %s has no line for line %d of work order %s", s.order, s.code, workOrder))
		}
		plan.awaited = append(plan.awaited, customer_orders.Movement{
			OrganizationID: organization, CustomerOrderID: s.order, OrderLine: customer_orders.Line(line.Code), ItemID: p.items[s.code], Quantity: awaited[s],
		})
		now[held{s.order, p.items[s.code]}] += awaited[s]
	}
	for s, q := range p.ownAwaited {
		if item, ok := p.items[s.code]; ok {
			before[held{s.order, item}] += q
		}
	}
	byHeld := func(a, b held) int {
		return cmp.Or(cmp.Compare(a.item.String(), b.item.String()), cmp.Compare(a.order.String(), b.order.String()))
	}
	for _, h := range slices.SortedFunc(maps.Keys(now), byHeld) {
		kept := p.ownHeld[h]
		if now[h] < before[h] {
			kept = min(kept, now[h])
		}
		reserve := min(now[h], kept+extra[h])
		if !reserve.IsPositive() {
			continue
		}
		plan.stock = append(plan.stock, stock.Movement{
			OrganizationID: organization, WarehouseID: p.op.Warehouse, ItemID: h.item, CustomerOrderID: h.order, Quantity: reserve,
		})
		total[h.item] -= reserve
	}
	for _, item := range slices.SortedFunc(maps.Keys(total), func(a, b id.ID) int { return cmp.Compare(a.String(), b.String()) }) {
		if total[item].IsPositive() {
			plan.stock = append(plan.stock, stock.Movement{
				OrganizationID: organization, WarehouseID: p.op.Warehouse, ItemID: item, CustomerOrderID: stock.Free(), Quantity: total[item],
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
	for _, code := range sortedCodes(p.asked) {
		line, ok := p.line(code)
		has := p.workshop[code] - own[code]
		if has+p.asked[code] <= line.Quantity {
			if ok && line.ItemID != p.items[code] {
				return apperror.NewBusinessRule(CodeOverIssued, fmt.Sprintf("В строке наряда %d другая номенклатура", code))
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
func (p *planner) overReturned(ctx context.Context, lacking []int) error {
	items, codes := make([]id.ID, len(lacking)), make([]string, len(lacking))
	for i, code := range lacking {
		items[i], codes[i] = p.items[code], work_in_progress.Line(code)
	}
	name, err := itemNames(ctx, items)
	if err != nil {
		return err
	}
	short := make([]string, len(lacking))
	elsewhere := false
	for i, code := range lacking {
		var here types.Quantity
		for _, s := range sourcesOf(p.here, code) {
			here += p.here[s]
		}
		elsewhere = elsewhere || p.workshop[code] > here
		var own types.Quantity
		for _, s := range p.ownOf(code) {
			own += p.own[s]
		}
		short[i] = fmt.Sprintf("строка наряда %d%s — возвращается %s, а в цехе с этого склада %s", code, name(p.items[code]), quantity(p.asked[code]), quantity(here+own))
	}
	message := "Возвращается больше, чем выдано: " + listed(short)
	if elsewhere {
		message += ". Остальное выдали с другого склада: верните его отдельным документом на тот склад"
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
