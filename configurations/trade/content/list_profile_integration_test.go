//go:build integration

package content_test

import (
	"compress/gzip"
	"context"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

// The trace pool is single-connection and used synchronously, outside timing.
// Bind values stay in memory only, to replay the actual page through PREPARE.
type listTrace struct {
	queries         []pgx.TraceQueryStartData
	batches, copies int
}

func (r *listTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if len(q.Args) > 0 {
		if _, ok := q.Args[0].(pgx.QueryExecMode); ok {
			q.Args = q.Args[1:]
		}
	}
	r.queries = append(r.queries, q)
	return ctx
}
func (*listTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (r *listTrace) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	r.batches++
	return ctx
}
func (r *listTrace) TraceBatchQuery(_ context.Context, _ *pgx.Conn, q pgx.TraceBatchQueryData) {
	r.queries = append(r.queries, pgx.TraceQueryStartData{SQL: q.SQL, Args: q.Args})
}
func (*listTrace) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}
func (r *listTrace) TraceCopyFromStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceCopyFromStartData) context.Context {
	r.copies++
	return ctx
}
func (*listTrace) TraceCopyFromEnd(context.Context, *pgx.Conn, pgx.TraceCopyFromEndData) {}

func (r *listTrace) profile(t *testing.T, f *stockFixture, name string, large bool) {
	counts := map[string]int{}
	var page pgx.TraceQueryStartData
	for _, q := range r.queries {
		sql := strings.ToLower(q.SQL)
		switch {
		case strings.Contains(sql, "pg_attribute"):
			counts["sort"]++
		case strings.Contains(sql, "sys_settings"):
			counts["settings"]++
		case strings.Contains(sql, "count("):
			counts["count"]++
		case strings.Contains(sql, "__cursor_sort"):
			counts["page"]++
			page = q
		case strings.Contains(sql, "auth_"), strings.Contains(sql, "sys_roles"):
			counts["authorization"]++
		case strings.Contains(sql, "__"):
			counts["extension"]++
		case strings.Contains(sql, "from cat_"):
			counts["references"]++
		default:
			counts["other"]++
		}
	}
	t.Logf("%s SQL=%d batches=%d copy=%d %v", name, len(r.queries), r.batches, r.copies, counts)
	require.NotEmpty(t, page.SQL)
	if !strings.HasSuffix(name, "-count") {
		require.Zero(t, counts["count"])
	}
	if !strings.HasPrefix(name, "period") {
		require.Zero(t, counts["settings"])
	}
	if !large {
		require.Zero(t, counts["sort"], "warm page should reuse physical metadata")
		if strings.HasPrefix(name, "period") {
			require.Equal(t, 1, counts["settings"])
		}
		return
	}
	conn, err := f.db.Pool.Acquire(f.ctx)
	require.NoError(t, err)
	defer conn.Release()
	for _, mode := range []string{"auto", "force_custom_plan", "force_generic_plan"} {
		_, err = conn.Exec(f.ctx, "SET plan_cache_mode = "+mode)
		require.NoError(t, err)
		_, err = conn.Exec(f.ctx, "PREPARE list_page AS "+page.SQL)
		require.NoError(t, err)
		params := make([]string, len(page.Args))
		for i := range params {
			params[i] = fmt.Sprintf("$%d", i+1)
		}
		args := append([]any{pgx.QueryExecModeSimpleProtocol}, page.Args...)
		suffix := ""
		if len(params) > 0 {
			suffix = "(" + strings.Join(params, ",") + ")"
		}
		var plan []byte
		err = conn.QueryRow(f.ctx, "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) EXECUTE list_page"+suffix, args...).Scan(&plan)
		require.NoError(t, err)
		var plans []struct {
			Plan profilePlan `json:"Plan"`
		}
		require.NoError(t, json.Unmarshal(plan, &plans))
		t.Logf("%s %s %+v", name, mode, plans[0].Plan)
		_, err = conn.Exec(f.ctx, "DEALLOCATE list_page; RESET plan_cache_mode")
		require.NoError(t, err)
	}
}

