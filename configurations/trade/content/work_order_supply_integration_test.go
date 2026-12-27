//go:build integration

package content_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const (
	workCancelled = "01960000-0000-7000-8000-000000000105"
	supplyReport  = "/reports/" + content.WorkOrderSupplyReport
)

// workshop repairs with goods that customer orders reserve and buy for it.
type workshop struct {
	*purchasing
	work, person id.ID
}

func newWorkshop(t *testing.T) *workshop {
	t.Helper()
	f := &workshop{purchasing: newPurchasing(t)}
	f.work, f.person = f.service(t)
	return f
}

// repair is a posted work order in progress: two works, 11 and 12, sold goods
// and materials of the works.
type repair struct {
	f       *workshop
	body    fields
	current fields
}

func (f *workshop) repair(t *testing.T, number string, goods, materials []fields) *repair {
	t.Helper()
	r := &repair{f: f, body: fields{
		"number": number, "date": "2026-11-25T10:00:00Z", "organizationId": f.organization, "customerId": f.supplier, "currencyId": f.currency, "warehouseId": f.warehouse,
		"works":      []fields{{"itemId": f.work, "workCode": 11, "quantity": 1, "price": "1000"}, {"itemId": f.work, "workCode": 12, "quantity": 1, "price": "2000"}},
		"performers": []fields{{"employeeId": f.person, "workCode": 11, "share": 100}, {"employeeId": f.person, "workCode": 12, "share": 100}},
		"goods":      goods, "materials": materials, "stateId": workInProgress,
	}}
	r.keep(f.call(t, http.MethodPost, documentPath(work_order.Definition), withPosting(r.body), 201))
	return r
}

// keep remembers the answer and the lines' IDs, as the form does.
func (r *repair) keep(stored fields) {
	r.current = stored
	r.body["version"] = stored["version"]
	delete(r.body, "postImmediately")
	for _, part := range []string{"works", "goods", "materials", "performers"} {
		for i, line := range r.body[part].([]fields) {
			line["lineId"] = stored[part].([]any)[i].(fields)["lineId"]
		}
	}
}

func (r *repair) url() string { return pathOf(work_order.Definition, r.current) }

func (r *repair) turn(t *testing.T, state string) fields {
	t.Helper()
	r.body["stateId"] = state
	r.keep(r.f.call(t, http.MethodPut, r.url()+"/repost", r.body, 200))
	return r.current
}

func (r *repair) refused(t *testing.T, state, code string) string {
	t.Helper()
	before := r.body["stateId"]
	r.body["stateId"] = state
	message := r.f.refused(t, http.MethodPut, r.url()+"/repost", r.body, 422, code)
	r.body["stateId"] = before
	return message
}

func (r *repair) close(t *testing.T) fields {
	t.Helper()
	r.turn(t, workCompleted)
	return r.turn(t, workClosed)
}

func (r *repair) line(part string, at int) fields { return r.current[part].([]any)[at].(fields) }

// supply posts the order the basis fills for the work order; change edits it.
func (r *repair) supply(t *testing.T, change func(order fields, lines []fields)) fields {
	t.Helper()
	order := r.f.draftOf(t, customer_order.Definition, work_order.Definition, r.current)
	require.Equal(t, r.current["id"], order["workOrderId"])
	return r.f.call(t, http.MethodPost, documentPath(customer_order.Definition), entering(order, change), 201)
}

// entering is the body that creates and posts an order from a draft.
func entering(draft fields, change func(order fields, lines []fields)) fields {
	return withPosting(editable(draft, func(order fields, lines []fields) {
		order["stateId"] = order_state.Working
		order["number"] = "ЗК-" + id.New().String()[24:]
		delete(order, "status") // follows the state
		for _, line := range lines {
			delete(line, "lineId")
		}
		if change != nil {
			change(order, lines)
		}
	}))
}

// alter writes a stored order back with the change.
func (f *workshop) alter(t *testing.T, order fields, change func(body fields, lines []fields), want int) fields {
	t.Helper()
	stored := f.call(t, http.MethodGet, pathOf(customer_order.Definition, order), nil, 200)
	body := editable(stored, change)
	body["version"] = stored["version"]
	return f.call(t, http.MethodPut, pathOf(customer_order.Definition, order)+"/repost", body, want)
}

