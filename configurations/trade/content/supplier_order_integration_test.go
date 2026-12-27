//go:build integration

package content_test

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// seesAll is demand.Access of the server itself.
type seesAll struct{}

func (seesAll) MayRead(context.Context, id.ID) bool { return true }

func (seesAll) Orders(_ context.Context, orders []id.ID) ([]id.ID, error) { return orders, nil }

func (seesAll) Items(_ context.Context, items []id.ID) (map[id.ID]string, error) {
	names := make(map[id.ID]string, len(items))
	for _, item := range items {
		names[item] = item.String()
	}
	return names, nil
}

var _ demand.Access = seesAll{}

func fillPurchase(ctx context.Context, order *customer_order.CustomerOrder, receipt *goods_receipt.GoodsReceipt) error {
	return goods_receipt.ForCustomerOrder(demand_repo.Reader{}, seesAll{})(ctx, order, receipt)
}

// purchasing is a company that orders goods from two suppliers, some of them
// for the orders of its customers.
type purchasing struct {
	*warehouses
	second id.ID
}

func newPurchasing(t *testing.T) *purchasing {
	t.Helper()
	f := &purchasing{warehouses: newWarehouses(t)}
	f.second = f.addCounterparty(t, "SUP-2")
	return f
}

func (f *purchasing) from(supplier id.ID) fields {
	return fields{"supplierId": supplier, "warehouseId": f.warehouse, "currencyId": f.currency}
}

