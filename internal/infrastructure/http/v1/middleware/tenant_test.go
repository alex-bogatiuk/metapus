package middleware

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

type oneTenantRegistry struct {
	tenant.Registry
	entry tenant.Tenant
}

func (r oneTenantRegistry) GetByID(context.Context, string) (*tenant.Tenant, error) {
	return &r.entry, nil
}

// The client cannot tell a tenant of another application from a missing one;
// the operator can.
func TestAForeignTenantIsUnknownToTheClientAndExplainedInTheLog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	core, logs := observer.New(zap.InfoLevel)
	log := &logger.Logger{SugaredLogger: zap.New(core).Sugar()}
	registry := oneTenantRegistry{entry: tenant.Tenant{ID: uuid.NewString(), Status: tenant.StatusActive, Configuration: "crypto"}}
	manager := tenantdb.NewManager(tenantdb.ManagerConfig{}, registry, tenant.Schema{Configuration: "trade", AddOn: "automotive"}, log)
	t.Cleanup(manager.Close)

	_, release, err := BindTenant(t.Context(), manager, registry.entry.ID)
	release()
	require.ErrorIs(t, err, tenant.ErrTenantNotFound)
	require.ErrorIs(t, err, tenant.ErrConfigurationMismatch)

	router := gin.New()
	router.Use(ErrorHandler(), TenantDB(manager))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	req := httptest.NewRequestWithContext(logger.WithLogger(t.Context(), log), http.MethodGet, "/", nil)
	req.Header.Set(TenantHeader, registry.entry.ID)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.NotContains(t, w.Body.String(), "crypto")
	require.NotContains(t, w.Body.String(), "configuration")

	rejected := logs.FilterMessage("tenant pool error").All()
	require.Len(t, rejected, 1)
	reason := fmt.Sprint(rejected[0].ContextMap()["error"])
	require.Contains(t, reason, "another configuration: got crypto, expected trade+automotive")
}
