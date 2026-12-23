//go:build integration

package worker

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// One metadata database registers tenants of several applications. Every
// tenant database here is migrated and has a message in its outbox, so only
// the worker's choice of tenants keeps it from another's.
func TestTheWorkerRunsJobsOnlyForItsOwnTenants(t *testing.T) {
	app := none.New()
	expected, err := configuration.ExpectedSchema(app)
	require.NoError(t, err)
	registry := tenantdb.NewPostgresRegistry(testsupport.NewMetaDatabase(t)).WithActor("test")

	first := testsupport.NewSecurityTenants(t, configuration.MigrationOptions(app)...)
	second := testsupport.NewSecurityTenants(t, configuration.MigrationOptions(app)...)
	schemas := map[string]tenant.Schema{"own": expected, "crypto": expected, "addon": expected, "outdated": expected}
	databases := map[string]*testsupport.SecurityTenant{"own": first[0], "crypto": first[1], "addon": second[0], "outdated": second[1]}
	change := func(slug string, edit func(*tenant.Schema)) {
		schema := schemas[slug]
		edit(&schema)
		schemas[slug] = schema
	}
	change("crypto", func(s *tenant.Schema) { s.Configuration = "crypto" })
	change("addon", func(s *tenant.Schema) { s.AddOn = "shop" })
	change("outdated", func(s *tenant.Schema) { s.Version-- })

	var user, password string
	for slug, schema := range schemas {
		// What a migrated database reports is what the worker expects.
		applied, err := migration.AppliedSchema(t.Context(), databases[slug].Pool, none.Name, "")
		require.NoError(t, err)
		require.Equal(t, expected, applied)

		config := databases[slug].Pool.Config().ConnConfig
		user, password = config.User, config.Password
		entry := tenantAt(databases[slug].ID.String(), schema)
		entry.Slug, entry.DisplayName = slug, slug
		entry.DBName, entry.DBHost, entry.DBPort = config.Database, config.Host, int(config.Port)
		require.NoError(t, registry.Create(t.Context(), entry))
		stored, err := registry.GetByID(t.Context(), entry.ID)
		require.NoError(t, err)
		require.Equal(t, schema, stored.Schema(), "a tenant is registered with its schema")
		_, err = databases[slug].Pool.Exec(t.Context(), `
			INSERT INTO sys_outbox (id, aggregate_type, aggregate_id, event_type, payload)
			VALUES ($1, 'probe', $1, 'probe.created', '{}')`, id.New())
		require.NoError(t, err)
	}

	settings := tenantdb.DefaultManagerConfig()
	settings.DBUser, settings.DBPassword = user, password
	settings.MinConnsPerTenant = 0
	settings.HealthCheckPeriod, settings.PoolIdleTimeout, settings.StatusCheckPeriod = 0, 0, 0
	settings.ConfigurePool = postgres.ConfigurePool
	log, err := logger.New(logger.Config{Level: "fatal"})
	require.NoError(t, err)
	manager := tenantdb.NewManager(settings, registry, expected, log)
	defer manager.Close()

	var mu sync.Mutex
	var built []string
	part := configuration.Worker{Tenant: func(_ context.Context, env configuration.TenantEnv) (configuration.TenantWorker, error) {
		mu.Lock()
		defer mu.Unlock()
		built = append(built, env.Tenant.Slug)
		return configuration.TenantWorker{}, nil
	}}
	worker := NewMultiTenantWorker(manager, log, expected, configuration.Compose(app), part, nil)

	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	running := make(map[string]context.CancelFunc)
	var runningMu sync.Mutex
	refresh := func() []string {
		worker.refreshTenants(ctx, &wg, running, &runningMu)
		return slices.Sorted(maps.Keys(running))
	}
	ids := func(slugs ...string) []string {
		result := make([]string, 0, len(slugs))
		for _, slug := range slugs {
			result = append(result, databases[slug].ID.String())
		}
		return slices.Sorted(slices.Values(result))
	}
	messageStatus := func(slug string) (status string) {
		require.NoError(t, databases[slug].Pool.QueryRow(t.Context(), `SELECT status::text FROM sys_outbox WHERE aggregate_type = 'probe'`).Scan(&status))
		return status
	}
	published := func(slug string) func() bool {
		return func() bool { return messageStatus(slug) == "published" }
	}

	require.Equal(t, ids("own"), refresh())
	require.Eventually(t, published("own"), 20*time.Second, 50*time.Millisecond)

	// Migrated, the outdated tenant is taken at the next refresh.
	require.Equal(t, "pending", messageStatus("outdated"))
	require.NoError(t, registry.UpdateSchema(t.Context(), databases["outdated"].ID.String(), expected))
	require.Equal(t, ids("own", "outdated"), refresh())
	require.Eventually(t, published("outdated"), 20*time.Second, 50*time.Millisecond)

	// Migrated ahead of this worker, a running tenant is let go.
	newer := expected
	newer.Version++
	require.NoError(t, registry.UpdateSchema(t.Context(), databases["own"].ID.String(), newer))
	require.Equal(t, ids("outdated"), refresh())

	cancel()
	wg.Wait()
	for _, slug := range []string{"crypto", "addon"} {
		require.Equal(t, "pending", messageStatus(slug))
		var jobs int
		require.NoError(t, databases[slug].Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM sys_worker_jobs`).Scan(&jobs))
		require.Zero(t, jobs, "no job ran in %s", slug)
	}
	require.Equal(t, []string{"own", "outdated"}, built)
}