type profilePlan struct {
	Node     string        `json:"Node Type"`
	Index    string        `json:"Index Name"`
	Rows     int           `json:"Actual Rows"`
	Loops    int           `json:"Actual Loops"`
	Removed  int           `json:"Rows Removed by Filter"`
	Hits     int           `json:"Shared Hit Blocks"`
	Reads    int           `json:"Shared Read Blocks"`
	Children []profilePlan `json:"Plans"`
}

type profileResponse struct {
	Items []struct {
		ID     string `json:"id"`
		Number string `json:"number"`
		Code   string `json:"code"`
	} `json:"items"`
	NextCursor string `json:"nextCursor"`
	HasMore    bool   `json:"hasMore"`
	PrevCursor string `json:"prevCursor"`
}

// An optional file allows two independent builds to use identical UUIDs and
// tie breaks. It contains synthetic identifiers only and is never overwritten.
func profileIDs(t *testing.T, n int) []string {
	t.Helper()
	file := os.Getenv("METAPUS_LIST_PROFILE_IDS")
	if file != "" {
		data, err := os.ReadFile(file)
		if err == nil {
			ids := strings.Fields(string(data))
			require.Len(t, ids, n)
			return ids
		}
		require.True(t, os.IsNotExist(err))
	}
	ids := make([]string, n)
	for i := range ids {
		ids[i] = id.New().String()
	}
	if file != "" {
		out, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		require.NoError(t, err)
		_, err = out.WriteString(strings.Join(ids, "\n"))
		require.NoError(t, err)
		require.NoError(t, out.Close())
	}
	return ids
}

