//go:build integration

package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type auditedNote struct {
	entity.Catalog
}

func (auditedNote) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "audited_note", Name: "AuditedNote", Route: "audited-notes", Table: "cat_audited_notes"}
}

type freshStepUp struct{ auth.MFARepository }

func (freshStepUp) HasFreshStepUp(context.Context, id.ID, id.ID, string, string, time.Time) (bool, error) {
	return true, nil
}

// clearedProfiles counts how often the profile cache is cleared.
type clearedProfiles struct {
	noProfiles
	count atomic.Int32
}

func (c *clearedProfiles) Invalidate(id.ID) { c.count.Add(1) }
func (c *clearedProfiles) InvalidateAll()   { c.count.Add(1) }

type profileAudit struct {
	*testing.T
	db      *testsupport.SecurityTenant
	router  http.Handler
	cleared *clearedProfiles
}

func newProfileAudit(t *testing.T) *profileAudit {
	f := newWebhookFixture(t, 0)
	f.cfg.Registry.RegisterCatalog(Catalog[auditedNote](metadata.Presentation{Singular: "Заметка", Plural: "Заметки"}))
	f.cfg.JWTValidator = maintenanceUsers{
		"admin":  {Permissions: []string{auth.PermissionSystemAdmin}},
		"reader": {Permissions: []string{auth.PermissionEventLogRead}},
	}
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	cleared := &clearedProfiles{}
	f.cfg.MFARepo, f.cfg.ProfileProvider, f.cfg.PolicyEngine = freshStepUp{}, cleared, engine
	return &profileAudit{T: t, db: f.dbs[0], router: NewRouter(f.cfg), cleared: cleared}
}

