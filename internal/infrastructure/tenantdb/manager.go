package tenantdb

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	tenantcore "github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/workerjob"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// ManagerConfig configures MultiTenantManager behavior.
type ManagerConfig struct {
	// Database credentials for tenant databases
	DBUser     string
	DBPassword string

	// Pool settings (per tenant)
	MaxConnsPerTenant int32
	MinConnsPerTenant int32

	// Connection settings
	ConnectTimeout time.Duration

	// Lifecycle settings
	MaxTotalPools     int           // Max simultaneous pools (0 = unlimited)
	PoolIdleTimeout   time.Duration // Close pool after inactivity (0 = never)
	HealthCheckPeriod time.Duration // How often to check pool health
	// StatusCheckPeriod is the interval for rechecking the status and schema
	// of tenants with open pools (0 = never checked).
	StatusCheckPeriod time.Duration

	// ConfigurePool injects infrastructure-specific connection setup. Product
	// entry points use it to install the PostgreSQL JSON v2 codecs without
	// coupling the tenant manager to an infrastructure package.
	ConfigurePool func(*pgxpool.Config)
}

// DefaultManagerConfig returns production-safe defaults.
func DefaultManagerConfig() ManagerConfig {
	return ManagerConfig{
		MaxConnsPerTenant: 10,
		MinConnsPerTenant: 2,
		ConnectTimeout:    10 * time.Second,
		MaxTotalPools:     100,
		PoolIdleTimeout:   30 * time.Minute,
		HealthCheckPeriod: 1 * time.Minute,
		StatusCheckPeriod: 10 * time.Second,
	}
}

// ManagedPool wraps pgxpool.Pool with lifecycle tracking.
type ManagedPool struct {
	columns  *Columns
	pool     *pgxpool.Pool
	tenant   *tenantcore.Tenant
	lastUsed atomic.Int64 // Unix timestamp
	refCount atomic.Int32 // Active requests using this pool
	// unhealthySince is set when health check fails (unix timestamp). 0 means healthy/unknown.
	unhealthySince atomic.Int64

	// mu orders taking a reference against both revocation and closing.
	mu      sync.Mutex
	blocked error // last rejection from the registry check, nil when eligible
	closed  bool
}

// Touch updates last used timestamp.
func (mp *ManagedPool) Touch() {
	mp.lastUsed.Store(time.Now().Unix())
}

// Columns returns the metadata for this pool generation.
func (mp *ManagedPool) Columns() *Columns {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	if mp.columns == nil {
		mp.columns = new(Columns)
	}
	return mp.columns
}

// Pool returns underlying pgxpool.Pool.
func (mp *ManagedPool) Pool() *pgxpool.Pool {
	return mp.pool
}

// Tenant returns tenant info.
func (mp *ManagedPool) Tenant() *tenantcore.Tenant {
	return mp.tenant
}

func (mp *ManagedPool) rejection() error {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	return mp.blocked
}

// acquire rechecks eligibility under the lock: a status check can run
// between GetPool and taking the reference.
func (mp *ManagedPool) acquire() bool {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	if mp.closed || mp.blocked != nil {
		return false
	}
	mp.refCount.Add(1)
	return true
}

func (mp *ManagedPool) release() {
	mp.refCount.Add(-1)
}

// block records the registry's verdict and returns the previous one.
func (mp *ManagedPool) block(rejection error) (previous error) {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	previous, mp.blocked = mp.blocked, rejection
	// A held request can outlive a schema change and its rollback.
	// Leave that request its snapshot, but never reuse it on readmission.
	if rejection != nil {
		mp.columns = nil
	}
	return previous
}

// closeIfIdle marks the pool closed unless somebody holds a reference or it
// is closed already, and calls remove under the lock.
func (mp *ManagedPool) closeIfIdle(remove func()) bool {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	if mp.closed || mp.refCount.Load() > 0 {
		return false
	}
	mp.closed = true
	remove()
	return true
}

// errPoolClosing is returned when the tenant's pool kept closing under
// Acquire: each lookup found a pool that was being evicted.
var errPoolClosing = errors.New("tenant pool is closing")

