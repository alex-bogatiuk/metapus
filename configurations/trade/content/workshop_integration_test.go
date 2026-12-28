//go:build integration

package content_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	workshops "github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func (f *workshop) setWorkshop(t *testing.T, on bool) {
	t.Helper()
	got := <-f.start(t, http.MethodPut, "/options/workshop_stock", fields{"enabled": on})
	require.Equal(t, 200, got.status, got.body)
}

// newPlant is a workshop whose goods are issued before the work order is
// closed.
func newPlant(t *testing.T) *workshop {
	t.Helper()
	f := newWorkshop(t)
	f.setWorkshop(t, true)
	return f
}

// moving is the body of an issue or a return of the work order's goods.
func (r *repair) moving(def entity.Definition, lines ...fields) fields {
	return fields{
		"number": def.Number.Prefix + "-" + id.Compact(id.New())[16:], "date": "2026-11-25T12:00:00Z",
		"workOrderId": r.current["id"], "warehouseId": r.f.warehouse, "goods": lines,
	}
}

// part is a line that names the work order's line by its code.
func (r *repair) part(part string, at, quantity int, more ...any) fields {
	line := r.f.line(quantity, more...)
	line["itemId"], line["workOrderLine"] = r.line(part, at)["itemId"], r.line(part, at)["code"]
	return line
}

func (r *repair) move(t *testing.T, def entity.Definition, lines ...fields) fields {
	t.Helper()
	return r.f.call(t, http.MethodPost, documentPath(def), withPosting(r.moving(def, lines...)), 201)
}

func (r *repair) notMoved(t *testing.T, code string, def entity.Definition, lines ...fields) fields {
	t.Helper()
	out := r.f.call(t, http.MethodPost, documentPath(def), withPosting(r.moving(def, lines...)), 422)
	require.Equal(t, code, out["code"], out)
	return out
}

// based is a document posted as its basis fills it.
func (r *repair) based(t *testing.T, def entity.Definition) fields {
	t.Helper()
	draft := r.f.draftOf(t, def, work_order.Definition, r.current)
	lines := goodsOf(draft)
	for _, line := range lines {
		for key := range line {
			if !slices.Contains([]string{"itemId", "quantity", "workOrderLine", "binId"}, key) {
				delete(line, key)
			}
		}
	}
	body := r.moving(def, lines...)
	body["warehouseId"], body["organizationId"] = draft["warehouseId"], draft["organizationId"]
	return r.f.call(t, http.MethodPost, documentPath(def), withPosting(body), 201)
}

// rework posts an issue or a return again with other lines.
func (r *repair) rework(t *testing.T, def entity.Definition, stored fields, want int, lines ...fields) fields {
	t.Helper()
	current := r.f.call(t, http.MethodGet, pathOf(def, stored), nil, 200)
	body := fields{"number": current["number"], "date": current["date"], "organizationId": current["organizationId"], "workOrderId": current["workOrderId"],
		"warehouseId": current["warehouseId"], "version": current["version"], "goods": lines}
	return r.f.call(t, http.MethodPut, pathOf(def, stored)+"/repost", body, want)
}

// has is what the workshop has for the work order; under is how much of it
// came under an order.
func (r *repair) has(t *testing.T, want, under int64) {
	t.Helper()
	balances, err := work_in_progress.Register.Balances(r.f.ctx, accumulation.Filter{"work_order_id": idOf(r.current)})
	require.NoError(t, err)
	total, ordered := pieces(0), pieces(0)
	for _, b := range balances {
		total += b.Quantity
		if b.CustomerOrderID != work_in_progress.Beside() {
			ordered += b.Quantity
		}
	}
	require.Equal(t, []types.Quantity{pieces(want), pieces(under)}, []types.Quantity{total, ordered})
}

func (f *workshop) all(t *testing.T) types.Quantity {
	t.Helper()
	balances, err := stock.Register.Balances(f.ctx, accumulation.Filter{"item_id": f.oil})
	require.NoError(t, err)
	total := pieces(0)
	for _, b := range balances {
		total += b.Quantity
	}
	return total
}

func linkedTo(t *testing.T, refusal fields, def entity.Definition, stored fields) {
	t.Helper()
	details, _ := refusal["details"].(fields)
	objects, _ := details["objects"].([]any)
	require.True(t, slices.ContainsFunc(objects, func(object any) bool {
		link := object.(fields)
		return link["name"] == stored["number"] && link["url"] == "/documents/"+def.Route+"/"+stored["id"].(string)
	}), "%s %v in %v", def.Route, stored["id"], refusal)
	require.Contains(t, refusal["message"], stored["number"])
}

