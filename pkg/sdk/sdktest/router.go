package sdktest

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// NewRouter builds the platform router for tests that capture metadata or
// routes through a RouteModule. The tenant manager has no pools and the
// profile provider no repository, so the router serves no protected request:
// tests take the RouteContext and build what they call from it.
func NewRouter(reg *v1.FactoryRegistry, modules ...v1.RouteModule) *gin.Engine {
	return v1test.NewRouter(reg, modules...)
}

// ReportRoutes mounts the server's report endpoints of every dataset of reg
// under group (GET /:key/metadata, POST /:key, /:key/export, /:key/grouped),
// run by the server's report compiler over the read registry meta. A test
// puts its own reader and permissions before them.
func ReportRoutes(group *gin.RouterGroup, reg *v1.FactoryRegistry, meta *metadata.Registry, policies *security.PolicyEngine) {
	v1.MountReportRoutes(group, reg, meta, policies)
}
