//go:build integration

package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
)

type maintainedMovement struct {
	entity.MovementBase
	Channel  string         `db:"channel" json:"channel" meta:"label:Канал" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

// maintenanceUsers are the sessions by token.
type maintenanceUsers map[string]appctx.UserContext

func (u maintenanceUsers) ValidateToken(ctx context.Context, token string) (*appctx.UserContext, error) {
	user, ok := u[token]
	if !ok {
		return nil, apperror.NewUnauthorized("invalid session")
	}
	user.UserID, user.SessionID, user.TenantID = id.New().String(), id.New().String(), tenant.GetTenantID(ctx)
	return &user, nil
}

type noProfiles struct {
	security_profile.ProfileProvider
}

func (noProfiles) GetUserProfile(context.Context, id.ID) (*security_profile.SecurityProfile, error) {
	return nil, nil
}

// diagnosticsStepUp confirms one action when it is fresh.
type diagnosticsStepUp struct {
	auth.MFARepository
	action string
	fresh  bool
}

func (m *diagnosticsStepUp) HasFreshStepUp(_ context.Context, _, _ id.ID, _, action string, _ time.Time) (bool, error) {
	return m.fresh && action == m.action, nil
}

// The registers are checked with system:admin, but rebuilt only by the
// administrator's role with a fresh step-up: the admin network and MFA rules
// hold for the role, not for a granted permission.
func TestRegisterMaintenanceAccess(t *testing.T) {
	f := newWebhookFixture(t, 0)
	register := accumulation.New[maintainedMovement](accumulation.Definition{Key: "kept", Label: "Учёт", Table: "reg_kept", Kind: accumulation.Balances})
	f.cfg.Registry.RegisterAccumulation(register)
	db := f.dbs[0]
	_, err := db.Pool.Exec(t.Context(), migration.AccumulationDDL(register.Schema()))
	require.NoError(t, err)
	_, err = db.Pool.Exec(t.Context(), "INSERT INTO reg_kept_balances (channel, quantity, updated_at) VALUES ('ghost', 5, NOW())")
	require.NoError(t, err)

	granted := []string{auth.PermissionSystemAdmin}
	f.cfg.JWTValidator = maintenanceUsers{
		"owner": {IsAdmin: true}, "admin": {Roles: []string{"admin"}}, "clerk": {},
		"granted": {Permissions: granted}, "security": {Roles: []string{"security_admin"}, Permissions: granted},
	}
	stepUp := &diagnosticsStepUp{action: "system.diagnostics.rebuild_balances"}
	f.cfg.MFARepo, f.cfg.ProfileProvider = stepUp, noProfiles{}
	router := NewRouter(f.cfg)
	call := func(token, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/system/diagnostics/registers/"+path, http.NoBody)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(middleware.TenantHeader, db.ID.String())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	require.Equal(t, http.StatusForbidden, call("clerk", http.MethodGet, "integrity").Code)
	for token, samples := range map[string]int{"owner": 1, "admin": 0, "granted": 0, "security": 0} {
		w := call(token, http.MethodGet, "integrity?register=kept")
		require.Equal(t, http.StatusOK, w.Code, "%s: %s", token, w.Body)
		var result accumulation.IntegrityCheckResult
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.Len(t, result.Registers, 1)
		require.Equal(t, 1, result.Registers[0].Mismatches, token)
		require.Len(t, result.Registers[0].Samples, samples, token)
	}

	require.Equal(t, http.StatusForbidden, call("admin", http.MethodPost, "kept/rebuild").Code, "without a step-up")
	stepUp.fresh = true
	for _, token := range []string{"clerk", "granted", "security"} {
		require.Equal(t, http.StatusForbidden, call(token, http.MethodPost, "kept/rebuild").Code, token)
	}
	w := call("admin", http.MethodPost, "kept/rebuild")
	require.Equal(t, http.StatusOK, w.Code, w.Body)
	require.JSONEq(t, `{"writtenRows":0,"deletedRows":1}`, w.Body.String())
}
