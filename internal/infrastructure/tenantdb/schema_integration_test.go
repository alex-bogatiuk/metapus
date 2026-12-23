//go:build integration

package tenantdb_test

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/version"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/keyset"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

func TestPrewarmAndLookupUseTheSameTenantSchema(t *testing.T) {
	registry := tenantdb.NewPostgresRegistry(testsupport.NewMetaDatabase(t)).WithActor("test")
	dbs := testsupport.NewSecurityTenants(t)
	expected := tenant.Schema{Configuration: "store", Version: version.ExpectedSchemaVersion, ConfigurationVersion: 3, AddOn: "shop", AddOnVersion: 2}
	cfg := tenantdb.DefaultManagerConfig()
	conn := dbs[0].Pool.Config().ConnConfig
	cfg.DBUser, cfg.DBPassword = conn.User, conn.Password
	cfg.MinConnsPerTenant = 0
	var configured atomic.Int32
	cfg.ConfigurePool = func(*pgxpool.Config) { configured.Add(1) }
	manager := tenantdb.NewManager(cfg, registry, expected, logger.Default())
	t.Cleanup(manager.Close)

	// All rows are active. A foreign tenant even has a reachable database.
	// The rest must be rejected before attempting to open a connection.
	register := func(slug, database string, edit func(*tenant.Tenant)) string {
		t.Helper()
		entry := &tenant.Tenant{
			Slug: slug, DisplayName: slug, Status: tenant.StatusActive,
			DBName: database, DBHost: conn.Host, DBPort: int(conn.Port),
			Configuration: expected.Configuration, AddOn: expected.AddOn, SchemaVersion: expected.Version,
			ConfigurationSchemaVersion: expected.ConfigurationVersion, AddOnSchemaVersion: expected.AddOnVersion,
		}
		if edit != nil {
			edit(entry)
		}
		require.NoError(t, registry.Create(t.Context(), entry))
		return entry.ID
	}
	own := register("own", conn.Database, nil)
	for _, test := range []struct {
		slug, database string
		edit           func(*tenant.Tenant)
		want           error
	}{
		{"foreign", dbs[1].Pool.Config().ConnConfig.Database, func(e *tenant.Tenant) { e.Configuration = "other" }, tenant.ErrConfigurationMismatch},
		{"base", "no_addon", func(e *tenant.Tenant) { e.AddOn, e.AddOnSchemaVersion = "", 0 }, tenant.ErrConfigurationMismatch},
		{"addon", "other_addon", func(e *tenant.Tenant) { e.AddOn = "garage" }, tenant.ErrConfigurationMismatch},
		{"old", "old_platform", func(e *tenant.Tenant) { e.SchemaVersion-- }, tenant.ErrSchemaMismatch},
		{"new", "new_configuration", func(e *tenant.Tenant) { e.ConfigurationSchemaVersion++ }, tenant.ErrSchemaMismatch},
		{"older", "old_addon", func(e *tenant.Tenant) { e.AddOnSchemaVersion-- }, tenant.ErrSchemaMismatch},
	} {
		key := register(test.slug, test.database, test.edit)
		_, err := manager.GetPool(t.Context(), key)
		require.ErrorIs(t, err, test.want, test.slug)
		_, _, err = manager.Acquire(t.Context(), key)
		require.ErrorIs(t, err, test.want, test.slug)
	}
	require.Zero(t, configured.Load())
	require.Zero(t, manager.Stats().TotalPools)
	require.NoError(t, manager.PrewarmPools(t.Context()))
	require.EqualValues(t, 1, configured.Load())
	stats := manager.Stats()
	require.Len(t, stats.Tenants, 1)
	require.Equal(t, own, stats.Tenants[0].TenantID)
	mp, release, err := manager.Acquire(t.Context(), own)
	require.NoError(t, err)
	defer release()
	require.NoError(t, mp.Pool().Ping(t.Context()))
	require.EqualValues(t, 1, configured.Load())
}

