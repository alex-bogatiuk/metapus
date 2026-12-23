//go:build integration

package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

type recoveringWorkerRegistry struct {
	tenant.Registry
	entry   *tenant.Tenant
	lookups atomic.Int32
}

func (r *recoveringWorkerRegistry) ListActive(context.Context) ([]*tenant.Tenant, error) {
	return []*tenant.Tenant{r.entry}, nil
}
func (r *recoveringWorkerRegistry) GetByID(context.Context, string) (*tenant.Tenant, error) {
	if r.lookups.Add(1) == 1 {
		return nil, errors.New("temporary registry outage")
	}
	return r.entry, nil
}

func workerTenant(config *pgx.ConnConfig, expected tenant.Schema) *tenant.Tenant {
	return &tenant.Tenant{ID: id.New().String(), Configuration: expected.Configuration, SchemaVersion: expected.Version, ConfigurationSchemaVersion: expected.ConfigurationVersion, DBHost: config.Host, DBPort: int(config.Port), DBName: config.Database, Status: tenant.StatusActive}
}

func workerPoolSettings(config *pgx.ConnConfig) tenantdb.ManagerConfig {
	settings := tenantdb.DefaultManagerConfig()
	settings.DBUser, settings.DBPassword = config.User, config.Password
	settings.MinConnsPerTenant, settings.MaxConnsPerTenant = 0, 10
	settings.HealthCheckPeriod, settings.PoolIdleTimeout, settings.StatusCheckPeriod = 0, 0, 0
	return settings
}

func TestWorkerReliabilityTenantStartsAfterTransientInitializationFailure(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("METAPUS_TEST_DATABASE_DSN is required")
	}
	config, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	expected, err := configuration.ExpectedSchema(none.New())
	require.NoError(t, err)
	registry := &recoveringWorkerRegistry{entry: workerTenant(config, expected)}
	settings := workerPoolSettings(config)
	log, err := logger.New(logger.Config{Level: "error"})
	require.NoError(t, err)
	manager := tenantdb.NewManager(settings, registry, expected, log)
	defer manager.Close()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	defer func() { otel.SetMeterProvider(previous); _ = provider.Shutdown(context.Background()) }()
	// The empty configuration's part: the platform's jobs alone, no Vault.
	part, err := none.New().Worker(t.Context(), configuration.WorkerEnv{Logger: log})
	require.NoError(t, err)
	worker := NewMultiTenantWorker(manager, log, expected, configuration.Compose(none.New()), part, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	require.Eventually(t, func() bool {
		var data metricdata.ResourceMetrics
		if reader.Collect(t.Context(), &data) != nil {
			return false
		}
		for _, scope := range data.ScopeMetrics {
			for _, metric := range scope.Metrics {
				if metric.Name != "worker.component.ready" {
					continue
				}
				gauge, ok := metric.Data.(metricdata.Gauge[int64])
				if !ok {
					continue
				}
				for _, point := range gauge.DataPoints {
					if point.Value == 1 {
						return true
					}
				}
			}
		}
		return false
	}, 10*time.Second, 25*time.Millisecond)
	require.GreaterOrEqual(t, registry.lookups.Load(), int32(2))
	require.Equal(t, 1, manager.Stats().Tenants[0].ActiveRefs)
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("tenant worker did not drain")
	}
	require.Zero(t, manager.Stats().Tenants[0].ActiveRefs)
}

type fixedWorkerRegistry struct {
	tenant.Registry
	tenants []*tenant.Tenant
}

func (r fixedWorkerRegistry) ListActive(context.Context) ([]*tenant.Tenant, error) {
	return r.tenants, nil
}
func (r fixedWorkerRegistry) GetByID(_ context.Context, tenantID string) (*tenant.Tenant, error) {
	for _, entry := range r.tenants {
		if entry.ID == tenantID {
			return entry, nil
		}
	}
	return nil, errors.New("unknown tenant")
}

// A panic outside a supervisor would end this test's process, as it would the
// worker's.
func TestWorkerReliabilityComponentPanicStaysInItsComponent(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("METAPUS_TEST_DATABASE_DSN is required")
	}
	config, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	expected, err := configuration.ExpectedSchema(none.New())
	require.NoError(t, err)
	broken, healthy := workerTenant(config, expected), workerTenant(config, expected)
	path := filepath.Join(t.TempDir(), "worker.log")
	log, err := logger.New(logger.Config{Level: "error", OutputPaths: []string{path}})
	require.NoError(t, err)
	manager := tenantdb.NewManager(workerPoolSettings(config), fixedWorkerRegistry{tenants: []*tenant.Tenant{broken, healthy}}, expected, log)
	defer manager.Close()

	var panics, unsupervised, denied atomic.Int32
	starts := map[string]*atomic.Int32{broken.ID: {}, healthy.ID: {}}
	beats := map[string]*atomic.Int32{broken.ID: {}, healthy.ID: {}}
	part := configuration.Worker{Tenant: func(_ context.Context, env configuration.TenantEnv) (configuration.TenantWorker, error) {
		tenantID := env.Tenant.ID
		components := []configuration.Component{{Name: "neighbour", Supervised: true, Run: func(ctx context.Context, ready func(bool)) error {
			starts[tenantID].Add(1)
			if security.GetDataScope(ctx).CanMutate() != nil {
				denied.Add(1)
			}
			ready(true)
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-ticker.C:
					beats[tenantID].Add(1)
				}
			}
		}}}
		if tenantID == broken.ID {
			components = append(components,
				configuration.Component{Name: "broken", Supervised: true, Run: func(context.Context, func(bool)) error {
					panics.Add(1)
					panic("component defect")
				}},
				configuration.Component{Name: "broken.unsupervised", Run: func(ctx context.Context, _ func(bool)) error {
					if security.GetDataScope(ctx).CanMutate() != nil {
						denied.Add(1)
					}
					unsupervised.Add(1)
					panic("unsupervised defect")
				}})
		}
		return configuration.TenantWorker{Components: components}, nil
	}}
	worker := NewMultiTenantWorker(manager, log, expected, configuration.Compose(none.New()), part, nil)
	ctx, cancel := context.WithCancel(logger.WithLogger(t.Context(), log))
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()

	require.Eventually(t, func() bool { return panics.Load() >= 2 && unsupervised.Load() == 1 }, 15*time.Second, 10*time.Millisecond,
		"the supervisor restarts the component that panicked")
	require.Zero(t, denied.Load(), "a component works with the platform's rights")
	before := map[string]int32{broken.ID: beats[broken.ID].Load(), healthy.ID: beats[healthy.ID].Load()}
	require.Eventually(t, func() bool {
		return beats[broken.ID].Load() > before[broken.ID] && beats[healthy.ID].Load() > before[healthy.ID]
	}, 10*time.Second, 10*time.Millisecond, "the other component and the other tenant keep working")
	for tenantID, count := range starts {
		require.EqualValues(t, 1, count.Load(), "a neighbour of tenant %s was restarted", tenantID)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("tenant workers did not drain")
	}
	for _, stats := range manager.Stats().Tenants {
		require.Zero(t, stats.ActiveRefs)
	}
	written, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(written), "component defect")
	require.Contains(t, string(written), "unsupervised defect")
	require.Contains(t, string(written), "TestWorkerReliabilityComponentPanicStaysInItsComponent", "the stack names the component's code")
	require.Contains(t, string(written), broken.ID)
}
