//go:build integration

package v1

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
)

// A document and a register are selected by the fields of the
// objects they refer to, and tell nothing about the ones the reader may not see.
func TestFilterThroughReference(t *testing.T) {
	f := newRecordsFixture(t)
	orgA, orgB, foreign := id.New(), id.New(), id.New()
	rights := []string{"document:pair_doc:read", "register:pair_rates:read", "catalog:pair_cat:read"}
	system := security.WithSystemScope(context.Background())
	_, err := f.db.Pool.Exec(f.ctx, `INSERT INTO cat_pair(id,name,code,parent_id) VALUES ($1,'Чужой','FOREIGN',$2)`, foreign, orgB)
	require.NoError(t, err)
	_, err = f.db.Pool.Exec(f.ctx, `UPDATE cat_pair SET parent_id=$1 WHERE id=$2`, orgA, f.target.ID)
	require.NoError(t, err)
	for number, target := range map[string]*id.ID{"own": &f.target.ID, "foreign": &foreign, "empty": nil} {
		doc := &pairDoc{Document: entity.NewDocument(), OrdinaryID: target}
		doc.Number = number
		require.NoError(t, f.svc.Create(f.ctx, doc))
		if target != nil {
			status, body := f.call(f.as(system, append(rights, "register:pair_rates:update")...), "POST", "/registers/pair_rates/records/changes",
				fmt.Sprintf(`{"record":{"period":"2026-10-10","targetId":%q,"rate":1,"note":%q}}`, target, number))
			require.Equal(t, 204, status, body)
		}
	}
	documents := func(ctx context.Context, field string, operator filter.ComparisonType, value any) ([]string, error) {
		page, err := f.svc.List(ctx, domain.ListFilter{Limit: 10, AdvancedFilters: []filter.Item{{Field: field, Operator: operator, Value: value}}})
		numbers := make([]string, 0, len(page.Items))
		for _, doc := range page.Items {
			numbers = append(numbers, doc.Number)
		}
		return numbers, err
	}
	scope := security.WithDataScope(context.Background(), &security.DataScope{Dimensions: map[string][]string{"organization": {orgA.String()}}})
	rule := &security_profile.PolicyRule{ID: id.New(), EntityName: "pair_cat", Expression: "doc.code == 'FOREIGN'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	for _, tt := range []struct {
		name     string
		limits   context.Context
		operator filter.ComparisonType
		value    any
		want     []string // documents; the register has no record with an empty reference
	}{
		{"equal", system, filter.Equal, "Чужой", []string{"foreign"}},
		{"contains", system, filter.Contains, "уж", []string{"foreign"}},
		{"not equal", system, filter.NotEqual, "Чужой", []string{"own", "empty"}},
		{"empty", system, filter.IsNull, nil, []string{"empty"}},
		{"filled", system, filter.IsNotNull, nil, []string{"own", "foreign"}},
		{"outside the scope", scope, filter.Equal, "Чужой", []string{}},
		{"outside the scope reads as empty", scope, filter.IsNull, nil, []string{"foreign", "empty"}},
		{"denied by a rule", security.WithPolicyRules(system, []security.PolicyRule{rule}), filter.Equal, "Чужой", []string{}},
		{"denied by a rule reads as empty", security.WithPolicyRules(system, []security.PolicyRule{rule}), filter.IsNull, nil, []string{"foreign", "empty"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := f.as(tt.limits, rights...)
			numbers, err := documents(ctx, "ordinary_id.name", tt.operator, tt.value)
			require.NoError(t, err)
			require.ElementsMatch(t, tt.want, numbers)
			records := []string{}
			for _, number := range tt.want {
				if number != "empty" {
					records = append(records, number)
				}
			}
			require.ElementsMatch(t, records, notes(f.page(t, ctx, "pair_rates", filterQuery("target_id.name", string(tt.operator), tt.value))))
		})
	}

	refused := func(status int, ctx context.Context, field string) {
		t.Helper()
		_, err := documents(ctx, "ordinary_id."+field, filter.Equal, "Чужой")
		require.Error(t, err)
		require.Equal(t, status, apperror.GetHTTPStatus(err), err)
		got, body := f.call(ctx, "GET", "/registers/pair_rates/records?"+filterQuery("target_id."+field, "eq", "Чужой"), "")
		require.Equal(t, status, got, body)
	}
	refused(403, f.as(system, rights[:2]...), "name")
	hidden := security.WithFieldPolicies(system, map[string]*security.FieldPolicy{"pair_cat:read": {AllowedFields: []string{"*", "-name"}}})
	refused(403, f.as(hidden, rights...), "name")
	refused(400, f.as(system, rights...), "missing")
	refused(400, f.as(system, rights...), "target")
	refused(400, f.as(system, rights...), "parent_id.name")
	source := security.WithFieldPolicies(system, map[string]*security.FieldPolicy{"pair_doc:read": {AllowedFields: []string{"*", "-ordinary_id"}}})
	_, err = documents(f.as(source, rights...), "ordinary_id.name", filter.Equal, "Чужой")
	require.Equal(t, 403, apperror.GetHTTPStatus(err), "the reference itself is hidden")
}
