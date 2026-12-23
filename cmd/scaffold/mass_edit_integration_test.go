//go:build integration

package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/contract"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type massEditTerms struct {
	Manager string `db:"manager" json:"manager" meta:"label:Менеджер"`
}

type massEditRow struct {
	ID      id.ID  `json:"id"`
	Version int    `json:"version"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Problem string `json:"problem"`
	Old     []struct {
		Value   any    `json:"value"`
		Display string `json:"display"`
	} `json:"old"`
}

type massEditFixture struct {
	t      *testing.T
	tenant *testsupport.SecurityTenant
	router *gin.Engine
	queue  *processing.Queue
	author appctx.UserContext
	reads  *readaccess.Service
	onSave func(context.Context, *contract.Contract) error
}

func newMassEditFixture(t *testing.T) *massEditFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	f := &massEditFixture{t: t}
	reg := configuration.Compose(none.New(), func(reg *v1.FactoryRegistry) {
		reg.RegisterExtension(v1.Extend[contract.Contract, massEditTerms]("shop", "Магазин").
			OnWrite(func(ctx context.Context, item *contract.Contract, _ *massEditTerms) error {
				if f.onSave != nil {
					return f.onSave(ctx, item)
				}
				return nil
			}).MassEdit("manager"))
	})
	f.tenant = testsupport.NewSecurityTenants(t, migration.WithPermissions(reg.Permissions()))[0]
	f.author = appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"processing:change_catalog:run", "catalog:contract:read", "catalog:contract:update",
		"catalog:counterparty:read", "catalog:counterparty:update",
	}}
	role := id.New()
	f.exec(`CREATE TABLE cat_contracts__shop (id UUID PRIMARY KEY REFERENCES cat_contracts(id) ON DELETE CASCADE, manager TEXT NOT NULL DEFAULT '')`)
	f.exec(`INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES ($1,'mass-edit@example.test','fixture',false,'Имя','Фамилия')`, f.author.UserID)
	f.exec(`INSERT INTO auth_roles(id,code,name,description) VALUES ($1,'mass_editor','Mass editor','')`, role)
	f.exec(`INSERT INTO auth_role_permissions(role_id,permission_id) SELECT $1,id FROM auth_permissions WHERE code=ANY($2)`, role, f.author.Permissions)
	f.exec(`INSERT INTO auth_user_roles(user_id,role_id) VALUES ($1,$2)`, f.author.UserID, role)
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	f.reads = postgres.NewAuthorizedReadService(v1.BuildReadRegistry(reg), engine)
	f.queue = v1.ProcessingQueues(reg, func(ctx context.Context) (context.Context, error) {
		return reg.FieldOptions().Rebind(readaccess.WithService(ctx, f.reads))
	})["processing.change_catalog.run"]
	require.NotNil(t, f.queue)
	f.router = gin.New()
	f.router.Use(middleware.ErrorHandler())
	v1.RegisterProcessingRoutes(f.router.Group(""), reg, nil, nil)
	return f
}

func (f *massEditFixture) exec(statement string, args ...any) {
	f.t.Helper()
	_, err := f.tenant.Pool.Exec(f.t.Context(), statement, args...)
	require.NoError(f.t, err)
}

func (f *massEditFixture) ctx(permissions ...string) context.Context {
	user := f.author
	if permissions != nil {
		user.Permissions = permissions
	}
	return readaccess.WithService(f.tenant.Context(user), f.reads)
}

func (f *massEditFixture) call(ctx context.Context, method, path string, body any, status int) []byte {
	f.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(f.t, err)
	req := httptest.NewRequestWithContext(ctx, method, "/processings/change_catalog"+path, strings.NewReader(string(raw)))
	req.Header.Set("Idempotency-Key", id.New().String())
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	require.Equal(f.t, status, w.Code, w.Body.String())
	return w.Body.Bytes()
}

func massEdit(catalog string, items []map[string]any, fields ...any) map[string]any {
	values := []map[string]any{}
	for i := 0; i < len(fields); i += 2 {
		values = append(values, map[string]any{"field": fields[i], "value": fields[i+1]})
	}
	return map[string]any{"catalog": catalog, "items": items, "fields": values}
}

func massEditItems(ids ...id.ID) []map[string]any {
	items := make([]map[string]any, len(ids))
	for i, uid := range ids {
		items[i] = map[string]any{"id": uid}
	}
	return items
}

func (f *massEditFixture) preview(body map[string]any) (string, []massEditRow) {
	f.t.Helper()
	var result struct {
		Message string `json:"message"`
		Data    struct {
			Rows []massEditRow `json:"rows"`
		} `json:"data"`
	}
	require.NoError(f.t, json.Unmarshal(f.call(f.ctx(), "POST", "/commands/run/preview", body, 200), &result))
	return result.Message, result.Data.Rows
}

// start runs what the preview fixed.
func (f *massEditFixture) start(body map[string]any, rows []massEditRow) string {
	f.t.Helper()
	items := make([]map[string]any, len(rows))
	for i, row := range rows {
		items[i] = map[string]any{"id": row.ID, "version": row.Version, "name": row.Name}
	}
	body["items"] = items
	var reply processing.Response
	require.NoError(f.t, json.Unmarshal(f.call(f.ctx(), "POST", "/commands/run/run", body, 202), &reply))
	return reply.JobID.String()
}

func (f *massEditFixture) work() {
	f.t.Helper()
	worked, err := f.queue.RunOne(f.tenant.Context(appctx.UserContext{}))
	require.NoError(f.t, err)
	require.True(f.t, worked)
}

func (f *massEditFixture) job(uid string) (job processing.Job, errors []operation.RowError) {
	f.t.Helper()
	path := "/commands/run/jobs/" + uid
	require.NoError(f.t, json.Unmarshal(f.call(f.ctx(), "GET", path, nil, 200), &job))
	require.NoError(f.t, json.Unmarshal(f.call(f.ctx(), "GET", path+"/errors", nil, 200), &errors))
	return job, errors
}

func (f *massEditFixture) contract(counterparty id.ID, code, name string, days int) id.ID {
	f.t.Helper()
	uid := id.New()
	f.exec(`INSERT INTO cat_contracts(id,code,name,counterparty_id,type,payment_term_days) VALUES ($1,$2,$3,$4,'sale',$5)`, uid, code, name, counterparty, days)
	return uid
}

func (f *massEditFixture) terms(uid id.ID) (version, days int, manager string) {
	f.t.Helper()
	require.NoError(f.t, f.tenant.Pool.QueryRow(f.t.Context(), `SELECT c.version, c.payment_term_days, COALESCE(s.manager,'')
		FROM cat_contracts c LEFT JOIN cat_contracts__shop s ON s.id = c.id WHERE c.id = $1`, uid).Scan(&version, &days, &manager))
	return version, days, manager
}

// The run changes exactly what the preview showed: each item through its
// catalog's service, with the hooks, the event log and the add-on's fields. An
// item that has moved on since the preview, or that a rule refuses, is skipped
// and told apart.
func TestMassEditChangesThePreviewedItems(t *testing.T) {
	f := newMassEditFixture(t)
	buyer := id.New()
	f.exec(`INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'CP-1','Покупатель')`, buyer)
	first, moved := f.contract(buyer, "CT-1", "Первый", 10), f.contract(buyer, "CT-2", "Ушедший", 10)
	closed, same := f.contract(buyer, "CT-3", "Закрытый", 10), f.contract(buyer, "CT-4", "Готовый", 45)
	f.exec(`INSERT INTO cat_contracts__shop(id,manager) VALUES ($1,'Иванов')`, same)
	lost := id.New()
	f.onSave = func(_ context.Context, item *contract.Contract) error {
		if item.Name == "Закрытый" {
			return apperror.NewBusinessRule("CONTRACT_CLOSED", "Договор закрыт")
		}
		return nil
	}

	body := massEdit("contract", massEditItems(first, moved, closed, same, lost), "paymentTermDays", 45, "manager", "Иванов", "validTo", nil)
	message, rows := f.preview(body)
	require.Equal(t, "Будет изменено объектов: 3 из 5", message)
	require.Equal(t, []string{"change", "change", "change", "unchanged", "problem"}, []string{rows[0].State, rows[1].State, rows[2].State, rows[3].State, rows[4].State})
	require.Equal(t, "Первый", rows[0].Name)
	require.Equal(t, 1, rows[0].Version)
	require.EqualValues(t, 10, rows[0].Old[0].Value)
	require.Equal(t, "", rows[0].Old[1].Value)
	require.Nil(t, rows[0].Old[2].Value)
	require.Equal(t, "Объект не найден или недоступен", rows[4].Problem)
	version, days, _ := f.terms(first)
	require.Equal(t, []int{1, 10}, []int{version, days}, "a preview changes nothing")

	// Without the versions of a preview nothing is changed.
	var reply processing.Response
	require.NoError(t, json.Unmarshal(f.call(f.ctx(), "POST", "/commands/run/run", body, 202), &reply))
	f.work()
	job, _ := f.job(reply.JobID.String())
	require.Equal(t, operation.Failed, job.Status)
	require.Contains(t, job.ErrorMessage, "Сначала проверьте изменения")

	f.exec(`UPDATE cat_contracts SET description = 'другой', version = version + 1 WHERE id = $1`, moved)
	uid := f.start(body, rows[:4])
	f.work()
	job, errors := f.job(uid)
	require.Equal(t, operation.Completed, job.Status)
	require.Equal(t, "Изменено объектов: 1 из 4", job.Result.Message)
	require.EqualValues(t, 4, job.Checkpoint)
	require.EqualValues(t, 1, job.Progress.Applied)
	require.Len(t, errors, 3)
	for i, want := range []operation.RowError{
		{Seq: 1, Line: 2, Code: apperror.CodeConcurrentModification, Message: "Объект изменён после предпросмотра"},
		{Seq: 2, Line: 3, Code: "CONTRACT_CLOSED", Message: "Договор закрыт"},
		{Seq: 3, Line: 4, Code: "UNCHANGED", Message: "Значения уже такие, изменять нечего"},
	} {
		require.Equal(t, want, errors[i])
	}
	version, days, manager := f.terms(first)
	require.Equal(t, []any{2, 45, "Иванов"}, []any{version, days, manager})
	for _, untouched := range []id.ID{moved, closed} {
		_, days, manager = f.terms(untouched)
		require.Equal(t, []any{10, ""}, []any{days, manager})
	}
	version, _, _ = f.terms(same)
	require.Equal(t, 1, version, "an item that has the values keeps its version")
	var logged []id.ID
	require.NoError(t, f.tenant.Pool.QueryRow(t.Context(), `SELECT array_agg(entity_id) FROM sys_event_log WHERE entity_type = 'contract' AND user_id = $1`, f.author.UserID).Scan(&logged))
	require.Equal(t, []id.ID{first}, logged)

	var stored map[string]any
	require.NoError(t, json.Unmarshal(f.call(f.ctx(), "GET", "/commands/run/jobs/"+uid+"/parameters", nil, 200), &stored))
	require.Equal(t, "Ушедший", stored["items"].([]any)[1].(map[string]any)["name"])
	stranger := f.author
	stranger.UserID = id.New().String()
	f.call(readaccess.WithService(f.tenant.Context(stranger), f.reads), "GET", "/commands/run/jobs/"+uid+"/parameters", nil, 404)
}

// A cancelled run keeps what it has changed and touches nothing else.
func TestMassEditStopsWhenCancelled(t *testing.T) {
	f := newMassEditFixture(t)
	buyer := id.New()
	f.exec(`INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'CP-1','Покупатель')`, buyer)
	ids := []id.ID{f.contract(buyer, "CT-1", "Первый", 10), f.contract(buyer, "CT-2", "Второй", 10), f.contract(buyer, "CT-3", "Третий", 10)}
	body := massEdit("contract", massEditItems(ids...), "paymentTermDays", 45)
	_, rows := f.preview(body)
	uid := f.start(body, rows)
	f.onSave = func(_ context.Context, item *contract.Contract) error {
		if item.ID == ids[1] {
			f.call(f.ctx(), "POST", "/commands/run/jobs/"+uid+"/cancel", nil, 204)
		}
		return nil
	}
	f.work()
	job, errors := f.job(uid)
	require.Equal(t, operation.Cancelled, job.Status)
	require.EqualValues(t, 1, job.Checkpoint)
	require.Empty(t, errors)
	for i, want := range []int{45, 10, 10} {
		_, days, _ := f.terms(ids[i])
		require.Equal(t, want, days, "contract %d", i)
	}
}

// The parent goes through the hierarchy's own checks, and a reference shows
// its name.
func TestMassEditMovesItemsBetweenGroups(t *testing.T) {
	f := newMassEditFixture(t)
	group, nested, item, plain := id.New(), id.New(), id.New(), id.New()
	f.exec(`INSERT INTO cat_counterparties(id,code,name,is_folder,parent_id) VALUES ($1,'G-1','Опт',true,NULL),($2,'G-2','Север',true,$1)`, group, nested)
	f.exec(`INSERT INTO cat_counterparties(id,code,name,parent_id) VALUES ($1,'CP-1','Ромашка',$3),($2,'CP-2','Лютик',NULL)`, item, plain, group)

	body := massEdit("counterparty", massEditItems(group, item, plain), "parentId", nested)
	_, rows := f.preview(body)
	require.Equal(t, "Опт", rows[1].Old[0].Display)
	require.Empty(t, rows[2].Old[0].Display)
	uid := f.start(body, rows)
	f.work()
	job, errors := f.job(uid)
	require.Equal(t, operation.Completed, job.Status)
	require.EqualValues(t, 2, job.Progress.Applied)
	require.Len(t, errors, 1)
	require.Equal(t, 1, errors[0].Line, "a group does not go into its own subgroup")
	var inside int
	require.NoError(t, f.tenant.Pool.QueryRow(t.Context(), `SELECT count(*) FROM cat_counterparties WHERE parent_id = $1`, nested).Scan(&inside))
	require.Equal(t, 2, inside)

	body = massEdit("counterparty", massEditItems(item), "parentId", nil)
	_, rows = f.preview(body)
	require.Equal(t, "Север", rows[0].Old[0].Display)
	uid = f.start(body, rows)
	f.work()
	job, _ = f.job(uid)
	require.EqualValues(t, 1, job.Progress.Applied)
}

// Only the opened fields, and only for a user who may change them.
func TestMassEditAccess(t *testing.T) {
	f := newMassEditFixture(t)
	buyer := id.New()
	f.exec(`INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'CP-1','Покупатель')`, buyer)
	items := massEditItems(f.contract(buyer, "CT-1", "Первый", 10))
	const run = "processing:change_catalog:run"
	preview := func(ctx context.Context, body map[string]any, status int) string {
		t.Helper()
		return string(f.call(ctx, "POST", "/commands/run/preview", body, status))
	}
	days := massEdit("contract", items, "paymentTermDays", 45)
	preview(f.ctx("catalog:contract:read", "catalog:contract:update"), days, 403)
	preview(f.ctx(run, "catalog:contract:read"), days, 403)
	preview(f.ctx(run, "catalog:contract:update"), days, 403)
	f.call(f.ctx(run, "catalog:contract:read"), "POST", "/commands/run/run", days, 403)
	for action, fields := range map[string][]string{"read": {"*", "-payment_term_days"}, "write": {"*", "-payment_term_days"}} {
		ctx := security.WithFieldPolicies(f.ctx(), map[string]*security.FieldPolicy{"contract:" + action: {AllowedFields: fields}})
		preview(ctx, days, 403)
		preview(ctx, massEdit("contract", items, "manager", "Петров"), 200)
	}
	ctx := security.WithFieldPolicies(f.ctx(), map[string]*security.FieldPolicy{"contract:write": {AllowedFields: []string{"*", "-manager"}}})
	preview(ctx, massEdit("contract", items, "manager", "Петров"), 403)
	for name, tt := range map[string]struct {
		body map[string]any
		want string
	}{
		"closed_field":   {massEdit("contract", items, "name", "Все"), "name"},
		"unknown_field":  {massEdit("contract", items, "colour", 1), "colour"},
		"closed_catalog": {massEdit("currency", items, "name", "Все"), "нет группового изменения"},
		"wrong_type":     {massEdit("contract", items, "paymentTermDays", "много"), "Неверное значение"},
		"empty_value":    {massEdit("contract", items, "paymentTermDays", nil), "Укажите новое значение"},
		"twice":          {massEdit("contract", items, "paymentTermDays", 1, "paymentTermDays", 2), "указан дважды"},
		"same_item":      {massEdit("contract", append(items, items...), "paymentTermDays", 1), "выбран дважды"},
		"no_items":       {massEdit("contract", nil, "paymentTermDays", 1), "Объекты"},
		"lost_reference": {massEdit("counterparty", massEditItems(buyer), "parentId", id.New()), "не найдено или недоступно"},
	} {
		t.Run(name, func(t *testing.T) { require.Contains(t, preview(f.ctx(), tt.body, 400), tt.want) })
	}
}
