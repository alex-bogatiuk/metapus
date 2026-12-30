//go:build integration

package content_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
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

// A customer order of the base on a tenant of the add-on carries the car it
// is for: its VIN, stored normalized and checked, and its mileage. The order
// is saved, posted and reposted with them, and the order list finds it by a
// prefix of the VIN however the VIN is typed.
func TestAnAutomotiveCustomerOrderCarriesTheCar(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	require.Equal(t, "doc_customer_orders__automotive", content.CustomerOrderExtension.Table())
	var table bool
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, content.CustomerOrderExtension.Table()).Scan(&table))
	require.True(t, table, "the add-on's migration creates the extension table")

	customer, currency, warehouse, oil := seedCustomerOrderRefs(t, db)
	order := func(number, car string) string {
		return fmt.Sprintf(`{"number":%q,"date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"goods":[{"itemId":%q,"quantity":1,"price":"0","amount":"0"}]%s}`,
			number, customer, warehouse, currency, oil, car)
	}

	call := serveTradeDocuments(t, db)
	status, created := call("POST", "/document/customer-order", order("ЗП-1", `,"vin":"wvw zzz 1jz-xw000001","mileage":120500`))
	require.Equal(t, 201, status, created)
	require.Equal(t, "WVWZZZ1JZXW000001", created["vin"], "the extension stores the VIN normalized")
	require.Equal(t, float64(120500), created["mileage"])
	orderID := created["id"].(string)

	status, refused := call("POST", "/document/customer-order", order("ЗП-2", `,"vin":"WVWZZZ1JZXWO00001"`))
	require.Equal(t, 400, status, refused)
	require.Contains(t, fmt.Sprint(refused), "VIN", "a VIN with an O is refused")
	status, _ = call("POST", "/document/customer-order", order("ЗП-2", `,"mileage":-5`))
	require.Equal(t, 400, status)

	status, posted := call("POST", "/document/customer-order/"+orderID+"/post", "")
	require.Equal(t, 200, status, posted)
	require.Equal(t, true, posted["posted"])
	status, reposted := call("PUT", "/document/customer-order/"+orderID+"/repost",
		order("ЗП-1", fmt.Sprintf(`,"vin":"XTA21074 0Y1234567","version":%v,"organizationId":%q`, posted["version"], created["organizationId"])))
	require.Equal(t, 200, status, reposted)
	require.Equal(t, "XTA210740Y1234567", reposted["vin"])
	require.Equal(t, float64(120500), reposted["mileage"], "an omitted extension field keeps its value")
	var vin string
	var mileage int
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT vin, mileage FROM doc_customer_orders__automotive WHERE id = $1`, orderID).Scan(&vin, &mileage))
	require.Equal(t, "XTA210740Y1234567", vin)
	require.Equal(t, 120500, mileage)

	status, other := call("POST", "/document/customer-order", order("ЗП-3", ""))
	require.Equal(t, 201, status, other)
	require.Equal(t, "", other["vin"], "an order of parts without a car")

	found := func(search string) []string {
		status, list := call("GET", "/document/customer-order?limit=10&search="+url.QueryEscape(search), "")
		require.Equal(t, 200, status, list)
		var numbers []string
		for _, row := range list["items"].([]any) {
			numbers = append(numbers, row.(map[string]any)["number"].(string))
		}
		return numbers
	}
	require.Equal(t, []string{"ЗП-1"}, found("xta 21074"), "a prefix of the VIN, typed as the customer reads it")
	require.Equal(t, []string{"ЗП-3"}, found("ЗП-3"), "and still the number")
	require.Empty(t, found("WVWZZZ"), "the old VIN is gone")
	status, list := call("GET", "/document/customer-order?filter="+url.QueryEscape(`[{"field":"mileage","operator":"gt","value":100000}]`), "")
	require.Equal(t, 200, status, list)
	require.Len(t, list["items"], 1)

	var indexed bool
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE tablename = 'doc_customer_orders__automotive' AND indexdef LIKE '%vin text_pattern_ops%')`).Scan(&indexed))
	require.True(t, indexed, "the VIN is indexed for the prefix search")
}