// The check of the stage: four parts, two in stock. Whether they go through
// the workshop or straight from the warehouse, none is demanded, bought, sold
// or written off twice.
func TestWorkshopStage(t *testing.T) {
	for name, issued := range map[string]bool{"through the workshop": true, "straight from the warehouse": false} {
		t.Run(name, func(t *testing.T) {
			f := newWorkshop(t)
			if issued {
				f.setWorkshop(t, true)
			}
			f.bought(t, day(11, 1), f.warehouse, 2, 100)
			job := f.repair(t, "ЗН-1", []fields{f.line(4, "price", "400")}, []fields{})
			require.Equal(t, issued, job.current["workshopStock"] == true)
			order := job.supply(t, nil)
			placed := f.ordered(t, f.line(2, "customerOrderId", order["id"]))
			row := func() map[string]any {
				t.Helper()
				columns := []string{"required", "not_ordered", "ordered", "reserved", "placed", "lacking"}
				if issued {
					columns = append(columns, "in_workshop")
				} else {
					callReport(t, f.router, f.ctx, http.MethodPost, supplyReport, fields{"select": []string{"in_workshop"}}, 400)
				}
				rows := f.supplyRows(t, f.ctx, fields{"select": columns})
				require.Len(t, rows, 1)
				if !issued {
					rows[0]["in_workshop"] = "0"
				}
				return rows[0]
			}
			inWorkshop, awaited, reserved := "0", "4", "2"
			if issued {
				job.based(t, workshop_issue.Definition)
				job.has(t, 2, 2)
				inWorkshop, awaited, reserved = "2", "2", "0"
			}
			f.holdsFor(t, order, map[bool]int64{true: 0, false: 2}[issued])
			require.Equal(t, map[string]any{"required": "4", "in_workshop": inWorkshop, "not_ordered": "0", "ordered": awaited, "reserved": reserved, "placed": "2", "lacking": "0"}, row())

			f.arrived(t, f.byOrder(1, placed, "customerOrderId", order["id"]))
			reserved = map[bool]string{true: "1", false: "3"}[issued]
			require.Equal(t, map[string]any{"required": "4", "in_workshop": inWorkshop, "not_ordered": "0", "ordered": awaited, "reserved": reserved, "placed": "1", "lacking": "0"}, row())
			f.supplyIsTheRegisters(t, f.ctx)
			f.nothingFor(t, supplier_order.Definition, customer_order.Definition, order)

			f.edit(t, supplier_order.Definition, placed, withLine(0, "refused", 1))
			require.Equal(t, map[string]any{"required": "4", "in_workshop": inWorkshop, "not_ordered": "0", "ordered": awaited, "reserved": reserved, "placed": "0", "lacking": "1"}, row())
			require.Equal(t, 1.0, goodsOf(f.draftOf(t, supplier_order.Definition, customer_order.Definition, order))[0]["quantity"])

			again := f.ordered(t, f.line(1, "customerOrderId", order["id"]))
			f.arrived(t, f.byOrder(1, again, "customerOrderId", order["id"]))
			if issued {
				job.turnRefused(t, workCompleted, workshops.CodeNotIssued)
				job.based(t, workshop_issue.Definition)
				job.has(t, 4, 4)
				require.Equal(t, pieces(0), f.all(t))
			}
			closed := job.close(t)
			require.Equal(t, issued, closed["supplyOrderId"] == nil)
			job.has(t, 0, 0)
			for range 2 {
				require.Equal(t, pieces(0), f.all(t))
				require.Equal(t, demand.Supply{}, f.stored(t, f.organization)[demand.Key{Order: idOf(order), Item: f.oil}])
				sold, err := sales.Register.Movements(f.ctx, idOf(closed))
				require.NoError(t, err)
				goods := slices.DeleteFunc(sold, func(m sales.Movement) bool { return m.ItemID != f.oil })
				require.Len(t, goods, 1)
				require.Equal(t, pieces(4), goods[0].Quantity)
				taken, err := stock.Register.Movements(f.ctx, idOf(closed))
				require.NoError(t, err)
				require.Equal(t, issued, len(taken) == 0, "closing takes from the warehouse only what the workshop was not given")
				f.call(t, http.MethodPost, job.url()+"/post", nil, 200)
			}
			f.alter(t, order, func(body fields, _ []fields) { body["stateId"] = order_state.Done }, 200)

			// Either way the sale bears all the four parts cost.
			f.closeMonth(t, 11)
			f.costs(t, f.warehouse, monthStart(12), 0, 0)
			f.inCost(t, monthStart(12), 0, 0)
			bought, err := purchases.Register.Turnovers(f.ctx, monthStart(11), monthStart(12), accumulation.Filter{"item_id": f.oil})
			require.NoError(t, err)
			var paid types.MinorUnits
			for _, p := range bought {
				paid += p.Amount
			}
			require.Positive(t, paid)
			require.Equal(t, map[id.ID]types.MinorUnits{idOf(closed): paid}, f.soldFor(t, 11))
			f.balanced(t, 11, 11)
		})
	}
}

func (r *repair) turnRefused(t *testing.T, state, code string) fields {
	t.Helper()
	before := r.body["stateId"]
	r.body["stateId"] = state
	out := r.f.call(t, http.MethodPut, r.url()+"/repost", r.body, 422)
	require.Equal(t, code, out["code"], out)
	r.body["stateId"] = before
	return out
}

