//go:build integration

package v1

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/authjwt"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
)

// The counters count the list's own filter whatever severity it is narrowed
// to, routine events stay out unless asked for, and one tenant's counts are
// never shown to another.
func TestEventLogCountersFollowTheList(t *testing.T) {
	f := newWebhookFixture(t, 4)
	f.cfg.ProfileProvider = &clearedProfiles{}
	f.cfg.JWTValidator = maintenanceUsers{"reader": {Permissions: []string{auth.PermissionEventLogRead}}}
	router := NewRouter(f.cfg)
	seed := func(tenantIdx int, eventType eventlog.EventType, severity eventlog.Severity, category eventlog.Category, message string) {
		_, err := f.dbs[tenantIdx].Pool.Exec(t.Context(),
			`INSERT INTO sys_event_log (id, category, severity, event_type, message, changes) VALUES ($1, $2, $3, $4, $5, '{"fields":{"name":{"old":"prior-value"}}}')`,
			id.New(), category, severity, eventType, message)
		require.NoError(t, err)
	}
	for range 3 {
		seed(0, eventlog.EventSessionRefresh, eventlog.SeverityInfo, eventlog.CategorySession, "Token refreshed")
	}
	seed(0, eventlog.EventSessionLogin, eventlog.SeverityInfo, eventlog.CategorySession, "User logged in: anna")
	seed(0, eventlog.EventSessionLoginFailed, eventlog.SeverityWarning, eventlog.CategorySession, "Login failed: anna")
	seed(0, eventlog.EventAPIError500, eventlog.SeverityError, eventlog.CategoryAPI, "GET /x")
	seed(1, eventlog.EventSystemPanic, eventlog.SeverityCritical, eventlog.CategorySystem, "panic")

	get := func(tenantIdx int, path string, answer any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/system/event-log"+path, nil)
		req.Header.Set("Authorization", "Bearer reader")
		req.Header.Set(middleware.TenantHeader, f.dbs[tenantIdx].ID.String())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "prior-value", "the values are shown by the object's own history")
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), answer))
	}
	const routine = "excludeEventType=session.token_refresh"
	for _, tt := range []struct {
		query string
		items int
		stats dto.EventLogStatsResponse
	}{
		{"", 6, dto.EventLogStatsResponse{Total: 6, Info: 4, Warning: 1, Error: 1}},
		{routine, 3, dto.EventLogStatsResponse{Total: 3, Info: 1, Warning: 1, Error: 1}},
		{routine + "&severity=warning", 1, dto.EventLogStatsResponse{Total: 3, Info: 1, Warning: 1, Error: 1}},
		{routine + "&category=session", 2, dto.EventLogStatsResponse{Total: 2, Info: 1, Warning: 1}},
		{routine + "&search=anna", 2, dto.EventLogStatsResponse{Total: 2, Info: 1, Warning: 1}},
		{routine + "&eventType=session.token_refresh", 3, dto.EventLogStatsResponse{Total: 3, Info: 3}},
		{"dateTo=2020-01-01", 0, dto.EventLogStatsResponse{}},
	} {
		var list struct {
			Items []dto.EventLogResponse `json:"items"`
		}
		get(0, "?"+tt.query, &list)
		require.Len(t, list.Items, tt.items, tt.query)
		var stats dto.EventLogStatsResponse
		get(0, "/stats?"+tt.query, &stats)
		require.Equal(t, tt.stats, stats, tt.query)
	}
	var other dto.EventLogStatsResponse
	get(1, "/stats", &other)
	require.Equal(t, dto.EventLogStatsResponse{Total: 1, Critical: 1}, other)
}

// Sign-in and token refresh come before the request has a user, so the journal
// must take the user from what they answered.
func TestSessionEventsNameTheirUser(t *testing.T) {
	f := newWebhookFixture(t, 2)
	events := postgres.NewEventLogRepo()
	config := auth.DefaultServiceConfig()
	f.cfg.AuthSvc = auth.NewService(auth_repo.NewUserRepo(), auth_repo.NewRoleRepo(), auth_repo.NewPermissionRepo(), auth_repo.NewTokenRepo(),
		auth_repo.NewMFARepo(), auth_repo.NewSessionRepo(), auth.NewAuthStateCache(time.Minute, 10), nil,
		authjwt.NewJWTService(authjwt.DefaultJWTConfig("session events integration test")), events, postgres.NewNotificationRepo(), config)
	router := NewRouter(f.cfg)

	password := id.New().String()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	user := id.New()
	_, err = f.dbs[0].Pool.Exec(t.Context(), `INSERT INTO auth_users (id, email, password_hash, first_name, last_name, is_active, email_verified) VALUES ($1, 'anna@example.test', $2, 'Анна', '', true, true)`, user, string(hash))
	require.NoError(t, err)

	post := func(path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(middleware.TenantHeader, f.dbs[0].ID.String())
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	login := post("/login", `{"email":"anna@example.test","password":"`+password+`"}`, nil)
	require.Equal(t, http.StatusOK, login.Code, login.Body.String())
	refreshed := post("/refresh", "", login.Result().Cookies())
	require.Equal(t, http.StatusOK, refreshed.Code, refreshed.Body.String())

	for _, eventType := range []eventlog.EventType{eventlog.EventSessionLogin, eventlog.EventSessionRefresh} {
		var got string
		require.NoError(t, f.dbs[0].Pool.QueryRow(t.Context(), `SELECT coalesce(user_id, '') FROM sys_event_log WHERE event_type = $1`, eventType).Scan(&got))
		require.Equal(t, user.String(), got, eventType)
	}
}
