//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platformcontent"
)

type importHTTPResult struct {
	status int
	body   map[string]any
}

// importRequests runs requests in goroutines that the test waits for. Create
// it before any gate: cleanups run in reverse order, so the gates roll back
// first and the blocked requests can finish.
type importRequests struct {
	call func(string, string, string) (int, map[string]any)
	wg   sync.WaitGroup
}

func newImportRequests(t *testing.T, call func(string, string, string) (int, map[string]any)) *importRequests {
	t.Helper()
	r := &importRequests{call: call}
	t.Cleanup(r.wg.Wait)
	return r
}

func (r *importRequests) start(method, path, body string) <-chan importHTTPResult {
	done := make(chan importHTTPResult, 1)
	r.wg.Go(func() {
		status, response := r.call(method, path, body)
		done <- importHTTPResult{status, response}
	})
	return done
}

func waitImportResult(t *testing.T, done <-chan importHTTPResult) importHTTPResult {
	t.Helper()
	select {
	case out := <-done:
		return out
	case <-time.After(12 * time.Second):
		t.Fatal("request did not complete")
		return importHTTPResult{}
	}
}

func scaffoldImportBody(t *testing.T, contents string, mapping map[string]string, matchByCode, dryRun bool) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"fileName": "import.csv", "content": base64.StdEncoding.EncodeToString([]byte(contents)),
		"mapping": mapping, "matchByCode": matchByCode, "dryRun": dryRun,
	})
	require.NoError(t, err)
	return string(raw)
}

func scaffoldImportGate(t *testing.T, db *testsupport.SecurityTenant, key string) (release func(), pid int) {
	t.Helper()
	ctx := t.Context()
	gate, err := db.Pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = gate.Rollback(context.Background()) })
	require.NoError(t, gate.QueryRow(ctx, `
		SELECT pg_backend_pid() FROM pg_advisory_xact_lock(hashtext($1))
	`, key).Scan(&pid))
	return func() { require.NoError(t, gate.Commit(ctx)) }, pid
}

// Observe the actual blocker, including tuple/transaction locks when the
// catalog lock is disabled during the deadlock experiment.
func scaffoldImportWait(t *testing.T, db *testsupport.SecurityTenant, blocker int, table string) (pid int, event string, catalogLock bool) {
	t.Helper()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		err := db.Pool.QueryRow(t.Context(), `
			SELECT a.pid, a.wait_event, EXISTS (
				SELECT 1 FROM pg_locks l
				WHERE l.pid = a.pid AND l.locktype = 'advisory' AND l.mode = 'ExclusiveLock' AND NOT l.granted
				  AND l.classid = 1296587090 AND l.objid = $2::regclass AND l.objsubid = 2
			)
			FROM pg_stat_activity a
			WHERE a.datname = current_database() AND a.wait_event_type = 'Lock'
			  AND $1 = ANY(pg_blocking_pids(a.pid))
		`, blocker, table).Scan(&pid, &event, &catalogLock)
		require.NoError(c, err, "waiting for request blocked by PID %d on %s", blocker, table)
	}, 4*time.Second, 15*time.Millisecond)
	return pid, event, catalogLock
}

// migrateImportUnits creates the scaffolded cat_import_units table.
func migrateImportUnits(t *testing.T, db *testsupport.SecurityTenant) {
	t.Helper()
	conn, err := sql.Open("pgx", db.Pool.Config().ConnConfig.ConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	root := t.TempDir()
	require.NoError(t, run([]string{"--name", "import_unit"}, root, io.Discard))
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS(filepath.Join(root, "db", "extensions", "import_unit")),
		goose.WithTableName(migration.ExtensionsVersionTable))
	require.NoError(t, err)
	_, err = provider.Up(t.Context())
	require.NoError(t, err)
}

