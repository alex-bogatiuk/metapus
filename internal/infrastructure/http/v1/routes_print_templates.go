package v1

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/printtemplates"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	printadapter "github.com/alex-bogatiuk/metapus/internal/infrastructure/printing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// registerPrintTemplateRoutes mounts the tenant's print templates under
// /system/print-templates. Only the system administrator edits them, and a
// change of what every document prints asks to confirm the sign-in.
func registerPrintTemplateRoutes(sysGroup *gin.RouterGroup, cfg RouterConfig, prints documentPrinting, events eventlog.Writer) {
	if prints.renderer == nil {
		return
	}
	labels := func(key string) string {
		if label := prints.labels[key]; label != "" {
			return label
		}
		return key
	}
	service := printtemplates.New(prints.forms, postgres.PrintTemplateRepo{}, tenant.ContextTxManager{}, events, prints.renderer, labels, printadapter.DefaultCustomBody)
	h := handlers.NewPrintTemplatesHandler(service)
	stepUp := func(action string) gin.HandlerFunc {
		return middleware.SensitiveActionGuard(cfg.MFARepo, action, cfg.EventLogRepo)
	}
	group := sysGroup.Group("/print-templates", middleware.RequireSystemAdmin())
	group.GET("", h.List)
	group.GET("/:entityKey/:formName", h.Get)
	group.PUT("/:entityKey/:formName", stepUp("system.print_templates.write"), h.Save)
	group.POST("/:entityKey/:formName/reset", stepUp("system.print_templates.write"), h.Reset)
	group.POST("/:entityKey/:formName/preview", h.Preview)
}