func seedCustomerOrderRefs(t *testing.T, db *sdktest.Tenant) (id.ID, id.ID, id.ID, id.ID) {
	t.Helper()
	ctx := db.AdminContext()
	customer, currency, warehouse, oil := id.New(), id.New(), id.New(), id.New()
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO cat_organizations (id, code, name, is_default) VALUES ($1, 'ORG-1', 'Организация', TRUE)`, []any{id.New()}},
		{`INSERT INTO cat_counterparties (id, code, name) VALUES ($1, 'CU-1', 'Иванов')`, []any{customer}},
		{`INSERT INTO cat_currencies (id, code, name, iso_code, symbol, decimal_places) VALUES ($1, 'RUB', 'Рубль', 'RUB', '₽', 2)`, []any{currency}},
		{`INSERT INTO cat_warehouses (id, code, name) VALUES ($1, 'WH-1', 'Основной склад')`, []any{warehouse}},
		{`INSERT INTO cat_items (id, code, name, article, unit) VALUES ($1, 'IT-1', 'Масло 5W-30', '152648', 'шт.')`, []any{oil}},
	} {
		_, err := db.Pool.Exec(ctx, statement.sql, statement.args...)
		require.NoError(t, err, statement.sql)
	}
	return customer, currency, warehouse, oil
}

func TestCustomerOrderGoodsAutomotive(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, warehouse, item := seedCustomerOrderRefs(t, db)
	order := func(number string, quantity int, headerExtra, lineExtra string) string {
		return fmt.Sprintf(`{"number":%q,"date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,"goods":[{"itemId":%q,"quantity":%d,"price":"1","amount":"%d"%s}]%s}`,
			number, customer, warehouse, currency, order_state.Working, item, quantity, quantity, lineExtra, headerExtra)
	}
	call := serveTradeDocuments(t, db)
	const path = "/document/customer-order"
	status, withFields := call("POST", path, order("with fields", 1, `,"vin":"WVWZZZ1JZXW000001"`, `,"requestedArticle":"oc-90","fitmentChecked":true`))
	require.Equal(t, 201, status, withFields)
	status, plain := call("POST", path, order("without fields", 1, "", ""))
	require.Equal(t, 201, status, plain)

	withID, plainID := withFields["id"].(string), plain["id"].(string)
	status, read := call("GET", path+"/"+withID, "")
	require.Equal(t, 200, status, read)
	require.Equal(t, "WVWZZZ1JZXW000001", read["vin"])
	row := read["goods"].([]any)[0].(map[string]any)
	require.Equal(t, "oc-90", row["requestedArticle"])
	require.Equal(t, true, row["fitmentChecked"])
	var rawArticle string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT requested_article FROM doc_customer_orders__goods__automotive WHERE line_id=$1`, row["lineId"]).Scan(&rawArticle))
	require.Equal(t, "oc-90", rawArticle)
	for _, orderID := range []string{withID, plainID} {
		status, posted := call("POST", path+"/"+orderID+"/post", "")
		require.Equal(t, 200, status, posted)
		require.Equal(t, true, posted["posted"])
	}
	withMovements, err := customer_orders.Register.Movements(ctx, id.MustParse(withID))
	require.NoError(t, err)
	plainMovements, err := customer_orders.Register.Movements(ctx, id.MustParse(plainID))
	require.NoError(t, err)
	require.Len(t, withMovements, 1)
	require.Len(t, plainMovements, 1)
	got, want := withMovements[0], plainMovements[0]
	require.Equal(t, id.MustParse(withID), got.CustomerOrderID)
	require.Equal(t, id.MustParse(plainID), want.CustomerOrderID)
	require.Equal(t, item, got.ItemID)
	require.Equal(t, want.ItemID, got.ItemID)
	require.Equal(t, want.Quantity, got.Quantity)
	require.Equal(t, want.RecordType, got.RecordType)
	require.Equal(t, want.Period, got.Period)
	for _, orderID := range []string{withID, plainID} {
		movements, err := stock.Register.Movements(ctx, id.MustParse(orderID))
		require.NoError(t, err)
		require.Empty(t, movements, "the same order with no reserve does not move stock")
	}
	for _, tt := range []struct {
		name string
		id   string
	}{
		{name: "with fields", id: withID},
		{name: "without fields", id: plainID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			docPath := path + "/" + tt.id
			status, posted := call("GET", docPath, "")
			require.Equal(t, 200, status, posted)
			status, reposted := call("PUT", docPath+"/repost", order(tt.name, 2,
				fmt.Sprintf(`,"version":%v,"organizationId":%q`, posted["version"], posted["organizationId"]), ""))
			require.Equal(t, 200, status, reposted)
			require.Equal(t, true, reposted["posted"])
			require.Equal(t, posted["vin"], reposted["vin"])
			movements, err := customer_orders.Register.Movements(ctx, id.MustParse(tt.id))
			require.NoError(t, err)
			require.Len(t, movements, 1)
			require.Equal(t, 2*got.Quantity, movements[0].Quantity)
			require.Greater(t, movements[0].RecorderVersion, got.RecorderVersion)
			require.EqualValues(t, reposted["postedVersion"], movements[0].RecorderVersion)

			status, unposted := call("POST", docPath+"/unpost", "")
			require.Equal(t, 200, status, unposted)
			require.Equal(t, false, unposted["posted"])
			require.Equal(t, posted["vin"], unposted["vin"])
			movements, err = customer_orders.Register.Movements(ctx, id.MustParse(tt.id))
			require.NoError(t, err)
			require.Empty(t, movements)
		})
	}

	artifacts, _, err := configuration.HTTPArtifacts(content.Automotive())
	require.NoError(t, err)
	for _, artifact := range artifacts {
		if artifact.Path == "frontend/configuration/automotive/lib/generated/http-contract-routes.ts" {
			require.Contains(t, string(artifact.Data), "CustomerOrderGoodsLineAutomotiveResponseSchema")
			require.Contains(t, string(artifact.Data), "CustomerOrderAutomotiveResponseSchema")
			return
		}
	}
	t.Fatal("the automotive route contracts were not generated")
}

// serveTradeDocuments mounts the customer orders of the assembled
// application (platform, base and add-on) on a router that reads as an
// administrator of db; the engine posts the stack's registers as the server
// does.
func serveTradeDocuments(t *testing.T, db *sdktest.Tenant) func(method, path, body string) (int, map[string]any) {
	t.Helper()
	return serveTradeDocumentsAs(t, db, db.AdminContext())
}

func serveTradeDocumentsAs(t *testing.T, db *sdktest.Tenant, user context.Context, replayKey ...string) func(method, path, body string) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	stack, err := sdktest.Assemble(content.Automotive())
	require.NoError(t, err)
	reg := sdktest.Compose(stack)
	engine := posting.NewEngine()
	providers := v1.InstallRegisters(engine, reg)
	server, err := stack.Server(db.AdminContext(), configuration.ServerEnv{})
	require.NoError(t, err)
	require.NotEmpty(t, server.PostingModules, "the stack includes the base posting checks")
	for _, module := range server.PostingModules {
		providers = append(providers, module.InstallPosting(engine)...)
	}
	metaReg := sdktest.BuildReadRegistry(reg)
	policies, err := sdktest.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	ctx := sdktest.WithReadService(user, sdktest.NewAuthorizedReadService(metaReg, policies))
	router := gin.New()
	permissions := make(map[string]struct{})
	for _, permission := range appctx.GetUser(user).Permissions {
		permissions[permission] = struct{}{}
	}
	router.Use(func(c *gin.Context) {
		bound, err := reg.FieldOptions().Bind(ctx)
		require.NoError(t, err)
		c.Request = c.Request.WithContext(bound)
		c.Set("permissions_set", permissions)
		c.Next()
	})
	router.Use(sdktest.ErrorHandler())
	for _, route := range sdktest.NewRouter(reg).Routes() {
		if path := strings.TrimPrefix(route.Path, "/api/v1"); strings.HasPrefix(path, "/options") || strings.HasSuffix(path, "/records/changes") || strings.HasPrefix(path, "/catalog/storage-bins") || strings.HasPrefix(path, "/catalog/resources") {
			router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	sdktest.RegisterProcessingRoutes(router.Group(""), reg, nil, nil)
	forms := printing.NewPrintFormRegistry()
	renderer, err := render.NewRenderer()
	require.NoError(t, err)
	for _, document := range reg.Documents() {
		if provider, ok := document.(interface {
			PrintForms() []printing.PrintFormDef
		}); ok {
			for _, form := range provider.PrintForms() {
				forms.Register(document.EntityDefinition().Key, form)
			}
		}
		if key := document.EntityDefinition().Key; key == customer_order.Definition.Key || key == goods_issue.Definition.Key || key == work_order.Definition.Key || key == "repair_request" || key == "vehicle_inspection" || key == "cash_receipt" || key == "payment_invoice" || key == "bank_receipt" || key == "money_transfer" || key == "sales_return" || key == "sales_correction" || key == "tax_invoice" || key == "tax_correction" || key == "supplier_order" || key == "goods_receipt" || key == "bin_transfer" || key == workshop_issue.Definition.Key || key == workshop_return.Definition.Key || key == "resource_booking" {
			sdktest.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()),
				document.Build(v1.DocumentDeps{PrintRenderer: renderer, PrintRegistry: forms, PolicyEngine: policies, BaseHandler: handlers.NewBaseHandler(), Numerator: pgnumerator.New(), EventWriter: postgres.NewEventLogRepo(), PostingEngine: engine, MovementProviders: providers, MovementRefResolver: sdktest.NewRefResolverRepo(metaReg)}),
				document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
		}
	}
	return func(method, path, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		key := id.New().String()
		if len(replayKey) > 0 {
			key = replayKey[0]
		}
		req.Header.Set("Idempotency-Key", key)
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

func TestCustomerOrderRecommendationsAutomotive(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	var indexes []string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT array_agg(indexname ORDER BY indexname)
  FROM pg_indexes WHERE schemaname='public' AND tablename='doc_customer_orders__automotive__recommendations'`).Scan(&indexes))
	require.Contains(t, indexes, "idx_doc_customer_orders__automotive__recommendations_document")
	require.Contains(t, indexes, "idx_doc_customer_orders__automotive__recommendations_item")
	customer, currency, warehouse, item := seedCustomerOrderRefs(t, db)
	call := serveTradeDocuments(t, db)
	const path = "/document/customer-order"
	order := func(number, recommendations string) string {
		return fmt.Sprintf(`{"number":%q,"date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,"vin":"WVWZZZ1JZXW000001","goods":[{"itemId":%q,"quantity":1,"price":"1","amount":"1","requestedArticle":"oc-90","fitmentChecked":true}],"recommendations":%s}`,
			number, customer, warehouse, currency, order_state.Working, item, recommendations)
	}
	status, with := call("POST", path, order("with recommendations", fmt.Sprintf(`[{"itemId":%q,"quantity":2},{"description":" Проверить ремень ","urgent":true},{"itemId":%q,"description":"Заменить диски","quantity":1}]`, item, item)))
	require.Equal(t, 201, status, with)
	withID := with["id"].(string)
	status, read := call("GET", path+"/"+withID, "")
	require.Equal(t, 200, status, read)
	require.Equal(t, "WVWZZZ1JZXW000001", read["vin"])
	goods := read["goods"].([]any)[0].(map[string]any)
	require.Equal(t, "oc-90", goods["requestedArticle"])
	require.Equal(t, true, goods["fitmentChecked"])
	require.Equal(t, with["recommendations"], read["recommendations"])
	rows := read["recommendations"].([]any)
	require.Len(t, rows, 3)
	for i, tt := range []struct {
		description string
		item        bool
		quantity    float64
		urgent      bool
	}{
		{"", true, 2, false}, {"Проверить ремень", false, 0, true}, {"Заменить диски", true, 1, false},
	} {
		row := rows[i].(map[string]any)
		require.False(t, id.IsNil(id.MustParse(row["lineId"].(string))))
		require.EqualValues(t, i+1, row["lineNo"])
		require.Equal(t, tt.description, row["description"])
		require.Equal(t, tt.quantity, row["quantity"])
		require.Equal(t, tt.urgent, row["urgent"])
		if tt.item {
			require.Equal(t, item.String(), row["itemId"])
		} else {
			require.NotContains(t, row, "itemId")
		}
	}
	status, invalid := call("POST", path, order("invalid recommendations", `[{"description":" "}]`))
	require.Equal(t, 400, status, invalid)
	status, plain := call("POST", path, order("without recommendations", `[]`))
	require.Equal(t, 201, status, plain)
	plainID := plain["id"].(string)
	for _, orderID := range []string{withID, plainID} {
		status, posted := call("POST", path+"/"+orderID+"/post", "")
		require.Equal(t, 200, status, posted)
		require.Equal(t, true, posted["posted"])
	}
	withMovements, err := customer_orders.Register.Movements(ctx, id.MustParse(withID))
	require.NoError(t, err)
	plainMovements, err := customer_orders.Register.Movements(ctx, id.MustParse(plainID))
	require.NoError(t, err)
	require.Len(t, withMovements, 1)
	require.Len(t, plainMovements, 1)
	got, want := withMovements[0], plainMovements[0]
	require.Equal(t, id.MustParse(withID), got.CustomerOrderID)
	require.Equal(t, id.MustParse(plainID), want.CustomerOrderID)
	require.Equal(t, want.ItemID, got.ItemID)
	require.Equal(t, item, got.ItemID)
	require.Equal(t, want.Quantity, got.Quantity)
	require.Equal(t, want.RecordType, got.RecordType)
	require.Equal(t, want.Period, got.Period)
	for _, orderID := range []string{withID, plainID} {
		moves, err := stock.Register.Movements(ctx, id.MustParse(orderID))
		require.NoError(t, err)
		require.Empty(t, moves)
	}
	artifacts, _, err := configuration.HTTPArtifacts(content.Automotive())
	require.NoError(t, err)
	for _, artifact := range artifacts {
		if artifact.Path == "frontend/configuration/automotive/lib/generated/http-contract-routes.ts" {
			require.Contains(t, string(artifact.Data), "CustomerOrderAutomotiveRecommendationsLineRequestSchema")
			require.Contains(t, string(artifact.Data), "CustomerOrderAutomotiveRecommendationsLineResponseSchema")
			return
		}
	}
	t.Fatal("the automotive route contracts were not generated")
}

