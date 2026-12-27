//go:build integration

package v1

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type pairRate struct {
	information.RecordBase
	TargetID id.ID           `db:"target_id" json:"targetId" meta:"label:Объект,ref:pair_cat" register:"dimension"`
	Until    types.Date      `db:"until" json:"until" meta:"label:Действует до" register:"dimension,optional"`
	Rate     types.Quantity  `db:"rate" json:"rate" meta:"label:Ставка" register:"resource"`
	Basis    entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:pair_doc" register:"resource,optional"`
	Note     string          `db:"note" json:"note" meta:"label:Заметка" register:"resource"`
}

type pairOwned struct {
	information.RecordBase
	Number string `db:"number" json:"number" meta:"label:Номер" register:"resource"`
	DocID  id.ID  `db:"doc_id" json:"docId" meta:"label:Документ,ref:pair_doc" register:"dimension"`
	Note   string `db:"note" json:"note" meta:"label:Заметка" register:"resource"`
}

type registerPage struct {
	Items      []map[string]any `json:"items"`
	NextCursor string           `json:"nextCursor"`
	PrevCursor string           `json:"prevCursor"`
	HasMore    bool             `json:"hasMore"`
	HasPrev    bool             `json:"hasPrev"`
}

type recordsFixture struct {
	*pairFixture
	engine *security.PolicyEngine
	rates  *information.Register[pairRate]
}

func newRecordsFixture(t *testing.T) *recordsFixture {
	t.Helper()
	f := &recordsFixture{rates: information.New[pairRate](information.Definition{
		Key: "pair_rates", Label: "Ставки", Table: "reg_pair_rates", Mode: information.Independent, Periodicity: information.Day, Editable: true,
	})}
	owned := information.New[pairOwned](information.Definition{
		Key: "pair_owned", Label: "О документах", Table: "reg_pair_owned", Mode: information.Independent, Periodicity: information.NonPeriodic, ReadWith: "pair_doc",
	})
	var factories *FactoryRegistry
	f.pairFixture = newPairFixture(t, func(r *FactoryRegistry) {
		factories = r
		r.RegisterInformation(f.rates)
		r.RegisterInformation(owned)
	})
	// A zone where the start of a day is the day before in UTC.
	_, err := f.db.Pool.Exec(f.ctx, `UPDATE sys_settings SET general = jsonb_set(general, '{timezone}', '"Asia/Tokyo"')`)
	require.NoError(t, err)
	_, err = f.db.Pool.Exec(f.ctx, migration.InformationDDL(f.rates.Schema())+migration.InformationDDL(owned.Schema()))
	require.NoError(t, err)
	f.engine, err = security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(f.engine.Stop)
	f.router = gin.New()
	f.router.Use(middleware.ErrorHandler())
	mountRegisterRecords(f.router.Group("/registers"), factories, f.meta, postgres.NewEventLogRepo())
	return f
}

// as is a request context of a user with permissions, restricted like limits.
func (f *recordsFixture) as(limits context.Context, permissions ...string) context.Context {
	user := appctx.UserContext{UserID: appctx.GetUser(f.ctx).UserID, Permissions: permissions}
	ctx := readaccess.WithService(f.db.Context(user), postgres.NewAuthorizedReadService(f.meta, f.engine))
	if scope := security.GetDataScope(limits); scope != nil {
		ctx = security.WithDataScope(ctx, scope)
	}
	if rules := security.GetPolicyRules(limits); rules != nil {
		ctx = security.WithPolicyRules(ctx, rules)
	}
	if policies := security.GetFieldPolicies(limits); policies != nil {
		ctx = security.WithFieldPolicies(ctx, policies)
	}
	return ctx
}

