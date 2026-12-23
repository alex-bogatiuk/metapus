//go:build integration

package content_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest/txtest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func (f *stockFixture) referencePool(t *testing.T, ctx context.Context, trace *listTrace) context.Context {
	t.Helper()
	cfg := f.db.Pool.Config()
	cfg.MaxConns = 2
	if trace != nil {
		cfg.MaxConns = 1
		cfg.ConnConfig.Tracer = trace
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return txtest.WithTxManager(sdktest.WithPool(ctx, pool), sdktest.NewTxManager(pool))
}

// Exercise two references to the same table, each with a distinct ID per row.
func TestOrderReferenceProfile(t *testing.T) {
	if os.Getenv("METAPUS_LIST_PROFILE") != "1" {
		t.Skip("opt-in PostgreSQL and HTTP profile")
	}
	f := newStockFixture(t)
	f.exec(t, `INSERT INTO cat_counterparties(code,name,attributes)
 SELECT 'REF-'||i,'Partner '||i,jsonb_build_object('text',repeat('x',4096)) FROM generate_series(1,200) i`)
	f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,customer_id,payer_id,organization_id,warehouse_id,currency_id)
 SELECT gen_random_uuid_v7(),timestamptz '2025-01-01 00:00+00'+i*interval '1 minute','S-'||i,a.id,b.id,$1,$2,$3 FROM generate_series(1,100) i
 JOIN cat_counterparties a ON a.code='REF-'||i JOIN cat_counterparties b ON b.code='REF-'||(i+100)`, f.organization, f.warehouse, f.currency)
	router := f.profileRouter(t)
	def := customer_order.Definition
	path := documentPath(def) + "?limit=100&skipCount=true"
	user := f.documentUser(def)
	for _, masked := range []bool{false, true} {
		ctx := user
		if masked {
			ctx = withSecurityProfile(user, nil, map[string]*security.FieldPolicy{def.Key + ":read": {AllowedFields: []string{"*", "-payer_id"}}})
		}
		get := func(ctx context.Context) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
			return rec
		}
		trace := new(listTrace)
		traced := f.referencePool(t, ctx, trace)
		require.Equal(t, 200, get(traced).Code)
		*trace = listTrace{}
		sample := get(traced)
		require.Equal(t, 200, sample.Code)
		require.Equal(t, 100, strings.Count(sample.Body.String(), `"customer":`))
		ids, cols := 0, 0
		for _, q := range trace.queries {
			if strings.Contains(q.SQL, " FROM cat_counterparties ") {
				selectList, _, _ := strings.Cut(q.SQL, " FROM ")
				cols = 1 + strings.Count(selectList, ",")
				ids = len(q.Args[len(q.Args)-1].([]id.ID))
			}
		}
		t.Logf("masked=%t bytes=%d SQL=%d batches=%d partnerIDs=%d partnerCols=%d", masked, sample.Body.Len(), len(trace.queries), trace.batches, ids, cols)
		timed := f.referencePool(t, ctx, nil)
		for _, workers := range []int{1, 4} {
			for range 5 {
				require.Equal(t, 200, get(timed).Code)
			}
			runtime.GC()
			var start, end runtime.MemStats
			runtime.ReadMemStats(&start)
			times := make([]time.Duration, 50*workers)
			var wg sync.WaitGroup
			for w := range workers {
				wg.Go(func() {
					for i := range 50 {
						now := time.Now()
						rec := get(timed)
						times[w*50+i] = time.Since(now)
						if rec.Code != 200 || rec.Body.Len() != sample.Body.Len() {
							t.Errorf("unexpected response %d, %d bytes", rec.Code, rec.Body.Len())
							return
						}
					}
				})
			}
			wg.Wait()
			runtime.ReadMemStats(&end)
			slices.Sort(times)
			t.Logf("masked=%t workers=%d p50=%s p95=%s alloc/req=%d", masked, workers, times[len(times)/2-1], times[(95*len(times)+99)/100-1], (end.TotalAlloc-start.TotalAlloc)/uint64(len(times)))
		}
	}
}

func TestOrderReferenceMasking(t *testing.T) {
	f := newStockFixture(t)
	customer, payer := f.addCounterparty(t, "PublicBuyer"), f.addCounterparty(t, "HiddenPayer")
	f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,customer_id,payer_id,organization_id,warehouse_id,currency_id)
 SELECT gen_random_uuid_v7(),now(),'S-'||i,$1,$2,$3,$4,$5 FROM generate_series(1,2) i`, customer, payer, f.organization, f.warehouse, f.currency)
	router := f.profileRouter(t)
	def := customer_order.Definition
	trace := new(listTrace)
	ctx := f.referencePool(t, f.documentUser(def), trace)
	ctx = withSecurityProfile(ctx, nil, map[string]*security.FieldPolicy{def.Key + ":read": {AllowedFields: []string{"*", "-payer_id"}}})
	for _, denied := range []bool{false, true} {
		if denied {
			ctx = appctx.WithUser(ctx, &appctx.UserContext{UserID: id.New().String(), Permissions: []string{def.Permission() + ":read"}})
		}
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			path, body := documentPath(def), ""
			if method == http.MethodPost {
				path += "/export-list"
				body = `{"columns":[{"key":"customerId","label":"Buyer"},{"key":"payerId","label":"Payer"}]}`
			}
			req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			*trace = listTrace{}
			router.ServeHTTP(rec, req)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			var ids []id.ID
			for _, q := range trace.queries {
				if strings.Contains(q.SQL, " FROM cat_counterparties ") {
					require.NotContains(t, q.SQL, "attributes")
					ids = append(ids, q.Args[len(q.Args)-1].([]id.ID)...)
				}
			}
			text := rec.Body.String()
			if method == http.MethodPost {
				book, err := excelize.OpenReader(rec.Body)
				require.NoError(t, err)
				rows, err := book.GetRows(book.GetSheetName(0))
				require.NoError(t, err)
				require.NoError(t, book.Close())
				text = fmt.Sprint(rows)
			} else {
				require.NotContains(t, text, `"payer":`)
			}
			require.NotContains(t, text, "HiddenPayer")
			require.NotContains(t, text, payer.String())
			if denied {
				require.Empty(t, ids)
				require.NotContains(t, text, "PublicBuyer")
			} else {
				require.Equal(t, []id.ID{customer}, ids)
				require.Equal(t, 1, trace.batches)
				require.Contains(t, text, "PublicBuyer")
			}
		}
	}
}