// What the workshop has cannot be lost by changing the work order: it is
// returned first. The refusals name the documents to open.
func TestWorkshopKeepsWhatItHas(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(11, 1), f.warehouse, 10, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "400")}, []fields{f.line(2, "workCode", 11)})
	issue := job.move(t, workshop_issue.Definition, job.part("goods", 0, 3), job.part("materials", 0, 1))
	require.Equal(t, f.organization.String(), issue["organizationId"])
	job.has(t, 4, 0)
	f.holds(t, f.warehouse, 6)

	over := job.notMoved(t, workshops.CodeOverIssued, workshop_issue.Definition, job.part("materials", 0, 2))
	require.Contains(t, over["message"], "не больше 1")
	back := job.move(t, workshop_return.Definition, job.part("goods", 0, 1))
	job.has(t, 3, 0)
	linkedTo(t, job.notMoved(t, workshops.CodeOverReturned, workshop_return.Definition, job.part("goods", 0, 3)), workshop_return.Definition, back)
	job.notMoved(t, workshops.CodeOverReturned, workshop_return.Definition, job.part("materials", 0, 2))
	related := map[any][]any{}
	for _, group := range f.call(t, http.MethodGet, job.url()+"/related-documents", nil, 200)["flatGroups"].([]any) {
		for _, item := range group.(fields)["items"].([]any) {
			related[group.(fields)["entityName"]] = append(related[group.(fields)["entityName"]], item.(fields)["id"])
		}
	}
	require.Equal(t, map[any][]any{"WorkshopIssue": {issue["id"]}, "WorkshopReturn": {back["id"]}}, related, "the work order leads to both")
	// An issue is not undone under its return.
	f.refused(t, http.MethodPost, pathOf(workshop_issue.Definition, issue)+"/unpost", nil, 422, accumulation.CodeInsufficientBalance)

	goods, materials := job.body["goods"], job.body["materials"]
	for name, change := range map[string]func(){
		"a deleted line":     func() { job.body["goods"] = []fields{} },
		"a deleted material": func() { job.body["materials"] = []fields{} },
		"less than issued": func() {
			job.body["goods"] = []fields{f.line(1, "price", "400", "lineId", goods.([]fields)[0]["lineId"])}
		},
		"another item": func() {
			job.body["materials"] = []fields{{"itemId": f.pads, "quantity": 2, "workCode": 11, "lineId": materials.([]fields)[0]["lineId"]}}
		},
		"another line for it": func() { job.body["goods"] = []fields{f.line(3, "price", "400")} },
	} {
		t.Run(name, func(t *testing.T) {
			change()
			refusal := job.turnRefused(t, workInProgress, workshops.CodeHasGoods)
			linkedTo(t, refusal, workshop_issue.Definition, issue)
			require.Contains(t, refusal["message"], "Возврат из цеха")
			job.body["goods"], job.body["materials"] = goods, materials
		})
	}
	linkedTo(t, job.turnRefused(t, workCancelled, workshops.CodeHasGoods), workshop_issue.Definition, issue)
	f.refused(t, http.MethodPost, job.url()+"/deletion-mark", fields{"marked": true}, 422, workshops.CodeHasGoods)
	require.Contains(t, job.turnRefused(t, workCompleted, workshops.CodeNotIssued)["message"], "выдано 2 из 3")
	job.body["organizationId"] = f.addOrganization(t, "ORG-B")
	job.turnRefused(t, workInProgress, workshops.CodeHasGoods)
	job.body["organizationId"] = f.organization

	// What was not issued may be given up.
	job.body["goods"].([]fields)[0]["quantity"], job.body["materials"].([]fields)[0]["quantity"] = 2, 1
	job.turn(t, workInProgress)
	job.turn(t, workCompleted)
	job.notMoved(t, workshops.CodeNotInWork, workshop_issue.Definition, job.part("goods", 0, 1))
	job.notMoved(t, workshops.CodeNotInWork, workshop_return.Definition, job.part("goods", 0, 1))
	f.refused(t, http.MethodPost, pathOf(workshop_return.Definition, back)+"/unpost", nil, 422, workshops.CodeNotInWork)
	job.turn(t, workClosed)
	job.has(t, 0, 0)
	f.holds(t, f.warehouse, 7)
	for _, doc := range []struct {
		def    entity.Definition
		stored fields
	}{{workshop_issue.Definition, issue}, {workshop_return.Definition, back}} {
		f.call(t, http.MethodPost, pathOf(doc.def, doc.stored)+"/post", nil, 200) // changes nothing
		require.Contains(t, []any{workshops.CodeNotInWork, accumulation.CodeInsufficientBalance}, f.call(t, http.MethodPost, pathOf(doc.def, doc.stored)+"/unpost", nil, 422)["code"])
	}
	job.has(t, 0, 0)
	f.holds(t, f.warehouse, 7)

	// Reopening brings the goods back to the workshop, not to the warehouse.
	job.turn(t, workInProgress)
	job.has(t, 3, 0)
	f.holds(t, f.warehouse, 7)
	job.based(t, workshop_return.Definition)
	job.has(t, 0, 0)
	f.holds(t, f.warehouse, 10)
	job.turn(t, workCancelled)
	f.setWorkshop(t, false)
}