func (f *purchasing) sale() fields {
	return fields{"customerId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency, "stateId": order_state.Working}
}

// wanted is a posted customer order.
func (f *purchasing) wanted(t *testing.T, lines ...binLine) fields {
	t.Helper()
	return f.write(t, customer_order.Definition, day(11, 2), f.sale(), lines...)
}

// ordered is a posted order to the first supplier.
func (f *purchasing) ordered(t *testing.T, lines ...binLine) fields {
	t.Helper()
	return f.write(t, supplier_order.Definition, day(11, 3), f.from(f.supplier), lines...)
}

func (f *purchasing) arrived(t *testing.T, lines ...binLine) fields {
	t.Helper()
	return f.write(t, goods_receipt.Definition, day(11, 5), f.from(f.supplier), lines...)
}

// editable is the body that writes a stored document back; change edits it.
func editable(stored fields, change func(body fields, lines []fields)) fields {
	body := fields{}
	for _, key := range []string{"number", "date", "organizationId", "supplierId", "customerId", "warehouseId", "currencyId", "contractId", "vatMode", "stateId", "status", "expectedDate", "basis", "workOrderId"} {
		if value, ok := stored[key]; ok {
			body[key] = value
		}
	}
	if _, own := stored["stateId"]; own {
		delete(body, "status") // follows the state
	}
	var lines []fields
	for _, line := range goodsOf(stored) {
		in := fields{}
		for _, key := range []string{"lineId", "itemId", "quantity", "reserve", "price", "amount", "vatRateId", "customerOrderId", "refused", "supplierOrderId", "supplierOrderLine", "binId", "workOrderLine"} {
			if value, ok := line[key]; ok {
				in[key] = value
			}
		}
		lines = append(lines, in)
	}
	if change != nil {
		change(body, lines)
	}
	if body["goods"] == nil {
		body["goods"] = lines
	}
	return body
}

// edit writes the document as it is stored now with the change and posts it.
func (f *purchasing) edit(t *testing.T, def entity.Definition, stored fields, change func(body fields, lines []fields)) fields {
	t.Helper()
	current := f.call(t, http.MethodGet, pathOf(def, stored), nil, 200)
	return f.rewrite(t, def, current, editable(current, change))
}

func (f *purchasing) editRefused(t *testing.T, code string, def entity.Definition, stored fields, change func(body fields, lines []fields)) string {
	t.Helper()
	current := f.call(t, http.MethodGet, pathOf(def, stored), nil, 200)
	body := editable(current, change)
	body["version"] = current["version"]
	return f.refused(t, http.MethodPut, pathOf(def, stored)+"/repost", body, 422, code)
}

func goodsOf(doc fields) []fields {
	raw := doc["goods"].([]any)
	lines := make([]fields, len(raw))
	for i, line := range raw {
		lines[i] = line.(fields)
	}
	return lines
}

func with(key string, value any) func(fields, []fields) {
	return func(body fields, _ []fields) { body[key] = value }
}

func withLine(at int, key string, value any) func(fields, []fields) {
	return func(_ fields, lines []fields) { lines[at][key] = value }
}

func idOf(doc fields) id.ID { return id.MustParse(doc["id"].(string)) }

// byOrder is a line of a receipt that brings what the supplier order's line
// awaits.
func (f *purchasing) byOrder(quantity int, order fields, more ...any) binLine {
	return f.line(quantity, append([]any{"supplierOrderId", order["id"]}, more...)...)
}

// travels is how much of the oil of the supplier order is on the way.
func (f *purchasing) travels(t *testing.T, order fields, want int64) {
	t.Helper()
	balances, err := supplier_orders.Register.Balances(f.ctx, accumulation.Filter{"supplier_order_id": idOf(order)})
	require.NoError(t, err)
	got := pieces(0)
	for _, b := range balances {
		got += b.Quantity
	}
	require.Equal(t, pieces(want), got)
}

func (f *purchasing) holdsFor(t *testing.T, order fields, want int64) {
	t.Helper()
	require.Equal(t, pieces(want), f.reserved(t, f.oil, idOf(order)))
}

// draftOf is a document of def based on the source.
func (f *purchasing) draftOf(t *testing.T, def, source entity.Definition, doc fields) fields {
	t.Helper()
	return f.call(t, http.MethodGet, documentPath(def)+"/based-on/"+source.Key+"/"+doc["id"].(string), nil, 200)
}

func (f *purchasing) nothingFor(t *testing.T, def, source entity.Definition, doc fields) {
	t.Helper()
	f.call(t, http.MethodGet, documentPath(def)+"/based-on/"+source.Key+"/"+doc["id"].(string), nil, 400)
}

func (f *purchasing) fill(t *testing.T, def entity.Definition, header fields, want int) fields {
	t.Helper()
	return f.call(t, http.MethodPost, documentPath(def)+"/fill/goods", filling(header), want)
}

// filling is the header a fill is asked with.
func filling(header fields) fields {
	header = maps.Clone(header)
	header["date"] = "2026-11-04T10:00:00Z"
	return fields{"document": header}
}

// A posted order is on the way; posted again it replaces what it awaited,
// unposted it awaits nothing.
func TestSupplierOrder(t *testing.T) {
	f := newPurchasing(t)
	header := f.from(f.supplier)
	header["expectedDate"] = "2026-11-10"
	prepared := f.call(t, http.MethodPost, documentPath(supplier_order.Definition), f.draft(day(11, 3), header, f.line(10, "price", "100", "amount", "1000")), 201)
	f.travels(t, prepared, 0)
	require.Equal(t, "in_progress", prepared["status"])
	require.Equal(t, "2026-11-10", prepared["expectedDate"])
	require.Equal(t, "1000", prepared["totalAmount"])
	code := goodsOf(prepared)[0]["code"]
	require.NotZero(t, code)

	f.call(t, http.MethodPost, pathOf(supplier_order.Definition, prepared)+"/post", nil, 200)
	f.travels(t, prepared, 10)
	edited := f.edit(t, supplier_order.Definition, prepared, withLine(0, "refused", 3))
	f.travels(t, prepared, 7)
	require.Equal(t, code, goodsOf(edited)[0]["code"], "the line keeps its code")
	require.Equal(t, "1000", edited["totalAmount"], "a refusal does not change what was ordered")
	f.edit(t, supplier_order.Definition, prepared, withLine(0, "refused", 10))
	f.travels(t, prepared, 0)
	f.edit(t, supplier_order.Definition, prepared, withLine(0, "refused", 0))
	f.call(t, http.MethodPost, pathOf(supplier_order.Definition, prepared)+"/unpost", nil, 200)
	f.travels(t, prepared, 0)

	for name, lines := range map[string][]binLine{
		"nothing ordered":    {},
		"no quantity":        {f.line(0)},
		"refused too much":   {f.line(2, "refused", 3)},
		"refused below zero": {f.line(2, "refused", -1)},
	} {
		t.Run(name, func(t *testing.T) {
			f.call(t, http.MethodPost, documentPath(supplier_order.Definition), withPosting(f.draft(day(11, 3), f.from(f.supplier), lines...)), 400)
		})
	}
}

// Goods arrive in parts, never more than ordered, and a receipt taken back
// awaits them again.
func TestSupplierOrderArrivesInParts(t *testing.T) {
	f := newPurchasing(t)
	order := f.ordered(t, f.line(10, "price", "333", "amount", "3333"))
	draft := f.draftOf(t, goods_receipt.Definition, supplier_order.Definition, order)
	require.Equal(t, f.supplier.String(), draft["supplierId"])
	line := goodsOf(draft)[0]
	require.Equal(t, []any{10.0, "333", "3333", order["id"], goodsOf(order)[0]["code"]},
		[]any{line["quantity"], line["price"], line["amount"], line["supplierOrderId"], line["supplierOrderLine"]})

	first := f.arrived(t, f.byOrder(4, order, "price", "350"))
	f.travels(t, order, 6)
	f.holds(t, f.warehouse, 4)
	require.EqualValues(t, 6, goodsOf(f.draftOf(t, goods_receipt.Definition, supplier_order.Definition, order))[0]["quantity"])

	code := goodsOf(order)[0]["code"]
	f.refuse(t, accumulation.CodeInsufficientBalance, goods_receipt.Definition, day(11, 6), f.from(f.supplier), f.byOrder(7, order, "supplierOrderLine", code))
	f.editRefused(t, accumulation.CodeInsufficientBalance, supplier_order.Definition, order, withLine(0, "quantity", 3))
	f.editRefused(t, accumulation.CodeInsufficientBalance, supplier_order.Definition, order, withLine(0, "itemId", f.pads))
	f.editRefused(t, accumulation.CodeInsufficientBalance, supplier_order.Definition, order, with("supplierId", f.second))
	f.refused(t, http.MethodPost, pathOf(supplier_order.Definition, order)+"/unpost", nil, 422, accumulation.CodeInsufficientBalance)
	f.edit(t, supplier_order.Definition, order, withLine(0, "refused", 1))
	f.travels(t, order, 5)

	f.edit(t, goods_receipt.Definition, first, withLine(0, "quantity", 9))
	f.travels(t, order, 0)
	f.nothingFor(t, goods_receipt.Definition, supplier_order.Definition, order)
	f.call(t, http.MethodPost, pathOf(goods_receipt.Definition, first)+"/unpost", nil, 200)
	f.travels(t, order, 9)
	f.holds(t, f.warehouse, 0)
}

// One receipt brings the goods of several orders of its supplier.
func TestReceiptOfSeveralSupplierOrders(t *testing.T) {
	f := newPurchasing(t)
	one := f.ordered(t, f.line(3, "price", "100", "amount", "300"))
	two := f.ordered(t, f.line(5, "price", "120", "amount", "600"), binLine{"itemId": f.pads, "quantity": 2, "price": "50"})
	foreign := f.write(t, supplier_order.Definition, day(11, 3), f.from(f.second), f.line(7))
	elsewhere := f.from(f.supplier)
	elsewhere["warehouseId"] = f.other
	other := f.write(t, supplier_order.Definition, day(11, 3), elsewhere, f.line(8))

	lines := f.fill(t, goods_receipt.Definition, f.from(f.supplier), 200)["goods"].([]any)
	require.Len(t, lines, 3)
	var receipt []binLine
	for _, raw := range lines {
		line := raw.(fields)
		receipt = append(receipt, binLine{"itemId": line["itemId"], "quantity": line["quantity"], "price": line["price"], "amount": line["amount"],
			"supplierOrderId": line["supplierOrderId"], "supplierOrderLine": line["supplierOrderLine"]})
	}
	stored := f.arrived(t, receipt...)
	require.Equal(t, "1000", stored["totalAmount"])
	f.travels(t, one, 0)
	f.travels(t, two, 0)
	f.travels(t, other, 8)
	f.fill(t, goods_receipt.Definition, f.from(f.supplier), 400)
	noSupplier := f.from(f.supplier)
	delete(noSupplier, "supplierId")
	f.fill(t, goods_receipt.Definition, noSupplier, 400)

	for name, order := range map[string]fields{"another supplier": foreign, "another warehouse": other} {
		t.Run(name, func(t *testing.T) {
			f.refuse(t, goods_receipt.CodeOtherOrder, goods_receipt.Definition, day(11, 6), f.from(f.supplier), f.byOrder(1, order))
		})
	}
	mine := f.ordered(t, f.line(1))
	header := f.from(f.supplier)
	header["organizationId"] = f.addOrganization(t, "ORG-B")
	f.refuse(t, goods_receipt.CodeOtherOrder, goods_receipt.Definition, day(11, 6), header, f.byOrder(1, mine, "supplierOrderLine", goodsOf(mine)[0]["code"]))
}

// A receipt's line that names only the order takes a line of it: that of its
// customer order first, then the first that awaits as much.
func TestReceiptPicksSupplierOrderLines(t *testing.T) {
	f := newPurchasing(t)
	customer := f.wanted(t, f.line(4))
	order := f.ordered(t, f.line(2), f.line(5), f.line(4, "customerOrderId", customer["id"]))
	codes := []any{}
	for _, line := range goodsOf(order) {
		codes = append(codes, line["code"])
	}
	picked := func(receipt fields, at int) any { return goodsOf(receipt)[at]["supplierOrderLine"] }

	reserved := f.arrived(t, f.byOrder(1, order, "customerOrderId", customer["id"]), f.byOrder(4, order))
	require.Equal(t, codes[2], picked(reserved, 0))
	require.Equal(t, codes[1], picked(reserved, 1), "the first line awaits only 2")
	require.Equal(t, customer["id"], goodsOf(reserved)[0]["placedOrderId"])
	require.NotContains(t, goodsOf(reserved)[1], "placedOrderId")

	// Written again, the receipt keeps its lines.
	again := f.edit(t, goods_receipt.Definition, reserved, nil)
	require.Equal(t, []any{codes[2], codes[1]}, []any{picked(again, 0), picked(again, 1)})

	// 2, 1 and 3 are left: no line awaits 4, though together they do.
	out := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), withPosting(f.draft(day(11, 6), f.from(f.supplier), f.byOrder(4, order))), 400)
	require.Contains(t, out["message"], "Строка 1: ни одна строка заказа поставщику не ждёт столько")
	out = f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), withPosting(f.draft(day(11, 6), f.from(f.supplier), binLine{"itemId": f.pads, "quantity": 1, "supplierOrderId": order["id"]})), 400)
	require.Contains(t, out["message"], "Строка 1")

	// The surplus arrives by a line without the order.
	f.arrived(t, f.byOrder(2, order), f.line(3))
	f.travels(t, order, 4)
	// The line bought for the customer is reserved without being asked to.
	last := f.arrived(t, f.byOrder(3, order))
	require.Equal(t, customer["id"], goodsOf(last)[0]["customerOrderId"])
	f.holdsFor(t, customer, 4)
}

