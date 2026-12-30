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
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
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
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/operation_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type importComponentRow struct {
	information.RecordBase
	Currency id.ID      `db:"currency_id" json:"currencyId" meta:"ref:currency" register:"dimension"`
	Received types.Date `db:"received" json:"received" register:"dimension"`
	Checked  types.Date `db:"checked" json:"checked" register:"resource"`
	Value    string     `db:"value" json:"value" register:"resource"`
}

const (
	loadPath      = "/processings/load_register"
	loadComponent = "processing.load_register.load"
)

// loadClient drives the processing over HTTP as its form does.
type loadClient struct {
	t      *testing.T
	ctx    context.Context
	router *gin.Engine
}

func newLoadClient(t *testing.T, ctx context.Context, factories *v1.FactoryRegistry) loadClient {
	t.Helper()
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
	v1.RegisterProcessingRoutes(router.Group(""), factories, nil, nil)
	return loadClient{t: t, ctx: ctx, router: router}
}

func (c loadClient) request(method, path string, body any) *httptest.ResponseRecorder {
	c.t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(c.t, err)
	req := httptest.NewRequestWithContext(c.ctx, method, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", id.New().String())
	response := httptest.NewRecorder()
	c.router.ServeHTTP(response, req)
	return response
}

func (c loadClient) upload(name string, data []byte) id.ID {
	c.t.Helper()
	hash := sha256.Sum256(data)
	sha := hex.EncodeToString(hash[:])
	response := c.request(http.MethodPost, loadPath+"/files", dto.CreateFileRequest{FileName: name, Size: int64(len(data)), SHA256: sha})
	require.Equal(c.t, http.StatusCreated, response.Code, response.Body.String())
	var upload dto.FileUploadResponse
	require.NoError(c.t, json.Unmarshal(response.Body.Bytes(), &upload))
	response = c.request(http.MethodPut, loadPath+"/files/"+upload.ID.String()+"/chunks/0",
		dto.PutFileChunkRequest{Content: base64.StdEncoding.EncodeToString(data), SHA256: sha})
	require.Equal(c.t, http.StatusNoContent, response.Code, response.Body.String())
	return upload.ID
}

func (c loadClient) start(params registerimport.Params) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.request(http.MethodPost, loadPath+"/commands/load/run", params)
}

func (c loadClient) queue(params registerimport.Params) id.ID {
	c.t.Helper()
	response := c.start(params)
	require.Equal(c.t, http.StatusAccepted, response.Code, response.Body.String())
	var out processing.Response
	require.NoError(c.t, json.Unmarshal(response.Body.Bytes(), &out))
	return *out.JobID
}

func (c loadClient) job(uid id.ID) processing.Job {
	c.t.Helper()
	response := c.request(http.MethodGet, loadPath+"/commands/load/jobs/"+uid.String(), nil)
	require.Equal(c.t, http.StatusOK, response.Code, response.Body.String())
	var job processing.Job
	require.NoError(c.t, json.Unmarshal(response.Body.Bytes(), &job))
	return job
}

func (c loadClient) wait(uid id.ID, status operation.Status) processing.Job {
	c.t.Helper()
	require.Eventually(c.t, func() bool { return c.job(uid).Status == status }, 8*time.Second, 25*time.Millisecond)
	return c.job(uid)
}

func loadWorker(t *testing.T, factories *v1.FactoryRegistry, policies *security.PolicyEngine) configuration.Component {
	t.Helper()
	worker := MultiTenantWorker{Jobs: JobsConfiguration, factories: factories}
	components := worker.tenantComponents(policies, configuration.TenantWorker{})
	names := make([]string, len(components))
	for i, component := range components {
		require.True(t, component.Supervised)
		names[i] = component.Name
	}
	require.Equal(t, []string{"processing.change_catalog.run", "processing.load_register.check", loadComponent}, names)
	return components[2]
}

