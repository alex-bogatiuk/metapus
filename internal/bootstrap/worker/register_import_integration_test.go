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
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type importComponentRow struct {
	information.RecordBase
	Currency id.ID      `db:"currency_id" meta:"ref:currency" register:"dimension"`
	Received types.Date `db:"received" register:"dimension"`
	Checked  types.Date `db:"checked" register:"resource"`
	Value    string     `db:"value" register:"resource"`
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
	require.Len(t, components, 2, "and the platform's bulk change of catalogs")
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
	replaced := types.NewDate(2026, time.June, 1)
	other := importComponentRow{Currency: currency, Received: types.NewDate(2026, time.June, 2), Value: "Другой день"}
	require.NoError(t, register.Set(ctx, importComponentRow{Currency: id.New(), Received: replaced, Value: "Прежняя"}))
	require.NoError(t, register.Set(ctx, other))
	data := []byte("Валюта;Проверено;Значение\nTST;2026-05-31;Проверка\n")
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
		Mode: registerimport.Replace, Scope: map[string]string{"received": "01.06.2026"},
		Mapping: map[string]string{"Валюта": "currency_id", "Проверено": "checked", "Значение": "value"},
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
	require.ElementsMatch(t, []importComponentRow{
		other, {Currency: currency, Received: replaced, Checked: types.NewDate(2026, time.May, 31), Value: "Проверка"},
	}, records, "the file replaces the records of the day it names")
	stop()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("register-import did not stop")
	}
	require.False(t, <-ready)
}

type importOptionRow struct {
	information.RecordBase
	Currency id.ID  `db:"currency_id" meta:"ref:currency" register:"dimension"`
	Lot      string `db:"lot" register:"dimension" meta:"option:details"`
	Value    string `db:"value" register:"resource"`
}

