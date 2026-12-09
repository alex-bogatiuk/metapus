//go:build integration

package content_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

func (f *stockFixture) installPriceTypeGates(t *testing.T) {
	t.Helper()
	f.exec(t, `
		CREATE FUNCTION test_pause_price_type_queue() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock(hashtext('test_price_type_queue'));
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER test_pause_price_type_queue BEFORE UPDATE ON cat_price_types
			FOR EACH ROW WHEN (NEW.name = 'gate price' AND OLD.name <> NEW.name)
			EXECUTE FUNCTION test_pause_price_type_queue();
		CREATE TRIGGER test_pause_contract_queue BEFORE INSERT ON cat_contracts
			FOR EACH ROW WHEN (NEW.code IN ('GATE', 'GATE-MARK'))
			EXECUTE FUNCTION test_pause_price_type_queue();
	`)
}

func (f *stockFixture) holdPriceTypeGate(t *testing.T, ctx context.Context) (release func(), pid int) {
	t.Helper()
	gate, err := f.db.Pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = gate.Rollback(context.Background()) })
	require.NoError(t, gate.QueryRow(ctx, `
		SELECT pg_backend_pid() FROM pg_advisory_xact_lock(hashtext('test_price_type_queue'))
	`).Scan(&pid))
	return func() { require.NoError(t, gate.Commit(ctx)) }, pid
}

type priceTypeWait struct {
	pid         int
	event       string
	query       string
	catalogMode string
}

func (f *stockFixture) waitForPriceTypeBlocker(t *testing.T, ctx context.Context, blocker int) priceTypeWait {
	t.Helper()
	var wait priceTypeWait
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		err := f.db.Pool.QueryRow(ctx, `
			SELECT a.pid, a.wait_event, a.query, COALESCE((
				SELECT l.mode FROM pg_locks l
				WHERE l.pid = a.pid AND l.locktype = 'advisory'
					AND l.classid = 1296587090 AND l.objid = 'cat_price_types'::regclass
					AND l.objsubid = 2 AND NOT l.granted
			), '')
			FROM pg_stat_activity a
			WHERE a.datname = current_database() AND a.wait_event_type = 'Lock'
				AND $1 = ANY(pg_blocking_pids(a.pid))
		`, blocker).Scan(&wait.pid, &wait.event, &wait.query, &wait.catalogMode)
		require.NoError(c, err, "waiting for request blocked by PID %d", blocker)
	}, 4*time.Second, 15*time.Millisecond)
	return wait
}

func startPriceTypeRequests(t *testing.T, ctx context.Context, router *gin.Engine) func(string, string, map[string]any) <-chan *httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	var requests sync.WaitGroup
	t.Cleanup(func() {
		cancel()
		requests.Wait()
	})
	return func(method, path string, body map[string]any) <-chan *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		done := make(chan *httptest.ResponseRecorder, 1)
		requests.Go(func() {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			done <- rec
		})
		return done
	}
}