func (f *profileAudit) send(token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(middleware.TenantHeader, f.db.ID.String())
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

// do runs an administrator's command and returns the ID in the answer, if any.
func (f *profileAudit) do(status int, method, path, body string) string {
	f.Helper()
	w := f.send("admin", method, path, body)
	require.Equal(f, status, w.Code, "%s %s: %s", method, path, w.Body)
	var answer struct {
		ID string `json:"id"`
	}
	require.NoError(f, json.Unmarshal(w.Body.Bytes(), &answer))
	return answer.ID
}

func (f *profileAudit) user(email string) string {
	f.Helper()
	user := id.New()
	_, err := f.db.Pool.Exec(f.Context(), `INSERT INTO auth_users (id, email, password_hash) VALUES ($1, $2, 'x')`, user, email)
	require.NoError(f, err)
	return user.String()
}

// history returns the records of a profile, oldest first.
func (f *profileAudit) history(profile string) []dto.AuditEntryResponse {
	f.Helper()
	w := f.send("admin", http.MethodGet, "/security/profiles/"+profile+"/audit", "")
	require.Equal(f, http.StatusOK, w.Code, w.Body.String())
	var list dto.SecurityAuditListResponse
	require.NoError(f, json.Unmarshal(w.Body.Bytes(), &list))
	for i, j := 0, len(list.Items)-1; i < j; i, j = i+1, j-1 {
		list.Items[i], list.Items[j] = list.Items[j], list.Items[i]
	}
	return list.Items
}

func (f *profileAudit) actions(profile string) []string {
	f.Helper()
	var actions []string
	for _, entry := range f.history(profile) {
		actions = append(actions, entry.Action)
	}
	return actions
}

func (f *profileAudit) scalar(query string, args ...any) (value string) {
	f.Helper()
	require.NoError(f, f.db.Pool.QueryRow(f.Context(), query, args...).Scan(&value))
	return value
}

func change(from, to any) map[string]any { return map[string]any{"old": from, "new": to} }

const noteRule = `{"name":"Без удаления","entityName":"audited_note","actions":["delete"],"effect":"deny","expression":"doc.code == 'SECRET-EXPR'","enabled":true}`

// Every change of a profile, its rules and its users leaves one record with
// the values, a command that changes nothing leaves none, and the general
// journal shows the action and the field names only.
func TestSecurityProfileHistory(t *testing.T) {
	f := newProfileAudit(t)
	org, otherOrg := id.New().String(), id.New().String()
	store := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"STORE","name":"Склад","dimensions":{"organization":["`+org+`"]}}`)
	office := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"OFFICE","name":"Офис"}`)
	clerk := f.user("secret-clerk@example.test")
	path := "/security/profiles/" + store

	update := `{"name":"Склад","description":"секретное описание","dimensions":{"organization":["` + otherOrg + `"]},"entityDimensions":{},"fieldPolicies":[]}`
	f.do(http.StatusOK, http.MethodPut, path, update)
	f.do(http.StatusOK, http.MethodPut, path, update)

	rule := f.do(http.StatusCreated, http.MethodPost, path+"/rules", noteRule)
	f.do(http.StatusOK, http.MethodPut, path+"/rules/"+rule, `{"name":"Запрет удаления","enabled":false}`)
	f.do(http.StatusOK, http.MethodPut, path+"/rules/"+rule, `{"name":"Запрет удаления","enabled":false}`)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		f.do(http.StatusNotFound, method, "/security/profiles/"+office+"/rules/"+rule, `{"enabled":true}`)
	}
	f.do(http.StatusOK, http.MethodDelete, path+"/rules/"+rule, "")

	assign := `{"userId":"` + clerk + `"}`
	f.do(http.StatusOK, http.MethodPost, path+"/users", assign)
	f.do(http.StatusOK, http.MethodPost, path+"/users", assign)
	f.do(http.StatusOK, http.MethodPost, "/security/profiles/"+office+"/users", assign)
	f.do(http.StatusOK, http.MethodDelete, path+"/users/"+clerk, "")
	f.do(http.StatusNotFound, http.MethodPost, path+"/users", `{"userId":"`+id.New().String()+`"}`)

	entries := f.history(store)
	require.Equal(t, []string{"create", "update", "add_rule", "update_rule", "delete_rule", "assign_user", "remove_user"}, f.actions(store))
	require.Equal(t, map[string]any{"code": "STORE", "name": "Склад", "dimensions": map[string]any{"organization": []any{org}}}, entries[0].Changes)
	require.Equal(t, map[string]any{
		"description": change(nil, "секретное описание"),
		"dimensions":  change(map[string]any{"organization": []any{org}}, map[string]any{"organization": []any{otherOrg}}),
	}, entries[1].Changes)
	require.Equal(t, "doc.code == 'SECRET-EXPR'", entries[2].Changes["expression"])
	require.Equal(t, map[string]any{"ruleId": rule, "ruleName": "Без удаления", "name": change("Без удаления", "Запрет удаления"), "enabled": change(true, false)}, entries[3].Changes)
	require.Equal(t, "Запрет удаления", entries[4].Changes["ruleName"])
	require.Equal(t, map[string]any{"userId": clerk, "userEmail": "secret-clerk@example.test"}, entries[5].Changes)
	require.Equal(t, map[string]any{"userId": clerk, "userEmail": "secret-clerk@example.test", "newProfile": "Офис"}, entries[6].Changes)
	require.NotEmpty(t, entries[0].UserID, "a record names its author")

	officeEntries := f.history(office)
	require.Equal(t, []string{"create", "assign_user"}, f.actions(office))
	require.Equal(t, "Склад", officeEntries[1].Changes["previousProfile"])

	f.do(http.StatusOK, http.MethodDelete, "/security/profiles/"+office, "")
	officeEntries = f.history(office)
	require.Equal(t, []string{"create", "assign_user", "delete"}, f.actions(office), "a deleted profile keeps its history")
	require.Equal(t, []any{"secret-clerk@example.test"}, officeEntries[2].Changes["userEmails"])

	system := f.scalar(`SELECT id::text FROM auth_security_profiles WHERE is_system LIMIT 1`)
	require.NotEqual(t, http.StatusOK, f.send("admin", http.MethodDelete, "/security/profiles/"+system, "").Code)
	require.Empty(t, f.history(system))

	t.Run("the general journal has no values", func(t *testing.T) {
		require.Equal(t, http.StatusForbidden, f.send("reader", http.MethodGet, path+"/audit", "").Code)
		w := f.send("reader", http.MethodGet, "/system/event-log?eventType=security.profile_changed&entityId="+store, "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var list struct {
			Items []dto.EventLogResponse `json:"items"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
		require.Len(t, list.Items, 7)
		pages := w.Body.String()
		for _, item := range list.Items {
			require.NotEmpty(t, item.TraceID)
			for _, page := range []string{item.ID, "trace/" + item.TraceID} {
				w := f.send("reader", http.MethodGet, "/system/event-log/"+page, "")
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), item.ID)
				pages += w.Body.String()
			}
			if item.Details["action"] == "update" {
				require.Equal(t, map[string]any{"action": "update", "fields": []any{"description", "dimensions"}}, item.Details)
				require.Equal(t, "STORE", item.EntityNumber)
			}
		}
		for _, value := range []string{org, otherOrg, "секретное описание", "SECRET-EXPR", "secret-clerk", clerk, "Запрет удаления"} {
			require.NotContains(t, pages, value)
		}
	})

	t.Run("records cannot be changed", func(t *testing.T) {
		for _, statement := range []string{`UPDATE sys_event_log SET message = ''`, `DELETE FROM sys_event_log`, `DELETE FROM sys_event_log_default`} {
			_, err := f.db.Pool.Exec(t.Context(), statement)
			require.ErrorContains(t, err, "event log entries cannot be changed or deleted", statement)
		}
	})
}

// What the profile form sends after the last restriction and the description
// are removed takes them off the profile.
func TestSecurityProfileCanBeEmptied(t *testing.T) {
	f := newProfileAudit(t)
	profile := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"STORE","name":"Склад","description":"Только свой склад",
		"dimensions":{"organization":["`+id.New().String()+`"]},"entityDimensions":{"audited_note":{"organization":["`+id.New().String()+`"]}},
		"fieldPolicies":[{"entityName":"audited_note","action":"read","allowedFields":["*","-name"]}]}`)
	f.do(http.StatusOK, http.MethodPut, "/security/profiles/"+profile, `{"code":"STORE","name":"Склад","description":"","dimensions":{},"entityDimensions":{},"fieldPolicies":[]}`)

	w := f.send("admin", http.MethodGet, "/security/profiles/"+profile, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var stored dto.SecurityProfileResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &stored))
	require.Empty(t, stored.Description)
	require.Empty(t, stored.Dimensions)
	require.Empty(t, stored.EntityDimensions)
	require.Empty(t, stored.FieldPolicies)
}

