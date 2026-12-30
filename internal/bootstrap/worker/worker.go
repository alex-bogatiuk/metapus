// Package worker runs the Metapus background worker for a configuration.
// Multi-tenant architecture: processes jobs for all tenants.
//
// It runs the platform's jobs (automation, scheduled reports, exchange rates,
// the outbox and housekeeping) and the configuration's part of each tenant's
// worker (configuration.Configuration.Worker). Each configuration's cmd/
// main calls Main with itself.
package worker

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/bootstrap/launch"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/workerjob"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/automation/adapters"
	automationdelivery "github.com/alex-bogatiuk/metapus/internal/infrastructure/automation/delivery"
	automationreport "github.com/alex-bogatiuk/metapus/internal/infrastructure/automation/reporting"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/equipmentsignal"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/equipmentworker"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/rate_feed"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/urlsafe"
	ws "github.com/alex-bogatiuk/metapus/internal/infrastructure/websocket"
	"github.com/alex-bogatiuk/metapus/internal/platform/secretfile"
	platformtelemetry "github.com/alex-bogatiuk/metapus/internal/platform/telemetry"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// Build identifies the running binary; mains set it from ldflags.
type Build = launch.Build

// Main runs the worker for app and the client extensions the options add
// until SIGINT/SIGTERM, and exits the process on a configuration or startup
// error.
func Main(build Build, app configuration.Configuration, opts ...launch.Option) {
	extensions := launch.Apply(opts).Extensions
	app, err := configuration.Assemble(app)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := validateProductionEnvironment(os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	internalHosts, err := parseInternalHosts(os.Getenv("AUTOMATION_INTERNAL_HOSTS"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	log, err := logger.New(logger.Config{
		Level:       getEnv("LOG_LEVEL", "info"),
		Development: getEnv("APP_ENV", "development") == "development",
	})
	if err != nil {
		fmt.Printf("failed to initialize logger: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	shutdownMetrics, err := platformtelemetry.ConfigureMetrics(ctx, "metapus-worker", build.Version, os.Getenv)
	if err != nil {
		log.Fatalw("failed to initialize OTLP metrics", "error", err)
	}
	defer func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if shutdownErr := shutdownMetrics(shutdownCtx); shutdownErr != nil {
			log.Errorw("failed to flush OTLP metrics", "error", shutdownErr)
		}
	}()
	shutdownTracing, err := platformtelemetry.ConfigureTracing(ctx, "metapus-worker", build.Version, os.Getenv)
	if err != nil {
		log.Fatalw("failed to initialize OTLP tracing", "error", err)
	}
	defer func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if shutdownErr := shutdownTracing(shutdownCtx); shutdownErr != nil {
			log.Errorw("failed to flush OTLP traces", "error", shutdownErr)
		}
	}()

	log.Infow("starting metapus multi-tenant worker",
		"version", build.Version,
		"build_time", build.BuildTime,
		"configuration", app.Name(),
	)

	// Connect to meta-database
	metaPool, err := postgres.OpenPool(ctx, mustEnv("META_DATABASE_URL"))
	if err != nil {
		log.Fatalw("failed to connect to meta database", "error", err)
	}
	defer metaPool.Close()
	if err := migration.CheckMeta(ctx, metaPool, configuration.MetaSources(app)...); err != nil {
		log.Fatalw("the meta database does not match this binary", "error", err)
	}

	expectedSchema, err := configuration.ExpectedSchema(app)
	if err != nil {
		log.Fatalw("failed to read the expected tenant schema", "configuration", app.Name(), "error", err)
	}

	// Create tenant registry and manager
	registry := tenantdb.NewPostgresRegistry(metaPool)

	managerCfg := tenantdb.DefaultManagerConfig()
	managerCfg.DBUser = mustEnv("TENANT_DB_USER")
	managerCfg.DBPassword = mustEnv("TENANT_DB_PASSWORD")
	managerCfg.PoolIdleTimeout = 10 * time.Minute // Shorter for worker
	managerCfg.ConfigurePool = postgres.ConfigurePool

	manager := tenantdb.NewManager(managerCfg, registry, expectedSchema, log)
	defer manager.Close()

	part, err := app.Worker(ctx, configuration.WorkerEnv{Logger: log, MetaPool: metaPool})
	if err != nil {
		log.Fatalw("failed to build the configuration's worker part", "configuration", app.Name(), "error", err)
	}

	// The same composition as the server's: scheduled reports see every
	// dataset the HTTP reports do, the extensions' included.
	factories := configuration.Compose(app, extensions...)
	// Browsers are connected to the API servers: the worker's in-app
	// notifications reach them through the meta-database.
	worker := NewMultiTenantWorker(manager, log, expectedSchema, factories, part, ws.NewNotifyBroadcaster(metaPool))
	worker.equipmentSignals = equipmentsignal.Publisher{Meta: metaPool}
	worker.internalHosts = internalHosts
	if worker.Jobs, err = ParseJobs(getEnv("WORKER_JOBS", string(JobsAll))); err != nil {
		log.Fatalw("invalid WORKER_JOBS", "error", err)
	}
	log.Infow("worker jobs", "jobs", worker.Jobs)

	var wg sync.WaitGroup
	wg.Go(func() {
		worker.Run(ctx)
	})

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info("shutting down worker...")
	cancel()

	wg.Wait()
	log.Info("worker stopped")
}

// validateProductionEnvironment requires metric export in production; a
// configuration checks its own settings (Configuration.Worker).
func validateProductionEnvironment(getenv func(string) string) error {
	if !strings.EqualFold(strings.TrimSpace(getenv("APP_ENV")), "production") {
		return nil
	}
	if strings.TrimSpace(getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT")) == "" &&
		strings.TrimSpace(getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) == "" {
		return fmt.Errorf("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT or OTEL_EXPORTER_OTLP_ENDPOINT is required in production")
	}
	return nil
}

// Jobs is what one worker process runs (WORKER_JOBS). A deployment that
// gives the configuration's processing its own narrow database role runs
// the platform's jobs in a second process: automation, schedules, rates,
// register imports, cleanups of sessions and notifications, and the upkeep
// of the whole outbox need tables that role must not reach.
type Jobs string

const (
	// JobsAll runs everything in one process (development, small stands).
	JobsAll Jobs = "all"
	// JobsPlatform runs the platform's jobs and no part of the configuration.
	JobsPlatform Jobs = "platform"
	// JobsConfiguration runs only the configuration's components, outbox
	// routes and cleanups.
	JobsConfiguration Jobs = "configuration"
)

func ParseJobs(value string) (Jobs, error) {
	switch jobs := Jobs(strings.TrimSpace(value)); jobs {
	case JobsAll, JobsPlatform, JobsConfiguration:
		return jobs, nil
	case "":
		return JobsAll, nil
	default:
		return "", fmt.Errorf("unknown worker jobs %q: use all, platform or configuration", value)
	}
}

func (j Jobs) platform() bool      { return j != JobsConfiguration }
func (j Jobs) configuration() bool { return j != JobsPlatform }

// MultiTenantWorker processes background jobs for the tenants of its
// application whose databases are at the schema it expects.
type MultiTenantWorker struct {
	// Jobs selects what this process runs; empty means JobsAll.
	Jobs             Jobs
	internalHosts    map[string]struct{}
	equipmentSignals equipmentworker.Publisher

	manager *tenantdb.Manager
	// expected is the schema of a tenant this process serves.
	expected tenant.Schema
	// skipped are the active tenants not served at the last refresh with the
	// schema each had, so a tenant is logged once and again when it changes.
	skipped   map[string]tenant.Schema
	factories *v1.FactoryRegistry
	log       *logger.Logger
	part      configuration.Worker
	// broadcaster carries in-app notifications to the API servers' hubs.
	broadcaster automation.Broadcaster
	coinGecko   *rate_feed.CoinGeckoFetcher
	ready       metric.Int64Gauge
	restarts    metric.Int64Counter
}

// NewMultiTenantWorker builds the worker of the application factories
// describe, with the configuration's part. It serves only tenants at
// expected (configuration.ExpectedSchema).
// broadcaster pushes in-app notifications to the users' browsers; nil
// pushes nothing (the clients still see them on their next poll).
func NewMultiTenantWorker(manager *tenantdb.Manager, log *logger.Logger, expected tenant.Schema, factories *v1.FactoryRegistry, part configuration.Worker, broadcaster automation.Broadcaster) *MultiTenantWorker {
	if broadcaster == nil {
		broadcaster = discardBroadcaster{}
	}
	ready, _ := otel.Meter("github.com/alex-bogatiuk/metapus/worker").Int64Gauge("worker.component.ready")
	restarts, _ := otel.Meter("github.com/alex-bogatiuk/metapus/worker").Int64Counter("worker.component.restarts")
	return &MultiTenantWorker{
		manager:   manager,
		expected:  expected,
		factories: factories,
		ready:     ready, restarts: restarts,
		log:         log.WithComponent("worker"),
		part:        part,
		broadcaster: broadcaster,
		coinGecko:   rate_feed.NewCoinGeckoFetcher(),
	}
}

type discardBroadcaster struct{}

func (discardBroadcaster) BroadcastToUser(string, string, string, any) {}

// Run starts worker goroutines for the active tenants of this application.
func (w *MultiTenantWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	var wg sync.WaitGroup
	tenantContexts := make(map[string]context.CancelFunc) // tenant_id(UUID) -> cancel
	var mu sync.Mutex

	// Initial start
	w.tryRefresh(ctx, &wg, tenantContexts, &mu)

	for {
		select {
		case <-ctx.Done():
			mu.Lock()
			for _, cancel := range tenantContexts {
				cancel()
			}
			mu.Unlock()
			wg.Wait()
			return

		case <-ticker.C:
			w.tryRefresh(ctx, &wg, tenantContexts, &mu)
		}
	}
}

// tryRefresh leaves a refresh that panicked to the next one, like one that
// failed: the tenants already started keep working. Were the process to end,
// a registry row that causes the panic would keep every tenant down.
func (w *MultiTenantWorker) tryRefresh(ctx context.Context, wg *sync.WaitGroup, tenantContexts map[string]context.CancelFunc, mu *sync.Mutex) {
	if err := workerjob.Protect(ctx, func(ctx context.Context) error {
		w.refreshTenants(ctx, wg, tenantContexts, mu)
		return nil
	}); err != nil {
		w.restarts.Add(ctx, 1, metric.WithAttributes(attribute.String("component", "tenants")))
	}
}

func (w *MultiTenantWorker) refreshTenants(ctx context.Context, wg *sync.WaitGroup, tenantContexts map[string]context.CancelFunc, mu *sync.Mutex) {
	tenants, err := w.manager.GetActiveTenants(ctx)
	if err != nil {
		w.log.Errorw("failed to get active tenants", "error", err)
		return
	}

	mu.Lock()
	defer mu.Unlock()

	tenants = w.servedTenants(ctx, tenants)
	served := make(map[string]struct{}, len(tenants))
	for _, t := range tenants {
		served[t.ID] = struct{}{}
	}

	for tenantID, cancel := range tenantContexts {
		if _, ok := served[tenantID]; !ok {
			cancel()
			delete(tenantContexts, tenantID)
			w.log.Infow("stopped worker for tenant", "tenant_id", tenantID)
		}
	}

	for _, t := range tenants {
		if _, exists := tenantContexts[t.ID]; !exists {
			tenantCtx, tenantCancel := context.WithCancel(ctx)
			tenantContexts[t.ID] = tenantCancel

			wg.Add(1)
			go func(t *tenant.Tenant) {
				defer wg.Done()
				w.supervise(tenant.WithTenant(tenantCtx, t), t.ID, "tenant", func(ctx context.Context) error { return w.runTenantWorker(ctx, t) })
			}(t)

			w.log.Infow("started worker for tenant", "tenant_id", t.ID)
		}
	}
}

// servedTenants returns the tenants of this application at the schema it
// expects. A tenant of another application belongs to that application's
// worker; a tenant of this one at another schema waits until it is migrated
// or the worker is updated, and is taken at the first refresh after that.
func (w *MultiTenantWorker) servedTenants(ctx context.Context, tenants []*tenant.Tenant) []*tenant.Tenant {
	served := make([]*tenant.Tenant, 0, len(tenants))
	skipped := make(map[string]tenant.Schema)
	for _, t := range tenants {
		schema := t.Schema()
		if schema.Matches(w.expected) {
			served = append(served, t)
			continue
		}
		skipped[t.ID] = schema
		previous, known := w.skipped[t.ID]
		logged := known && previous == schema
		if !schema.SameStack(w.expected) {
			if !logged {
				w.log.Infow("tenant belongs to another configuration, its own worker serves it",
					"tenant_id", t.ID, "slug", t.Slug, "tenant_configuration", schema.Stack(), "worker_configuration", w.expected.Stack())
			}
			continue
		}
		w.setReady(ctx, t.ID, "tenant", false)
		if !logged {
			w.log.Errorw("tenant is not served: its database schema does not match this worker; migrate the tenant or update the worker",
				"tenant_id", t.ID, "slug", t.Slug, "tenant_schema", schema.Versions(), "expected_schema", w.expected.Versions())
		}
	}
	w.skipped = skipped
	return served
}

func (w *MultiTenantWorker) runTenantWorker(ctx context.Context, t *tenant.Tenant) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Hold a reference so the eviction loop doesn't close our pool.
	mp, release, err := w.manager.Acquire(ctx, t.ID)
	if err != nil {
		w.log.Errorw("failed to get pool for tenant", "tenant_id", t.ID, "error", err)
		return err
	}
	defer release()
	if err := validateWorkerSchema(ctx, mp.Pool()); err != nil {
		return err
	}

	txManager := postgres.NewTenantTxManager(mp)

	// ── Worker Job Recorder (observability) ────────────────────────────
	// Writes to sys_worker_jobs for the /admin/worker-jobs UI.
	// Best-effort: never fails the worker on repo errors.
	jobRepo := postgres.NewWorkerJobRepo(mp.Pool())
	recorder := workerjob.NewRecorder(jobRepo, w.log)

	// Initialize automation engine ONCE per tenant worker lifecycle.
	// All repos are stateless (they extract pool from ctx), so reuse is safe.
	policies, err := security.NewPolicyEngine()
	if err != nil {
		w.log.Errorw("failed to initialize read policies", "error", err)
		return err
	}
	defer policies.Stop()
	engine, err := w.buildAutomationEngine(policies)
	if err != nil {
		w.log.Errorw("failed to initialize automation engine", "tenant_id", t.ID, "error", err)
		return err
	}

	var part configuration.TenantWorker
	if w.part.Tenant != nil {
		part, err = w.part.Tenant(ctx, configuration.TenantEnv{Tenant: t, Pool: mp.Pool(), Jobs: recorder})
		if err != nil {
			return fmt.Errorf("build the configuration's tenant worker: %w", err)
		}
	}
	if part.CheckSchema != nil {
		if err := part.CheckSchema(ctx, mp.Pool()); err != nil {
			return err
		}
	}
	handler := newOutboxHandler(engine, w.log, part.Outbox)

	// Enrich context with Pool and TxManager so that repos can access them.
	ctx = tenantdb.WithPool(ctx, mp.Pool())
	ctx = tenant.WithTxManager(ctx, txManager)
	// The worker acts for the platform. A job done for a user takes that
	// user's rights in their place (readaccess.PrincipalLoader).
	ctx = security.WithSystemScope(ctx)

	// subsWg tracks goroutines (scheduler, crypto processor) that use the
	// tenant pool. We must wait for them to exit BEFORE the deferred release()
	// fires — otherwise the eviction loop can close the pool under them.
	// The goroutines all receive the same ctx and will stop on ctx.Done().
	var subsWg sync.WaitGroup
	defer func() { cancel(); subsWg.Wait() }()

	// loop supervises a part of the platform that is ready once it runs. No
	// goroutine of a tenant starts without a supervisor: a panic outside one
	// ends the process with the jobs of every tenant.
	loop := func(name string, run func(context.Context) error) {
		subsWg.Go(func() {
			w.supervise(ctx, t.ID, name, func(runCtx context.Context) error {
				w.setReady(ctx, t.ID, name, true)
				return run(runCtx)
			})
		})
	}

	if w.Jobs.platform() {
		// CRON scheduler for scheduled rules.
		loop("scheduler", func(ctx context.Context) error {
			return automation.NewScheduler(engine, postgres.NewAutomationRuleRepo(), postgres.NewAutomationRunRepo(), postgres.TenantLocation).Start(ctx)
		})
		if w.factories != nil {
			if schemas := monthlyTotalsSchemas(w.factories.AccumulationRegisters()); len(schemas) > 0 {
				loop("register.monthly_totals", func(ctx context.Context) error {
					runMonthlyTotals(ctx, recorder, schemas)
					return ctx.Err()
				})
			}
		}
	}

	// ── The configuration's components ─────────────────────────────────
	for _, component := range w.tenantComponents(policies, part) {
		if component.Supervised {
			subsWg.Go(func() {
				w.supervise(ctx, t.ID, component.Name, func(runCtx context.Context) error {
					return component.Run(runCtx, func(ready bool) { w.setReady(ctx, t.ID, component.Name, ready) })
				})
			})
			continue
		}
		subsWg.Go(func() {
			err := workerjob.Protect(ctx, func(ctx context.Context) error { return component.Run(ctx, func(bool) {}) })
			if err != nil && ctx.Err() == nil {
				w.log.Errorw("background component stopped", "tenant_id", t.ID, "component", component.Name, "error", err)
			}
		})
	}

	// ── Rate Feed (Exchange Rates) ─────────────────────────────────────
	// Periodically fetches crypto exchange rates from CoinGecko.
	// Loads currency→source mappings from reg_rate_source_mappings.
	if w.Jobs.platform() {
		fetcher := w.coinGecko
		if fetcher == nil {
			fetcher = rate_feed.NewCoinGeckoFetcher()
		}
		rfWorker := rate_feed.NewWorker(register_repo.NewExchangeRateRepo(), fetcher, recorder, w.log)
		loop("rate_feed", func(ctx context.Context) error {
			rfWorker.Start(ctx)
			return ctx.Err()
		})
	}

	launchRelay := func(name string, include, exclude []string) {
		relay := postgres.NewOutboxRelay(mp.Pool(), 1, handler).FilterAggregates(include, exclude)
		loop(name, func(ctx context.Context) error {
			w.runOutboxLoop(ctx, recorder, name, relay)
			return ctx.Err()
		})
	}
	routed := make([]string, 0, len(part.Outbox))
	for _, route := range part.Outbox {
		if w.Jobs.configuration() {
			launchRelay(route.Job, []string{route.AggregateType}, nil)
		}
		routed = append(routed, route.AggregateType)
	}
	recoveryRelay := postgres.NewOutboxRelay(mp.Pool(), 1, handler)
	if w.Jobs.platform() {
		launchAutomationRelays(launchRelay, routed)
		loop("outbox.recover_stuck", func(ctx context.Context) error { return recoverOutbox(ctx, recorder, recoveryRelay) })
	}
	loop("cleanup", func(ctx context.Context) error {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
				mp.Touch()
				if w.Jobs.platform() {
					w.cleanupPlatform(ctx, mp.Pool(), t.ID, recorder, recoveryRelay, jobRepo)
				}
				if w.Jobs.configuration() {
					for _, cleanup := range part.Cleanups {
						recorder.RecordIfWork(ctx, cleanup.Job, "cleanup", cleanup.Run)
					}
				}
			}
		}
	})
	w.setReady(ctx, t.ID, "tenant", true)
	defer w.setReady(context.WithoutCancel(ctx), t.ID, "tenant", false)

	<-ctx.Done()
	w.log.Infow("stopping worker for tenant", "tenant_id", t.ID)
	return ctx.Err()
}

// recoverOutbox returns stuck outbox messages of every aggregate.
func recoverOutbox(ctx context.Context, recorder *workerjob.Recorder, recoveryRelay *postgres.OutboxRelay) error {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		recorder.RecordIfWork(ctx, "outbox.recover_stuck", "outbox", func(ctx context.Context) (int, error) {
			n, err := recoveryRelay.RecoverStuck(ctx)
			return int(n), err
		})
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return ctx.Err()
}

// cleanupPlatform runs the platform's hourly cleanups of one tenant.
func (w *MultiTenantWorker) cleanupPlatform(ctx context.Context, pool *pgxpool.Pool, tenantID string, recorder *workerjob.Recorder, recoveryRelay *postgres.OutboxRelay, jobRepo *postgres.WorkerJobRepo) {
	recorder.Record(ctx, "cleanup.sessions", "cleanup", func(ctx context.Context) (int, error) {
		return w.cleanupSessions(ctx, pool, tenantID)
	})
	recorder.Record(ctx, "cleanup.step_ups", "cleanup", func(ctx context.Context) (int, error) {
		return w.cleanupStepUps(ctx, pool, tenantID)
	})
	recorder.Record(ctx, "cleanup.idempotency", "cleanup", func(ctx context.Context) (int, error) {
		return w.cleanupIdempotency(ctx, pool, tenantID)
	})
	recorder.Record(ctx, "cleanup.automation_history", "cleanup", func(ctx context.Context) (int, error) {
		return w.cleanupAutomationHistory(ctx, pool, tenantID)
	})
	recorder.Record(ctx, "cleanup.automation_files", "cleanup", func(ctx context.Context) (int, error) {
		return w.cleanupAutomationFiles(ctx, pool, tenantID)
	})
	recorder.Record(ctx, "cleanup.notifications", "cleanup", func(ctx context.Context) (int, error) {
		return w.cleanupNotifications(ctx, pool, tenantID)
	})
	recorder.Record(ctx, "cleanup.attachments", "cleanup", postgres.NewAttachmentRepo().PurgeRemoved)
	// Messages whose retry policy gave up leave the live outbox.
	recorder.RecordIfWork(ctx, "outbox.dead_letter", "outbox", func(ctx context.Context) (int, error) {
		n, err := recoveryRelay.MoveToDLQ(ctx)
		return int(n), err
	})
	recorder.RecordIfWork(ctx, "cleanup.outbox", "cleanup", func(ctx context.Context) (int, error) {
		return w.cleanupPublishedOutbox(ctx, pool, tenantID)
	})
	recorder.Record(ctx, "cleanup.worker_jobs", "cleanup", func(ctx context.Context) (int, error) {
		n, err := jobRepo.CleanupOld(ctx, 7*24*time.Hour)
		return int(n), err
	})
}

// buildAutomationEngine creates a reusable Engine with all adapters.
func (w *MultiTenantWorker) buildAutomationEngine(policies *security.PolicyEngine) (*automation.Engine, error) {
	ruleRepo := postgres.NewAutomationRuleRepo()
	accountRepo := postgres.NewAutomationAccountRepo()
	channelRepo := postgres.NewAutomationChannelRepo()
	historyRepo := postgres.NewAutomationHistoryRepo()

	adapterMap := map[string]automation.Adapter{
		"webhook":                             automationdelivery.NewWebhookAdapter(w.internalHosts),
		"slack":                               automationdelivery.NewSlackAdapter(),
		"rocketchat":                          automationdelivery.NewRocketChatAdapter(w.internalHosts),
		"telegram":                            automationdelivery.NewTelegramAdapter(),
		"email":                               automationdelivery.NewEmailAdapter(),
		adapters.InternalNotificationProvider: adapters.NewInternalNotificationAdapter(postgres.NewNotificationRepo(), w.broadcaster),
	}

	// Resolve user/role subscribers to user IDs for internal notifications.
	roleRepo := auth_repo.NewRoleRepo()
	roleAdapter := adapters.NewAuthRoleAdapter(roleRepo)
	userResolver := automation.NewUserResolver(roleAdapter, userExists)

	engine, err := automation.NewEngine(ruleRepo, historyRepo, accountRepo, accountRepo, channelRepo, adapterMap, userResolver)
	if err != nil {
		return nil, err
	}

	engine.SetLocation(postgres.LocationOrUTC)

	// ── Report Generator ────────────────────────────────────────────────
	comp := w.reportCompiler(policies)

	fileRepo := postgres.NewAutomationFileRepo()
	settingsRepo := postgres.NewSettingsRepo()
	reportGen := automationreport.NewReportGenerator(comp, postgres.NewReportVariantRepo(), fileRepo, &settingsLoaderAdapter{repo: settingsRepo}, readaccess.NewPrincipalLoader(auth_repo.NewUserRepo(), security_repo.NewProfileRepo()))

	emailRenderer, err := automationreport.NewEmailTemplateRenderer()
	if err != nil {
		return nil, fmt.Errorf("init email renderer: %w", err)
	}

	engine.SetReportGenerator(reportGen, emailRenderer)

	return engine, nil
}

func userExists(ctx context.Context, userID id.ID) (bool, error) {
	cards, err := postgres.UserCards(ctx, []id.ID{userID})
	return len(cards) > 0, err
}

// reportCompiler builds the scheduled reports' compiler from the worker's
// factory registry, the way the HTTP report routes build theirs.
func (w *MultiTenantWorker) reportCompiler(policies *security.PolicyEngine) *compiler.Compiler {
	return v1.NewReportCompiler(w.factories, v1.BuildReadRegistry(w.factories), policies)
}

// settingsLoaderAdapter bridges postgres.SettingsRepo (Get) → automation.SettingsLoader (GetSettings).
type settingsLoaderAdapter struct {
	repo *postgres.SettingsRepo
}

func (a *settingsLoaderAdapter) GetSettings(ctx context.Context) (*settings.Settings, error) {
	return a.repo.Get(ctx)
}

// outboxHandler sends a configuration's outbox messages to their route's
// handler and every other message to the automation engine.
type outboxHandler struct {
	engine *automation.Engine
	log    *logger.Logger
	routes map[string]postgres.OutboxHandler
}

func newOutboxHandler(engine *automation.Engine, log *logger.Logger, routes []configuration.OutboxRoute) *outboxHandler {
	handler := &outboxHandler{engine: engine, log: log, routes: make(map[string]postgres.OutboxHandler, len(routes))}
	for _, route := range routes {
		handler.routes[route.AggregateType] = route.Handler
	}
	return handler
}

func (h *outboxHandler) Handle(ctx context.Context, msg *postgres.OutboxMessage) error {
	if route, ok := h.routes[msg.AggregateType]; ok {
		return route.Handle(ctx, msg)
	}
	var payload map[string]any
	if err := json.UnmarshalPreserveNumbers(msg.Payload, &payload); err != nil {
		h.log.Errorw("failed to unmarshal outbox payload", "error", err, "msg_id", msg.ID)
		return fmt.Errorf("unmarshal payload: %w", err)
	}

	// Convert whole JSON numbers to int64 so templates and CEL do not see 1e+07.
	automation.SanitizePayloadNumbers(payload)

	if msg.AggregateType == automations.WebhookAggregate {
		return h.engine.HandleWebhook(ctx, msg.AggregateID, payload)
	}

	if msg.AggregateType == "automation_history" && msg.EventType == "replay" {
		historyIDStr, _ := payload["history_id"].(string)
		historyID, err := id.Parse(historyIDStr)
		if err != nil {
			h.log.Errorw("invalid history_id for replay", "error", err)
			return nil
		}
		if err := h.engine.DeliverReplay(ctx, historyID); err != nil {
			h.log.Errorw("failed to replay automation", "history_id", historyID, "error", err)
			return err
		}
		return nil
	}

	return h.engine.HandleEvent(ctx, msg.EventType, msg.CreatedAt, payload)
}

func (h *outboxHandler) RetryPolicyFor(msg *postgres.OutboxMessage) postgres.RetryPolicy {
	if provider, ok := h.routes[msg.AggregateType].(postgres.OutboxRetryPolicyProvider); ok {
		return provider.RetryPolicyFor(msg)
	}
	return postgres.RetryPolicy{MaxAttempts: 5}
}

func (w *MultiTenantWorker) cleanupSessions(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))
	n, err := auth_repo.NewTokenRepo().CleanupExpiredTokens(ctx)
	if err != nil {
		return 0, err
	}

	if n > 0 {
		w.log.Infow("cleaned up expired sessions", "tenant_id", tenantID, "count", n)
	}
	return n, nil
}

