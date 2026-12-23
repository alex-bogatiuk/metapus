//go:build integration

package v1

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

type webhookTenantRegistry struct {
	tenant.Registry
	entries  map[string]*tenant.Tenant
	failures map[string]error
	lookups  int
}

func (r *webhookTenantRegistry) GetByID(_ context.Context, key string) (*tenant.Tenant, error) {
	r.lookups++
	if err := r.failures[key]; err != nil {
		return nil, err
	}
	if value := r.entries[key]; value != nil {
		return value, nil
	}
	return nil, tenant.ErrTenantNotFound
}

type webhookAdmin struct {
	user, session id.ID
	calls         int
}

func (a *webhookAdmin) ValidateToken(ctx context.Context, token string) (*appctx.UserContext, error) {
	a.calls++
	if token != "admin-session" {
		return nil, apperror.NewUnauthorized("invalid session")
	}
	return &appctx.UserContext{UserID: a.user.String(), SessionID: a.session.String(), TenantID: tenant.GetTenantID(ctx), IsAdmin: true}, nil
}

type webhookStepUp struct {
	auth.MFARepository
	fresh bool
}

func (m *webhookStepUp) HasFreshStepUp(_ context.Context, _, _ id.ID, _, action string, _ time.Time) (bool, error) {
	return m.fresh && action == "system.automation_rules.write", nil
}

type webhookFixture struct {
	dbs      [2]*testsupport.SecurityTenant
	registry *webhookTenantRegistry
	manager  *tenantdb.Manager
	admin    *webhookAdmin
	stepUp   *webhookStepUp
	cfg      RouterConfig
}

func newWebhookFixture(t *testing.T, maxPools int) *webhookFixture {
	t.Helper()
	dbs := testsupport.NewSecurityTenants(t)
	expected := tenant.Schema{Configuration: "store", Version: 3}
	registry := &webhookTenantRegistry{entries: map[string]*tenant.Tenant{}, failures: map[string]error{}}
	for _, db := range dbs {
		cfg := db.Pool.Config().ConnConfig
		registry.entries[db.ID.String()] = &tenant.Tenant{ID: db.ID.String(), Configuration: expected.Configuration, SchemaVersion: expected.Version, DBName: cfg.Database, DBHost: cfg.Host, DBPort: int(cfg.Port), Status: tenant.StatusActive}
	}
	cfg := tenantdb.DefaultManagerConfig()
	cfg.DBUser = dbs[0].Pool.Config().ConnConfig.User
	cfg.DBPassword = dbs[0].Pool.Config().ConnConfig.Password
	cfg.MaxTotalPools = maxPools
	cfg.HealthCheckPeriod, cfg.PoolIdleTimeout, cfg.StatusCheckPeriod = 0, 0, 0
	manager := tenantdb.NewManager(cfg, registry, expected, logger.Default())
	t.Cleanup(manager.Close)
	admin := &webhookAdmin{user: id.New(), session: id.New()}
	stepUp := &webhookStepUp{fresh: true}
	return &webhookFixture{dbs: dbs, registry: registry, manager: manager, admin: admin, stepUp: stepUp,
		cfg: RouterConfig{ExpectedSchema: expected, Registry: NewFactoryRegistry(), Logger: logger.Default(), TenantManager: manager, JWTValidator: admin,
			MFARepo: stepUp, AdminMFAMode: auth.MFAModeOff, AdminSecurityMode: auth.AdminSecurityOff,
			Numerator: numerator.Noop(), PostingEngine: posting.NewEngine(nil), ProfileProvider: security_profile.NewCachedProfileProvider(nil, time.Minute, 10)},
	}
}

func seedWebhookRule(t *testing.T, db *testsupport.SecurityTenant, key id.ID, trigger automations.TriggerType, active, deleted bool, token string) {
	t.Helper()
	var hash []byte
	var issued *time.Time
	if token != "" {
		value := sha256.Sum256([]byte(token))
		hash = value[:]
		now := time.Now()
		issued = &now
	}
	_, err := db.Pool.Exec(t.Context(), `INSERT INTO sys_automation_rules (id, name, trigger_type, event_type, is_active, deletion_mark, webhook_token_hash, webhook_token_issued_at) VALUES ($1,'Test rule',$2,'posted',$3,$4,$5,$6)`, key, trigger, active, deleted, hash, issued)
	require.NoError(t, err)
}

