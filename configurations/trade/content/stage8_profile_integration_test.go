//go:build integration

package content_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func profile8Percentiles(samples []time.Duration) (time.Duration, time.Duration) {
	slices.Sort(samples)
	return samples[(len(samples)-1)/2], samples[(len(samples)*95+99)/100-1]
}

func TestStage8DocumentProfile(t *testing.T) {
	if os.Getenv("METAPUS_STAGE8_PROFILE") != "1" {
		t.Skip("opt-in write profile")
	}
	f := newStockFixture(t)
	f.engine = posting.NewLockingEngine(postgres.NewDocLocker())
	f.movements = installTradePosting(t, f.ctx, f.reg, f.engine)
	router := f.priceTypeRouter(t)
	price := f.createPriceType(t, router, "Profile", f.currency, false)
	f.fundIssues(t)
	trace := new(listTrace)
	ctx := f.referencePool(t, f.ctx, trace)
	for _, locked := range []bool{false, true} {
		if locked {
			f.exec(t, "INSERT INTO sys_period_locks(locked_until) VALUES('2026-01-01')")
		}
		for _, def := range []entity.Definition{price_setting.Definition, customer_order.Definition, goods_receipt.Definition} {
			t.Run(fmt.Sprintf("%s/locked=%t", def.Key, locked), func(t *testing.T) {
				path := documentPath(def)
				prepare := func(number string) map[string]any {
					if def.Key == price_setting.Definition.Key {
						b := f.priceSettingBody(price)
						b["number"] = number
						return b
					}
					b := f.documentBody(def, number)
					b["organizationId"] = f.organization
					if def.Key == customer_order.Definition.Key {
						b["stateId"] = order_state.Working
					}
					return b
				}
				durations := map[string][]time.Duration{}
				counts := map[string]int{}
				stateReads := map[string]int{}
				partsReads := map[string]int{}
				for i := range 35 {
					body := prepare(fmt.Sprintf("P-%t-%d", locked, i))
					draft := callDocument(t, router, ctx, http.MethodPost, path, body, 201)
					record := path + "/" + draft["id"].(string)
					timed := func(name, method, path string, body map[string]any, status int) map[string]any {
						*trace = listTrace{}
						at := time.Now()
						result := callDocument(t, router, ctx, method, path, body, status)
						elapsed := time.Since(at)
						if i >= 5 {
							durations[name] = append(durations[name], elapsed)
							if i == 5 {
								counts[name] = len(trace.queries)
								for _, q := range trace.queries {
									sql := strings.ToLower(q.SQL)
									if strings.HasPrefix(sql, "select") && strings.Contains(sql, "from "+def.Table+" ") &&
										(strings.HasPrefix(sql, "select date") || strings.HasPrefix(sql, "select status") || strings.HasPrefix(sql, "select id, posted")) {
										stateReads[name]++
									}
									if strings.HasPrefix(sql, "select") && strings.Contains(sql, "from "+def.Table+"__") {
										partsReads[name]++
									}
								}
							}
						}
						return result
					}
					body["version"] = draft["version"]
					updated := timed("update", http.MethodPut, record, body, 200)
					require.Equal(t, false, updated["posted"])
					posted := timed("post", http.MethodPost, record+"/post", nil, 200)
					require.Equal(t, true, posted["posted"])
					body["version"] = posted["version"]
					reposted := timed("repost", http.MethodPut, record+"/repost", body, 200)
					require.Equal(t, true, reposted["posted"])
					unposted := timed("unpost", http.MethodPost, record+"/unpost", nil, 200)
					require.Equal(t, false, unposted["posted"])
					immediate := prepare(fmt.Sprintf("I-%t-%d", locked, i))
					immediate["postImmediately"] = true
					created := timed("post-save", http.MethodPost, path, immediate, 201)
					require.Equal(t, true, created["posted"])
					callDocument(t, router, ctx, http.MethodPost, path+"/"+created["id"].(string)+"/unpost", nil, 200)
				}
				for _, op := range []string{"update", "post", "repost", "unpost", "post-save"} {
					p50, p95 := profile8Percentiles(durations[op])
					t.Logf("write %s locked=%t op=%s SQL=%d state=%d parts=%d p50=%s p95=%s", def.Key, locked, op, counts[op], stateReads[op], partsReads[op], p50, p95)
				}
			})
		}
	}
}