// Issues find out themselves what of the goods is the order's, and a return
// goes back the way the goods came.
func TestWorkshopSettlesTheOrder(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(11, 1), f.warehouse, 6, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(5, "price", "400")}, []fields{f.line(3, "workCode", 11)})
	first := job.move(t, workshop_issue.Definition, job.part("goods", 0, 1))
	draft := f.draftOf(t, customer_order.Definition, work_order.Definition, job.current)
	require.Equal(t, []any{4.0, 3.0}, []any{goodsOf(draft)[0]["quantity"], goodsOf(draft)[1]["quantity"]}, "the workshop has one of the five")
	f.call(t, http.MethodPost, documentPath(customer_order.Definition), entering(draft, withLine(0, "quantity", 5)), 400)
	order := job.supply(t, func(_ fields, lines []fields) {
		lines[0]["quantity"], lines[0]["reserve"] = 3, 2
		lines[1]["reserve"] = 1
	})
	oil := demand.Key{Order: idOf(order), Item: f.oil}
	need := func() demand.Supply { return f.stored(t, f.organization)[oil] }
	require.Equal(t, demand.Supply{Awaited: pieces(6), Reserved: pieces(3)}, need())
	f.holds(t, f.warehouse, 2)
	// The first issue is posted again: the order made since does not take it over.
	f.call(t, http.MethodPost, pathOf(workshop_issue.Definition, first)+"/post", nil, 200)
	job.has(t, 1, 0)
	require.Equal(t, demand.Supply{Awaited: pieces(6), Reserved: pieces(3)}, need())

	// Five are needed: one is here, three are ordered, so one is nobody's. The
	// reserve goes first, then the free piece beside the order.
	second := job.move(t, workshop_issue.Definition, job.part("goods", 0, 4))
	job.has(t, 5, 3)
	require.Equal(t, demand.Supply{Awaited: pieces(3), Reserved: pieces(0)}, need())
	f.holds(t, f.warehouse, 1)
	job.body["goods"].([]fields)[0]["quantity"] = 4
	job.turnRefused(t, workInProgress, workshops.CodeHasGoods)
	job.body["goods"].([]fields)[0]["quantity"] = 5

	// A smaller issue gives back the free piece first.
	job.rework(t, workshop_issue.Definition, second, 200, job.part("goods", 0, 3))
	job.has(t, 4, 3)
	f.holds(t, f.warehouse, 2)
	job.rework(t, workshop_issue.Definition, second, 200, job.part("goods", 0, 4))
	job.has(t, 5, 3)
	require.Equal(t, demand.Supply{Awaited: pieces(3)}, need())

	back := job.move(t, workshop_return.Definition, job.part("goods", 0, 4))
	job.has(t, 1, 1)
	require.Equal(t, demand.Supply{Awaited: pieces(5), Reserved: pieces(2)}, need(), "two beside the order are free again, two are its reserve")
	f.holds(t, f.warehouse, 3)
	f.call(t, http.MethodPost, pathOf(workshop_return.Definition, back)+"/post", nil, 200)
	require.Equal(t, demand.Supply{Awaited: pieces(5), Reserved: pieces(2)}, need())
	f.supplyIsTheRegisters(t, f.ctx)
	f.call(t, http.MethodPost, pathOf(workshop_return.Definition, back)+"/unpost", nil, 200)
	job.has(t, 5, 3)
	require.Equal(t, demand.Supply{Awaited: pieces(3)}, need())

	// The fill keeps the order's lines as big as what they have given.
	filled := f.call(t, http.MethodPost, documentPath(customer_order.Definition)+"/fill/goods", filling(fields{"workOrderId": job.current["id"], "warehouseId": f.warehouse}), 200)
	require.Equal(t, []any{3.0, 3.0}, []any{goodsOf(filled)[0]["quantity"], goodsOf(filled)[1]["quantity"]})
	f.alter(t, order, withLine(0, "quantity", 4), 400)

	// A closed order takes nothing back: what it supplied becomes free.
	f.alter(t, order, func(body fields, _ []fields) { body["stateId"] = order_state.Done }, 200)
	holding := f.all(t)
	job.based(t, workshop_return.Definition)
	job.has(t, 0, 0)
	f.holds(t, f.warehouse, 6)
	require.Equal(t, holding+pieces(5), f.all(t))
	f.refused(t, http.MethodPost, pathOf(workshop_issue.Definition, second)+"/unpost", nil, 422, accumulation.CodeInsufficientBalance)
	require.Equal(t, 5.0, goodsOf(f.draftOf(t, customer_order.Definition, work_order.Definition, job.current))[0]["quantity"])
}

