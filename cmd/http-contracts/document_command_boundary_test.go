package main

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
)

func TestDocumentHandlersDeclareTheirCommandBoundary(t *testing.T) {
	for _, cfg := range configurations() {
		t.Run(cfg.Name(), func(t *testing.T) {
			factories := composeServingStack(cfg)
			router := v1test.RouterConfig(factories)
			deps := v1.DocumentDeps{
				BaseHandler:   handlers.NewBaseHandler(),
				PostingEngine: router.PostingEngine,
				Numerator:     router.Numerator,
				StepUpChecker: auth_repo.NewMFARepo(),
				StepUpGuard:   func(string) gin.HandlerFunc { return func(c *gin.Context) { c.Next() } },
			}
			invoice := false
			for _, d := range factories.Documents() {
				h := d.Build(deps)
				own, ok := h.(interface{ KeepsOwnCommandBoundary() bool })
				independent := ok && own.KeepsOwnCommandBoundary()
				if d.EntityDefinition().Key == "crypto_invoice" {
					invoice = true
					require.True(t, independent)
				}
				if !independent {
					presenter, ok := h.(interface {
						ReplayPresenter() middleware.ReplayPresenter
					})
					require.True(t, ok, d.EntityName())
					require.NotNil(t, presenter.ReplayPresenter(), d.EntityName())
				}
			}
			if cfg.Name() == "crypto" {
				require.True(t, invoice)
			}
		})
	}
}
