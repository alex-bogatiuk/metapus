//go:build integration

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
)

type subordinateModelExtra struct {
	Finish string `db:"finish" json:"finish" meta:"label:Отделка"`
}

type subordinateLockedRepo struct {
	*catalog_repo.BaseCatalogRepo[*subordinateModel]
}

var _ domain.DeletionMarkPreLocker = (*subordinateLockedRepo)(nil)

func (*subordinateLockedRepo) PreLockDeletionMark(ctx context.Context) error {
	return catalog_repo.LockCatalog(ctx, _subSibling)
}

func (r *subordinateLockedRepo) Update(ctx context.Context, item *subordinateModel) error {
	if err := r.PreLockDeletionMark(ctx); err != nil {
		return err
	}
	return r.BaseCatalogRepo.Update(ctx, item)
}

func (r *subordinateLockedRepo) SetDeletionMark(ctx context.Context, uid id.ID, marked bool) error {
	if err := r.PreLockDeletionMark(ctx); err != nil {
		return err
	}
	item, err := r.GetByID(ctx, uid)
	if err != nil {
		return err
	}
	if marked && item.Name == "Запрещено" {
		return apperror.NewBusinessRule("MODEL_IN_USE", "Модель используется")
	}
	return r.BaseCatalogRepo.SetDeletionMark(ctx, uid, marked)
}

type SubordinateBadgeWrite struct {
	Code    string `json:"code"`
	Name    string `json:"name" binding:"required"`
	OwnerID id.ID  `json:"ownerId" binding:"required"`
}

type explicitBadgeUpdate struct {
	SubordinateBadgeWrite
	Version int `json:"version" binding:"required"`
}

type explicitBadgeRegistration struct {
	v1.CatalogRegistrationFor[subordinateBadge, SubordinateBadgeWrite, explicitBadgeUpdate, subordinateRecord]
	fixture *subordinateFixture
	handler v1.CatalogRouteHandler
}

func (r *explicitBadgeRegistration) Build(deps v1.CatalogDeps) v1.CatalogRouteHandler {
	repo := catalog_repo.NewCatalogRepoForDefinition(_subBadge, postgres.ExtractDBColumns[subordinateBadge](), func() *subordinateBadge { return new(subordinateBadge) })
	service := domain.NewCatalogService(domain.CatalogServiceConfig[*subordinateBadge]{
		Definition: &_subBadge, Repo: repo, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine,
	})
	r.fixture.badges = service
	domain.NewEventLogCatalogService(service, _subBadge.Key, deps.EventWriter)
	r.handler = handlers.NewCatalogHandler(deps.BaseHandler, handlers.CatalogHandlerConfig[*subordinateBadge, SubordinateBadgeWrite, explicitBadgeUpdate]{
		Service: service, EntityName: _subBadge.Key,
		MapCreateDTO: func(req SubordinateBadgeWrite) *subordinateBadge {
			return &subordinateBadge{Catalog: entity.NewCatalog(req.Code, req.Name), Owned: entity.Owned{OwnerID: req.OwnerID}}
		},
		MapUpdateDTO: func(req explicitBadgeUpdate, item *subordinateBadge) *subordinateBadge {
			item.Name, item.Code, item.Version = req.Name, req.Code, req.Version
			if !id.IsNil(req.OwnerID) {
				item.OwnerID = req.OwnerID
			}
			return item
		},
		MapToDTO: func(item *subordinateBadge) any {
			return subordinateRecord{ID: item.ID, OwnerID: item.OwnerID, Code: item.Code, Name: item.Name, Version: item.Version, Marked: item.DeletionMark}
		},
	})
	return r.handler
}