func (f *workshop) movements(t *testing.T, recorder string) (awaits map[string]string, spends map[string]string) {
	t.Helper()
	key := id.MustParse(recorder)
	awaits, spends = map[string]string{}, map[string]string{}
	orders, err := customer_orders.Register.Movements(f.ctx, key)
	require.NoError(t, err)
	for _, m := range orders {
		require.EqualValues(t, "expense", m.RecordType)
		awaits[m.OrderLine] = m.Quantity.String()
	}
	taken := map[id.ID]int64{}
	moves, err := stock.Register.Movements(f.ctx, key)
	require.NoError(t, err)
	for _, m := range moves {
		require.EqualValues(t, "expense", m.RecordType)
		taken[m.CustomerOrderID] += int64(m.Quantity)
	}
	for order, q := range taken {
		name := order.String()
		if order == stock.Free() {
			name = "free"
		}
		spends[name] = fmt.Sprint(q / int64(pieces(1)))
	}
	return awaits, spends
}

// The same item is a material of two works and is sold too. Every line is
// demanded once, what is bought is spread over them, and closing takes exactly
// what the registers hold for the order.
func TestWorkOrderSupply(t *testing.T) {
	f := newWorkshop(t)
	f.bought(t, day(11, 1), f.warehouse, 3, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(1, "price", "400")}, []fields{f.line(2, "workCode", 11), f.line(4, "workCode", 12)})
	codes := []any{job.line("goods", 0)["code"], job.line("materials", 0)["code"], job.line("materials", 1)["code"]}

	draft := f.draftOf(t, customer_order.Definition, work_order.Definition, job.current)
	require.Equal(t, f.organization.String(), draft["organizationId"])
	var reserves, lines []any
	for _, line := range goodsOf(draft) {
		reserves, lines = append(reserves, line["reserve"]), append(lines, line["workOrderLine"])
	}
	require.Equal(t, []any{1.0, 2.0, 0.0}, reserves, "the free stock goes to the lines in turn")
	require.Equal(t, codes, lines)

	order := job.supply(t, nil)
	require.Equal(t, "0", order["totalAmount"])
	require.Equal(t, "none", order["vatMode"])
	require.Empty(t, order["priceTypeId"])
	oil := demand.Key{Order: idOf(order), Item: f.oil}
	need := func() demand.Supply { return f.stored(t, f.organization)[oil] }
	require.Equal(t, demand.Supply{Awaited: pieces(7), Reserved: pieces(3)}, need(), "two works do not double the need")
	f.holds(t, f.warehouse, 0)

	purchase := f.draftOf(t, supplier_order.Definition, customer_order.Definition, order)
	require.Equal(t, 4.0, goodsOf(purchase)[0]["quantity"])
	placed := f.ordered(t, f.line(4, "customerOrderId", order["id"]))
	f.arrived(t, f.byOrder(2, placed, "customerOrderId", order["id"]))
	require.Equal(t, demand.Supply{Awaited: pieces(7), Reserved: pieces(5), Placed: pieces(2)}, need())
	f.supplyIsTheRegisters(t, f.ctx)
	require.Equal(t, []map[string]any{
		{"line_code": codes[0], "required": "1", "reserved": "1", "placed": "0", "lacking": "0"},
		{"line_code": codes[1], "required": "2", "reserved": "2", "placed": "0", "lacking": "0"},
		{"line_code": codes[2], "required": "4", "reserved": "2", "placed": "2", "lacking": "0"},
	}, f.supplyRows(t, f.ctx, fields{"select": []string{"line_code", "required", "reserved", "placed", "lacking"}, "orderBy": "line_code", "orderDir": "asc"}))

	// The last line needs two more, which nobody has: the free stock lacks them.
	job.turn(t, workCompleted)
	job.refused(t, workClosed, accumulation.CodeInsufficientBalance)
	require.Equal(t, demand.Supply{Awaited: pieces(7), Reserved: pieces(5), Placed: pieces(2)}, need())
	f.bought(t, day(11, 20), f.warehouse, 2, 100)
	closed := job.turn(t, workClosed)
	require.Equal(t, order["id"], closed["supplyOrderId"])
	require.Equal(t, []any{4.0, 2.0}, []any{job.line("materials", 1)["supplied"], job.line("materials", 1)["reserve"]})
	require.Equal(t, goodsOf(order)[2]["code"], job.line("materials", 1)["orderLine"])
	require.Equal(t, demand.Supply{Placed: pieces(2)}, need(), "the order awaits nothing, and what travels stays its supply")
	f.call(t, http.MethodPost, job.url()+"/unpost", nil, 400) // only reopening gives back
	for range 2 {
		awaits, spends := f.movements(t, closed["id"].(string))
		require.Equal(t, map[string]string{"free": "2", order["id"].(string): "5"}, spends)
		require.Len(t, awaits, 3)
		f.call(t, http.MethodPost, job.url()+"/post", nil, 200)
	}
	job.keep(f.call(t, http.MethodGet, job.url(), nil, 200))
	f.supplyIsTheRegisters(t, f.ctx)
	// The rest arrives for nobody, or it would be a reserve no one consumes.
	receipt := withPosting(f.draft(day(11, 26), f.from(f.supplier), f.byOrder(2, placed, "customerOrderId", order["id"])))
	f.refused(t, http.MethodPost, documentPath(goods_receipt.Definition), receipt, 422, demand.CodeSupplied)

	// Backdated correction: reopening gives everything back, and another
	// quantity on another day is closed from the same reserve.
	job.turn(t, workInProgress)
	require.Empty(t, job.current["supplyOrderId"])
	require.Equal(t, 0.0, job.line("materials", 1)["supplied"])
	require.Equal(t, demand.Supply{Awaited: pieces(7), Reserved: pieces(5), Placed: pieces(2)}, need())
	job.body["date"] = "2026-11-21T10:00:00Z"
	job.body["materials"].([]fields)[1]["quantity"] = 5
	f.bought(t, day(11, 20), f.warehouse, 1, 100)
	job.close(t)
	require.Equal(t, []any{4.0, 2.0}, []any{job.line("materials", 1)["supplied"], job.line("materials", 1)["reserve"]}, "the order supplies what it has, not all the line needs")
	require.Equal(t, demand.Supply{Placed: pieces(2)}, need())
	f.holds(t, f.warehouse, 0)

	// Completing the order leaves nothing behind it.
	done := f.alter(t, order, func(body fields, _ []fields) { body["stateId"] = order_state.Done }, 200)
	require.Equal(t, "completed", done["status"])
	require.Equal(t, 0.0, goodsOf(done)[0]["cancelled"])
	require.Contains(t, job.refused(t, workInProgress, customer_order.CodeClosed), "откройте заказ снова")
}