func (w *MultiTenantWorker) cleanupStepUps(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))
	n, err := auth_repo.NewMFARepo().DeleteExpiredStepUps(ctx)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		w.log.Infow("cleaned up expired step-up confirmations", "tenant_id", tenantID, "count", n)
	}
	return n, nil
}

func (w *MultiTenantWorker) cleanupIdempotency(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	result, err := pool.Exec(ctx, `
		UPDATE sys_idempotency
		SET archived_at = NOW(), application_result = '{}'::jsonb
		WHERE completed_at IS NOT NULL
		  AND completed_at < NOW() - INTERVAL '90 days'
		  AND archived_at IS NULL
	`)
	if err != nil {
		return 0, err
	}
	n := int(result.RowsAffected())
	if n > 0 {
		w.log.Infow("archived idempotency results", "tenant_id", tenantID, "count", n)
	}
	return n, nil
}

func (w *MultiTenantWorker) cleanupPublishedOutbox(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	result, err := pool.Exec(ctx, `
		DELETE FROM sys_outbox
		WHERE status = 'published'
		  AND published_at < NOW() - INTERVAL '14 days'
	`)
	if err != nil {
		return 0, fmt.Errorf("cleanup published outbox: %w", err)
	}
	n := int(result.RowsAffected())
	if n > 0 {
		w.log.Infow("cleaned up published outbox messages", "tenant_id", tenantID, "count", n)
	}
	return n, nil
}

