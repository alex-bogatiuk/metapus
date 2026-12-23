//go:build integration

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/catalogs/merchant"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/http/cryptohttp/cryptomiddleware"
	dbassets "github.com/alex-bogatiuk/metapus/db"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// unreachedKeys fails the test when a key is looked up in a tenant database.
type unreachedKeys struct{ t *testing.T }

func (k unreachedKeys) GetByHash(context.Context, string) (*merchant.MerchantAPIKey, error) {
	k.t.Error("the tenant database was reached")
	return nil, context.Canceled
}
func (unreachedKeys) UpdateLastUsed(context.Context, id.ID) error { return nil }

// A merchant whose tenant is only unavailable for now must not be told that
// the key is invalid.
func TestAMerchantKeyIsInvalidOnlyWhenItsTenantIsNotServed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	files, err := dbassets.ConfigurationMetaMigrations("crypto")
	require.NoError(t, err)
	meta := sdktest.NewMetaDatabase(t, migration.MetaSource{Configuration: "crypto", Files: files})
	registry := tenantdb.NewPostgresRegistry(meta).WithActor("test")
	expected := tenant.Schema{Configuration: "crypto", Version: 11, ConfigurationVersion: 4}
	manager := tenantdb.NewManager(tenantdb.ManagerConfig{MaxConnsPerTenant: 1, ConnectTimeout: 5 * time.Second}, registry, expected, logger.Default())
	t.Cleanup(manager.Close)
	router := gin.New()
	router.Use(middleware.ErrorHandler(), cryptomiddleware.MerchantAPIKey(unreachedKeys{t}, manager, meta))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	for _, test := range []struct {
		name string
		edit func(*tenant.Tenant)
		want int
	}{
		{"foreign", func(e *tenant.Tenant) { e.Configuration = "trade" }, http.StatusUnauthorized},
		{"suspended", func(e *tenant.Tenant) { e.Status = tenant.StatusSuspended }, http.StatusUnauthorized},
		{"outdated", func(e *tenant.Tenant) { e.SchemaVersion-- }, http.StatusServiceUnavailable},
		{"unreachable", func(e *tenant.Tenant) { e.DBPort = 1 }, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry := &tenant.Tenant{
				Slug: test.name, DisplayName: test.name, DBName: "absent_" + test.name, DBHost: "127.0.0.1", DBPort: 5432,
				Status: tenant.StatusActive, Configuration: expected.Configuration,
				SchemaVersion: expected.Version, ConfigurationSchemaVersion: expected.ConfigurationVersion,
			}
			test.edit(entry)
			require.NoError(t, registry.Create(t.Context(), entry))
			key := "key-" + test.name
			_, err := meta.Exec(t.Context(), `
				INSERT INTO merchant_api_key_index (key_hash, key_prefix, tenant_id, api_key_id, merchant_id)
				VALUES ($1, 'key', $2, $3, $4)`, merchant.HashKey(key), entry.ID, id.New(), id.New())
			require.NoError(t, err)

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("X-Api-Key", key)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, test.want, w.Code, w.Body.String())
		})
	}
}
