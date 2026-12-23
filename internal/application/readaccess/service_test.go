package readaccess_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/stretchr/testify/require"
)

type registry struct{}

func (registry) Definition(key string) (readaccess.Definition, bool) {
	return readaccess.Definition{Key: "entry", Permission: "entry:read", Fields: []readaccess.Field{{Name: "code", Column: "code"}, {Name: "name", Column: "name"}}}, key == "entry"
}

type repository struct {
	read func(readaccess.Query) ([]readaccess.Record, error)
}

func (r repository) Read(_ context.Context, _ readaccess.Definition, q readaccess.Query) ([]readaccess.Record, error) {
	return r.read(q)
}

type entry struct {
	Code string `json:"code" db:"code"`
	Name string `json:"name" db:"name"`
}

func readerContext() context.Context {
	return appctx.WithUser(security.WithSystemScope(context.Background()), &appctx.UserContext{UserID: id.New().String(), Permissions: []string{"entry:read"}})
}
func deny(expression string) security.PolicyRule {
	return &security_profile.PolicyRule{ID: id.New(), EntityName: "entry", Expression: expression, Actions: []string{"read"}, Effect: "deny", Enabled: true}
}

func TestSearchContinuesPastDeniedCandidateBatch(t *testing.T) {
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	calls := 0
	last := id.New()
	repo := repository{read: func(q readaccess.Query) ([]readaccess.Record, error) {
		calls++
		require.Equal(t, []string{"code"}, q.SearchColumns)
		require.Equal(t, []string{"code"}, q.ResponseColumns)
		require.Equal(t, map[string]bool{"code": true}, q.PolicyColumns)
		if calls == 1 {
			result := make([]readaccess.Record, 100)
			for i := range result {
				result[i] = readaccess.Record{ID: last, Entity: &entry{Code: "blocked"}, Fields: map[string]any{"code": "blocked"}}
			}
			return result, nil
		}
		require.Equal(t, last, q.After)
		return []readaccess.Record{{ID: id.New(), Entity: &entry{Code: "visible", Name: "private"}, Fields: map[string]any{"code": "visible", "name": "private"}}}, nil
	}}
	ctx := security.WithFieldPolicies(readerContext(), map[string]*security.FieldPolicy{"entry:read": {AllowedFields: []string{"code"}}})
	ctx = security.WithPolicyRules(ctx, []security.PolicyRule{deny("doc.code == 'blocked'")})
	groups, err := readaccess.New(registry{}, repo, engine).SearchEntities(ctx, []readaccess.SearchTarget{
		{Key: "entry", SearchColumns: []string{"code", "name"}, DisplayColumns: []string{"name", "code"}},
		{Key: "unknown", SearchColumns: []string{"code"}, DisplayColumns: []string{"code"}},
	}, "needle", 1)
	require.NoError(t, err)
	require.Len(t, groups, 2)
	require.Empty(t, groups[1])
	rows := groups[0]
	require.Len(t, rows, 1)
	require.Equal(t, 2, calls)
	require.Equal(t, map[string]any{"code": "visible"}, rows[0].Fields)
}

func TestUnavailablePolicyProjectionDoesNotExecuteSQL(t *testing.T) {
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	repo := repository{read: func(readaccess.Query) ([]readaccess.Record, error) { t.Fatal("SQL must not execute"); return nil, nil }}
	for _, expr := range []string{"doc.lines.size() == 0", "doc[user.id] == 'x'", "doc == {}", "doc['absent'] == null", "doc.name =="} {
		t.Run(expr, func(t *testing.T) {
			ctx := security.WithPolicyRules(readerContext(), []security.PolicyRule{deny(expr)})
			rows, err := readaccess.New(registry{}, repo, engine).ReadIDs(ctx, "entry", []id.ID{id.New()})
			require.NoError(t, err)
			require.Empty(t, rows)
		})
	}
}

func TestReadDeduplicatesAndPropagatesRepositoryErrors(t *testing.T) {
	failure := errors.New("storage unavailable")
	uid := id.New()
	repo := repository{read: func(q readaccess.Query) ([]readaccess.Record, error) {
		require.Equal(t, []id.ID{uid}, q.IDs)
		return nil, failure
	}}
	_, err := readaccess.New(registry{}, repo, nil).ReadIDs(readerContext(), "entry", []id.ID{uid, id.Nil(), uid})
	require.ErrorIs(t, err, failure)
	require.Contains(t, fmt.Sprint(err), "authorized read entry")
}
