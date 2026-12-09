//go:build integration

package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	dbassets "github.com/alex-bogatiuk/metapus/db"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type importComponentRow struct {
	information.RecordBase
	Currency id.ID  `db:"currency_id" meta:"ref:currency" register:"dimension"`
	Value    string `db:"value" register:"resource"`
}

func TestRegisterImportComponent(t *testing.T) {
	register := information.New[importComponentRow](information.Definition{
		Key: "probe_component", Table: "reg_probe_component", Label: "Проверка загрузки",
		Mode: information.Independent, Periodicity: information.NonPeriodic, Import: true,
	})
	factories := configuration.Compose(none.New(), func(registry *v1.FactoryRegistry) {
		registry.RegisterInformation(register)
	})
	db := testsupport.NewSecurityTenants(t, migration.WithPermissions(factories.Permissions()))[0]
	user, currency := id.New(), id.New()
	ctx := db.Context(appctx.UserContext{UserID: user.String(), IsAdmin: true})
	_, err := db.Pool.Exec(ctx, migration.InformationDDL(register.Schema()))
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name)
		VALUES ($1,'worker-import@example.test','fixture',true,'Проверка','Импорта')`, user)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_currencies(id,code,name,iso_code,symbol)
		VALUES ($1,'TST','Тестовая валюта','TST','t')`, currency)
	require.NoError(t, err)

	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	worker := MultiTenantWorker{factories: factories}
	components := worker.tenantComponents(policies, configuration.TenantWorker{})
	require.Len(t, components, 1)
	component := components[0]
	require.Equal(t, "register-import", component.Name)
	require.True(t, component.Supervised)

	database := stdlib.OpenDBFromPool(db.Pool)
	defer func() { _ = database.Close() }()
	files, err := dbassets.PlatformMigrations()
	require.NoError(t, err)
	migrations, err := goose.NewProvider(goose.DialectPostgres, database, files, goose.WithTableName(migration.PlatformVersionTable))
	require.NoError(t, err)
	ready := make(chan bool, 2)
	_, err = migrations.ApplyVersion(ctx, 11, false)
	require.NoError(t, err)
	require.ErrorContains(t, component.Run(ctx, func(ok bool) { ready <- ok }), "tables are unavailable")
	require.Empty(t, ready)
	_, err = migrations.ApplyVersion(ctx, 11, true)
	require.NoError(t, err)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	v1.RegisterInformationImportRoutes(router.Group("/api/v1"), factories, v1.BuildReadRegistry(factories))
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	data := []byte("Валюта;Значение\nTST;Проверка\n")
	hash := sha256.Sum256(data)
	sha := hex.EncodeToString(hash[:])
	response := request(http.MethodPost, "/api/v1/registers/information/probe_component/imports",
		dto.CreateRegisterImportRequest{FileName: "probe.csv", Size: int64(len(data)), SHA256: sha})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var upload dto.RegisterImportUploadResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &upload))
	path := "/api/v1/register-imports/" + upload.ID.String()
	response = request(http.MethodPut, path+"/chunks/0", dto.PutRegisterImportChunkRequest{Content: base64.StdEncoding.EncodeToString(data), SHA256: sha})
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	response = request(http.MethodPost, path+"/start", registerimport.Options{
		Mode: registerimport.Upsert, Mapping: map[string]string{"Валюта": "currency_id", "Значение": "value"},
	})
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	run, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- component.Run(run, func(ok bool) { ready <- ok }) }()
	select {
	case ok := <-ready:
		require.True(t, ok)
	case err := <-done:
		t.Fatalf("register-import stopped before readiness: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("register-import readiness was not reported")
	}
	require.Eventually(t, func() bool {
		result := request(http.MethodGet, path, nil)
		if result.Code != http.StatusOK {
			return false
		}
		var status dto.RegisterImportResponse
		return json.Unmarshal(result.Body.Bytes(), &status) == nil && status.Status == registerimport.Completed && status.Written == 1
	}, 8*time.Second, 25*time.Millisecond)
	records, err := register.Records(ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, currency, records[0].Currency)
	require.Equal(t, "Проверка", records[0].Value)
	stop()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("register-import did not stop")
	}
	require.False(t, <-ready)
}