func testSubordinateWriteReview(t *testing.T, f *subordinateFixture) {
	t.Helper()
	t.Run("extended_catalog_owner_code", func(t *testing.T) {
		first := f.create(_subMake, "extension-A", "Марка с расширением А", id.Nil())
		second := f.create(_subMake, "extension-B", "Марка с расширением Б", id.Nil())
		create := func(owner id.ID, finish string) subordinateRecord {
			return optionResponse[subordinateRecord](t, f.call(f.ctx, "POST", catalogPath(_subModel), map[string]any{
				"ownerId": owner, "name": finish, "finish": finish,
			}), 201)
		}
		a, b := create(first.ID, "Матовая"), create(second.ID, "Глянцевая")
		require.NotEmpty(t, a.Code)
		require.NotEmpty(t, b.Code)
		require.NotEqual(t, a.Code, b.Code)
		for _, record := range []subordinateRecord{a, b} {
			found, err := f.models.GetByOwnerCode(f.ctx, record.OwnerID, record.Code)
			require.NoError(t, err)
			require.Equal(t, record.ID, found.ID)
			require.Equal(t, record.Name, f.modelExtension.Read(found).Finish)
		}
	})
	t.Run("explicit_dtos_require_owner", func(t *testing.T) {
		branch := f.branch("explicit")
		model, badge := branch[1].record, branch[3].record
		path := catalogPath(_subBadge)
		require.Equal(t, model.ID, badge.OwnerID)
		bundle := (&explicitBadgeRegistration{}).HTTPContracts()
		wire, err := contracts.Generate(bundle.Contracts)
		require.NoError(t, err)
		schemas, err := contracts.GenerateSchemas(bundle.Contracts)
		require.NoError(t, err)
		for _, route := range bundle.Routes {
			name := route.Request
			switch route.Method + " " + route.Path {
			case "POST " + path, "PUT " + path + "/:id":
			case "GET " + path + "/:id":
				name = route.Response
			default:
				continue
			}
			_, fields, found := strings.Cut(string(wire), "export type "+name+" = {")
			require.True(t, found, name)
			fields, _, _ = strings.Cut(fields, "}")
			require.Contains(t, fields, `"ownerId": string`, name)
			_, fields, found = strings.Cut(string(schemas), "export const "+name+"Schema: ")
			require.True(t, found, name)
			fields, _, _ = strings.Cut(fields, "\n}))")
			require.Contains(t, fields, `"ownerId": z.string(),`, name)
		}
		for _, suffix := range []string{"", `,"ownerId":null`, `,"ownerId":""`, `,"ownerId":"00000000-0000-0000-0000-000000000000"`, `,"ownerId":17`} {
			subordinateFailure(t, f.call(f.ctx, "POST", path, `{"code":"EMPTY","name":"Пустой"`+suffix+`}`), 400, apperror.CodeValidation, "ownerId")
			body := fmt.Sprintf(`{"name":"Пустой","version":%d%s}`, badge.Version, suffix)
			subordinateFailure(t, f.call(f.ctx, "PUT", path+"/"+badge.ID.String(), body), 400, apperror.CodeValidation, "ownerId")
		}
		body := fmt.Sprintf(`{"name":"Не сохранять","ownerId":"%s","version":%d,"unknownField":true}`, model.ID, badge.Version)
		for _, req := range []struct{ method, path string }{{"POST", path}, {"PUT", path + "/" + badge.ID.String()}} {
			failure := subordinateFailure(t, f.call(f.ctx, req.method, req.path, body), 400, apperror.CodeValidation, "")
			require.Equal(t, "invalid request body", failure["message"])
			require.Empty(t, failure["details"])
		}
		require.Equal(t, badge, f.state(_subBadge, badge.ID))
		badge.Name = "Сохранённая комплектация"
		edited := optionResponse[subordinateRecord](t, f.update(f.ctx, _subBadge, badge, model.ID), 200)
		require.Equal(t, model.ID, edited.OwnerID)
		require.Equal(t, badge.Name, edited.Name)
		require.Equal(t, edited, f.state(_subBadge, badge.ID))
		require.Equal(t, edited, optionResponse[subordinateRecord](t, f.call(f.ctx, "GET", path+"/"+badge.ID.String(), nil), 200))
	})
	t.Run("owner_filter_fls", func(t *testing.T) {
		branch := f.branch("filter-fls")
		makeItem, model := branch[0].record, branch[1].record
		ctx := security.WithFieldPolicies(f.user("catalog:sub_model:read"), map[string]*security.FieldPolicy{
			_subModel.Key + ":read": {AllowedFields: []string{"*", "-owner_id"}},
		})
		path := catalogPath(_subModel)
		filter := fmt.Sprintf(`[{"field":"ownerId","operator":"eq","value":"%s"}]`, makeItem.ID)
		subordinateFailure(t, f.call(ctx, "GET", path+"?filter="+url.QueryEscape(filter), nil), 403, apperror.CodeForbidden, "owner_id")
		list := optionResponse[struct {
			Items []subordinateRecord `json:"items"`
		}](t, f.call(ctx, "GET", path, nil), 200)
		var found bool
		for _, item := range list.Items {
			require.Equal(t, id.Nil(), item.OwnerID)
			found = found || item.ID == model.ID
		}
		require.True(t, found)
	})
}