func (w *MultiTenantWorker) cleanupAutomationHistory(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	result, err := pool.Exec(ctx, `
		DELETE FROM sys_automation_history 
		WHERE created_at < NOW() - INTERVAL '30 days'
	`)
	if err != nil {
		return 0, fmt.Errorf("cleanup automation history: %w", err)
	}
	n := int(result.RowsAffected())
	result, err = pool.Exec(ctx, `DELETE FROM sys_automation_runs
 WHERE status IN ('succeeded','failed','skipped') AND updated_at<clock_timestamp()-INTERVAL '30 days'`)
	if err != nil {
		return n, fmt.Errorf("cleanup scheduled run history: %w", err)
	}
	n += int(result.RowsAffected())
	if n > 0 {
		w.log.Infow("cleaned up automation history", "tenant_id", tenantID, "count", n)
	}
	return n, nil
}

func (w *MultiTenantWorker) cleanupNotifications(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	result, err := pool.Exec(ctx, `
		DELETE FROM sys_notifications 
		WHERE is_read = true AND created_at < NOW() - INTERVAL '30 days'
	`)
	if err != nil {
		return 0, fmt.Errorf("cleanup notifications: %w", err)
	}
	n := int(result.RowsAffected())
	if n > 0 {
		w.log.Infow("cleaned up old read notifications", "tenant_id", tenantID, "count", n)
	}
	return n, nil
}

