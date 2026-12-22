//go:build integration

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
	infranumerator "github.com/alex-bogatiuk/metapus/internal/infrastructure/numerator"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

var (
	_subMake = entity.Definition{Key: "sub_make", Name: "ZMake", Route: "sub-makes", Table: "cat_sub_makes", Kind: entity.CatalogKind,
		Hierarchy:     entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems},
		RLSDimensions: map[string]string{"scope": "name"}}
	_subModel   = entity.Definition{Key: "sub_model", Name: "AModel", Route: "sub-models", Table: "cat_sub_models", Kind: entity.CatalogKind, Owner: "sub_make"}
	_subSibling = entity.Definition{Key: "sub_sibling", Name: "BSibling", Route: "sub-siblings", Table: "cat_sub_siblings", Kind: entity.CatalogKind, Owner: "sub_make"}
	_subTrim    = entity.Definition{Key: "sub_trim", Name: "SubTrim", Route: "sub-trims", Table: "cat_sub_trims", Kind: entity.CatalogKind, Owner: "sub_model",
		RLSDimensions: map[string]string{"scope": "name"}}
	_subBadge = entity.Definition{Key: "sub_badge", Name: "SubBadge", Route: "sub-badges", Table: "cat_sub_badges", Kind: entity.CatalogKind, Owner: "sub_model"}
)

type subordinateMake struct {
	entity.Catalog
	DefaultModelID *id.ID `db:"default_model_id" json:"defaultModelId,omitempty" meta:"ref:sub_model"`
}

func (subordinateMake) EntityDefinition() entity.Definition { return _subMake }
func (m *subordinateMake) GetRLSDimensions() map[string]string {
	return map[string]string{"scope": m.Name}
}

type subordinateMakeWithoutReverse struct{ entity.Catalog }

func (m *subordinateMakeWithoutReverse) GetRLSDimensions() map[string]string {
	return map[string]string{"scope": m.Name}
}

type subordinateModel struct {
	entity.Catalog
	entity.Owned
	SiblingID *id.ID `db:"sibling_id" json:"siblingId,omitempty" meta:"ref:sub_sibling"`
}

func (subordinateModel) EntityDefinition() entity.Definition { return _subModel }

type subordinateSibling struct {
	entity.Catalog
	entity.Owned
}

func (subordinateSibling) EntityDefinition() entity.Definition { return _subSibling }

type subordinateTrim struct {
	entity.Catalog
	entity.Owned
}

func (subordinateTrim) EntityDefinition() entity.Definition { return _subTrim }
func (m *subordinateTrim) GetRLSDimensions() map[string]string {
	return map[string]string{"scope": m.Name}
}

type subordinateBadge struct {
	entity.Catalog
	entity.Owned
}

func (subordinateBadge) EntityDefinition() entity.Definition { return _subBadge }

type ownedCatalogModel[T any] interface {
	*T
	entity.CatalogEntity
}

type capturedCatalog[T entity.DefinitionProvider, PT ownedCatalogModel[T]] struct {
	*v1.AutoCatalog[T, PT]
	handler v1.CatalogRouteHandler
	inspect any
}

func (r *capturedCatalog[T, PT]) EntityStruct() any {
	if r.inspect != nil {
		return r.inspect
	}
	return r.AutoCatalog.EntityStruct()
}

func (r *capturedCatalog[T, PT]) Build(deps v1.CatalogDeps) v1.CatalogRouteHandler {
	r.handler = r.AutoCatalog.Build(deps)
	return r.handler
}

func captureCatalog[T entity.DefinitionProvider, PT ownedCatalogModel[T]](label string) *capturedCatalog[T, PT] {
	return &capturedCatalog[T, PT]{AutoCatalog: v1.Catalog[T, PT](metadata.Presentation{Singular: label, Plural: label})}
}

type subordinateFixture struct {
	t              *testing.T
	db             *testsupport.SecurityTenant
	ctx            context.Context
	registry       *metadata.Registry
	router         *gin.Engine
	makes          *domain.CatalogService[*subordinateMake]
	models         *domain.CatalogService[*subordinateModel]
	trims          *domain.CatalogService[*subordinateTrim]
	badges         *domain.CatalogService[*subordinateBadge]
	modelExtension *v1.Extension[subordinateModel, subordinateModelExtra, *subordinateModel]
}