// Manager manages database connections for multiple tenants.
// Thread-safe for concurrent access.
type Manager struct {
	config   ManagerConfig
	registry tenantcore.Registry
	expected tenantcore.Schema

	pools     sync.Map // map[tenantID]*ManagedPool
	poolCount atomic.Int32

	sf singleflight.Group

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	log    *logger.Logger
	// Shutdown waits for pool creation and rejects subsequent requests.
	lifecycle sync.RWMutex
}

// NewManager creates a new multi-tenant connection manager.
func NewManager(cfg ManagerConfig, registry tenantcore.Registry, expected tenantcore.Schema, log *logger.Logger) *Manager {
	log = log.WithComponent("tenant-manager")
	ctx, cancel := context.WithCancel(logger.WithLogger(context.Background(), log))

	m := &Manager{
		config:   cfg,
		registry: registry,
		expected: expected,
		ctx:      ctx,
		cancel:   cancel,
		log:      log,
	}

	// Start background workers
	if cfg.PoolIdleTimeout > 0 {
		m.wg.Go(func() { m.runEvery(cfg.PoolIdleTimeout/2, m.evictIdlePools) })
	}

	if cfg.HealthCheckPeriod > 0 {
		m.wg.Go(func() { m.runEvery(cfg.HealthCheckPeriod, m.checkPoolsHealth) })
	}

	if cfg.StatusCheckPeriod > 0 {
		m.wg.Go(func() { m.runEvery(cfg.StatusCheckPeriod, m.checkTenantStatuses) })
	}

	m.log.Info("multi-tenant manager started",
		"max_pools", cfg.MaxTotalPools,
		"idle_timeout", cfg.PoolIdleTimeout,
		"health_check_period", cfg.HealthCheckPeriod,
		"status_check_period", cfg.StatusCheckPeriod,
	)

	return m
}

// poolRejection is shared by cold lookups, prewarming and open-pool checks.
// A missing tenant in the active list is suspended or no longer registered.
func (m *Manager) poolRejection(t *tenantcore.Tenant) error {
	if t == nil {
		return tenantcore.ErrTenantNotActive
	}
	schema := t.Schema()
	switch {
	case !schema.SameStack(m.expected):
		return tenantcore.ErrConfigurationMismatch
	case !t.CanCreatePool():
		return tenantcore.ErrTenantNotActive
	case !schema.Matches(m.expected):
		return tenantcore.ErrSchemaMismatch
	default:
		return nil
	}
}

// GetPool returns the tenant's pool, creating it if needed.
func (m *Manager) GetPool(ctx context.Context, tenantID string) (*ManagedPool, error) {
	m.lifecycle.RLock()
	defer m.lifecycle.RUnlock()
	if err := m.ctx.Err(); err != nil {
		return nil, err
	}
	var mp *ManagedPool
	if val, ok := m.pools.Load(tenantID); ok {
		mp = val.(*ManagedPool)
	} else {
		var err error
		mp, err = m.createPool(ctx, tenantID)
		if err != nil {
			return nil, err
		}
	}
	// A singleflight waiter can also receive a previously cached pool.
	if err := mp.rejection(); err != nil {
		return nil, err
	}
	mp.Touch()
	return mp, nil
}

// Acquire returns tenantID's pool with a reference held: the pool is not
// closed by eviction or a failed health check until release is called
// (release is safe to call more than once). Unlike GetPool followed by a
// separate reference, it never hands out a pool that is being closed.
func (m *Manager) Acquire(ctx context.Context, tenantID string) (*ManagedPool, func(), error) {
	for range 3 {
		mp, err := m.GetPool(ctx, tenantID)
		if err != nil {
			return nil, nil, err
		}
		if mp.acquire() {
			return mp, sync.OnceFunc(mp.release), nil
		}
		// Revoked or closed between lookup and reference. Look up the
		// rejection or a replacement pool on the next attempt.
	}
	return nil, nil, fmt.Errorf("acquire pool for tenant %s: %w", tenantID, errPoolClosing)
}

