//go:build integration

package sdktest

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// NewRouter builds the platform router for integration tests that capture
// metadata or routes through a RouteModule. The tenant manager has no pools
// and the profile provider no repository, so the router serves no protected
// request: tests take the RouteContext and build what they call from it.
func NewRouter(reg *v1.FactoryRegistry, modules ...v1.RouteModule) *gin.Engine {
	return v1.NewRouter(v1.RouterConfig{
		Registry: reg, RouteModules: modules, Logger: logger.Default(), Numerator: numerator.Noop(),
		TenantManager:   &tenantdb.Manager{},
		ProfileProvider: security_profile.NewCachedProfileProvider(nil, time.Minute, 10),
	})
}