func newSubordinateFixture(t *testing.T, reverseReference bool) *subordinateFixture {
	t.Helper()
	db := testsupport.NewSecurityTenants(t)[0]
	f := &subordinateFixture{t: t, db: db}
	for _, spec := range []struct {
		def   entity.Definition
		extra string
	}{
		{_subMake, ", default_model_id UUID"}, {_subSibling, ""},
		{_subModel, ", sibling_id UUID REFERENCES cat_sub_siblings(id)"}, {_subBadge, ""}, {_subTrim, ""},
	} {
		def, columns := spec.def, spec.extra
		index := "code"
		if def.Owner != "" {
			owner := _subMake.Table
			if def.Owner == _subModel.Key {
				owner = _subModel.Table
			}
			columns += " , owner_id UUID NOT NULL REFERENCES " + owner + "(id)"
			index = "owner_id, code"
		}
		_, err := db.Pool.Exec(t.Context(), fmt.Sprintf(`
			CREATE TABLE %[1]s (
				id UUID PRIMARY KEY, code TEXT NOT NULL, name TEXT NOT NULL, deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
				version INT NOT NULL DEFAULT 1, attributes JSONB NOT NULL DEFAULT '{}', created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
				updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), _txid BIGINT, _deleted_at TIMESTAMPTZ,
				is_folder BOOLEAN NOT NULL DEFAULT FALSE, parent_id UUID %[2]s
			);
			CREATE UNIQUE INDEX uq_%[1]s_code ON %[1]s (%[3]s) WHERE NOT deletion_mark;
			CREATE TRIGGER cdc_mark BEFORE UPDATE OF deletion_mark ON %[1]s FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
		`, def.Table, columns, index))
		require.NoError(t, err)
		if def.Owner != "" {
			_, err = db.Pool.Exec(t.Context(), "CREATE INDEX ON "+def.Table+"(owner_id)")
			require.NoError(t, err)
		}
	}
	_, err := db.Pool.Exec(t.Context(), "ALTER TABLE cat_sub_makes ADD FOREIGN KEY (default_model_id) REFERENCES cat_sub_models(id)")
	require.NoError(t, err)
	_, err = db.Pool.Exec(t.Context(), `CREATE TABLE cat_sub_models__review_shop (
		id UUID PRIMARY KEY REFERENCES cat_sub_models(id) ON DELETE CASCADE,
		finish TEXT NOT NULL DEFAULT ''
	)`)
	require.NoError(t, err)

	poolConfig := db.Pool.Config()
	poolConfig.ConnConfig.Tracer = subordinateQueryTracer{}
	traced, err := pgxpool.NewWithConfig(t.Context(), poolConfig)
	require.NoError(t, err)
	t.Cleanup(traced.Close)
	db.Tx = postgres.NewTxManagerFromRawPool(traced)

	reg := v1.NewFactoryRegistry()
	makes := captureCatalog[subordinateMake]("Марка")
	if !reverseReference {
		makes.inspect = subordinateMakeWithoutReverse{}
	}
	makes.Configure(func(s *domain.CatalogService[*subordinateMake]) { f.makes = s })
	models := captureCatalog[subordinateModel]("Модель")
	models.Service(func(deps v1.CatalogDeps) *domain.CatalogService[*subordinateModel] {
		base := catalog_repo.NewCatalogRepoForDefinition(_subModel, postgres.ExtractDBColumns[subordinateModel](), func() *subordinateModel { return new(subordinateModel) })
		f.models = domain.NewCatalogService(domain.CatalogServiceConfig[*subordinateModel]{
			Definition: &_subModel, Repo: &subordinateLockedRepo{base}, Numerator: deps.Numerator,
		})
		return f.models
	})
	trims := captureCatalog[subordinateTrim]("Комплектация")
	trims.Service(func(deps v1.CatalogDeps) *domain.CatalogService[*subordinateTrim] {
		def := _subTrim
		repo := catalog_repo.NewCatalogRepoForDefinition(def, postgres.ExtractDBColumns[subordinateTrim](), func() *subordinateTrim { return new(subordinateTrim) })
		f.trims = domain.NewCatalogService(domain.CatalogServiceConfig[*subordinateTrim]{Definition: &def, Repo: repo, Numerator: deps.Numerator})
		return f.trims
	})
	badges := &explicitBadgeRegistration{fixture: f}
	siblings := captureCatalog[subordinateSibling]("Второй тип при марке")
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerBase, Name: "review_base"}, func(reg *v1.FactoryRegistry) {
		for _, r := range []v1.CatalogRegistration{models, trims, makes, badges, siblings} {
			reg.RegisterCatalog(r)
		}
	})
	f.modelExtension = v1.Extend[subordinateModel, subordinateModelExtra]("review_shop", "Отделка")
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerAddOn, Name: "review_shop"}, func(reg *v1.FactoryRegistry) {
		reg.RegisterExtension(f.modelExtension)
	})
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	capture := &captureExtensionMetadata{}
	cfg := v1test.RouterConfig(reg, capture)
	cfg.Numerator = infranumerator.New()
	cfg.PolicyEngine = engine
	v1.NewRouter(cfg)
	f.registry = capture.registry

	actor := appctx.UserContext{UserID: id.New().String(), IsAdmin: true}
	_, err = db.Pool.Exec(t.Context(), "INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'subordinate@example.test','fixture')", actor.UserID)
	require.NoError(t, err)
	reader := postgres.NewAuthorizedReadService(f.registry, engine)
	f.ctx = readaccess.WithService(db.Context(actor), reader)
	f.router = gin.New()
	f.router.Use(func(c *gin.Context) {
		user := appctx.GetUser(c.Request.Context())
		granted := make(map[string]struct{}, len(user.Permissions))
		for _, permission := range user.Permissions {
			granted[permission] = struct{}{}
		}
		c.Set("permissions_set", granted)
		c.Next()
	}, middleware.ErrorHandler())
	for _, entry := range []struct {
		def     entity.Definition
		handler v1.CatalogRouteHandler
	}{
		{_subMake, makes.handler}, {_subModel, models.handler}, {_subSibling, siblings.handler},
		{_subTrim, trims.handler}, {_subBadge, badges.handler},
	} {
		v1.RegisterCatalogRoutes(f.router.Group(catalogPath(entry.def)), entry.handler, entry.def.Permission())
	}
	return f
}

