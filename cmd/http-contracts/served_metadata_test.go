package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	cryptocontent "github.com/alex-bogatiuk/metapus/configurations/crypto/content"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/extensions"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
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

// everyOption stores every option enabled: a disabled one serves no metadata.
type everyOption struct {
	options.Repository
	stored map[string]bool
}

func (o everyOption) Stored(context.Context) (map[string]bool, error) { return o.stored, nil }

// optionsEnabled binds the state of the options the server would read from the
// tenant database.
func optionsEnabled(factories *v1.FactoryRegistry) *options.Fields {
	stored := map[string]bool{}
	for _, declared := range factories.DeclaredOptions() {
		stored[declared.Option.Key()] = true
	}
	return options.NewFields(options.NewService(factories.DeclaredOptions(), everyOption{stored: stored}, nil), []options.Field{{}})
}

func servedMetadataRouter(factories *v1.FactoryRegistry) *gin.Engine {
	cfg := v1test.RouterConfig(factories)
	cfg.MFARepo = auth_repo.NewMFARepo()
	server := v1.NewRouter(cfg)
	// Exercise the exact registered handlers without the tenant database and session middleware.
	// The reader is an administrator, so that a report's metadata is served in full.
	router, enabled := gin.New(), optionsEnabled(factories)
	router.Use(func(c *gin.Context) {
		ctx, err := enabled.Bind(appctx.WithUser(c.Request.Context(), &appctx.UserContext{UserID: id.New().String(), IsAdmin: true}))
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}, middleware.ErrorHandler())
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

type captureMetadata struct{ registry *metadata.Registry }

func (c *captureMetadata) RegisterRoutes(rc v1.RouteContext) { c.registry = rc.Metadata }

// The worker reads entities as the server describes them: the server adds only
// what its routes serve.
func TestTheWorkerReadsTheServedMetadata(t *testing.T) {
	for _, cfg := range configurations() {
		t.Run(cfg.Name(), func(t *testing.T) {
			factories := composeServingStack(cfg)
			served := &captureMetadata{}
			routerConfig := v1test.RouterConfig(factories)
			routerConfig.MFARepo = auth_repo.NewMFARepo()
			routerConfig.RouteModules = append(routerConfig.RouteModules, served)
			v1.NewRouter(routerConfig)

			worker := v1.BuildReadRegistry(factories)
			require.Len(t, worker.List(), len(served.registry.List()))
			for _, want := range served.registry.List() {
				got, ok := worker.Get(want.Name)
				require.True(t, ok, want.Name)
				want.Capabilities = nil
				require.Equal(t, want, got, want.Name)
			}
		})
	}
}
