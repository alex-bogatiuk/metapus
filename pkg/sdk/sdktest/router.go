package sdktest

import (
	"context"
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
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

// RunProcessing does one step of the worker: it executes the earliest queued
// background run of a command ("processing.<key>.<command>") in the tenant of
// ctx as its author, and reports false when none is queued.
func RunProcessing(ctx context.Context, reg *v1.FactoryRegistry, policies *security.PolicyEngine, command string) (bool, error) {
	reads := postgres.NewAuthorizedReadService(v1.BuildReadRegistry(reg), policies)
	queue := v1.ProcessingQueues(reg, func(ctx context.Context) (context.Context, error) {
		return reg.FieldOptions().Rebind(readaccess.WithService(ctx, reads))
	})[command]
	if queue == nil {
		return false, fmt.Errorf("no background command %s", command)
	}
	return queue.RunOne(ctx)
}

// EntityRoutes mounts the server's routes of every catalog, document and
// register of reg, and their metadata, under group (/catalog/…, /document/…,
// /registers/…, /meta/…) over the read registry meta. A test puts its own
// user, reader and permissions before them.
func EntityRoutes(group *gin.RouterGroup, reg *v1.FactoryRegistry, meta *metadata.Registry, policies *security.PolicyEngine) {
	cfg := v1test.RouterConfig(reg)
	cfg.PolicyEngine, cfg.MFARepo = policies, auth_repo.NewMFARepo()
	v1.MountEntityRoutes(group, cfg, reg, meta, postgres.NewEventLogRepo())
}