// Goods come from several bins and warehouses and go back where they came
// from. Sales, consumption and their cost are those of the warehouse that gave
// them, whichever day of the month the work order is closed.
func TestWorkshopOverWarehousesAndBins(t *testing.T) {
	f := newPlant(t)
	f.enable(t)
	price := func(quantity, price int, more ...any) fields {
		return f.line(quantity, append([]any{"price", fmt.Sprint(price)}, more...)...)
	}
	receive := func(warehouse id.ID, lines ...fields) {
		f.write(t, goods_receipt.Definition, day(11, 1), fields{"supplierId": f.supplier, "warehouseId": warehouse, "currencyId": f.currency}, lines...)
	}
	receive(f.warehouse, price(2, 100, "binId", f.a), price(2, 100, "binId", f.b))
	receive(f.other, price(3, 160, "binId", f.foreign))
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "100")}, []fields{f.line(2, "workCode", 11, "binId", f.b)})
	filled := f.draftOf(t, workshop_issue.Definition, work_order.Definition, job.current)
	require.Equal(t, []any{3.0, 1.0}, []any{goodsOf(filled)[0]["quantity"], goodsOf(filled)[1]["quantity"]}, "the warehouse has four of the five")
	require.Equal(t, f.b.String(), goodsOf(filled)[1]["binId"])

	short := job.notMoved(t, bins.CodeShortage, workshop_issue.Definition, job.part("goods", 0, 3, "binId", f.a))
	require.NotEmpty(t, short["message"])
	job.move(t, workshop_issue.Definition, job.part("goods", 0, 1, "binId", f.a), job.part("goods", 0, 1, "binId", f.b))
	f.lies(t, f.a, 1)
	f.lies(t, f.b, 1)
	from := func(warehouse id.ID, def entity.Definition, want int, lines ...fields) fields {
		body := job.moving(def, lines...)
		body["warehouseId"] = warehouse
		return f.call(t, http.MethodPost, documentPath(def), withPosting(body), want)
	}
	from(f.other, workshop_issue.Definition, 201, job.part("goods", 0, 1, "binId", f.foreign), job.part("materials", 0, 2, "binId", f.foreign))
	job.has(t, 5, 0)
	out := from(f.warehouse, workshop_return.Definition, 422, job.part("materials", 0, 1, "binId", f.a))
	require.Equal(t, workshops.CodeOverReturned, out["code"], out)
	require.Contains(t, out["message"], "другого склада")
	back := job.move(t, workshop_return.Definition, job.part("goods", 0, 1, "binId", f.a))
	f.lies(t, f.a, 2)
	job.rework(t, workshop_return.Definition, back, 200, job.part("goods", 0, 1, "binId", f.b))
	f.lies(t, f.a, 1)
	f.lies(t, f.b, 2)
	f.call(t, http.MethodPost, pathOf(workshop_return.Definition, back)+"/unpost", nil, 200)
	f.binsMatchStock(t, "after issues and returns")

	job.close(t)
	job.has(t, 0, 0)
	f.binsMatchStock(t, "after closing")
	sold, err := sales.Register.Movements(f.ctx, idOf(job.current))
	require.NoError(t, err)
	revenue := map[id.ID][]int64{}
	for _, m := range sold {
		if m.ItemID == f.oil {
			revenue[m.WarehouseID] = []int64{int64(m.Quantity), int64(m.Revenue)}
		}
	}
	require.Equal(t, map[id.ID][]int64{f.warehouse: {int64(pieces(2)), 200}, f.other: {int64(pieces(1)), 100}}, revenue)

	closing := f.call(t, http.MethodPost, documentPath(month_closing.Definition), fields{"number": "ЗМ-1", "date": "2026-11-30T10:00:00Z", "organizationId": f.organization, "postImmediately": true}, 201)
	cost := func() (goods, materials types.MinorUnits) {
		t.Helper()
		rows, err := sales.Register.Turnovers(f.ctx, day(11, 1), day(12, 1), accumulation.Filter{"item_id": f.oil})
		require.NoError(t, err)
		for _, row := range rows {
			if row.WorkOrderID == idOf(job.current) {
				if row.WorkCode == "" {
					goods += row.Cost
				}
			}
		}
		consumed, err := stock_operations.Register.Turnovers(f.ctx, day(11, 1), day(12, 1), accumulation.Filter{"item_id": f.oil, "work_order_id": idOf(job.current)})
		require.NoError(t, err)
		for _, row := range consumed {
			materials += row.Cost
		}
		return goods, materials
	}
	goods, materials := cost()
	require.Equal(t, []types.MinorUnits{360, 320}, []types.MinorUnits{goods, materials})
	f.costs(t, f.warehouse, day(12, 1), 2, 200)
	f.costs(t, f.other, day(12, 1), 0, 0)
	f.call(t, http.MethodPost, documentPath(month_closing.Definition)+"/"+closing["id"].(string)+"/post", nil, 200)
}

// Issued in October and closed in November: in between the parts are in the
// workshop with their cost, and closing the work order takes them out of it.
func TestWorkshopAcrossMonths(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(10, 1), f.warehouse, 5, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(2, "price", "400")}, []fields{})
	october := job.moving(workshop_issue.Definition, job.part("goods", 0, 2))
	october["date"] = "2026-10-20T10:00:00Z"
	issue := f.call(t, http.MethodPost, documentPath(workshop_issue.Definition), withPosting(october), 201)
	month := func(number, date string) {
		t.Helper()
		f.call(t, http.MethodPost, documentPath(month_closing.Definition), fields{"number": number, "date": date, "organizationId": f.organization, "postImmediately": true}, 201)
	}
	month("ЗМ-10", "2026-10-31T10:00:00Z")
	f.costs(t, f.warehouse, day(11, 1), 3, 300)
	f.inCost(t, day(11, 1), 2, 200)
	job.close(t)
	month("ЗМ-11", "2026-11-30T10:00:00Z")
	f.costs(t, f.warehouse, day(12, 1), 3, 300)
	f.inCost(t, day(12, 1), 0, 0)

	// The sale cannot be earlier than the goods were given.
	job.turn(t, workInProgress)
	job.rework(t, workshop_issue.Definition, issue, 200, job.part("goods", 0, 2))
	job.turn(t, workCompleted)
	job.body["date"] = "2026-09-30T10:00:00Z"
	refusal := job.turnRefused(t, workClosed, workshops.CodeLaterMonth)
	require.Contains(t, refusal["message"], "20.10.2026")
	job.body["date"] = "2026-10-05T10:00:00Z"
	job.turn(t, workClosed)
	consumed, err := work_in_progress.Register.Movements(f.ctx, idOf(job.current))
	require.NoError(t, err)
	require.Equal(t, day(10, 20), consumed[0].Period.UTC(), "the goods leave the workshop no earlier than they came")
}

