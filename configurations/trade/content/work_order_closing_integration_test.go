//go:build integration

package content_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

const (
	workInProgress = "01960000-0000-7000-8000-000000000102"
	workCompleted  = "01960000-0000-7000-8000-000000000103"
	workClosed     = "01960000-0000-7000-8000-000000000104"
)

func (f *binFixture) setWorkOrders(t *testing.T, on bool) {
	t.Helper()
	opt := <-f.start(t, http.MethodPut, "/options/work_orders", fields{"enabled": on})
	require.Equal(t, 200, opt.status, opt.body)
}

func (f *binFixture) service(t *testing.T) (id.ID, id.ID) {
	t.Helper()
	f.setWorkOrders(t, true)
	work, person := id.New(), id.New()
	f.exec(t, `UPDATE cat_currencies SET is_base=TRUE WHERE id=$1`, f.currency)
	f.exec(t, `INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'WO','Мойка','work','шт.')`, work)
	f.exec(t, `INSERT INTO cat_employees(id,code,name) VALUES ($1,'E','Иванов')`, person)
	return work, person
}

// Two identical operations use different quantities. One of the materials
// is also sold separately. Neither a reserve nor stock in another bin can be
// spent. Reopening and recalculating the month clear every layer of cost.
func TestWorkOrderDirectClosing(t *testing.T) {
	f := newBins(t)
	f.enable(t)
	work, person := f.service(t)
	f.posted(t, goods_receipt.Definition, f.line(3, "binId", f.a, "price", "80"), f.line(1, "binId", f.b, "price", "80"), fields{"itemId": f.pads, "quantity": 1, "price": "10", "binId": f.b})
	require.NoError(t, f.post(f.order(customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(1), Reserve: pieces(1), Price: 1, Amount: 1})))
	body := f.documentBody(work_order.Definition, "ЗН-025")
	body["goods"] = []fields{f.line(1, "price", "400", "binId", f.a)}
	body["works"] = []fields{{"itemId": work, "workCode": 11, "quantity": 1, "price": "1000"}, {"itemId": work, "workCode": 12, "quantity": 1, "price": "2000"}}
	body["performers"] = []fields{{"employeeId": person, "workCode": 11, "share": 100}, {"employeeId": person, "workCode": 12, "share": 100}}
	body["materials"] = []fields{f.line(1, "binId", f.a, "workCode", 11), f.line(2, "binId", f.a, "workCode", 12), {"itemId": f.pads, "binId": f.b, "workCode": 12, "quantity": 1}}
	body["organizationId"], body["postImmediately"], body["stateId"] = f.organization, true, workInProgress
	path := documentPath(work_order.Definition)
	manager := f.roleUser(t, registry.RoleManager)
	accountant := f.roleUser(t, registry.RoleAccountant)
	callDocument(t, f.router, accountant, http.MethodPost, path, body, 403)
	order := callDocument(t, f.router, manager, http.MethodPost, path, body, 201)
	key := id.MustParse(order["id"].(string))
	url := path + "/" + key.String()
	delete(body, "postImmediately")
	for i, line := range body["works"].([]fields) {
		line["lineId"] = order["works"].([]any)[i].(fields)["lineId"]
	}
	body["version"], body["stateId"] = order["version"], workCompleted
	order = callDocument(t, f.router, manager, http.MethodPut, url+"/repost", body, 200)
	require.Equal(t, "3400", order["totalAmount"])
	f.lies(t, f.a, 3)
	body["version"], body["stateId"] = order["version"], workClosed
	f.refused(t, http.MethodPut, url+"/repost", body, 422, accumulation.CodeInsufficientBalance)
	f.posted(t, goods_receipt.Definition, f.line(1, "binId", f.b, "price", "80"))
	f.refused(t, http.MethodPut, url+"/repost", body, 422, bins.CodeShortage)
	f.lies(t, f.a, 3)
	f.lies(t, f.b, 2)
	require.Equal(t, "completed", f.call(t, http.MethodGet, url, nil, 200)["status"])
	movement, err := sales.Register.Movements(f.ctx, key)
	require.NoError(t, err)
	require.Empty(t, movement)

	f.posted(t, bin_transfer.Definition, f.line(1, "fromBinId", f.b, "toBinId", f.a))
	order = callDocument(t, f.router, manager, http.MethodPut, url+"/repost", body, 200)
	require.Equal(t, "closed", order["status"])
	f.call(t, http.MethodPost, url+"/post", nil, 200)
	f.lies(t, f.a, 0)
	f.lies(t, f.b, 1)
	f.binsMatchStock(t, "after direct consumption")
	movement, err = sales.Register.Movements(f.ctx, key)
	require.NoError(t, err)
	require.Len(t, movement, 3)
	// Configuration changes hide these dimensions in the interface but must
	// not erase them from the cost calculation.
	f.setWorkOrders(t, false)
	closePath := documentPath(month_closing.Definition)
	closing := callDocument(t, f.router, accountant, http.MethodPost, closePath, fields{"number": "ЗМ-025", "date": "2026-11-30T10:00:00Z", "postImmediately": true}, 201)
	closeURL := closePath + "/" + closing["id"].(string)
	f.setWorkOrders(t, true)
	report := func() []fields {
		t.Helper()
		filters := fields{schema.ParamFromDate: "2026-11-01", schema.ParamToDate: "2026-11-30"}
		cols := []string{"work_order_id.number", "work_code", "item_id.name", "revenue_turnover", "cost_turnover"}
		return reportItems(t, callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.SalesReport, fields{"select": cols, "filters": filters}, 200))
	}
	for range 2 {
		rows := report()
		require.Len(t, rows, 3, rows)
		amounts := map[string][]any{}
		for _, row := range rows {
			require.Equal(t, "ЗН-025", row["work_order_id__number"], row)
			code, _ := row["work_code"].(string)
			amounts[code] = []any{row["revenue_turnover"], row["cost_turnover"]}
		}
		require.Equal(t, map[string][]any{"11": {"1000", "80"}, "12": {"2000", "170"}, "": {"400", "80"}}, amounts)
		f.call(t, http.MethodPost, closeURL+"/post", nil, 200)
	}
	body["stateId"], body["version"] = workInProgress, f.call(t, http.MethodGet, url, nil, 200)["version"]
	f.call(t, http.MethodPut, url+"/repost", body, 200)
	f.lies(t, f.a, 4)
	f.binsMatchStock(t, "after reopening")
	require.Equal(t, day(11, 25), (&costFixture{stockFixture: f.stockFixture}).boundary(t))
	f.call(t, http.MethodPost, closeURL+"/post", nil, 200)
	require.Empty(t, report())

	// Correct the amount of the second material, then close the same order again.
	body["materials"].([]fields)[1]["quantity"] = 1
	body["version"] = f.call(t, http.MethodGet, url, nil, 200)["version"]
	for _, status := range []string{workCompleted, workClosed} {
		body["stateId"] = status
		order = callDocument(t, f.router, manager, http.MethodPut, url+"/repost", body, 200)
		body["version"] = order["version"]
	}
	f.lies(t, f.a, 1)
	f.call(t, http.MethodPost, closeURL+"/post", nil, 200)
	rows := report()
	require.Len(t, rows, 3)
	costs := map[string]any{}
	for _, row := range rows {
		code, _ := row["work_code"].(string)
		costs[code] = row["cost_turnover"]
	}
	require.Equal(t, map[string]any{"11": "80", "12": "90", "": "80"}, costs)
}