// A closed order awaits nothing, and no receipt makes it await again.
func TestClosedSupplierOrder(t *testing.T) {
	for _, status := range []supplier_order.Status{supplier_order.Completed, supplier_order.Cancelled} {
		t.Run(string(status), func(t *testing.T) {
			f := newPurchasing(t)
			order := f.ordered(t, f.line(10, "refused", 1))
			receipt := f.arrived(t, f.byOrder(4, order))
			closed := f.edit(t, supplier_order.Definition, order, with("status", status))
			require.EqualValues(t, 5, goodsOf(closed)[0]["cancelled"])
			f.travels(t, order, 0)

			f.refused(t, http.MethodPost, pathOf(goods_receipt.Definition, receipt)+"/unpost", nil, 422, supplier_order.CodeClosed)
			f.editRefused(t, supplier_order.CodeClosed, goods_receipt.Definition, receipt, withLine(0, "quantity", 3))
			f.edit(t, goods_receipt.Definition, receipt, nil)
			f.nothingFor(t, goods_receipt.Definition, supplier_order.Definition, order)
			f.refuse(t, accumulation.CodeInsufficientBalance, goods_receipt.Definition, day(11, 6), f.from(f.supplier), f.byOrder(1, order, "supplierOrderLine", goodsOf(order)[0]["code"]))
			f.travels(t, order, 0)

			reopened := f.edit(t, supplier_order.Definition, order, with("status", supplier_order.InProgress))
			require.EqualValues(t, 0, goodsOf(reopened)[0]["cancelled"])
			f.travels(t, order, 5)
			f.call(t, http.MethodPost, pathOf(goods_receipt.Definition, receipt)+"/unpost", nil, 200)
			f.travels(t, order, 9)
		})
	}
}

