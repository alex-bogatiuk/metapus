//go:build integration

package migration

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dbassets "github.com/alex-bogatiuk/metapus/db"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/version"
)

// withCrypto applies the crypto configuration's migrations, which the
// migration database of the integration suite holds.
func withCrypto(t testing.TB) Option {
	t.Helper()
	source, err := dbassets.ConfigurationMigrations("crypto")
	require.NoError(t, err)
	require.NotNil(t, source)
	return WithConfiguration("crypto", source)
}

// scratchDatabase creates an empty database in the test cluster and returns
// its DSN.
func scratchDatabase(t *testing.T) string {
	t.Helper()
	admin := os.Getenv("METAPUS_TEST_ADMIN_DSN")
	require.NotEmpty(t, admin, "METAPUS_TEST_ADMIN_DSN must identify the disposable test cluster")
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	name := "metapus_history_" + id.Compact(id.New())
	_, err = conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	})
	target, err := url.Parse(admin)
	require.NoError(t, err)
	target.Path = "/" + name
	return target.String()
}

func appliedVersions(t *testing.T, db *sql.DB, table string) []int64 {
	t.Helper()
	rows, err := db.Query(`SELECT version_id, is_applied FROM ` + table + ` ORDER BY id`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var versions []int64
	for rows.Next() {
		var v int64
		var applied bool
		require.NoError(t, rows.Scan(&v, &applied))
		require.True(t, applied, "version %d in %s", v, table)
		versions = append(versions, v)
	}
	require.NoError(t, rows.Err())
	return versions
}

func TestFreshSchemaHasNoLegacySettlementRegister(t *testing.T) {
	dsn := scratchDatabase(t)
	result, err := Run(dsn, withCrypto(t))
	require.NoError(t, err, result.Output)
	require.Equal(t, version.ExpectedSchemaVersion, result.Schema.Version)
	require.Equal(t, 4, result.Schema.ConfigurationVersion)

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	var tables, functions, triggers bool
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1 FROM pg_class
			WHERE relnamespace = current_schema()::regnamespace
			  AND relkind IN ('r', 'p')
			  AND relname LIKE 'reg\_settlement\_%'
		), EXISTS (
			SELECT 1 FROM pg_proc
			WHERE pronamespace = current_schema()::regnamespace
			  AND proname IN ('update_settlement_balance_on_insert', 'update_settlement_balance_on_delete',
			                  'recalculate_settlement_balance')
		), EXISTS (
			SELECT 1 FROM pg_trigger JOIN pg_class ON pg_class.oid = pg_trigger.tgrelid
			WHERE relnamespace = current_schema()::regnamespace
			  AND NOT tgisinternal
			  AND tgname LIKE 'trg\_settlement\_%'
		)
	`).Scan(&tables, &functions, &triggers))
	require.False(t, tables, "legacy settlement tables")
	require.False(t, functions, "legacy settlement functions")
	require.False(t, triggers, "legacy settlement triggers")
	platformVersions := make([]int64, 0, version.ExpectedSchemaVersion+1)
	for v := range version.ExpectedSchemaVersion + 1 {
		platformVersions = append(platformVersions, int64(v))
	}
	require.Equal(t, platformVersions, appliedVersions(t, db, PlatformVersionTable))
	require.Equal(t, []int64{0, 1, 2, 3, 4}, appliedVersions(t, db, ConfigurationVersionTable("crypto")))
}

func TestFreshSchemaCreatesDisabledPoliciesForEveryNetwork(t *testing.T) {
	dsn := scratchDatabase(t)
	result, err := Run(dsn, withCrypto(t))
	require.NoError(t, err, result.Output)
	db, err := openDB(dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	checkPolicies := func(t *testing.T, networkID id.ID) {
		t.Helper()
		var poolCount, networkCount int
		var poolEnabled, networkEnabled bool
		require.NoError(t, db.QueryRowContext(t.Context(), `
			SELECT
				(SELECT count(*) FROM sys_crypto_wallet_pool_policies WHERE network_id = $1),
				(SELECT count(*) FROM sys_crypto_network_policies WHERE network_id = $1),
				(SELECT enabled FROM sys_crypto_wallet_pool_policies WHERE network_id = $1),
				(SELECT enabled FROM sys_crypto_network_policies WHERE network_id = $1)
		`, networkID).Scan(&poolCount, &networkCount, &poolEnabled, &networkEnabled))
		require.Equal(t, 1, poolCount)
		require.Equal(t, 1, networkCount)
		require.False(t, poolEnabled)
		require.False(t, networkEnabled)
	}

	t.Run("Sepolia", func(t *testing.T) {
		var networkID id.ID
		require.NoError(t, db.QueryRowContext(t.Context(), `
			SELECT id FROM cat_blockchain_networks WHERE code = 'ETHEREUM-SEPOLIA'
		`).Scan(&networkID))
		checkPolicies(t, networkID)
	})
	t.Run("network inserted after migration", func(t *testing.T) {
		networkID := id.New()
		_, err := db.ExecContext(t.Context(), `
			INSERT INTO cat_blockchain_networks
				(id, code, name, chain_family, network_identifier, native_token_symbol, native_decimals)
			VALUES ($1, 'TEST-NILE', 'Test Nile', 'tron', 'nile', 'TRX', 6)
		`, networkID)
		require.NoError(t, err)
		checkPolicies(t, networkID)
	})
}

// A tenant database holds one configuration's migrations for life.
func TestRunRefusesADatabaseOfAnotherConfiguration(t *testing.T) {
	dsn := scratchDatabase(t)
	result, err := Run(dsn, withCrypto(t))
	require.NoError(t, err, result.Output)

	_, err = Run(dsn, WithConfiguration("none", nil))
	require.ErrorIs(t, err, tenant.ErrConfigurationMismatch)
	require.ErrorContains(t, err, `configuration "crypto", not "none"`)

	// The platform's migrations alone apply to a database of any
	// configuration.
	result, err = Run(dsn)
	require.NoError(t, err, result.Output)
	require.Equal(t, tenant.Schema{Version: version.ExpectedSchemaVersion}, result.Schema)
}

func TestRunRefusesToContinueAfterLosingItsSession(t *testing.T) {
	dsn := scratchDatabase(t)
	migrator, err := openTenantDB(dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = migrator.Close() })
	control, err := openDB(dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = control.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	require.NoError(t, lockTenantMigrations(ctx, migrator))
	var pid int
	require.NoError(t, migrator.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
	var terminated bool
	require.NoError(t, control.QueryRowContext(ctx, `SELECT pg_terminate_backend($1, 5000)`, pid).Scan(&terminated))
	require.True(t, terminated)

	// The first query detects the dead backend. Subsequent queries must
	// still fail even though the pool would normally open a replacement.
	_, err = migrator.ExecContext(ctx, `SELECT 1`)
	require.Error(t, err)
	for range 2 {
		_, err = migrator.ExecContext(ctx, `SELECT 1`)
		require.ErrorContains(t, err, "tenant migration session was lost")
	}

	result, err := Run(dsn, WithConfiguration("none", nil))
	require.NoError(t, err, result.Output)
	require.Equal(t, tenant.Schema{Configuration: "none", Version: version.ExpectedSchemaVersion}, result.Schema)
	require.Equal(t, []int64{0}, appliedVersions(t, control, ConfigurationVersionTable("none")))
}

func TestRunRefusesASecondAddOnInstalledConcurrently(t *testing.T) {
	dsn := scratchDatabase(t)
	crypto := withCrypto(t)
	result, err := Run(dsn, crypto)
	require.NoError(t, err, result.Output)
	db, err := openDB(dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	// Queue both runs before either can write its history. If the history
	// check runs outside the lock, both see a database with no add-on.
	lock := holdMigrationLock(t, db)
	type outcome struct {
		addOn string
		err   error
	}
	done := make(chan outcome, 2)
	for _, addOn := range []string{"first", "second"} {
		go func() {
			_, err := Run(dsn, crypto, WithAddOn(addOn, nil))
			done <- outcome{addOn, err}
		}()
	}
	waitForMigrationLockWaiters(t, lock, 2)
	require.NoError(t, lock.Commit())

	outcomes := make([]outcome, 0, cap(done))
	timeout := time.After(5 * time.Second)
	for range cap(done) {
		select {
		case result := <-done:
			outcomes = append(outcomes, result)
		case <-timeout:
			t.Fatal("concurrent migrations did not finish after releasing the lock")
		}
	}
	winner, loser := outcomes[0], outcomes[1]
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.ErrorIs(t, loser.err, tenant.ErrConfigurationMismatch)
	require.Equal(t, []int64{0}, appliedVersions(t, db, ConfigurationVersionTable(winner.addOn)))
	var exists bool
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT to_regclass($1) IS NOT NULL`, ConfigurationVersionTable(loser.addOn)).Scan(&exists))
	require.False(t, exists, "the losing add-on must not leave a history")
}