// Deterministic history: 60 months, two products, two organizations and
// positive and negative movements. The owner tables and report handlers
// are the same ones a tenant uses.
func seedStage8History(t *testing.T, f *stockFixture, rows int) {
	other := f.addOrganization(t, "ORG-B")
	f.exec(t, `INSERT INTO reg_stock_movements(line_id,recorder_id,recorder_type,recorder_version,period,record_type,created_at,warehouse_id,item_id,customer_order_id,quantity)
 SELECT gen_random_uuid_v7(),gen_random_uuid_v7(),'GoodsReceipt',1,
 timestamptz '2021-01-01 00:00+00'+(i/($4/60))*interval '1 month'+(i%($4/60))*interval '4 minutes',
 CASE WHEN i%3=0 THEN 'expense' ELSE 'receipt' END,now(),$1,CASE WHEN i%2=0 THEN $2::uuid ELSE $3::uuid END,'00000000-0000-0000-0000-000000000000',100
 FROM generate_series(0,$4::int-1)i`, f.warehouse, f.oil, f.pads, rows)
	f.exec(t, `INSERT INTO reg_customer_settlements_movements(line_id,recorder_id,recorder_type,recorder_version,period,record_type,created_at,organization_id,counterparty_id,contract_id,currency_id,kind,settlement_document_type,settlement_document_id,amount)
 SELECT gen_random_uuid_v7(),gen_random_uuid_v7(),'GoodsIssue',1,
 timestamptz '2021-01-01 00:00+00'+(i/($5/60))*interval '1 month'+(i%($5/60))*interval '4 minutes',
 CASE WHEN i%3=0 THEN 'expense' ELSE 'receipt' END,now(),CASE WHEN i%2=0 THEN $1::uuid ELSE $2::uuid END,$3,'00000000-0000-0000-0000-000000000000',$4,'debt','','00000000-0000-0000-0000-000000000000',100
 FROM generate_series(0,$5::int-1)i`, f.organization, other, f.supplier, f.currency, rows)
	f.exec(t, "VACUUM ANALYZE reg_stock_movements")
	f.exec(t, "VACUUM ANALYZE reg_customer_settlements_movements")
}

func profileStage8History(t *testing.T, f *stockFixture, label string) {
	t.Helper()
	router := f.reportRouter(t)
	stockReader := f.reportReader("report:"+content.StockBalancesReport+":read", "register:stock:read")
	settlementsReader := withSecurityProfile(f.reportReader("report:"+content.CustomerSettlementsReport+":read", "register:customer_settlements:read"), map[string][]string{"organization": {f.organization.String()}}, nil)
	for _, months := range []int{1, 12, 60} {
		from := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, months-1, 0)
		at := from.AddDate(0, 0, 15)
		filter := map[string]any{schema.ParamFromDate: from.Format("2006-01-02"), schema.ParamToDate: at.AddDate(0, 0, -1).Format("2006-01-02")}
		scenarios := []struct {
			name string
			run  func(context.Context)
		}{
			{"stock-current", func(ctx context.Context) {
				rows, err := stock.Register.Balances(ctx, accumulation.Filter{"warehouse_id": f.warehouse})
				require.NoError(t, err)
				require.NotEmpty(t, rows)
			}},
			{"stock-turnover", func(ctx context.Context) {
				rows, err := stock.Register.Turnovers(ctx, from, at, accumulation.Filter{"warehouse_id": f.warehouse})
				require.NoError(t, err)
				require.NotEmpty(t, rows)
			}},
			{"stock-balance", func(ctx context.Context) {
				rows, err := stock.Register.BalancesAt(ctx, at, accumulation.Filter{"warehouse_id": f.warehouse})
				require.NoError(t, err)
				require.NotEmpty(t, rows)
			}},
			{"stock-report", func(ctx context.Context) {
				r := reportItems(t, callReport(t, router, stockReader, http.MethodPost, "/reports/"+content.StockBalancesReport, map[string]any{"select": []string{"item_id", "quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing"}, "filters": filter}, 200))
				require.NotEmpty(t, r)
			}},
			{"settlements-balance", func(ctx context.Context) {
				rows, err := customer_settlements.Register.BalancesAt(ctx, at, accumulation.Filter{"organization_id": f.organization})
				require.NoError(t, err)
				require.NotEmpty(t, rows)
			}},
			{"settlements-report", func(ctx context.Context) {
				r := reportItems(t, callReport(t, router, settlementsReader, http.MethodPost, "/reports/"+content.CustomerSettlementsReport, map[string]any{"select": []string{"organization_id", "currency_id", "amount"}, "filters": map[string]any{schema.ParamAsOfDate: at.AddDate(0, 0, -1).Format("2006-01-02")}}, 200))
				require.NotEmpty(t, r)
			}},
		}
		for _, sc := range scenarios {
			var samples []time.Duration
			for i := range 25 {
				start := time.Now()
				sc.run(f.ctx)
				elapsed := time.Since(start)
				if i >= 5 {
					samples = append(samples, elapsed)
				}
			}
			p50, p95 := profile8Percentiles(samples)
			t.Logf("history %s %s months=%d p50=%s p95=%s", label, sc.name, months, p50, p95)
		}
	}
}

