//go:build integration

package content_test

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/handlers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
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

	customer, currency, warehouse, oil := id.New(), id.New(), id.New(), id.New()
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO cat_counterparties (id, code, name) VALUES ($1, 'CU-1', 'Иванов')`, []any{customer}},
		{`INSERT INTO cat_currencies (id, code, name, iso_code, symbol, decimal_places, minor_multiplier) VALUES ($1, 'RUB', 'Рубль', 'RUB', '₽', 2, 100)`, []any{currency}},
		{`INSERT INTO cat_warehouses (id, code, name) VALUES ($1, 'WH-1', 'Основной склад')`, []any{warehouse}},
		{`INSERT INTO cat_items (id, code, name, article, unit) VALUES ($1, 'IT-1', 'Масло 5W-30', '152648', 'шт.')`, []any{oil}},
	} {
		_, err := db.Pool.Exec(ctx, statement.sql, statement.args...)
		require.NoError(t, err, statement.sql)
	}
	order := func(number, car string) string {
		return fmt.Sprintf(`{"number":%q,"date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"goods":[{"itemId":%q,"quantity":1,"price":"0","amount":"0"}]%s}`,
			number, customer, warehouse, currency, oil, car)
	}

	call := serveCustomerOrders(t, db)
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
		order("ЗП-1", `,"vin":"XTA21074 0Y1234567","version":`+fmt.Sprint(posted["version"])))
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

// serveCustomerOrders mounts the customer orders of the assembled
// application (platform, base and add-on) on a router that reads as an
// administrator of db; the engine posts the base's registers as the server
// does.
func serveCustomerOrders(t *testing.T, db *sdktest.Tenant) func(method, path, body string) (int, map[string]any) {
	t.Helper()
	reg := configuration.Compose(content.Automotive())
	engine := posting.NewEngine()
	for _, register := range reg.AccumulationRegisters() {
		register.Bind(registers.NewAccumulationStore())
	}
	accumulation.Install(engine, reg.AccumulationRegisters()...)
	for _, register := range reg.InformationRegisters() {
		register.Bind(registers.NewInformationStore())
	}
	information.Install(engine, reg.InformationRegisters()...)
	metaReg := metadata.NewRegistry()
	for _, catalog := range reg.Catalogs() {
		model, ok := catalog.(interface{ EntityStruct() any })
		if !ok {
			continue
		}
		def := metadata.Inspect(model.EntityStruct(), catalog.EntityName(), metadata.TypeCatalog)
		identity := catalog.EntityDefinition()
		def.Key, def.TableName, def.ReadPermission = identity.Key, identity.Table, identity.Permission()+":read"
		metaReg.Register(def)
	}
	def := metadata.Inspect(customer_order.CustomerOrder{}, customer_order.Definition.Name, metadata.TypeDocument)
	def.Key, def.TableName, def.ReadPermission = customer_order.Definition.Key, customer_order.Definition.Table, customer_order.Definition.Permission()+":read"
	metaReg.Register(def)
	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	ctx := readaccess.WithService(db.AdminContext(), postgres.NewAuthorizedReadService(metaReg, policies))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		c.Set("permissions_set", map[string]struct{}{})
		c.Next()
	})
	router.Use(middleware.ErrorHandler())
	for _, document := range reg.Documents() {
		if document.EntityDefinition().Key == customer_order.Definition.Key {
			v1.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()),
				document.Build(v1.DocumentDeps{BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.Noop(), PostingEngine: engine}),
				document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
		}
	}
	return func(method, path, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		var out map[string]any
		if rec.Body.Len() > 0 {
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
		}
		return rec.Code, out
	}
}
