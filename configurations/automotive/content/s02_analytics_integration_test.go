//go:build integration

package content_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/handlers"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	pgnumerator "github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func serveAutomotiveS02(t *testing.T, db *sdktest.Tenant) func(method, path, body string) (int, map[string]any) {
	return automotiveAnalyticsAs(t, db, db.AdminContext())
}

func automotiveAnalyticsAs(t *testing.T, db *sdktest.Tenant, user context.Context) func(method, path, body string) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	stack, err := sdktest.Assemble(content.Automotive())
	require.NoError(t, err)
	reg := sdktest.Compose(stack)
	engine := posting.NewEngine()
	providers := v1.InstallRegisters(engine, reg)
	server, err := stack.Server(db.AdminContext(), configuration.ServerEnv{})
	require.NoError(t, err)
	for _, module := range server.PostingModules {
		providers = append(providers, module.InstallPosting(engine)...)
	}
	metaReg := sdktest.BuildReadRegistry(reg)
	policies, err := sdktest.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	reads := sdktest.NewAuthorizedReadService(metaReg, policies)
	permissions := make(map[string]struct{})
	for _, permission := range appctx.GetUser(user).Permissions {
		permissions[permission] = struct{}{}
	}

	router := gin.New()
	router.Use(sdktest.ErrorHandler(), func(c *gin.Context) {
		bound, err := reg.FieldOptions().Bind(user)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		bound = sdktest.WithReadService(bound, reads)
		c.Request = c.Request.WithContext(bound)
		c.Set("permissions_set", permissions)
		c.Next()
	}, sdktest.ErrorHandler())

	sdktest.EntityRoutes(router.Group("/all"), reg, metaReg, policies)
	sdktest.ReportRoutes(router.Group("/reports"), reg, metaReg, policies)
	sdktest.RegisterProcessingRoutes(router.Group(""), reg, nil, nil)
	for _, route := range sdktest.NewRouter(reg).Routes() {
		if path := strings.TrimPrefix(route.Path, "/api/v1"); strings.HasPrefix(path, "/options") {
			router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	forms := printing.NewPrintFormRegistry()
	renderer, err := render.NewRenderer()
	require.NoError(t, err)
	refResolver := sdktest.NewRefResolverRepo(metaReg)
	for _, register := range reg.AccumulationRegisters() {
		register.BindNames(refResolver)
	}
	deps := v1.DocumentDeps{
		PrintRenderer:       renderer,
		PrintRegistry:       forms,
		PolicyEngine:        policies,
		BaseHandler:         handlers.NewBaseHandler(),
		Numerator:           pgnumerator.New(),
		EventWriter:         postgres.NewEventLogRepo(),
		PostingEngine:       engine,
		MovementProviders:   providers,
		MovementRefResolver: refResolver,
	}
	for _, document := range reg.Documents() {
		if provider, ok := document.(interface {
			PrintForms() []printing.PrintFormDef
		}); ok {
			for _, form := range provider.PrintForms() {
				forms.Register(document.EntityDefinition().Key, form)
			}
		}
		sdktest.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()),
			document.Build(deps), document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}

	return func(method, path, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Idempotency-Key", id.New().String())
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		var out map[string]any
		if rec.Body.Len() > 0 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				out = map[string]any{"raw": rec.Body.String()}
			}
		}
		return rec.Code, out
	}
}

