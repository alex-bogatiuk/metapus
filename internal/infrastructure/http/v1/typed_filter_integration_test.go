//go:build integration

package v1

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/listview"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

type queryPairs struct {
	*pairFixture
	a, b, c entity.TypedRef
}

func seedPairs(t *testing.T) queryPairs {
	t.Helper()
	f := newPairFixture(t)
	one, two := f.target.ID, id.New()
	a, b, c := f.target, entity.NewTypedRef("PairDoc", two), entity.NewTypedRef("PairCat", two)
	exec := func(query string, args ...any) {
		_, err := f.db.Pool.Exec(f.ctx, query, args...)
		require.NoError(t, err)
	}
	exec("UPDATE cat_pair SET code='0',parent_id=$1", id.New())
	for j, ref := range []entity.TypedRef{a, b, c, {}, {}} {
		key := id.New()
		if j == 0 {
			key = two
		}
		code := fmt.Sprint(j + 1)
		var kind, uid any
		if !ref.IsZero() {
			kind = ref.Type
			uid = ref.ID
		}
		exec(`INSERT INTO doc_pair(id,number,date,posted,posted_version,deletion_mark,version,target_type,target_id) VALUES($1,$2,now(),false,0,false,1,$3,$4)`, key, code, kind, uid)
		catID := id.New()
		if j == 1 {
			catID = two
		}
		exec("INSERT INTO cat_pair(id,name,code,target_type,target_id) VALUES($1,$2,$2,$3,$4)", catID, code, kind, uid)
		for n, r := range [][]entity.TypedRef{nil, {{}}, {{}, a}, {b}, {c}}[j] {
			kind, uid = nil, nil
			if !r.IsZero() {
				kind = r.Type
				uid = r.ID
			}
			exec("INSERT INTO doc_pair__lines VALUES($1,$2,$3,$4,$5)", key, id.New(), n+1, kind, uid)
		}
	}
	exec("update doc_pair set created_at=now(),updated_at=now(),description=''; update cat_pair set created_at=now(),updated_at=now()")
	require.NotEqual(t, one, two)
	return queryPairs{f, a, b, c}
}

const (
	_batch  = "/docs/batch-action-by-filter"
	_export = "/docs/export-list"
)