// A work order and the order that supplies it cannot be changed apart.
func TestWorkOrderSupplyKeepsBothTogether(t *testing.T) {
	f := newWorkshop(t)
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "400")}, []fields{f.line(2, "workCode", 11), {"itemId": f.pads, "workCode": 12, "quantity": 1}})
	path := documentPath(customer_order.Definition)
	fresh := func(change func(body fields, lines []fields)) fields {
		return entering(f.draftOf(t, customer_order.Definition, work_order.Definition, job.current), change)
	}
	other := f.addCounterparty(t, "CUS-2")
	branch := f.addOrganization(t, "ORG-B")
	for name, change := range map[string]func(body fields, lines []fields){
		"price":        withLine(0, "price", "10"),
		"amount":       withLine(0, "amount", "10"),
		"too much":     withLine(0, "quantity", 4),
		"another item": withLine(0, "itemId", f.pads),
		"unknown line": withLine(0, "workOrderLine", 999),
		"twice":        func(_ fields, lines []fields) { lines[1]["workOrderLine"] = lines[0]["workOrderLine"] },
		"ambiguous": func(_ fields, lines []fields) {
			delete(lines[0], "workOrderLine")
			delete(lines[1], "workOrderLine")
			lines[0]["quantity"], lines[1]["quantity"] = 1, 1
		},
		"work":           func(_ fields, lines []fields) { lines[0]["itemId"], lines[0]["reserve"] = f.work, 0 },
		"customer":       with("customerId", other),
		"organization":   with("organizationId", branch),
		"line of nobody": func(body fields, _ []fields) { delete(body, "workOrderId") },
		"no work order":  with("workOrderId", id.New()),
	} {
		t.Run(name, func(t *testing.T) { f.call(t, http.MethodPost, path, fresh(change), 400) })
	}

	// A line that can mean only one line of the work order is named by the server.
	order := f.call(t, http.MethodPost, path, fresh(func(_ fields, lines []fields) {
		for _, line := range lines {
			delete(line, "workOrderLine")
		}
	}), 201)
	require.Equal(t, job.line("materials", 0)["code"], goodsOf(order)[1]["workOrderLine"])

	// Two orders would reserve the same line twice.
	f.refused(t, http.MethodPost, path, entering(order, nil), 422, work_supply.CodeSupplied)
	f.refused(t, http.MethodGet, path+"/based-on/work_order/"+job.current["id"].(string), nil, 422, work_supply.CodeSupplied)

	job.body["goods"].([]fields)[0]["quantity"] = 2
	require.Contains(t, job.refused(t, workInProgress, work_supply.CodeSupplied), order["number"].(string))
	job.body["goods"].([]fields)[0]["quantity"] = 4
	job.turn(t, workInProgress)
	job.body["customerId"] = other
	job.refused(t, workInProgress, work_supply.CodeSupplied)
	job.body["customerId"] = f.supplier
	materials := job.body["materials"]
	job.body["materials"] = materials.([]fields)[:1]
	job.refused(t, workInProgress, work_supply.CodeSupplied)
	job.body["materials"] = materials
	job.refused(t, workCancelled, work_supply.CodeSupplied)
	f.refused(t, http.MethodPost, job.url()+"/deletion-mark", fields{"marked": true}, 422, work_supply.CodeSupplied)

	// The fill keeps the lines the order has, with their codes, and adds what the
	// work order needs now.
	stored := f.call(t, http.MethodGet, pathOf(customer_order.Definition, order), nil, 200)
	filled := f.call(t, http.MethodPost, path+"/fill/goods", filling(fields{"workOrderId": job.current["id"], "warehouseId": f.warehouse}), 200)
	require.Equal(t, goodsOf(stored)[0]["lineId"], goodsOf(filled)[0]["lineId"], filled)
	require.Equal(t, 4.0, goodsOf(filled)[0]["quantity"])
	f.alter(t, order, withLine(0, "quantity", 4), 200)
	f.alter(t, order, withLine(0, "quantity", 5), 400)
	f.alter(t, order, func(body fields, _ []fields) { delete(body, "workOrderId") }, 400)

	// A cancelled order gives way to another one, and neither it nor a deleted
	// one comes back while the other is there.
	f.alter(t, order, with("stateId", order_state.Rejected), 200)
	next := job.supply(t, nil)
	out := f.alter(t, order, with("stateId", order_state.Working), 422)
	require.Contains(t, out["message"], next["number"].(string))
	mark := func(order fields, marked bool, want int) {
		t.Helper()
		f.call(t, http.MethodPost, pathOf(customer_order.Definition, order)+"/deletion-mark", fields{"marked": marked}, want)
	}
	mark(next, true, 200)
	f.alter(t, order, with("stateId", order_state.Working), 200)
	mark(next, false, 422)
	f.alter(t, order, with("stateId", order_state.Rejected), 200)
	mark(next, false, 200)
	mark(next, true, 200)

	// A work order that needs nothing gets no order back.
	job.turn(t, workCancelled)
	out = f.alter(t, order, with("stateId", order_state.Working), 422)
	require.Equal(t, work_supply.CodeSupplied, out["code"], out)
	off := <-f.start(t, http.MethodPut, "/options/work_orders", fields{"enabled": false})
	require.Equal(t, 200, off.status, off.body)
}

