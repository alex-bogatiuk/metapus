//go:build integration

package migration

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	dbassets "github.com/alex-bogatiuk/metapus/db"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func cryptoMeta(t *testing.T) MetaSource {
	t.Helper()
	files, err := dbassets.ConfigurationMetaMigrations("crypto")
	require.NoError(t, err)
	require.NotNil(t, files)
	return MetaSource{Configuration: "crypto", Files: files}
}

func probeMeta(versions ...string) MetaSource {
	files := fstest.MapFS{}
	for _, v := range versions {
		files[v+"_probe.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE probe_" + v + " (id INT);\n-- +goose Down\nDROP TABLE probe_" + v + ";\n")}
	}
	return MetaSource{Configuration: "probe", Files: files}
}

func metaTables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename NOT LIKE 'goose%' ORDER BY tablename`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		names = append(names, name)
	}
	require.NoError(t, rows.Err())
	return names
}

func TestMetaDatabaseHoldsOnlyTheConfigurationsItServes(t *testing.T) {
	platform := []string{"equipment_contacts", "tenant_audit", "tenants"}
	shared := []string{"checkout_domains", "equipment_contacts", "merchant_api_key_index", "probe_00001", "public_checkout_refs", "tenant_audit", "tenants"}
	crypto, probe := cryptoMeta(t), probeMeta("00001")

	for name, order := range map[string][]MetaSource{"crypto first": {crypto, probe}, "crypto second": {probe, crypto}} {
		t.Run(name, func(t *testing.T) {
			dsn := scratchDatabase(t)
			db, err := openDB(dsn)
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })

			_, err = RunMeta(dsn)
			require.NoError(t, err)
			require.Equal(t, platform, metaTables(t, db), "the platform creates no configuration table")

			// Each configuration's own command upgrades the shared database.
			for _, source := range order {
				output, err := RunMeta(dsn, source)
				require.NoError(t, err, output)
				require.Contains(t, output, "[meta "+source.Configuration+"] migration 1 applied")
				output, err = RunMeta(dsn, source)
				require.NoError(t, err)
				require.Empty(t, output, "a repeated run changes nothing")
			}
			require.Equal(t, shared, metaTables(t, db))
			require.Equal(t, []int64{0, 1, 2}, appliedVersions(t, db, MetaVersionTable))
			require.Equal(t, []int64{0, 1}, appliedVersions(t, db, ConfigurationVersionTable("crypto")))
		})
	}
}

func TestMetaMigrationsRollBackAndRunConcurrently(t *testing.T) {
	dsn, crypto := scratchDatabase(t), cryptoMeta(t)
	db, err := openDB(dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	// Both runs wait for a migration in progress before they read a history.
	held, err := openSession(dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = held.Close() })
	require.NoError(t, lockMigrations(t.Context(), held))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = RunMeta(dsn, crypto) })
	}
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRow(`SELECT count(*) FROM pg_locks l JOIN pg_database d ON d.oid = l.database
			WHERE d.datname = current_database() AND l.locktype = 'advisory' AND NOT l.granted`).Scan(&waiting)
		return err == nil && waiting == len(errs)
	}, 10*time.Second, 20*time.Millisecond)
	var started bool
	require.NoError(t, db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, MetaVersionTable).Scan(&started))
	require.False(t, started, "a waiting run touches nothing")
	require.NoError(t, unlockMigrations(t.Context(), held))
	wg.Wait()
	require.NoError(t, errors.Join(errs...))
	full := metaTables(t, db)

	sources, err := metaSources([]MetaSource{crypto})
	require.NoError(t, err)
	for i := len(sources) - 1; i >= 0; i-- {
		provider, err := sources[i].provider(db)
		require.NoError(t, err)
		_, err = provider.DownTo(t.Context(), 0)
		require.NoError(t, err, sources[i].name)
	}
	require.Empty(t, metaTables(t, db))
	_, err = RunMeta(dsn, crypto)
	require.NoError(t, err)
	require.Equal(t, full, metaTables(t, db))
}

func TestCheckMetaRefusesAnotherSchemaVersion(t *testing.T) {
	ctx, dsn := t.Context(), scratchDatabase(t)
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	require.ErrorContains(t, CheckMeta(ctx, conn), "meta schema is at version 0, this binary expects 2")
	_, err = RunMeta(dsn)
	require.NoError(t, err)
	require.NoError(t, CheckMeta(ctx, conn))
	require.ErrorContains(t, CheckMeta(ctx, conn, probeMeta("00001")), "meta probe schema is at version 0, this binary expects 1",
		"another configuration's command prepared the database")

	_, err = RunMeta(dsn, probeMeta("00001", "00002"))
	require.NoError(t, err)
	require.NoError(t, CheckMeta(ctx, conn, probeMeta("00001", "00002")))
	require.NoError(t, CheckMeta(ctx, conn), "the parts of other configurations are not this binary's concern")
	require.ErrorContains(t, CheckMeta(ctx, conn, probeMeta("00001", "00002", "00003")), "at version 2, this binary expects 3")
	require.ErrorContains(t, CheckMeta(ctx, conn, probeMeta("00001")), "at version 2, this binary expects 1", "a newer binary migrated it")
}

// The roles of the separate worker processes check the schema at startup and
// are granted in a metadata database of any configuration.
func TestMetaRolesCheckTheSchemaTheyStartOn(t *testing.T) {
	ctx := t.Context()
	for script, name := range map[string]string{
		"worker-role-meta.sql":          "metapus_worker",
		"approval-signer-role-meta.sql": "metapus_approval_signer",
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "deployments", "postgres", script))
			require.NoError(t, err)
			dsn, role := scratchDatabase(t), "meta_role_"+id.Compact(id.New())
			owner, err := pgx.Connect(ctx, dsn)
			require.NoError(t, err)
			_, err = owner.Exec(ctx, "CREATE ROLE "+role+" LOGIN PASSWORD 'meta-test'")
			require.NoError(t, err)
			t.Cleanup(func() {
				_, _ = owner.Exec(context.Background(), "DROP OWNED BY "+role)
				_, _ = owner.Exec(context.Background(), "DROP ROLE "+role)
				_ = owner.Close(context.Background())
			})
			address, err := url.Parse(dsn)
			require.NoError(t, err)
			address.User = url.UserPassword(role, "meta-test")

			for _, sources := range [][]MetaSource{nil, {cryptoMeta(t)}} {
				_, err := RunMeta(dsn, sources...)
				require.NoError(t, err)
				_, err = owner.Exec(ctx, strings.ReplaceAll(string(raw), name, role))
				require.NoError(t, err)
				conn, err := pgx.Connect(ctx, address.String())
				require.NoError(t, err)
				require.NoError(t, CheckMeta(ctx, conn, sources...))
				require.ErrorContains(t, CheckMeta(ctx, conn, probeMeta("00001")), "at version 0")
				_, err = conn.Exec(ctx, "DELETE FROM "+MetaVersionTable)
				require.ErrorContains(t, err, "permission denied")
				require.NoError(t, conn.Close(ctx))
			}
		})
	}
}