func TestImportsOfOneCatalogQueue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := t.Context()
	migrateImportUnits(t, db)

	reg := v1.NewFactoryRegistry()
	reg.RegisterCatalog(v1.Catalog[importUnit](metadata.Presentation{Singular: "Единица", Plural: "Единицы"}).
		Configure(func(s *domain.CatalogService[*importUnit]) {
			s.Hooks().OnBeforeUpdate(func(ctx context.Context, item *importUnit) error {
				_, err := db.Tx.GetQuerier(ctx).Exec(ctx, "SELECT set_config('metapus_test.import_name', $1, true)", item.Name)
				return err
			})
		}))
	models := []declaredModel{{importUnit{}, importUnitDefinition}}
	call := serveDeclared(t, db, reg, models)
	requests := newImportRequests(t, call)
	_, err := db.Pool.Exec(ctx, `
		INSERT INTO cat_import_units (id, code, name) VALUES (gen_random_uuid(), 'A', 'original A'), (gen_random_uuid(), 'B', 'original B');
		CREATE SEQUENCE test_import_attempts;
		CREATE FUNCTION test_import_statement() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM nextval('test_import_attempts');
			IF TG_OP = 'UPDATE' THEN
				CASE current_setting('metapus_test.import_name', true)
				WHEN 'gate B' THEN
					PERFORM pg_advisory_xact_lock(hashtext('test_import_gate'));
				WHEN 'invalid A' THEN
					RAISE SQLSTATE '23514' USING MESSAGE = 'first row rejected in its savepoint';
				WHEN 'lock timeout A' THEN
					RAISE SQLSTATE '55P03';
				WHEN 'statement timeout A' THEN
					RAISE SQLSTATE '57014';
				WHEN 'deadlock A' THEN
					RAISE SQLSTATE '40P01';
				WHEN 'serialization A' THEN
					RAISE SQLSTATE '40001';
				ELSE
					NULL;
				END CASE;
			END IF;
			RETURN NULL;
		END;
		$$;
		CREATE TRIGGER test_import_statement BEFORE INSERT OR UPDATE ON cat_import_units
			FOR EACH STATEMENT EXECUTE FUNCTION test_import_statement();
	`)
	require.NoError(t, err)

	const path = "/catalog/import-units/import"
	mapping := map[string]string{"Code": "code", "Name": "name"}
	versions := func(t *testing.T) []int {
		t.Helper()
		var result []int
		require.NoError(t, db.Pool.QueryRow(ctx, "SELECT array_agg(version ORDER BY code) FROM cat_import_units").Scan(&result))
		return result
	}
	tests := []struct {
		name      string
		firstName string
		dryRun    bool
		wantApply bool
	}{
		{"opposite_row_order", "first A", false, true},
		{"failed_row_keeps_lock", "invalid A", false, false},
		{"dry_run", "first A", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := versions(t)
			release, gatePID := scaffoldImportGate(t, db, "test_import_gate")
			firstFile := scaffoldImportBody(t, "Code;Name\nA;"+tt.firstName+"\nB;gate B\n", mapping, true, tt.dryRun)
			first := requests.start(http.MethodPost, path, firstFile)
			firstPID, event, _ := scaffoldImportWait(t, db, gatePID, importUnitDefinition.Table)
			require.Equal(t, "advisory", event)
			secondFile := scaffoldImportBody(t, "Code;Name\nB;second B\nA;second A\n", mapping, true, false)
			second := requests.start(http.MethodPost, path, secondFile)
			_, event, catalogLock := scaffoldImportWait(t, db, firstPID, importUnitDefinition.Table)
			assert.Equal(t, "advisory", event)
			assert.True(t, catalogLock, "the second import waits on the catalog OID")
			release()
			firstResult, secondResult := waitImportResult(t, first), waitImportResult(t, second)
			assert.Equal(t, 200, firstResult.status, firstResult.body)
			assert.Equal(t, tt.wantApply, firstResult.body["applied"], firstResult.body)
			assert.Equal(t, tt.dryRun, firstResult.body["dryRun"])
			if tt.firstName == "invalid A" {
				require.Equal(t, float64(1), firstResult.body["updated"])
				require.Len(t, firstResult.body["errors"], 1)
				require.Equal(t, float64(2), firstResult.body["errors"].([]any)[0].(map[string]any)["line"])
			} else {
				assert.Empty(t, firstResult.body["errors"])
				assert.Equal(t, float64(2), firstResult.body["updated"])
			}
			assert.Equal(t, 200, secondResult.status, secondResult.body)
			assert.Equal(t, true, secondResult.body["applied"], secondResult.body)
			assert.Empty(t, secondResult.body["errors"])
			var names []string
			require.NoError(t, db.Pool.QueryRow(ctx, "SELECT array_agg(name ORDER BY code) FROM cat_import_units").Scan(&names))
			require.Equal(t, []string{"second A", "second B"}, names)
			increment := 1
			if tt.wantApply {
				increment++
			}
			require.Equal(t, []int{before[0] + increment, before[1] + increment}, versions(t))
		})
	}

	stats := func(t *testing.T) (rows int, attempts int64) {
		t.Helper()
		require.NoError(t, db.Pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM cat_import_units), CASE WHEN is_called THEN last_value ELSE 0 END
			FROM test_import_attempts
		`).Scan(&rows, &attempts))
		return rows, attempts
	}
	t.Run("busy", func(t *testing.T) {
		// Use a shorter transaction setting through a separate request pool.
		config := db.Pool.Config()
		config.ConnConfig.RuntimeParams["lock_timeout"] = "200ms"
		pool, err := pgxpool.NewWithConfig(ctx, config)
		require.NoError(t, err)
		t.Cleanup(pool.Close)
		shortDB := &testsupport.SecurityTenant{ID: db.ID, Pool: pool, Tx: postgres.NewTxManagerFromRawPool(pool)}
		shortCall := serveDeclared(t, shortDB, reg, models)
		body := scaffoldImportBody(t, "Code;Name\nC;new C\n", mapping, false, false)
		beforeRows, beforeAttempts := stats(t)
		require.NoError(t, db.Tx.RunInTransaction(db.Context(appctx.UserContext{IsAdmin: true}), func(ctx context.Context) error {
			require.NoError(t, catalog_repo.LockCatalog(ctx, importUnitDefinition))
			start := time.Now()
			status, out := shortCall(http.MethodPost, path, body)
			elapsed := time.Since(start)
			require.GreaterOrEqual(t, elapsed, 200*time.Millisecond)
			require.Less(t, elapsed, 2*time.Second)
			require.Equal(t, 409, status, out)
			require.Equal(t, apperror.CodeImportInProgress, out["code"])
			require.Equal(t, "Справочник сейчас занят другой операцией. Повторите загрузку позже", out["message"])
			afterRows, afterAttempts := stats(t)
			require.Equal(t, beforeRows, afterRows)
			require.Equal(t, beforeAttempts, afterAttempts, "the row loop never issued a write")
			return nil
		}))
	})

	// A concurrency abort inside a row stops the whole file: its savepoint is
	// rolled back, the later rows do not run and nothing is saved.
	for _, failure := range []string{"lock timeout A", "statement timeout A", "deadlock A", "serialization A"} {
		t.Run(failure, func(t *testing.T) {
			var storedName string
			require.NoError(t, db.Pool.QueryRow(ctx, "SELECT name FROM cat_import_units WHERE code = 'B'").Scan(&storedName))
			_, before := stats(t)
			body := scaffoldImportBody(t, "Code;Name\nB;temporary B\nA;"+failure+"\nB;must not run\n", mapping, true, false)
			status, out := call(http.MethodPost, path, body)
			require.Equal(t, 409, status, out)
			require.Equal(t, apperror.CodeImportInterrupted, out["code"])
			require.NotContains(t, out, "errors")
			_, after := stats(t)
			require.Equal(t, before+2, after, "the row after the timeout must not run")
			var name string
			require.NoError(t, db.Pool.QueryRow(ctx, "SELECT name FROM cat_import_units WHERE code = 'B'").Scan(&name))
			require.Equal(t, storedName, name, "the earlier update rolls back")
		})
	}
}

// An import may write a code the series has not issued yet and then number a
// row itself. A form write with an empty code waits for the import before the
// counter: had it taken the counter first, it would issue the same code, wait
// for the import's unique entry and hold the counter the import waits for.
func TestNumberedWritesWaitForImport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := t.Context()
	migrateImportUnits(t, db)
	reg := v1.NewFactoryRegistry()
	reg.RegisterCatalog(v1.Catalog[importUnit](metadata.Presentation{Singular: "Единица", Plural: "Единицы"}))
	call := serveDeclared(t, db, reg, []declaredModel{{importUnit{}, importUnitDefinition}})
	requests := newImportRequests(t, call)
	_, err := db.Pool.Exec(ctx, `
		CREATE FUNCTION test_pause_numbered_import() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock(hashtext('test_numbered_gate'));
			RETURN NULL;
		END;
		$$;
		CREATE TRIGGER test_pause_numbered_import AFTER INSERT ON cat_import_units
			FOR EACH ROW WHEN (NEW.name = 'gate') EXECUTE FUNCTION test_pause_numbered_import();
	`)
	require.NoError(t, err)

	const path = "/catalog/import-units"
	release, gatePID := scaffoldImportGate(t, db, "test_numbered_gate")
	// The first row holds the next code of the series; the second is numbered.
	file := scaffoldImportBody(t, "Code;Name\nIU-000001;gate\n;numbered by import\n",
		map[string]string{"Code": "code", "Name": "name"}, false, false)
	imported := requests.start(http.MethodPost, path+"/import", file)
	importPID, event, _ := scaffoldImportWait(t, db, gatePID, importUnitDefinition.Table)
	require.Equal(t, "advisory", event)
	form := requests.start(http.MethodPost, path, `{"name":"form"}`)
	formPID, event, _ := scaffoldImportWait(t, db, importPID, importUnitDefinition.Table)
	require.Equal(t, "advisory", event, "the form waits for the catalog, not for the import's code")
	var shared bool
	require.NoError(t, db.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM pg_locks WHERE pid = $1 AND locktype = 'advisory' AND NOT granted
			AND mode = 'ShareLock' AND classid = 1296587090 AND objid = $2::regclass AND objsubid = 2)`,
		formPID, importUnitDefinition.Table).Scan(&shared))
	require.True(t, shared, "a numbered write shares the catalog lock")
	var counters int
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT count(*) FROM sys_sequences").Scan(&counters))
	require.Zero(t, counters, "nobody has taken a number yet")

	release()
	out := waitImportResult(t, imported)
	require.Equal(t, 200, out.status, out.body)
	require.Equal(t, true, out.body["applied"], out.body)
	require.Equal(t, float64(2), out.body["created"])
	out = waitImportResult(t, form)
	require.Equal(t, 201, out.status, out.body)
	var codes []string
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT array_agg(code || ':' || name ORDER BY code) FROM cat_import_units").Scan(&codes))
	require.Equal(t, []string{"IU-000001:gate", "IU-000002:numbered by import", "IU-000003:form"}, codes)
}

func TestCurrencyWritesLockTheCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := t.Context()
	reg := v1.NewFactoryRegistry()
	platformcontent.Register(reg, platformcontent.Integrations{})
	call := serveDeclared(t, db, reg, []declaredModel{{currency.Currency{}, currency.Definition}})
	requests := newImportRequests(t, call)
	const path = "/catalog/currencies"
	status, rub := call(http.MethodPost, path, `{"code":"RUB","name":"Ruble","isoCode":"RUB","symbol":"R","decimalPlaces":2,"isBase":true}`)
	require.Equal(t, 201, status, rub)
	status, usd := call(http.MethodPost, path, `{"code":"USD","name":"Dollar","isoCode":"USD","symbol":"$","decimalPlaces":2}`)
	require.Equal(t, 201, status, usd)
	putUSD := `{"code":"USD","name":"Dollar","isoCode":"USD","symbol":"$","decimalPlaces":2,"isBase":true,"version":1}`
	var put <-chan importHTTPResult
	require.NoError(t, db.Tx.RunInTransaction(db.Context(appctx.UserContext{IsAdmin: true}), func(ctx context.Context) error {
		require.NoError(t, catalog_repo.LockCatalog(ctx, currency.Definition))
		var holderPID int
		require.NoError(t, db.Tx.GetQuerier(ctx).QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&holderPID))
		put = requests.start(http.MethodPut, path+"/"+usd["id"].(string), putUSD)
		_, event, catalogLock := scaffoldImportWait(t, db, holderPID, currency.Definition.Table)
		require.Equal(t, "advisory", event)
		require.True(t, catalogLock)
		return nil
	}))
	out := waitImportResult(t, put)
	require.Equal(t, 200, out.status, out.body)
	require.Equal(t, true, out.body["isBase"])

	_, err := db.Pool.Exec(ctx, `
		CREATE FUNCTION test_pause_currency_import() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock(hashtext('test_currency_gate'));
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER test_pause_currency_import BEFORE UPDATE ON cat_currencies
			FOR EACH ROW WHEN (NEW.name = 'Dollar imported')
			EXECUTE FUNCTION test_pause_currency_import();
	`)
	require.NoError(t, err)
	release, gatePID := scaffoldImportGate(t, db, "test_currency_gate")
	file := scaffoldImportBody(t, "Code;Name;Base\nUSD;Dollar imported;да\n",
		map[string]string{"Code": "code", "Name": "name", "Base": "isBase"}, true, false)
	imported := requests.start(http.MethodPost, path+"/import", file)
	importPID, event, _ := scaffoldImportWait(t, db, gatePID, currency.Definition.Table)
	require.Equal(t, "advisory", event)
	put = requests.start(http.MethodPut, path+"/"+rub["id"].(string),
		`{"code":"RUB","name":"Ruble","isoCode":"RUB","symbol":"R","decimalPlaces":2,"isBase":true,"version":1}`)
	_, event, catalogLock := scaffoldImportWait(t, db, importPID, currency.Definition.Table)
	require.Equal(t, "advisory", event)
	require.True(t, catalogLock)
	release()
	out = waitImportResult(t, imported)
	require.Equal(t, 200, out.status, out.body)
	require.Equal(t, true, out.body["applied"], out.body)
	out = waitImportResult(t, put)
	require.Equal(t, 200, out.status, out.body)

	var bases []string
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT array_agg(code ORDER BY code) FROM cat_currencies WHERE is_base").Scan(&bases))
	require.Equal(t, []string{"RUB"}, bases)
}
