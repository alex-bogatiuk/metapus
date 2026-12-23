package v1

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// registerCatalogRoutes registers catalog (reference) endpoints via the Abstract Factory registry.
// Also populates the metadata registry and builds refEndpoints map.
func registerCatalogRoutes(rg *gin.RouterGroup, cfg RouterConfig, factoryReg *FactoryRegistry, reg *metadata.Registry, eventWriter eventlog.Writer) {
	catalogs := rg.Group("/catalog")

	deps := CatalogDeps{
		BaseHandler:  handlers.NewBaseHandler(),
		Numerator:    cfg.Numerator,
		PolicyEngine: cfg.PolicyEngine,
		EventWriter:  eventWriter,
		ownership:    newCatalogOwnership(factoryReg),
	}

	refEndpoints := factoryReg.refEndpoints()
	for _, factory := range factoryReg.Catalogs() {
		handler := factory.Build(deps)
		deps.ownership.bind(factory.EntityDefinition().Key, handler)
		group := catalogs.Group("/" + factory.RoutePrefix())
		if sensitive, ok := factory.(interface{ SensitiveMutationAction() string }); ok {
			guard := middleware.SensitiveActionGuard(cfg.MFARepo, sensitive.SensitiveMutationAction(), cfg.EventLogRepo)
			group.Use(func(c *gin.Context) {
				if c.Request.Method == http.MethodGet || strings.HasSuffix(c.FullPath(), "/export-list") {
					c.Next()
					return
				}
				guard(c)
			})
		}
		RegisterCatalogRoutes(group, handler, factory.Permission())
		if extended, ok := factory.(CatalogSubresourceRegistration); ok {
			extended.RegisterSubresourceRoutes(group, cfg)
		}

		bindRoutes(reg, factory.EntityName(), refEndpoints, nil)
	}
}
