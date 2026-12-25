//go:build integration

package platformcontent

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestExchangeRateRoutesWithPersistedReaderPermissions(t *testing.T) {
	dsn := testsupport.ExchangeRateDSN(t)
	require.NotEmpty(t, dsn)
	factories := v1.NewFactoryRegistry()
	Register(factories, Integrations{})
	output, err := migration.RunAll(dsn, migration.WithPermissions(factories.Permissions()), migration.WithRoles(factories.Roles()))
	require.NoError(t, err, output)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()
	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))
	_, err = pool.Exec(ctx, `INSERT INTO cat_currencies(code,name,iso_code,symbol) VALUES('USD','US Dollar','USD','$') ON CONFLICT DO NOTHING`)
	require.NoError(t, err)
	userID := id.New()
	_, err = pool.Exec(ctx, `INSERT INTO auth_users(id,email,password_hash,first_name,last_name,is_active,is_admin) VALUES($1,$2,'integration-no-login','Rate','Reader',true,false)`, userID, userID.String()+"@example.test")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO auth_user_roles(user_id,role_id) SELECT $1,id FROM auth_roles WHERE code='user'`, userID)
	require.NoError(t, err)
	users := auth_repo.NewUserRepo()
	stored, err := users.GetByID(ctx, userID)
	require.NoError(t, err)
	require.False(t, stored.IsAdmin)
	permissions, err := users.LoadPermissions(ctx, userID)
	require.NoError(t, err)
	require.Contains(t, permissions, "register:exchange_rate:read")
	require.NotContains(t, permissions, "catalog:rate_source:update")
	for _, role := range []string{"accountant", "manager", "admin"} {
		var granted bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1 AND p.code='register:exchange_rate:read')`, role).Scan(&granted))
		require.True(t, granted, role)
	}
	reads := postgres.NewAuthorizedReadService(v1.BuildReadRegistry(factories), nil)
	makeRouter := func(grants []string) *gin.Engine {
		router := gin.New()
		router.Use(middleware.ErrorHandler())
		router.Use(func(c *gin.Context) {
			scoped := readaccess.WithService(security.WithDataScope(ctx, &security.DataScope{}), reads)
			c.Request = c.Request.WithContext(appctx.WithUser(scoped, &appctx.UserContext{UserID: userID.String(), IsAdmin: stored.IsAdmin, Permissions: grants}))
			set := map[string]struct{}{}
			for _, p := range grants {
				set[p] = struct{}{}
			}
			c.Set("permissions_set", set)
			c.Next()
		})
		(&ExchangeRateRegisterRegistration{}).RegisterRoutes(router.Group("/api/v1/registers/exchange-rates"), v1.RouterConfig{})
		rateSourceRegistration().RegisterSubresourceRoutes(router.Group("/api/v1/catalog/rate-sources"), v1.RouterConfig{})
		return router
	}
	check := func(router *gin.Engine, method, path string, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, path, nil))
		require.Equal(t, want, response.Code, response.Body.String())
	}
	reader := makeRouter(permissions)
	check(reader, http.MethodGet, "/api/v1/registers/exchange-rates/current", 200)
	check(reader, http.MethodGet, "/api/v1/registers/exchange-rates/history", 400)
	check(reader, http.MethodGet, "/api/v1/registers/exchange-rates/current?limit=101", 400)
	check(reader, http.MethodGet, "/api/v1/catalog/rate-sources/"+id.New().String()+"/mappings", 403)
	check(reader, http.MethodPut, "/api/v1/catalog/rate-sources/"+id.New().String()+"/mappings/"+id.New().String()+"/"+id.New().String(), 403)
	check(makeRouter(nil), http.MethodGet, "/api/v1/registers/exchange-rates/current", 403)
}

