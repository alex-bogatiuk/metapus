//go:build integration

package content_test

import (
	"context"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

func TestListProjectionEquivalenceMatrix(t *testing.T) {
	f := newStockFixture(t)
	otherOrg := f.addOrganization(t, "ORG-OTHER")
	custA := id.New()
	custB := id.New()
	payerOnly := id.New()
	f.exec(t, `INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'C-A','Alpha Buyer'),($2,'C-B','Beta Buyer'),($3,'P-ONLY','Hidden Payer')`, custA, custB, payerOnly)
	jpyID := id.New()
	f.exec(t, `INSERT INTO cat_currencies(id,code,name,iso_code,symbol,decimal_places) VALUES ($1,'JPY','Japanese Yen','JPY','¥',0)`, jpyID)
	partID := id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name) VALUES ($1,'PART-1','Filter')`, partID)

	// Seed 12 customer orders across organizations, statuses, payers, descriptions and goods lines.
	var orderIDs []id.ID
	for i := 1; i <= 12; i++ {
		oid := id.New()
		orderIDs = append(orderIDs, oid)
		org := f.organization
		if i == 11 {
			org = otherOrg
		}
		cust := custA
		if i%2 == 0 {
			cust = custB
		}
		status := "open"
		if i%3 == 0 {
			status = "completed"
		}
		if i == 7 {
			status = "cancelled"
		}
		desc := fmt.Sprintf("Order note %d", i)
		if i == 1 {
			desc = "" // explicit empty string test
		}
		f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,description,customer_id,payer_id,organization_id,warehouse_id,currency_id,status,attributes)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			oid, time.Date(2026, 2, i, 10, 0, 0, 0, time.UTC), fmt.Sprintf("ORD-%02d", i), desc,
			cust, payerOnly, org, f.warehouse, f.currency, status, `{"tag":"heavy"}`)
		if i <= 3 {
			f.exec(t, `INSERT INTO doc_customer_orders__goods(line_id,document_id,line_no,code,item_id,quantity,price,amount)
				VALUES ($1,$2,1,1,$3,10000,100,100)`, id.New(), oid, partID)
		}
	}

	// Seed hierarchical items with explicit false/true and empty code/article.
	folderID := id.New()
	childID := id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,is_folder,parent_id,article,attributes)
		VALUES ($1,'GRP-1','Parts Group',true,NULL,'','{}'),($2,'','Zero Article Part',false,$1,'','{"k":"v"}')`, folderID, childID)

	router := f.profileRouter(t)
	// Also mount integration-accounts (manual registration) on the test router.
	for _, route := range sdktest.NewRouter(f.reg).Routes() {
		path := strings.TrimPrefix(route.Path, "/api/v1")
		if strings.HasPrefix(path, "/catalog/integration-accounts") {
			router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	cashDesk := id.New()
	f.exec(t, `INSERT INTO cat_cash_desks(id,owner_id,currency_id,code,name) VALUES ($1,$2,$3,'CD-1','Main Desk')`, cashDesk, f.organization, f.currency)
	f.exec(t, `INSERT INTO doc_cash_receipts(id,date,number,operation,organization_id,cash_desk_id,currency_id,amount)
		VALUES ($1,'2026-02-01T10:00:00Z','CR-RUB','other',$2,$3,$4,12500),($5,'2026-02-02T10:00:00Z','CR-JPY','other',$2,$3,$6,500)`,
		id.New(), f.organization, cashDesk, f.currency, id.New(), jpyID)

	trace := new(listTrace)
	cfg := f.db.Pool.Config()
	cfg.ConnConfig.Tracer = trace
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(f.ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	tracedTxm := sdktest.NewTxManager(pool)
	withTrace := func(ctx context.Context) context.Context {
		return tenant.WithTxManager(sdktest.WithPool(ctx, pool), tracedTxm)
	}

	getJSON := func(ctx context.Context, path string, wantStatus int) map[string]any {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, wantStatus, rec.Code, "path=%s body=%s", path, rec.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body
	}

	// Row 1 & Row 2: Hidden filter/sort + two refs to same table (customer shown, payer hidden) + 0-ref path.
	t.Run("hidden_filter_sort_and_narrow_references", func(t *testing.T) {
		filter := url.QueryEscape(`[{"field":"status","operator":"eq","value":"open"}]`)
		fullPath := documentPath(customer_order.Definition) + "?limit=20&skipCount=true&orderBy=status&filter=" + filter
		narrowPath := fullPath + "&fields=number,date,customer"

		// Warm sort cache.
		getJSON(withTrace(f.ctx), fullPath, 200)

		*trace = listTrace{}
		full := getJSON(withTrace(f.ctx), fullPath, 200)
		fullItems := full["items"].([]any)
		require.NotEmpty(t, fullItems)

		*trace = listTrace{}
		narrow := getJSON(withTrace(f.ctx), narrowPath, 200)
		narrowItems := narrow["items"].([]any)
		require.Len(t, narrowItems, len(fullItems))

		// Verify SQL: 1 page query (no description/attributes/warehouse_id/payer_id) + 1 reference query (cat_counterparties only, never payerOnly).
		require.Len(t, trace.queries, 2, "expected 1 page query + 1 counterparties ref query, got: %v", trace.queries)
		pageSQL := strings.ToLower(trace.queries[0].SQL)
		require.NotContains(t, pageSQL, "description")
		require.NotContains(t, pageSQL, "attributes")
		require.NotContains(t, pageSQL, "warehouse_id")
		require.NotContains(t, pageSQL, "payer_id")
		require.Contains(t, pageSQL, "customer_id")
		refSQL := strings.ToLower(trace.queries[1].SQL)
		require.Contains(t, refSQL, "from cat_counterparties")
		// PayerOnly UUID must NOT appear in ref query args!
		require.NotContains(t, fmt.Sprint(trace.queries[1].Args), payerOnly.String())

		for i := range fullItems {
			fullRow := fullItems[i].(map[string]any)
			narrowRow := narrowItems[i].(map[string]any)
			require.Equal(t, fullRow["id"], narrowRow["id"])
			require.Equal(t, fullRow["number"], narrowRow["number"])
			require.Equal(t, fullRow["date"], narrowRow["date"])
			require.Equal(t, fullRow["customer"], narrowRow["customer"])
			// Hidden/unrequested fields must NOT be present in JSON.
			for _, absent := range []string{"status", "description", "attributes", "warehouse", "warehouseId", "payer", "payerId", "customerId", "organization", "goods"} {
				_, exists := narrowRow[absent]
				require.False(t, exists, "unexpected field %q in narrow row", absent)
			}
		}

		// Warm default -date sort cache too.
		getJSON(withTrace(f.ctx), documentPath(customer_order.Definition)+"?limit=20&skipCount=true", 200)
		// Zero-ref projection: fields=number,date,status executes ONLY 1 SQL query total!
		*trace = listTrace{}
		noRef := getJSON(withTrace(f.ctx), documentPath(customer_order.Definition)+"?limit=20&skipCount=true&fields=number,date,status", 200)
		require.Len(t, trace.queries, 1, "zero-ref projection must execute 1 SQL query only")
		require.NotEmpty(t, noRef["items"])
	})

	// Row 3: FLS denial + RLS organization scope + CEL read rule.
	t.Run("fls_rls_and_cel_policies", func(t *testing.T) {
		def := customer_order.Definition
		restricted := withSecurityProfile(f.documentUser(def),
			map[string][]string{"organization": {f.organization.String()}},
			map[string]*security.FieldPolicy{def.Key + ":read": {AllowedFields: []string{"*", "-payer_id", "-description"}}},
		)
		restricted = security.WithPolicyRules(restricted, []security.PolicyRule{
			&security_profile.PolicyRule{
				ID: id.New(), EntityName: def.Key,
				Expression: `doc.status == "cancelled"`, Effect: "deny", Actions: []string{"read"}, Enabled: true,
			},
		})
		full := getJSON(withTrace(restricted), documentPath(def)+"?limit=50&skipCount=true", 200)
		*trace = listTrace{}
		narrow := getJSON(withTrace(restricted), documentPath(def)+"?limit=50&skipCount=true&fields=number,payer,description", 200)

		// Denied payer_id & description must NOT be queried or resolved.
		require.Len(t, trace.queries, 1, "denied ref must not trigger reference query")
		pageSQL := strings.ToLower(trace.queries[0].SQL)
		require.NotContains(t, pageSQL, "payer_id")
		require.NotContains(t, pageSQL, "description")
		// Policy inputs (status for CEL, organization_id for RLS) were read in SQL, but MUST NOT leak into JSON!
		require.Contains(t, pageSQL, "status")
		require.Contains(t, pageSQL, "organization_id")

		fullItems := full["items"].([]any)
		narrowItems := narrow["items"].([]any)
		require.Len(t, narrowItems, len(fullItems))
		require.Len(t, narrowItems, 10, "12 total - 1 otherOrg (RLS) - 1 cancelled (CEL) = 10")
		for i := range fullItems {
			fullRow := fullItems[i].(map[string]any)
			narrowRow := narrowItems[i].(map[string]any)
			require.Equal(t, fullRow["id"], narrowRow["id"])
			require.Equal(t, fullRow["number"], narrowRow["number"])
			for _, leaked := range []string{"status", "organizationId", "organization", "payer", "payerId", "description"} {
				_, exists := narrowRow[leaked]
				require.False(t, exists, "policy/denied field %q must not leak into JSON", leaked)
			}
		}
	})

	// Row 5: NULL, 0, false, "", multi-scale money.
	t.Run("zero_values_nulls_and_multiscale_money", func(t *testing.T) {
		// Money field automatically includes currency display with decimalPlaces and exact minor units strings.
		*trace = listTrace{}
		cash := getJSON(withTrace(f.ctx), documentPath(cash_receipt.Definition)+"?limit=10&skipCount=true&orderBy=number&fields=number,amount", 200)
		cashItems := cash["items"].([]any)
		require.Len(t, cashItems, 2)
		row0 := cashItems[0].(map[string]any)
		require.Equal(t, "CR-JPY", row0["number"])
		require.Equal(t, "500", row0["amount"])
		curr0 := row0["currency"].(map[string]any)
		require.Equal(t, float64(0), curr0["decimalPlaces"])

		row1 := cashItems[1].(map[string]any)
		require.Equal(t, "CR-RUB", row1["number"])
		require.Equal(t, "12500", row1["amount"])
		curr1 := row1["currency"].(map[string]any)
		require.Equal(t, float64(2), curr1["decimalPlaces"])

		// Empty string & false preserved on catalog items when requested; absent when omitted.
		itemRes := getJSON(withTrace(f.ctx), "/catalog/items?limit=10&skipCount=true&fields=code,name,isFolder,article", 200)
		var foundChild map[string]any
		for _, raw := range itemRes["items"].([]any) {
			row := raw.(map[string]any)
			if row["id"] == childID.String() {
				foundChild = row
			}
		}
		require.NotNil(t, foundChild)
		codeVal, hasCode := foundChild["code"]
		require.True(t, hasCode, "empty code must stay present when requested")
		require.Equal(t, "", codeVal)
		folderVal, hasFolder := foundChild["isFolder"]
		require.True(t, hasFolder, "false isFolder must stay present when requested")
		require.Equal(t, false, folderVal)
		articleVal, hasArticle := foundChild["article"]
		require.True(t, hasArticle, "empty article must stay present when requested")
		require.Equal(t, "", articleVal)
		_, hasParent := foundChild["parentId"]
		require.False(t, hasParent, "unrequested parentId must be omitted")
	})

	// Row 6: Table part filter EXISTS works with narrow projection, zero line queries, requesting table part returns 400.
	t.Run("table_part_filter_without_loading_lines", func(t *testing.T) {
		partFilter := url.QueryEscape(fmt.Sprintf(`[{"field":"goods.item_id","operator":"eq","value":%q}]`, partID.String()))
		*trace = listTrace{}
		res := getJSON(withTrace(f.ctx), documentPath(customer_order.Definition)+"?limit=20&skipCount=true&fields=number,date&filter="+partFilter, 200)
		items := res["items"].([]any)
		require.Len(t, items, 3)
		require.Len(t, trace.queries, 1, "only 1 header query with EXISTS subquery")
		for _, raw := range items {
			_, hasGoods := raw.(map[string]any)["goods"]
			require.False(t, hasGoods)
		}
		getJSON(withTrace(f.ctx), documentPath(customer_order.Definition)+"?fields=goods", 400)
		getJSON(withTrace(f.ctx), documentPath(customer_order.Definition)+"?fields=goods.itemId", 400)
	})

	// Cursor pagination equivalence: first, after, before, around.
	t.Run("cursor_and_around_equivalence", func(t *testing.T) {
		base := documentPath(customer_order.Definition) + "?limit=4&skipCount=true"
		fullFirst := getJSON(f.ctx, base, 200)
		narrowFirst := getJSON(f.ctx, base+"&fields=number,date", 200)
		require.Equal(t, fullFirst["nextCursor"], narrowFirst["nextCursor"])
		require.Equal(t, extractIDs(fullFirst), extractIDs(narrowFirst))

		nextCursor := fullFirst["nextCursor"].(string)
		fullAfter := getJSON(f.ctx, base+"&after="+url.QueryEscape(nextCursor), 200)
		narrowAfter := getJSON(f.ctx, base+"&fields=number,date&after="+url.QueryEscape(nextCursor), 200)
		require.Equal(t, extractIDs(fullAfter), extractIDs(narrowAfter))

		prevCursor := fullAfter["prevCursor"].(string)
		fullBefore := getJSON(f.ctx, base+"&before="+url.QueryEscape(prevCursor), 200)
		narrowBefore := getJSON(f.ctx, base+"&fields=number,date&before="+url.QueryEscape(prevCursor), 200)
		require.Equal(t, extractIDs(fullBefore), extractIDs(narrowBefore))

		target := orderIDs[5].String()
		fullAround := getJSON(f.ctx, base+"&around="+target, 200)
		*trace = listTrace{}
		narrowAround := getJSON(withTrace(f.ctx), base+"&fields=number,date&around="+target, 200)
		require.Equal(t, extractIDs(fullAround), extractIDs(narrowAround))
		require.Equal(t, fullAround["targetIndex"], narrowAround["targetIndex"])
		for _, q := range trace.queries {
			require.NotContains(t, strings.ToLower(q.SQL), "description")
			require.NotContains(t, strings.ToLower(q.SQL), "attributes")
		}
	})

	// Row 8: Validation errors and manual handler explicit rejection.
	t.Run("validation_and_manual_handler_rejection", func(t *testing.T) {
		for _, bad := range []string{
			"?fields=",
			"?fields=nonexistent",
			"?fields=number,,date",
			"?fields=number&fields=date",
			"?fields=createdAt",
			"?fields=id;DROP",
			"?fields=id%3BDROP",
		} {
			body := getJSON(f.ctx, documentPath(customer_order.Definition)+bad, 400)
			require.NotContains(t, fmt.Sprint(body), "created_at", "error must not disclose internal column names")
		}
		// Manual registration rejects ?fields= explicitly.
		getJSON(f.ctx, "/catalog/integration-accounts?fields=name", 400)
		// Detail GET /:id still returns complete card with table parts!
		card := getJSON(f.ctx, documentPath(customer_order.Definition)+"/"+orderIDs[1].String(), 200)
		require.Contains(t, card, "goods")
		require.Equal(t, "Order note 2", card["description"])
	})
}

func extractIDs(body map[string]any) []string {
	raw := body["items"].([]any)
	ids := make([]string, len(raw))
	for i, item := range raw {
		ids[i] = item.(map[string]any)["id"].(string)
	}
	return ids
}

// TestListProjectionProfile measures Stage 6 full vs projected list reads on
// 120,000 orders and 120,000 items (opt-in via METAPUS_LIST_PROFILE=1).
func TestListProjectionProfile(t *testing.T) {
	if os.Getenv("METAPUS_LIST_PROFILE") != "1" {
		t.Skip("set METAPUS_LIST_PROFILE=1 to run 120k projection benchmark")
	}
	const n, runs = 120000, 56
	f := newStockFixture(t)
	ids := profileIDs(t, 2*n)
	f.exec(t, `INSERT INTO cat_items(id,code,name,deletion_mark,_deleted_at,attributes)
 SELECT uid,'P-'||i,'Item '||lpad((i/4)::text,6,'0'),i%13=0,CASE WHEN i%13=0 THEN now() END,jsonb_build_object('text',repeat('x',128))
 FROM unnest($1::text[]::uuid[]) WITH ORDINALITY AS seed(uid,i)`, ids[:n])
	f.exec(t, `INSERT INTO cat_counterparties(code,name)
 SELECT 'PARTY-'||i,'Customer '||i FROM generate_series(1,31) i`)
	f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,description,customer_id,organization_id,warehouse_id,currency_id,deletion_mark,_deleted_at,attributes,status,payer_id)
 SELECT uid,timestamptz '2025-01-01 00:00+00'+(i/2)*interval '10 minutes','DOC-'||i,repeat('x',256),$2,$3,$4,$5,i%13=0,
 CASE WHEN i%13=0 THEN now() END,jsonb_build_object('i',i),CASE WHEN i%3=0 THEN 'completed' ELSE 'open' END,
 CASE WHEN i%4=0 THEN party.id END
 FROM unnest($1::text[]::uuid[]) WITH ORDINALITY AS seed(uid,i)
 JOIN cat_counterparties party ON party.code='PARTY-'||(1+i%31) ORDER BY i`, ids[n:], f.supplier, f.organization, f.warehouse, f.currency)
	f.exec(t, "VACUUM ANALYZE doc_customer_orders")
	f.exec(t, "VACUUM ANALYZE cat_items")

	router := f.profileRouter(t)
	trace := new(listTrace)
	cfg := f.db.Pool.Config()
	cfg.ConnConfig.Tracer = trace
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(f.ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	traced := tenant.WithTxManager(sdktest.WithPool(f.ctx, pool), sdktest.NewTxManager(pool))

	var target string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT id FROM doc_customer_orders WHERE number=$1", fmt.Sprintf("DOC-%d", n/2)).Scan(&target))

	request := func(ctx context.Context, path string) (profileResponse, int, time.Duration) {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		start := time.Now()
		router.ServeHTTP(rec, req)
		elapsed := time.Since(start)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		var data profileResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		return data, rec.Body.Len(), elapsed
	}

	docBase := documentPath(customer_order.Definition) + "?limit=100&skipCount=true"
	mid, _, _ := request(f.ctx, docBase+"&around="+target)
	period := url.QueryEscape(`[{"field":"date","operator":"gte","value":"2025-01-02"},{"field":"date","operator":"lte","value":"2025-01-02"}]`)

	scenarios := []struct{ name, path string }{
		{"orders-full", docBase},
		{"orders-3col", docBase + "&fields=number,date,customer"},
		{"orders-0ref", docBase + "&fields=number,date,status"},
		{"around-full", docBase + "&around=" + target},
		{"around-3col", docBase + "&around=" + target + "&fields=number,date,customer"},
		{"after-full", docBase + "&after=" + url.QueryEscape(mid.NextCursor)},
		{"after-3col", docBase + "&after=" + url.QueryEscape(mid.NextCursor) + "&fields=number,date,customer"},
		{"before-full", docBase + "&before=" + url.QueryEscape(mid.PrevCursor)},
		{"before-3col", docBase + "&before=" + url.QueryEscape(mid.PrevCursor) + "&fields=number,date,customer"},
		{"period-full", docBase + "&filter=" + period},
		{"period-3col", docBase + "&filter=" + period + "&fields=number,date,customer"},
		{"items-full", "/catalog/items?limit=100&skipCount=true&orderBy=name"},
		{"items-3col", "/catalog/items?limit=100&skipCount=true&orderBy=name&fields=code,name,article"},
	}

	for _, sc := range scenarios {
		request(traced, sc.path)
		*trace = listTrace{}
		got, size, _ := request(traced, sc.path)
		require.Len(t, got.Items, 100)
		var pageCols int
		for _, q := range trace.queries {
			if strings.Contains(strings.ToLower(q.SQL), "__cursor_sort") {
				selectClause, _, _ := strings.Cut(strings.ToLower(q.SQL), " from ")
				pageCols = strings.Count(selectClause, ",") + 1
				break
			}
		}

		fresh, err := pgxpool.NewWithConfig(f.ctx, f.db.Pool.Config())
		require.NoError(t, err)
		defer fresh.Close()
		timed := tenant.WithTxManager(sdktest.WithPool(f.ctx, fresh), sdktest.NewTxManager(fresh))

		var times []time.Duration
		for i := range runs {
			res, _, elapsed := request(timed, sc.path)
			require.Equal(t, got.Items, res.Items)
			if i >= 6 {
				times = append(times, elapsed)
			}
		}
		slices.Sort(times)
		keys, _ := json.Marshal(got.Items)
		t.Logf("STAGE6 %-12s sql=%d cols=%2d bytes=%6d p50=%-10s p95=%-10s crc=%08x",
			sc.name, len(trace.queries), pageCols, size, times[24], times[47], crc32.ChecksumIEEE(keys))
	}
}

var _ = v1.RegisterCatalogRoutes
var _ = gin.TestMode