// A copy restricts its users exactly as the source does, or is not made.
func TestSecurityProfileCopy(t *testing.T) {
	f := newProfileAudit(t)
	org, noteOrg := id.New().String(), id.New().String()
	source := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"STORE","name":"Склад","description":"Только свой склад",
		"dimensions":{"organization":["`+org+`"]},"entityDimensions":{"audited_note":{"organization":["`+noteOrg+`"]}},
		"fieldPolicies":[{"entityName":"audited_note","action":"read","allowedFields":["*","-name"]}]}`)
	path := "/security/profiles/" + source
	// Of rules with one priority the first created wins, so their order is copied too.
	for _, name := range []string{"Без удаления", "Выключенное", "Третье"} {
		f.do(http.StatusCreated, http.MethodPost, path+"/rules", strings.Replace(noteRule, "Без удаления", name, 1))
	}
	_, err := f.db.Pool.Exec(t.Context(), `UPDATE auth_security_policy_rules SET enabled = FALSE WHERE name = 'Выключенное'`)
	require.NoError(t, err)
	f.do(http.StatusOK, http.MethodPost, path+"/users", `{"userId":"`+f.user("clerk@example.test")+`"}`)

	get := func(profile string) (p dto.SecurityProfileResponse) {
		w := f.send("admin", http.MethodGet, "/security/profiles/"+profile, "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &p))
		return p
	}
	restrictions := func(p dto.SecurityProfileResponse) dto.SecurityProfileResponse {
		for i := range p.PolicyRules {
			p.PolicyRules[i].ID, p.PolicyRules[i].ProfileID = "", ""
			p.PolicyRules[i].CreatedAt, p.PolicyRules[i].UpdatedAt = time.Time{}, time.Time{}
		}
		return dto.SecurityProfileResponse{Description: p.Description, Dimensions: p.Dimensions, EntityDimensions: p.EntityDimensions, FieldPolicies: p.FieldPolicies, PolicyRules: p.PolicyRules}
	}

	copied := get(f.do(http.StatusCreated, http.MethodPost, path+"/copy", `{"code":"STORE_copy","name":"Склад (копия)"}`))
	require.Equal(t, "STORE_copy", copied.Code)
	require.Equal(t, "Склад (копия)", copied.Name)
	require.Zero(t, copied.UserCount, "users stay with the source")
	require.Len(t, copied.PolicyRules, 3)
	require.NotEmpty(t, copied.EntityDimensions)
	require.NotEmpty(t, copied.FieldPolicies)
	require.Equal(t, []string{"create", "add_rule", "add_rule", "add_rule"}, f.actions(copied.ID))
	require.Equal(t, restrictions(get(source)), restrictions(copied))
	require.Equal(t, 1, get(source).UserCount)

	f.do(http.StatusNotFound, http.MethodPost, "/security/profiles/"+id.New().String()+"/copy", `{"code":"X","name":"X"}`)

	// A rule that cannot be saved leaves no weaker profile behind.
	_, err = f.db.Pool.Exec(t.Context(), `ALTER TABLE auth_security_policy_rules ADD CONSTRAINT one_third CHECK (name <> 'Третье') NOT VALID`)
	require.NoError(t, err)
	require.Equal(t, http.StatusInternalServerError, f.send("admin", http.MethodPost, path+"/copy", `{"code":"STORE_half","name":"Половина"}`).Code)
	require.Equal(t, "0", f.scalar(`SELECT count(*)::text FROM auth_security_profiles WHERE code = 'STORE_half'`))
}

// A change whose record cannot be written does not happen, and caches are
// cleared only by a change that does.
func TestSecurityProfileChangeNeedsItsRecord(t *testing.T) {
	f := newProfileAudit(t)
	store := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"STORE","name":"Склад"}`)
	office := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"OFFICE","name":"Офис"}`)
	path := "/security/profiles/" + store
	rule := f.do(http.StatusCreated, http.MethodPost, path+"/rules", noteRule)
	clerk := f.user("clerk@example.test")
	f.do(http.StatusOK, http.MethodPost, path+"/users", `{"userId":"`+clerk+`"}`)
	require.EqualValues(t, 4, f.cleared.count.Load())

	const state = `SELECT jsonb_build_object(
		'profiles', (SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM auth_security_profiles p),
		'rules', (SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM auth_security_policy_rules r),
		'dimensions', (SELECT jsonb_agg(to_jsonb(d) ORDER BY id) FROM auth_security_profile_dimensions d),
		'users', (SELECT jsonb_agg(to_jsonb(u) ORDER BY user_id, profile_id) FROM auth_user_security_profiles u))::text`
	before := f.scalar(state)
	_, err := f.db.Pool.Exec(t.Context(), `ALTER TABLE sys_event_log ADD CONSTRAINT test_reject_profile_record CHECK (event_type <> 'security.profile_changed') NOT VALID`)
	require.NoError(t, err)
	commands := []struct{ method, path, body string }{
		{http.MethodPost, "/security/profiles", `{"code":"NEW","name":"Новый"}`},
		{http.MethodPut, path, `{"name":"Другой","dimensions":{"organization":["x"]}}`},
		{http.MethodPost, path + "/rules", noteRule},
		{http.MethodPut, path + "/rules/" + rule, `{"enabled":false}`},
		{http.MethodDelete, path + "/rules/" + rule, ""},
		{http.MethodPost, "/security/profiles/" + office + "/users", `{"userId":"` + clerk + `"}`},
		{http.MethodDelete, path + "/users/" + clerk, ""},
		{http.MethodDelete, path, ""},
	}
	for _, command := range commands {
		w := f.send("admin", command.method, command.path, command.body)
		require.Equal(t, http.StatusInternalServerError, w.Code, "%s %s: %s", command.method, command.path, w.Body)
		require.JSONEq(t, before, f.scalar(state), "%s %s", command.method, command.path)
	}
	require.EqualValues(t, 4, f.cleared.count.Load())

	_, err = f.db.Pool.Exec(t.Context(), `ALTER TABLE sys_event_log DROP CONSTRAINT test_reject_profile_record`)
	require.NoError(t, err)
	for _, command := range commands {
		w := f.send("admin", command.method, command.path, command.body)
		require.Less(t, w.Code, 300, "%s %s: %s", command.method, command.path, w.Body)
	}
}

// Two administrators at once: the second change is compared with and applied
// to the result of the first, and a user ends with one profile.
func TestSecurityProfileConcurrentChanges(t *testing.T) {
	f := newProfileAudit(t)
	store := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"STORE","name":"Склад"}`)
	office := f.do(http.StatusCreated, http.MethodPost, "/security/profiles", `{"code":"OFFICE","name":"Офис"}`)
	clerk := f.user("clerk@example.test")

	// together holds the row until both requests wait for it.
	together := func(lock, key string, requests ...[3]string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		holder, err := f.db.Pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = holder.Rollback(context.Background()) }()
		_, err = holder.Exec(ctx, lock, key)
		require.NoError(t, err)
		var wait sync.WaitGroup
		codes := make([]int, len(requests))
		for i, request := range requests {
			wait.Go(func() { codes[i] = f.send("admin", request[0], request[1], request[2]).Code })
		}
		require.Eventually(t, func() bool {
			return f.scalar(`SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0`) == "2"
		}, 10*time.Second, 10*time.Millisecond, "both requests wait for the lock")
		require.NoError(t, holder.Commit(ctx))
		wait.Wait()
		for i, code := range codes {
			require.Equal(t, http.StatusOK, code, requests[i])
		}
	}

	path := "/security/profiles/" + store
	together(`SELECT 1 FROM auth_security_profiles WHERE id = $1 FOR UPDATE`, store,
		[3]string{http.MethodPut, path, `{"name":"Первый","description":"а"}`},
		[3]string{http.MethodPut, path, `{"name":"Второй"}`})
	entries := f.history(store)
	require.Equal(t, []string{"create", "update", "update"}, f.actions(store))
	first := entries[1].Changes["name"].(map[string]any)
	second := entries[2].Changes["name"].(map[string]any)
	require.Equal(t, "Склад", first["old"])
	require.Equal(t, first["new"], second["old"], "the second record starts where the first ended")
	require.Equal(t, second["new"], f.scalar(`SELECT name FROM auth_security_profiles WHERE id = $1`, store))
	require.Equal(t, "а", f.scalar(`SELECT description FROM auth_security_profiles WHERE id = $1`, store), "neither change is lost")

	assign := `{"userId":"` + clerk + `"}`
	together(`SELECT 1 FROM auth_users WHERE id = $1 FOR UPDATE`, clerk,
		[3]string{http.MethodPost, path + "/users", assign},
		[3]string{http.MethodPost, "/security/profiles/" + office + "/users", assign})
	require.Equal(t, "1", f.scalar(`SELECT count(*)::text FROM auth_user_security_profiles WHERE user_id = $1`, clerk))
	require.Equal(t, "3", f.scalar(`SELECT count(*)::text FROM sys_event_log WHERE details->>'action' IN ('assign_user', 'remove_user')`),
		"the second assignment also records the profile it took away")
}