func (f *recordsFixture) call(ctx context.Context, method, path, body string) (int, string) {
	req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func (f *recordsFixture) page(t *testing.T, ctx context.Context, key, query string) registerPage {
	t.Helper()
	status, body := f.call(ctx, "GET", "/registers/"+key+"/records?"+query, "")
	require.Equal(t, 200, status, body)
	var page registerPage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	return page
}

func filterQuery(field, operator string, value any) string {
	data, _ := json.Marshal([]map[string]any{{"field": field, "operator": operator, "value": value}})
	return "filter=" + url.QueryEscape(string(data))
}

func notes(page registerPage) []string {
	result := make([]string, len(page.Items))
	for i, row := range page.Items {
		result[i], _ = row["note"].(string)
	}
	return result
}

// The page of an accumulation register walks every movement once in both
// directions, movements of one moment included, and counts the same rows.
func TestRegisterRecordsPages(t *testing.T) {
	f := newRecordsFixture(t)
	doc := &pairDoc{Document: entity.NewDocument()}
	doc.Number = "P-SRC"
	require.NoError(t, f.svc.Create(f.ctx, doc))
	at := time.Date(2026, 10, 10, 12, 0, 0, 123456000, time.UTC)
	for i := range 23 {
		_, err := f.db.Pool.Exec(f.ctx, `INSERT INTO reg_pair_scoped_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, created_at, org_id, note, units)
			VALUES($1,$2,'PairDoc',1,$3,'receipt',now(),$4,$5,10000)`, id.New(), doc.ID, at.Add(time.Duration(i/5)*time.Hour), f.target.ID, fmt.Sprintf("n%02d", i))
		require.NoError(t, err)
	}
	const read = "register:pair_scoped:read"
	ctx := f.as(security.WithSystemScope(context.Background()), read, "catalog:pair_cat:read", "document:pair_doc:read")
	for _, order := range []string{"", "&orderBy=period"} {
		var walked []string
		var last registerPage
		query := "limit=4" + order
		for {
			last = f.page(t, ctx, "pair_scoped", query)
			walked = append(walked, notes(last)...)
			if !last.HasMore {
				break
			}
			query = "limit=4" + order + "&after=" + last.NextCursor
		}
		require.Len(t, walked, 23)
		require.Len(t, map[string]bool(toSet(walked)), 23, "no movement twice")
		if order == "" {
			require.Contains(t, []string{"n20", "n21", "n22"}, walked[0], "the latest first")
		} else {
			require.Contains(t, []string{"n00", "n01", "n02", "n03", "n04"}, walked[0])
		}
		back := notes(last)
		for last.HasPrev {
			last = f.page(t, ctx, "pair_scoped", "limit=4"+order+"&before="+last.PrevCursor)
			back = append(notes(last), back...)
		}
		require.Equal(t, walked, back)
	}

	row := f.page(t, ctx, "pair_scoped", "limit=1").Items[0]
	require.Equal(t, "Объект", row["organization"].(map[string]any)["name"])
	require.Contains(t, row["recorderDisplay"].(map[string]any)["name"], "P-SRC")
	require.Equal(t, map[string]any{"refType": "PairDoc", "refId": doc.ID.String()}, row["recorder"])

	selected := filterQuery("note", "in", []string{"n03", "n21"})
	require.Equal(t, []string{"n21", "n03"}, notes(f.page(t, ctx, "pair_scoped", selected)))
	status, body := f.call(ctx, "GET", "/registers/pair_scoped/records/count?"+selected, "")
	require.Equal(t, 200, status, body)
	require.JSONEq(t, `{"totalCount":2}`, body)
	byRecorder := filterQuery("recorder", "eq", map[string]any{"refType": "PairDoc", "refId": doc.ID})
	require.Len(t, f.page(t, ctx, "pair_scoped", byRecorder).Items, 23)

	unnamed := f.page(t, f.as(security.WithSystemScope(context.Background()), read), "pair_scoped", "limit=1").Items[0]
	require.NotContains(t, unnamed, "organization", "the object is not named to a user who may not read it")

	for _, query := range []string{"orderBy=note", "search=n01", "around=" + id.New().String(), "after=garbage", filterQuery("nothing", "eq", "x")} {
		status, body := f.call(ctx, "GET", "/registers/pair_scoped/records?"+query, "")
		require.Equal(t, 400, status, query+" "+body)
	}
	status, _ = f.call(ctx, "GET", "/registers/pair_doc/records", "")
	require.Equal(t, 404, status, "a document is no register")
}

func toSet(values []string) map[string]bool {
	set := map[string]bool{}
	for _, v := range values {
		set[v] = true
	}
	return set
}

// Rights, organizations, read rules and hidden fields limit the page and the
// count as they limit the register's reports.
func TestRegisterRecordsAccess(t *testing.T) {
	f := newRecordsFixture(t)
	orgA, orgB := id.New(), id.New()
	for note, org := range map[string]id.ID{"open": orgA, "secret": orgA, "foreign": orgB} {
		_, err := f.db.Pool.Exec(f.ctx, `INSERT INTO reg_pair_scoped_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, created_at, org_id, note, units)
			VALUES($1,$2,'PairDoc',1,now(),'receipt',now(),$3,$4,10000)`, id.New(), id.New(), org, note)
		require.NoError(t, err)
	}
	const read = "register:pair_scoped:read"
	system := security.WithSystemScope(context.Background())
	status, _ := f.call(f.as(system, "document:pair_doc:read"), "GET", "/registers/pair_scoped/records", "")
	require.Equal(t, 403, status)
	status, _ = f.call(f.as(system, "document:pair_doc:read"), "GET", "/registers/pair_scoped/records/count", "")
	require.Equal(t, 403, status)

	scope := security.WithDataScope(context.Background(), &security.DataScope{Dimensions: map[string][]string{"organization": {orgA.String()}}})
	require.ElementsMatch(t, []string{"open", "secret"}, notes(f.page(t, f.as(scope, read), "pair_scoped", "")))
	rule := &security_profile.PolicyRule{ID: id.New(), EntityName: "pair_scoped", Expression: "doc.note == 'secret'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	ruled := f.as(security.WithPolicyRules(scope, []security.PolicyRule{rule}), read)
	require.Equal(t, []string{"open"}, notes(f.page(t, ruled, "pair_scoped", "")))
	_, body := f.call(ruled, "GET", "/registers/pair_scoped/records/count", "")
	require.JSONEq(t, `{"totalCount":1}`, body)

	hidden := func(field string) context.Context {
		return f.as(security.WithFieldPolicies(system, map[string]*security.FieldPolicy{"pair_scoped:read": {AllowedFields: []string{"*", "-" + field}}}), read)
	}
	page := f.page(t, hidden("note"), "pair_scoped", "")
	require.Len(t, page.Items, 3)
	require.NotContains(t, page.Items[0], "note")
	status, _ = f.call(hidden("note"), "GET", "/registers/pair_scoped/records?"+filterQuery("note", "eq", "secret"), "")
	require.Equal(t, 400, status, "a hidden field cannot be probed by a filter")
	status, body = f.call(hidden("period"), "GET", "/registers/pair_scoped/records", "")
	require.Equal(t, 403, status, "the key of a record gives its period away")
	require.Contains(t, body, "Период")

	// The records about a document are those of the documents the user may read.
	seen, unseen := &pairDoc{Document: entity.NewDocument()}, &pairDoc{Document: entity.NewDocument()}
	seen.Number, unseen.Number = "P-SEEN", "P-UNSEEN"
	require.NoError(t, f.svc.Create(f.ctx, seen))
	require.NoError(t, f.svc.Create(f.ctx, unseen))
	_, err := f.db.Pool.Exec(f.ctx, "INSERT INTO reg_pair_owned(doc_id,note,number) VALUES($1,'seen','P-SEEN'),($2,'unseen','P-UNSEEN')", seen.ID, unseen.ID)
	require.NoError(t, err)
	deny := &security_profile.PolicyRule{ID: id.New(), EntityName: "pair_doc", Expression: "doc.number == 'P-UNSEEN'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	owner := f.as(security.WithPolicyRules(system, []security.PolicyRule{deny}), "document:pair_doc:read")
	require.Equal(t, []string{"seen"}, notes(f.page(t, owner, "pair_owned", "")))
	require.Equal(t, "P-SEEN", f.page(t, owner, "pair_owned", "").Items[0]["number"])
	restricted := security.WithFieldPolicies(owner, map[string]*security.FieldPolicy{"pair_doc:read": {AllowedFields: []string{"*", "-number"}}})
	require.NotContains(t, f.page(t, restricted, "pair_owned", "").Items[0], "number")
	status, _ = f.call(restricted, "GET", "/registers/pair_owned/records?"+filterQuery("number", "eq", "P-SEEN"), "")
	require.Equal(t, 400, status)
	_, body = f.call(owner, "GET", "/registers/pair_owned/records/count", "")
	require.JSONEq(t, `{"totalCount":1}`, body)
}

// A person adds, changes and deletes the records of a register open to it.
func TestRegisterRecordEdit(t *testing.T) {
	f := newRecordsFixture(t)
	system := security.WithSystemScope(context.Background())
	rights := []string{"register:pair_rates:read", "register:pair_rates:update", "catalog:pair_cat:read", "document:pair_doc:read"}
	ctx := f.as(system, rights...)
	const path = "/registers/pair_rates/records/changes"
	record := func(target id.ID, period, note string) string {
		return fmt.Sprintf(`{"period":%q,"targetId":%q,"rate":1.5,"note":%q}`, period, target, note)
	}
	change := func(ctx context.Context, original, record string) (int, string) {
		var parts []string
		if original != "" {
			parts = append(parts, `"original":`+original)
		}
		if record != "" {
			parts = append(parts, `"record":`+record)
		}
		return f.call(ctx, "POST", path, "{"+strings.Join(parts, ",")+"}")
	}
	require200 := func(status int, body string) {
		t.Helper()
		require.Equal(t, 204, status, body)
	}
	first := record(f.target.ID, "2026-10-10", "first")
	require200(change(ctx, "", first))
	status, body := change(ctx, "", first)
	require.Equal(t, 422, status, body)
	require.Contains(t, body, "уже хранит запись")

	// The form sends back what the page gave it.
	stored := func(t *testing.T) string {
		t.Helper()
		row := f.page(t, ctx, "pair_rates", "").Items[0]
		for _, extra := range []string{"id", "target", "basisDisplay"} {
			delete(row, extra)
		}
		data, err := json.Marshal(row)
		require.NoError(t, err)
		return string(data)
	}
	original := stored(t)
	require.Contains(t, original, `"period":"2026-10-10"`, "the day of the tenant, not a moment")
	second := record(f.target.ID, "2026-10-11", "second")
	require200(change(ctx, original, second))
	require.Equal(t, []string{"second"}, notes(f.page(t, ctx, "pair_rates", "")))
	status, body = change(ctx, original, first)
	require.Equal(t, 409, status, "the record is no longer what the person saw")
	require.Contains(t, body, "уже изменена или удалена")

	status, body = change(ctx, "", record(id.New(), "2026-10-12", "x"))
	require.Equal(t, 400, status, body)
	require.Contains(t, body, "Объект")
	status, _ = change(ctx, "", record(id.Nil(), "2026-10-12", "x"))
	require.Equal(t, 400, status, "a dimension is filled")
	for _, period := range []string{"", "2026-10-12T00:00:00Z"} {
		status, body = change(ctx, "", record(f.target.ID, period, "x"))
		require.Equal(t, 400, status, body)
		require.Contains(t, body, "ериод")
	}
	status, _ = change(ctx, "", `{"unknown":1}`)
	require.Equal(t, 400, status)
	status, _ = change(ctx, "", "")
	require.Equal(t, 400, status)

	third := record(f.target.ID, "2026-10-13", "third")
	status, _ = change(f.as(system, rights[0], rights[2]), "", third)
	require.Equal(t, 403, status, "reading does not give editing")
	status, _ = f.call(f.as(system, "register:pair_scoped:read", "register:pair_scoped:update"), "POST", "/registers/pair_scoped/records/changes", `{"record":{}}`)
	require.Equal(t, 403, status, "movements are never edited")
	hidden := security.WithFieldPolicies(system, map[string]*security.FieldPolicy{"pair_rates:read": {AllowedFields: []string{"*", "-note"}}})
	status, _ = change(f.as(hidden, rights...), "", third)
	require.Equal(t, 403, status, "a hidden field would be written unseen")
	readOnly := security.WithFieldPolicies(system, map[string]*security.FieldPolicy{"pair_rates:write": {AllowedFields: []string{"*", "-rate"}}})
	status, _ = change(f.as(readOnly, rights...), "", third)
	require.Equal(t, 403, status)
	rule := &security_profile.PolicyRule{ID: id.New(), EntityName: "pair_rates", Expression: "doc.note == 'third'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	status, _ = change(f.as(security.WithPolicyRules(system, []security.PolicyRule{rule}), rights...), "", third)
	require.Equal(t, 403, status, "a record the person could not read afterwards")

	require200(change(ctx, stored(t), ""))
	require.Empty(t, f.page(t, ctx, "pair_rates", "").Items)

	rows, err := f.db.Pool.Query(f.ctx, "SELECT event_type, changes::text FROM sys_event_log WHERE entity_type='pair_rates' ORDER BY created_at, id")
	require.NoError(t, err)
	defer rows.Close()
	var kinds []string
	for rows.Next() {
		var kind, changes string
		require.NoError(t, rows.Scan(&kind, &changes))
		kinds = append(kinds, kind)
		require.Contains(t, changes, "note")
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []string{"register.create", "register.update", "register.delete"}, kinds, "refused changes leave no trace")
}

// The metadata tells the form which registers a person may change.
func TestRegisterMetadataForItsPage(t *testing.T) {
	f := newRecordsFixture(t)
	def, ok := f.meta.ByKey("pair_rates")
	require.True(t, ok)
	require.True(t, def.Editable)
	filters := def.ToFilterMeta(f.meta)
	i := indexOfFilter(filters, "targetId")
	require.GreaterOrEqual(t, i, 0)
	require.NotEmpty(t, filters[i].RefEndpoint, "a filter offers the objects")
	scoped, _ := f.meta.ByKey("pair_scoped")
	require.False(t, scoped.Editable)
}

func indexOfFilter(filters []metadata.FilterFieldMeta, key string) int {
	for i, f := range filters {
		if f.Key == key {
			return i
		}
	}
	return -1
}