// The large profile is opt-in. The small variant exercises the same HTTP handlers
// without making CI depend on machine speed.
func TestListProfile(t *testing.T) {
	large := os.Getenv("METAPUS_LIST_PROFILE") == "1"
	n, runs := 1200, 1
	if large {
		n, runs = 120000, 56
	}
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
	firstPage := documentPath(customer_order.Definition) + "?limit=100"
	snapshotPath := firstPage
	if os.Getenv("METAPUS_LIST_PROFILE_SKIP_COUNT") == "1" {
		snapshotPath += "&skipCount=true"
	}
	snapshot := os.Getenv("METAPUS_LIST_PROFILE_PAGE")
	request := func(ctx context.Context, path string) (profileResponse, int, time.Duration) {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		start := time.Now()
		router.ServeHTTP(rec, req)
		elapsed := time.Since(start)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		if large && path == snapshotPath && snapshot != "" {
			// Export only this synthetic response for the matching browser build.
			file, err := os.OpenFile(snapshot, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
			require.NoError(t, err)
			_, err = file.Write(rec.Body.Bytes())
			require.NoError(t, err)
			require.NoError(t, file.Close())
			snapshot = ""
		}
		var data profileResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		return data, rec.Body.Len(), elapsed
	}
	doc := firstPage + "&skipCount=true"
	var target string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT id FROM doc_customer_orders WHERE number=$1", fmt.Sprintf("DOC-%d", n/2)).Scan(&target))
	mid, _, _ := request(f.ctx, doc+"&around="+target)
	require.NotEmpty(t, mid.PrevCursor)
	require.NotEmpty(t, mid.NextCursor)
	if !large {
		var indexes int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(DISTINCT tablename) FROM pg_indexes
            WHERE schemaname=current_schema() AND indexname='idx_'||tablename||'_keyset'
              AND indexdef NOT LIKE '% WHERE %'
              AND ((tablename IN ('cat_items','cat_warehouses','cat_customer_order_states',
                    'cat_price_types','cat_cash_desks','cat_bank_accounts')
                    AND indexdef LIKE '% USING btree (name, id)')
                OR (tablename IN ('doc_customer_orders','doc_goods_receipts','doc_goods_issues',
                    'doc_price_settings','doc_month_closings','doc_cash_receipts',
                    'doc_cash_payments','doc_bank_receipts','doc_bank_payments')
                    AND indexdef LIKE '% USING btree (date, id)'))`).Scan(&indexes))
		require.Equal(t, 15, indexes)
	}
	period := url.QueryEscape(`[{"field":"date","operator":"gte","value":"2025-01-02"},{"field":"date","operator":"lte","value":"2025-01-02"}]`)
	for _, s := range []struct{ name, path string }{
		{"orders-count", firstPage},
		{"items-count", "/catalog/items?limit=100&orderBy=name"},
		{"period-count", firstPage + "&filter=" + period},
		{"orders", doc},
		{"around", doc + "&around=" + target},
		{"ascending", doc + "&orderBy=date"},
		{"deleted", doc + "&includeDeleted=true"},
		{"period", doc + "&filter=" + period},
		{"after", doc + "&after=" + url.QueryEscape(mid.NextCursor)},
		{"before", doc + "&before=" + url.QueryEscape(mid.PrevCursor)},
		{"items", "/catalog/items?limit=100&skipCount=true&orderBy=name"},
		{"picker-short", "/catalog/items?limit=20&orderBy=name&search=I&skipCount=true"},
		{"picker-common", "/catalog/items?limit=20&orderBy=name&search=Item&skipCount=true"},
		{"picker-code", fmt.Sprintf("/catalog/items?limit=20&orderBy=name&search=P-%d&skipCount=true", n-1)},
		{"picker-multi", "/catalog/items?limit=20&orderBy=name&search=Item%20000250&skipCount=true"},
		{"picker-doc-rare", documentPath(customer_order.Definition) + fmt.Sprintf("?limit=20&search=%d&skipCount=true", n-1)},
		{"picker-doc-common", documentPath(customer_order.Definition) + "?limit=20&search=DOC&skipCount=true"},
		{"picker-doc-short", documentPath(customer_order.Definition) + "?limit=20&search=OC&skipCount=true"},
		{"picker-rare-count", "/catalog/items?limit=20&orderBy=name&search=000250"},
		{"picker-rare", "/catalog/items?limit=20&orderBy=name&search=000250&skipCount=true"},
		{"picker-count", "/catalog/items?limit=5&orderBy=name"},
		{"picker", "/catalog/items?limit=5&orderBy=name&skipCount=true"},
		{"picker-doc", documentPath(customer_order.Definition) + "?limit=20&skipCount=true"},
		{"picker-items", "/catalog/items?limit=20&skipCount=true"},
		{"lookup-short", "/catalog/items/lookup?limit=20&orderBy=name&search=I"},
		{"lookup-rare", "/catalog/items/lookup?limit=20&orderBy=name&search=000250"},
		{"lookup", "/catalog/items/lookup?limit=5&orderBy=name"},
		{"lookup-doc", documentPath(customer_order.Definition) + "/lookup?limit=20"},
		{"lookup-items", "/catalog/items/lookup?limit=20"},
	} {
		request(traced, s.path)
		*trace = listTrace{}
		got, size, _ := request(traced, s.path)
		require.NotEmpty(t, got.Items)
		if strings.HasPrefix(s.name, "lookup") {
			require.Len(t, trace.queries, 1)
			require.NotContains(t, trace.queries[0].SQL, "attributes")
		} else if !strings.Contains(s.name, "picker") {
			require.Len(t, got.Items, 100)
		}
		trace.profile(t, f, s.name, large)
		timed := f.ctx
		if large {
			fresh, err := pgxpool.NewWithConfig(f.ctx, f.db.Pool.Config())
			require.NoError(t, err)
			defer fresh.Close()
			timed = tenant.WithTxManager(sdktest.WithPool(f.ctx, fresh), sdktest.NewTxManager(fresh))
		}

		var times []time.Duration
		for i := range runs {
			result, _, elapsed := request(timed, s.path)
			require.Equal(t, got.Items, result.Items)
			if i == 0 {
				keys, err := json.Marshal(got.Items)
				require.NoError(t, err)
				t.Logf("%s first=%s bytes=%d rows=%d orderedKeys=%08x", s.name, elapsed, size, len(got.Items), crc32.ChecksumIEEE(keys))
			}
			if i >= 6 {
				times = append(times, elapsed)
			}
		}
		if large {
			slices.Sort(times)
			t.Logf("%s p50=%s p95=%s", s.name, times[24], times[47])
		}
	}

	if large {
		var times []time.Duration
		for i := range runs {
			req := httptest.NewRequestWithContext(f.ctx, http.MethodGet, documentPath(customer_order.Definition)+"/count", nil)
			rec := httptest.NewRecorder()
			start := time.Now()
			router.ServeHTTP(rec, req)
			elapsed := time.Since(start)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.JSONEq(t, fmt.Sprintf(`{"totalCount":%d}`, n-n/13), rec.Body.String())
			if i >= 6 {
				times = append(times, elapsed)
			}
		}
		slices.Sort(times)
		t.Logf("standalone-count p50=%s p95=%s", times[24], times[47])
	}

	// Walk tied keys all the way through and compare the IDs with a single
	// reference sort. The small fixture keeps this inexpensive on CI.
	if !large {
		const ordersSQL = "SELECT array_agg(id::text ORDER BY date DESC,id DESC) FROM doc_customer_orders WHERE NOT deletion_mark"
		const itemsSQL = "SELECT array_agg(id::text ORDER BY name,id) FROM cat_items WHERE NOT deletion_mark"
		for _, tc := range []struct{ path, sql string }{
			{doc, ordersSQL},
			{documentPath(customer_order.Definition) + "/lookup?limit=37", ordersSQL},
			{"/catalog/items?limit=100&skipCount=true&orderBy=name", itemsSQL},
			{"/catalog/items/lookup?limit=37&orderBy=name", itemsSQL},
		} {
			var want, got []string
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, tc.sql).Scan(&want))
			path := tc.path
			for {
				result, _, _ := request(f.ctx, path)
				require.NotEmpty(t, result.Items)
				for _, item := range result.Items {
					got = append(got, item.ID)
				}
				require.LessOrEqual(t, len(got), len(want))
				if !result.HasMore {
					break
				}
				path = tc.path + "&after=" + url.QueryEscape(result.NextCursor)
			}
			require.Equal(t, want, got)
		}
	}
}

func (f *stockFixture) profileRouter(t *testing.T) *gin.Engine {
	t.Helper()
	router := f.settlementRouter(t)
	deps, _ := f.documentDeps(t)
	for _, cat := range f.reg.Catalogs() {
		if cat.RoutePrefix() == "items" {
			v1.RegisterCatalogRoutes(router.Group("/catalog/items"), cat.Build(v1.CatalogDeps{BaseHandler: deps.BaseHandler, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine}), cat.Permission())
		}
	}
	return router
}

// Hold the actual items SELECT behind a lock, cancel over TCP, then verify
// both the end of the HTTP handler and the recovery of the one-slot pool.
func TestPickerHTTPCancellation(t *testing.T) {
	t.Run("list", func(t *testing.T) { checkPickerCancellation(t, "/catalog/items?limit=5&orderBy=name&skipCount=true") })
	t.Run("lookup", func(t *testing.T) { checkPickerCancellation(t, "/catalog/items/lookup?limit=5&orderBy=name") })
}

func checkPickerCancellation(t *testing.T, path string) {
	f := newStockFixture(t)
	cfg := f.db.Pool.Config()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(f.ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	router := f.profileRouter(t)
	done := make(chan struct{}, 2)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { done <- struct{}{} }()
		router.ServeHTTP(w, r)
	}))
	bound := tenant.WithTxManager(sdktest.WithPool(f.ctx, pool), sdktest.NewTxManager(pool))
	server.Config.BaseContext = func(net.Listener) context.Context { return bound }
	server.Start()
	defer server.Close()
	endpoint := server.URL + path
	get := func(ctx context.Context) error {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if e != nil {
			return e
		}
		res, e := server.Client().Do(req)
		if e != nil {
			return e
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("list status %d", res.StatusCode)
		}
		return nil
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	require.NoError(t, get(ctx))
	<-done
	initial := pool.Stat()
	lock, err := f.db.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = lock.Rollback(f.ctx) }()
	_, err = lock.Exec(ctx, "LOCK TABLE cat_items IN ACCESS EXCLUSIVE MODE")
	require.NoError(t, err)
	waiting := func() bool {
		var blocked bool
		err := f.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1::integer=ANY(pg_blocking_pids(pid)))`, int64(lock.Conn().PgConn().PID())).Scan(&blocked)
		return err == nil && blocked
	}
	request, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- get(request) }()
	require.Eventually(t, waiting, 4*time.Second, 10*time.Millisecond)
	cancel()
	require.ErrorIs(t, <-result, context.Canceled)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("handler did not stop after disconnect")
	}
	stillWaiting := waiting()
	require.NoError(t, lock.Rollback(ctx))
	require.NoError(t, get(ctx))
	final := pool.Stat()
	t.Logf("blocked after handler=%v new connections=%d cancelled acquires=%d", stillWaiting, final.NewConnsCount()-initial.NewConnsCount(), final.CanceledAcquireCount()-initial.CanceledAcquireCount())
}