// createPool creates a new connection pool for tenant.
func (m *Manager) createPool(ctx context.Context, tenantID string) (*ManagedPool, error) {
	v, err, _ := m.sf.Do(tenantID, func() (any, error) {
		// A previous flight may have finished between the cache miss and Do.
		if val, ok := m.pools.Load(tenantID); ok {
			return val.(*ManagedPool), nil
		}

		// Every caller waiting on this tenant shares the result, so the
		// creation must not end when the first caller's request does: it keeps
		// that request's values (trace, logger) but not its cancellation.
		createCtx := context.WithoutCancel(ctx)
		if m.config.ConnectTimeout > 0 {
			var cancel context.CancelFunc
			createCtx, cancel = context.WithTimeout(createCtx, m.config.ConnectTimeout)
			defer cancel()
		}

		// Reserve pool slot (pre-increment to prevent TOCTOU race). It is given
		// back unless this call stores the pool, after a panic as well: the
		// caller tries again, and lost slots would add up to the limit.
		newCount := m.poolCount.Add(1)
		stored := false
		defer func() {
			if !stored {
				m.poolCount.Add(-1)
			}
		}()
		if m.config.MaxTotalPools > 0 && int(newCount) > m.config.MaxTotalPools {
			return nil, fmt.Errorf("%w (%d)", tenantcore.ErrMaxPoolLimit, m.config.MaxTotalPools)
		}

		// Get tenant info from registry
		tenant, err := m.registry.GetByID(createCtx, tenantID)
		if err != nil {
			if errors.Is(err, tenantcore.ErrTenantNotFound) {
				return nil, err
			}
			return nil, fmt.Errorf("tenant lookup failed: %w", err)
		}

		if err := m.poolRejection(tenant); err != nil {
			switch {
			case errors.Is(err, tenantcore.ErrConfigurationMismatch):
				return nil, fmt.Errorf("%w: got %s, expected %s", err, tenant.Schema().Stack(), m.expected.Stack())
			case errors.Is(err, tenantcore.ErrSchemaMismatch):
				return nil, fmt.Errorf("%w: got %s, expected %s", err, tenant.Schema().Versions(), m.expected.Versions())
			}
			return nil, err
		}

		// Build DSN and create pool config
		dsn := DSN(tenant, m.config.DBUser, m.config.DBPassword)

		poolCfg, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			return nil, fmt.Errorf("parse dsn for tenant %s: %w", tenantID, err)
		}

		poolCfg.MaxConns = m.config.MaxConnsPerTenant
		poolCfg.MinConns = m.config.MinConnsPerTenant
		// Zero disables this manager's loop, not pgxpool's internal maintenance.
		// Keep pgxpool's positive default to avoid a zero-duration ticker panic.
		if m.config.HealthCheckPeriod > 0 {
			poolCfg.HealthCheckPeriod = m.config.HealthCheckPeriod
		}
		poolCfg.ConnConfig.ConnectTimeout = m.config.ConnectTimeout
		if m.config.ConfigurePool != nil {
			m.config.ConfigurePool(poolCfg)
		}

		pool, err := pgxpool.NewWithConfig(createCtx, poolCfg)
		if err != nil {
			return nil, fmt.Errorf("create pool for tenant %s: %w", tenantID, err)
		}

		// Verify connection
		if err := pool.Ping(createCtx); err != nil {
			pool.Close()
			return nil, fmt.Errorf("ping tenant %s: %w", tenantID, err)
		}

		mp := &ManagedPool{
			pool:   pool,
			tenant: tenant,
		}
		mp.Touch()

		// Store (handle race condition — another goroutine might have created it
		// just before we entered singleflight, or if singleflight is bypassed)
		actual, loaded := m.pools.LoadOrStore(tenantID, mp)
		if loaded {
			// Another goroutine created pool first, close ours and return theirs
			pool.Close()
			return actual.(*ManagedPool), nil
		}
		stored = true

		m.log.Info("created pool for tenant",
			"tenant_id", tenantID,
			"db_name", tenant.DBName,
			"total_pools", m.poolCount.Load(),
		)

		return mp, nil
	})

	if err != nil {
		return nil, err
	}
	return v.(*ManagedPool), nil
}

