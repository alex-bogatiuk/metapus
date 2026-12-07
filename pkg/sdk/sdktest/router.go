package sdktest

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
)

// NewRouter builds the platform router for tests that capture metadata or
// routes through a RouteModule. The tenant manager has no pools and the
// profile provider no repository, so the router serves no protected request:
// tests take the RouteContext and build what they call from it.
func NewRouter(reg *v1.FactoryRegistry, modules ...v1.RouteModule) *gin.Engine {
	return v1test.NewRouter(reg, modules...)
}
