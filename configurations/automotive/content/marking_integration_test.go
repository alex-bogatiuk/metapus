//go:build integration

package content_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestD01Oil(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	supplier, currency, wh, _ := seedCustomerOrderRefs(t, db)
	_, err := db.Pool.Exec(ctx, "UPDATE cat_currencies SET is_base=true WHERE id=$1", currency)
	require.NoError(t, err)
	var org id.ID
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT id FROM cat_organizations WHERE is_default").Scan(&org))
	call := serveAutomotiveS02(t, db)
	post := func(path, body string, want int) map[string]any {
		t.Helper()
		st, r := call(http.MethodPost, path, body)
		require.Equal(t, want, st, r)
		return r
	}
	product := post("/all/catalog/items", `{"code":"D01","name":"Масло 5W-30 20 л","kind":"goods","unit":"л","okeiCode":"112","markingGroup":"oil","gtin":"04601234567893","markingCapacity":20}`, 201)["id"]
	const code = "0104601234567893215AbC123456789\x1d93abcd"
	scan, err := json.Marshal(code)
	require.NoError(t, err)
	receipt := fmt.Sprintf(`{"date":"2026-10-01T10:00:00Z","supplierId":%q,"warehouseId":%q,"currencyId":%q,"postImmediately":true,"goods":[{"itemId":%q,"quantity":20,"price":"100","markingCodes":%s}]}`, supplier, wh, currency, product, scan)
	post("/document/goods-receipt", receipt, 201)
	post("/document/goods-receipt", receipt, 422)
	opening := fmt.Sprintf(`{"date":"2026-10-02T10:00:00Z","organizationId":%q,"warehouseId":%q,"itemId":%q,"markingCodes":%s,"postImmediately":true}`, org, wh, product, scan)
	var grants []string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT array_agg(p.code ORDER BY p.code) FROM auth_roles r
 JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id
 WHERE r.code=$1 AND r.is_system`, trade.RoleStorekeeper).Scan(&grants))
	clerk := automotiveAnalyticsAs(t, db, db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{trade.RoleStorekeeper}, Permissions: grants}))
	status, res := clerk(http.MethodPost, "/document/container-openings", opening)
	require.Equal(t, 201, status, res)
	post("/document/container-openings", opening, 422)
	spend := func(q string) string {
		return fmt.Sprintf(`{"date":"2026-10-03T10:00:00Z","warehouseId":%q,"postImmediately":true,"goods":[{"itemId":%q,"quantity":%s,"markingCodes":%s}]}`, wh, product, q, scan)
	}
	post("/document/stock-write-offs", spend("4.5"), 201)
	post("/document/stock-write-offs", spend("3.25"), 201)
	check := func(want types.Quantity) {
		var data []byte
		var stock types.Quantity
		require.NoError(t, db.Pool.QueryRow(ctx, `SELECT result FROM sys_marking_events WHERE cis=$1 ORDER BY event_no DESC LIMIT 1`, code[:31]).Scan(&data))
		var state marking.State
		require.NoError(t, json.Unmarshal(data, &state))
		require.Equal(t, want, state.Available)
		require.NoError(t, db.Pool.QueryRow(ctx, `SELECT coalesce(sum(quantity),0)::bigint FROM reg_stock_balances WHERE item_id=$1`, product).Scan(&stock))
		require.Equal(t, want, stock)
	}
	check(122500)
	trace := post("/processings/marking_trace/commands/trace/preview", fmt.Sprintf(`{"code":%s}`, scan), 200)["data"].(map[string]any)
	require.Equal(t, "л", trace["unit"])
	require.Len(t, trace["packages"], 1)
	require.Equal(t, "12.2500", trace["packages"].([]any)[0].(map[string]any)["available"])
	post("/document/stock-write-offs", spend("12.2501"), 422)
	check(122500)
	if os.Getenv("D01_BROWSER") == "1" && os.Getenv("METAPUS_TEST_ADMIN_DSN") != "" {
		serveOpenedOil(t, clerk)
	}
	results := make(chan int, 2)
	for range 2 {
		go func() { st, _ := call(http.MethodPost, "/document/stock-write-offs", spend("12.25")); results <- st }()
	}
	require.ElementsMatch(t, []int{201, 422}, []int{<-results, <-results})
	check(0)
}

func TestD01Workshop(t *testing.T)    { checkOilOrder(t, true) }
func TestD01DirectOrder(t *testing.T) { checkOilOrder(t, false) }

func checkOilOrder(t *testing.T, workshop bool) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, warehouse, _ := seedCustomerOrderRefs(t, db)
	supplier, workItem, advisor, dep, shop, bay := id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(`UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, currency)
	exec(`INSERT INTO cat_counterparties (id, code, name) VALUES ($1, 'SUP-S', 'Дистрибьютор Авто')`, supplier)
	exec(`INSERT INTO cat_items (id, code, name, kind, unit) VALUES ($1, 'W-1', 'Шиномонтаж', 'work', 'усл.')`, workItem)
	exec(`INSERT INTO cat_employees (id, code, name) VALUES ($1, 'EMP-1', 'Мастер-приёмщик')`, advisor)
	exec(`INSERT INTO cat_departments (id, code, name) VALUES ($1, 'DEP-1', 'СТО')`, dep)
	exec(`INSERT INTO cat_workshops (id, code, name, owner_id) VALUES ($1, 'WS-1', 'Ремзона', $2)`, shop, dep)
	exec(`INSERT INTO cat_service_bays (id, code, name, owner_id) VALUES ($1, 'BAY-1', 'Подъёмник 1', $2)`, bay, shop)

	call := serveAutomotiveS02(t, db)

	for _, opt := range []string{"work_orders", "auto_service", "workshop_stock", "item_characteristics", "item_series"} {
		if opt == "workshop_stock" && !workshop {
			continue
		}
		st, b := call(http.MethodPut, "/options/"+opt, `{"enabled":true}`)
		require.Equal(t, 200, st, "%s: %v", opt, b)
	}

	st, item := call(http.MethodPost, "/all/catalog/items", `{"code":"OIL-S","markingGroup":"oil","gtin":"04601234567893","markingCapacity":10,"okeiCode":"112","name":"Масло синтетика","kind":"goods","unit":"л","useCharacteristics":true,"useSeries":true}`)
	require.Equal(t, 201, st, item)
	st, ch := call(http.MethodPost, "/all/catalog/item-characteristics", fmt.Sprintf(`{"ownerId":%q,"code":"5W30","name":"5W-30 SN"}`, item["id"]))
	require.Equal(t, 201, st, ch)
	st, lot1 := call(http.MethodPost, "/all/catalog/item-series", fmt.Sprintf(`{"ownerId":%q,"characteristicId":%q,"code":"L1","name":"Бочка 01"}`, item["id"], ch["id"]))
	require.Equal(t, 201, st, lot1)
	st, lot2 := call(http.MethodPost, "/all/catalog/item-series", fmt.Sprintf(`{"ownerId":%q,"characteristicId":%q,"code":"L2","name":"Бочка 02"}`, item["id"], ch["id"]))
	require.Equal(t, 201, st, lot2)

	st, car := call(http.MethodPost, "/all/catalog/vehicles", `{"code":"V-1","name":"Camry","mileage":50000}`)
	require.Equal(t, 201, st, car)

	// Receipt 10L of lot1 + 10L of lot2.
	st, rec := call(http.MethodPost, "/document/goods-receipt", fmt.Sprintf(`{
			"number":"PN-A1","date":"2026-02-01T10:00:00Z","supplierId":%q,"warehouseId":%q,"currencyId":%q,"postImmediately":true,
			"goods":[
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":10,"price":"800","markingCodes":"0104601234567893215AbC123456789\u001d93abcd"},
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":10,"price":"900","markingCodes":"0104601234567893215BbC123456789\u001d93abcd"}
			]
		}`, supplier, warehouse, currency, item["id"], ch["id"], lot1["id"], item["id"], ch["id"], lot2["id"]))
	require.Equal(t, 201, st, rec)

	for n, lot := range []map[string]any{lot1, lot2} {
		st, opened := call(http.MethodPost, "/document/container-openings", fmt.Sprintf(`{"date":"2026-02-02T10:00:00Z","organizationId":%q,"warehouseId":%q,"itemId":%q,"characteristicId":%q,"seriesId":%q,"markingCodes":"0104601234567893215%cbC123456789\u001d93abcd","postImmediately":true}`, rec["organizationId"], warehouse, item["id"], ch["id"], lot["id"], 'A'+n))
		require.Equal(t, 201, st, opened)
	}
	const working = "01960000-0000-7000-8000-000000000102"
	const completed = "01960000-0000-7000-8000-000000000103"
	const closed = "01960000-0000-7000-8000-000000000104"
	const kind = "01960000-0000-7000-8000-000000000201"
	checkCost := func(want types.MinorUnits, qty types.Quantity) {
		t.Helper()
		balances, err := inventory_cost.Register.BalancesAt(ctx, time.Date(2026, time.March, 1, 1, 0, 0, 0, time.UTC), accumulation.Filter{"item_id": id.MustParse(item["id"].(string))})
		require.NoError(t, err)
		var sum types.MinorUnits
		var count types.Quantity
		for _, b := range balances {
			sum += b.Amount
			count += b.Quantity
		}
		require.Equal(t, qty, count)
		require.Equal(t, want, sum)
	}
	if !workshop {
		body := func(state string) string {
			return fmt.Sprintf(`{
   "number":"ZN-A2","date":"2026-02-05T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,
   "repairKindId":%q,"vehicleId":%q,"advisorId":%q,"departmentId":%q,"workshopId":%q,"serviceBayId":%q,
   "works":[{"itemId":%q,"workCode":1,"quantity":1,"price":"2000"}],
   "performers":[{"workCode":1,"employeeId":%q,"share":100}],
   "goods":[{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":4.5,"price":"1200","markingCodes":"0104601234567893215AbC123456789\u001d93abcd"}],
   "materials":[{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":3.25,"workCode":1,"markingCodes":"0104601234567893215BbC123456789\u001d93abcd"}]
  }`, customer, warehouse, currency, state, kind, car["id"], advisor, dep, shop, bay, workItem, advisor, item["id"], ch["id"], lot1["id"], item["id"], ch["id"], lot2["id"])
		}
		var draft map[string]any
		require.NoError(t, json.Unmarshal([]byte(body(working)), &draft))
		draft["postImmediately"] = true
		raw, err := json.Marshal(draft)
		require.NoError(t, err)
		st, order := call(http.MethodPost, "/document/work-order", string(raw))
		require.Equal(t, 201, st, order)
		delete(draft, "postImmediately")
		for i, state := range []string{completed, closed, closed} {
			draft["organizationId"], draft["version"], draft["stateId"] = order["organizationId"], order["version"], state
			for _, part := range []string{"works", "goods", "materials"} {
				draft[part].([]any)[0].(map[string]any)["lineId"] = order[part].([]any)[0].(map[string]any)["lineId"]
			}
			raw, err = json.Marshal(draft)
			require.NoError(t, err)
			st, order = call(http.MethodPut, fmt.Sprintf("/document/work-order/%s/repost", order["id"]), string(raw))
			if i == 2 {
				// A closed repair must be resumed explicitly. A retry of the update
				// cannot silently create a second physical or financial movement.
				require.Equal(t, 400, st, order)
				require.Contains(t, order["message"], "возобновите")
			} else {
				require.Equal(t, 200, st, order)
			}
		}
		var events int
		require.NoError(t, db.Pool.QueryRow(ctx, `SELECT count(*) FROM sys_marking_events WHERE document_type='WorkOrder'`).Scan(&events))
		require.Equal(t, 2, events)
		st, mc := call(http.MethodPost, "/document/month-closing", `{"number":"ZM-A2","date":"2026-02-28T23:59:59Z","postImmediately":true}`)
		require.Equal(t, 201, st, mc)
		checkCost(10412, 122500)
		return
	}
	st, wo := call(http.MethodPost, "/document/work-order", fmt.Sprintf(`{
			"number":"ZN-A1","date":"2026-02-05T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,
			"repairKindId":%q,"vehicleId":%q,"advisorId":%q,"departmentId":%q,"workshopId":%q,"serviceBayId":%q,"postImmediately":true,
			"works":[{"itemId":%q,"workCode":1,"quantity":1,"price":"2000"}],
			"performers":[{"workCode":1,"employeeId":%q,"share":100}],
			"goods":[{"itemId":%q,"characteristicId":%q,"quantity":6,"price":"1200"}]
		}`, customer, warehouse, currency, working, kind, car["id"], advisor, dep, shop, bay, workItem, advisor, item["id"], ch["id"]))
	require.Equal(t, 201, st, wo)
	lineCode := int(wo["goods"].([]any)[0].(map[string]any)["code"].(float64))
	lineID := wo["goods"].([]any)[0].(map[string]any)["lineId"].(string)
	workLineID := wo["works"].([]any)[0].(map[string]any)["lineId"].(string)

	// Issue 4L of lot1 + 2L of lot2 to service bay.
	st, wi := call(http.MethodPost, "/document/workshop-issues", fmt.Sprintf(`{
			"number":"VC-A1","date":"2026-02-05T11:00:00Z","workOrderId":%q,"warehouseId":%q,"departmentId":%q,"workshopId":%q,"serviceBayId":%q,"postImmediately":true,
			"goods":[
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"workOrderLine":%d,"quantity":4,"markingCodes":"0104601234567893215AbC123456789\u001d93abcd"},
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"workOrderLine":%d,"quantity":2,"markingCodes":"0104601234567893215BbC123456789\u001d93abcd"}
			]
		}`, wo["id"], warehouse, dep, shop, bay, item["id"], ch["id"], lot1["id"], lineCode, item["id"], ch["id"], lot2["id"], lineCode))
	require.Equal(t, 201, st, wi)

	// Return 1L of lot2 from workshop -> net 5L consumed in workshop (4 lot1 + 1 lot2).
	st, wr := call(http.MethodPost, "/document/workshop-returns", fmt.Sprintf(`{
			"number":"VR-A1","date":"2026-02-05T12:00:00Z","workOrderId":%q,"warehouseId":%q,"departmentId":%q,"workshopId":%q,"serviceBayId":%q,"postImmediately":true,
			"goods":[{"itemId":%q,"characteristicId":%q,"seriesId":%q,"workOrderLine":%d,"quantity":1,"markingCodes":"0104601234567893215BbC123456789\u001d93abcd"}]
		}`, wo["id"], warehouse, dep, shop, bay, item["id"], ch["id"], lot2["id"], lineCode))
	require.Equal(t, 201, st, wr)

	// Complete then close WorkOrder -> must consume WIP without double-expensing warehouse stock!
	orgID := wo["organizationId"].(string)
	woStagePayload := func(ver int, stateID string) string {
		return fmt.Sprintf(`{
				"number":"ZN-A1","date":"2026-02-05T15:00:00Z","version":%d,"organizationId":%q,"customerId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,
				"repairKindId":%q,"vehicleId":%q,"advisorId":%q,"departmentId":%q,"workshopId":%q,"serviceBayId":%q,
				"works":[{"lineId":%q,"itemId":%q,"workCode":1,"quantity":1,"price":"2000"}],
				"performers":[{"workCode":1,"employeeId":%q,"share":100}],
				"goods":[{"lineId":%q,"itemId":%q,"characteristicId":%q,"quantity":5,"price":"1200"}]
			}`, ver, orgID, customer, warehouse, currency, stateID, kind, car["id"], advisor, dep, shop, bay, workLineID, workItem, advisor, lineID, item["id"], ch["id"])
	}
	st, doneWO := call(http.MethodPut, fmt.Sprintf("/document/work-order/%s/repost", wo["id"]), woStagePayload(int(wo["version"].(float64)), completed))
	require.Equal(t, 200, st, doneWO)
	st, closedWO := call(http.MethodPut, fmt.Sprintf("/document/work-order/%s/repost", wo["id"]), woStagePayload(int(doneWO["version"].(float64)), closed))
	require.Equal(t, 200, st, closedWO)

	// Verify trace of lot1 (6L left on warehouse, 0 in workshop) & lot2 (9L left on warehouse, 0 in workshop).
	st, tr1 := call(http.MethodPost, "/processings/series_trace/commands/trace/preview", fmt.Sprintf(`{"seriesId":%q}`, lot1["id"]))
	require.Equal(t, 200, st, tr1)
	require.Equal(t, float64(6), tr1["data"].(map[string]any)["totalStock"])
	require.Equal(t, float64(0), tr1["data"].(map[string]any)["totalWorkshop"])

	st, tr2 := call(http.MethodPost, "/processings/series_trace/commands/trace/preview", fmt.Sprintf(`{"seriesId":%q}`, lot2["id"]))
	require.Equal(t, 200, st, tr2)
	require.Equal(t, float64(9), tr2["data"].(map[string]any)["totalStock"])
	require.Equal(t, float64(0), tr2["data"].(map[string]any)["totalWorkshop"])

	// Close month cleanly.
	st, mc := call(http.MethodPost, "/document/month-closing", `{"number":"ZM-A1","date":"2026-02-28T23:59:59Z","postImmediately":true}`)
	require.Equal(t, 201, st, mc)
	var stock, wip string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT sum((result->>'Available')::numeric)::int::text,sum((result->>'InWorkshop')::numeric)::int::text FROM sys_marking_events WHERE document_type='WorkOrder'`).Scan(&stock, &wip))
	require.Equal(t, "15", stock)
	require.Equal(t, "0", wip)
	checkCost(12750, 150000)
}

// serveOpenedOil exposes only metadata and preview, without an admin session.
func serveOpenedOil(t *testing.T, call func(string, string, string) (int, map[string]any)) {
	t.Helper()
	prefix := "/" + id.New().String()
	done := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ok := strings.CutPrefix(r.URL.Path, prefix)
		if ok && path == "/done" && r.Method == http.MethodPost {
			select {
			case done <- struct{}{}:
			default:
			}
			return
		}
		if !ok || !(path == "/processings/marking_trace" && r.Method == http.MethodGet || path == "/processings/marking_trace/commands/trace/preview" && r.Method == http.MethodPost) {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		status, res := call(r.Method, path, string(body))
		data, err := json.Marshal(res)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(data)
	}))
	defer server.Close()
	fmt.Println("D01_OPEN", server.URL+prefix)
	select {
	case <-done:
	case <-time.After(15 * time.Minute):
		t.Fatal("browser timeout")
	}
}
