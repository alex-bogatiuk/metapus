package v1

import (
	"fmt"
	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/application/integrationapp"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/integration_repo"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/processmonitor"
	"github.com/alex-bogatiuk/metapus/internal/application/registermaintenance"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/listview"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/diagnostics_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// deriveEntityKey extracts the snake_case entity key from a permission prefix.
// E.g. "catalog:counterparty" → "counterparty", "document:crypto_invoice" → "crypto_invoice".
func deriveEntityKey(permission string) string {
	parts := strings.SplitN(permission, ":", 2)
	if len(parts) >= 2 {
		return parts[1]
	}
	return permission
}

// registerMetaRoutes registers metadata/schema endpoints.
func registerMetaRoutes(rg *gin.RouterGroup, reg *metadata.Registry) {
	handler := handlers.NewMetadataHandler(reg)
	meta := rg.Group("/meta")
	{
		meta.GET("", handler.ListEntities)
		meta.GET("/entities", handler.ListEntitiesSummary)
		meta.GET("/:name", handler.GetEntity)
		meta.GET("/:name/filters", handler.GetEntityFilters)
	}
}

// registerRefResolverRoutes registers the batch typed reference resolution endpoint.
// POST /api/v1/resolve-refs — resolves TypedRef (refType + refId) into presentations.
// Analogous to 1C's "ПолучитьПредставление()" for composite type fields.
func registerRefResolverRoutes(rg *gin.RouterGroup, reg *metadata.Registry) {
	resolver := postgres.NewRefResolverRepo(reg)
	handler := handlers.NewRefResolverHandler(resolver)
	rg.POST("/resolve-refs", handler.ResolveRefs)
}

// registerSecurityRoutes registers security profile and CEL policy rule management endpoints.
func registerSecurityRoutes(rg *gin.RouterGroup, cfg RouterConfig, reg *metadata.Registry) {
	profileRepo := security_repo.NewProfileRepo()
	policyRuleRepo := security_repo.NewPolicyRuleRepo()
	deps := security_profile.ServiceDeps{
		Profiles: profileRepo, Rules: policyRuleRepo, Tx: tenant.ContextTxManager{},
		Journal: cfg.EventLogRepo, Fields: reg, Provider: cfg.ProfileProvider,
	}
	if cfg.PolicyEngine != nil {
		deps.Programs = cfg.PolicyEngine
	}
	service := security_profile.NewService(deps)
	profileHandler := handlers.NewSecurityProfileHandler(profileRepo, service)

	secGroup := rg.Group("/security")
	secGroup.Use(middleware.RequirePermissionOrSystemAdmin(auth.PermissionSystemAdmin))
	requireStepUp := func(actionCode string) gin.HandlerFunc {
		return middleware.SensitiveActionGuard(cfg.MFARepo, actionCode, cfg.EventLogRepo)
	}
	{
		// Security profile CRUD
		secGroup.GET("/profiles", profileHandler.List)
		secGroup.POST("/profiles", requireStepUp("security.profiles.create"), profileHandler.Create)
		secGroup.POST("/profiles/:profileId/copy", requireStepUp("security.profiles.create"), profileHandler.Copy)
		secGroup.GET("/profiles/:profileId", profileHandler.Get)
		secGroup.PUT("/profiles/:profileId", requireStepUp("security.profiles.update"), profileHandler.Update)
		secGroup.DELETE("/profiles/:profileId", requireStepUp("security.profiles.delete"), profileHandler.Delete)

		// User assignment to profiles
		secGroup.GET("/profiles/:profileId/users", profileHandler.ListProfileUsers)
		secGroup.POST("/profiles/:profileId/users", requireStepUp("security.profiles.assign_user"), profileHandler.AssignUser)
		secGroup.DELETE("/profiles/:profileId/users/:userId", requireStepUp("security.profiles.remove_user"), profileHandler.RemoveUser)

		// Audit history
		secGroup.GET("/profiles/:profileId/audit", profileHandler.GetAuditHistory)

		// CEL policy rules (require PolicyEngine)
		if cfg.PolicyEngine != nil {
			policyRuleHandler := handlers.NewPolicyRuleHandler(policyRuleRepo, service, cfg.PolicyEngine, reg).WithReadOnlyEntities(func(entity string) bool {
				def, ok := reg.Get(entity)
				return ok && def.Type == metadata.TypeRegister
			})

			// CEL expression validation and testing (no profile context needed)
			secGroup.GET("/rules/fields/:entity", policyRuleHandler.Fields)
			secGroup.POST("/rules/validate", policyRuleHandler.ValidateExpression)
			secGroup.POST("/rules/test", policyRuleHandler.TestExpression)

			// Profile-scoped rule CRUD
			rulesGroup := secGroup.Group("/profiles/:profileId/rules")
			{
				rulesGroup.GET("", policyRuleHandler.List)
				rulesGroup.POST("", requireStepUp("security.cel_rules.create"), policyRuleHandler.Create)
				rulesGroup.GET("/:ruleId", policyRuleHandler.Get)
				rulesGroup.PUT("/:ruleId", requireStepUp("security.cel_rules.update"), policyRuleHandler.Update)
				rulesGroup.DELETE("/:ruleId", requireStepUp("security.cel_rules.delete"), policyRuleHandler.Delete)
			}
		}
	}
}

// registerSystemRoutes registers system administration endpoints (event log, custom fields, processing).
// wsGroup is a separate group with TenantDB but without Auth middleware — used for ticket-based WebSocket auth.
func registerSystemRoutes(rg, sysGroup, wsGroup *gin.RouterGroup, cfg RouterConfig, eventLogReader eventlog.Reader, reg *metadata.Registry, wsTicketStore *auth.WSTicketStore, reportCompiler *compiler.Compiler, factories *FactoryRegistry, inFlight diagnostics.InFlightProvider) {
	requireStepUp := func(actionCode string) gin.HandlerFunc {
		return middleware.SensitiveActionGuard(cfg.MFARepo, actionCode, cfg.EventLogRepo)
	}

	eventLogHandler := handlers.NewEventLogHandler(eventLogReader)
	eventLogGroup := rg.Group("/system", middleware.RequirePermissionOrSystemAdmin(auth.PermissionEventLogRead))
	{
		eventLogGroup.GET("/event-log", eventLogHandler.List)
		eventLogGroup.GET("/event-log/stats", eventLogHandler.Stats)
		eventLogGroup.GET("/event-log/trace/:traceId", eventLogHandler.Trace)
		eventLogGroup.GET("/event-log/:id", eventLogHandler.Get)
	}

	// Notifications & Real-Time Hub
	notificationRepo := postgres.NewNotificationRepo()
	notifHandler := handlers.NewNotificationHandler(notificationRepo, wsTicketStore)

	// WebSockets — ticket-based auth, bypasses JWT middleware.
	// Registered on wsGroup (TenantDB only, no Auth) so the handler's
	// own ValidateTicket() is the sole authentication gate.
	wsGroup.GET("/ws", notifHandler.ServeWS)

	// REST API for notifications (under /api/v1/system/notifications)
	notifUserGroup := rg.Group("/system/notifications")
	notifUserGroup.GET("", notifHandler.List)
	notifUserGroup.PUT("/mark-all-read", notifHandler.MarkAllAsRead) // static before /:id
	notifUserGroup.PUT("/:id/read", notifHandler.MarkAsRead)
	notifUserGroup.PUT("/:id/unread", notifHandler.MarkAsUnread)
	notifUserGroup.DELETE("/:id", notifHandler.Delete)

	// Processing: Find References (Найти ссылки на объект)
	refFinderRepo := postgres.NewRefFinderRepo(reg, factories.InformationRegisters()...).WithSettings(factories.SettingsGroups()...)
	refFinderHandler := handlers.NewRefFinderHandler(refFinderRepo, refFinderRepo)
	sysGroup.POST("/find-references", refFinderHandler.FindReferences)

	// Processing: Delete Marked Objects (Удаление помеченных объектов)
	var deletionEvents eventlog.Writer
	if cfg.EventLogRepo != nil {
		deletionEvents = cfg.EventLogRepo
	}
	markedRepo := postgres.NewMarkedObjectsRepo(reg, deletionEvents, factories.InformationRegisters()...).WithSettings(factories.SettingsGroups()...)
	markedHandler := handlers.NewMarkedObjectsHandler(markedRepo)
	sysGroup.GET("/marked-objects", markedHandler.List)
	sysGroup.POST("/marked-objects/plan", markedHandler.Plan)
	sysGroup.POST("/marked-objects/delete", requireStepUp("system.marked_objects.delete"), markedHandler.Delete)

	integrationCatalog := cfg.IntegrationCatalog
	if integrationCatalog == nil {
		integrationCatalog = integrations.PlatformCatalog()
	}
	integrationRuntime := integration_repo.NewRuntime(integrationCatalog)
	var integrationTesters []*integrationapp.ConnectionTestService
	if cfg.IntegrationConnectionTests != nil {
		integrationTesters = append(integrationTesters, cfg.IntegrationConnectionTests)
	}
	handlers.NewIntegrationHandler(integrationapp.New(integrationRuntime, tenant.ContextTxManager{}, cfg.EventLogRepo), integrationCatalog, integrationTesters...).RegisterRoutes(sysGroup, requireStepUp("system.integrations.write"))

	// Admin Automations: Accounts (replaces old Service Accounts)
	automationAccountRepo := postgres.NewAutomationAccountRepo()
	automationChannelRepo := postgres.NewAutomationChannelRepo()
	automationSettings := automations.NewSettingsService(automationAccountRepo, automationChannelRepo)
	automationAccountHandler := handlers.NewAutomationAccountHandler(handlers.NewBaseHandler(), automationAccountRepo, automationAccountRepo, automationSettings)
	automationAccountHandler.RegisterRoutes(sysGroup, requireStepUp("system.automation_accounts.write"))

	// Admin Automations: Channels
	automationChannelHandler := handlers.NewAutomationChannelHandler(handlers.NewBaseHandler(), automationChannelRepo, automationSettings)
	automationChannelHandler.RegisterRoutes(sysGroup, requireStepUp("system.automation_channels.write"))

	// Admin Automations: Rules
	automationRuleRepo := postgres.NewAutomationRuleRepo()
	automationRuleHandler := handlers.NewAutomationRuleHandler(handlers.NewBaseHandler(), automationRuleRepo, automation.NewWebhookService(automationRuleRepo, postgres.NewWebhookOutboxPublisher(), cfg.EventLogRepo))
	automationRuleHandler.RegisterRoutes(sysGroup, requireStepUp("system.automation_rules.write"))

	// Admin Automations: History
	automationHistoryRepo := postgres.NewAutomationHistoryRepo()
	automationHistoryHandler := handlers.NewAutomationHistoryHandler(handlers.NewBaseHandler(), automationHistoryRepo, postgres.NewAutomationFileRepo())
	automationHistoryHandler.RegisterRoutes(sysGroup)

	// Admin Automations: Meta (enum values for UI)
	automationMetaHandler := handlers.NewAutomationMetaHandler(handlers.NewBaseHandler(), reportCompiler)
	automationMetaHandler.RegisterRoutes(sysGroup)

	// Worker Job observability (/system/worker-jobs)
	workerJobRepo := postgres.NewWorkerJobReadRepo()
	workerJobHandler := handlers.NewWorkerJobHandler(workerJobRepo)
	workerJobHandler.RegisterRoutes(rg.Group("/system", middleware.RequirePermissionOrSystemAdmin(auth.PermissionWorkerJobRead)))

	// What runs now and the maintenance of the registers (/system/diagnostics/*).
	diagGroup := sysGroup.Group("/diagnostics")
	host, _ := os.Hostname() // without a name the process number is left
	processHandler := handlers.NewProcessMonitorHandler(processmonitor.New(diagnostics_repo.NewProcessRepo(), inFlight, cfg.EventLogRepo, fmt.Sprintf("%s:%d", host, os.Getpid())))
	diagGroup.GET("/processes", middleware.RequireSystemAdmin(), processHandler.List)
	diagGroup.POST("/processes/:pid/cancel", middleware.RequireSystemAdmin(), requireStepUp("system.diagnostics.cancel_query"), processHandler.Cancel)
	maintHandler := handlers.NewRegisterMaintenanceHandler(registermaintenance.New(register_repo.NewAccumulationStore(), tenant.ContextTxManager{}, cfg.EventLogRepo, factories.AccumulationRegisters()))
	diagGroup.GET("/registers/integrity", maintHandler.CheckIntegrity)
	diagGroup.POST("/registers/:key/rebuild", middleware.RequireSystemAdmin(), requireStepUp("system.diagnostics.rebuild_balances"), maintHandler.Rebuild)
	diagGroup.POST("/registers/analyze", maintHandler.Analyze)
}

// registerUserPrefsRoutes registers user preferences endpoints.
func registerUserPrefsRoutes(rg *gin.RouterGroup) {
	baseHandler := handlers.NewBaseHandler()
	repo := auth_repo.NewUserPrefsRepo()
	handler := handlers.NewUserPrefsHandler(baseHandler, repo)
	handler.RegisterRoutes(rg)
}

// registerListViewRoutes registers saved list view (filter presets) endpoints.
func registerListViewRoutes(rg *gin.RouterGroup, reg *metadata.Registry) {
	repo := postgres.NewListViewRepo()
	svc := listview.NewService(repo)
	handler := handlers.NewListViewHandler(handlers.NewBaseHandler(), svc, reg)
	handlers.RegisterListViewRoutes(rg, handler)
}

// registerSettingsRoutes registers system settings endpoints.
func registerSettingsRoutes(rg *gin.RouterGroup, cfg RouterConfig) {
	baseHandler := handlers.NewBaseHandler()
	repo := postgres.NewSettingsRepo()
	handler := handlers.NewSettingsHandler(baseHandler, repo)
	handler.RegisterRoutes(rg, middleware.SensitiveActionGuard(cfg.MFARepo, "system.settings.update", cfg.EventLogRepo))
}

// RegisterSettingsGroupRoutes mounts the settings the configuration declares.
func RegisterSettingsGroupRoutes(rg *gin.RouterGroup, cfg RouterConfig, factories *FactoryRegistry) {
	service := settings.NewGroupService(factories.SettingsGroups(), postgres.NewEventLogRepo())
	handlers.NewSettingsGroupHandler(handlers.NewBaseHandler(), service).
		RegisterRoutes(rg, middleware.SensitiveActionGuard(cfg.MFARepo, "system.settings.update", cfg.EventLogRepo))
}

// RegisterOptionsRoutes mounts functional options on the authenticated tenant group.
func RegisterOptionsRoutes(rg *gin.RouterGroup, cfg RouterConfig, service *options.Service) {
	handler := handlers.NewOptionsHandler(handlers.NewBaseHandler(), service)
	handler.RegisterRoutes(rg, middleware.SensitiveActionGuard(cfg.MFARepo, "system.options.update", cfg.EventLogRepo))
}

// registerAdminTenantRoutes registers read-only tenant monitoring endpoints.
func registerAdminTenantRoutes(rg *gin.RouterGroup, cfg RouterConfig, healthHandler *handlers.MultiTenantHealthHandler) {
	base := handlers.NewBaseHandler()
	registry := cfg.TenantManager.GetRegistry()
	h := handlers.NewAdminTenantHandler(base, registry, cfg.ExpectedSchema)
	h.SetControlPlaneTenantID(cfg.ControlPlaneTenantID)

	admin := rg.Group("/admin/tenants")
	admin.Use(middleware.RequirePermissionOrSystemAdmin(auth.PermissionSystemAdmin))
	{
		admin.GET("", h.List)
		admin.GET("/:tenantId", h.Get)
	}

	// Tenant health stats — admin-only (moved from public /health group)
	adminHealth := rg.Group("/admin")
	adminHealth.Use(middleware.RequirePermissionOrSystemAdmin(auth.PermissionSystemAdmin))
	adminHealth.GET("/health/tenants", healthHandler.TenantsStats)
}