// What a customer order lacks is ordered once: one by one and for all the
// orders of the warehouse together.
func TestDemandIsPlacedOnce(t *testing.T) {
	f := newPurchasing(t)
	f.bought(t, day(11, 1), f.warehouse, 2, 100)
	first := f.wanted(t, f.line(6, "reserve", 2), binLine{"itemId": f.pads, "quantity": 1})
	second := f.write(t, customer_order.Definition, day(11, 3), f.sale(), f.line(3))
	away := f.sale()
	away["warehouseId"] = f.other
	f.write(t, customer_order.Definition, day(11, 1), away, f.line(9))

	type need struct {
		order, item any
		quantity    float64
	}
	needs := func(doc fields) []need {
		var got []need
		for _, line := range goodsOf(doc) {
			got = append(got, need{line["customerOrderId"], line["itemId"], line["quantity"].(float64)})
		}
		return got
	}
	oil, pads := f.oil.String(), f.pads.String()
	require.Equal(t, []need{{first["id"], oil, 4}, {first["id"], pads, 1}}, needs(f.draftOf(t, supplier_order.Definition, customer_order.Definition, first)))
	require.Equal(t, []need{{first["id"], pads, 1}, {first["id"], oil, 4}, {second["id"], oil, 3}}, needs(f.fill(t, supplier_order.Definition, f.from(f.supplier), 200)))

	placed := f.ordered(t, f.line(3, "customerOrderId", first["id"]))
	require.Equal(t, []need{{first["id"], oil, 1}, {first["id"], pads, 1}}, needs(f.draftOf(t, supplier_order.Definition, customer_order.Definition, first)))
	require.Equal(t, []need{{first["id"], oil, 1}, {first["id"], pads, 1}}, needs(f.draftOf(t, goods_receipt.Definition, customer_order.Definition, first)), "a purchase without an order buys the same")

	f.ordered(t, f.line(1, "customerOrderId", first["id"]), f.line(3, "customerOrderId", second["id"]), binLine{"itemId": f.pads, "quantity": 1, "customerOrderId": first["id"]})
	f.nothingFor(t, supplier_order.Definition, customer_order.Definition, first)
	f.fill(t, supplier_order.Definition, f.from(f.supplier), 400)

	// Arrived, the goods are reserved: nothing is lacking still.
	f.arrived(t, f.byOrder(3, placed))
	f.fill(t, supplier_order.Definition, f.from(f.supplier), 400)
	noWarehouse := f.from(f.supplier)
	delete(noWarehouse, "warehouseId")
	f.fill(t, supplier_order.Definition, noWarehouse, 400)
}