// Verifies automotive with S02 characteristics & series in BOTH deployment modes:
//  1. Shop-only mode (auto_service = OFF, work_orders = OFF)
//  2. Full auto-service + workshop mode (auto_service = ON, work_orders = ON, workshop_stock = ON)
func TestAutomotiveS02ShopAndServiceModes(t *testing.T) {
	t.Run("shop_mode_without_auto_service", func(t *testing.T) {
		db := sdktest.NewTenant(t, content.Automotive())
		ctx := db.AdminContext()
		customer, currency, warehouse, _ := seedCustomerOrderRefs(t, db)
		supplier := id.New()
		_, err := db.Pool.Exec(ctx, `UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, currency)
		require.NoError(t, err)
		_, err = db.Pool.Exec(ctx, `INSERT INTO cat_counterparties (id, code, name) VALUES ($1, 'SUP-A', 'Поставщик Запчастей')`, supplier)
		require.NoError(t, err)

		call := serveAutomotiveS02(t, db)

		// Default: characteristics & series OFF, auto_service OFF.
		st, body := call(http.MethodPost, "/all/catalog/items", `{"code":"SH-1","name":"Шина","useCharacteristics":true}`)
		require.Equal(t, 403, st, body)

		// Enable characteristics + series while keeping auto_service OFF.
		st, body = call(http.MethodPut, "/options/item_characteristics", `{"enabled":true}`)
		require.Equal(t, 200, st, body)
		st, body = call(http.MethodPut, "/options/item_series", `{"enabled":true}`)
		require.Equal(t, 200, st, body)

		st, item := call(http.MethodPost, "/all/catalog/items", `{"code":"SH-1","name":"Шина зимняя","kind":"goods","unit":"шт.","useCharacteristics":true,"useSeries":true}`)
		require.Equal(t, 201, st, item)
		st, chA := call(http.MethodPost, "/all/catalog/item-characteristics", fmt.Sprintf(`{"ownerId":%q,"code":"205","name":"205/55 R16"}`, item["id"]))
		require.Equal(t, 201, st, chA)
		st, sr1 := call(http.MethodPost, "/all/catalog/item-series", fmt.Sprintf(`{"ownerId":%q,"characteristicId":%q,"code":"DOT01","name":"DOT 0126"}`, item["id"], chA["id"]))
		require.Equal(t, 201, st, sr1)

		// Receipt + GoodsIssue + SalesReturn in shop mode.
		st, rec := call(http.MethodPost, "/document/goods-receipt", fmt.Sprintf(`{
			"number":"PN-SH-1","date":"2026-02-05T10:00:00Z","supplierId":%q,"warehouseId":%q,"currencyId":%q,"postImmediately":true,
			"goods":[{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":8,"price":"5000"}]
		}`, supplier, warehouse, currency, item["id"], chA["id"], sr1["id"]))
		require.Equal(t, 201, st, rec)

		st, iss := call(http.MethodPost, "/document/goods-issue", fmt.Sprintf(`{
			"number":"RN-SH-1","date":"2026-02-06T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"postImmediately":true,
			"goods":[{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":4,"price":"7500"}]
		}`, customer, warehouse, currency, item["id"], chA["id"], sr1["id"]))
		require.Equal(t, 201, st, iss)

		st, ret := call(http.MethodPost, "/document/sales-returns", fmt.Sprintf(`{
			"number":"SR-SH-1","date":"2026-02-07T10:00:00Z","goodsIssueId":%q,"warehouseId":%q,"postImmediately":true,
			"goods":[{"sourceLine":1,"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":1}]
		}`, iss["id"], warehouse, item["id"], chA["id"], sr1["id"]))
		require.Equal(t, 201, st, ret)

		// Series trace confirms remaining balance = 8 - 4 + 1 = 5.
		st, tr := call(http.MethodPost, "/processings/series_trace/commands/trace/preview", fmt.Sprintf(`{"seriesId":%q}`, sr1["id"]))
		require.Equal(t, 200, st, tr)
		require.Equal(t, float64(5), tr["data"].(map[string]any)["totalStock"])
	})

	t.Run("service_and_workshop_mode", func(t *testing.T) {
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
			st, b := call(http.MethodPut, "/options/"+opt, `{"enabled":true}`)
			require.Equal(t, 200, st, "%s: %v", opt, b)
		}

		st, item := call(http.MethodPost, "/all/catalog/items", `{"code":"OIL-S","name":"Масло синтетика","kind":"goods","unit":"л","useCharacteristics":true,"useSeries":true}`)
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
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":10,"price":"800"},
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"quantity":10,"price":"900"}
			]
		}`, supplier, warehouse, currency, item["id"], ch["id"], lot1["id"], item["id"], ch["id"], lot2["id"]))
		require.Equal(t, 201, st, rec)

		const working = "01960000-0000-7000-8000-000000000102"
		const completed = "01960000-0000-7000-8000-000000000103"
		const closed = "01960000-0000-7000-8000-000000000104"
		const kind = "01960000-0000-7000-8000-000000000201"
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
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"workOrderLine":%d,"quantity":4},
				{"itemId":%q,"characteristicId":%q,"seriesId":%q,"workOrderLine":%d,"quantity":2}
			]
		}`, wo["id"], warehouse, dep, shop, bay, item["id"], ch["id"], lot1["id"], lineCode, item["id"], ch["id"], lot2["id"], lineCode))
		require.Equal(t, 201, st, wi)

		// Return 1L of lot2 from workshop -> net 5L consumed in workshop (4 lot1 + 1 lot2).
		st, wr := call(http.MethodPost, "/document/workshop-returns", fmt.Sprintf(`{
			"number":"VR-A1","date":"2026-02-05T12:00:00Z","workOrderId":%q,"warehouseId":%q,"departmentId":%q,"workshopId":%q,"serviceBayId":%q,"postImmediately":true,
			"goods":[{"itemId":%q,"characteristicId":%q,"seriesId":%q,"workOrderLine":%d,"quantity":1}]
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
	})
}