// The work order keeps the way it was begun; the option decides only for the
// next one, and it is not disabled over goods in the workshop.
func TestWorkshopOption(t *testing.T) {
	f := newWorkshop(t)
	f.bought(t, day(11, 1), f.warehouse, 9, 100)
	old := f.repair(t, "ЗН-1", []fields{f.line(1, "price", "400")}, []fields{})
	f.refused(t, http.MethodPost, documentPath(workshop_issue.Definition), old.moving(workshop_issue.Definition, old.part("goods", 0, 1)), 422, "OPTION_DISABLED")
	require.Equal(t, false, f.call(t, http.MethodGet, old.url(), nil, 200)["workshopStock"])
	f.setWorkshop(t, true)
	refusal := old.notMoved(t, workshops.CodeNotInWork, workshop_issue.Definition, old.part("goods", 0, 1))
	require.Contains(t, refusal["message"], "без цехового учёта")
	old.turn(t, workInProgress)
	require.Equal(t, false, old.current["workshopStock"])

	job := f.repair(t, "ЗН-2", []fields{f.line(2, "price", "400")}, []fields{})
	require.Equal(t, true, job.current["workshopStock"])
	issue := job.move(t, workshop_issue.Definition, job.part("goods", 0, 2))
	require.Contains(t, f.disabling(t, "workshop_stock")["message"], "ЗН-2")
	f.disabling(t, "work_orders")
	job.close(t)
	old.close(t)
	f.holds(t, f.warehouse, 6)

	unused := f.repair(t, "ЗН-3", []fields{f.line(1, "price", "400")}, []fields{})
	f.setWorkshop(t, false)
	unused.close(t)
	f.holds(t, f.warehouse, 5)
	// A closed one is posted again as it was, but not reopened: its goods would
	// be in a workshop nobody sees.
	f.call(t, http.MethodPost, job.url()+"/post", nil, 200)
	job.turnRefused(t, workInProgress, workshops.CodeDisabled)
	stored := f.call(t, http.MethodGet, job.url(), nil, 200)
	require.Equal(t, false, stored["workshopStock"], "hidden with the option")
	f.holds(t, f.warehouse, 5)
	f.setWorkshop(t, true)
	job.keep(stored)
	job.turn(t, workInProgress)
	require.Equal(t, true, job.current["workshopStock"])
	job.has(t, 2, 0)
	f.call(t, http.MethodPost, pathOf(workshop_issue.Definition, issue)+"/unpost", nil, 200)
	job.has(t, 0, 0)
	f.holds(t, f.warehouse, 7)
	copied := f.repair(t, "ЗН-4", []fields{f.line(1, "price", "400")}, []fields{})
	copied.turn(t, workCancelled)
	require.Equal(t, false, copied.current["workshopStock"])
}

func (f *workshop) disabling(t *testing.T, option string) fields {
	t.Helper()
	got := <-f.start(t, http.MethodPut, "/options/"+option, fields{"enabled": false})
	require.Equal(t, 422, got.status, got.body)
	return got.body
}