func webhookRequest(router http.Handler, tenantID, ruleID, authHeader, body, ip string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/hooks/automations/"+tenantID+"/"+ruleID, strings.NewReader(body))
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	// Supply common trace IDs to make all headers comparable.
	req.Header.Set(middleware.HeaderRequestID, "webhook-test")
	req.Header.Set(middleware.HeaderTraceID, "10000000-0000-4000-8000-000000000001")
	if ip != "" {
		req.RemoteAddr = ip + ":1234"
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func requireOutboxCount(t *testing.T, db *testsupport.SecurityTenant, count int) {
	t.Helper()
	var got int
	require.NoError(t, db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM sys_outbox WHERE aggregate_type='automation_webhook'`).Scan(&got))
	require.Equal(t, count, got)
}

func TestTenantSchemaOnProtectedRoutesAndIncomingWebhooks(t *testing.T) {
	f := newWebhookFixture(t, 0)
	router := NewRouter(f.cfg)
	db := f.dbs[0]
	key := id.New()
	token, _ := automations.GenerateWebhookToken()
	seedWebhookRule(t, db, key, automations.TriggerWebhook, true, false, token)
	entry := f.registry.entries[db.ID.String()]
	original := *entry
	protected := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/system/automation-rules/"+key.String()+"/webhook-token", nil)
		req.Header.Set(middleware.TenantHeader, entry.ID)
		req.Header.Set("Authorization", "Bearer admin-session")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	hook := func() *httptest.ResponseRecorder {
		return webhookRequest(router, entry.ID, key.String(), "Bearer "+token, "{}", "")
	}
	for _, test := range []struct {
		name         string
		change       func(*tenant.Tenant)
		api, webhook int
	}{
		{"foreign", func(e *tenant.Tenant) { e.Configuration = "other" }, 404, 401},
		{"addon", func(e *tenant.Tenant) { e.AddOn = "garage" }, 404, 401},
		{"older", func(e *tenant.Tenant) { e.SchemaVersion-- }, 503, 503},
		{"newer", func(e *tenant.Tenant) { e.SchemaVersion++ }, 503, 503},
	} {
		t.Run(test.name, func(t *testing.T) {
			*entry = original
			test.change(entry)
			w := protected()
			require.Equal(t, test.api, w.Code, w.Body.String())
			require.Zero(t, f.admin.calls, "rejected before session validation")
			w = hook()
			require.Equal(t, test.webhook, w.Code, w.Body.String())
			require.Zero(t, f.manager.Stats().TotalPools)
			requireOutboxCount(t, db, 0)
		})
	}
	*entry = original
	require.Equal(t, http.StatusAccepted, hook().Code)
	requireOutboxCount(t, db, 1)
	require.Equal(t, http.StatusOK, protected().Code)
}

func TestIncomingWebhook(t *testing.T) {
	f := newWebhookFixture(t, 0)
	a, b := f.dbs[0], f.dbs[1]
	key, disabled, absentToken, wrongTrigger, deleted := id.New(), id.New(), id.New(), id.New(), id.New()
	token, _ := automations.GenerateWebhookToken()
	otherToken, _ := automations.GenerateWebhookToken()
	seedWebhookRule(t, a, key, automations.TriggerWebhook, true, false, token)
	seedWebhookRule(t, b, key, automations.TriggerWebhook, true, false, otherToken)
	seedWebhookRule(t, a, disabled, automations.TriggerWebhook, false, false, token)
	seedWebhookRule(t, a, absentToken, automations.TriggerWebhook, true, false, "")
	seedWebhookRule(t, a, wrongTrigger, automations.TriggerEntityEvent, true, false, "")
	seedWebhookRule(t, a, deleted, automations.TriggerWebhook, true, true, "")
	router := NewRouter(f.cfg)
	send := func(tenantID, ruleID, header, body string) *httptest.ResponseRecorder {
		return webhookRequest(router, tenantID, ruleID, header, body, "")
	}
	t.Run("unauthorized", func(t *testing.T) {
		inactive, brokenMeta, brokenDB := id.New().String(), id.New().String(), id.New().String()
		f.registry.entries[inactive] = &tenant.Tenant{ID: inactive, Configuration: f.cfg.ExpectedSchema.Configuration, Status: tenant.StatusSuspended}
		f.registry.failures[brokenMeta] = errors.New("meta database down")
		invalidDB := *f.registry.entries[a.ID.String()]
		invalidDB.ID, invalidDB.DBName = brokenDB, "absent_"+id.Compact(id.New())
		f.registry.entries[brokenDB] = &invalidDB
		baseline := send("bad", key.String(), "Bearer "+token, `{}`)
		require.Equal(t, 401, baseline.Code)
		require.Equal(t, "Bearer", baseline.Header().Get("WWW-Authenticate"))
		for _, tt := range []struct {
			name, tenant, rule, header string
			noLookup                   bool
		}{
			{"bad tenant uuid", "bad", key.String(), "Bearer " + token, true},
			{"bad rule uuid", a.ID.String(), "bad", "Bearer " + token, true},
			{"no authorization", a.ID.String(), key.String(), "", true},
			{"wrong scheme", a.ID.String(), key.String(), "Basic " + token, true},
			{"empty bearer", a.ID.String(), absentToken.String(), "Bearer ", true},
			{"unknown tenant", id.New().String(), key.String(), "Bearer " + token, false},
			{"inactive tenant", inactive, key.String(), "Bearer " + token, false},
			{"unknown rule", a.ID.String(), id.New().String(), "Bearer " + token, false},
			{"deleted rule", a.ID.String(), deleted.String(), "Bearer " + token, false},
			{"other trigger", a.ID.String(), wrongTrigger.String(), "Bearer " + token, false},
			{"no token issued", a.ID.String(), absentToken.String(), "Bearer " + token, false},
			{"wrong token", a.ID.String(), key.String(), "Bearer wrong", false},
			{"wrong token disabled", a.ID.String(), disabled.String(), "Bearer wrong", false},
			{"other tenant same rule", b.ID.String(), key.String(), "Bearer " + token, false},
		} {
			t.Run(tt.name, func(t *testing.T) {
				before := f.registry.lookups
				w := send(tt.tenant, tt.rule, tt.header, `{}`)
				require.Equal(t, baseline.Code, w.Code)
				require.Equal(t, baseline.Body.String(), w.Body.String())
				headers, expected := w.Header().Clone(), baseline.Header().Clone()
				headers.Del(middleware.HeaderRequestID)
				expected.Del(middleware.HeaderRequestID)
				require.Equal(t, expected, headers)
				if tt.noLookup {
					require.Equal(t, before, f.registry.lookups)
				}
			})
		}
		require.Equal(t, 500, send(brokenMeta, key.String(), "Bearer "+token, `{}`).Code)
		require.Equal(t, 500, send(brokenDB, key.String(), "Bearer "+token, `{}`).Code)
		// Use a separate one-slot tenant manager to prove capacity is retryable.
		cfg := tenantdb.DefaultManagerConfig()
		cfg.DBUser = a.Pool.Config().ConnConfig.User
		cfg.DBPassword = a.Pool.Config().ConnConfig.Password
		cfg.MaxTotalPools = 1
		cfg.StatusCheckPeriod = 0
		manager := tenantdb.NewManager(cfg, f.registry, f.cfg.ExpectedSchema, logger.Default())
		defer manager.Close()
		_, release, err := manager.Acquire(t.Context(), a.ID.String())
		require.NoError(t, err)
		release()
		limited := f.cfg
		limited.Registry = NewFactoryRegistry()
		limited.PostingEngine = posting.NewEngine(nil)
		limited.TenantManager = manager
		limitedRouter := NewRouter(limited)
		before := f.registry.lookups
		existing := webhookRequest(limitedRouter, b.ID.String(), key.String(), "Bearer "+token, `{}`, "")
		unknown := webhookRequest(limitedRouter, id.New().String(), key.String(), "Bearer "+token, `{}`, "")
		require.Equal(t, 503, existing.Code)
		require.Equal(t, existing.Code, unknown.Code)
		require.Equal(t, existing.Body.String(), unknown.Body.String())
		require.Equal(t, existing.Header(), unknown.Header())
		require.Equal(t, before, f.registry.lookups)
		requireOutboxCount(t, a, 0)
		requireOutboxCount(t, b, 0)
		require.Zero(t, f.admin.calls)
	})
	t.Run("rejects", func(t *testing.T) {
		require.Equal(t, 409, send(a.ID.String(), disabled.String(), "Bearer "+token, `{}`).Code)
		for _, body := range []string{`[]`, `null`, ``, `{} {}`, `{"a":"\u0000"}`, `{"a":1e400000}`, `{"a":"\ud800"}`, `{"a":1,"a":2}`, "{\"a\":\"\xff\"}", strings.Repeat(`{"a":`, 10001) + `{}` + strings.Repeat(`}`, 10001)} {
			w := send(a.ID.String(), key.String(), "Bearer "+token, body)
			require.Equal(t, 400, w.Code, "body prefix %q: %s", body[:min(40, len(body))], w.Body.String())
		}
		require.Equal(t, 413, send(a.ID.String(), key.String(), "Bearer "+token, strings.Repeat(" ", 256*1024-1)+`{}`).Code)
		requireOutboxCount(t, a, 0)
		_, err := a.Pool.Exec(t.Context(), `UPDATE sys_automation_rules SET is_active=true WHERE id=$1`, disabled)
		require.NoError(t, err)
		require.Equal(t, 202, send(a.ID.String(), disabled.String(), "Bearer "+token, `{}`).Code)
		requireOutboxCount(t, a, 1)
	})
	t.Run("accepts", func(t *testing.T) {
		body := `{"status":"firing","numbers":[9223372036854775807,0.5],"nested":{"ok":true}}`
		w := send(a.ID.String(), key.String(), "bEaReR "+token, strings.Repeat(" ", 256*1024-len(body))+body)
		require.Equal(t, 202, w.Code, w.Body.String())
		require.Empty(t, w.Body.String())
		var aggregate, event string
		var aggregateID id.ID
		var payload []byte
		var count int
		require.NoError(t, a.Pool.QueryRow(t.Context(), `SELECT aggregate_type, aggregate_id, event_type, payload, count(*) OVER () FROM sys_outbox WHERE aggregate_id=$1`, key).Scan(&aggregate, &aggregateID, &event, &payload, &count))
		require.Equal(t, 1, count)
		require.Equal(t, "automation_webhook", aggregate)
		require.Equal(t, key, aggregateID)
		require.Equal(t, "incoming_webhook", event)
		var want, got map[string]any
		require.NoError(t, json.UnmarshalPreserveNumbers([]byte(fmt.Sprintf(`{"action":"incoming_webhook","entityType":"automation_webhook","entityId":"%s","doc":%s}`, key, body)), &want))
		require.NoError(t, json.UnmarshalPreserveNumbers(payload, &got))
		require.Equal(t, want, got)
		require.Zero(t, f.admin.calls)
		requireOutboxCount(t, b, 0)
	})
	t.Run("accepts_with_cached_pool", func(t *testing.T) {
		// Open the pool before simulating a registry outage.
		_, release, err := f.manager.Acquire(t.Context(), a.ID.String())
		require.NoError(t, err)
		release()
		cachedRule := id.New()
		seedWebhookRule(t, a, cachedRule, automations.TriggerWebhook, true, false, token)
		f.registry.failures[a.ID.String()] = errors.New("meta database down with cached pool")
		defer delete(f.registry.failures, a.ID.String())
		before := f.registry.lookups
		// Intake accepts a body larger than the independent template output limit.
		body := `{"message":"` + strings.Repeat("x", 64*1024) + `"}`
		w := send(a.ID.String(), cachedRule.String(), "Bearer "+token, body)
		require.Equal(t, 202, w.Code, w.Body.String())
		require.Empty(t, w.Body.String())
		require.Equal(t, before, f.registry.lookups)
		var count int
		require.NoError(t, a.Pool.QueryRow(t.Context(), `SELECT count(*) FROM sys_outbox WHERE aggregate_type='automation_webhook' AND aggregate_id=$1`, cachedRule).Scan(&count))
		require.Equal(t, 1, count)
	})
}

func TestIncomingWebhookRateLimit(t *testing.T) {
	f := newWebhookFixture(t, 0)
	a := f.dbs[0]
	key, different := id.New(), id.New()
	token, _ := automations.GenerateWebhookToken()
	seedWebhookRule(t, a, key, automations.TriggerWebhook, true, false, token)
	seedWebhookRule(t, a, different, automations.TriggerWebhook, true, false, token)
	now := time.Now()
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	require.NoError(t, router.SetTrustedProxies(nil))
	registerIncomingWebhook(router.Group("/api/v1"), f.manager, automation.NewWebhookService(postgres.NewAutomationRuleRepo(), postgres.NewWebhookOutboxPublisher(), postgres.NewEventLogRepo()), func() time.Time { return now })
	// Exhaust one IP before any tenant exists in the pool cache.
	for range 100 {
		require.Equal(t, 401, webhookRequest(router, a.ID.String(), key.String(), "", `{}`, "192.0.2.1").Code)
	}
	before := f.registry.lookups
	w := webhookRequest(router, a.ID.String(), key.String(), "Bearer "+token, `{}`, "192.0.2.1")
	require.Equal(t, 429, w.Code)
	require.Equal(t, "1", w.Header().Get("Retry-After"))
	require.Equal(t, before, f.registry.lookups)
	// Invalid credentials from another IP must not spend any rule tokens.
	for range 100 {
		require.Equal(t, 401, webhookRequest(router, a.ID.String(), key.String(), "Bearer wrong", `{}`, "192.0.2.2").Code)
	}
	for range 100 {
		require.Equal(t, 202, webhookRequest(router, a.ID.String(), key.String(), "Bearer "+token, `{}`, "192.0.2.3").Code)
	}
	w = webhookRequest(router, a.ID.String(), key.String(), "Bearer "+token, `{}`, "192.0.2.4")
	require.Equal(t, 429, w.Code)
	require.Equal(t, "1", w.Header().Get("Retry-After"))
	require.Contains(t, w.Body.String(), `"retryAfterSeconds":1`)
	require.Equal(t, 202, webhookRequest(router, a.ID.String(), different.String(), "Bearer "+token, `{}`, "192.0.2.4").Code)
	now = now.Add(100 * time.Millisecond)
	require.Equal(t, 202, webhookRequest(router, a.ID.String(), key.String(), "Bearer "+token, `{}`, "192.0.2.1").Code)
	requireOutboxCount(t, a, 102)
}

func TestWebhookToken(t *testing.T) {
	f := newWebhookFixture(t, 0)
	a := f.dbs[0]
	key, other, deleted := id.New(), id.New(), id.New()
	seedWebhookRule(t, a, key, automations.TriggerWebhook, true, false, "")
	seedWebhookRule(t, a, other, automations.TriggerEntityEvent, true, false, "")
	seedWebhookRule(t, a, deleted, automations.TriggerWebhook, true, true, "")
	router := NewRouter(f.cfg)
	request := func(method string, ruleID id.ID, suffix, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/system/automation-rules/"+ruleID.String()+suffix, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin-session")
		req.Header.Set("X-Tenant-ID", a.ID.String())
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s: %s", method, suffix, w.Body.String())
		return w
	}
	issue := func() automations.WebhookToken {
		t.Helper()
		w := request(http.MethodPost, key, "/webhook-token", "", 200)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		var result automations.WebhookToken
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.Regexp(t, `^mwh_[A-Za-z0-9_-]{43}$`, result.Token)
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(result.Token, "mwh_"))
		require.NoError(t, err)
		require.Len(t, raw, 32)
		return result
	}
	credential := func() ([]byte, *time.Time, int) {
		t.Helper()
		var hash []byte
		var issued *time.Time
		var version int
		require.NoError(t, a.Pool.QueryRow(t.Context(), `SELECT webhook_token_hash, webhook_token_issued_at, version FROM sys_automation_rules WHERE id=$1`, key).Scan(&hash, &issued, &version))
		return hash, issued, version
	}
	assertToken := func(token automations.WebhookToken, version int) {
		t.Helper()
		hash, issuedAt, gotVersion := credential()
		expected := sha256.Sum256([]byte(token.Token))
		require.Equal(t, expected[:], hash)
		require.True(t, token.IssuedAt.Equal(*issuedAt))
		require.Equal(t, version, gotVersion)
		get := request(http.MethodGet, key, "", "", 200)
		require.NotContains(t, get.Body.String(), token.Token)
		require.NotContains(t, get.Body.String(), "webhook_token_hash")
		require.NotContains(t, get.Body.String(), "webhookTokenHash")
		require.NotContains(t, get.Body.String(), base64.StdEncoding.EncodeToString(hash))
		var stored string
		require.NoError(t, a.Pool.QueryRow(t.Context(), `SELECT to_jsonb(r)::text FROM sys_automation_rules r WHERE id=$1`, key).Scan(&stored))
		require.NotContains(t, stored, token.Token)
		var response map[string]any
		require.NoError(t, json.Unmarshal(get.Body.Bytes(), &response))
		require.NotContains(t, response, "token")
		require.NotContains(t, response, "hash")
		var rule automations.Rule
		require.NoError(t, json.Unmarshal(get.Body.Bytes(), &rule))
		require.True(t, token.IssuedAt.Equal(*rule.WebhookTokenIssuedAt))
	}
	f.stepUp.fresh = false
	denied := request(http.MethodPost, key, "/webhook-token", "", 403)
	require.Contains(t, denied.Body.String(), "STEP_UP_REQUIRED")
	hash, issuedAt, version := credential()
	require.Nil(t, hash)
	require.Nil(t, issuedAt)
	require.Equal(t, 1, version)
	f.stepUp.fresh = true
	bad := request(http.MethodPost, other, "/webhook-token", "", 400)
	require.Contains(t, bad.Body.String(), `"field":"triggerType"`)
	request(http.MethodPost, id.New(), "/webhook-token", "", 404)
	request(http.MethodPost, deleted, "/webhook-token", "", 404)
	first := issue()
	assertToken(first, version)
	var count int
	var events string
	require.NoError(t, a.Pool.QueryRow(t.Context(), `SELECT count(*), jsonb_agg(to_jsonb(e))::text FROM sys_event_log e WHERE event_type='automation.webhook_token.issued' AND category='security' AND entity_id=$1`, key).Scan(&count, &events))
	require.Equal(t, 1, count)
	require.NotContains(t, events, first.Token)
	// A failed audit write rolls back the credential UPDATE.
	_, err := a.Pool.Exec(t.Context(), `ALTER TABLE sys_event_log ADD CONSTRAINT test_reject_token_audit CHECK (event_type <> 'automation.webhook_token.issued') NOT VALID`)
	require.NoError(t, err)
	request(http.MethodPost, key, "/webhook-token", "", 500)
	assertToken(first, version)
	require.NoError(t, a.Pool.QueryRow(t.Context(), `SELECT count(*) FROM sys_event_log WHERE event_type='automation.webhook_token.issued' AND entity_id=$1`, key).Scan(&count))
	require.Equal(t, 1, count)
	_, err = a.Pool.Exec(t.Context(), `ALTER TABLE sys_event_log DROP CONSTRAINT test_reject_token_audit`)
	require.NoError(t, err)
	second := issue()
	require.NotEqual(t, first.Token, second.Token)
	assertToken(second, version)
	send := func(token string) int {
		return webhookRequest(router, a.ID.String(), key.String(), "Bearer "+token, `{}`, "").Code
	}
	require.Equal(t, 401, send(first.Token))
	require.Equal(t, 202, send(second.Token))
	update := func(trigger automations.TriggerType, version int) {
		body, err := json.Marshal(automations.UpdateRuleRequest{RuleSettings: automations.RuleSettings{Name: "test", TriggerType: trigger, EventType: "posted", ReactionType: automations.ReactionNotify, IsActive: true}, Version: version})
		require.NoError(t, err)
		request(http.MethodPut, key, "", string(body), 200)
	}
	update(automations.TriggerEntityEvent, version)
	hash, issuedAt, version = credential()
	require.Nil(t, hash)
	require.Nil(t, issuedAt)
	update(automations.TriggerWebhook, version)
	require.Equal(t, 401, send(second.Token))
	third := issue()
	require.Equal(t, 202, send(third.Token))
	request(http.MethodDelete, key, "", "", 204)
	hash, issuedAt, _ = credential()
	require.Nil(t, hash)
	require.Nil(t, issuedAt)
	require.Equal(t, 401, send(third.Token))
}
