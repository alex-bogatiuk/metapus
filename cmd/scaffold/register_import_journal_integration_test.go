//go:build integration

package main

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	dbassets "github.com/alex-bogatiuk/metapus/db"
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
)

// The author sees own loads, an administrator everyone's, others none.
func TestRegisterImportVisibility(t *testing.T) {
	f := newRegisterImportFixture(t)
	uid := f.queue("sub_offer", "private-supplier-name.csv", offerCSV("SUP;one;bad;CUR;2;да\n"), replaceOptions())
	f.run(uid, operation.Failed)
	path := jobPath("load", uid)
	for _, ctx := range []context.Context{f.ctx, f.admin} {
		var view processing.Job
		require.NoError(t, json.Unmarshal(f.call(ctx, "GET", path, nil, 200).Body.Bytes(), &view))
		require.Equal(t, "private-supplier-name.csv", view.FileName)
		var list []processing.JobSummary
		require.NoError(t, json.Unmarshal(f.call(ctx, "GET", loadPath+"/jobs", nil, 200).Body.Bytes(), &list))
		require.Len(t, list, 1)
		require.Equal(t, view.FileName, list[0].FileName)
		require.Equal(t, "«Регистр sub_offer», private-supplier-name.csv: в файле есть ошибки", list[0].Message)
		f.call(ctx, "GET", path+"/errors", nil, 200)
		var params registerimport.Params
		require.NoError(t, json.Unmarshal(f.call(ctx, "GET", path+"/parameters", nil, 200).Body.Bytes(), &params))
		require.Equal(t, []registerimport.ScopeColumn{{Column: "supplier_id", Value: "SUP"}}, params.Scope)
	}
	require.JSONEq(t, "[]", f.call(f.other, "GET", loadPath+"/jobs", nil, 200).Body.String())
	for _, detail := range []string{"", "/errors", "/parameters"} {
		f.call(f.other, "GET", path+detail, nil, 404)
	}
	var details []byte
	require.NoError(t, f.tenants[0].Pool.QueryRow(f.ctx, `SELECT details FROM sys_event_log
		WHERE event_type='processing.finished' AND entity_id=$1`, uid).Scan(&details))
	require.JSONEq(t, `{"processing":"load_register","command":"load","queue":"sub_offer","status":"failed","applied":0,"errors":1,"errorCode":"ROW_ERRORS"}`, string(details))
}

func TestRegisterImportCleanup(t *testing.T) {
	f := newRegisterImportFixture(t)
	recent, old := f.queuedOffer(1), f.queuedOffer(2)
	for _, uid := range []id.ID{recent, old} {
		f.cancel(uid, 204)
	}
	f.exec("UPDATE sys_operations SET finished_at=clock_timestamp()-interval '89 days' WHERE id=$1", recent)
	f.exec("UPDATE sys_operations SET finished_at=clock_timestamp()-interval '91 days' WHERE id=$1", old)
	require.NoError(t, f.jobs.Cleanup(f.ctx))
	f.call(f.ctx, "GET", jobPath("load", recent), nil, 200)
	f.call(f.ctx, "GET", jobPath("load", old), nil, 404)
}

func TestRegisterImportTenants(t *testing.T) {
	f := newRegisterImportFixture(t)
	uid := f.queuedOffer(5)
	other := f.tenants[1].Context(*appctx.GetUser(f.ctx))
	f.call(other, "GET", jobPath("load", uid), nil, 404)
	response := f.call(other, "GET", loadPath+"/jobs", nil, 200)
	require.JSONEq(t, "[]", response.Body.String())
	worked, err := f.worker.RunOne(other)
	require.NoError(t, err)
	require.False(t, worked)
	require.Equal(t, operation.Queued, f.job(uid).Status)
	f.run(uid, operation.Completed)
	var rows int
	require.NoError(t, f.tenants[1].Pool.QueryRow(other, "SELECT count(*) FROM reg_sub_offer").Scan(&rows))
	require.Zero(t, rows)

	db, err := sql.Open("pgx", f.tenants[1].Pool.Config().ConnConfig.ConnString())
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	files, err := dbassets.PlatformMigrations()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithTableName(migration.PlatformVersionTable))
	require.NoError(t, err)
	_, err = provider.ApplyVersion(other, 11, false)
	require.NoError(t, err)
	ready := make(chan bool, 2)
	require.ErrorContains(t, f.worker.Run(other, func(value bool) { ready <- value }), "tables are unavailable")
	require.Empty(t, ready)
	_, err = provider.ApplyVersion(other, 11, true)
	require.NoError(t, err)
	run, stop := context.WithCancel(other)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(run, func(value bool) { ready <- value }) }()
	require.True(t, receiveImport(t, ready))
	stop()
	require.NoError(t, receiveImport(t, done))
	require.False(t, receiveImport(t, ready))
}

func TestRegisterImportErrorPrivacy(t *testing.T) {
	f := newRegisterImportFixture(t)
	const detail = "private adapter context"
	for _, tt := range []struct {
		name                  string
		give                  error
		wantCode, wantMessage string
	}{
		{name: "public", give: apperror.NewBusinessRule("IMPORT_RULE", "Публичная ошибка"), wantCode: "IMPORT_RULE", wantMessage: "Публичная ошибка"},
		{name: "wrapped_database", give: fmt.Errorf("lookup: %w", &apperror.AppError{Code: apperror.CodeDatabase, HTTPStatus: 422, Message: detail})},
		{name: "internal_4xx", give: &apperror.AppError{Code: apperror.CodeInternal, HTTPStatus: 422, Message: detail}},
		{name: "no_status", give: &apperror.AppError{Code: "OTHER", Message: detail}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uid := f.queuedOffer(29)
			f.worker.loader.Stage = func(context.Context, registerimport.Plan) (registerimport.Stage, error) {
				return nil, tt.give
			}
			f.run(uid, operation.Failed)
			wantCode, wantMessage := tt.wantCode, tt.wantMessage
			if wantCode == "" {
				wantCode, wantMessage = apperror.CodeInternal, "Не удалось выполнить операцию"
			}
			view := f.status(uid)
			require.Equal(t, wantCode, view.ErrorCode)
			require.Equal(t, wantMessage, view.ErrorMessage)
			journal := f.call(f.ctx, "GET", loadPath+"/jobs?limit=1", nil, 200)
			require.NotContains(t, journal.Body.String(), detail)
			require.Contains(t, journal.Body.String(), wantMessage)
			require.Zero(t, f.offerCount())
		})
	}
}

func TestRegisterImportClaimContinuesAfterRecovery(t *testing.T) {
	f := newRegisterImportFixture(t)
	expired := f.queuedOffer(17)
	_, claimed, err := f.jobs.Claim(f.ctx)
	require.NoError(t, err)
	require.True(t, claimed)
	f.cancel(expired, 204)
	f.expireLease(expired)
	next := f.queuedOffer(29)
	f.run(next, operation.Completed)
	require.Equal(t, operation.Cancelled, f.job(expired).Status)
	require.False(t, f.held(expired))
	require.EqualValues(t, 29, f.offerAt("one").Price)
}