func TestRateSourceRoutesHaveNoAPIKeyAndClearThePool(t *testing.T) {
	dsn := testsupport.ExchangeRateDSN(t)
	output, err := migration.RunAll(dsn)
	require.NoError(t, err, output)
	pool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	ctx := tenant.WithTxManager(t.Context(), postgres.NewTxManagerFromRawPool(pool))
	ctx = appctx.WithUser(ctx, &appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	ctx = security.WithDataScope(ctx, &security.DataScope{IsAdmin: true})
	factories := v1.NewFactoryRegistry()
	Register(factories, Integrations{})
	ctx = readaccess.WithService(ctx, postgres.NewAuthorizedReadService(v1.BuildReadRegistry(factories), nil))
	var poolID string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO cat_integration_pools(code,name,provider)
		VALUES('CG','CoinGecko pool','coingecko_demo') RETURNING id::text`).Scan(&poolID))

	const path = "/api/v1/catalog/rate-sources"
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	var registration v1.CatalogRegistration
	for _, catalog := range factories.Catalogs() {
		if catalog.EntityName() == "RateSource" {
			registration = catalog
		}
	}
	require.NotNil(t, registration)
	type response struct {
		ID                string  `json:"id"`
		Version           int     `json:"version"`
		RateLimitRPM      int     `json:"rateLimitRpm"`
		IntegrationPoolID *string `json:"integrationPoolId"`
		IntegrationPool   *struct {
			Name string `json:"name"`
		} `json:"integrationPool"`
	}
	handler := registration.Build(v1.CatalogDeps{BaseHandler: handlers.NewBaseHandler()})
	v1.RegisterCatalogRoutes(router.Group(path), handler, registration.Permission())
	request := func(t *testing.T, method, path string, body map[string]any, status int) response {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		var entity response
		if status == http.StatusOK || status == http.StatusCreated {
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &fields))
			require.NotContains(t, fields, "apiKey")
			require.NotContains(t, fields, "apiKeyConfigured")
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &entity))
		}
		return entity
	}

	body := map[string]any{
		"code": "CG", "name": "CoinGecko", "sourceType": "coingecko", "rateLimitRpm": 30, "isActive": true, "integrationPoolId": poolID,
	}
	keys := []struct {
		name string
		give any
	}{
		{name: "string", give: "rejected-key"},
		{name: "null", give: nil},
		{name: "empty string", give: ""},
	}
	for _, tt := range keys {
		t.Run("POST rejects "+tt.name, func(t *testing.T) {
			body["apiKey"] = tt.give
			request(t, http.MethodPost, path, body, http.StatusBadRequest)
		})
	}
	delete(body, "apiKey")
	created := request(t, http.MethodPost, path, body, http.StatusCreated)
	require.Equal(t, &poolID, created.IntegrationPoolID)
	itemPath := path + "/" + created.ID
	body["version"] = created.Version
	for _, tt := range keys {
		t.Run("PUT rejects "+tt.name, func(t *testing.T) {
			body["apiKey"] = tt.give
			request(t, http.MethodPut, itemPath, body, http.StatusBadRequest)
		})
	}
	delete(body, "apiKey")
	request(t, http.MethodPut, itemPath, body, http.StatusOK)
	read := request(t, http.MethodGet, itemPath, nil, http.StatusOK)
	require.Equal(t, &poolID, read.IntegrationPoolID)
	body["version"] = read.Version

	t.Run("omitted pool preserves it", func(t *testing.T) {
		delete(body, "integrationPoolId")
		request(t, http.MethodPut, itemPath, body, http.StatusOK)
		read = request(t, http.MethodGet, itemPath, nil, http.StatusOK)
		require.Equal(t, &poolID, read.IntegrationPoolID)
		body["version"] = read.Version
	})
	t.Run("response names the pool", func(t *testing.T) {
		require.NotNil(t, read.IntegrationPool)
		require.Equal(t, "CoinGecko pool", read.IntegrationPool.Name)
	})
	t.Run("a source without a limit gets the default", func(t *testing.T) {
		source := request(t, http.MethodPost, path, map[string]any{"code": "NL", "name": "No limit", "sourceType": "manual"}, http.StatusCreated)
		require.Equal(t, 30, source.RateLimitRPM)
	})
	t.Run("source type is required", func(t *testing.T) {
		request(t, http.MethodPost, path, map[string]any{"code": "NT", "name": "No type"}, http.StatusBadRequest)
	})
	t.Run("null clears the pool", func(t *testing.T) {
		body["integrationPoolId"] = nil
		request(t, http.MethodPut, itemPath, body, http.StatusOK)
		read = request(t, http.MethodGet, itemPath, nil, http.StatusOK)
		require.Nil(t, read.IntegrationPoolID)
		body["version"] = read.Version
	})
	t.Run("UUID assigns the pool", func(t *testing.T) {
		body["integrationPoolId"] = poolID
		request(t, http.MethodPut, itemPath, body, http.StatusOK)
		read = request(t, http.MethodGet, itemPath, nil, http.StatusOK)
		require.Equal(t, &poolID, read.IntegrationPoolID)
		body["version"] = read.Version
	})
	t.Run("invalid UUID is rejected", func(t *testing.T) {
		body["integrationPoolId"] = "not-a-uuid"
		request(t, http.MethodPut, itemPath, body, http.StatusBadRequest)
		stored := request(t, http.MethodGet, itemPath, nil, http.StatusOK)
		require.Equal(t, read.Version, stored.Version)
		require.Equal(t, &poolID, stored.IntegrationPoolID)
	})
}