func TestPurchasePriceInShopAndService(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	supplier, currency, warehouse, item := seedCustomerOrderRefs(t, db)
	_, err := db.Pool.Exec(ctx, `INSERT INTO reg_supplier_prices(period,supplier_id,item_id,unit,currency_id,valid_until,price,without_vat)
	    VALUES('2026-11-25',$1,$2,'шт.',$3,'2026-12-01',12000,FALSE)`, supplier, item, currency)
	require.NoError(t, err)
	var perms []string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, trade.RolePurchaser).Scan(&perms))
	require.Contains(t, perms, "register:supplier_offers:read")
	require.Contains(t, perms, "register:part_crosses:update")
	buyer := db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{trade.RolePurchaser}, Permissions: perms})
	check := func(number string) {
		t.Helper()
		call := serveTradeDocumentsAs(t, db, buyer)
		status, o := call("POST", "/document/supplier-order", fmt.Sprintf(`{"number":%q,"date":"2026-11-28T10:00:00Z","supplierId":%q,"warehouseId":%q,"currencyId":%q,"goods":[{"itemId":%q,"quantity":2}]}`, number, supplier, warehouse, currency, item))
		require.Equal(t, 201, status, o)
		require.Equal(t, "24000", o["totalAmount"])
	}
	check("shop")
	admin := serveTradeDocuments(t, db)
	for _, key := range []string{"work_orders", "auto_service"} {
		status, body := admin("PUT", "/options/"+key, `{"enabled":true}`)
		require.Equal(t, 200, status, body)
	}
	check("service")
}