func TestStage8HistoryProfile(t *testing.T) {
	if os.Getenv("METAPUS_STAGE8_PROFILE") != "1" {
		t.Skip("opt-in history profile")
	}
	f := newStockFixture(t)
	seedStage8History(t, f, 600000)
	profileStage8History(t, f, "fallback")
	profileStage8Plan(t, f, "fallback")
	started := time.Now()
	built := 0
	for {
		worked, err := sdktest.AdvanceMonthlyTotals(f.ctx, stock.Register, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		if !worked {
			break
		}
		built++
	}
	require.Equal(t, 60, built)
	t.Logf("history build months=%d elapsed=%s", built, time.Since(started))
	var checkpointBytes, movementBytes int64
	var checkpointRows int
	require.NoError(t, postgres.MustGetTxManager(f.ctx).GetQuerier(f.ctx).QueryRow(f.ctx, `SELECT pg_total_relation_size('reg_stock_months')+pg_total_relation_size('reg_stock_month_totals')+pg_total_relation_size('reg_stock_month_dirty'), pg_total_relation_size('reg_stock_movements'),(SELECT count(*) FROM reg_stock_month_totals)`).Scan(&checkpointBytes, &movementBytes, &checkpointRows))
	t.Logf("history storage checkpoint_rows=%d checkpoint_bytes=%d movement_bytes=%d", checkpointRows, checkpointBytes, movementBytes)
	profileStage8History(t, f, "after")
	profileStage8Plan(t, f, "after")
}

// Replay the actual historical query with both PostgreSQL plan modes. This
// keeps the EXPLAIN outside timed samples.
func profileStage8Plan(t *testing.T, f *stockFixture, label string) {
	t.Helper()
	trace := new(listTrace)
	ctx := f.referencePool(t, f.ctx, trace)
	_, err := stock.Register.BalancesAt(ctx, time.Date(2025, 12, 16, 0, 0, 0, 0, time.UTC), accumulation.Filter{"warehouse_id": f.warehouse})
	require.NoError(t, err)
	var page pgx.TraceQueryStartData
	for _, q := range trace.queries {
		if strings.Contains(q.SQL, "reg_stock_movements") {
			page = q
		}
	}
	require.NotEmpty(t, page.SQL)
	conn, err := f.db.Pool.Acquire(f.ctx)
	require.NoError(t, err)
	defer conn.Release()
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		_, err = conn.Exec(f.ctx, "SET plan_cache_mode = "+mode)
		require.NoError(t, err)
		_, err = conn.Exec(f.ctx, "PREPARE stage8_balance AS "+page.SQL)
		require.NoError(t, err)
		params := make([]string, len(page.Args))
		for i := range params {
			params[i] = fmt.Sprintf("$%d", i+1)
		}
		args := append([]any{pgx.QueryExecModeSimpleProtocol}, page.Args...)
		var raw []byte
		err = conn.QueryRow(f.ctx, "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) EXECUTE stage8_balance("+strings.Join(params, ",")+")", args...).Scan(&raw)
		require.NoError(t, err)
		var plans []struct {
			Plan      profilePlan `json:"Plan"`
			Execution float64     `json:"Execution Time"`
		}
		require.NoError(t, json.Unmarshal(raw, &plans))
		t.Logf("history plan %s %s %.3fms %+v", label, mode, plans[0].Execution, plans[0].Plan)
		_, err = conn.Exec(f.ctx, "DEALLOCATE stage8_balance; RESET plan_cache_mode")
		require.NoError(t, err)
	}
}

type observedDocumentLock struct {
	locker  posting.DocumentLocker
	entered chan struct{}
}

