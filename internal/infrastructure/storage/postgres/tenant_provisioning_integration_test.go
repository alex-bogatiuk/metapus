//go:build integration

package postgres_test

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/version"
	postgresstore "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
)

func TestTenantProvisioningPostgres(t *testing.T) {
	adminDSN := os.Getenv("METAPUS_TEST_ADMIN_DSN")
	if adminDSN == "" {
		t.Fatal("METAPUS_TEST_ADMIN_DSN is required for integration tests")
	}

	repoRoot := integrationRepoRoot(t)
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(repoRoot))
	t.Cleanup(func() { _ = os.Chdir(originalDir) })

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, adminDSN)
	require.NoError(t, err)
	t.Cleanup(adminPool.Close)
	require.NoError(t, adminPool.Ping(ctx))

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	metaName := "mt_meta_test_" + suffix[:16]
	dbAdmin := postgresstore.NewTenantDatabaseAdmin(adminPool)
	quotedName := "mt-quoted-test-" + suffix[:12]
	quotedCreated, err := dbAdmin.EnsureDatabase(ctx, quotedName)
	require.NoError(t, err)
	require.True(t, quotedCreated)
	t.Cleanup(func() { dropTestDatabase(ctx, t, adminPool, quotedName) })

	created, err := dbAdmin.EnsureDatabase(ctx, metaName)
	require.NoError(t, err)
	require.True(t, created)

	var tenantDBName string
	var metaPool *pgxpool.Pool
	t.Cleanup(func() {
		if metaPool != nil {
			metaPool.Close()
		}
		if tenantDBName != "" {
			dropTestDatabase(ctx, t, adminPool, tenantDBName)
		}
		dropTestDatabase(ctx, t, adminPool, metaName)
	})

	metaDSN := replaceDatabaseInDSN(t, adminDSN, metaName)
	output, err := migration.RunMeta(metaDSN)
	require.NoError(t, err)
	require.Contains(t, output, "[meta] migration 1 applied")

	metaPool, err = pgxpool.New(ctx, metaDSN)
	require.NoError(t, err)
	require.NoError(t, metaPool.Ping(ctx))

	output, err = migration.RunMeta(metaDSN)
	require.NoError(t, err)
	require.Empty(t, output)
	rows, err := metaPool.Query(ctx, `SELECT version_id, is_applied FROM goose_db_version ORDER BY id`)
	require.NoError(t, err)
	history, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (int64, error) {
		var version int64
		var applied bool
		err := row.Scan(&version, &applied)
		require.True(t, applied)
		return version, err
	})
	require.NoError(t, err)
	require.Equal(t, []int64{0, 1}, history)

	parsed, err := url.Parse(adminDSN)
	require.NoError(t, err)
	password, _ := parsed.User.Password()
	port, err := strconv.Atoi(parsed.Port())
	require.NoError(t, err)

	repo := tenantdb.NewPostgresRegistry(metaPool).WithActor("test")
	migrator := &integrationMigrator{user: parsed.User.Username(), password: password}
	svc := tenant.NewProvisioner(repo, dbAdmin, migrator)
	input := tenant.CreateTenantInput{
		Configuration: "none",
		Slug:          "tenant-cli-e2e",
		DisplayName:   "Tenant CLI E2E",
		DBHost:        parsed.Hostname(),
		DBPort:        port,
	}

	var wg sync.WaitGroup
	results := make(chan *tenant.ProvisionResult, 2)
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, provisionErr := svc.Provision(ctx, input)
			results <- result
			errs <- provisionErr
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for provisionErr := range errs {
		require.NoError(t, provisionErr)
	}
	for result := range results {
		require.NotNil(t, result)
		require.NotNil(t, result.Tenant)
		tenantDBName = result.Tenant.DBName
	}

	require.Equal(t, int32(1), migrator.calls.Load())
	require.Regexp(t, `^mt_[0-9a-f]{32}$`, tenantDBName)

	stored, err := repo.GetBySlug(ctx, "tenant-cli-e2e")
	require.NoError(t, err)
	require.Equal(t, tenant.StatusActive, stored.Status)
	require.Equal(t, tenant.Schema{Configuration: "none", Version: version.ExpectedSchemaVersion}, stored.Schema())
	require.Equal(t, tenant.ProvisioningStageComplete, stored.ProvisioningStage)
	require.Empty(t, stored.ProvisioningError)
	require.NotNil(t, stored.ProvisionedAt)

	tenantPool, err := pgxpool.New(ctx, tenantdb.DSN(stored, parsed.User.Username(), password))
	require.NoError(t, err)
	require.NoError(t, tenantPool.Ping(ctx))
	tenantPool.Close()

	t.Run("metadatabase validates configuration and add-on", func(t *testing.T) {
		tests := []struct{ name, give, want string }{
			{name: "insert empty configuration", give: `INSERT INTO tenants (slug, display_name, db_name, configuration) VALUES ('missing-config', 'Missing configuration', 'mt_missing_config', '')`, want: "chk_tenants_configuration"},
			{name: "update empty configuration", give: `UPDATE tenants SET configuration = '' WHERE slug = 'tenant-cli-e2e'`, want: "chk_tenants_configuration"},
			{name: "insert malformed add-on", give: `INSERT INTO tenants (slug, display_name, db_name, configuration, addon) VALUES ('bad-addon', 'Invalid add-on', 'mt_bad_addon', 'none', 'Invalid-addon')`, want: "chk_tenants_addon"},
			{name: "update add-on to base configuration", give: `UPDATE tenants SET addon = configuration WHERE slug = 'tenant-cli-e2e'`, want: "chk_tenants_addon"},
			{name: "update add-on beyond name limit", give: `UPDATE tenants SET addon = repeat('a', 41) WHERE slug = 'tenant-cli-e2e'`, want: "chk_tenants_addon"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := metaPool.Exec(ctx, tt.give)
				var pgErr *pgconn.PgError
				require.ErrorAs(t, err, &pgErr)
				require.Equal(t, "23514", pgErr.Code)
				require.Equal(t, tt.want, pgErr.ConstraintName)
			})
		}
	})

	t.Run("configuration cannot change", func(t *testing.T) {
		err := repo.UpdateSchema(ctx, stored.ID, tenant.Schema{Configuration: "crypto", Version: version.ExpectedSchemaVersion, ConfigurationVersion: 4})
		require.ErrorIs(t, err, tenant.ErrConfigurationMismatch)
		after, err := repo.GetByID(ctx, stored.ID)
		require.NoError(t, err)
		require.Equal(t, stored, after)
		other := input
		other.Configuration = "crypto"
		_, err = svc.Provision(ctx, other)
		require.ErrorIs(t, err, tenant.ErrConfigurationMismatch)
		require.Equal(t, int32(1), migrator.calls.Load())
	})

	t.Run("first add-on for the same configuration", func(t *testing.T) {
		schema := stored.Schema()
		schema.AddOn = "test_addon"
		dsn := tenantdb.DSN(stored, parsed.User.Username(), password)
		result, err := migration.Run(dsn, migration.WithConfiguration(schema.Configuration, nil), migration.WithAddOn(schema.AddOn, nil))
		require.NoError(t, err, result.Output)
		require.Equal(t, schema, result.Schema)
		require.NoError(t, repo.UpdateSchema(ctx, stored.ID, result.Schema))
		after, err := repo.GetByID(ctx, stored.ID)
		require.NoError(t, err)
		require.Equal(t, schema, after.Schema())
	})
}

type integrationMigrator struct {
	user     string
	password string
	calls    atomic.Int32
}

func (m *integrationMigrator) Migrate(_ context.Context, t *tenant.Tenant) (tenant.Schema, error) {
	m.calls.Add(1)
	result, err := migration.Run(tenantdb.DSN(t, m.user, m.password), migration.WithConfiguration(t.Configuration, nil))
	return result.Schema, err
}

func integrationRepoRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "..", "..", "..", ".."))
}

func replaceDatabaseInDSN(t *testing.T, dsn, databaseName string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + databaseName
	return u.String()
}

func dropTestDatabase(ctx context.Context, t *testing.T, pool *pgxpool.Pool, databaseName string) {
	t.Helper()
	_, err := pool.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{databaseName}.Sanitize()+" WITH (FORCE)")
	require.NoError(t, err)
}