// The customer pays for the work order and takes the goods with it: the order
// is neither shipped nor paid for, whichever way one tries.
func TestWorkOrderSupplyIsNotShippedTwice(t *testing.T) {
	f := newWorkshop(t)
	f.bought(t, day(11, 1), f.warehouse, 5, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(2, "price", "400")}, []fields{})
	order := job.supply(t, nil)
	refused := func(def entity.Definition) {
		t.Helper()
		f.refused(t, http.MethodGet, documentPath(def)+"/based-on/customer_order/"+order["id"].(string), nil, 422, customer_order.CodeForWorkOrder)
	}
	refused(goods_issue.Definition)
	refused(cash_receipt.Definition)
	issue := f.draft(day(11, 25), fields{"customerId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency, "customerOrderId": order["id"]},
		f.line(2, "price", "1", "reserve", 2, "orderLine", goodsOf(order)[0]["code"]))
	f.refused(t, http.MethodPost, documentPath(goods_issue.Definition), issue, 422, customer_order.CodeForWorkOrder)
	f.refused(t, http.MethodPost, documentPath(goods_issue.Definition), withPosting(issue), 422, customer_order.CodeForWorkOrder)

	// Another sale cannot take the reserve either.
	f.refuse(t, accumulation.CodeInsufficientBalance, goods_issue.Definition, day(11, 25), fields{"customerId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, f.line(4, "price", "1"))
	rival := f.repair(t, "ЗН-2", []fields{f.line(4, "price", "400")}, []fields{})
	rival.turn(t, workCompleted)
	rival.refused(t, workClosed, accumulation.CodeInsufficientBalance)
	f.holdsFor(t, order, 2)
	for _, one := range []any{job.current["id"], []any{job.current["id"]}} {
		require.Equal(t, []map[string]any{{"required": "2"}}, f.supplyRows(t, f.ctx, fields{"select": []string{"required"}, "filters": fields{"work_order_id": one}}))
	}

	picked := f.call(t, http.MethodPost, documentPath(customer_order.Definition)+"/pick-columns/goods",
		fields{"document": fields{"organizationId": f.organization, "customerId": f.supplier, "currencyId": f.currency, "warehouseId": f.warehouse, "date": "2026-11-25T10:00:00Z", "workOrderId": job.current["id"]}, "itemIds": []id.ID{f.oil}}, 200)
	require.Equal(t, fields{"free": 3.0}, picked["rows"].(fields)[f.oil.String()])

	f.call(t, http.MethodPost, pathOf(customer_order.Definition, order)+"/unpost", nil, 200)
	f.holds(t, f.warehouse, 5)
	job.close(t)
	require.Empty(t, job.current["supplyOrderId"], "an unposted order supplies nothing")
	f.holds(t, f.warehouse, 3)
	again := f.call(t, http.MethodPost, pathOf(customer_order.Definition, order)+"/post", nil, 422)
	require.Equal(t, work_supply.CodeSupplied, again["code"], again)
}

// Closing the work order meets whatever changes its order at the same moment.
// One waits for the other: nothing is taken twice and nobody deadlocks.
func TestWorkOrderSupplyConcurrently(t *testing.T) {
	for name, rival := range map[string]func(t *testing.T, f *workshop, order fields) <-chan answer{
		"a receipt": func(t *testing.T, f *workshop, order fields) <-chan answer {
			return f.start(t, http.MethodPost, documentPath(goods_receipt.Definition),
				withPosting(f.draft(day(11, 5), f.from(f.supplier), f.line(1, "price", "80", "customerOrderId", order["id"]))))
		},
		"the order is posted again": func(t *testing.T, f *workshop, order fields) <-chan answer {
			return f.start(t, http.MethodPost, pathOf(customer_order.Definition, order)+"/post", nil)
		},
		"the order is unposted": func(t *testing.T, f *workshop, order fields) <-chan answer {
			return f.start(t, http.MethodPost, pathOf(customer_order.Definition, order)+"/unpost", nil)
		},
		"the order is cancelled": func(t *testing.T, f *workshop, order fields) <-chan answer {
			body := editable(order, with("stateId", order_state.Rejected))
			body["version"] = order["version"]
			return f.start(t, http.MethodPut, pathOf(customer_order.Definition, order)+"/repost", body)
		},
		"a sale of the last free piece": func(t *testing.T, f *workshop, _ fields) <-chan answer {
			return f.start(t, http.MethodPost, documentPath(goods_issue.Definition), withPosting(f.draft(day(11, 25),
				fields{"customerId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, f.line(1, "price", "1"))))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorkshop(t)
			f.bought(t, day(11, 1), f.warehouse, 3, 100)
			job := f.repair(t, "ЗН-1", []fields{f.line(2, "price", "400")}, []fields{f.line(1, "workCode", 11)})
			order := job.supply(t, func(_ fields, lines []fields) { lines[0]["reserve"], lines[1]["reserve"] = 2, 0 })
			job.turn(t, workCompleted)
			job.body["stateId"] = workClosed
			closing := f.start(t, http.MethodPut, job.url()+"/repost", job.body)
			other := rival(t, f, order)
			one, two := <-closing, <-other
			for _, a := range []answer{one, two} {
				require.Contains(t, []int{200, 201, 204, 400, 409, 422}, a.status, a.body)
			}
			require.True(t, one.status == 200 || two.status < 300, "%v %v", one.body, two.body)
			left := int64(3)
			if one.status == 200 {
				left -= 3
			}
			switch {
			case two.status >= 300:
			case name == "a receipt":
				left++
			case name == "a sale of the last free piece":
				left--
			}
			balances, err := stock.Register.Balances(f.ctx, accumulation.Filter{"item_id": f.oil})
			require.NoError(t, err)
			total := pieces(0)
			for _, b := range balances {
				total += b.Quantity
			}
			require.Equal(t, pieces(left), total)
			f.supplyIsTheRegisters(t, f.ctx)
			for key, s := range f.stored(t, f.organization) {
				require.GreaterOrEqual(t, s.Awaited, pieces(0), key)
				require.GreaterOrEqual(t, s.Reserved, pieces(0), key)
				require.LessOrEqual(t, s.Reserved, s.Awaited, "a reserve nobody awaits")
			}
		})
	}
}

func (f *workshop) supplyRows(t *testing.T, ctx context.Context, query fields) []map[string]any {
	t.Helper()
	return reportItems(t, callReport(t, f.router, ctx, http.MethodPost, supplyReport, query, 200))
}

// supplyIsTheRegisters holds the sums of the report against the balances of
// the orders that supply work orders.
func (f *workshop) supplyIsTheRegisters(t *testing.T, ctx context.Context) {
	t.Helper()
	want := map[string]demand.Supply{}
	for key, s := range f.stored(t, f.organization) {
		var supplies bool
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT work_order_id IS NOT NULL FROM doc_customer_orders WHERE id = $1`, key.Order).Scan(&supplies))
		if supplies {
			want[key.Order.String()+key.Item.String()] = s
		}
	}
	got := map[string]demand.Supply{}
	for _, row := range f.supplyRows(t, ctx, fields{"select": []string{"customer_order_id", "item_id", "ordered", "reserved", "placed"}}) {
		if order, ok := row["customer_order_id"].(string); ok && order != "" {
			s := got[order+row["item_id"].(string)]
			got[order+row["item_id"].(string)] = demand.Supply{
				Awaited: s.Awaited + quantity(t, row["ordered"]), Reserved: s.Reserved + quantity(t, row["reserved"]), Placed: s.Placed + quantity(t, row["placed"]),
			}
		}
	}
	require.Equal(t, want, got)
}

// Working roles do the whole job, and nobody sees through the supply what they
// may not see in the documents.
func TestWorkOrderSupplyRights(t *testing.T) {
	f := newWorkshop(t)
	f.bought(t, day(11, 1), f.warehouse, 2, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(2, "price", "400")}, []fields{f.line(1, "workCode", 11)})
	path := documentPath(customer_order.Definition)
	basis := path + "/based-on/work_order/" + job.current["id"].(string)
	manager := f.roleUser(t, registry.RoleManager)
	callDocument(t, f.router, f.roleUser(t, registry.RoleAccountant), http.MethodGet, basis, nil, 403)
	draft := callDocument(t, f.router, manager, http.MethodGet, basis, nil, 200)

	hiding := func(key, field string) context.Context {
		policy := &security.FieldPolicy{AllowedFields: []string{"*", "-" + field}}
		if part, column, ok := strings.Cut(field, "."); ok {
			policy = &security.FieldPolicy{AllowedFields: []string{"*"}, TableParts: map[string][]string{part: {"*", "-" + column}}}
		}
		return withSecurityProfile(manager, nil, map[string]*security.FieldPolicy{key + ":read": policy})
	}
	// The stock is hidden, so the draft reserves nothing and says nothing of it.
	blind := callDocument(t, f.router, hiding(stock.Register.Key(), "quantity"), http.MethodGet, basis, nil, 200)
	require.Equal(t, 0.0, goodsOf(blind)[0]["reserve"])
	fill := filling(fields{"workOrderId": job.current["id"], "warehouseId": f.warehouse})
	for _, field := range []string{"goods.quantity", "materials.item_id"} {
		callDocument(t, f.router, hiding("work_order", field), http.MethodGet, basis, nil, 403)
		callDocument(t, f.router, hiding("work_order", field), http.MethodPost, path+"/fill/goods", fill, 403)
	}
	elsewhere := withSecurityProfile(manager, map[string][]string{"organization": {f.addOrganization(t, "ORG-B").String()}}, nil)
	callDocument(t, f.router, elsewhere, http.MethodPost, path+"/fill/goods", fill, 403)
	require.Empty(t, f.supplyRows(t, elsewhere, fields{}))

	order := callDocument(t, f.router, manager, http.MethodPost, path, entering(draft, nil), 201)
	f.supplyIsTheRegisters(t, manager)
	for role, sees := range map[string]int{registry.RoleAccountant: 200, content.RoleStorekeeper: 403, content.RoleCashier: 403} {
		callReport(t, f.router, f.roleUser(t, role), http.MethodPost, supplyReport, fields{}, sees)
	}
	for _, key := range []string{customer_orders.Register.Key(), stock.Register.Key(), supplier_orders.Register.Key()} {
		callReport(t, f.router, hiding(key, "quantity"), http.MethodPost, supplyReport, fields{}, 403)
	}
	workbook := workbookRows(t, callReport(t, f.router, manager, http.MethodPost, supplyReport+"/export?format=xlsx", fields{"exportColumns": []string{"work_order_id__number", "required", "lacking"}}, 200))
	require.Contains(t, workbook, []string{"Заказ-наряд", "Нужно", "Осталось закупить"})
	message := callDocument(t, f.printRouter(t), f.ctx, http.MethodGet, pathOf(customer_order.Definition, order)+"/print", nil, 400)["message"]
	require.Contains(t, message, "распечатайте заказ-наряд")
}

// Without the option a shop has neither the command nor the fields.
func TestWorkOrderSupplyOption(t *testing.T) {
	f := newWorkshop(t)
	job := f.repair(t, "ЗН-1", []fields{f.line(1, "price", "400")}, []fields{})
	order := job.supply(t, nil)
	f.bought(t, day(11, 1), f.warehouse, 1, 100)
	job.close(t)
	f.setWorkOrders(t, false)
	f.refused(t, http.MethodPost, documentPath(customer_order.Definition)+"/fill/goods", filling(fields{"warehouseId": f.warehouse}), 422, "OPTION_DISABLED")
	stored := f.call(t, http.MethodGet, pathOf(customer_order.Definition, order), nil, 200)
	require.NotContains(t, stored, "workOrderId")
	require.NotContains(t, goodsOf(stored)[0], "workOrderLine")
	// The old order is still finished as usual, and the link survives.
	f.alter(t, order, with("stateId", order_state.Done), 200)
	f.setWorkOrders(t, true)
	stored = f.call(t, http.MethodGet, pathOf(customer_order.Definition, order), nil, 200)
	require.Equal(t, job.current["id"], stored["workOrderId"])
	require.Equal(t, job.line("goods", 0)["code"], goodsOf(stored)[0]["workOrderLine"])
}