// Whatever meets at one work order waits for it: nothing is issued, returned or
// consumed twice, and nobody deadlocks.
func TestWorkshopConcurrently(t *testing.T) {
	issue, giveBack := workshop_issue.Definition, workshop_return.Definition
	post := func(def entity.Definition, quantity int) func(*testing.T, *repair, fields) <-chan answer {
		return func(t *testing.T, job *repair, _ fields) <-chan answer {
			return job.f.start(t, http.MethodPost, documentPath(def), withPosting(job.moving(def, job.part("goods", 0, quantity))))
		}
	}
	turn := func(state string) func(*testing.T, *repair, fields) <-chan answer {
		return func(t *testing.T, job *repair, _ fields) <-chan answer {
			job.body["stateId"] = state
			return job.f.start(t, http.MethodPut, job.url()+"/repost", job.body)
		}
	}
	receive := func(t *testing.T, job *repair, order fields) <-chan answer {
		return job.f.start(t, http.MethodPost, documentPath(goods_receipt.Definition),
			withPosting(job.f.draft(day(11, 5), job.f.from(job.f.supplier), job.f.line(1, "price", "80", "customerOrderId", order["id"]))))
	}
	reorder := func(t *testing.T, job *repair, order fields) <-chan answer {
		return job.f.start(t, http.MethodPost, pathOf(customer_order.Definition, order)+"/post", nil)
	}
	disable := func(t *testing.T, job *repair, _ fields) <-chan answer {
		return job.f.start(t, http.MethodPut, "/options/workshop_stock", fields{"enabled": false})
	}
	for name, tt := range map[string]struct {
		given     int // before the race, of the four the line needs
		one, two  func(*testing.T, *repair, fields) <-chan answer
		exclusive bool // both cannot win
	}{
		"two issues of the last pieces":    {given: 0, one: post(issue, 3), two: post(issue, 3), exclusive: true},
		"two returns of the same":          {given: 4, one: post(giveBack, 3), two: post(giveBack, 3), exclusive: true},
		"a return and the completion":      {given: 4, one: post(giveBack, 1), two: turn(workCompleted), exclusive: true},
		"an issue and a return":            {given: 2, one: post(issue, 2), two: post(giveBack, 2)},
		"an issue and a receipt":           {given: 0, one: post(issue, 2), two: receive},
		"an issue and the order again":     {given: 1, one: post(issue, 2), two: reorder},
		"an issue and the cancellation":    {given: 0, one: post(issue, 1), two: turn(workCancelled), exclusive: true},
		"an issue and the option disabled": {given: 0, one: post(issue, 1), two: disable, exclusive: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPlant(t)
			f.bought(t, day(11, 1), f.warehouse, 4, 100)
			job := f.repair(t, "ЗН-1", []fields{f.line(4, "price", "400")}, []fields{})
			order := fields{}
			if name == "an issue and a receipt" || name == "an issue and the order again" {
				order = job.supply(t, func(_ fields, lines []fields) { lines[0]["reserve"] = 2 })
			}
			if tt.given > 0 {
				job.move(t, issue, job.part("goods", 0, tt.given))
			}
			before := f.all(t) + f.inWork(t)
			left, right := tt.one(t, job, order), tt.two(t, job, order)
			one, two := <-left, <-right
			for _, a := range []answer{one, two} {
				require.Contains(t, []int{200, 201, 204, 409, 422}, a.status, a.body)
			}
			require.True(t, one.status < 300 || two.status < 300, "%v %v", one.body, two.body)
			if tt.exclusive {
				require.False(t, one.status < 300 && two.status < 300, "%v %v", one.body, two.body)
			}
			if name == "an issue and a receipt" && two.status < 300 {
				before += pieces(1)
			}
			require.Equal(t, before, f.all(t)+f.inWork(t), "goods are either in stock or in the workshop")
			require.LessOrEqual(t, f.inWork(t), pieces(4))
			for key, s := range f.stored(t, f.organization) {
				require.GreaterOrEqual(t, s.Awaited, pieces(0), key)
				require.LessOrEqual(t, s.Awaited+f.inWork(t), pieces(4), "the need is not doubled")
				require.LessOrEqual(t, s.Reserved, s.Awaited, "a reserve nobody awaits")
			}
		})
	}
}

func (f *workshop) inWork(t *testing.T) types.Quantity {
	t.Helper()
	balances, err := work_in_progress.Register.Balances(f.ctx, accumulation.Filter{"item_id": f.oil})
	require.NoError(t, err)
	total := pieces(0)
	for _, b := range balances {
		total += b.Quantity
	}
	return total
}

// The storekeeper gives the goods and takes them back; whoever may not see a
// work order learns nothing of it from the documents of the workshop.
func TestWorkshopRights(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(11, 1), f.warehouse, 5, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "400")}, []fields{f.line(1, "workCode", 11)})
	keeper, path := f.roleUser(t, content.RoleStorekeeper), documentPath(workshop_issue.Definition)
	basis := "/based-on/work_order/" + job.current["id"].(string)
	callDocument(t, f.router, keeper, http.MethodGet, path+basis, nil, 200)
	issue := callDocument(t, f.router, keeper, http.MethodPost, path, withPosting(job.moving(workshop_issue.Definition, job.part("goods", 0, 3))), 201)
	callDocument(t, f.router, keeper, http.MethodGet, documentPath(workshop_return.Definition)+basis, nil, 200)
	callDocument(t, f.router, keeper, http.MethodPost, documentPath(workshop_return.Definition), withPosting(job.moving(workshop_return.Definition, job.part("goods", 0, 1))), 201)
	callDocument(t, f.router, f.roleUser(t, content.RoleCashier), http.MethodPost, path, job.moving(workshop_issue.Definition, job.part("goods", 0, 1)), 403)
	callDocument(t, f.router, keeper, http.MethodPut, job.url()+"/repost", job.body, 403)

	report := "/reports/" + content.WorkInProgressReport
	for role, want := range map[string]int{registry.RoleManager: 200, registry.RoleAccountant: 200, content.RoleStorekeeper: 200, content.RoleCashier: 403} {
		callReport(t, f.router, f.roleUser(t, role), http.MethodPost, report, fields{}, want)
	}
	rows := reportItems(t, callReport(t, f.router, keeper, http.MethodPost, report, fields{
		"select": []string{"work_order_id.number", "quantity_receipt", "quantity_expense", "quantity_closing"}, "filters": fields{"from_date": "2026-11-01", "to_date": "2026-11-30"}}, 200))
	require.Equal(t, []map[string]any{{"work_order_id__number": "ЗН-1", "quantity_receipt": "3", "quantity_expense": "1", "quantity_closing": "2"}}, rows)

	hiding := func(key, field string) context.Context {
		return withSecurityProfile(keeper, nil, map[string]*security.FieldPolicy{key + ":read": {AllowedFields: []string{"*", "-" + field}}})
	}
	callDocument(t, f.router, hiding(work_in_progress.Register.Key(), "quantity"), http.MethodGet, documentPath(workshop_return.Definition)+basis, nil, 403)
	callDocument(t, f.router, hiding("work_order", "customer_id"), http.MethodGet, path+basis, nil, 403)
	elsewhere := withSecurityProfile(keeper, map[string][]string{"organization": {f.addOrganization(t, "ORG-B").String()}}, nil)
	stranger := job.moving(workshop_issue.Definition, job.part("goods", 0, 1))
	callDocument(t, f.router, elsewhere, http.MethodPost, path, stranger, 400)
	callDocument(t, f.router, elsewhere, http.MethodGet, pathOf(workshop_issue.Definition, issue), nil, 403)

	router := f.printRouter(t)
	page := func(ctx context.Context) string {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, pathOf(workshop_issue.Definition, issue)+"/print", nil))
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	for _, want := range []string{"Накладная на выдачу в цех", "ЗН-1", "Масло", "Отпустил", "Получил"} {
		require.Contains(t, page(keeper), want)
	}
	require.NotContains(t, page(hiding(workshop_issue.Definition.Key, "work_order_id")), "ЗН-1")
}