func TestRegisterLoadComponent(t *testing.T) {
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
	component := loadWorker(t, factories, policies)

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

	client := newLoadClient(t, ctx, factories)
	replaced := types.NewDate(2026, time.June, 1)
	other := importComponentRow{Currency: currency, Received: types.NewDate(2026, time.June, 2), Value: "Другой день"}
	require.NoError(t, register.Set(ctx, importComponentRow{Currency: id.New(), Received: replaced, Value: "Прежняя"}))
	require.NoError(t, register.Set(ctx, other))
	uid := client.queue(registerimport.Params{
		Register: register.Key(), File: client.upload("probe.csv", []byte("Валюта;Проверено;Значение\nTST;2026-05-31;Проверка\n")),
		Mode: registerimport.Replace, Scope: []registerimport.ScopeColumn{{Column: "received", Value: "01.06.2026"}},
		Columns: []registerimport.FileColumn{
			{Header: "Валюта", Column: "currency_id"}, {Header: "Проверено", Column: "checked"}, {Header: "Значение", Column: "value"},
		},
	})
	run, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- component.Run(run, func(ok bool) { ready <- ok }) }()
	select {
	case ok := <-ready:
		require.True(t, ok)
	case err := <-done:
		t.Fatalf("the component stopped before readiness: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the readiness was not reported")
	}
	require.Equal(t, "«Проверка загрузки», probe.csv: записано 1, удалено 1", client.wait(uid, operation.Completed).Result.Message)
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
		t.Fatal("the component did not stop")
	}
	require.False(t, <-ready)
}

type importOptionRow struct {
	information.RecordBase
	Currency id.ID  `db:"currency_id" json:"currencyId" meta:"ref:currency" register:"dimension"`
	Lot      string `db:"lot" json:"lot" register:"dimension" meta:"option:details"`
	Value    string `db:"value" json:"value" register:"resource"`
}

func TestRegisterLoadComponentRejectsDisabledOption(t *testing.T) {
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

	client := newLoadClient(t, ctx, factories)
	upload := func() registerimport.Params {
		t.Helper()
		return registerimport.Params{
			Register: register.Key(), File: client.upload("opt.csv", []byte("Валюта;Партия;Значение\nTST;L1;Проверка\n")), Mode: registerimport.Upsert,
			Columns: []registerimport.FileColumn{{Header: "Валюта", Column: "currency_id"}, {Header: "Партия", Column: "lot"}, {Header: "Значение", Column: "value"}},
		}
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
	queued := client.queue(upload())
	uploaded := upload()
	setOption(false)
	// While the option is off, HTTP refuses the columns and the start of a file
	// uploaded before.
	requireHiddenDimension(client.request(http.MethodPost, loadPath+"/commands/columns/preview", uploaded))
	requireHiddenDimension(client.start(uploaded))

	component := loadWorker(t, factories, policies)
	ready := make(chan bool, 2)
	run, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- component.Run(run, func(ok bool) { ready <- ok }) }()
	require.True(t, <-ready)
	require.Equal(t, "VALIDATION_ERROR", client.wait(queued, operation.Failed).ErrorCode)
	stop()
	require.NoError(t, <-done)

	rows, err := register.Records(ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Empty(t, rows)

	// Case 2: option disabled after the stage check, right before the lock.
	setOption(true)
	midFlight := client.queue(upload())
	reads := postgres.NewAuthorizedReadService(v1.BuildReadRegistry(factories), policies)
	loader := factories.RegisterLoader()
	open := loader.Stage
	loader.Stage = func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
		stage, err := open(ctx, plan)
		return stageBeforeLock{Stage: stage, before: func() { setOption(false) }}, err
	}
	registry := processing.NewRegistry(func(any) *processing.Violation { return nil })
	registry.Register(loader.Definition())
	action, err := registry.Lookup(ctx, registerimport.Key, "load")
	require.NoError(t, err)
	bind := func(ctx context.Context) (context.Context, error) {
		return factories.FieldOptions().Rebind(readaccess.WithService(ctx, reads))
	}
	worked, err := operation_repo.NewQueue(action.Operation(bind, processing.Outcomes{
		Events: postgres.NewEventLogRepo(), Notices: postgres.NewNotificationRepo(),
	})).RunOne(ctx)
	require.NoError(t, err)
	require.True(t, worked)
	job := client.job(midFlight)
	require.Equal(t, operation.Failed, job.Status)
	require.Equal(t, "VALIDATION_ERROR", job.ErrorCode)

	rows, err = register.Records(ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Empty(t, rows)
}

type stageBeforeLock struct {
	registerimport.Stage
	before func()
}

func (s stageBeforeLock) Lock(ctx context.Context) error {
	s.before()
	return s.Stage.Lock(ctx)
}