func priceTypeResponse(t *testing.T, done <-chan *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	select {
	case rec := <-done:
		require.Equal(t, status, rec.Code, rec.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body
	case <-time.After(12 * time.Second):
		t.Fatal("request did not complete")
		return nil
	}
}

func tradeImportBody(contents string, mapping map[string]string) map[string]any {
	return map[string]any{
		"fileName": "import.csv", "content": base64.StdEncoding.EncodeToString([]byte(contents)),
		"mapping": mapping, "matchByCode": true,
	}
}

func requireTradeImportApplied(t *testing.T, done <-chan *httptest.ResponseRecorder, created, updated int) {
	t.Helper()
	body := priceTypeResponse(t, done, 200)
	require.Equal(t, true, body["applied"], body)
	require.Empty(t, body["errors"])
	require.Equal(t, float64(created), body["created"])
	require.Equal(t, float64(updated), body["updated"])
}

func TestPriceTypeImportsQueue(t *testing.T) {
	const priceImport = _priceTypesPath + "/import"
	const contractImport = _contractsPath + "/import"
	priceFile := func(rows string) map[string]any {
		return tradeImportBody("Code;Name;Currency;Main\n"+rows,
			map[string]string{"Code": "code", "Name": "name", "Currency": "currencyId", "Main": "isMain"})
	}
	setup := func(t *testing.T, main bool) (*stockFixture, *gin.Engine, id.ID, map[string]any, map[string]any) {
		t.Helper()
		f := newStockFixture(t)
		router, _ := f.contractPriceRouter(t)
		usd := f.addCurrency(t)
		a := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath, map[string]any{
			"code": "A", "name": "A", "currencyId": f.currency, "isMain": main,
		}, 201)
		b := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath, map[string]any{
			"code": "B", "name": "B", "currencyId": usd, "isMain": main,
		}, 201)
		f.installPriceTypeGates(t)
		return f, router, usd, a, b
	}
	mains := func(t *testing.T, f *stockFixture, want []string) {
		t.Helper()
		var actual []string
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
			SELECT array_agg(code ORDER BY code) FROM cat_price_types WHERE is_main AND NOT deletion_mark
		`).Scan(&actual))
		require.Equal(t, want, actual)
	}

	t.Run("two_price_type_imports", func(t *testing.T) {
		f, router, _, _, _ := setup(t, true)
		start := startPriceTypeRequests(t, f.ctx, router)
		release, gatePID := f.holdPriceTypeGate(t, f.ctx)
		first := start(http.MethodPost, priceImport, priceFile("A;first A;RUB;да\nB;gate price;USD;да\n"))
		writer := f.waitForPriceTypeBlocker(t, f.ctx, gatePID)
		require.Equal(t, "advisory", writer.event)
		second := start(http.MethodPost, priceImport, priceFile("B;second B;USD;да\nA;second A;RUB;да\n"))
		wait := f.waitForPriceTypeBlocker(t, f.ctx, writer.pid)
		require.Equal(t, "advisory", wait.event)
		require.Equal(t, "ExclusiveLock", wait.catalogMode)
		release()
		requireTradeImportApplied(t, first, 0, 2)
		requireTradeImportApplied(t, second, 0, 2)
		mains(t, f, []string{"A", "B"})
		var names []string
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT array_agg(name ORDER BY code) FROM cat_price_types").Scan(&names))
		require.Equal(t, []string{"second A", "second B"}, names)
	})

	for _, tt := range []struct {
		name      string
		formFirst bool
	}{
		{"form_before_price_type_import", true},
		{"price_type_import_before_form", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, router, usd, a, _ := setup(t, true)
			start := startPriceTypeRequests(t, f.ctx, router)
			release, gatePID := f.holdPriceTypeGate(t, f.ctx)
			put := func(name string) <-chan *httptest.ResponseRecorder {
				return start(http.MethodPut, _priceTypesPath+"/"+a["id"].(string), map[string]any{
					"name": name, "currencyId": usd, "isMain": true, "version": a["version"],
				})
			}
			var form, imported <-chan *httptest.ResponseRecorder
			if tt.formFirst {
				form = put("gate price")
			} else {
				imported = start(http.MethodPost, priceImport, priceFile("C;new RUB main;RUB;да\nB;gate price;USD;да\n"))
			}
			writer := f.waitForPriceTypeBlocker(t, f.ctx, gatePID)
			require.Equal(t, "advisory", writer.event)
			if tt.formFirst {
				imported = start(http.MethodPost, priceImport, priceFile("C;new RUB main;RUB;да\nB;new USD main;USD;да\n"))
			} else {
				form = put("form A")
			}
			wait := f.waitForPriceTypeBlocker(t, f.ctx, writer.pid)
			require.Equal(t, "advisory", wait.event)
			require.Equal(t, "ExclusiveLock", wait.catalogMode)
			release()
			requireTradeImportApplied(t, imported, 1, 1)
			wantCurrency := usd
			if tt.formFirst {
				priceTypeResponse(t, form, 200)
			} else {
				body := priceTypeResponse(t, form, 409)
				require.Equal(t, "CONCURRENT_MODIFICATION", body["code"])
				wantCurrency = f.currency
			}
			mains(t, f, []string{"B", "C"})
			var currency id.ID
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT currency_id FROM cat_price_types WHERE code = 'A'").Scan(&currency))
			require.Equal(t, wantCurrency, currency)
		})
	}

	for _, tt := range []struct {
		name          string
		contractFirst bool
	}{
		{"contract_import_before_price_type_import", true},
		{"price_type_import_before_contract_import", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, router, usd, _, _ := setup(t, false)
			start := startPriceTypeRequests(t, f.ctx, router)
			release, gatePID := f.holdPriceTypeGate(t, f.ctx)
			contractFile := tradeImportBody("Code;Name;Kind;Counterparty;Currency;Price\n"+
				"C1;First contract;sale;SUP-1;RUB;A\nGATE;Second contract;sale;SUP-1;USD;B\n",
				map[string]string{"Code": "code", "Name": "name", "Kind": "type", "Counterparty": "counterpartyId",
					"Currency": "currencyId", "Price": "priceTypeId"})
			priceTypes := priceFile("A;update A;USD;нет\nB;gate price;RUB;нет\n")
			firstPath, firstFile := priceImport, priceTypes
			secondPath, secondFile := contractImport, contractFile
			mode := "ShareLock"
			if tt.contractFirst {
				firstPath, firstFile, secondPath, secondFile = secondPath, secondFile, firstPath, firstFile
				mode = "ExclusiveLock"
			}
			first := start(http.MethodPost, firstPath, firstFile)
			writer := f.waitForPriceTypeBlocker(t, f.ctx, gatePID)
			require.Equal(t, "advisory", writer.event)
			second := start(http.MethodPost, secondPath, secondFile)
			wait := f.waitForPriceTypeBlocker(t, f.ctx, writer.pid)
			require.Equal(t, "advisory", wait.event)
			require.Equal(t, mode, wait.catalogMode)
			release()

			wantCode, wantMessage := price_type.CodeCurrencyMismatch, "Валюта вида цен не совпадает с валютой договора"
			wantContractCount := 0
			wantCurrency := usd
			if tt.contractFirst {
				requireTradeImportApplied(t, first, 2, 0)
				wantCode, wantMessage = price_type.CodeCurrencyLocked, "Валюту вида цен нельзя изменить: по нему уже есть цены, заказы или договоры. Заведите новый вид цен"
				wantContractCount = 2
				wantCurrency = f.currency
			} else {
				requireTradeImportApplied(t, first, 0, 2)
			}
			body := priceTypeResponse(t, second, 200)
			require.Equal(t, false, body["applied"], body)
			require.Equal(t, []any{
				map[string]any{"code": wantCode, "line": float64(2), "column": "", "message": wantMessage},
				map[string]any{"code": wantCode, "line": float64(3), "column": "", "message": wantMessage},
			}, body["errors"])
			var count int
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM cat_contracts__trade WHERE price_type_id IS NOT NULL`).Scan(&count))
			require.Equal(t, wantContractCount, count)
			var currency id.ID
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT currency_id FROM cat_price_types WHERE code = 'A'").Scan(&currency))
			require.Equal(t, wantCurrency, currency)
		})
	}
}
