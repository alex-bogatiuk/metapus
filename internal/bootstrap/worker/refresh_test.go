package worker

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// panickingRegistry lists one tenant and panics while broken. Its lookups
// count the attempts of that tenant's worker to start.
type panickingRegistry struct {
	tenant.Registry
	entry   *tenant.Tenant
	broken  atomic.Bool
	lookups atomic.Int32
}

func (r *panickingRegistry) ListActive(context.Context) ([]*tenant.Tenant, error) {
	if r.broken.Load() {
		panic("registry defect")
	}
	return []*tenant.Tenant{r.entry}, nil
}

func (r *panickingRegistry) GetByID(context.Context, string) (*tenant.Tenant, error) {
	r.lookups.Add(1)
	return nil, errors.New("no database in this test")
}

func newRefreshFixture(t *testing.T) (*MultiTenantWorker, *panickingRegistry) {
	t.Helper()
	log, err := logger.New(logger.Config{Level: "fatal"})
	require.NoError(t, err)
	expected := tenant.Schema{Configuration: none.Name, Version: 1, ConfigurationVersion: 1}
	registry := &panickingRegistry{entry: tenantAt("acme", expected)}
	manager := tenantdb.NewManager(tenantdb.ManagerConfig{}, registry, expected, log)
	t.Cleanup(manager.Close)
	return NewMultiTenantWorker(manager, log, expected, configuration.Compose(none.New()), configuration.Worker{}, nil), registry
}

func TestPanickedRefreshLeavesStartedTenantsWorking(t *testing.T) {
	w, registry := newRefreshFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	started, mu := map[string]context.CancelFunc{}, sync.Mutex{}

	// A panic before the first tenant starts is not final either.
	registry.broken.Store(true)
	w.tryRefresh(ctx, &wg, started, &mu)
	require.Empty(t, started)
	registry.broken.Store(false)
	w.tryRefresh(ctx, &wg, started, &mu)
	require.Contains(t, started, "acme")

	registry.broken.Store(true)
	w.tryRefresh(ctx, &wg, started, &mu)
	require.Contains(t, started, "acme")
	before := registry.lookups.Load()
	require.Eventually(t, func() bool { return registry.lookups.Load() > before }, 10*time.Second, 5*time.Millisecond,
		"the supervisor of the started tenant keeps working")
}

func TestWorkerRunSurvivesPanickedRefresh(t *testing.T) {
	w, registry := newRefreshFixture(t)
	registry.broken.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	w.Run(ctx)
	require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded, "Run ends with its context and not with the panic")
}