// Two people cannot buy the same for an order, whichever document they use;
// what supplies no more than before is not refused.
func TestDemandIsNotPlacedTwice(t *testing.T) {
	f := newPurchasing(t)
	customer := f.wanted(t, f.line(5))
	under := func(quantity int) binLine { return f.line(quantity, "customerOrderId", customer["id"]) }
	placed := f.ordered(t, under(4))

	message := f.refuse(t, demand.CodeSupplied, supplier_order.Definition, day(11, 4), f.from(f.second), under(2))
	require.Contains(t, message, "«Масло 5W-30 (IT-1)»: не хватает 1")
	require.Contains(t, message, customer["number"])
	f.refuse(t, demand.CodeSupplied, goods_receipt.Definition, day(11, 4), f.from(f.second), under(2))
	f.editRefused(t, demand.CodeSupplied, supplier_order.Definition, placed, withLine(0, "quantity", 6))
	f.editRefused(t, demand.CodeSupplied, supplier_order.Definition, placed, func(body fields, lines []fields) {
		body["goods"] = []any{lines[0], under(2)}
	})
	f.travels(t, placed, 4)
	f.write(t, goods_receipt.Definition, day(11, 4), f.from(f.second), under(1))
	f.holdsFor(t, customer, 1)

	// The customer takes less than was bought: the buyer's order is still
	// edited, only not enlarged.
	f.edit(t, customer_order.Definition, customer, withLine(0, "quantity", 2))
	f.edit(t, supplier_order.Definition, placed, withLine(0, "price", "70"))
	f.edit(t, supplier_order.Definition, placed, withLine(0, "refused", 1))
	f.editRefused(t, demand.CodeSupplied, supplier_order.Definition, placed, withLine(0, "refused", 0))
	f.travels(t, placed, 3)
	draft := goodsOf(f.draftOf(t, goods_receipt.Definition, supplier_order.Definition, placed))
	require.Len(t, draft, 2, "one is still needed, two arrive free")
	require.EqualValues(t, []any{1.0, customer["id"]}, []any{draft[0]["quantity"], draft[0]["customerOrderId"]})
	require.EqualValues(t, 2, draft[1]["quantity"])
	require.NotContains(t, draft[1], "customerOrderId")
}

// 4 are wanted: 2 are in the stock, 2 are ordered, 1 has arrived. The order
// holds 3, 1 is on the way, and no other customer takes what it holds.
func TestPlacedGoodsArriveReserved(t *testing.T) {
	f := newPurchasing(t)
	f.bought(t, day(11, 1), f.warehouse, 2, 100)
	customer := f.wanted(t, f.line(4, "reserve", 2))
	order := f.ordered(t, f.line(2, "customerOrderId", customer["id"]))
	receipt := f.arrived(t, f.byOrder(1, order, "customerOrderId", customer["id"]))
	f.holdsFor(t, customer, 3)
	f.travels(t, order, 1)
	f.holds(t, f.warehouse, 0)
	f.refuse(t, accumulation.CodeInsufficientBalance, goods_issue.Definition, day(11, 6), fields{"customerId": f.second, "warehouseId": f.warehouse, "currencyId": f.currency}, f.line(1))
	f.nothingFor(t, supplier_order.Definition, customer_order.Definition, customer)

	f.call(t, http.MethodPost, pathOf(goods_receipt.Definition, receipt)+"/unpost", nil, 200)
	f.holdsFor(t, customer, 2)
	f.travels(t, order, 2)
	f.call(t, http.MethodPost, pathOf(goods_receipt.Definition, receipt)+"/post", nil, 200)
	f.arrived(t, f.byOrder(1, order))
	f.holdsFor(t, customer, 4)

	issue := f.draftOf(t, goods_issue.Definition, customer_order.Definition, customer)
	require.EqualValues(t, []any{4.0, 4.0}, []any{goodsOf(issue)[0]["quantity"], goodsOf(issue)[0]["reserve"]})
}