// Two records of the same physical page are denied. A client must be able
// to reach later permitted rows without exposing a different organization.
func TestListProfileRestrictedPages(t *testing.T) {
	f := newStockFixture(t)
	other := f.addOrganization(t, "ORG-OTHER")
	f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,customer_id,organization_id,warehouse_id,currency_id)
 SELECT gen_random_uuid_v7(),timestamptz '2025-01-01 00:00+00'+i*interval '1 minute','S-'||i,$1,
 CASE WHEN i=7 THEN $2::uuid ELSE $3::uuid END,$4,$5 FROM generate_series(1,7) i`, f.supplier, other, f.organization, f.warehouse, f.currency)
	def := customer_order.Definition
	ctx := withSecurityProfile(f.documentUser(def), map[string][]string{"organization": {f.organization.String()}}, map[string]*security.FieldPolicy{
		def.Key + ":read": {AllowedFields: []string{"*", "-description"}},
	})
	ctx = security.WithPolicyRules(ctx, []security.PolicyRule{
		&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Expression: `doc.number in ["S-3","S-4"]`, Effect: "deny", Actions: []string{"read"}, Enabled: true},
	})
	router := f.profileRouter(t)
	base := documentPath(def) + "?limit=2&skipCount=true"
	path := base
	var numbers []string
	for i := range 5 {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		var page profileResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
		t.Logf("page %d visible=%d more=%t", i+1, len(page.Items), page.HasMore)
		for _, item := range page.Items {
			numbers = append(numbers, item.Number)
		}
		if !page.HasMore {
			break
		}
		require.NotEmpty(t, page.NextCursor)
		path = base + "&after=" + url.QueryEscape(page.NextCursor)
	}
	require.Equal(t, []string{"S-6", "S-5", "S-2", "S-1"}, numbers)
}

func TestListCompressionHTTP(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `INSERT INTO cat_items(code,name,attributes) SELECT 'COMP-'||i,'Compression item '||i,jsonb_build_object('text',repeat('x',256)) FROM generate_series(1,100)i`)
	router := f.profileRouter(t)
	get := func(path, encoding string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(f.ctx, http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", encoding)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return rec
	}
	const path = "/catalog/items?limit=100&skipCount=true"
	plain := get(path, "identity")
	compressed := get(path, "gzip")
	require.Equal(t, "gzip", compressed.Header().Get("Content-Encoding"))
	require.Contains(t, compressed.Header().Get("Vary"), "Accept-Encoding")
	zr, err := gzip.NewReader(compressed.Body)
	require.NoError(t, err)
	body, err := io.ReadAll(zr)
	require.NoError(t, err)
	require.NoError(t, zr.Close())
	require.JSONEq(t, plain.Body.String(), string(body))
	require.Empty(t, get(path+"&search=Compression", "gzip").Header().Get("Content-Encoding"))
	require.Empty(t, get(path+"&filter="+url.QueryEscape(`[{"field":"name","operator":"contains","value":"Compression"}]`), "gzip").Header().Get("Content-Encoding"))
	require.Empty(t, get("/catalog/items?limit=1&skipCount=true", "gzip").Header().Get("Content-Encoding"))
}
