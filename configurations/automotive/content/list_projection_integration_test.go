//go:build integration

package content_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/handlers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

type extQueryTrace struct {
	queries []string
}

func (r *extQueryTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	r.queries = append(r.queries, q.SQL)
	return ctx
}
func (*extQueryTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (r *extQueryTrace) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return ctx
}
func (r *extQueryTrace) TraceBatchQuery(_ context.Context, _ *pgx.Conn, q pgx.TraceBatchQueryData) {
	r.queries = append(r.queries, q.SQL)
}
func (*extQueryTrace) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

// Covers Stage 6D row 4: extension present, missing extension row, filter by
// hidden extension field, FLS on extension field, and rejection of add-on parts.
func TestAutomotiveExtensionListProjection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := sdktest.NewTenant(t, content.Automotive())
	customer, currency, warehouse, oil := seedCustomerOrderRefs(t, db)
	call := serveTradeDocuments(t, db)

	orderBody := func(number, extra string) string {
		return fmt.Sprintf(`{"number":%q,"date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"goods":[{"itemId":%q,"quantity":1,"price":"0","amount":"0"}]%s}`,
			number, customer, warehouse, currency, oil, extra)
	}
	status, withCar := call("POST", "/document/customer-order", orderBody("AUTO-1", `,"vin":"WVWZZZ1JZXW000001","mileage":55000`))
	require.Equal(t, 201, status, withCar)
	status, withoutRow := call("POST", "/document/customer-order", orderBody("AUTO-2", ""))
	require.Equal(t, 201, status, withoutRow)
	// Simulate an order created before the add-on was installed (no extension row at all).
	_, err := db.Pool.Exec(db.AdminContext(), `DELETE FROM doc_customer_orders__automotive WHERE id = $1`, withoutRow["id"])
	require.NoError(t, err)

	// Build a traced router reusing the same automotive configuration.
	stack, err := configuration.Assemble(content.Automotive())
	require.NoError(t, err)
	reg := configuration.Compose(stack)
	engine := posting.NewEngine()
	providers := v1.InstallRegisters(engine, reg)
	metaReg := v1.BuildReadRegistry(reg)
	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	reads := postgres.NewAuthorizedReadService(metaReg, policies)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(readaccess.WithService(c.Request.Context(), reads))
		c.Set("permissions_set", map[string]struct{}{})
		c.Next()
	})
	router.Use(middleware.ErrorHandler())
	for _, document := range reg.Documents() {
		if document.EntityDefinition().Key == customer_order.Definition.Key {
			v1.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()),
				document.Build(v1.DocumentDeps{BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.Noop(), PostingEngine: engine, MovementProviders: providers, MovementRefResolver: postgres.NewRefResolverRepo(metaReg), PolicyEngine: policies}),
				document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
		}
	}

	trace := new(extQueryTrace)
	cfg := db.Pool.Config()
	cfg.ConnConfig.Tracer = trace
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(db.AdminContext(), cfg)
	require.NoError(t, err)
	defer pool.Close()

	tracedTxm := sdktest.NewTxManager(pool)
	tracedCtx := func(base context.Context) context.Context {
		return tenant.WithTxManager(sdktest.WithPool(base, pool), tracedTxm)
	}
	get := func(ctx context.Context, path string, wantStatus int) map[string]any {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, wantStatus, rec.Code, "path=%s body=%s", path, rec.Body.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return out
	}

	// Warm sort metadata cache for both date and number.
	get(tracedCtx(db.AdminContext()), "/document/customer-order?limit=10&skipCount=true", 200)
	get(tracedCtx(db.AdminContext()), "/document/customer-order?limit=10&skipCount=true&orderBy=number", 200)

	// 1. Extension hidden in fields: ZERO queries to doc_customer_orders__automotive!
	trace.queries = nil
	noExt := get(tracedCtx(db.AdminContext()), "/document/customer-order?limit=10&skipCount=true&fields=number,date", 200)
	require.Len(t, trace.queries, 1, "hidden extension must skip Attach completely: %v", trace.queries)
	require.NotContains(t, strings.ToLower(trace.queries[0]), "doc_customer_orders__automotive")
	for _, raw := range noExt["items"].([]any) {
		row := raw.(map[string]any)
		_, hasVIN := row["vin"]
		_, hasMileage := row["mileage"]
		_, hasRecs := row["recommendations"]
		require.False(t, hasVIN)
		require.False(t, hasMileage)
		require.False(t, hasRecs)
	}

	// 2. Single extension column requested (vin, NOT mileage):
	//    - Attach selects ONLY id, vin (not mileage)
	//    - Order WITH extension row returns vin="WVWZZZ1JZXW000001"
	//    - Order WITHOUT extension row returns vin="" (matches full authorized list!)
	trace.queries = nil
	vinOnly := get(tracedCtx(db.AdminContext()), "/document/customer-order?limit=10&skipCount=true&orderBy=number&fields=number,vin", 200)
	require.Len(t, trace.queries, 2, "expected 1 base query + 1 narrow extension query: %v", trace.queries)
	extSQL := strings.ToLower(trace.queries[1])
	require.Contains(t, extSQL, "from doc_customer_orders__automotive")
	require.Contains(t, extSQL, "vin")
	require.NotContains(t, extSQL, "mileage")
	items := vinOnly["items"].([]any)
	require.Len(t, items, 2)
	row1, row2 := items[0].(map[string]any), items[1].(map[string]any)
	require.Equal(t, "WVWZZZ1JZXW000001", row1["vin"])
	_, hasMileage1 := row1["mileage"]
	require.False(t, hasMileage1)
	vin2, hasVin2 := row2["vin"]
	require.True(t, hasVin2, "missing extension row must still serialize zero value when vin is requested")
	require.Equal(t, "", vin2)

	// 3. Filter by hidden extension field (vin) while fields=number,date:
	//    - Base query uses subquery on doc_customer_orders__automotive
	//    - Attach is STILL skipped (only 1 SQL query total!)
	//    - vin does NOT appear in JSON
	filter := url.QueryEscape(`[{"field":"vin","operator":"eq","value":"WVWZZZ1JZXW000001"}]`)
	trace.queries = nil
	filtered := get(tracedCtx(db.AdminContext()), "/document/customer-order?limit=10&skipCount=true&fields=number,date&filter="+filter, 200)
	require.Len(t, trace.queries, 1, "filter by hidden extension must not trigger Attach")
	filteredItems := filtered["items"].([]any)
	require.Len(t, filteredItems, 1)
	require.Equal(t, "AUTO-1", filteredItems[0].(map[string]any)["number"])
	_, hasFilteredVIN := filteredItems[0].(map[string]any)["vin"]
	require.False(t, hasFilteredVIN)

	// 4. FLS denying extension field (-vin): Attach is skipped and vin is omitted.
	flsCtx := security.WithFieldPolicies(db.AdminContext(), map[string]*security.FieldPolicy{
		"customer_order:read": {AllowedFields: []string{"*", "-vin"}},
	})
	trace.queries = nil
	flsRes := get(tracedCtx(flsCtx), "/document/customer-order?limit=10&skipCount=true&fields=number,vin", 200)
	require.Len(t, trace.queries, 1, "FLS-denied extension field must skip Attach")
	for _, raw := range flsRes["items"].([]any) {
		_, hasVIN := raw.(map[string]any)["vin"]
		require.False(t, hasVIN)
	}

	// 5. Add-on table part (recommendations) cannot enter list projection.
	get(tracedCtx(db.AdminContext()), "/document/customer-order?fields=recommendations", 400)
}
