//go:build integration

package content_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

const _eventsPath = "/processings/customer_events/commands/"

func (f *schedulingFixture) interaction(t *testing.T, ctx context.Context, command string, p fields, want int) any {
	t.Helper()
	status, body := callRaw(t, f.router, ctx, "POST", _eventsPath+command, p)
	require.Equal(t, want, status, "%s: %v", command, body)
	if want != 200 {
		return body
	}
	if strings.HasSuffix(command, "/run") {
		return body["result"].(fields)["data"].(fields)["id"]
	}
	return body["data"]
}

func TestCustomerInteractions(t *testing.T) {
	f := newSchedulingFixture(t)
	manager := f.roleUser(t, registry.RoleManager)
	restricted := f.roleUser(t, registry.RoleAccountant)
	m := &moneyFixture{stockFixture: f.stockFixture, router: f.router}
	other := id.New()
	f.exec(t, "UPDATE cat_counterparties SET phone='5551122' WHERE id=$1", f.supplier)
	f.exec(t, "INSERT INTO cat_counterparties(id,code,name,phone) VALUES($1,'CUS','Анна','5551122')", other)
	a, b := id.New(), id.New()
	f.exec(t, "INSERT INTO cat_employees(id,code,name) VALUES($1,'EMP1','Олег'),($2,'EMP2','Елена')", a, b)
	base := fields{"organizationId": f.organization, "channel": "phone", "phone": "5551122"}
	call := func(cmd string, p fields, want int) any { t.Helper(); return f.interaction(t, manager, cmd, p, want) }
	call("register/run", fields{"organizationId": f.organization, "channel": "phone"}, 400)
	key := call("register/run", base, 200)
	focus := fields{"eventId": key}
	read := func() fields { t.Helper(); return call("open/preview", focus, 200).(fields) }
	require.Nil(t, read()["customerId"])
	require.NotEmpty(t, call("find/preview", fields{"action": "organization"}, 200))
	require.Len(t, call("find/preview", fields{"action": "employee"}, 200), 2)
	list := func(filter string) []any {
		t.Helper()
		return call("list/preview", fields{"filter": filter, "query": "55511"}, 200).(fields)["items"].([]any)
	}
	require.Len(t, list("queue"), 1)
	change := func(version int, action string, p fields, want int) {
		t.Helper()
		body := fields{"version": version, "action": action, "eventId": key}
		maps.Copy(body, p)
		call("change/run", body, want)
	}
	change(1, "note", fields{"note": "Секретный адрес"}, 200)
	search := fields{"action": "counterparty", "query": "5551122"}
	require.Len(t, call("find/preview", search, 200), 2)
	require.Nil(t, read()["customerId"])
	deny := func(entity string) context.Context {
		return sdktest.WithPolicyRules(manager, []security.PolicyRule{&security_profile.PolicyRule{ID: id.New(), EntityName: entity, Expression: "true", Effect: "deny", Actions: []string{"read"}, Enabled: true}})
	}
	for _, ctx := range []context.Context{deny("counterparty"), m.hiding(manager, "counterparty", "phone")} {
		require.Empty(t, f.interaction(t, ctx, "find/preview", search, 200))
		f.interaction(t, ctx, "change/run", fields{"action": "link", "version": 2, "eventId": key, "customerId": other}, 403)
	}
	change(2, "link", fields{"customerId": other}, 200)
	v := read()
	require.Equal(t, key, v["id"])
	require.Equal(t, other.String(), v["customerId"])
	require.Len(t, v["history"], 3)
	require.Contains(t, fmt.Sprint(v["history"]), "Секретный адрес")
	require.Len(t, call("list/preview", fields{"customerId": other}, 200).(fields)["items"], 1)
	change(3, "link", fields{"customerId": f.supplier}, 400)
	change(3, "done", fields{"result": "готово"}, 400)
	change(3, "plan", fields{"goal": "цена", "dueAt": time.Now().Add(-time.Hour)}, 400)
	change(3, "plan", fields{"goal": "Уточнить цену", "dueAt": time.Now().Add(time.Hour)}, 200)
	require.NotEmpty(t, read()["dueAt"])
	// Same revision, different employees and HTTP keys.
	results := make(chan int, 2)
	for _, employee := range []id.ID{a, b} {
		go func() {
			st, _ := callRaw(t, f.router, manager, "POST", _eventsPath+"change/run", fields{"eventId": key, "version": 4, "action": "assign", "employeeId": employee})
			results <- st
		}()
	}
	require.ElementsMatch(t, []int{200, 409}, []int{<-results, <-results})
	require.Empty(t, list("queue"))
	if read()["employeeId"] == a.String() {
		a = b
	}
	change(5, "assign", fields{"employeeId": a}, 200)
	require.Equal(t, a.String(), read()["employeeId"])
	contacts := fields{"organizationId": f.organization, "customerId": other}
	person := maps.Clone(contacts)
	person["action"], person["caller"], person["phone"] = "edit", "Ирина", "700001"
	contact := call("contacts/run", person, 200)
	person["contactId"] = contact
	person["customerId"] = f.supplier
	call("contacts/run", person, 403)
	foreign := call("contacts/run", fields{"organizationId": f.organization, "customerId": f.supplier, "caller": "Пётр", "action": "edit"}, 200)
	change(6, "person", fields{"contactId": foreign}, 403)
	change(6, "person", fields{"contactId": contact}, 200)
	require.Equal(t, "Ирина", read()["person"])
	profile := func() fields { t.Helper(); return call("contacts/preview", contacts, 200).([]any)[0].(fields) }
	person["customerId"], person["version"], person["action"], person["channel"] = other, 1, "prefer", "sms"
	call("contacts/run", person, 200)
	require.Equal(t, "sms", profile()["preferred"])
	require.Empty(t, profile()["smsConsent"])
	call("contacts/run", person, 409)
	for i, d := range []string{"granted", "revoked", "denied"} {
		person["version"], person["action"], person["decision"] = 2+i, "consent", d
		call("contacts/run", person, 200)
		require.Equal(t, d, profile()["smsConsent"])
		require.Empty(t, profile()["phoneConsent"])
	}
	require.Len(t, profile()["history"], 5)
	call("contacts/run", fields{"organizationId": f.organization, "customerId": other, "principal": true, "action": "edit", "email": "anna@example.org"}, 200)
	require.Empty(t, profile()["emailConsent"])
	for _, entity := range []string{"customer_event", "customer_contact", "counterparty", "employee", "organization"} {
		f.interaction(t, deny(entity), "open/preview", focus, 403)
	}
	outside := withSecurityProfile(manager, map[string][]string{"organization": {f.org2.String()}}, nil)
	for _, ctx := range []context.Context{outside, m.hiding(manager, "customer_event", "phone"), m.hiding(manager, "counterparty", "phone"), m.hiding(manager, "customer_contact", "email"), deny("customer_event")} {
		f.interaction(t, ctx, "open/preview", focus, 403)
		require.Empty(t, f.interaction(t, ctx, "list/preview", fields{"query": "555"}, 200).(fields)["items"])
	}
	for _, ctx := range []context.Context{outside, deny("customer_contact"), deny("counterparty"), m.hiding(manager, "customer_contact", "phone")} {
		require.Empty(t, f.interaction(t, ctx, "contacts/preview", contacts, 200))
	}
	for _, field := range []string{"note", "history"} {
		ctx := m.hiding(manager, "customer_event", field)
		require.NotContains(t, fmt.Sprint(f.interaction(t, ctx, "open/preview", focus, 200)), "Секретный адрес")
		f.interaction(t, ctx, "change/run", fields{"eventId": key, "version": 7, "action": "note", "note": "Х"}, 403)
	}
	for _, cmd := range []string{"register/run", "change/run", "list/preview", "open/preview", "contacts/preview", "contacts/run", "find/preview"} {
		f.interaction(t, restricted, cmd, base, 403)
	}
	change(7, "refused", nil, 400)
	change(7, "refused", fields{"refusal": "Цена"}, 200)
	require.Equal(t, "Цена", read()["refusal"])
	change(8, "cancelled", nil, 400)
	key = call("register/run", base, 200)
	change(1, "cancelled", nil, 200)
	require.Len(t, list("cancelled"), 1)
	key = call("register/run", base, 200)
	change(1, "assign", fields{"employeeId": b}, 200)
	change(2, "done", nil, 400)
	change(2, "done", fields{"result": "Уточнили наличие"}, 200)
	require.Len(t, list("done"), 1)
	require.Empty(t, list("open"))
}