// The server completes what the user leaves out and refuses what cannot be.
func TestWorkshopDocuments(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(11, 1), f.warehouse, 9, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(2, "price", "400")}, []fields{{"itemId": f.pads, "quantity": 1, "workCode": 11}, f.line(1, "workCode", 12)})
	path := documentPath(workshop_issue.Definition)
	saved := f.call(t, http.MethodPost, path, job.moving(workshop_issue.Definition, fields{"itemId": f.pads, "quantity": 1}), 201)
	require.Equal(t, job.line("materials", 0)["code"], goodsOf(saved)[0]["workOrderLine"])
	require.Equal(t, f.organization.String(), saved["organizationId"])
	listed := f.call(t, http.MethodGet, path, nil, 200)["items"].([]any)[0].(fields)
	require.Equal(t, job.current["number"], listed["workOrder"].(fields)["name"], "the list names the work order")
	job.has(t, 0, 0)
	other := f.repair(t, "ЗН-2", []fields{f.line(2, "price", "400")}, []fields{})
	for name, change := range map[string]func(fields){
		"an ambiguous line":    func(b fields) { b["goods"] = []fields{f.line(1)} },
		"an unknown item":      func(b fields) { b["goods"] = []fields{{"itemId": id.New(), "quantity": 1}} },
		"nothing":              func(b fields) { b["goods"] = []fields{} },
		"no quantity":          func(b fields) { b["goods"] = []fields{job.part("goods", 0, 0)} },
		"another item":         func(b fields) { b["goods"].([]fields)[0]["itemId"] = f.pads },
		"no work order":        func(b fields) { delete(b, "workOrderId") },
		"a strange work order": func(b fields) { b["workOrderId"] = id.New() },
		"another organization": func(b fields) { b["organizationId"] = f.addOrganization(t, "ORG-B") },
	} {
		t.Run(name, func(t *testing.T) {
			body := job.moving(workshop_issue.Definition, job.part("goods", 0, 1))
			change(body)
			f.call(t, http.MethodPost, path, withPosting(body), 400)
		})
	}
	unknown := job.part("goods", 0, 1)
	unknown["workOrderLine"] = 999
	job.notMoved(t, workshops.CodeOverIssued, workshop_issue.Definition, unknown)

	moved := job.moving(workshop_issue.Definition, other.part("goods", 0, 1))
	moved["workOrderId"], moved["version"] = other.current["id"], saved["version"]
	f.call(t, http.MethodPut, pathOf(workshop_issue.Definition, saved), moved, 400)

	draft := f.repair(t, "ЗН-3", []fields{f.line(1, "price", "400")}, []fields{})
	draft.turn(t, workCancelled)
	draft.notMoved(t, workshops.CodeNotInWork, workshop_issue.Definition, draft.part("goods", 0, 1))
	require.Equal(t, 2.0, goodsOf(f.draftOf(t, workshop_issue.Definition, work_order.Definition, job.current))[0]["quantity"])
	f.refused(t, http.MethodGet, documentPath(workshop_return.Definition)+"/based-on/work_order/"+job.current["id"].(string), nil, 422, workshops.CodeOverReturned)

	// An issue in the middle is moved to another warehouse: it takes the goods
	// there and leaves them here.
	f.bought(t, day(11, 1), f.other, 2, 100)
	issue := job.move(t, workshop_issue.Definition, job.part("goods", 0, 2))
	body := job.moving(workshop_issue.Definition, job.part("goods", 0, 2))
	body["warehouseId"], body["version"], body["organizationId"] = f.other, issue["version"], f.organization
	f.call(t, http.MethodPut, pathOf(workshop_issue.Definition, issue)+"/repost", body, 200)
	f.holds(t, f.warehouse, 9)
	f.holds(t, f.other, 0)
	job.has(t, 2, 0)
	f.call(t, http.MethodPost, pathOf(workshop_issue.Definition, issue)+"/deletion-mark", fields{"marked": true}, 200)
	job.has(t, 0, 0)
	f.holds(t, f.other, 2)
}
