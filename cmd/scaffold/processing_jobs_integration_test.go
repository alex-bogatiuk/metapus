//go:build integration

package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	sdkprocessing "github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// Background runs of different queues overlap, an administrator can see and stop
// anyone's, and each end is logged and announced to the author once.
func TestProcessingRuns(t *testing.T) {
	f := newRegisterImportFixture(t)
	type params struct {
		Queue string `json:"queue" meta:"label:Очередь"`
	}
	started, release := make(chan struct{}), make(chan struct{})
	reg := v1.NewFactoryRegistry()
	reg.RegisterProcessing(registry.Processing[params]{Key: "labels", Label: "Этикетки", Subsystem: "Склад",
		Commands: []sdkprocessing.Command[params]{{
			Key: "print", Label: "Напечатать", Mode: operation.External,
			QueueKey: func(_ context.Context, p params) string { return p.Queue },
			Background: func(_ context.Context, run operation.Run[params]) (sdkprocessing.Result, error) {
				if run.Options.Queue == "slow" {
					close(started)
					<-release
				}
				run.Report(operation.RowError{Column: "A-1", Code: "NO_PRICE", Message: "Нет цены"})
				return sdkprocessing.Result{Message: "Напечатано 5"}, nil
			},
		}}})
	bind := func(ctx context.Context) (context.Context, error) { return ctx, nil }
	q := v1.ProcessingQueues(reg, bind)["processing.labels.print"]
	f.exec(`INSERT INTO auth_permissions(id,code,name,resource,action) VALUES ($1,'processing:labels:run','Этикетки','processing_labels','run') ON CONFLICT DO NOTHING`, id.New())
	f.exec(`INSERT INTO auth_role_permissions(role_id,permission_id) SELECT r.id,p.id FROM auth_roles r, auth_permissions p WHERE r.code='operator' AND p.code='processing:labels:run'`)
	as := func(ctx context.Context) context.Context {
		u := *appctx.GetUser(ctx)
		u.Permissions = []string{"processing:labels:run"}
		return appctx.WithUser(ctx, &u)
	}
	author, other := as(f.ctx), as(f.other)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	v1.RegisterProcessingRoutes(router.Group(""), reg, nil, nil)
	call := func(ctx context.Context, method, path string, status int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, "/processings/labels"+path, nil))
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	list := func(ctx context.Context) []processing.JobSummary {
		t.Helper()
		var jobs []processing.JobSummary
		require.NoError(t, json.Unmarshal(call(ctx, "GET", "/jobs", 200), &jobs))
		return jobs
	}
	start := func(ctx context.Context, queue string) string {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, "POST", "/processings/labels/commands/print/run", strings.NewReader(`{"queue":"`+queue+`"}`))
		req.Header.Set("Idempotency-Key", id.New().String())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, 202, w.Code, w.Body.String())
		var reply processing.Response
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reply))
		return reply.JobID.String()
	}
	work := func(want bool) {
		t.Helper()
		worked, err := q.RunOne(f.ctx)
		require.NoError(t, err)
		require.Equal(t, want, worked)
	}

	start(author, "slow")
	waiting := start(author, "slow")
	done := make(chan error, 1)
	go func() { _, err := q.RunOne(f.ctx); done <- err }()
	<-started
	fast := start(other, "fast")
	work(true)
	work(false) // The second job of the slow queue still waits for the first.

	require.Len(t, list(author), 2)
	require.Len(t, list(other), 1)
	everyone := list(f.admin)
	require.Len(t, everyone, 3)
	require.Equal(t, fast, everyone[0].ID.String())
	require.Equal(t, "Имя Фамилия", everyone[0].AuthorName)
	require.Equal(t, "print", everyone[0].Command)
	require.Equal(t, "Напечатано 5", everyone[0].Message)
	require.EqualValues(t, 1, everyone[0].Progress.ErrorCount)
	require.Empty(t, list(author)[0].AuthorName)
	call(f.ctx, "GET", "/jobs", 403)

	call(other, "POST", "/commands/print/jobs/"+waiting+"/cancel", 404)
	call(f.admin, "POST", "/commands/print/jobs/"+waiting+"/cancel", 204)
	close(release)
	require.NoError(t, <-done)
	own := start(author, "slow2")
	call(author, "POST", "/commands/print/jobs/"+own+"/cancel", 204)

	require.EqualValues(t, 4, f.scalar("SELECT count(*) FROM sys_event_log WHERE event_type='processing.finished'"))
	require.EqualValues(t, 1, f.scalar(`SELECT count(*) FROM sys_event_log WHERE entity_id=$1 AND details->>'status'='cancelled'
		AND details->>'cancelledBy'=$2`, waiting, appctx.GetUser(f.admin).UserID))
	require.EqualValues(t, 2, f.scalar(`SELECT count(*) FROM sys_notifications WHERE severity='warning'
		AND title='Обработка завершена с ошибками' AND message='«Этикетки» — Напечатать: Напечатано 5, ошибок: 1'`))
	require.EqualValues(t, 1, f.scalar(`SELECT count(*) FROM sys_notifications WHERE title='Обработку отменил администратор'
		AND user_id=$1 AND link=$2`, f.author, "/processings/labels?command=print&job="+waiting))
	require.EqualValues(t, 3, f.scalar("SELECT count(*) FROM sys_notifications"))
}

// A request repeated while the first one runs is told to keep its key: with a
// new one the client would run the command twice.
func TestProcessingRepeatedWhileRunning(t *testing.T) {
	f := newRegisterImportFixture(t)
	started, release := make(chan struct{}), make(chan struct{})
	runs := 0
	reg := v1.NewFactoryRegistry()
	reg.RegisterProcessing(registry.Processing[struct{}]{Key: "slow", Label: "Долгая", Subsystem: "Склад",
		Commands: []sdkprocessing.Command[struct{}]{{Key: "count", Label: "Посчитать", Run: func(context.Context, struct{}) (sdkprocessing.Result, error) {
			runs++
			close(started)
			<-release
			return sdkprocessing.Result{Message: "Готово"}, nil
		}}}})
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	v1.RegisterProcessingRoutes(router.Group(""), reg, nil, nil)
	run := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(f.admin, "POST", "/processings/slow/commands/count/run", strings.NewReader(body))
		req.Header.Set("Idempotency-Key", "one")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- run("{}") }()
	<-started
	repeated := run("{}")
	close(release)
	require.Equal(t, 200, (<-first).Code)
	require.Equal(t, 409, repeated.Code, repeated.Body.String())
	require.Contains(t, repeated.Body.String(), "IDEMPOTENCY_IN_PROGRESS")
	require.Contains(t, run("{}").Body.String(), "Готово")
	require.Equal(t, 1, runs)
}