// What the supplier refused is lacking again and is bought from another.
func TestRefusedGoodsArePlacedAgain(t *testing.T) {
	f := newPurchasing(t)
	customer := f.wanted(t, f.line(5))
	order := f.ordered(t, f.line(5, "customerOrderId", customer["id"]))
	f.arrived(t, f.byOrder(2, order))
	f.edit(t, supplier_order.Definition, order, withLine(0, "refused", 2))
	f.travels(t, order, 1)
	draft := f.draftOf(t, supplier_order.Definition, customer_order.Definition, customer)
	require.EqualValues(t, 2, goodsOf(draft)[0]["quantity"])
	again := f.write(t, supplier_order.Definition, day(11, 6), f.from(f.second), f.line(2, "customerOrderId", customer["id"]))

	// The first order is closed: the last piece is lacking as well.
	f.edit(t, supplier_order.Definition, order, with("status", supplier_order.Completed))
	require.EqualValues(t, 1, goodsOf(f.draftOf(t, supplier_order.Definition, customer_order.Definition, customer))[0]["quantity"])
	f.write(t, goods_receipt.Definition, day(11, 7), f.from(f.second), f.byOrder(2, again))
	f.holdsFor(t, customer, 4)
}

// The customer has cancelled what is already on the way: it arrives free.
func TestCancelledCustomerOrderGetsNoReserve(t *testing.T) {
	f := newPurchasing(t)
	customer := f.wanted(t, f.line(3))
	order := f.ordered(t, f.line(3, "customerOrderId", customer["id"]))
	f.edit(t, customer_order.Definition, customer, with("stateId", order_state.Rejected))
	f.travels(t, order, 3)

	draft := goodsOf(f.draftOf(t, goods_receipt.Definition, supplier_order.Definition, order))
	require.Len(t, draft, 1)
	require.NotContains(t, draft[0], "customerOrderId")
	f.refuse(t, customer_order.CodeClosed, goods_receipt.Definition, day(11, 5), f.from(f.supplier), f.byOrder(1, order, "customerOrderId", customer["id"]))
	f.refuse(t, customer_order.CodeClosed, supplier_order.Definition, day(11, 5), f.from(f.second), f.line(1, "customerOrderId", customer["id"]))
	receipt := f.arrived(t, f.byOrder(3, order))
	require.Equal(t, customer["id"], goodsOf(receipt)[0]["placedOrderId"])
	f.travels(t, order, 0)
	f.holds(t, f.warehouse, 3)
	f.holdsFor(t, customer, 0)
}

