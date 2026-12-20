//go:build integration

package v1

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// The monitor is the administrator's role only, and a query is cancelled with
// a fresh step-up: the query named in the request, not whatever its process
// runs now. The cancellation is in the event log.
func TestProcessMonitorAccess(t *testing.T) {
	f := newWebhookFixture(t, 0)
	db := f.dbs[0]
	granted := []string{auth.PermissionSystemAdmin}
	f.cfg.JWTValidator = maintenanceUsers{
		"admin": {Roles: []string{"admin"}}, "granted": {Permissions: granted},
		"security": {Roles: []string{"security_admin"}, Permissions: granted}, "clerk": appctx.UserContext{},
	}
	stepUp := &diagnosticsStepUp{action: "system.diagnostics.cancel_query"}
	f.cfg.MFARepo, f.cfg.ProfileProvider = stepUp, noProfiles{}
	router := NewRouter(f.cfg)
	call := func(token, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/system/diagnostics/processes"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(middleware.TenantHeader, db.ID.String())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	conn, err := pgx.ConnectConfig(t.Context(), db.Pool.Config().ConnConfig)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(t.Context()) })
	pid := conn.PgConn().PID()
	ended := make(chan error, 1)
	go func() {
		_, err := conn.Exec(t.Context(), "SELECT pg_sleep(60), 'secret'", pgx.QueryExecModeSimpleProtocol)
		ended <- err
	}()
	var sleeping diagnostics.DBProcess
	require.Eventually(t, func() bool {
		w := call("admin", http.MethodGet, "", "")
		var snapshot diagnostics.ProcessSnapshot
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &snapshot) != nil {
			return false
		}
		for _, p := range snapshot.Processes {
			if uint32(p.PID) == pid && p.State == "active" {
				sleeping = p
				return snapshot.Instance != "" && len(snapshot.Requests) == 1
			}
		}
		return false
	}, 10*time.Second, 20*time.Millisecond)
	require.Equal(t, "SELECT pg_sleep(?), ?", sleeping.QueryPreview)

	path := "/" + strconv.Itoa(int(pid)) + "/cancel"
	started, err := json.Marshal(diagnostics.CancelQueryRequest{QueryStart: *sleeping.QueryStart})
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, call("admin", http.MethodPost, path, string(started)).Code, "without a step-up")
	stepUp.fresh = true
	for _, token := range []string{"clerk", "granted", "security"} {
		require.Equal(t, http.StatusForbidden, call(token, http.MethodGet, "", "").Code, token)
		require.Equal(t, http.StatusForbidden, call(token, http.MethodPost, path, string(started)).Code, token)
	}
	require.Equal(t, http.StatusBadRequest, call("admin", http.MethodPost, path, `{}`).Code)
	w := call("admin", http.MethodPost, path, `{"queryStart":"2026-01-01T00:00:00Z"}`)
	require.JSONEq(t, `{"cancelled":false}`, w.Body.String(), "another query of the process")

	w = call("admin", http.MethodPost, path, string(started))
	require.JSONEq(t, `{"cancelled":true}`, w.Body.String())
	select {
	case err := <-ended:
		require.Equal(t, "57014", postgres.SQLState(err))
	case <-time.After(10 * time.Second):
		t.Fatal("the query goes on")
	}
	var events int
	require.NoError(t, db.Pool.QueryRow(t.Context(), "SELECT COUNT(*) FROM sys_event_log WHERE event_type = $1 AND details->>'query' = 'SELECT pg_sleep(?), ?'",
		eventlog.EventSystemQueryCancelled).Scan(&events))
	require.Equal(t, 1, events)
}