// When two orders need the same last unit, just one sale may survive.
func TestWorkOrderDirectClosingCompetesForLastUnit(t *testing.T) {
	f := newBins(t)
	work, person := f.service(t)
	f.posted(t, goods_receipt.Definition, f.line(1, "price", "80"))
	ready := func(number string) (string, fields) {
		t.Helper()
		path := documentPath(work_order.Definition)
		body := f.documentBody(work_order.Definition, number)
		delete(body, "goods")
		body["works"] = []fields{{"itemId": work, "quantity": 1, "price": "1000"}}
		body["performers"] = []fields{{"employeeId": person, "share": 100}}
		body["materials"] = []fields{f.line(1)}
		body["organizationId"], body["postImmediately"], body["stateId"] = f.organization, true, workInProgress
		order := f.call(t, http.MethodPost, path, body, 201)
		url := path + "/" + order["id"].(string) + "/repost"
		delete(body, "postImmediately")
		body["works"].([]fields)[0]["lineId"] = order["works"].([]any)[0].(fields)["lineId"]
		body["version"], body["stateId"] = order["version"], workCompleted
		order = f.call(t, http.MethodPut, url, body, 200)
		body["version"], body["stateId"] = order["version"], workClosed
		return url, body
	}
	a, first := ready("ЗН-1")
	b, second := ready("ЗН-2")
	left := f.start(t, http.MethodPut, a, first)
	right := f.start(t, http.MethodPut, b, second)
	one, two := <-left, <-right
	require.ElementsMatch(t, []int{200, 422}, []int{one.status, two.status}, "%v %v", one.body, two.body)
	var closed, completed, sold, consumed int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT
 count(*) FILTER (WHERE status='closed'),count(*) FILTER (WHERE status='completed'),
 (SELECT sum(revenue) FROM reg_sales_movements),
 (SELECT sum(quantity) FROM reg_stock_operations_movements WHERE kind='consumption')
 FROM doc_work_orders`).Scan(&closed, &completed, &sold, &consumed))
	require.Equal(t, 1, closed)
	require.Equal(t, 1, completed)
	require.Equal(t, 1000, sold)
	require.EqualValues(t, pieces(1), consumed)
}