// Whatever meets, nothing is bought twice, received twice or left awaited by a
// closed order, and nobody waits in a circle.
func TestSupplierOrderRaces(t *testing.T) {
	f := newPurchasing(t)
	post := func(def entity.Definition, supplier id.ID, lines ...binLine) <-chan answer {
		return f.start(t, http.MethodPost, documentPath(def), withPosting(f.draft(day(11, 4), f.from(supplier), lines...)))
	}
	one := func(t *testing.T, code string, racing ...<-chan answer) {
		t.Helper()
		won := 0
		for _, done := range racing {
			if got := <-done; got.status == 201 {
				won++
			} else {
				require.Equal(t, code, got.body["code"], got.body)
			}
		}
		require.Equal(t, 1, won)
	}
	t.Run("placed twice", func(t *testing.T) {
		for range 3 {
			customer := f.wanted(t, f.line(5))
			line := f.line(5, "customerOrderId", customer["id"])
			one(t, demand.CodeSupplied, post(supplier_order.Definition, f.supplier, line), post(supplier_order.Definition, f.second, line), post(goods_receipt.Definition, f.second, line))
		}
	})
	t.Run("the second waits for the first", func(t *testing.T) {
		customer := f.wanted(t, f.line(5))
		line := f.line(5, "customerOrderId", customer["id"])
		var second <-chan answer
		require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error {
			if err := (demand_repo.Reader{}).Lock(ctx, []id.ID{idOf(customer)}); err != nil {
				return err
			}
			second = post(supplier_order.Definition, f.supplier, line)
			f.waiting(t)
			return nil
		}))
		require.Equal(t, 201, (<-second).status)
	})
	// A customer order being changed holds its row and goes on to the balances. A
	// document waiting for the row must hold none of them.
	t.Run("whoever waits for a customer order holds no balance", func(t *testing.T) {
		f.bought(t, day(11, 1), f.warehouse, 5, 100)
		for name, begin := range map[string]func(customer fields) <-chan answer{
			"purchase": func(customer fields) <-chan answer {
				return post(goods_receipt.Definition, f.supplier, f.line(1, "customerOrderId", customer["id"]))
			},
			"unposting": func(customer fields) <-chan answer {
				return f.start(t, http.MethodPost, pathOf(customer_order.Definition, customer)+"/unpost", nil)
			},
		} {
			customer := f.wanted(t, f.line(5, "reserve", 1))
			var waiting <-chan answer
			require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error {
				if err := (demand_repo.Reader{}).Lock(ctx, []id.ID{idOf(customer)}); err != nil {
					return err
				}
				waiting = begin(customer)
				f.waiting(t)
				select {
				case free := <-post(goods_receipt.Definition, f.supplier, f.line(1)):
					require.Equal(t, 201, free.status, free.body)
				case <-time.After(5 * time.Second):
					t.Errorf("%s holds the balances while it waits", name)
				}
				return nil
			}))
			got := <-waiting
			require.Less(t, got.status, 300, got.body)
		}
	})
	t.Run("meeting orders", func(t *testing.T) {
		a, b := f.wanted(t, f.line(8)), f.wanted(t, f.line(8))
		forA, forB := f.line(1, "customerOrderId", a["id"]), f.line(1, "customerOrderId", b["id"])
		var meeting []<-chan answer
		for range 4 {
			meeting = append(meeting, post(supplier_order.Definition, f.supplier, forA, forB), post(supplier_order.Definition, f.second, forB, forA))
		}
		for _, done := range meeting {
			got := <-done
			require.Equal(t, 201, got.status, got.body)
		}
		f.nothingFor(t, supplier_order.Definition, customer_order.Definition, a)
	})
	t.Run("received twice", func(t *testing.T) {
		order := f.ordered(t, f.line(5))
		line := f.byOrder(5, order, "supplierOrderLine", goodsOf(order)[0]["code"])
		one(t, accumulation.CodeInsufficientBalance, post(goods_receipt.Definition, f.supplier, line), post(goods_receipt.Definition, f.supplier, line))
		f.travels(t, order, 0)
	})
	t.Run("closed while goods arrive", func(t *testing.T) {
		for range 4 {
			order := f.ordered(t, f.line(5))
			body := editable(order, with("status", supplier_order.Completed))
			body["version"] = order["version"]
			arriving := post(goods_receipt.Definition, f.supplier, f.byOrder(2, order, "supplierOrderLine", goodsOf(order)[0]["code"]))
			closing := <-f.start(t, http.MethodPut, pathOf(supplier_order.Definition, order)+"/repost", body)
			arrived := <-arriving
			stored := f.call(t, http.MethodGet, pathOf(supplier_order.Definition, order), nil, 200)
			switch {
			case closing.status == 200 && arrived.status == 201:
				require.EqualValues(t, 3, goodsOf(stored)[0]["cancelled"])
				f.travels(t, order, 0)
			case closing.status == 200:
				require.Contains(t, []any{accumulation.CodeInsufficientBalance, supplier_order.CodeClosed, goods_receipt.CodeOtherOrder}, arrived.body["code"], arrived.body)
				f.travels(t, order, 0)
			default:
				require.Contains(t, []any{accumulation.CodeInsufficientBalance, supplier_order.CodeClosed}, closing.body["code"], closing.body)
				require.Equal(t, 201, arrived.status, arrived.body)
				f.travels(t, order, 3)
			}
		}
	})
	t.Run("the customer order shrinks", func(t *testing.T) {
		for range 3 {
			customer := f.wanted(t, f.line(5))
			body := editable(customer, withLine(0, "quantity", 1))
			body["version"] = customer["version"]
			placing := post(supplier_order.Definition, f.supplier, f.line(5, "customerOrderId", customer["id"]))
			shrunk := <-f.start(t, http.MethodPut, pathOf(customer_order.Definition, customer)+"/repost", body)
			require.Equal(t, 200, shrunk.status, shrunk.body)
			if got := <-placing; got.status != 201 {
				require.Equal(t, demand.CodeSupplied, got.body["code"], got.body)
			}
		}
	})
}

// With the bins the receipt puts what was ordered into them.
func TestSupplierOrderWithBins(t *testing.T) {
	f := newPurchasing(t)
	f.enable(t)
	customer := f.wanted(t, f.line(4))
	order := f.ordered(t, f.line(6, "customerOrderId", nil), f.line(4, "customerOrderId", customer["id"]))
	codes := goodsOf(order)
	receipt := f.arrived(t, f.byOrder(3, order, "binId", f.a), f.byOrder(3, order, "supplierOrderLine", codes[0]["code"]), f.byOrder(4, order, "supplierOrderLine", codes[1]["code"], "customerOrderId", customer["id"], "binId", f.b))
	f.binsMatchStock(t, "receipt")
	f.travels(t, order, 0)
	f.lies(t, f.a, 3)
	f.lies(t, f.b, 4)
	f.holdsFor(t, customer, 4)
	f.edit(t, goods_receipt.Definition, receipt, withLine(0, "quantity", 1))
	f.binsMatchStock(t, "repost")
	f.travels(t, order, 2)
	require.Equal(t, pieces(4), f.reserved(t, f.oil, stock.Free()))
}