func (w *MultiTenantWorker) cleanupAutomationFiles(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	result, err := pool.Exec(ctx, `
		DELETE FROM sys_automation_files 
		WHERE expires_at < NOW()
	`)
	if err != nil {
		return 0, fmt.Errorf("cleanup automation files: %w", err)
	}
	n := int(result.RowsAffected())
	if n > 0 {
		w.log.Infow("cleaned up expired automation files", "tenant_id", tenantID, "count", n)
	}
	return n, nil
}

func getEnv(key, defaultValue string) string {
	value, err := secretfile.Get(key, defaultValue)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid configuration for %s: %v\n", key, err)
		os.Exit(1)
	}
	return value
}

func mustEnv(key string) string {
	value := getEnv(key, "")
	if value == "" {
		fmt.Printf("required environment variable %s not set\n", key)
		os.Exit(1)
	}
	return value
}

func parseInternalHosts(raw string) (map[string]struct{}, error) {
	hosts, err := urlsafe.ParseInternalHosts(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid AUTOMATION_INTERNAL_HOSTS: %w", err)
	}
	return hosts, nil
}

func launchAutomationRelays(launch func(string, []string, []string), routed []string) {
	// Dedicated queue so inbound traffic cannot consume document event slots.
	launch("outbox.automation_webhook", []string{automations.WebhookAggregate}, nil)
	excluded := append(slices.Clone(routed), automations.WebhookAggregate)
	for range 2 {
		launch("outbox.automation", nil, excluded)
	}
}