func TestMessageIdentity(t *testing.T) {
	f := newSchedulingFixture(t)
	manager := f.roleUser(t, registry.RoleManager)
	body := fields{"organizationId": f.organization, "source": "shop", "messageId": "0001", "phone": "5551122", "channel": "chat", "subject": "Есть в наличии?"}
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	type response struct {
		status   int
		id, body string
	}
	post := func(ctx context.Context, key string) response {
		req := httptest.NewRequestWithContext(ctx, "POST", _eventsPath+"register/run", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		var got struct {
			Result struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			} `json:"result"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		return response{w.Code, got.Result.Data.ID, w.Body.String()}
	}
	const n = 8
	start := make(chan struct{})
	replies := make(chan response, n)
	for range n {
		go func() { <-start; replies <- post(manager, id.New().String()) }()
	}
	close(start)
	var original string
	for range n {
		r := <-replies
		require.Equal(t, 200, r.status, r.body)
		require.NotEmpty(t, r.id)
		if original == "" {
			original = r.id
		}
		require.Equal(t, original, r.id)
	}
	same := id.New().String()
	require.Equal(t, original, post(manager, same).id)
	require.Equal(t, original, post(manager, same).id)
	require.Equal(t, original, post(manager, id.New().String()).id)
	outside := withSecurityProfile(manager, map[string][]string{"organization": {f.org2.String()}}, nil)
	m := &moneyFixture{stockFixture: f.stockFixture, router: f.router}
	for _, ctx := range []context.Context{outside, m.hiding(manager, "customer_event", "subject")} {
		for _, key := range []string{same, id.New().String()} {
			r := post(ctx, key)
			require.NotContains(t, r.body, "5551122")
			require.NotContains(t, r.body, "наличии")
			require.Equal(t, 403, r.status)
			require.NotContains(t, r.body, original)
		}
	}
	v := f.interaction(t, manager, "open/preview", fields{"eventId": original}, 200).(fields)
	require.Len(t, v["history"], 1)
	for _, tt := range []struct {
		source, message string
		want            int
	}{{"shop2", "0001", 200}, {"shop", "0002", 200}, {"shop", "", 400}, {"", "0001", 400}, {"", "", 200}, {"", "", 200}} {
		p := maps.Clone(body)
		p["source"], p["messageId"] = tt.source, tt.message
		require.NotEqual(t, original, f.interaction(t, manager, "register/run", p, tt.want))
	}
	require.Len(t, f.interaction(t, manager, "list/preview", fields{}, 200).(fields)["items"], 5)
	second := newSchedulingFixture(t)
	body["organizationId"] = second.organization
	require.NotEqual(t, original, second.interaction(t, second.roleUser(t, registry.RoleManager), "register/run", body, 200))
}

func TestInteractionVisibilityAndPagination(t *testing.T) {
	f := newSchedulingFixture(t)
	manager := f.roleUser(t, registry.RoleManager)
	meta := sdktest.BuildReadRegistry(f.reg)
	for _, tt := range []struct {
		give string
		want []string
	}{
		{"customer_event", []string{"organization_id", "customer_id", "employee_id", "phone", "note", "history", "due_at", "goal", "subject"}},
		{"customer_contact", []string{"customer_id", "phone", "email", "preferred", "sms_consent", "history"}},
	} {
		fields, _, ok := meta.FieldPolicyVocabulary(tt.give)
		require.True(t, ok)
		for _, field := range tt.want {
			require.True(t, fields[field], field)
		}
	}
	base := fields{"organizationId": f.organization, "channel": "meeting", "subject": "Помочь с подбором"}
	reader := security.WithDataScope(manager, &security.DataScope{ReadOnly: true})
	f.interaction(t, reader, "register/run", base, 403)
	denyWrite := withSecurityProfile(manager, nil, map[string]*security.FieldPolicy{"customer_event:write": {AllowedFields: []string{"*", "-subject"}}})
	f.interaction(t, denyWrite, "register/run", base, 403)
	key := f.interaction(t, manager, "register/run", base, 200)
	f.interaction(t, reader, "change/run", fields{"action": "cancelled", "eventId": key, "version": 1}, 403)
	readOnlyRole := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"catalog:organization:read", "processing:customer_events:run"}})
	f.interaction(t, readOnlyRole, "open/preview", fields{"eventId": key}, 200)
	f.interaction(t, readOnlyRole, "find/preview", fields{"action": "counterparty", "query": "Дистрибьютор"}, 403)
	f.interaction(t, readOnlyRole, "contacts/preview", fields{"organizationId": f.organization, "customerId": f.supplier}, 403)
	f.interaction(t, readOnlyRole, "change/run", fields{"action": "note", "note": "Х", "eventId": key, "version": 1}, 403)
	// Ensure the SQL candidate boundary cannot hide later allowed events,
	// expose a hidden cursor or count inaccessible matches.
	for i := range 132 {
		org := f.organization
		if i >= 30 {
			org = f.org2
		}
		f.exec(t, `INSERT INTO sys_customer_events(id,organization_id,created_at,channel,caller,phone,email,subject,goal,state,result,refusal,version)
 VALUES($1,$2,now(),'phone','','','',$3,'','open','','',1)`, id.New(), org, fmt.Sprintf("Подбор %d", i))
	}
	scoped := withSecurityProfile(manager, map[string][]string{"organization": {f.organization.String()}}, nil)
	page := f.interaction(t, scoped, "list/preview", fields{"filter": "queue"}, 200).(fields)
	require.Len(t, page["items"], 30)
	require.NotContains(t, fmt.Sprint(page), "Подбор 131")
	require.Equal(t, page["items"].([]any)[29].(fields)["id"], page["next"])
	next := f.interaction(t, scoped, "list/preview", fields{"before": page["next"]}, 200).(fields)
	require.Len(t, next["items"], 1)
	require.Nil(t, next["next"])
	require.Equal(t, key, next["items"].([]any)[0].(fields)["id"])
}
