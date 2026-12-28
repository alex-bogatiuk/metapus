//go:build integration

package content_test

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_surplus"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// warehouses is a company with two warehouses whose documents are written
// through the API. The bins are off until a test enables them.
type warehouses struct{ *binFixture }

type fields = map[string]any

func newWarehouses(t *testing.T) *warehouses {
	t.Helper()
	f := &warehouses{newBins(t)}
	f.exec(t, `UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, f.currency)
	return f
}

// draft is a document of the moment with the header and the lines given.
func (f *warehouses) draft(at time.Time, header fields, lines ...binLine) fields {
	body := fields{"number": id.Compact(id.New())[16:], "date": at.Format(time.RFC3339), "organizationId": f.organization}
	maps.Copy(body, header)
	if lines != nil {
		body["goods"] = lines
	}
	return body
}

func withPosting(body fields) fields {
	body = maps.Clone(body)
	body["postImmediately"] = true
	return body
}

// write creates and posts a document.
func (f *warehouses) write(t *testing.T, def entity.Definition, at time.Time, header fields, lines ...binLine) fields {
	t.Helper()
	return f.call(t, http.MethodPost, documentPath(def), withPosting(f.draft(at, header, lines...)), http.StatusCreated)
}

func (f *warehouses) refuse(t *testing.T, code string, def entity.Definition, at time.Time, header fields, lines ...binLine) string {
	t.Helper()
	return f.refused(t, http.MethodPost, documentPath(def), withPosting(f.draft(at, header, lines...)), http.StatusUnprocessableEntity, code)
}

// rewrite saves a stored document with other fields and posts it again.
func (f *warehouses) rewrite(t *testing.T, def entity.Definition, stored fields, body fields) fields {
	t.Helper()
	body = maps.Clone(body)
	body["version"] = stored["version"]
	return f.call(t, http.MethodPut, pathOf(def, stored)+"/repost", body, http.StatusOK)
}

func pathOf(def entity.Definition, stored fields) string {
	return documentPath(def) + "/" + stored["id"].(string)
}

func at(warehouse id.ID) fields { return fields{"warehouseId": warehouse} }

func route(from, to id.ID) fields { return fields{"fromWarehouseId": from, "toWarehouseId": to} }

func (f *warehouses) bought(t *testing.T, at time.Time, warehouse id.ID, quantity int, price int) {
	t.Helper()
	f.write(t, goods_receipt.Definition, at, fields{"supplierId": f.supplier, "warehouseId": warehouse, "currencyId": f.currency},
		f.line(quantity, "price", fmt.Sprint(price), "amount", fmt.Sprint(quantity*price)))
}

func (f *warehouses) sold(t *testing.T, at time.Time, warehouse id.ID, quantity int) {
	t.Helper()
	f.write(t, goods_issue.Definition, at, fields{"customerId": f.supplier, "warehouseId": warehouse, "currencyId": f.currency}, f.line(quantity, "price", "20000"))
}

// holds is how much free oil the warehouse has.
func (f *warehouses) holds(t *testing.T, warehouse id.ID, want int64) {
	t.Helper()
	balances, err := stock.Register.Balances(f.ctx, accumulation.Filter{"warehouse_id": warehouse, "item_id": f.oil, "customer_order_id": stock.Free()})
	require.NoError(t, err)
	got := pieces(0)
	for _, b := range balances {
		got += b.Quantity
	}
	require.Equal(t, pieces(want), got)
}

// costs is the cost of the oil at a warehouse at a moment.
func (f *warehouses) costs(t *testing.T, warehouse id.ID, at time.Time, quantity int64, cost types.MinorUnits) {
	t.Helper()
	balances, err := inventory_cost.Register.BalancesAt(f.ctx, at, accumulation.Filter{"warehouse_id": warehouse, "item_id": f.oil})
	require.NoError(t, err)
	var gotQuantity types.Quantity
	var gotCost types.MinorUnits
	for _, b := range balances {
		if !b.InWorkshop() {
			gotQuantity, gotCost = gotQuantity+b.Quantity, gotCost+b.Amount
		}
	}
	require.Equal(t, pieces(quantity), gotQuantity)
	require.Equal(t, cost, gotCost)
}

// operationCost is what the oil the warehouse sent away or wrote off in a month cost.
func (f *warehouses) operationCost(t *testing.T, month time.Month, kind stock_operations.Kind, warehouse id.ID) types.MinorUnits {
	t.Helper()
	rows, err := stock_operations.Register.Turnovers(f.ctx, monthStart(month), monthStart(month+1), accumulation.Filter{"kind": kind, "warehouse_id": warehouse, "item_id": f.oil})
	require.NoError(t, err)
	var cost types.MinorUnits
	for _, row := range rows {
		cost += row.Cost
	}
	return cost
}

func monthStart(month time.Month) time.Time { return time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC) }

func (f *warehouses) closeMonth(t *testing.T, month time.Month) (stored, body fields) {
	t.Helper()
	body = f.draft(day(month, 28), nil)
	return f.call(t, http.MethodPost, documentPath(month_closing.Definition), withPosting(body), http.StatusCreated), body
}

// A transfer takes the goods from one warehouse and brings them to the other;
// posted again it replaces what it did, unposted it takes it back.
func TestStockTransfer(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 1), f.warehouse, 10, 100)
	body := f.draft(day(11, 2), route(f.warehouse, f.other), f.line(4))
	stored := f.call(t, http.MethodPost, documentPath(stock_transfer.Definition), withPosting(body), 201)
	require.Equal(t, f.currency.String(), stored["currencyId"], "the accounting currency")
	f.holds(t, f.warehouse, 6)
	f.holds(t, f.other, 4)

	body["goods"] = []binLine{f.line(7)}
	stored = f.rewrite(t, stock_transfer.Definition, stored, body)
	f.holds(t, f.warehouse, 3)
	f.holds(t, f.other, 7)
	f.sold(t, day(11, 3), f.other, 2)
	f.refused(t, http.MethodPost, pathOf(stock_transfer.Definition, stored)+"/unpost", nil, 422, accumulation.CodeInsufficientBalance)
	f.sold(t, day(11, 3), f.warehouse, 1)

	f.bought(t, day(11, 1), f.other, 2, 100)
	f.call(t, http.MethodPost, pathOf(stock_transfer.Definition, stored)+"/unpost", nil, 200)
	f.holds(t, f.warehouse, 9)
	f.holds(t, f.other, 0)

	f.call(t, http.MethodPost, documentPath(stock_transfer.Definition), f.draft(day(11, 2), route(f.other, f.other), f.line(1)), 400)
	f.call(t, http.MethodPost, documentPath(stock_transfer.Definition), f.draft(day(11, 2), route(f.other, f.warehouse), f.line(0)), 400)
	f.call(t, http.MethodPost, documentPath(stock_transfer.Definition), withPosting(f.draft(day(11, 2), route(f.other, f.warehouse), []binLine{}...)), 400)
}

// What is promised to a customer is neither moved nor written off.
func TestReservedStockStays(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 1), f.warehouse, 10, 100)
	order := f.order(customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(4), Reserve: pieces(4), Price: 1, Amount: 4})
	require.NoError(t, f.post(order))
	f.refuse(t, accumulation.CodeInsufficientBalance, stock_transfer.Definition, day(11, 26), route(f.warehouse, f.other), f.line(7))
	f.refuse(t, accumulation.CodeInsufficientBalance, stock_write_off.Definition, day(11, 26), at(f.warehouse), f.line(7))
	f.write(t, stock_transfer.Definition, day(11, 26), route(f.warehouse, f.other), f.line(5))
	written := f.write(t, stock_write_off.Definition, day(11, 26), at(f.warehouse), f.line(1))
	f.holds(t, f.warehouse, 0)
	require.Equal(t, pieces(4), f.reserved(t, f.oil, order.ID))
	f.call(t, http.MethodPost, pathOf(stock_write_off.Definition, written)+"/unpost", nil, 200)
	f.holds(t, f.warehouse, 1)
}

// Transfers that meet each other neither lock each other out nor take the
// last piece twice.
func TestTransfersRace(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 1), f.warehouse, 20, 100)
	f.write(t, stock_transfer.Definition, day(11, 2), route(f.warehouse, f.other), f.line(10))
	transfer := func(from, to id.ID, quantity int) <-chan answer {
		return f.start(t, http.MethodPost, documentPath(stock_transfer.Definition), withPosting(f.draft(day(11, 3), route(from, to), f.line(quantity))))
	}
	var meeting []<-chan answer
	for range 8 {
		meeting = append(meeting, transfer(f.warehouse, f.other, 1), transfer(f.other, f.warehouse, 1))
	}
	for _, done := range meeting {
		got := <-done
		require.Equal(t, 201, got.status, got.body)
	}
	f.holds(t, f.warehouse, 10)
	f.holds(t, f.other, 10)

	one, two := transfer(f.warehouse, f.other, 10), transfer(f.warehouse, f.other, 10)
	first, second := <-one, <-two
	require.ElementsMatch(t, []int{201, 422}, []int{first.status, second.status}, "%v %v", first.body, second.body)
	f.holds(t, f.warehouse, 0)
	f.holds(t, f.other, 20)
}

// A transfer takes the average cost of the warehouse it leaves along, a
// write-off takes its part away, and warehouses that send goods to each other
// share the cost to the last kopeck.
func TestMonthClosingCostsWarehouseDocuments(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(10, 5), f.warehouse, 10, 10000)
	f.write(t, stock_transfer.Definition, day(10, 10), route(f.warehouse, f.other), f.line(4))
	f.write(t, stock_write_off.Definition, day(10, 12), at(f.warehouse), f.line(1))
	f.sold(t, day(10, 15), f.other, 2)
	f.closeMonth(t, 10)
	require.Equal(t, types.MinorUnits(40000), f.operationCost(t, 10, stock_operations.Transfer, f.warehouse))
	require.Equal(t, types.MinorUnits(10000), f.operationCost(t, 10, stock_operations.WriteOff, f.warehouse))
	f.costs(t, f.warehouse, monthStart(11), 5, 50000)
	f.costs(t, f.other, monthStart(11), 2, 20000)

	// a = (50 000 + 5b) / 10 and b = (180 000 + 2a) / 12.
	f.bought(t, day(11, 5), f.other, 8, 20000)
	f.write(t, stock_transfer.Definition, day(11, 10), route(f.warehouse, f.other), f.line(2))
	f.write(t, stock_transfer.Definition, day(11, 11), route(f.other, f.warehouse), f.line(5))
	f.closeMonth(t, 11)
	require.Equal(t, types.MinorUnits(27273), f.operationCost(t, 11, stock_operations.Transfer, f.warehouse))
	require.Equal(t, types.MinorUnits(86364), f.operationCost(t, 11, stock_operations.Transfer, f.other))
	f.costs(t, f.warehouse, monthStart(12), 8, 109091)
	f.costs(t, f.other, monthStart(12), 7, 120909)

	report := f.call(t, http.MethodPost, "/reports/"+content.StockOperationsReport, fields{"filters": fields{"from_date": "2026-11-01", "to_date": "2026-11-30"}}, 200)
	require.Len(t, report["items"], 2)
	for _, row := range report["items"].([]any) {
		require.Equal(t, "Перемещение", row.(fields)["kind__name"], "%v", row)
	}
}

// Each of the documents changed in a closed month opens it again, and the
// month closed again takes the change into account.
func TestWarehouseDocumentsMoveTheCostSequence(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(9, 1), f.warehouse, 10, 10000)
	september, septemberBody := f.closeMonth(t, 9)
	october, octoberBody := f.closeMonth(t, 10)
	for _, tt := range []struct {
		def    entity.Definition
		header fields
		line   binLine
		here   int64
		cost   types.MinorUnits
	}{
		{stock_transfer.Definition, route(f.warehouse, f.other), f.line(4), 6, 60000},
		{stock_write_off.Definition, at(f.warehouse), f.line(1), 5, 50000},
		{stock_surplus.Definition, at(f.warehouse), f.line(5, "price", "20000"), 10, 133334}, // 200 000 for 15, a third of them gone
	} {
		f.write(t, tt.def, day(9, 20), tt.header, tt.line)
		body := maps.Clone(octoberBody)
		body["version"] = october["version"]
		f.refused(t, http.MethodPut, pathOf(month_closing.Definition, october)+"/repost", body, 422, posting.CodeSequenceNotRestored)
		september = f.rewrite(t, month_closing.Definition, september, septemberBody)
		october = f.rewrite(t, month_closing.Definition, october, octoberBody)
		f.costs(t, f.warehouse, monthStart(10), tt.here, tt.cost)
	}
}

// A month in which the goods only moved between warehouses is closed once,
// though it leaves the cost of the organization's stock as it was.
func TestMonthOfTransfersIsClosedOnce(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(10, 5), f.warehouse, 10, 10000)
	f.closeMonth(t, 10)
	f.write(t, stock_transfer.Definition, day(11, 10), route(f.warehouse, f.other), f.line(4))
	november, body := f.closeMonth(t, 11)
	f.refuse(t, month_closing.CodeAlreadyClosed, month_closing.Definition, day(11, 30), nil)
	f.rewrite(t, month_closing.Definition, november, body)
	f.costs(t, f.other, monthStart(12), 4, 40000)
}

// Goods found come in at their price: the one entered, or else what such goods
// cost at the warehouse, in the organization, or when they were last bought.
func TestSurplusPrice(t *testing.T) {
	f := newWarehouses(t)
	price := func(doc fields, line int) any { return doc["goods"].([]any)[line].(fields)["price"] }
	unknown := f.call(t, http.MethodPost, documentPath(stock_surplus.Definition), f.draft(day(10, 2), at(f.warehouse), f.line(2)), 201)
	require.Equal(t, "0", price(unknown, 0), "goods never bought have no price")
	out := f.call(t, http.MethodPost, documentPath(stock_surplus.Definition), withPosting(f.draft(day(10, 2), at(f.warehouse), f.line(2))), 400)
	require.Contains(t, out["message"], "Строка 1")

	f.bought(t, day(10, 5), f.warehouse, 10, 10000)
	require.Equal(t, "10000", price(f.write(t, stock_surplus.Definition, day(10, 6), at(f.other), f.line(1)), 0), "what they were bought for")
	f.closeMonth(t, 10)
	f.bought(t, day(11, 2), f.other, 1, 40000)
	f.closeMonth(t, 11)

	body := f.draft(day(12, 5), at(f.other), f.line(2), f.line(1, "price", "7000"), binLine{"itemId": f.oil, "quantity": 3, "amount": "100"})
	stored := f.call(t, http.MethodPost, documentPath(stock_surplus.Definition), withPosting(body), 201)
	require.Equal(t, "25000", price(stored, 0), "10 000 and 40 000 for two at this warehouse")
	require.Equal(t, "7000", price(stored, 1))
	require.Equal(t, "57100", stored["totalAmount"])
	f.holds(t, f.other, 8)
	elsewhere := f.draft(day(12, 5), at(f.warehouse), f.line(1))
	require.Equal(t, "10000", price(f.call(t, http.MethodPost, documentPath(stock_surplus.Definition), elsewhere, 201), 0))
	f.closeMonth(t, 12)
	f.costs(t, f.other, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), 8, 107100)

	delete(body, "organizationId")
	body["version"] = stored["version"]
	f.call(t, http.MethodPut, pathOf(stock_surplus.Definition, stored)+"/repost", body, 400)
}

func countLine(item id.ID, more ...any) binLine {
	line := binLine{"itemId": item}
	for i := 0; i < len(more); i += 2 {
		line[more[i].(string)] = more[i+1]
	}
	return line
}

// A count compares what was found with the books of its moment. It is not
// posted while a line is not counted, or when a document entered since has
// changed what the books said.
func TestStockCountBook(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 5), f.warehouse, 10, 10000)
	f.sold(t, day(11, 20), f.warehouse, 3)
	first := func(doc fields) fields { return doc["goods"].([]any)[0].(fields) }
	body := f.draft(day(11, 10), at(f.warehouse), countLine(f.oil), countLine(f.pads, "actual", 3))
	stored := f.call(t, http.MethodPost, documentPath(stock_count.Definition), body, 201)
	require.Equal(t, 10.0, first(stored)["book"], "the sale is later")
	require.NotContains(t, first(stored), "difference", "nobody has counted it")
	require.Equal(t, 3.0, stored["goods"].([]any)[1].(fields)["difference"], "the books have none")
	repost := func(want int) fields {
		t.Helper()
		body["version"] = stored["version"]
		return f.call(t, http.MethodPut, pathOf(stock_count.Definition, stored)+"/repost", body, want)
	}
	require.Contains(t, repost(400)["message"], "Строка 1: укажите фактическое количество")
	body["goods"] = []binLine{countLine(f.oil, "actual", 0)}
	stored = repost(200)
	require.Equal(t, -10.0, first(stored)["difference"], "zero is counted")
	f.holds(t, f.warehouse, 7)

	body["goods"] = []binLine{countLine(f.oil, "actual", 8)}
	stored = repost(200)
	f.call(t, http.MethodPost, pathOf(stock_count.Definition, stored)+"/unpost", nil, 200)
	f.sold(t, day(11, 7), f.warehouse, 1)
	f.refused(t, http.MethodPost, pathOf(stock_count.Definition, stored)+"/post", nil, 422, stock_count.CodeBookChanged)
	stored = f.call(t, http.MethodGet, pathOf(stock_count.Definition, stored), nil, 200)
	stored = repost(200)
	require.Equal(t, 9.0, first(stored)["book"])
	require.Equal(t, -1.0, first(stored)["difference"])

	body["goods"] = []binLine{countLine(f.oil, "actual", 1), countLine(f.oil, "actual", 2)}
	require.Contains(t, repost(400)["message"], "Строка 2 повторяет строку 1")
	body["goods"] = []binLine{countLine(f.oil, "actual", -1)}
	repost(400)
	delete(body, "organizationId")
	repost(400)
}

// What a count found missing or besides the books is entered from it once.
func TestDocumentsOfAStockCount(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 5), f.warehouse, 10, 10000)
	count := f.draft(day(11, 10), at(f.warehouse), countLine(f.oil, "actual", 7), countLine(f.pads, "actual", 2))
	stored := f.call(t, http.MethodPost, documentPath(stock_count.Definition), count, 201)
	from := func(def entity.Definition, want int) fields {
		t.Helper()
		return f.call(t, http.MethodGet, documentPath(def)+"/based-on/"+stock_count.Definition.Key+"/"+stored["id"].(string), nil, want)
	}
	require.Contains(t, from(stock_write_off.Definition, 400)["message"], "Сначала проведите инвентаризацию")
	stored = f.rewrite(t, stock_count.Definition, stored, count)

	lines := func(doc fields) []any { return doc["goods"].([]any) }
	shortage := from(stock_write_off.Definition, 200)
	require.Len(t, lines(shortage), 1)
	require.Equal(t, 3.0, lines(shortage)[0].(fields)["quantity"])
	require.Equal(t, f.oil.String(), lines(shortage)[0].(fields)["itemId"])
	found := from(stock_surplus.Definition, 200)
	require.Len(t, lines(found), 1)
	require.Equal(t, f.pads.String(), lines(found)[0].(fields)["itemId"])

	basis := fields{"warehouseId": f.warehouse, "basis": shortage["basis"]}
	part := f.write(t, stock_write_off.Definition, day(11, 10), basis, f.line(2))
	require.Equal(t, 1.0, lines(from(stock_write_off.Definition, 200))[0].(fields)["quantity"], "two are written off already")
	f.call(t, http.MethodPost, documentPath(stock_write_off.Definition), f.draft(day(11, 10), basis, f.line(1)), 201)
	require.Contains(t, from(stock_write_off.Definition, 400)["message"], "нечего списывать", "a draft counts too")

	f.call(t, http.MethodPost, pathOf(stock_write_off.Definition, part)+"/unpost", nil, 200)
	f.exec(t, `UPDATE doc_stock_write_offs SET deletion_mark = TRUE WHERE id = $1`, part["id"])
	require.Equal(t, 2.0, lines(from(stock_write_off.Definition, 200))[0].(fields)["quantity"], "a document marked for deletion does not")
}

// Two people open a write-off of the same shortage before either saves it, so
// both forms hold all of it. The second one is refused, one after the other or
// at once, and so is a surplus.
func TestStockCountIsTakenOnce(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 5), f.warehouse, 100, 100)
	from := func(count fields, warehouse id.ID) fields {
		return fields{"warehouseId": warehouse, "basis": fields{"refType": stock_count.Definition.Name, "refId": count["id"]}}
	}
	counted := func(on int, actual int) fields {
		return f.write(t, stock_count.Definition, day(11, on), at(f.warehouse), countLine(f.oil, "actual", actual))
	}
	for i, side := range []struct {
		def    entity.Definition
		actual int
		text   string
	}{
		{stock_write_off.Definition, 97, "больше, чем осталось от недостачи"},
		{stock_surplus.Definition, 103, "больше, чем осталось от излишков"},
	} {
		count := counted(10, side.actual)
		header, line := from(count, f.warehouse), f.line(3, "price", "100")
		if i == 0 {
			delete(line, "price")
		}
		smaller := func(quantity int) binLine {
			other := maps.Clone(line)
			other["quantity"] = quantity
			return other
		}
		second := f.call(t, http.MethodPost, documentPath(side.def), f.draft(day(11, 10), header, line), 201)
		first := f.write(t, side.def, day(11, 10), header, line)
		message := f.refused(t, http.MethodPost, pathOf(side.def, second)+"/post", nil, 422, stock_count.CodeTaken)
		require.Contains(t, message, side.text)
		require.Contains(t, message, "осталось 0")

		// The document itself is not in its own way, and what it gives back is free.
		first = f.rewrite(t, side.def, first, f.draft(day(11, 10), header, line))
		f.rewrite(t, side.def, first, f.draft(day(11, 10), header, smaller(2)))
		require.Contains(t, f.refuse(t, stock_count.CodeTaken, side.def, day(11, 10), header, smaller(2)), "осталось 1")
		f.refuse(t, stock_count.CodeTaken, side.def, day(11, 10), header, smaller(1), smaller(1))
		f.write(t, side.def, day(11, 10), header, smaller(1))

		// Without a basis one may take as much as there is.
		f.write(t, side.def, day(11, 10), at(f.warehouse), line)
		require.Contains(t, f.refuse(t, stock_count.CodeTaken, side.def, day(11, 10), from(count, f.other), line), "такими же")
		draft := f.call(t, http.MethodPost, documentPath(stock_count.Definition), f.draft(day(11, 9), at(f.warehouse), countLine(f.oil, "actual", side.actual)), 201)
		require.Contains(t, f.refuse(t, stock_count.CodeTaken, side.def, day(11, 10), from(draft, f.warehouse), line), "не проведена")
	}
}

// Of two write-offs of one shortage posted at once only one passes.
func TestStockCountTakingRaces(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 5), f.warehouse, 100, 100)
	for range 5 {
		count := f.write(t, stock_count.Definition, day(11, 9), at(f.warehouse), countLine(f.oil, "actual", 97))
		header := fields{"warehouseId": f.warehouse, "basis": fields{"refType": stock_count.Definition.Name, "refId": count["id"]}}
		var posting []<-chan answer
		for range 4 {
			posting = append(posting, f.start(t, http.MethodPost, documentPath(stock_write_off.Definition), withPosting(f.draft(day(11, 10), header, f.line(3)))))
		}
		var statuses []int
		for _, done := range posting {
			got := <-done
			statuses = append(statuses, got.status)
			if got.status != 201 {
				require.Equal(t, stock_count.CodeTaken, got.body["code"], got.body)
			}
		}
		require.ElementsMatch(t, []int{201, 422, 422, 422}, statuses)
	}
	f.holds(t, f.warehouse, 85)

	// A posting waits for a change of the count and sees what it leaves.
	count := f.write(t, stock_count.Definition, day(11, 9), at(f.warehouse), countLine(f.oil, "actual", 97))
	change, err := f.db.Pool.Begin(f.ctx)
	require.NoError(t, err)
	defer func() { _ = change.Rollback(f.ctx) }()
	_, err = change.Exec(f.ctx, `UPDATE doc_stock_counts SET posted = FALSE WHERE id = $1`, count["id"])
	require.NoError(t, err)
	header := fields{"warehouseId": f.warehouse, "basis": fields{"refType": stock_count.Definition.Name, "refId": count["id"]}}
	posting := f.start(t, http.MethodPost, documentPath(stock_write_off.Definition), withPosting(f.draft(day(11, 10), header, f.line(3))))
	f.waiting(t)
	require.NoError(t, change.Commit(f.ctx))
	got := <-posting
	require.Equal(t, 422, got.status, got.body)
	require.Equal(t, stock_count.CodeTaken, got.body["code"])
}

// A count by bins is taken bin by bin. Once the bins are disabled the documents
// cannot name them, and the whole warehouse is what they take from.
func TestStockCountIsTakenByBins(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 3), f.warehouse, 5, 100)
	whole := f.write(t, stock_count.Definition, day(11, 4), at(f.warehouse), countLine(f.oil, "actual", 0))
	f.enable(t)
	f.write(t, goods_receipt.Definition, day(11, 5), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency},
		f.line(10, "price", "100", "amount", "1000", "binId", f.a), f.line(10, "price", "100", "amount", "1000", "binId", f.b))
	// A count made before the bins were enabled is taken from any of them.
	f.write(t, bin_transfer.Definition, day(11, 5), at(f.warehouse), f.line(5, "toBinId", f.a))
	early := fields{"warehouseId": f.warehouse, "basis": fields{"refType": stock_count.Definition.Name, "refId": whole["id"]}}
	require.Contains(t, f.refuse(t, stock_count.CodeTaken, stock_write_off.Definition, day(11, 6), early, f.line(6, "binId", f.a)), "осталось 5")
	f.write(t, stock_write_off.Definition, day(11, 6), early, f.line(5, "binId", f.a))
	count := f.write(t, stock_count.Definition, day(11, 10), at(f.warehouse), countLine(f.oil, "binId", f.a, "actual", 7), countLine(f.oil, "binId", f.b, "actual", 9))
	header := fields{"warehouseId": f.warehouse, "basis": fields{"refType": stock_count.Definition.Name, "refId": count["id"]}}
	message := f.refuse(t, stock_count.CodeTaken, stock_write_off.Definition, day(11, 10), header, f.line(1, "binId", f.a), f.line(2, "binId", f.b))
	require.Contains(t, message, "А-02")
	require.NotContains(t, message, "А-01")
	require.Contains(t, message, "осталось 1")
	message = f.refuse(t, stock_count.CodeTaken, stock_write_off.Definition, day(11, 10), header, f.line(3, "binId", f.a), f.line(1, "binId", f.b), f.line(1))
	require.Equal(t, 1, strings.Count(message, "номенклатура"), message)
	f.write(t, stock_write_off.Definition, day(11, 10), header, f.line(2, "binId", f.a))
	f.refuse(t, stock_count.CodeTaken, stock_write_off.Definition, day(11, 10), header, f.line(2, "binId", f.a))
	f.write(t, stock_write_off.Definition, day(11, 10), header, f.line(1, "binId", f.a), f.line(1, "binId", f.b))

	// The goods leave the bins, so they can be disabled.
	second := f.write(t, stock_count.Definition, day(11, 11), at(f.warehouse), countLine(f.oil, "binId", f.a, "actual", 5), countLine(f.oil, "binId", f.b, "actual", 8))
	f.write(t, bin_transfer.Definition, day(11, 12), at(f.warehouse), f.line(7, "fromBinId", f.a), f.line(9, "fromBinId", f.b))
	f.turn(t, false)
	header["basis"] = fields{"refType": stock_count.Definition.Name, "refId": second["id"]}
	require.Contains(t, f.refuse(t, stock_count.CodeTaken, stock_write_off.Definition, day(11, 12), header, f.line(4)), "осталось 3")
	f.write(t, stock_write_off.Definition, day(11, 12), header, f.line(3))
	require.Contains(t, f.refuse(t, stock_count.CodeTaken, stock_write_off.Definition, day(11, 12), header, f.line(1)), "осталось 0")
}

// With the bins on, over them the quantities add up to the stock after every
// document, and each side of a transfer names a bin of its own warehouse.
func TestBinsOfWarehouseDocuments(t *testing.T) {
	f := newWarehouses(t)
	f.call(t, http.MethodPost, documentPath(stock_transfer.Definition), f.draft(day(11, 2), route(f.warehouse, f.other), f.line(1, "fromBinId", f.a)), 403)
	f.bought(t, day(11, 1), f.warehouse, 10, 100)
	f.enable(t)
	f.write(t, bin_transfer.Definition, day(11, 2), at(f.warehouse), f.line(8, "toBinId", f.a))
	f.binsMatchStock(t, "bins filled")

	foreign := func(def entity.Definition, header fields, line binLine) {
		t.Helper()
		out := f.call(t, http.MethodPost, documentPath(def), f.draft(day(11, 3), header, line), 400)
		require.Contains(t, out["message"], "относится к другому складу")
	}
	foreign(stock_transfer.Definition, route(f.warehouse, f.other), f.line(1, "fromBinId", f.foreign))
	foreign(stock_transfer.Definition, route(f.warehouse, f.other), f.line(1, "fromBinId", f.a, "toBinId", f.b))
	foreign(stock_write_off.Definition, at(f.warehouse), f.line(1, "binId", f.foreign))
	foreign(stock_surplus.Definition, at(f.warehouse), f.line(1, "price", "1", "binId", f.foreign))
	foreign(stock_count.Definition, at(f.warehouse), countLine(f.oil, "binId", f.foreign, "actual", 1))
	f.refuse(t, bins.CodeShortage, stock_transfer.Definition, day(11, 3), route(f.warehouse, f.other), f.line(9, "fromBinId", f.a))

	body := f.draft(day(11, 3), route(f.warehouse, f.other), f.line(3, "fromBinId", f.a, "toBinId", f.foreign), f.line(1))
	stored := f.call(t, http.MethodPost, documentPath(stock_transfer.Definition), withPosting(body), 201)
	f.binsMatchStock(t, "transfer")
	f.lies(t, f.a, 5)
	f.write(t, stock_write_off.Definition, day(11, 4), at(f.warehouse), f.line(2, "binId", f.a))
	f.binsMatchStock(t, "write-off")
	f.lies(t, f.a, 3)
	f.write(t, stock_surplus.Definition, day(11, 4), at(f.warehouse), f.line(1, "price", "100", "binId", f.b))
	f.binsMatchStock(t, "surplus")
	f.lies(t, f.b, 1)
	f.call(t, http.MethodPost, pathOf(stock_transfer.Definition, stored)+"/unpost", nil, 200)
	f.binsMatchStock(t, "unpost")
	f.lies(t, f.a, 6)

	// A count by bins says where the goods are missing.
	count := f.write(t, stock_count.Definition, day(11, 5), at(f.warehouse), countLine(f.oil, "binId", f.a, "actual", 5), countLine(f.oil, "binId", f.b, "actual", 2))
	require.Equal(t, true, count["byBins"])
	shortage := f.call(t, http.MethodGet, documentPath(stock_write_off.Definition)+"/based-on/stock_count/"+count["id"].(string), nil, 200)
	require.Len(t, shortage["goods"], 1)
	require.Equal(t, f.a.String(), shortage["goods"].([]any)[0].(fields)["binId"])
}

// The form asks the server for the goods the books have at the document's
// moment, and gets only what the user may see.
func TestFillStockCount(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 5), f.warehouse, 10, 100)
	f.write(t, goods_receipt.Definition, day(11, 6), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency},
		binLine{"itemId": f.pads, "quantity": 2, "price": "100"})
	f.sold(t, day(11, 20), f.warehouse, 10)
	path := documentPath(stock_count.Definition) + "/fill/goods"
	document := func(at time.Time) fields {
		return fields{"document": fields{"date": at.Format(time.RFC3339), "warehouseId": f.warehouse}}
	}
	fill := func(at time.Time) []any {
		t.Helper()
		return f.call(t, http.MethodPost, path, document(at), 200)["goods"].([]any)
	}
	lines := fill(day(11, 10))
	require.Len(t, lines, 2)
	brakes, oil := lines[0].(fields), lines[1].(fields)
	require.Equal(t, []any{f.pads.String(), 2.0, f.oil.String(), 10.0}, []any{brakes["itemId"], brakes["book"], oil["itemId"], oil["book"]}, "by name")
	require.NotContains(t, oil, "actual")
	require.NotContains(t, oil, "difference")
	require.NotContains(t, oil, "binId")
	require.Len(t, fill(day(11, 25)), 1, "the oil is sold")
	require.Empty(t, fill(day(11, 1)))
	require.Contains(t, f.call(t, http.MethodPost, path, fields{"document": fields{"date": "2026-11-10T10:00:00Z"}}, 400)["message"], "Выберите склад")

	f.bought(t, day(11, 22), f.warehouse, 7, 100)
	f.enable(t)
	f.write(t, bin_transfer.Definition, day(11, 7), at(f.warehouse), f.line(4, "toBinId", f.b), f.line(3, "toBinId", f.a))
	var places []any
	for _, line := range fill(day(11, 10)) {
		if line := line.(fields); line["itemId"] == f.oil.String() {
			places = append(places, line["binId"], line["book"])
		}
	}
	require.Equal(t, []any{nil, 3.0, f.a.String(), 3.0, f.b.String(), 4.0}, places, "outside the bins, then bin by bin")

	storekeeper := f.roleUser(t, content.RoleStorekeeper)
	callDocument(t, f.router, storekeeper, http.MethodPost, path, document(day(11, 10)), 200)
	without := func(drop ...string) appctx.UserContext {
		var kept []string
		for _, p := range appctx.GetUser(storekeeper).Permissions {
			keep := true
			for _, d := range drop {
				keep = keep && p != d
			}
			if keep {
				kept = append(kept, p)
			}
		}
		return appctx.UserContext{UserID: id.New().String(), Permissions: kept}
	}
	for _, right := range []string{"register:stock:read", "register:bin_stock:read"} {
		callDocument(t, f.router, f.db.Context(without(right)), http.MethodPost, path, document(day(11, 10)), 403)
	}
	permission := stock_count.Definition.Permission()
	callDocument(t, f.router, f.db.Context(without(permission+":create", permission+":update")), http.MethodPost, path, document(day(11, 10)), 403)
	outside := withSecurityProfile(storekeeper, map[string][]string{"organization": {id.New().String()}}, nil)
	callDocument(t, f.router, outside, http.MethodPost, path, document(day(11, 10)), 403)
}

// The storekeeper moves and counts the goods and prepares write-offs, but does
// not post them; the accountant does.
func TestWarehouseRoles(t *testing.T) {
	f := newWarehouses(t)
	f.bought(t, day(11, 1), f.warehouse, 50, 100)
	bodies := map[string]fields{
		stock_transfer.Definition.Key:  f.draft(day(11, 2), route(f.warehouse, f.other), f.line(1)),
		stock_count.Definition.Key:     f.draft(day(11, 2), at(f.warehouse), countLine(f.oil, "actual", 1)),
		stock_write_off.Definition.Key: f.draft(day(11, 2), at(f.warehouse), f.line(1)),
		stock_surplus.Definition.Key:   f.draft(day(11, 2), at(f.warehouse), f.line(1, "price", "100")),
	}
	const posts, writes, reads, nothing = "posts", "writes", "reads", "nothing"
	for role, may := range map[string][4]string{
		content.RoleStorekeeper: {posts, posts, writes, writes},
		registry.RoleManager:    {posts, reads, reads, reads},
		registry.RoleAccountant: {posts, posts, posts, posts},
		content.RoleCashier:     {nothing, nothing, nothing, nothing},
	} {
		t.Run(role, func(t *testing.T) {
			user := f.roleUser(t, role)
			for i, def := range []entity.Definition{stock_transfer.Definition, stock_count.Definition, stock_write_off.Definition, stock_surplus.Definition} {
				status := func(allowed bool, ok int) int {
					if allowed {
						return ok
					}
					return 403
				}
				body := maps.Clone(bodies[def.Key])
				body["number"] = role + def.Key
				callDocument(t, f.router, user, http.MethodGet, documentPath(def), nil, status(may[i] != nothing, 200))
				path := documentPath(def) + "/" + id.New().String()
				if may[i] == posts || may[i] == writes {
					created := callDocument(t, f.router, user, http.MethodPost, documentPath(def), body, 201)
					path = pathOf(def, created)
				} else {
					callDocument(t, f.router, user, http.MethodPost, documentPath(def), body, 403)
				}
				callDocument(t, f.router, user, http.MethodPost, path+"/post", nil, status(may[i] == posts, 200))
			}
			callDocument(t, f.router, user, http.MethodPost, "/reports/"+content.StockOperationsReport, fields{},
				map[bool]int{true: 200, false: 403}[role == registry.RoleManager || role == registry.RoleAccountant])
		})
	}
}

// The warehouse documents print the goods with their bins, what is not counted
// is left to be written in, and what the user may not see is hidden.
func TestWarehousePrintForms(t *testing.T) {
	f := newWarehouses(t)
	router := f.printRouter(t)
	f.bought(t, day(11, 1), f.warehouse, 10, 100)
	f.enable(t)
	f.write(t, bin_transfer.Definition, day(11, 1), at(f.warehouse), f.line(8, "toBinId", f.a))
	transfer := f.write(t, stock_transfer.Definition, day(11, 2), route(f.warehouse, f.other), binLine{"itemId": f.oil, "quantity": 1.5, "fromBinId": f.a})
	broken := at(f.warehouse)
	broken["description"] = "Разбита канистра"
	writeOff := f.write(t, stock_write_off.Definition, day(11, 2), broken, f.line(1))
	count := f.call(t, http.MethodPost, documentPath(stock_count.Definition), f.draft(day(11, 3), at(f.warehouse), countLine(f.oil, "binId", f.a), countLine(f.pads, "actual", 4)), 201)

	page := func(user *http.Request) string {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, user)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	get := func(def entity.Definition, doc fields) *http.Request {
		return httptest.NewRequestWithContext(f.ctx, http.MethodGet, pathOf(def, doc)+"/print", nil)
	}
	contains := func(page string, want ...string) {
		t.Helper()
		for _, w := range want {
			require.Contains(t, page, w)
		}
		require.NotContains(t, page, "скрыто")
	}
	sheet := page(get(stock_transfer.Definition, transfer))
	contains(sheet, "Накладная на перемещение", "от 02.11.2026", "Основной склад", "Зал", "<td>Масло 5W-30</td>", "Из ячейки", "<td>А-01</td>", `<td class="number">1,5</td>`, "Отпустил", "Получил")
	require.NotContains(t, sheet, "В ячейку", "no line names one")
	contains(page(get(stock_write_off.Definition, writeOff)), "Акт списания товаров", "Разбита канистра", "<td>Масло 5W-30</td>", `<td class="number">1</td>`, "Утвердил")
	contains(page(get(stock_count.Definition, count)), "Инвентаризационная опись", "По учёту", "Факт", "Отклонение", "<td>А-01</td>", "Колодки", `<td class="number">4</td>`)

	user := f.roleUser(t, content.RoleStorekeeper)
	restricted := withSecurityProfile(user, nil, map[string]*security.FieldPolicy{stock_count.Definition.Key + ":read": {
		AllowedFields: []string{"*", "-warehouse_id"}, TableParts: map[string][]string{"goods": {"*", "-book", "-difference"}},
	}})
	hidden := page(httptest.NewRequestWithContext(restricted, http.MethodGet, pathOf(stock_count.Definition, count)+"/print", nil))
	require.NotContains(t, hidden, "Основной склад")
	require.Equal(t, 5, strings.Count(hidden, "скрыто"), "the warehouse and two quantities of two lines")
}