func TestOpenPoolRechecksVersionsAndNewAddOn(t *testing.T) {
	registry := tenantdb.NewPostgresRegistry(testsupport.NewMetaDatabase(t)).WithActor("test")
	db := testsupport.NewSecurityTenants(t)[0]
	conn := db.Pool.Config().ConnConfig
	entry := &tenant.Tenant{
		Slug: "own", DisplayName: "Own", Status: tenant.StatusActive,
		DBName: conn.Database, DBHost: conn.Host, DBPort: int(conn.Port),
		Configuration: "store", SchemaVersion: version.ExpectedSchemaVersion,
	}
	require.NoError(t, registry.Create(t.Context(), entry))
	expected := entry.Schema()
	cfg := tenantdb.DefaultManagerConfig()
	cfg.DBUser, cfg.DBPassword = conn.User, conn.Password
	cfg.MinConnsPerTenant, cfg.MaxTotalPools = 0, 1
	cfg.StatusCheckPeriod = 20 * time.Millisecond
	manager := tenantdb.NewManager(cfg, registry, expected, logger.Default())
	t.Cleanup(manager.Close)
	ctx := t.Context()
	update := func(schema tenant.Schema, want error) {
		t.Helper()
		require.NoError(t, registry.UpdateSchema(ctx, entry.ID, schema))
		require.Eventually(t, func() bool {
			_, release, err := manager.Acquire(ctx, entry.ID)
			if err == nil {
				release()
			}
			return errors.Is(err, want)
		}, 5*time.Second, 5*time.Millisecond)
		_, err := manager.GetPool(ctx, entry.ID)
		require.ErrorIs(t, err, want)
	}

	held, release, err := manager.Acquire(ctx, entry.ID)
	require.NoError(t, err)
	defer release()
	_, err = held.Pool().Exec(ctx, "CREATE TABLE list_sample (value text)")
	require.NoError(t, err)
	spec := keyset.SortSpec{Field: "value"}
	initial, err := postgres.NewTenantTxManager(held).ResolveSortSpec(ctx, "list_sample", spec)
	require.NoError(t, err)
	require.Equal(t, "text", initial.FieldType)
	original := held.Columns()
	ahead := expected
	ahead.Version++
	update(ahead, tenant.ErrSchemaMismatch)
	require.NoError(t, held.Pool().Ping(ctx), "in-flight request can finish")
	require.NotSame(t, original, held.Columns())
	_, err = held.Pool().Exec(ctx, "ALTER TABLE list_sample ALTER COLUMN value TYPE int USING value::int")
	require.NoError(t, err)
	release()
	require.Eventually(t, func() bool { return manager.Stats().TotalPools == 0 }, 5*time.Second, 5*time.Millisecond)
	require.Error(t, held.Pool().Ping(ctx))
	_, _, err = manager.Acquire(ctx, entry.ID)
	require.ErrorIs(t, err, tenant.ErrSchemaMismatch)

	// After migration, the next request can create a new pool without a restart.
	require.NoError(t, registry.UpdateSchema(ctx, entry.ID, expected))
	reopened, releaseNext, err := manager.Acquire(ctx, entry.ID)
	require.NoError(t, err)
	defer releaseNext()
	require.NotSame(t, held, reopened)
	require.NoError(t, reopened.Pool().Ping(ctx))
	now, err := postgres.NewTenantTxManager(reopened).ResolveSortSpec(ctx, "list_sample", spec)
	require.NoError(t, err)
	require.Equal(t, "int4", now.FieldType)
	withAddOn := expected
	withAddOn.AddOn = "shop"
	update(withAddOn, tenant.ErrConfigurationMismatch)
	require.NoError(t, reopened.Pool().Ping(ctx))
	releaseNext()
	require.Eventually(t, func() bool { return manager.Stats().TotalPools == 0 }, 5*time.Second, 5*time.Millisecond)
}
