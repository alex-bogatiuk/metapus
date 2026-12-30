// Package v1 provides HTTP API version 1.
package v1

import (
	"context"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/application/equipmentapp"
	"github.com/alex-bogatiuk/metapus/internal/application/integrationapp"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/diagnostics"
	_ "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/search"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// RouterConfig holds router configuration for multi-tenant architecture.
type RouterConfig struct {
	PDFRenderer printing.PDFRenderer
	PDFReady    func(context.Context) error
	// TenantManager manages database connections for all tenants
	TenantManager *tenantdb.Manager

	// MetaPool is connection to meta-database (for health checks)
	MetaPool *pgxpool.Pool

	// Logger for request logging
	Logger *logger.Logger

	// JWTValidator for token validation
	JWTValidator middleware.JWTValidator

	// AuthSvc for authentication endpoints
	AuthSvc *auth.Service

	// MFARepo verifies step-up confirmations.
	MFARepo auth.MFARepository

	// Admin security controls for admin routes.
	AdminMFAMode      auth.MFAMode
	AdminSecurityMode auth.AdminSecurityMode
	AdminAllowedCIDRs []netip.Prefix

	// Numerator for document number generation
	Numerator numerator.Generator

	// ProfileProvider provides cached security profiles for RLS/FLS
	ProfileProvider security_profile.ProfileProvider

	// PolicyEngine for CEL-based fine-grained authorization (optional)
	PolicyEngine *security.PolicyEngine

	// EventLogRepo for event logging in middleware and handlers (optional)
	EventLogRepo *postgres.EventLogRepo

	// Registry holds all entity factory registrations (catalogs, documents):
	// configuration.Compose of the server's configuration. It must be set.
	Registry *FactoryRegistry

	// PostingEngine is the document posting engine (optional).
	// If nil, the router creates an engine with document locking.
	// Inject a custom engine to add new register types or wrap with logging/metrics.
	PostingEngine *posting.Engine

	// PostingModules install configuration registers into the posting engine
	// and expose their document movements.
	PostingModules []posting.Module

	// RouteModules mount configuration routes after the platform routes.
	RouteModules []RouteModule

	// IntegrationCatalog lists the integration kinds and providers of the
	// application. Nil means the platform providers only.
	IntegrationCatalog *integrations.Catalog

	// ExpectedSchema is the schema of a tenant database migrated by this
	// binary's configuration; the tenant monitor reports tenants at another
	// as outdated. The zero value compares the platform's version only.
	ExpectedSchema tenant.Schema

	// IntegrationConnectionTests tests provider connections from the
	// integrations admin API. Nil disables connection tests.
	IntegrationConnectionTests *integrationapp.ConnectionTestService

	// Version is the server binary version (set via ldflags).
	Version string

	// BuildTime is the server build timestamp (set via ldflags).
	BuildTime string

	// WSTicketStore for WebSocket ticket-based authentication.
	WSTicketStore *auth.WSTicketStore

	// ControlPlaneTenantID optionally designates the single platform-ops tenant
	// allowed to inspect cross-tenant registry metadata and pool stats. When
	// empty (or for any other tenant), /admin/tenants and /admin/health/tenants
	// are strictly scoped to the caller's own bound tenant.
	ControlPlaneTenantID string
}

// Keep the ability to issue machine credentials outside the SDK's
// RouteContext.Config, which is shared with configuration modules.
type routerOptions struct {
	signals       equipment.Signals
	agentSessions equipmentapp.Sessions
}
type RouterOption func(*routerOptions)

func WithEquipmentSignals(s equipment.Signals) RouterOption {
	return func(o *routerOptions) { o.signals = s }
}

func WithAgentSessions(s equipmentapp.Sessions) RouterOption {
	return func(o *routerOptions) { o.agentSessions = s }
}

// NewRouter creates and configures the Gin router for multi-tenant architecture.
func NewRouter(cfg RouterConfig, opts ...RouterOption) *gin.Engine {
	var private routerOptions
	for _, apply := range opts {
		apply(&private)
	}

	// Test routers can supply a registry assembled without configuration.Compose.
	factoryReg := cfg.Registry
	if factoryReg == nil {
		panic("v1.NewRouter: cfg.Registry must not be nil — build it with configuration.Compose in main.go")
	}
	ResolvePoints(factoryReg)

	// Set Gin mode based on environment
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()
	configureTrustedProxies(router, cfg.Logger)

	// Ensure EventLogRepo is available
	eventLogRepo := cfg.EventLogRepo
	if eventLogRepo == nil {
		eventLogRepo = postgres.NewEventLogRepo()
	}
	cfg.EventLogRepo = eventLogRepo

	// Wire event logging for permission middleware
	middleware.SetPermissionEventWriter(eventLogRepo)

	// Global middleware (order matters!)
	router.Use(middleware.CORS())
	router.Use(middleware.Recovery(eventLogRepo))
	router.Use(middleware.Trace())
	router.Use(middleware.Logger(cfg.Logger, eventLogRepo))
	router.Use(middleware.ErrorHandler())

	// Health endpoints (no auth, no tenant required)
	healthHandler := handlers.NewHealthHandlerMultiTenant(cfg.MetaPool, cfg.TenantManager, cfg.Version)
	healthHandler.SetControlPlaneTenantID(cfg.ControlPlaneTenantID)
	health := router.Group("/health")
	{
		health.GET("/live", healthHandler.Live)
		health.GET("/ready", healthHandler.Ready)
		health.GET("/capabilities/pdf", func(c *gin.Context) {
			if cfg.PDFReady == nil || cfg.PDFReady(c.Request.Context()) != nil {
				c.Status(http.StatusServiceUnavailable)
				return
			}
			c.Status(http.StatusOK)
		})
		health.GET("/info", healthHandler.Info)
		// NOTE: /tenants moved to admin group (prevents unauthenticated tenant enumeration)
	}

	inFlight := diagnostics.NewInFlightTracker()

	// Entity metadata; mounting the routes adds what they serve.
	factoryReg.checkExtensionTargets()
	factoryReg.checkBasisRules()
	reg := BuildReadRegistry(factoryReg)

	// API v1
	var moduleContext RouteContext
	v1 := router.Group("/api/v1")
	{
		// Auth routes - need TenantDB middleware BEFORE auth
		registerAuthRoutes(v1, cfg, eventLogRepo)

		// Public system routes (no auth, no tenant needed)
		versionHandler := handlers.NewSystemVersionHandler(cfg.Version, cfg.BuildTime)
		v1.GET("/system/version", versionHandler.Version)
		webhook := automation.NewWebhookService(postgres.NewAutomationRuleRepo(), postgres.NewWebhookOutboxPublisher(), eventLogRepo)
		registerIncomingWebhook(v1, cfg.TenantManager, webhook, time.Now)

		// Protected endpoints - TenantDB runs first, then Auth
		authenticated := gin.HandlersChain{
			middleware.TenantDB(cfg.TenantManager), // 1. Resolve tenant, get DB pool
			middleware.Auth(cfg.JWTValidator),      // 2. Validate JWT
			middleware.AdminGuard(cfg.AdminSecurityMode, cfg.AdminAllowedCIDRs, cfg.AdminMFAMode, cfg.MFARepo, eventLogRepo),
			middleware.InFlightRequests(inFlight),
		}
		// Security profiles are mandatory — fail-fast if misconfigured.
		if cfg.ProfileProvider == nil {
			panic("v1.NewRouter: cfg.ProfileProvider must not be nil — security profiles are required for DataScope")
		}
		reads := postgres.NewAuthorizedReadService(reg, cfg.PolicyEngine)
		protectedChain := append(slices.Clone(authenticated), middleware.SecurityContext(cfg.ProfileProvider), factoryReg.applyFieldOptions, func(c *gin.Context) {
			c.Request = c.Request.WithContext(readaccess.WithService(c.Request.Context(), reads))
			c.Next()
		})
		protected := v1.Group("", protectedChain...)

		prints := registerEntityRoutes(protected, cfg, factoryReg, reg, eventLogRepo)
		RegisterProcessingRoutes(protected, factoryReg, cfg.MFARepo, eventLogRepo)
		reportCompiler := registerReportRoutes(protected, cfg, factoryReg, reg)
		registerRefResolverRoutes(protected, reg)
		registerUserPrefsRoutes(protected)
		registerListViewRoutes(protected)
		registerSettingsRoutes(protected, cfg)
		RegisterSettingsGroupRoutes(protected, cfg, factoryReg)
		optionService := options.NewService(factoryReg.DeclaredOptions(), postgres.NewOptionsRepo(), eventLogRepo)
		RegisterOptionsRoutes(protected, cfg, optionService)
		registerEquipmentRoutes(v1, protected, cfg, optionService, private, reads)
		registerSecurityRoutes(protected, cfg, reg)

		// WebSocket group — TenantDB only, no JWT (ticket-based auth in handler).
		// Must be separate from `protected` to avoid Auth middleware blocking the upgrade.
		wsGroup := v1.Group("")
		wsGroup.Use(middleware.TenantDB(cfg.TenantManager))

		// The system administration; the event log and the worker jobs, which
		// have permissions of their own, are mounted next to it.
		sysGroup := protected.Group("/system")
		sysGroup.Use(middleware.RequirePermissionOrSystemAdmin(auth.PermissionSystemAdmin))
		registerSystemRoutes(protected, sysGroup, wsGroup, cfg, eventLogRepo, reg, cfg.WSTicketStore, reportCompiler, factoryReg, inFlight)
		registerPrintTemplateRoutes(sysGroup, cfg, prints, eventLogRepo)
		moduleContext = RouteContext{Root: router, API: v1, Protected: protected, System: sysGroup, Config: cfg, Metadata: reg,
			authenticated: authenticated, protected: protectedChain}

		// Global data search (Ctrl+K) — available to all authenticated users.
		searchSvc := search.NewService(reg, reads, optionService)
		searchHandler := handlers.NewGlobalSearchHandler(searchSvc)
		protected.GET("/search", searchHandler.Search)

		// Entity preview (Command Palette → ArrowRight) — single entity preview card.
		previewHandler := handlers.NewEntityPreviewHandler(searchSvc)
		protected.GET("/search/preview", previewHandler.Preview)

		// Stateless XLSX renderer for document table parts (no entity binding needed).
		protected.POST("/export-table-part", handlers.ExportTablePart)
	}

	// Tenant monitoring is protected by the regular tenant-aware admin session.
	adminAuthGroup := v1.Group("")
	adminAuthGroup.Use(middleware.TenantDB(cfg.TenantManager))
	adminAuthGroup.Use(middleware.Auth(cfg.JWTValidator))
	adminAuthGroup.Use(middleware.AdminGuard(cfg.AdminSecurityMode, cfg.AdminAllowedCIDRs, cfg.AdminMFAMode, cfg.MFARepo, eventLogRepo))
	registerAdminTenantRoutes(adminAuthGroup, cfg, healthHandler)

	// Configuration routes (separate prefixes and /api/v1 additions).
	for _, module := range cfg.RouteModules {
		module.RegisterRoutes(moduleContext)
	}

	return router
}

func configureTrustedProxies(router *gin.Engine, log *logger.Logger) {
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	var proxies []string
	if raw != "" {
		for part := range strings.SplitSeq(raw, ",") {
			proxy := strings.TrimSpace(part)
			if proxy != "" {
				proxies = append(proxies, proxy)
			}
		}
	}
	if err := router.SetTrustedProxies(proxies); err != nil && log != nil {
		log.Errorw("invalid TRUSTED_PROXIES", "error", err)
		panic("invalid TRUSTED_PROXIES: " + err.Error())
	} else if err != nil {
		panic("invalid TRUSTED_PROXIES: " + err.Error())
	}
}

func registerIncomingWebhook(rg *gin.RouterGroup, manager *tenantdb.Manager, service *automation.WebhookService, now func() time.Time) {
	ipLimit := middleware.NewRateLimiter(20, 100, now)
	ruleLimit := middleware.NewRateLimiter(10, 100, now)
	handler := handlers.NewAutomationWebhookHandler(service, manager, ruleLimit)
	rg.POST("/hooks/automations/:tenantId/:ruleId", ipLimit.ByIP(), handler.Accept)
}