func catalogPath(def entity.Definition) string { return "/catalog/" + def.Route }

func (f *subordinateFixture) call(ctx context.Context, method, path string, body any) *httptest.ResponseRecorder {
	if raw, ok := body.(string); ok {
		return optionRequest(f.router, ctx, method, path, raw)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return optionRequest(f.router, ctx, method, path, string(payload))
}

type subordinateRecord struct {
	ID      id.ID  `json:"id"`
	OwnerID id.ID  `json:"ownerId"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Version int    `json:"version"`
	Marked  bool   `json:"deletionMark"`
}

func (f *subordinateFixture) create(def entity.Definition, code, name string, owner id.ID) subordinateRecord {
	f.t.Helper()
	data := map[string]any{"name": name, "code": code}
	if def.Owner != "" {
		data["ownerId"] = owner
	}
	return optionResponse[subordinateRecord](f.t, f.call(f.ctx, "POST", catalogPath(def), data), 201)
}

func (f *subordinateFixture) state(def entity.Definition, uid id.ID) subordinateRecord {
	f.t.Helper()
	return optionResponse[subordinateRecord](f.t, f.call(f.ctx, "GET", catalogPath(def)+"/"+uid.String(), nil), 200)
}

func (f *subordinateFixture) mark(ctx context.Context, def entity.Definition, uid id.ID, marked bool) *httptest.ResponseRecorder {
	return f.call(ctx, "POST", catalogPath(def)+"/"+uid.String()+"/deletion-mark", map[string]bool{"marked": marked})
}

func (f *subordinateFixture) update(ctx context.Context, def entity.Definition, record subordinateRecord, owner id.ID) *httptest.ResponseRecorder {
	return f.call(ctx, "PUT", catalogPath(def)+"/"+record.ID.String(), map[string]any{
		"code": record.Code, "name": record.Name, "ownerId": owner, "version": record.Version,
	})
}

func (f *subordinateFixture) user(permissions ...string) context.Context {
	user := *appctx.GetUser(f.ctx)
	user.IsAdmin = false
	user.Permissions = slices.Clone(permissions)
	return appctx.WithUser(f.ctx, &user)
}

func subordinateFailure(t *testing.T, rec *httptest.ResponseRecorder, status int, code, field string) map[string]any {
	t.Helper()
	body := optionFailure(t, rec, status, code)
	if field != "" {
		require.Equal(t, field, body["details"].(map[string]any)["field"])
	}
	return body
}

func TestSubordinateCatalogWrites(t *testing.T) {

	f := newSubordinateFixture(t, false)
	first := f.create(_subMake, "A", "Разрешённая марка", id.Nil())
	second := f.create(_subMake, "B", "Другая марка", id.Nil())
	model := f.create(_subModel, "X", "Первая модель", first.ID)
	other := f.create(_subModel, "X", "Вторая модель", second.ID)
	trim := f.create(_subTrim, "T", "Комплектация", model.ID)
	modelPath := catalogPath(_subModel)
	t.Run("required_owner_on_create_and_update", func(t *testing.T) {
		for _, suffix := range []string{"", `,"ownerId":null`, `,"ownerId":""`, `,"ownerId":"00000000-0000-0000-0000-000000000000"`} {
			body := fmt.Sprintf(`{"name":"Новая","code":"Y"%s}`, suffix)
			subordinateFailure(t, f.call(f.ctx, "POST", modelPath, body), 400, apperror.CodeValidation, "ownerId")
			body = fmt.Sprintf(`{"name":"Изменённая","version":%d%s}`, model.Version, suffix)
			subordinateFailure(t, f.call(f.ctx, "PUT", modelPath+"/"+model.ID.String(), body), 400, apperror.CodeValidation, "ownerId")
		}
	})
	t.Run("unavailable_or_marked_owner", func(t *testing.T) {
		folder := optionResponse[subordinateRecord](t, f.call(f.ctx, "POST", catalogPath(_subMake), map[string]any{
			"name": "Группа", "code": "F", "isFolder": true,
		}), 201)
		create := func(ctx context.Context, owner id.ID) *httptest.ResponseRecorder {
			return f.call(ctx, "POST", modelPath, map[string]any{"code": "Y", "name": "Проверка", "ownerId": owner})
		}
		want := subordinateFailure(t, create(f.ctx, id.New()), 422, "INVALID_OWNER", "ownerId")
		require.Equal(t, want, subordinateFailure(t, create(f.ctx, folder.ID), 422, "INVALID_OWNER", "ownerId"))
		user := f.user("catalog:sub_make:read", "catalog:sub_model:create")
		restricted := security.WithDataScope(user, &security.DataScope{Dimensions: map[string][]string{"scope": {first.Name}}})
		require.Equal(t, want, subordinateFailure(t, create(restricted, second.ID), 422, "INVALID_OWNER", "ownerId"))
		require.Equal(t, want, subordinateFailure(t, create(f.user("catalog:sub_model:create"), first.ID), 422, "INVALID_OWNER", "ownerId"))
		require.Equal(t, 200, f.mark(f.ctx, _subMake, second.ID, true).Code)
		subordinateFailure(t, create(f.ctx, second.ID), 422, "OWNER_DELETION_MARKED", "ownerId")
		_, err := f.db.Pool.Exec(t.Context(), "UPDATE cat_sub_models SET deletion_mark = false WHERE id = $1", other.ID)
		require.NoError(t, err)
		other = f.state(_subModel, other.ID)
		other = optionResponse[subordinateRecord](t, f.update(f.ctx, _subModel, other, second.ID), 200)
		require.False(t, other.Marked)
		require.Equal(t, second.ID, other.OwnerID)
		require.Equal(t, 200, f.mark(f.ctx, _subMake, second.ID, false).Code)
	})
	t.Run("find_references", func(t *testing.T) {
		refs, err := postgres.NewRefFinderRepo(f.registry).FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: _subMake.Name, EntityID: first.ID})
		require.NoError(t, err)
		require.Len(t, refs, 1)
		require.Equal(t, model.ID, refs[0].SourceID)
		require.Equal(t, _subModel.Name, refs[0].SourceEntityName)
		require.Equal(t, "catalog", refs[0].SourceEntityType)
		require.Equal(t, "ownerId", refs[0].SourceField)
	})
	t.Run("code_series_transfer_and_filters", func(t *testing.T) {
		for _, record := range []subordinateRecord{model, other} {
			found, err := f.models.GetByOwnerCode(f.ctx, record.OwnerID, record.Code)
			require.NoError(t, err)
			require.Equal(t, record.ID, found.ID)
		}
		_, err := f.models.GetByCode(f.ctx, "X")
		require.ErrorContains(t, err, "Код неоднозначен без владельца")
		subordinateFailure(t, f.call(f.ctx, "POST", modelPath, map[string]any{"name": "Дубликат", "code": "X", "ownerId": first.ID}), 409, apperror.CodeConflict, "code")
		subordinateFailure(t, f.update(f.ctx, _subModel, model, second.ID), 409, apperror.CodeConflict, "code")
		require.Equal(t, first.ID, f.state(_subModel, model.ID).OwnerID)

		firstAuto := f.create(_subModel, "", "Первый серийный код", first.ID)
		secondAuto := f.create(_subModel, "", "Второй серийный код", second.ID)
		require.NotEqual(t, firstAuto.Code, secondAuto.Code)
		cfg := infranumerator.New()
		var candidate string
		rollback := fmt.Errorf("peek next number")
		err = f.db.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
			var err error
			candidate, err = cfg.GetNextNumber(ctx, numerator.CatalogSeries(_subModel.CodeSeries()), time.Time{})
			if err != nil {
				return err
			}
			return rollback
		})
		require.ErrorIs(t, err, rollback)
		manual := f.create(_subModel, candidate, "Занятый следующий код", first.ID)
		nextAuto := f.create(_subModel, "", "Следующий свободный код", first.ID)
		require.NotEqual(t, candidate, nextAuto.Code)

		third := f.create(_subMake, "C", "Новый владелец", id.Nil())
		moved := optionResponse[subordinateRecord](t, f.update(f.ctx, _subModel, model, third.ID), 200)
		require.Equal(t, third.ID, moved.OwnerID)
		require.Equal(t, model.ID, f.state(_subTrim, trim.ID).OwnerID)

		for _, test := range []struct {
			operator string
			value    any
		}{{"eq", third.ID}, {"in", []id.ID{third.ID}}, {"null", nil}, {"not_null", nil}} {
			filter, err := json.Marshal([]map[string]any{{"field": "ownerId", "operator": test.operator, "value": test.value}})
			require.NoError(t, err)
			out := optionResponse[struct {
				Items []subordinateRecord `json:"items"`
			}](t, f.call(f.ctx, "GET", modelPath+"?filter="+url.QueryEscape(string(filter)), nil), 200)
			suggestions := optionResponse[struct {
				Items []subordinateRecord `json:"items"`
			}](t, f.call(f.ctx, "GET", modelPath+"/lookup?filter="+url.QueryEscape(string(filter)), nil), 200)
			require.Len(t, suggestions.Items, len(out.Items))
			for i, row := range suggestions.Items {
				require.Equal(t, out.Items[i].ID, row.ID)
			}
			switch test.operator {
			case "null":
				require.Empty(t, out.Items)
			case "not_null":
				require.ElementsMatch(t, []subordinateRecord{moved, other, firstAuto, secondAuto, manual, nextAuto}, out.Items)
			default:
				require.Equal(t, []subordinateRecord{moved}, out.Items)
			}
		}
	})
	testSubordinateWriteRaces(t, f)
	testSubordinateWriteReview(t, f)
}

type subordinateBranchItem struct {
	def    entity.Definition
	record subordinateRecord
}

func (f *subordinateFixture) branch(prefix string) []subordinateBranchItem {
	makeItem := f.create(_subMake, prefix, prefix, id.Nil())
	model := f.create(_subModel, "M", "Модель", makeItem.ID)
	return []subordinateBranchItem{
		{_subMake, makeItem}, {_subModel, model},
		{_subTrim, f.create(_subTrim, "T", "Закрытая", model.ID)},
		{_subBadge, f.create(_subBadge, "B", "Доступная", model.ID)},
	}
}

type subordinateSnapshot struct {
	Record subordinateRecord
	Marks  []string
}

func (f *subordinateFixture) snapshot(branch []subordinateBranchItem) []subordinateSnapshot {
	f.t.Helper()
	out := make([]subordinateSnapshot, 0, len(branch))
	for _, item := range branch {
		rows, err := f.db.Pool.Query(f.t.Context(), `
			SELECT event_type || ':' || (details->>'version')
			FROM sys_event_log WHERE entity_id = $1 AND event_type IN ('catalog.set_deletion_mark', 'catalog.clear_deletion_mark')
			ORDER BY (details->>'version')::int`, item.record.ID)
		require.NoError(f.t, err)
		marks, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(f.t, err)
		out = append(out, subordinateSnapshot{Record: f.state(item.def, item.record.ID), Marks: marks})
	}
	return out
}

func (f *subordinateFixture) assertBranchTransition(branch []subordinateBranchItem, before []subordinateSnapshot, marked bool) {
	f.t.Helper()
	expected := slices.Clone(before)
	for i, entry := range expected {
		if entry.Record.Marked == marked {
			continue
		}
		entry.Record.Marked = marked
		entry.Record.Version++
		event := "catalog.clear_deletion_mark"
		if marked {
			event = "catalog.set_deletion_mark"
		}
		entry.Marks = append(slices.Clone(entry.Marks), fmt.Sprintf("%s:%d", event, entry.Record.Version))
		expected[i] = entry
	}
	require.Equal(f.t, expected, f.snapshot(branch))
}

func subordinateRule(def entity.Definition, action, expression string) *security_profile.PolicyRule {
	return &security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{action},
		Expression: expression, Effect: security_profile.EffectDeny, Enabled: true}
}

func TestSubordinateCatalogDeletionMark(t *testing.T) {
	f := newSubordinateFixture(t, false)
	t.Run("set_clear_noop_and_ownership_order", func(t *testing.T) {
		f := newSubordinateFixture(t, true)
		branch := f.branch("cascade")
		root, model, trim := branch[0].record.ID, branch[1].record.ID, branch[2].record.ID
		_, err := f.db.Pool.Exec(t.Context(), "UPDATE cat_sub_makes SET default_model_id = $1 WHERE id = $2", model, root)
		require.NoError(t, err)
		require.Equal(t, 200, f.mark(f.ctx, _subTrim, trim, true).Code)
		for _, marked := range []bool{true, true, false} {
			before := f.snapshot(branch)
			rec := f.mark(f.ctx, _subMake, root, marked)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			f.assertBranchTransition(branch, before, marked)
		}
		require.Equal(t, 200, f.mark(f.ctx, _subModel, model, true).Code)
		// A stored mixed branch can also originate from earlier direct changes.
		_, err = f.db.Pool.Exec(t.Context(), "UPDATE cat_sub_trims SET deletion_mark = false WHERE id = $1", trim)
		require.NoError(t, err)
		before := f.snapshot(branch)
		require.True(t, before[1].Record.Marked)
		require.False(t, before[2].Record.Marked)
		require.Equal(t, 200, f.mark(f.ctx, _subMake, root, true).Code)
		f.assertBranchTransition(branch, before, true)
	})
	t.Run("rbac_rls_cel_and_unchanged_root", func(t *testing.T) {
		branch := f.branch("access")
		root := branch[0].record.ID
		grants := []string{"catalog:sub_make:delete", "catalog:sub_model:delete", "catalog:sub_badge:delete"}
		all := f.user(append(slices.Clone(grants), "catalog:sub_trim:delete")...)
		restricted := []context.Context{
			f.user(grants...),
			security.WithDataScope(all, &security.DataScope{EntityDimensions: map[string]map[string][]string{
				_subTrim.Key: {"scope": {"Разрешённая"}},
			}}),
			security.WithPolicyRules(all, []security.PolicyRule{subordinateRule(_subTrim, "delete", "doc.name == 'Закрытая'")}),
		}
		for _, marked := range []bool{true, false} {
			before := f.snapshot(branch)
			for _, ctx := range restricted {
				response := subordinateFailure(t, f.mark(ctx, _subMake, root, marked), 403, apperror.CodeForbidden, "")
				require.Empty(t, response["details"])
				for _, item := range branch {
					require.NotContains(t, fmt.Sprint(response), item.record.ID.String())
				}
				require.Equal(t, before, f.snapshot(branch))
			}
			require.Equal(t, 200, f.mark(f.ctx, _subMake, root, marked).Code)
		}
		before := f.snapshot(branch)
		deniedRoot := security.WithPolicyRules(all, []security.PolicyRule{subordinateRule(_subMake, "delete", "true")})
		subordinateFailure(t, f.mark(deniedRoot, _subMake, root, false), 403, apperror.CodeForbidden, "")
		require.Equal(t, before, f.snapshot(branch))
	})
	t.Run("custom_service_hook_rollback", func(t *testing.T) {
		branch := f.branch("hook")
		root, trim := branch[0].record.ID, branch[2].record.ID
		require.Equal(t, 200, f.mark(f.ctx, _subMake, root, true).Code)
		hookCalls := 0
		f.trims.Hooks().On(domain.TransactionClearDeletionMark, func(_ context.Context, item *subordinateTrim) error {
			if item.ID != trim {
				return nil
			}
			hookCalls++
			return apperror.NewBusinessRule("TRIM_HOOK", "Проверка отката")
		})
		before := f.snapshot(branch)
		subordinateFailure(t, f.mark(f.ctx, _subMake, root, false), 422, "TRIM_HOOK", "")
		require.Equal(t, 1, hookCalls)
		require.Equal(t, before, f.snapshot(branch))
	})
	t.Run("restore_conflicting_code", func(t *testing.T) {
		branch := f.branch("code-restore")
		root, target := branch[0].record.ID, branch[2].record
		require.Equal(t, 200, f.mark(f.ctx, _subTrim, target.ID, true).Code)
		replacement := f.create(_subTrim, target.Code, "Повторная выдача", target.OwnerID)
		branch = append(branch, subordinateBranchItem{_subTrim, replacement})
		require.Equal(t, 200, f.mark(f.ctx, _subMake, root, true).Code)
		before := f.snapshot(branch)
		subordinateFailure(t, f.mark(f.ctx, _subMake, root, false), 409, apperror.CodeConflict, "code")
		require.Equal(t, before, f.snapshot(branch))
	})
	t.Run("restore_conflicting_root_code", func(t *testing.T) {
		branch := f.branch("root-code")
		root := branch[0].record
		require.Equal(t, 200, f.mark(f.ctx, _subMake, root.ID, true).Code)
		replacement := f.create(_subMake, root.Code, "Повторная выдача кода марки", id.Nil())
		branch = append(branch, subordinateBranchItem{_subMake, replacement})
		before := f.snapshot(branch)
		subordinateFailure(t, f.mark(f.ctx, _subMake, root.ID, false), 409, apperror.CodeConflict, "code")
		require.Equal(t, before, f.snapshot(branch))
	})
	t.Run("delete_marked_and_live_reference", func(t *testing.T) {
		branch := f.branch("delete")
		root := branch[0].record.ID
		repo := postgres.NewMarkedObjectsRepo(f.registry, nil)
		_, err := f.db.Pool.Exec(t.Context(), "UPDATE cat_sub_makes SET deletion_mark = true WHERE id = $1", root)
		require.NoError(t, err)
		var refs []domain.MarkedObjectRef
		for _, item := range branch {
			refs = append(refs, domain.MarkedObjectRef{EntityName: item.def.Name, EntityID: item.record.ID})
		}
		plan, err := repo.PlanDeletion(f.ctx, refs[:1])
		require.NoError(t, err)
		index := slices.IndexFunc(plan.Items, func(item domain.MarkedObject) bool { return item.EntityID == root })
		require.NotEqual(t, -1, index)
		require.Equal(t, domain.DeletionBlocked, plan.Items[index].Status)
		require.Equal(t, domain.BlockLiveReference, plan.Items[index].Reason)
		require.Equal(t, 200, f.mark(f.ctx, _subMake, root, true).Code)
		result, err := repo.DeleteMarked(f.ctx, refs)
		require.NoError(t, err)
		require.Equal(t, len(refs), result.Deleted, result)
		require.Zero(t, result.Errors)
	})
	t.Run("new_descendant_from_hook", func(t *testing.T) {
		branch := f.branch("create-in-hook")
		root, model := branch[0].record.ID, branch[1].record.ID
		added := &subordinateBadge{Catalog: entity.NewCatalog("HOOK", "Создано из хука"), Owned: entity.Owned{OwnerID: model}}
		called := 0
		f.makes.Hooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, item *subordinateMake) error {
			if item.ID != root {
				return nil
			}
			called++
			return f.badges.Create(ctx, added)
		})
		before := f.snapshot(branch)
		response := subordinateFailure(t, f.mark(f.ctx, _subMake, root, true), 409, apperror.CodeConcurrentModification, "")
		require.Empty(t, response["details"])
		require.Equal(t, 1, called)
		require.Equal(t, before, f.snapshot(branch))
		_, err := f.badges.GetByID(f.ctx, added.ID)
		require.True(t, apperror.IsNotFound(err), "%v", err)
		var count int
		require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM sys_event_log WHERE entity_id = $1", added.ID).Scan(&count))
		require.Zero(t, count)
	})
	testSubordinateCascadeRaces(t, f)
}

func (f *subordinateFixture) load(ctx context.Context, def entity.Definition, match bool, lines ...string) dto.ImportCatalogResponse {
	f.t.Helper()
	csv := "Owner;Code;Name\n" + strings.Join(lines, "\n") + "\n"
	body := scaffoldImportBody(f.t, csv, map[string]string{"Owner": "ownerId", "Code": "code", "Name": "name"}, match, false)
	return optionResponse[dto.ImportCatalogResponse](f.t, f.call(ctx, "POST", catalogPath(def)+"/import", body), 200)
}

func (f *subordinateFixture) loadWorkbook(def entity.Definition, rows ...[]string) dto.ImportCatalogResponse {
	f.t.Helper()
	workbook := excelize.NewFile()
	defer func() { require.NoError(f.t, workbook.Close()) }()
	sheet := workbook.GetSheetName(0)
	require.NoError(f.t, workbook.SetSheetRow(sheet, "A1", &[]string{"Owner", "Code", "Name"}))
	for i, row := range rows {
		require.NoError(f.t, workbook.SetSheetRow(sheet, fmt.Sprintf("A%d", i+2), &row))
	}
	written, err := workbook.WriteToBuffer()
	require.NoError(f.t, err)
	body := dto.ImportCatalogRequest{FileName: "owners.xlsx", Content: base64.StdEncoding.EncodeToString(written.Bytes()),
		Mapping: map[string]string{"Owner": "ownerId", "Code": "code", "Name": "name"}}
	return optionResponse[dto.ImportCatalogResponse](f.t, f.call(f.ctx, "POST", catalogPath(def)+"/import", body), 200)
}

func TestSubordinateCatalogImport(t *testing.T) {
	f := newSubordinateFixture(t, false)
	first := f.create(_subMake, "A", "Марка А", id.Nil())
	second := f.create(_subMake, "B", "Марка Б", id.Nil())
	third := f.create(_subMake, "C", "Марка В", id.Nil())
	one := f.create(_subModel, "M1", "Одна модель", first.ID)
	two := f.create(_subModel, "M1", "Одна модель", second.ID)
	three := f.create(_subModel, "M1", "Одна модель", third.ID)
	unique := f.create(_subModel, "M2", "Уникальная модель", third.ID)
	testSubordinateImportReview(t, f, first, second, one, two)

	t.Run("uuid_and_match_by_owner_code", func(t *testing.T) {
		req := func(match bool, suffix string) dto.ImportCatalogResponse {
			return f.load(f.ctx, _subTrim, match, one.ID.String()+";T;Первая"+suffix, two.ID.String()+";T;Вторая"+suffix)
		}
		out := req(false, "")
		require.True(t, out.Applied, out)
		require.Equal(t, 2, out.Created)
		storedOne, err := f.trims.GetByOwnerCode(f.ctx, one.ID, "T")
		require.NoError(t, err)
		storedTwo, err := f.trims.GetByOwnerCode(f.ctx, two.ID, "T")
		require.NoError(t, err)
		require.NotEqual(t, storedOne.ID, storedTwo.ID)
		require.Equal(t, one.ID, storedOne.OwnerID)
		require.Equal(t, two.ID, storedTwo.OwnerID)
		out = req(true, " обновлена")
		require.True(t, out.Applied, out)
		require.Equal(t, 2, out.Updated)
		for _, entry := range []struct {
			uid, owner id.ID
			name       string
		}{{storedOne.ID, one.ID, "Первая"}, {storedTwo.ID, two.ID, "Вторая"}} {
			actual := f.state(_subTrim, entry.uid)
			require.Equal(t, entry.owner, actual.OwnerID)
			require.Equal(t, entry.name+" обновлена", actual.Name)
		}
		out = f.load(f.ctx, _subTrim, true, three.ID.String()+";T;Третья")
		require.True(t, out.Applied, out)
		require.Equal(t, 1, out.Created)
	})
	t.Run("lookup_by_code_name_and_cel_visibility", func(t *testing.T) {
		out := f.loadWorkbook(_subTrim, []string{"M2", "U1", "По коду"}, []string{"Уникальная модель", "U2", "По наименованию"})
		require.True(t, out.Applied, out)
		require.Equal(t, 2, out.Created)
		for _, code := range []string{"U1", "U2"} {
			record, err := f.trims.GetByOwnerCode(f.ctx, unique.ID, code)
			require.NoError(t, err)
			require.Equal(t, unique.ID, record.OwnerID)
		}
		for _, value := range []string{"M1", "Одна модель"} {
			out = f.load(f.ctx, _subTrim, false, "M2;ROLLBACK;Первая строка", value+";AMB;Неоднозначная строка")
			require.False(t, out.Applied)
			require.Len(t, out.Errors, 1)
			require.Equal(t, "Owner", out.Errors[0].Column)
			require.Equal(t, "Найдено несколько: укажите ID", out.Errors[0].Message)
			_, err := f.trims.GetByOwnerCode(f.ctx, unique.ID, "ROLLBACK")
			require.True(t, apperror.IsNotFound(err))
		}
		user := f.user("catalog:sub_model:read", "catalog:sub_trim:create", "catalog:sub_trim:update")
		ctx := security.WithPolicyRules(user, []security.PolicyRule{
			subordinateRule(_subModel, "read", "doc.ownerId == '"+first.ID.String()+"'"),
		})
		_, err := f.models.GetByID(ctx, one.ID)
		require.True(t, apperror.IsForbidden(err), "%v", err)
		for _, item := range []subordinateRecord{two, three} {
			_, err = f.models.GetByID(ctx, item.ID)
			require.NoError(t, err)
		}
		out = f.load(ctx, _subTrim, false, "Одна модель;CEL;Неоднозначная строка")
		require.False(t, out.Applied)
		require.Len(t, out.Errors, 1)
		require.Equal(t, "Найдено несколько: укажите ID", out.Errors[0].Message)
	})
	t.Run("invalid_uuid_group_and_empty_owner", func(t *testing.T) {
		folder := optionResponse[subordinateRecord](t, f.call(f.ctx, "POST", catalogPath(_subMake), map[string]any{"name": "Папка", "code": "F", "isFolder": true}), 201)
		user := f.user("catalog:sub_make:read", "catalog:sub_model:create", "catalog:sub_model:update")
		restricted := security.WithDataScope(user, &security.DataScope{Dimensions: map[string][]string{"scope": {first.Name}}})
		out := f.load(restricted, _subModel, false, second.ID.String()+";NEW;Недоступная")
		missing := f.load(restricted, _subModel, false, id.New().String()+";NEW;Несуществующая")
		require.Equal(t, missing.Errors, out.Errors)
		require.False(t, missing.Applied)
		require.False(t, out.Applied)
		require.Len(t, out.Errors, 1)
		require.Equal(t, "Owner", out.Errors[0].Column)
		out = f.load(f.ctx, _subModel, false, folder.ID.String()+";NEW;Группа", ";NEW;Пусто")
		require.False(t, out.Applied)
		require.Len(t, out.Errors, 2)
		require.Equal(t, "INVALID_OWNER", out.Errors[0].Code)
		require.Equal(t, apperror.CodeValidation, out.Errors[1].Code)
	})
	t.Run("marked_owner_updates_by_uuid_code_and_name", func(t *testing.T) {
		_, err := f.db.Pool.Exec(t.Context(), "UPDATE cat_sub_makes SET deletion_mark = true WHERE id = $1", first.ID)
		require.NoError(t, err)
		for i, owner := range []string{first.ID.String(), first.Code, first.Name} {
			name := fmt.Sprintf("Обновление %d", i)
			out := f.load(f.ctx, _subModel, true, owner+";"+one.Code+";"+name)
			require.True(t, out.Applied, out)
			require.Equal(t, 1, out.Updated)
			require.Equal(t, name, f.state(_subModel, one.ID).Name)
		}
		out := f.load(f.ctx, _subModel, true, first.ID.String()+";NEW;Запрет создания")
		require.False(t, out.Applied)
		require.Len(t, out.Errors, 1)
		require.Equal(t, "Owner", out.Errors[0].Column)
		require.Equal(t, "OWNER_DELETION_MARKED", out.Errors[0].Code)
	})
}
