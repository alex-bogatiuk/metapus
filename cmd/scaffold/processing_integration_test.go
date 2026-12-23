//go:build integration

package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

type processingStepUp struct {
	fresh bool
	code  string
}

func (s *processingStepUp) HasFreshStepUp(_ context.Context, _, _ id.ID, _, code string, _ time.Time) (bool, error) {
	s.code = code
	return s.fresh, nil
}

func TestProcessingCommands(t *testing.T) {
	f := newRegisterImportFixture(t)
	type row struct {
		Article string `json:"article" meta:"label:Артикул" binding:"required"`
	}
	type params struct {
		Name  string `json:"name" meta:"label:Имя" binding:"required"`
		Items []row  `json:"items" meta:"label:Строки" binding:"required,min=1"`
	}
	otherOrg := f.addSupplier("OTHER", "За периметром", f.otherOrg, false)
	suppliers := func(ctx context.Context, _ params) (processing.Result, error) {
		reads, ok := readaccess.FromContext(ctx)
		require.True(t, ok)
		rows, err := reads.ReadIDs(ctx, "sub_supplier", []id.ID{f.supplier, f.currency, otherOrg})
		if err != nil {
			return processing.Result{}, err
		}
		return processing.Output("Поставщики", rows)
	}
	var syncRuns, attempts int
	reg := v1.NewFactoryRegistry()
	reg.RegisterProcessing(registry.Processing[params]{
		Key: "probe", Label: "Проверка", Subsystem: "Склад",
		Commands: []processing.Command[params]{
			{Key: "suppliers", Label: "Поставщики", Preview: suppliers, Run: suppliers},
			{Key: "check", Label: "Проверить", Preview: func(ctx context.Context, p params) (processing.Result, error) {
				var mode string
				err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, "SHOW transaction_read_only").Scan(&mode)
				return processing.Result{Message: mode}, err
			}, Run: func(_ context.Context, p params) (processing.Result, error) {
				syncRuns++
				return processing.Output(p.Name, p.Items)
			}},
			{Key: "apply", Label: "Применить", Restricted: true, Sensitive: true, Background: func(ctx context.Context, run operation.Run[params]) (processing.Result, error) {
				attempts++
				return processing.Result{Message: run.Options.Items[0].Article}, nil
			}},
		}})
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	step := &processingStepUp{}
	v1.RegisterProcessingRoutes(router.Group(""), reg, step, nil)
	call := func(ctx context.Context, path, body, key string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s", path, w.Body.String())
		return w.Body.String()
	}
	const base = "/processings/probe"
	const check = base + "/commands/check/"
	const apply = base + "/commands/apply/"
	const body = `{"name":"Иван","items":[{"article":"A-1"}]}`
	const run = "processing:probe:run"
	const extra = "processing:probe:apply"
	as := func(ctx context.Context, permissions ...string) context.Context {
		u := *appctx.GetUser(ctx)
		u.Permissions = permissions
		u.SessionID = id.New().String()
		return appctx.WithUser(ctx, &u)
	}
	user := as(f.ctx, run)
	full := as(f.ctx, run, extra)
	admin := as(f.admin)
	require.JSONEq(t, "[]", call(f.ctx, "/processings", "", "", 200))
	require.Contains(t, call(admin, "/processings", "", "", 200), "/admin/marked-objects")
	require.NotContains(t, call(user, "/processings", "", "", 200), "/admin/")
	call(user, "/processings/find_references", "", "", 403)
	call(admin, "/processings/marked_objects/commands/run/run", "{}", "abc", 404)
	meta := call(user, base, "", "", 200)
	for _, part := range []string{"processing", "Артикул", "Строки", "Проверить"} {
		require.Contains(t, meta, part)
	}
	require.NotContains(t, meta, "Применить")
	require.JSONEq(t, "["+meta+"]", call(user, "/meta/processings", "", "", 200))
	call(user, apply+"run", body, "no", 403)
	call(as(f.ctx, extra), apply+"run", body, "no", 403)
	require.Empty(t, step.code)
	require.Contains(t, call(full, apply+"run", body, "no", 403), "STEP_UP_REQUIRED")
	require.Equal(t, "processing.probe.apply", step.code)
	step.fresh = true
	for _, bad := range []string{"null", "{}", `{"name":"a","items":[{}]}`, `{"name":"a","items":[{"article":"b","extra":0}]}`} {
		call(user, check+"preview", bad, "", 400)
		call(user, check+"run", bad, "bad", 400)
	}
	require.JSONEq(t, `{"message":"on"}`, call(user, check+"preview", body, "", 200))
	call(user, check+"run", body, "", 400)
	out := call(user, check+"run", body, "once", 200)
	require.Contains(t, out, "A-1")
	require.JSONEq(t, out, call(user, check+"run", body, "once", 200))
	require.Contains(t, call(user, check+"run", strings.Replace(body, "A-1", "A-2", 1), "once", 409), "IDEMPOTENCY_KEY_REUSED")
	require.Equal(t, 1, syncRuns)

	reads, ok := readaccess.FromContext(f.admin)
	require.True(t, ok)
	catalog := sdktest.WithReadService(user, reads)
	permitted := as(catalog, run, "catalog:sub_supplier:read")
	scoped := security.WithDataScope(permitted, &security.DataScope{Dimensions: map[string][]string{"organization": {f.org.String()}}})
	scoped = security.WithFieldPolicies(scoped, map[string]*security.FieldPolicy{"sub_supplier:read": {EntityName: "sub_supplier", Action: "read", AllowedFields: []string{"*", "-code"}}})
	scoped = security.WithPolicyRules(scoped, []security.PolicyRule{subordinateRule(_supplierDef, "read", "doc.name == 'Рубль'")})
	for _, action := range []string{"preview", "run"} {
		path := base + "/commands/suppliers/" + action
		call(catalog, path, body, "no-read", 403)
		data := call(scoped, path, body, "authorized", 200)
		require.Contains(t, data, f.supplier.String())
		require.NotContains(t, data, "SUP")
		require.NotContains(t, data, f.currency.String())
		require.NotContains(t, data, otherOrg.String())
	}
	q := v1.ProcessingQueues(reg, func(ctx context.Context) (context.Context, error) { return ctx, nil })[step.code]
	start := func(ctx context.Context, key string) string {
		t.Helper()
		var reply struct {
			Job string `json:"jobId"`
		}
		data := call(ctx, apply+"run", body, key, 202)
		require.NoError(t, json.Unmarshal([]byte(data), &reply))
		require.NotEmpty(t, reply.Job)
		return apply + "jobs/" + reply.Job
	}
	job := start(admin, "job")
	require.Equal(t, job, start(admin, "job"))
	for _, path := range []string{job, job + "/errors"} {
		call(user, path, "", "", 403)
		call(full, path, "", "", 404)
	}
	call(full, job+"/cancel", "{}", "", 404)
	work := func() {
		t.Helper()
		ok, err := q.RunOne(f.ctx)
		require.NoError(t, err)
		require.True(t, ok)
	}
	work()
	require.Contains(t, call(admin, job, "", "", 200), "A-1")
	require.JSONEq(t, "[]", call(admin, job+"/errors", "", "", 200))
	// The author's HTTP principal still has the grants but the database no longer does.
	revoked := start(full, "revoked")
	work()
	require.Contains(t, call(full, revoked, "", "", 200), "failed")
	require.Equal(t, 1, attempts)
	cancelled := start(admin, "cancelled")
	call(admin, cancelled+"/cancel", "{}", "", 204)
	require.Contains(t, call(admin, cancelled, "", "", 200), "cancel")
}