// runEvery calls pass each period until the manager closes. A pass compares
// the open pools with the current state from the beginning, so one that
// panicked is logged and left to the next, like one that failed.
func (m *Manager) runEvery(period time.Duration, pass func()) {
	ticker := time.NewTicker(period)
	defer ticker.Stop()

	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			_ = workerjob.Protect(m.ctx, func(context.Context) error { pass(); return nil })
		}
	}
}

// evictIdlePools closes pools that haven't been used recently.
func (m *Manager) evictIdlePools() {
	threshold := time.Now().Add(-m.config.PoolIdleTimeout).Unix()

	m.pools.Range(func(key, value any) bool {
		tenantID := key.(string)
		mp := value.(*ManagedPool)

		// Don't evict if actively in use (closeIdlePool re-checks under the
		// pool's lock).
		if mp.refCount.Load() > 0 {
			return true
		}

		// If pool was marked unhealthy and is not in use, close it ASAP.
		if mp.unhealthySince.Load() > 0 {
			m.closeIdlePool(tenantID, mp, "unhealthy pool (no active refs)")
			return true
		}

		if mp.lastUsed.Load() < threshold {
			m.closeIdlePool(tenantID, mp, "idle timeout")
		}

		return true
	})
}

// checkPoolsHealth pings all pools and closes unhealthy ones.
func (m *Manager) checkPoolsHealth() {
	m.pools.Range(func(key, value any) bool {
		tenantID := key.(string)
		mp := value.(*ManagedPool)

		if mp.rejection() != nil {
			return true
		}

		// Create timeout per pool, not globally, to prevent cascading failures
		ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
		defer cancel()

		if err := mp.pool.Ping(ctx); err != nil {
			if mp.unhealthySince.Load() == 0 {
				mp.unhealthySince.Store(time.Now().Unix())
			}
			m.log.Warn("pool health check failed",
				"tenant_id", tenantID,
				"error", err,
			)
			// Never close pools that are currently used by active requests.
			// Close as soon as refCount reaches zero (see eviction loop).
			m.closeIdlePool(tenantID, mp, "health check failed")
			return true
		}

		// Healthy again.
		if mp.unhealthySince.Load() != 0 {
			mp.unhealthySince.Store(0)
		}
		return true
	})
}

// checkTenantStatuses compares the open pools with the registry's active
// tenants. When the registry does not answer, the pools keep their last known
// state: an outage of the meta database must not stop working tenants.
func (m *Manager) checkTenantStatuses() {
	// Taken before the query: a pool opened while it runs belongs to a tenant
	// activated after the list was read.
	open := make(map[string]*ManagedPool)
	m.pools.Range(func(key, value any) bool {
		open[key.(string)] = value.(*ManagedPool)
		return true
	})
	if len(open) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	defer cancel()
	tenants, err := m.registry.ListActive(ctx)
	if err != nil {
		if m.ctx.Err() == nil {
			m.log.Warn("tenant status check failed", "error", err)
		}
		return
	}
	active := make(map[string]*tenantcore.Tenant, len(tenants))
	for _, t := range tenants {
		active[t.ID] = t
	}

	for tenantID, mp := range open {
		rejection := m.poolRejection(active[tenantID])
		previous := mp.block(rejection)
		if previous != rejection {
			if errors.Is(rejection, tenantcore.ErrSchemaMismatch) {
				m.log.Errorw("tenant pool blocked by schema change", "tenant_id", tenantID,
					"tenant_schema", active[tenantID].Schema().Versions(), "expected_schema", m.expected.Versions())
			} else {
				m.log.Infow("tenant pool eligibility changed", "tenant_id", tenantID, "rejection", rejection)
			}
		}
		if rejection != nil {
			m.closeIdlePool(tenantID, mp, rejection.Error())
		}
	}
}

// closeIdlePool closes mp if nobody holds a reference to it. Eviction, the
// health check and the status check may reach the same pool: only the first
// closes it and gives its slot back.
func (m *Manager) closeIdlePool(tenantID string, mp *ManagedPool, reason string) bool {
	// Removed under the lock, so an Acquire that saw the closed pool finds
	// the map without it when it looks again.
	var removed bool
	if !mp.closeIfIdle(func() { removed = m.pools.CompareAndDelete(tenantID, mp) }) {
		return false
	}

	mp.pool.Close()
	if removed {
		m.poolCount.Add(-1)
	}

	m.log.Info("closed pool",
		"tenant_id", tenantID,
		"reason", reason,
		"total_pools", m.poolCount.Load(),
	)
	return true
}