func (f queryPairs) request(t *testing.T, ctx context.Context, path, order string, items []filter.Item, status int) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(items)
	require.NoError(t, err)
	method := "GET"
	var body []byte
	if path == _export || path == _batch {
		method = "POST"
		data := map[string]any{"filter": items, "orderBy": order}
		if path == _export {
			data["columns"] = []map[string]string{{"key": "number", "label": "Номер"}}
		} else {
			data["action"] = "setDeletionMark"
		}
		body, err = json.Marshal(data)
		require.NoError(t, err)
	} else {
		path += "?filter=" + url.QueryEscape(string(raw))
		if order != "" {
			path += "&orderBy=" + order
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	require.Equal(t, status, w.Code, "%s %s %.500s", path, raw, w.Body.String())
	if status == 400 {
		var result struct {
			Details struct {
				Field string `json:"field"`
			} `json:"details"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		field := order
		if field == "" {
			field = items[0].Field
		}
		require.Equal(t, field, result.Details.Field, w.Body.String())
	}
	return w
}

func (f queryPairs) check(t *testing.T, path string, items []filter.Item, want string) {
	t.Helper()
	w := f.request(t, f.ctx, path, "", items, 200)
	var result struct {
		Items []map[string]any `json:"items"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	key := "number"
	if path == "/cats" {
		key = "code"
	}
	got := ""
	for _, item := range result.Items {
		got += item[key].(string)
	}
	require.ElementsMatch(t, []byte(want), []byte(got), "%s %v", path, items)
}

func TestTypedRefListFilter(t *testing.T) {
	f := seedPairs(t)
	list := []entity.TypedRef{f.a, f.b}
	tests := []struct {
		field string
		op    filter.ComparisonType
		give  any
		want  string
	}{
		{"target", "eq", f.b, "2"}, {"target", "in", list, "12"}, {"target", "neq", f.b, "1345"}, {"target", "nin", list, "345"}, {"target", "null", nil, "45"}, {"target", "not_null", nil, "123"},
		{"target_type", "eq", "PairCat", "13"}, {"target_type", "neq", "PairCat", "245"}, {"target_type", "in", []string{"PairDoc"}, "2"}, {"target_type", "nin", []string{"PairDoc"}, "1345"},
		{"lines.target", "eq", f.a, "3"}, {"lines.target", "neq", f.a, "1245"}, {"lines.target", "in", list, "34"}, {"lines.target", "nin", list, "125"},
		{"lines.target_type", "eq", "PairCat", "35"}, {"lines.target_type", "nin", []string{"PairCat"}, "124"}, {"lines.target", "null", nil, "23"}, {"lines.target", "not_null", nil, "145"},
	}
	t.Run("document", func(t *testing.T) {
		for _, tt := range tests {
			f.check(t, "/docs", []filter.Item{{Field: tt.field, Operator: tt.op, Value: tt.give}}, tt.want)
		}
	})
	t.Run("catalog", func(t *testing.T) {
		for _, tt := range tests[:10] {
			want := tt.want
			if tt.op == "neq" || tt.op == "nin" || tt.op == "null" {
				want += "0"
			}
			f.check(t, "/cats", []filter.Item{{Field: tt.field, Operator: tt.op, Value: tt.give}}, want)
		}
	})
	t.Run("rejects", func(t *testing.T) {
		for _, path := range []string{"/docs", _export, _batch} {
			for _, order := range []string{"target", "target_type", "target_id"} {
				f.request(t, f.ctx, path, order, []filter.Item{}, 400)
			}
			for _, item := range []filter.Item{{Field: "target_id", Operator: "eq", Value: f.a.ID}, {Field: "target", Operator: "eq", Value: "bad"}, {Field: "target", Operator: "eq"}, {Field: "ordinary_id.target", Operator: "eq", Value: f.a}} {
				f.request(t, f.ctx, path, "", []filter.Item{item}, 400)
			}
		}
		var changed int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "select count(*) from doc_pair where version<>1 or deletion_mark").Scan(&changed))
		require.Zero(t, changed)
	})
}

func TestTypedRefListFilterPolicy(t *testing.T) {
	f := seedPairs(t)
	user := appctx.UserContext{UserID: id.New().String(), Permissions: []string{"document:pair_doc:read", "catalog:pair_cat:read", "doc:read", "doc:delete"}}
	ctx := appctx.WithUser(f.ctx, &user)
	ctx = security.WithDataScope(ctx, &security.DataScope{Dimensions: map[string][]string{"organization": {id.New().String()}}})
	policy := func(header, part []string) context.Context {
		return security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"pair_doc:read": {AllowedFields: header, TableParts: map[string][]string{"moreLines": part}}})
	}
	hidden, all := []string{"*", "-target"}, []string{"*"}
	for _, path := range []string{"/docs", _export, _batch} {
		for _, item := range []filter.Item{{Field: "target", Operator: "eq", Value: f.a}, {Field: "target_type", Operator: "eq", Value: f.a.Type}} {
			f.request(t, policy(hidden, all), path, "", []filter.Item{item}, 403)
			for _, prefix := range []string{"moreLines.", "more_lines."} {
				line := item
				line.Field = prefix + item.Field
				f.request(t, policy(all, hidden), path, "", []filter.Item{line}, 403)
			}
		}
		f.request(t, policy([]string{"*", "-basis"}, all), path, "", []filter.Item{{Field: "basis_type", Operator: "eq", Value: "foo"}}, 403)
	}
	w := f.request(t, policy(all, hidden), "/docs", "", []filter.Item{{Field: "target", Operator: "eq", Value: f.a}}, 200)
	var result struct {
		Items []map[string]any `json:"items"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	require.Len(t, result.Items, 1)
	require.Equal(t, map[string]any{"refType": f.a.Type, "refId": f.a.ID.String()}, result.Items[0]["target"])
	require.NotContains(t, result.Items[0], "targetDisplay")

	var org string
	require.NoError(t, f.db.Pool.QueryRow(ctx, "SELECT parent_id::text FROM cat_pair WHERE id=$1", f.a.ID).Scan(&org))
	allowed := security.WithDataScope(policy(all, hidden), &security.DataScope{Dimensions: map[string][]string{"organization": {org}}})
	w = f.request(t, allowed, "/docs", "", []filter.Item{{Field: "target", Operator: "eq", Value: f.a}}, 200)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	require.Len(t, result.Items, 1)
	require.NotEmpty(t, result.Items[0]["targetDisplay"])
}

func TestTypedRefFilterSurfaces(t *testing.T) {
	f := seedPairs(t)
	items := []filter.Item{{Field: "target", Operator: "in", Value: []entity.TypedRef{f.a, f.b}}}
	w := f.request(t, f.ctx, _export, "", items, 200)
	book, err := excelize.OpenReader(w.Body)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, book.Close()) })
	rows, err := book.GetRows(book.GetSheetName(0))
	require.NoError(t, err)
	require.Len(t, rows, 5)
	require.ElementsMatch(t, []string{"1", "2"}, []string{rows[3][0], rows[4][0]})
	f.check(t, "/docs", []filter.Item{
		{Field: "target", Operator: "eq", Value: f.a},
		{Field: "target_type", Operator: "eq", Value: f.a.Type},
	}, "1")
	views := listview.NewService(postgres.NewListViewRepo())
	raw, err := json.Marshal(map[string]any{"target": map[string]any{"operator": "eq", "value": f.a}, "target_type": map[string]any{"operator": "eq", "value": f.a.Type}})
	require.NoError(t, err)
	view := &listview.ListView{ID: id.New(), Name: "Pairs", EntityType: "pair_doc", Visibility: listview.VisibilityPersonal, Config: listview.Config{Filters: raw}}
	require.NoError(t, views.Create(f.ctx, view))
	saved, err := views.GetList(f.ctx, view.EntityType)
	require.NoError(t, err)
	require.Len(t, saved, 1)
	require.JSONEq(t, string(raw), string(saved[0].Config.Filters))
	var restored map[string]filter.Item
	require.NoError(t, json.Unmarshal(saved[0].Config.Filters, &restored))
	filters := make([]filter.Item, 0, len(restored))
	for key, item := range restored {
		item.Field = key
		filters = append(filters, item)
	}
	f.check(t, "/docs", filters, "1")
	f.request(t, f.ctx, _batch, "", items, 200)
	var marked []string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "select array_agg(number order by number) from doc_pair where deletion_mark").Scan(&marked))
	require.Equal(t, []string{"1", "2"}, marked)
}