func TestRegisterImportComponentRejectsDisabledOption(t *testing.T) {
	register := information.New[importOptionRow](information.Definition{
		Key: "probe_opt_import", Table: "reg_probe_opt_import", Label: "Проверка опций загрузки",
		Mode: information.Independent, Periodicity: information.NonPeriodic, Import: true,
	})
	factories := configuration.Compose(none.New(), func(registry *v1.FactoryRegistry) {
		v1.RegisterInLayer(registry, v1.RegistrationLayer{Kind: v1.LayerBase}, func(r *v1.FactoryRegistry) {
			v1.DeclareOption(r, options.NewOption("details", "Детализация"))
			r.RegisterInformation(register)
		})
	})
	db := testsupport.NewSecurityTenants(t, migration.WithPermissions(factories.Permissions()))[0]
	user, currency := id.New(), id.New()
	ctx := db.Context(appctx.UserContext{UserID: user.String(), IsAdmin: true})
	_, err := db.Pool.Exec(ctx, migration.InformationDDL(register.Schema()))
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name)
		VALUES ($1,'worker-opt@example.test','fixture',true,'Проверка','Опций')`, user)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_currencies(id,code,name,iso_code,symbol)
		VALUES ($1,'TST','Тестовая валюта','TST','t')`, currency)
	require.NoError(t, err)

	setOption := func(enabled bool) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, `INSERT INTO sys_functional_options(key,enabled) VALUES('details',$1)
			ON CONFLICT(key) DO UPDATE SET enabled=excluded.enabled`, enabled)
		require.NoError(t, err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		bound, err := factories.FieldOptions().Bind(c.Request.Context())
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(bound)
	})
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

	data := []byte("Валюта;Партия;Значение\nTST;L1;Проверка\n")
	hash := sha256.Sum256(data)
	sha := hex.EncodeToString(hash[:])
	create := func() *httptest.ResponseRecorder {
		return request(http.MethodPost, "/api/v1/registers/information/probe_opt_import/imports",
			dto.CreateRegisterImportRequest{FileName: "opt.csv", Size: int64(len(data)), SHA256: sha})
	}
	uploadFile := func() string {
		t.Helper()
		resp := create()
		require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
		var upload dto.RegisterImportUploadResponse
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &upload))
		path := "/api/v1/register-imports/" + upload.ID.String()
		resp = request(http.MethodPut, path+"/chunks/0", dto.PutRegisterImportChunkRequest{Content: base64.StdEncoding.EncodeToString(data), SHA256: sha})
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		return path
	}
	start := func(path string) *httptest.ResponseRecorder {
		return request(http.MethodPost, path+"/start", registerimport.Options{
			Mode:    registerimport.Upsert,
			Mapping: map[string]string{"Валюта": "currency_id", "Партия": "lot", "Значение": "value"},
		})
	}
	queueJob := func() string {
		t.Helper()
		path := uploadFile()
		resp := start(path)
		require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
		return path
	}
	requireHiddenDimension := func(resp *httptest.ResponseRecorder) {
		t.Helper()
		require.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
		require.Contains(t, resp.Body.String(), "Для загрузки нужны все измерения регистра")
	}

	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)

	// Case 1: option disabled after job is queued, before worker executes it.
	setOption(true)
	queuedPath := queueJob()
	uploadedPath := uploadFile()
	setOption(false)
	// While the option is off, HTTP refuses both a new upload and the start of
	// a file uploaded before.
	requireHiddenDimension(create())
	requireHiddenDimension(start(uploadedPath))

	w := MultiTenantWorker{factories: factories}
	component := w.registerImportComponent(policies)
	ready := make(chan bool, 2)
	run, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- component.Run(run, func(ok bool) { ready <- ok }) }()
	require.True(t, <-ready)
	require.Eventually(t, func() bool {
		resp := request(http.MethodGet, queuedPath, nil)
		if resp.Code != http.StatusOK {
			return false
		}
		var status dto.RegisterImportResponse
		return json.Unmarshal(resp.Body.Bytes(), &status) == nil && status.Status == registerimport.Failed && status.ErrorCode != nil && *status.ErrorCode == "VALIDATION_ERROR"
	}, 8*time.Second, 25*time.Millisecond)
	stop()
	require.NoError(t, <-done)

	rows, err := register.Records(ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Empty(t, rows)

	// Case 2: option disabled mid-flight at BeforeApply barrier (after plan & stage check, before Lock/Apply).
	setOption(true)
	midFlightPath := queueJob()
	registry := v1.BuildReadRegistry(factories)
	reads := postgres.NewAuthorizedReadService(registry, policies)
	principals := readaccess.NewPrincipalLoader(auth_repo.NewUserRepo(), security_repo.NewProfileRepo())
	jobs := register_repo.NewImportJobs(postgres.NewEventLogRepo(), postgres.NewNotificationRepo(), factories.InformationRegisters()...)
	executor := registerimport.Worker{
		Service: registerimport.NewService(jobs, register_repo.ImportTransaction, importing.OpenRegisterPreview,
			postgres.ImportCatalogLookup(registry), factories.InformationRegisters()),
		Attempts: jobs,
		Open:     importing.OpenRegisterFile,
		Stage: func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
			return register_repo.NewImportStage(ctx, plan, reads)
		},
		Principal:    principals.ContextFor,
		FieldOptions: factories.FieldOptions(),
		Barrier: func(_ context.Context, _ registerimport.Job, point string) error {
			if point == registerimport.BeforeApply {
				setOption(false)
			}
			return nil
		},
	}
	worked, err := executor.RunOne(ctx)
	require.NoError(t, err)
	require.True(t, worked)

	resp := request(http.MethodGet, midFlightPath, nil)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var status dto.RegisterImportResponse
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &status))
	require.Equal(t, registerimport.Failed, status.Status)
	require.NotNil(t, status.ErrorCode)
	require.Equal(t, "VALIDATION_ERROR", *status.ErrorCode)

	rows, err = register.Records(ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Empty(t, rows)
}