func TestRunMarksAConfigurationWithoutMigrations(t *testing.T) {
	tests := []struct {
		name      string
		base      []Option
		give      []Option
		conflict  []Option
		wantTable string
	}{
		{
			name:      "configuration",
			give:      []Option{WithConfiguration("none", nil)},
			conflict:  []Option{withCrypto(t)},
			wantTable: ConfigurationVersionTable("none"),
		},
		{
			name:      "add-on",
			base:      []Option{withCrypto(t)},
			give:      []Option{withCrypto(t), WithAddOn("x", nil)},
			conflict:  []Option{withCrypto(t), WithAddOn("other", nil)},
			wantTable: ConfigurationVersionTable("x"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn := scratchDatabase(t)
			// Preapply the SQL migrations to isolate marking the empty history.
			result, err := Run(dsn, tt.base...)
			require.NoError(t, err, result.Output)
			db, err := openDB(dsn)
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })

			ctx := t.Context()
			lock := holdMigrationLock(t, db)

			done := make(chan error, 1)
			go func() {
				_, err := Run(dsn, tt.give...)
				done <- err
			}()
			waitForMigrationLockWaiters(t, lock, 1)
			var exists bool
			require.NoError(t, lock.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, tt.wantTable).Scan(&exists))
			require.False(t, exists, "the history must only be created under the lock")
			require.NoError(t, lock.Commit())

			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("migration did not finish after releasing the lock")
			}
			require.Equal(t, []int64{0}, appliedVersions(t, db, tt.wantTable))
			result, err = Run(dsn, tt.give...)
			require.NoError(t, err, result.Output)
			require.Empty(t, result.Output)
			require.Equal(t, []int64{0}, appliedVersions(t, db, tt.wantTable))
			conn, err := pgx.Connect(ctx, dsn)
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.Close(context.Background()) })
			applied, err := AppliedSchema(ctx, conn, result.Schema.Configuration, result.Schema.AddOn)
			require.NoError(t, err)
			require.Equal(t, result.Schema, applied, "the schema read without migrating")

			_, err = Run(dsn, tt.conflict...)
			require.ErrorIs(t, err, tenant.ErrConfigurationMismatch)
		})
	}
}

// Hold the same key that standalone migration SQL uses. Run must wait for
// this transaction before it can take its session lock.
func holdMigrationLock(t *testing.T, db *sql.DB) *sql.Tx {
	t.Helper()
	lock, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Rollback() })
	_, err = lock.ExecContext(t.Context(), `SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'))`)
	require.NoError(t, err)
	return lock
}

func waitForMigrationLockWaiters(t *testing.T, lock *sql.Tx, want int) {
	t.Helper()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var waiting int
		err := lock.QueryRowContext(t.Context(), `
			SELECT count(*) FROM pg_locks
			WHERE locktype = 'advisory' AND NOT granted
			  AND pg_backend_pid() = ANY(pg_blocking_pids(pid))
		`).Scan(&waiting)
		require.NoError(c, err)
		require.Equal(c, want, waiting)
	}, 5*time.Second, 20*time.Millisecond)
}
