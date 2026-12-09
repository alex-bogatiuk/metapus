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
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
)

func TestRegisterImportVisibility(t *testing.T) {
	f := newRegisterImportFixture(t)
	otherProfile := id.New()
	f.exec("INSERT INTO auth_security_profiles(id,code,name,description) VALUES ($1,'other_operator','Other','')", otherProfile)
	f.exec("INSERT INTO auth_user_security_profiles(user_id,profile_id) VALUES ($1,$2)", appctx.GetUserID(f.other), otherProfile)
	f.exec(`INSERT INTO auth_security_profile_dimensions(profile_id,entity_name,dimension_name,allowed_ids)
		VALUES ($1,'sub_supplier','organization',$2)`, otherProfile, []string{f.otherOrg.String()})
	otherID, err := id.Parse(appctx.GetUserID(f.other))
	require.NoError(t, err)
	principal, err := f.worker.Principal(f.other, otherID)
	require.NoError(t, err)
	uid := f.queue("sub_offer", "private-supplier-name.csv", offerCSV("SUP;one;bad;CUR;2;да\n"), replaceOptions())
	f.run(uid, registerimport.Failed)
	listPath := registerPath("sub_offer") + "/imports"
	shared := map[string]bool{}
	for _, key := range []string{
		"id", "register", "author", "status", "mode", "run", "failures", "createdAt", "lastActivityAt", "queuedAt", "startedAt", "finishedAt",
		"phase", "bytesRead", "rows", "applied", "errorCount", "written", "deleted", "wouldWrite", "wouldDelete",
	} {
		shared[key] = true
	}
	check := func(ctx context.Context, detailed bool) {
		t.Helper()
		status := f.call(ctx, "GET", importPath(uid), nil, 200)
		list := f.call(ctx, "GET", listPath, nil, 200)
		var view map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(status.Body.Bytes(), &view))
		require.JSONEq(t, "["+status.Body.String()+"]", list.Body.String())
		if detailed {
			for _, key := range []string{"fileName", "fileSize", "mapping", "scope", "period", "dryRun", "errorCode", "errorMessage"} {
				require.Contains(t, view, key)
			}
			require.JSONEq(t, `"private-supplier-name.csv"`, string(view["fileName"]))
			require.JSONEq(t, `{"supplier_id":"SUP"}`, string(view["scope"]))
			f.call(ctx, "GET", importPath(uid)+"/errors", nil, 200)
			return
		}
		keys := make(map[string]bool, len(view))
		for key := range view {
			keys[key] = true
		}
		require.Equal(t, shared, keys)
		f.call(ctx, "GET", importPath(uid)+"/errors", nil, 403)
	}
	check(principal, false)
	check(f.ctx, true)
	check(f.admin, true)
	var details []byte
	require.NoError(t, f.tenants[0].Pool.QueryRow(f.ctx, `SELECT details FROM sys_event_log
		WHERE event_type='register_import.finished' AND entity_id=$1`, uid).Scan(&details))
	require.JSONEq(t, `{"register":"sub_offer","status":"failed"}`, string(details))
}

func TestRegisterImportCleanup(t *testing.T) {
	f := newRegisterImportFixture(t)
	data := offerCSV("SUP;one;1;CUR;2;да\n")
	expired := f.upload("sub_offer", "expire.csv", data)
	f.exec("UPDATE sys_register_imports SET last_activity_at=clock_timestamp()-interval '25 hours' WHERE id=$1", expired)
	recent := f.upload("sub_offer", "recent.csv", data)
	f.exec(`UPDATE sys_register_imports SET created_at=clock_timestamp()-interval '25 hours',
		last_activity_at=clock_timestamp()-interval '1 hour' WHERE id=$1`, recent)
	old := f.queuedOffer(1)
	f.cancel(old, 204)
	f.exec("UPDATE sys_register_imports SET finished_at=clock_timestamp()-interval '91 days' WHERE id=$1", old)
	require.NoError(t, f.jobs.Cleanup(f.ctx))
	require.Equal(t, registerimport.Expired, f.job(expired).Status)
	require.Zero(t, f.chunks(expired))
	require.Equal(t, registerimport.Uploading, f.job(recent).Status)
	require.EqualValues(t, 1, f.chunks(recent))
	f.call(f.ctx, "GET", importPath(old), nil, 404)
}

func TestRegisterImportTenants(t *testing.T) {
	f := newRegisterImportFixture(t)
	uid := f.queuedOffer(5)
	other := f.tenants[1].Context(*appctx.GetUser(f.ctx))
	f.call(other, "GET", importPath(uid), nil, 404)
	response := f.call(other, "GET", registerPath("sub_offer")+"/imports", nil, 200)
	require.JSONEq(t, "[]", response.Body.String())
	worked, err := f.worker.RunOne(other)
	require.NoError(t, err)
	require.False(t, worked)
	require.Equal(t, registerimport.Queued, f.job(uid).Status)
	f.run(uid, registerimport.Completed)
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
			f.worker.Stage = func(context.Context, registerimport.Plan) (registerimport.Stage, error) {
				return nil, tt.give
			}
			f.run(uid, registerimport.Failed)
			wantCode, wantMessage := tt.wantCode, tt.wantMessage
			if wantCode == "" {
				wantCode, wantMessage = apperror.CodeInternal, "Не удалось выполнить загрузку"
			}
			view := f.status(uid)
			require.NotNil(t, view.ErrorCode)
			require.NotNil(t, view.ErrorMessage)
			require.Equal(t, wantCode, *view.ErrorCode)
			require.Equal(t, wantMessage, *view.ErrorMessage)
			journal := f.call(f.ctx, "GET", registerPath("sub_offer")+"/imports?limit=1", nil, 200)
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
	f.run(next, registerimport.Completed)
	require.Equal(t, registerimport.Cancelled, f.job(expired).Status)
	require.Zero(t, f.chunks(expired))
	require.EqualValues(t, 29, f.offerAt("one").Price)
}
