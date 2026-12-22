package filter

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
)

func TestTypedRefConditions(t *testing.T) {
	a, b := entity.NewTypedRef("A", id.New()), entity.NewTypedRef("B", id.New())
	names := []string{"A", "B"}
	fields := map[string]filter.FieldSpec{"target": {Kind: filter.TypedRefValue, AllowedTypes: names}, "target_type": {Kind: filter.RefTypeValue, AllowedTypes: names}, "bad": {}, "unbound": {Kind: filter.TypedRefValue}, "price": {Kind: filter.MoneyValue}, "qty": {Kind: filter.QuantityValue}, "raw": {Kind: filter.RawAmountValue}}
	tp := filter.TablePartInfo{TableName: "lines", ForeignKey: "owner", Fields: fields}
	tests := []struct {
		col  string
		op   filter.ComparisonType
		give any
		want string
		args []any
	}{
		{"target", "eq", a, "(target_type, target_id) = (?, ?)", []any{"A", a.ID}},
		{"target", "in", []entity.TypedRef{a, b}, "(target_type, target_id) IN ((?, ?), (?, ?))", []any{"A", a.ID, "B", b.ID}},
		{"target_type", "eq", "A", "target_type = ?", []any{"A"}},
		{"target_type", "in", names, "target_type = ANY(?)", []any{names}},
		{"target", "null", nil, "target_id IS NULL", nil},
	}
	for _, tt := range tests {
		for _, negative := range []bool{false, true} {
			item := filter.Item{Field: tt.col, Operator: tt.op, Value: tt.give}
			want := tt.want
			prefix := ""
			if negative {
				item.Operator = map[filter.ComparisonType]filter.ComparisonType{"eq": "neq", "in": "nin", "null": "not_null"}[tt.op]
				prefix = "NOT "
				col := "target_id"
				if tt.col == "target_type" {
					col = tt.col
				}
				want = "(NOT (" + want + ") OR " + col + " IS NULL)"
				if tt.op == "null" {
					want = "target_id IS NOT NULL"
				}
			}
			conditions, err := Builder{}.BuildConditions([]filter.Item{item}, fields, "docs")
			require.NoError(t, err)
			sql, args, err := conditions[0].ToSql()
			require.NoError(t, err)
			require.Equal(t, want, sql)
			require.Equal(t, tt.args, args)
			item.Field = "lines." + tt.col
			cond, err := Builder{}.BuildTablePartCondition(item, "docs", tp, tt.col)
			require.NoError(t, err)
			sql, args, err = cond.ToSql()
			require.NoError(t, err)
			require.Equal(t, prefix+"EXISTS (SELECT 1 FROM lines WHERE lines.owner = docs.id AND "+strings.ReplaceAll(tt.want, "target", "lines.target")+")", sql)
			require.Equal(t, tt.args, args)
		}
	}
	for col, value := range map[string]any{"target": nil, "price": "x", "qty": "x", "raw": "x", "target_type": "C", "bad": "x", "unbound": "x"} {
		for _, give := range []any{value, "x"} {
			item := filter.Item{Field: col, Operator: "eq", Value: give}
			_, header := Builder{}.BuildConditions([]filter.Item{item}, fields, "docs")
			item.Field = "lines." + col
			_, line := Builder{}.BuildTablePartCondition(item, "docs", tp, col)
			for field, err := range map[string]error{col: header, item.Field: line} {
				app, ok := apperror.AsAppError(err)
				require.True(t, ok)
				if col == "bad" || col == "unbound" {
					require.Equal(t, 500, app.HTTPStatus)
				} else {
					require.Equal(t, 400, app.HTTPStatus)
					require.Equal(t, field, app.Details["field"])
				}
			}
		}
	}
}

func TestReferenceFieldRejectsTypedPair(t *testing.T) {
	ref := filter.ReferenceFieldInfo{TableName: "cat_x", ForeignKey: "x_id", Fields: map[string]filter.FieldSpec{
		"target":      {Kind: filter.TypedRefValue, AllowedTypes: []string{"A"}},
		"target_type": {Kind: filter.RefTypeValue, AllowedTypes: []string{"A"}},
	}}
	for _, column := range []string{"target", "target_type"} {
		item := filter.Item{Field: "x_id." + column, Operator: filter.IsNotNull}
		if column == "target_type" {
			item = filter.Item{Field: "x_id." + column, Operator: filter.Equal, Value: "A"}
		}
		_, err := Builder{}.BuildReferenceFieldCondition(item, "doc_x", ref, column)
		require.Error(t, err)
		require.Equal(t, 400, apperror.GetHTTPStatus(err))
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.Equal(t, item.Field, appErr.Details["field"])
	}
}
