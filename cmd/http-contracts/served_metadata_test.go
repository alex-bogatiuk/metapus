package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/extensions"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	cryptocontent "github.com/alex-bogatiuk/metapus/internal/configuration/crypto/content"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// Only metadata handlers are exercised, so no signing operation is called.
type metadataRouteSigners struct {
	crypto.MoneyMovementApprovalSignerProvider
}

func composeServingStack(cfg configuration.Configuration) *v1.FactoryRegistry {
	if cfg.Name() == "crypto" {
		cfg = cryptocontent.Crypto(cryptocontent.Services{MoneyMovementSigners: metadataRouteSigners{}})
	}
	return configuration.Compose(cfg, extensions.Register)
}

func servedMetadataRouter(factories *v1.FactoryRegistry) *gin.Engine {
	server := v1.NewRouter(v1.RouterConfig{
		Registry:        factories,
		TenantManager:   &tenantdb.Manager{},
		Logger:          logger.Default(),
		Numerator:       numerator.Noop(),
		MFARepo:         auth_repo.NewMFARepo(),
		ProfileProvider: security_profile.NewCachedProfileProvider(nil, time.Minute, 10),
	})
	// Exercise the exact registered handlers without the tenant database and session middleware.
	router := gin.New()
	for _, route := range server.Routes() {
		if route.Method == http.MethodGet && (strings.HasPrefix(route.Path, "/api/v1/meta/") ||
			strings.HasPrefix(route.Path, "/api/v1/reports/") && strings.HasSuffix(route.Path, "/metadata")) {
			router.GET(route.Path, route.HandlerFunc)
		}
	}
	return router
}

func getMetadata[T any](t *testing.T, router *gin.Engine, path string) T {
	t.Helper()
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, response.Code, path)
	var value T
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &value), path)
	return value
}

func TestEveryServedDocumentDeclaresCapabilities(t *testing.T) {
	for _, cfg := range configurations() {
		t.Run(cfg.Name(), func(t *testing.T) {
			factories := composeServingStack(cfg)
			router := servedMetadataRouter(factories)
			want := make([]string, 0, len(factories.Documents())+len(factories.CustomDocuments()))
			for _, doc := range factories.Documents() {
				want = append(want, doc.EntityName())
			}
			for _, doc := range factories.CustomDocuments() {
				want = append(want, doc.EntityName())
			}
			if cfg.Name() != "none" {
				require.NotEmpty(t, want, "configured stack must register documents")
			}

			var names []string
			for _, summary := range getMetadata[[]dto.EntitySummaryResponse](t, router, "/api/v1/meta/entities") {
				if summary.Type != metadata.TypeDocument {
					continue
				}
				names = append(names, summary.Name)
				require.NotNil(t, summary.Capabilities, summary.Name)

				detail := getMetadata[metadata.EntityDef](t, router, "/api/v1/meta/"+summary.Name)
				require.Equal(t, metadata.TypeDocument, detail.Type, summary.Name)
				require.Equal(t, summary.Capabilities, detail.Capabilities, summary.Name)
			}
			require.ElementsMatch(t, want, names)
		})
	}
}

func TestEveryServedDatasetDeclaresAFieldTree(t *testing.T) {
	for _, cfg := range configurations() {
		t.Run(cfg.Name(), func(t *testing.T) {
			factories := composeServingStack(cfg)
			router := servedMetadataRouter(factories)
			for _, ds := range factories.Datasets() {
				t.Run(ds.Key, func(t *testing.T) {
					body := getMetadata[map[string]json.RawMessage](t, router, "/api/v1/reports/"+ds.Key+"/metadata")
					raw, exists := body["availableFields"]
					require.True(t, exists)
					var fields []json.RawMessage
					require.NoError(t, json.Unmarshal(raw, &fields))
					require.NotNil(t, fields, "availableFields must be an array")
				})
			}
		})
	}
}