func (l observedDocumentLock) LockDocument(ctx context.Context, kind string, docID id.ID) error {
	select {
	case l.entered <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	return l.locker.LockDocument(ctx, kind, docID)
}

// Both requests read the same old document before the advisory lock. Only
// one version can commit; the losing transaction must roll back its reversal
// and replacement, including the checkpoint dirty event.
func TestStage8ConcurrentPosting(t *testing.T) {
	f := newStockFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	locker := postgres.NewDocLocker()
	signal := make(chan struct{}, 2)
	f.engine = posting.NewLockingEngine(observedDocumentLock{locker: locker, entered: signal})
	f.movements = installTradePosting(t, ctx, f.reg, f.engine)
	router := f.settlementRouter(t)
	body := f.documentBody(goods_receipt.Definition, "Concurrent receipt")
	body["organizationId"] = f.organization
	path := documentPath(goods_receipt.Definition)
	saved := callDocument(t, router, ctx, http.MethodPost, path, body, 201)
	docID := id.MustParse(saved["id"].(string))
	path += "/" + docID.String()
	results := make(chan int, 2)
	post := func(path string) {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path+"/post", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		results <- rec.Code
	}
	require.NoError(t, postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := locker.LockDocument(txCtx, goods_receipt.Definition.Name, docID); err != nil {
			return err
		}
		for range 2 {
			go post(path)
		}
		for range 2 {
			select {
			case <-signal:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}))
	var codes []int
	for range 2 {
		select {
		case code := <-results:
			codes = append(codes, code)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	require.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, codes)
	var count, version, dirty int
	var posted bool
	require.NoError(t, f.db.Pool.QueryRow(ctx, "SELECT posted,posted_version FROM doc_goods_receipts WHERE id=$1", docID).Scan(&posted, &version))
	require.True(t, posted)
	require.Equal(t, 1, version)
	require.NoError(t, f.db.Pool.QueryRow(ctx, "SELECT count(*) FROM reg_stock_movements WHERE recorder_id=$1", docID).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, f.db.Pool.QueryRow(ctx, "SELECT count(*) FROM reg_stock_month_dirty").Scan(&dirty))
	require.Equal(t, 1, dirty)
	require.Equal(t, pieces(1), f.stock(t, f.oil))
	// An ordinary update can commit while a posting waits on the advisory lock.
	// The posting then loses its optimistic version check, and a fresh retry
	// must use the changed parts.
	draftBody := f.documentBody(goods_receipt.Definition, "Concurrent edit")
	draftBody["organizationId"] = f.organization
	draft := callDocument(t, router, ctx, http.MethodPost, documentPath(goods_receipt.Definition), draftBody, 201)
	draftID := id.MustParse(draft["id"].(string))
	draftPath := documentPath(goods_receipt.Definition) + "/" + draftID.String()
	require.NoError(t, postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := locker.LockDocument(txCtx, goods_receipt.Definition.Name, draftID); err != nil {
			return err
		}
		go post(draftPath)
		select {
		case <-signal:
		case <-ctx.Done():
			return ctx.Err()
		}
		draftBody["version"] = draft["version"]
		draftBody["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 2, "price": "120", "amount": "240"}}
		callDocument(t, router, ctx, http.MethodPut, draftPath, draftBody, 200)
		return nil
	}))
	select {
	case code := <-results:
		require.Equal(t, http.StatusConflict, code)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Equal(t, pieces(1), f.stock(t, f.oil))
	require.NoError(t, f.db.Pool.QueryRow(ctx, "SELECT count(*) FROM reg_stock_month_dirty").Scan(&dirty))
	require.Equal(t, 1, dirty)
	callDocument(t, router, ctx, http.MethodPost, draftPath+"/post", nil, 200)
	require.Equal(t, pieces(3), f.stock(t, f.oil))

}

func TestStage8StoredAndSubmittedPeriodLock(t *testing.T) {
	f := newStockFixture(t)
	router := f.settlementRouter(t)
	path := documentPath(goods_receipt.Definition)
	closed := f.documentBody(goods_receipt.Definition, "Closed period")
	closed["date"] = "2026-01-15T10:00:00Z"
	closed["organizationId"] = f.organization
	draft1 := callDocument(t, router, f.ctx, http.MethodPost, path, closed, 201)
	open := f.documentBody(goods_receipt.Definition, "Open period")
	open["date"] = "2026-03-15T10:00:00Z"
	open["organizationId"] = f.organization
	draft2 := callDocument(t, router, f.ctx, http.MethodPost, path, open, 201)
	f.exec(t, "INSERT INTO sys_period_locks(locked_until) VALUES('2026-02-01')")
	ctx := f.reportReader("document:goods_receipt:read", "document:goods_receipt:update")
	for _, scenario := range []struct {
		body  map[string]any
		draft map[string]any
		date  string
	}{{closed, draft1, "2026-04-15T10:00:00Z"}, {open, draft2, "2026-01-15T10:00:00Z"}} {
		scenario.body["version"] = scenario.draft["version"]
		scenario.body["date"] = scenario.date
		response := callDocument(t, router, ctx, http.MethodPut, path+"/"+scenario.draft["id"].(string), scenario.body, http.StatusUnprocessableEntity)
		require.Equal(t, "PERIOD_CLOSED", response["code"])
	}
}
