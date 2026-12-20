//go:build integration

package tenantdb

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type fixtureRegistry struct {
	tenant.Registry
	entries map[string]*tenant.Tenant
}

func (r fixtureRegistry) GetByID(_ context.Context, id string) (*tenant.Tenant, error) {
	entry, ok := r.entries[id]
	if !ok {
		return nil, tenant.ErrTenantNotFound
	}
	return entry, nil
}

func TestTenantPoolLifecycleConcurrentCreationReferencesAndShutdown(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	require.NotEmpty(t, dsn, "explicit disposable PostgreSQL required")
	config, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	log, err := logger.New(logger.Config{Level: "error"})
	require.NoError(t, err)
	registry := fixtureRegistry{entries: map[string]*tenant.Tenant{
		"a":        {ID: "a", DBHost: config.Host, DBPort: int(config.Port), DBName: config.Database, Status: tenant.StatusActive},
		"b":        {ID: "b", DBHost: config.Host, DBPort: int(config.Port), DBName: config.Database, Status: tenant.StatusActive},
		"disabled": {ID: "disabled", Status: tenant.StatusSuspended},
	}}
	settings := DefaultManagerConfig()
	settings.DBUser, settings.DBPassword = config.User, config.Password
	settings.MinConnsPerTenant, settings.MaxConnsPerTenant = 0, 2
	settings.MaxTotalPools = 1
	settings.HealthCheckPeriod, settings.PoolIdleTimeout, settings.StatusCheckPeriod = 0, 0, 0
	manager := NewManager(settings, registry, tenant.Schema{}, log)
	defer manager.Close()
	ctx := context.Background()
	_, err = manager.GetPool(ctx, "disabled")
	require.ErrorIs(t, err, tenant.ErrTenantNotActive)
	require.Zero(t, manager.Stats().TotalPools)
	var wg sync.WaitGroup
	pools, failures := make(chan *ManagedPool, 16), make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); pool, err := manager.GetPool(ctx, "a"); pools <- pool; failures <- err }()
	}
	wg.Wait()
	close(pools)
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	var first *ManagedPool
	for pool := range pools {
		if first == nil {
			first = pool
		}
		require.Same(t, first, pool)
	}
	require.Equal(t, 1, manager.Stats().TotalPools)
	_, err = manager.GetPool(ctx, "b")
	require.ErrorIs(t, err, tenant.ErrMaxPoolLimit)
	held, release, err := manager.Acquire(ctx, "a")
	require.NoError(t, err)
	require.Same(t, first, held)
	first.lastUsed.Store(time.Now().Add(-time.Hour).Unix())
	manager.config.PoolIdleTimeout = time.Minute // background eviction disabled for this deterministic fixture
	manager.evictIdlePools()
	require.Equal(t, 1, manager.Stats().TotalPools)
	require.Equal(t, 1, manager.Stats().Tenants[0].ActiveRefs)
	release()
	release() // a second release is a no-op
	require.Zero(t, manager.Stats().Tenants[0].ActiveRefs)
	manager.evictIdlePools()
	require.Zero(t, manager.Stats().TotalPools)
	second, err := manager.GetPool(ctx, "b")
	require.NoError(t, err)
	require.NoError(t, second.Pool().Ping(ctx))
	manager.Close()
	require.Zero(t, manager.Stats().TotalPools)
	require.Error(t, second.Pool().Ping(ctx))
	_, err = manager.GetPool(ctx, "a")
	require.ErrorIs(t, err, context.Canceled)
}

// liveRegistry is a registry whose only tenant the test suspends and activates.
type liveRegistry struct {
	tenant.Registry
	mu    sync.Mutex
	entry tenant.Tenant
}

func (r *liveRegistry) setStatus(status tenant.Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entry.Status = status
}

func (r *liveRegistry) GetByID(context.Context, string) (*tenant.Tenant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.entry
	return &entry, nil
}

func (r *liveRegistry) ListActive(ctx context.Context) ([]*tenant.Tenant, error) {
	entry, err := r.GetByID(ctx, "")
	if err != nil || !entry.IsActive() {
		return nil, err
	}
	return []*tenant.Tenant{entry}, nil
}

func TestSuspendedTenantIsNotServedThroughAnOpenPool(t *testing.T) {
	config, err := pgx.ParseConfig(os.Getenv("METAPUS_TEST_DATABASE_DSN"))
	require.NoError(t, err)
	log, err := logger.New(logger.Config{Level: "error"})
	require.NoError(t, err)
	registry := &liveRegistry{entry: tenant.Tenant{ID: "a", DBHost: config.Host, DBPort: int(config.Port), DBName: config.Database, Status: tenant.StatusActive}}
	settings := DefaultManagerConfig()
	require.Positive(t, settings.StatusCheckPeriod, "the check is on by default")
	settings.DBUser, settings.DBPassword = config.User, config.Password
	settings.MinConnsPerTenant = 0
	settings.StatusCheckPeriod = 10 * time.Millisecond
	manager := NewManager(settings, registry, tenant.Schema{}, log)
	defer manager.Close()

	held, release, err := manager.Acquire(t.Context(), "a")
	require.NoError(t, err)
	registry.setStatus(tenant.StatusSuspended)
	require.Eventually(t, func() bool {
		_, releaseNext, err := manager.Acquire(t.Context(), "a")
		if err == nil {
			releaseNext()
		}
		return errors.Is(err, tenant.ErrTenantNotActive)
	}, 5*time.Second, 5*time.Millisecond)

	require.NoError(t, held.Pool().Ping(t.Context()), "a running request finishes on its pool")
	release()
	require.Eventually(t, func() bool { return manager.Stats().TotalPools == 0 }, 5*time.Second, 5*time.Millisecond)
	_, _, err = manager.Acquire(t.Context(), "a")
	require.ErrorIs(t, err, tenant.ErrTenantNotActive)

	registry.setStatus(tenant.StatusActive)
	reopened, releaseReopened, err := manager.Acquire(t.Context(), "a")
	require.NoError(t, err)
	require.NotSame(t, held, reopened)
	require.NoError(t, reopened.Pool().Ping(t.Context()))
	releaseReopened()
}