// Ordering is the manager's; the storekeeper receives what was ordered, the
// cashier pays for it and needs no report of what is on the way.
func TestSupplierOrderRights(t *testing.T) {
	f := newPurchasing(t)
	customer := f.wanted(t, f.line(5))
	path := documentPath(supplier_order.Definition)
	body := func() fields {
		return withPosting(f.draft(day(11, 3), f.from(f.supplier), f.line(2, "customerOrderId", customer["id"])))
	}
	manager, storekeeper := f.roleUser(t, registry.RoleManager), f.roleUser(t, content.RoleStorekeeper)
	order := callDocument(t, f.router, manager, http.MethodPost, path, body(), 201)
	callDocument(t, f.router, manager, http.MethodPost, path+"/fill/goods", filling(f.from(f.supplier)), 200)
	closing := editable(order, with("status", supplier_order.Completed))
	closing["version"] = order["version"]
	closed := callDocument(t, f.router, manager, http.MethodPut, pathOf(supplier_order.Definition, order)+"/repost", closing, 200)
	closing["status"], closing["version"] = supplier_order.InProgress, closed["version"]
	callDocument(t, f.router, manager, http.MethodPut, pathOf(supplier_order.Definition, order)+"/repost", closing, 403)
	callDocument(t, f.router, f.ctx, http.MethodPut, pathOf(supplier_order.Definition, order)+"/repost", closing, 200)

	for role, reports := range map[string]int{content.RoleStorekeeper: 200, registry.RoleAccountant: 200, content.RoleCashier: 403} {
		user := f.roleUser(t, role)
		callDocument(t, f.router, user, http.MethodGet, pathOf(supplier_order.Definition, order), nil, 200)
		callDocument(t, f.router, user, http.MethodPost, path, body(), 403)
		callDocument(t, f.router, user, http.MethodPost, "/reports/"+content.SupplierOrdersReport, fields{}, reports)
	}
	basedOn := documentPath(goods_receipt.Definition) + "/based-on/supplier_order/" + order["id"].(string)
	require.EqualValues(t, 2, goodsOf(callDocument(t, f.router, storekeeper, http.MethodGet, basedOn, nil, 200))[0]["quantity"])
	require.Len(t, callDocument(t, f.router, storekeeper, http.MethodPost, documentPath(goods_receipt.Definition)+"/fill/goods", filling(f.from(f.supplier)), 200)["goods"], 1)

	// Without the right to the balances nothing is filled in, and a refusal
	// tells no quantity.
	limited := f.documentUser(supplier_order.Definition)
	var permissions []string
	for _, code := range appctx.GetUser(limited).Permissions {
		if code != "register:"+supplier_orders.Register.Key()+":read" {
			permissions = append(permissions, code)
		}
	}
	limited = f.reportReader(append(permissions, "document:customer_order:read", "document:supplier_order:post", "document:goods_receipt:read", "document:goods_receipt:create", "document:goods_receipt:post")...)
	callDocument(t, f.router, limited, http.MethodPost, path+"/fill/goods", filling(f.from(f.supplier)), 403)
	callDocument(t, f.router, limited, http.MethodGet, path+"/based-on/customer_order/"+customer["id"].(string), nil, 403)
	callDocument(t, f.router, limited, http.MethodGet, basedOn, nil, 403)
	callDocument(t, f.router, limited, http.MethodPost, documentPath(goods_receipt.Definition)+"/fill/goods", filling(f.from(f.supplier)), 403)
	out := callDocument(t, f.router, limited, http.MethodPost, path, withPosting(f.draft(day(11, 3), f.from(f.second), f.line(4, "customerOrderId", customer["id"]))), 422)
	require.Equal(t, demand.CodeSupplied, out["code"])
	require.NotContains(t, out["message"], "не хватает 3")
	require.NotContains(t, out["message"], "»: не хватает")
}

// The form names the supplier and not the customers the goods are bought for.
func TestSupplierOrderPrintForm(t *testing.T) {
	f := newPurchasing(t)
	router := f.printRouter(t)
	customer := f.wanted(t, f.line(5))
	header := f.from(f.second)
	header["expectedDate"] = "2026-11-10"
	order := f.write(t, supplier_order.Definition, day(11, 3), header, f.line(3, "price", "10000", "amount", "30000", "customerOrderId", customer["id"]))
	page := func(ctx context.Context) string {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, pathOf(supplier_order.Definition, order)+"/print", nil))
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	sheet := page(f.ctx)
	for _, want := range []string{"Заказ поставщику", order["number"].(string), "Поставщик", "SUP-2", "Ожидаемая дата", "10.11.2026", "Масло 5W-30", "300,00"} {
		require.Contains(t, sheet, want)
	}
	require.NotContains(t, sheet, "Покупатель")
	require.NotContains(t, sheet, customer["number"])

	hidden := page(withSecurityProfile(f.roleUser(t, content.RoleStorekeeper), nil, map[string]*security.FieldPolicy{supplier_order.Definition.Key + ":read": {
		AllowedFields: []string{"*", "-supplier_id"}, TableParts: map[string][]string{"goods": {"*", "-price", "-amount", "-total"}},
	}}))
	require.NotContains(t, hidden, "SUP-2")
	require.NotContains(t, hidden, "100,00")
	require.Regexp(t, `Поставщик(\s|<[^>]*>|:)*скрыто`, hidden)
}