func testSubordinateImportReview(t *testing.T, f *subordinateFixture, first, second, one, two subordinateRecord) {
	t.Helper()
	path := catalogPath(_subModel) + "/import"
	t.Run("owner_preview_reference", func(t *testing.T) {
		body := dto.ImportPreviewRequest{FileName: "owners.csv", Content: base64.StdEncoding.EncodeToString([]byte("Марка;Код;Наименование\nA;M;Модель\n"))}
		preview := optionResponse[dto.ImportPreviewResponse](t, f.call(f.ctx, "POST", path+"/preview", body), 200)
		require.Contains(t, preview.Fields, dto.ImportField{Name: "ownerId", Label: "Марка", Required: true, Reference: true})
		require.Contains(t, preview.Columns, dto.ImportColumn{Header: "Марка", Field: "ownerId"})
	})
	t.Run("hidden_uuid_existing_pair_rolls_back_file", func(t *testing.T) {
		grants := f.user("catalog:sub_make:read", "catalog:sub_model:create", "catalog:sub_model:update")
		for _, tt := range []struct {
			name string
			ctx  context.Context
		}{
			{"rls", security.WithDataScope(grants, &security.DataScope{Dimensions: map[string][]string{"scope": {first.Name}}})},
			{"cel", security.WithPolicyRules(grants, []security.PolicyRule{subordinateRule(_subMake, "read", "doc.name == '"+second.Name+"'")})},
		} {
			t.Run(tt.name, func(t *testing.T) {
				out := f.load(tt.ctx, _subModel, true, first.ID.String()+";"+one.Code+";Откатить изменение", second.ID.String()+";"+two.Code+";Скрытая марка")
				require.False(t, out.Applied)
				require.Equal(t, 1, out.Updated)
				require.Len(t, out.Errors, 1)
				require.Equal(t, "Owner", out.Errors[0].Column)
				require.Equal(t, "INVALID_OWNER", out.Errors[0].Code)
				require.Equal(t, one, f.state(_subModel, one.ID))
				require.Equal(t, two, f.state(_subModel, two.ID))
			})
		}
	})
	t.Run("owner_access_checked_on_every_row", func(t *testing.T) {
		for _, lookup := range []string{"uuid", "code", "name"} {
			for _, policy := range []string{"rls", "cel"} {
				t.Run(lookup+"/"+policy, func(t *testing.T) {
					root := f.create(_subMake, "CACHE-"+lookup+"-"+policy, "Открытая "+lookup+" "+policy, id.Nil())
					a := f.create(_subModel, "A", "До первой строки", root.ID)
					b := f.create(_subModel, "B", "До второй строки", root.ID)
					input := map[string]string{"uuid": root.ID.String(), "code": root.Code, "name": root.Name}[lookup]
					ctx := f.user("catalog:sub_make:read", "catalog:sub_model:create", "catalog:sub_model:update")
					if policy == "rls" {
						ctx = security.WithDataScope(ctx, &security.DataScope{Dimensions: map[string][]string{"scope": {root.Name}}})
					} else {
						ctx = security.WithPolicyRules(ctx, []security.PolicyRule{subordinateRule(_subMake, "read", "doc.code != '"+root.Code+"'")})
					}
					firstRow := newSubordinateBarrier()
					defer close(firstRow.release)
					var deadlock atomic.Bool
					ctx = subordinateRaceContext(t, ctx, subordinateSQL("UPDATE "+_subModel.Table), func(ctx context.Context, err error) {
						subordinateSuccess(ctx, err, firstRow)
					}, &deadlock)
					body := subordinateMatchFile(t, input+";A;Первая\n"+input+";B;Вторая", false)
					file := subordinateAsync(func() *httptest.ResponseRecorder { return f.call(ctx, "POST", path, body) })
					select {
					case <-firstRow.arrived:
					case rec := <-file:
						t.Fatalf("загрузка завершилась до первого обновления: %d %s", rec.Code, rec.Body.String())
					}
					column := "name"
					if policy == "cel" {
						column = "code"
					}
					_, err := f.db.Pool.Exec(t.Context(), "UPDATE "+_subMake.Table+" SET "+column+"=$1 WHERE id=$2", "Closed-"+lookup+"-"+policy, root.ID)
					require.NoError(t, err)
					firstRow.release <- struct{}{}
					out := optionResponse[dto.ImportCatalogResponse](t, subordinateWait(t, file), 200)
					require.False(t, out.Applied)
					require.Equal(t, 1, out.Updated)
					require.Len(t, out.Errors, 1)
					require.Equal(t, 3, out.Errors[0].Line)
					require.Equal(t, "Owner", out.Errors[0].Column)
					require.Equal(t, "INVALID_OWNER", out.Errors[0].Code)
					require.Equal(t, a, f.state(_subModel, a.ID))
					require.Equal(t, b, f.state(_subModel, b.ID))
					require.False(t, deadlock.Load())
				})
			}
		}
	})
	t.Run("unknown_and_fls_hidden_owner_lookup", func(t *testing.T) {
		for _, tt := range []struct{ field, input string }{
			{"", "NO-SUCH-CODE"}, {"", "Несуществующая марка"}, {"code", first.Code}, {"name", first.Name},
		} {
			ctx := f.ctx
			if tt.field != "" {
				ctx = security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{
					_subMake.Key + ":read": {AllowedFields: []string{"*", "-" + tt.field}},
				})
			}
			out := f.load(ctx, _subModel, false, tt.input+";LOOKUP;Модель")
			require.False(t, out.Applied)
			require.Len(t, out.Errors, 1)
			require.Equal(t, "Owner", out.Errors[0].Column)
			require.Equal(t, "INVALID_OWNER", out.Errors[0].Code)
		}
	})
	t.Run("match_by_code_owner_fls", func(t *testing.T) {
		ctx := security.WithFieldPolicies(f.user("catalog:sub_make:read", "catalog:sub_model:create", "catalog:sub_model:update"), map[string]*security.FieldPolicy{
			_subModel.Key + ":read": {AllowedFields: []string{"*", "-owner_id"}},
		})
		run := func(code string) dto.ImportCatalogResponse {
			out := optionResponse[dto.ImportCatalogResponse](t, f.call(ctx, "POST", path, subordinateMatchFile(t, first.ID.String()+";"+code+";Модель", true)), 200)
			require.False(t, out.Applied)
			require.True(t, out.DryRun)
			require.Zero(t, out.Created)
			require.Zero(t, out.Updated)
			require.Len(t, out.Errors, 1)
			require.Equal(t, apperror.CodeForbidden, out.Errors[0].Code)
			require.Equal(t, "Owner", out.Errors[0].Column)
			return out
		}
		require.Equal(t, run(one.Code), run("ABSENT"))
		require.Equal(t, one, f.state(_subModel, one.ID))
	})
	t.Run("transfer_between_match_and_update", func(t *testing.T) {
		model := f.create(_subModel, "MATCH-RACE", "До переноса", first.ID)
		var deadlock atomic.Bool
		var lookedUp atomic.Int32
		barrier := newSubordinateBarrier()
		ctx := subordinateRaceContext(t, f.ctx, subordinateSQL("SELECT id FROM cat_sub_models", "owner_id"), func(ctx context.Context, err error) {
			if err == nil && lookedUp.Add(1) == 2 {
				barrier.stop(ctx)
			}
		}, &deadlock)
		rows := strings.Join([]string{first.ID.String() + ";PENDING;Ранняя строка", first.ID.String() + ";" + model.Code + ";Запоздавший файл"}, "\n")
		body := subordinateMatchFile(t, rows, false)
		pending := subordinateAsync(func() *httptest.ResponseRecorder { return f.call(ctx, "POST", path, body) })
		subordinateWait(t, barrier.arrived)
		moved := optionResponse[subordinateRecord](t, f.update(f.ctx, _subModel, model, second.ID), 200)
		close(barrier.release)
		out := optionResponse[dto.ImportCatalogResponse](t, subordinateWait(t, pending), 200)
		require.False(t, out.Applied)
		require.Equal(t, 1, out.Created)
		require.Len(t, out.Errors, 1)
		require.Equal(t, apperror.CodeConcurrentModification, out.Errors[0].Code)
		require.Equal(t, "Code", out.Errors[0].Column)
		require.Equal(t, moved, f.state(_subModel, model.ID))
		_, err := f.models.GetByOwnerCode(f.ctx, first.ID, "PENDING")
		require.True(t, apperror.IsNotFound(err), "%v", err)
		require.False(t, deadlock.Load())
	})
	t.Run("mark_and_reissue_code_between_match_and_update", func(t *testing.T) {
		model := f.create(_subModel, "MARK-RACE", "До пометки", first.ID)
		var deadlock atomic.Bool
		var lookedUp atomic.Int32
		barrier := newSubordinateBarrier()
		defer close(barrier.release)
		ctx := subordinateRaceContext(t, f.ctx, subordinateSQL("SELECT id FROM cat_sub_models", "owner_id"), func(ctx context.Context, err error) {
			if err == nil && lookedUp.Add(1) == 2 {
				barrier.stop(ctx)
			}
		}, &deadlock)
		rows := first.ID.String() + ";BEFORE-MARK-RACE;Откатить создание\n" + first.ID.String() + ";" + model.Code + ";Запоздавший файл"
		body := subordinateMatchFile(t, rows, false)
		file := subordinateAsync(func() *httptest.ResponseRecorder { return f.call(ctx, "POST", path, body) })
		subordinateWait(t, barrier.arrived)
		require.Equal(t, 200, f.mark(f.ctx, _subModel, model.ID, true).Code)
		marked := f.state(_subModel, model.ID)
		require.True(t, marked.Marked)
		replacement := f.create(_subModel, model.Code, "Новая модель", first.ID)
		require.NotEqual(t, marked.ID, replacement.ID)
		barrier.release <- struct{}{}
		out := optionResponse[dto.ImportCatalogResponse](t, subordinateWait(t, file), 200)
		require.False(t, out.Applied)
		require.Equal(t, 1, out.Created)
		require.Len(t, out.Errors, 1)
		require.Equal(t, 3, out.Errors[0].Line)
		require.Equal(t, apperror.CodeConcurrentModification, out.Errors[0].Code)
		require.Equal(t, "Code", out.Errors[0].Column)
		_, err := f.models.GetByOwnerCode(f.ctx, first.ID, "BEFORE-MARK-RACE")
		require.True(t, apperror.IsNotFound(err), "%v", err)
		require.Equal(t, marked, f.state(_subModel, marked.ID))
		require.Equal(t, replacement, f.state(_subModel, replacement.ID))
		require.False(t, deadlock.Load())
	})
}

func subordinateMatchFile(t *testing.T, rows string, dryRun bool) string {
	t.Helper()
	return scaffoldImportBody(t, "Owner;Code;Name\n"+rows+"\n", map[string]string{"Owner": "ownerId", "Code": "code", "Name": "name"}, true, dryRun)
}
