package v1

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/equipmentapp"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/equipment_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
)

func registerEquipmentRoutes(api, protected *gin.RouterGroup, cfg RouterConfig, opts *options.Service, private routerOptions, reads *readaccess.Service) {
	store := equipment_repo.New(opts, nil)
	var contacts equipment.Contacts
	if cfg.MetaPool != nil {
		contacts = equipment_repo.Contacts{Meta: cfg.MetaPool}
	}
	h := handlers.Equipment{Service: equipmentapp.New(store, opts, cfg.EventLogRepo, private.agentSessions, contacts, time.Now)}
	h.Service.Delivery = equipmentapp.Delivery{
		Signals:    private.signals,
		Reads:      reads,
		Fields:     cfg.Registry.FieldOptions(),
		Principals: readaccess.NewPrincipalLoader(auth_repo.NewUserRepo(), security_repo.NewProfileRepo()),
		Executor:   command.NewExecutor(tenant.ContextTxManager{}, postgres.NewCommandRepository()),
	}
	noStore := func(c *gin.Context) { c.Header("Cache-Control", "no-store") }
	user := protected.Group("/equipment", noStore)
	read := middleware.RequirePermissionOrSystemAdmin(auth.PermissionEquipmentRead)
	manage := middleware.RequirePermissionOrSystemAdmin(auth.PermissionEquipmentManage)
	user.GET("/workplaces", read, h.Places)
	user.GET("/workplaces/:id", read, h.Places)
	user.GET("/users", manage, h.Users)
	user.POST("/workplaces", manage, h.Save)
	user.PUT("/workplaces/:id", manage, h.Save)
	user.POST("/workplaces/:id/pairings", manage, h.Issue)
	user.POST("/pairings/:id/approve", manage, middleware.SensitiveActionGuard(cfg.MFARepo, "equipment.approve", cfg.EventLogRepo), h.Approve)
	user.POST("/agents/:id/revoke", manage, middleware.SensitiveActionGuard(cfg.MFARepo, "equipment.revoke", cfg.EventLogRepo), h.Revoke)
	user.GET("/workplaces/:id/devices", read, h.Devices)
	user.POST("/devices/:id/approve", manage, h.DecideDevice(true))
	user.POST("/devices/:id/disable", manage, h.DecideDevice(false))
	diagnose := middleware.RequirePermissionOrSystemAdmin(auth.PermissionEquipmentDiagnose)
	user.POST("/devices/:id/check", read, diagnose, h.Check)
	user.POST("/jobs/:id/cancel", read, diagnose, h.Cancel)
	user.GET("/jobs", read, h.Jobs)
	user.GET("/jobs/:id", read, h.Jobs)

	// No user middleware, query credentials or cookies. Reject the wrong
	// scheme and throttle before acquiring a tenant pool.
	machine := api.Group("/equipment-agent", noStore, middleware.RateLimit(5, 30))
	bind := middleware.TenantDB(cfg.TenantManager)
	machine.POST("/pair", middleware.RateLimit(1, 8), machineAuth("Pairing"), bind, h.Pair)
	machine.POST("/pairing-status", machineAuth("Installation"), bind, h.Status)
	machine.POST("/sessions", machineAuth("Installation"), bind, h.Session)
	machine.POST("/inventory", machineAuth("Agent"), bind, h.Inventory)
	machine.POST("/claim", machineAuth("Agent"), bind, h.Claim)
	machine.POST("/attempts/:id/start", machineAuth("Agent"), bind, h.Start)
	machine.POST("/attempts/:id/renew", machineAuth("Agent"), bind, h.Renew)
	machine.POST("/attempts/:id/result", machineAuth("Agent"), bind, h.Complete)
	machine.POST("/wait", machineAuth("Agent"), h.Wait)
	machine.POST("/rotate", machineAuth("Agent"), bind, h.Rotate)
}

func machineAuth(expected string) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
		tenant, err := id.Parse(c.GetHeader(middleware.TenantHeader))
		if !strings.EqualFold(scheme, expected) || token == "" || len(token) > 2048 || strings.ContainsAny(token, " \t,") ||
			err != nil || id.IsNil(tenant) || c.Request.URL.RawQuery != "" || len(c.Request.Header.Values("Authorization")) != 1 || len(c.Request.Header.Values(middleware.TenantHeader)) != 1 {
			_ = c.Error(apperror.NewUnauthorized("Требуется машинная авторизация"))
			c.Abort()
		}
	}
}