// Close shuts down manager and all pools gracefully.
func (m *Manager) Close() {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	if m.ctx.Err() != nil {
		return
	}
	m.log.Info("shutting down multi-tenant manager...")

	// Stop background workers
	m.cancel()
	m.wg.Wait()

	// Close all pools and remove from map
	var poolsClosed int
	m.pools.Range(func(key, value any) bool {
		mp := value.(*ManagedPool)
		mp.mu.Lock()
		mp.closed = true
		mp.mu.Unlock()
		mp.pool.Close()
		m.pools.Delete(key)
		poolsClosed++
		return true
	})
	m.poolCount.Store(0)

	m.log.Info("multi-tenant manager closed", "pools_closed", poolsClosed)
}

// Stats returns current manager statistics.
func (m *Manager) Stats() ManagerStats {
	var stats ManagerStats
	stats.TotalPools = int(m.poolCount.Load())

	m.pools.Range(func(key, value any) bool {
		mp := value.(*ManagedPool)
		poolStats := mp.pool.Stat()

		stats.TotalConns += int(poolStats.TotalConns())
		stats.IdleConns += int(poolStats.IdleConns())
		stats.AcquiredConns += int(poolStats.AcquiredConns())

		stats.Tenants = append(stats.Tenants, TenantPoolStats{
			TenantID:      key.(string),
			DBName:        mp.tenant.DBName,
			TotalConns:    int(poolStats.TotalConns()),
			IdleConns:     int(poolStats.IdleConns()),
			AcquiredConns: int(poolStats.AcquiredConns()),
			ActiveRefs:    int(mp.refCount.Load()),
			LastUsed:      time.Unix(mp.lastUsed.Load(), 0),
		})
		return true
	})

	return stats
}

// ManagerStats contains manager runtime statistics.
type ManagerStats struct {
	TotalPools    int
	TotalConns    int
	IdleConns     int
	AcquiredConns int
	Tenants       []TenantPoolStats
}

// TenantPoolStats contains per-tenant pool statistics.
type TenantPoolStats struct {
	TenantID      string
	DBName        string
	TotalConns    int
	IdleConns     int
	AcquiredConns int
	ActiveRefs    int
	LastUsed      time.Time
}

// GetActiveTenants returns list of all active tenants from registry.
func (m *Manager) GetActiveTenants(ctx context.Context) ([]*tenantcore.Tenant, error) {
	return m.registry.ListActive(ctx)
}

// GetRegistry returns the tenant registry.
func (m *Manager) GetRegistry() tenantcore.Registry {
	return m.registry
}

// PrewarmPools creates pools only for active tenants at the expected schema.
// Useful for reducing latency on first requests.
func (m *Manager) PrewarmPools(ctx context.Context) error {
	tenants, err := m.registry.ListActive(ctx)
	if err != nil {
		return fmt.Errorf("list active tenants: %w", err)
	}

	var eligible int
	var wg sync.WaitGroup
	errCh := make(chan error, len(tenants))

	for _, t := range tenants {
		if m.poolRejection(t) != nil {
			continue
		}
		eligible++
		wg.Add(1)
		go func(tenant *tenantcore.Tenant) {
			defer wg.Done()

			err := workerjob.Protect(tenantcore.WithTenant(ctx, tenant), func(ctx context.Context) error {
				_, err := m.GetPool(ctx, tenant.ID)
				return err
			})
			if err != nil {
				errCh <- fmt.Errorf("prewarm %s: %w", tenant.ID, err)
			}
		}(t)
	}

	wg.Wait()
	close(errCh)

	// Collect errors
	errs := make([]error, 0, len(errCh))
	for err := range errCh {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return fmt.Errorf("failed to prewarm %d tenant pools: %w", len(errs), errors.Join(errs...))
	}

	m.log.Infow("tenant pools prewarmed", "eligible", eligible, "skipped", len(tenants)-eligible)
	return nil
}
