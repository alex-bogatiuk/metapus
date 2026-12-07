// Package v1test builds the platform router for tests that capture metadata
// or routes through a RouteModule, without a tenant database or sessions.
package v1test

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// RouterConfig is the router configuration with test stand-ins: a no-op
// numerator, a posting engine without a repository, a tenant manager without
// pools and a profile provider without a repository. A router built from it
// serves no protected request: tests take the RouteContext from a module and
// build what they call from it. Set other fields before v1.NewRouter.
func RouterConfig(reg *v1.FactoryRegistry, modules ...v1.RouteModule) v1.RouterConfig {
	return v1.RouterConfig{
		Registry: reg, RouteModules: modules, Logger: logger.Default(), Numerator: numerator.Noop(),
		PostingEngine:   posting.NewEngine(nil),
		TenantManager:   &tenantdb.Manager{},
		ProfileProvider: security_profile.NewCachedProfileProvider(nil, time.Minute, 10),
	}
}

// NewRouter builds the router from RouterConfig.
func NewRouter(reg *v1.FactoryRegistry, modules ...v1.RouteModule) *gin.Engine {
	return v1.NewRouter(RouterConfig(reg, modules...))
}
