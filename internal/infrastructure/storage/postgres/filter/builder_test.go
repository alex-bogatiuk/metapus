package filter

import (
	"math"
	"testing"

	"github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
)

func TestBuildConditions(t *testing.T) {
	fields := map[string]filter.FieldSpec{
		"name":   {Kind: filter.NativeValue},
		"amount": {Kind: filter.MoneyValue},
	}
	items := []filter.Item{
		{Field: "name", Operator: filter.Equal, Value: "test"},
		{Field: "amount", Operator: filter.Greater, Value: "10050"},
	}

	conds, err := Builder{}.BuildConditions(items, fields)
	require.NoError(t, err)
	require.Len(t, conds, 2)
}

func TestBuildSearchConditions(t *testing.T) {
	require.Nil(t, BuildSearchConditions("", []string{"name"}))
	require.Nil(t, BuildSearchConditions("foo", nil))
	require.Nil(t, BuildSearchConditions("   ", []string{"name"}))

	cond := BuildSearchConditions("красн", []string{"name", "code"})
	require.NotNil(t, cond)
	sql, args, err := cond.ToSql()
	require.NoError(t, err)
	require.Len(t, args, 2)
	for _, arg := range args {
		require.Equal(t, "%красн%", arg)
	}
	require.Contains(t, sql, "ILIKE")

	condMulti := BuildSearchConditions("красн авто", []string{"name"})
	require.NotNil(t, condMulti)
	_, argsMulti, err := condMulti.ToSql()
	require.NoError(t, err)
	require.Equal(t, []any{"%красн%", "%авто%"}, argsMulti)

	condEscape := BuildSearchConditions("100% сок", []string{"name"})
	require.NotNil(t, condEscape)
	_, argsEscape, err := condEscape.ToSql()
	require.NoError(t, err)
	require.Equal(t, `%100\%%`, argsEscape[0])
	require.Equal(t, "%сок%", argsEscape[1])

	condUnder := BuildSearchConditions("item_name", []string{"name"})
	require.NotNil(t, condUnder)
	_, argsUnder, err := condUnder.ToSql()
	require.NoError(t, err)
	require.Equal(t, `%item\_name%`, argsUnder[0])
}

func TestExactFiltersIgnoreClientStorageHints(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kind  filter.ValueKind
		value any
		want  any
	}{
		{"money above JS integer range", filter.MoneyValue, "9007199254740993", int64(9007199254740993)},
		{"money minimum", filter.MoneyValue, "-9223372036854775808", int64(math.MinInt64)},
		{"money maximum", filter.MoneyValue, "9223372036854775807", int64(math.MaxInt64)},
		{"quantity minimum", filter.QuantityValue, json.Number("-922337203685477.5808"), int64(math.MinInt64)},
		{"quantity maximum", filter.QuantityValue, "922337203685477.5807", int64(math.MaxInt64)},
		{"quantity fraction", filter.QuantityValue, json.Number("0.0001"), int64(1)},
		{"ordinary text", filter.NativeValue, "123.45", "123.45"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]filter.FieldSpec{"amount": {Kind: tc.kind}}
			for _, hint := range []string{"", "money", "date", "number"} {
				item := filter.Item{Field: "amount", Operator: filter.Equal, FieldType: hint, Value: tc.value}
				for _, build := range []func() (squirrel.Sqlizer, error){
					func() (squirrel.Sqlizer, error) {
						items, err := Builder{}.BuildConditions([]filter.Item{item}, fields)
						if err != nil {
							return nil, err
						}
						return squirrel.And(items), nil
					},
					func() (squirrel.Sqlizer, error) {
						return Builder{}.BuildTablePartCondition(item, "parent", filter.TablePartInfo{TableName: "lines", ForeignKey: "document_id", Fields: fields}, "amount")
					},
					func() (squirrel.Sqlizer, error) {
						return Builder{}.BuildReferenceCondition(item, "parent", Reference{Column: "reference_id", Spec: fields["amount"], Path: []ReferencedObject{{Table: "linked", Visible: squirrel.And{}, Column: "amount"}}})
					},
				} {
					condition, err := build()
					require.NoError(t, err)
					sql, args, err := squirrel.Select("id").From("parent").Where(condition).PlaceholderFormat(squirrel.Dollar).ToSql()
					require.NoError(t, err)
					require.Equal(t, []any{tc.want}, args)
					require.Contains(t, sql, "= $1")
					require.NotContains(t, sql, "ROUND")
					require.NotContains(t, sql, "DATE")
				}
			}
		})
	}
}

// A header without the object, or with one the reader may not see, reads as
// empty; a line filter asks for a line.
func TestReferenceConditions(t *testing.T) {
	item := ReferencedObject{Table: "cat_items", Visible: squirrel.Eq{"ref1.organization_id": "org"}, Column: "name"}
	header := Reference{Column: "item_id", Path: []ReferencedObject{item}, Spec: filter.FieldSpec{Kind: filter.NativeValue}}
	line := header
	line.Table, line.Link, line.Lines = "doc_x__goods", "document_id", true
	article, brand := item, item
	article.Extension, article.Column = "cat_items__auto", "article"
	brand.Extension, brand.Column = "cat_items__auto", "brand_id"
	added := header
	added.Path = []ReferencedObject{article}
	extension := header
	extension.Table, extension.Link = "doc_x__auto", "id"
	far, farLine := header, line
	far.Path = []ReferencedObject{brand, {Table: "cat_brands", Visible: squirrel.Eq{"ref2.kind": "own"}, Column: "country_id"}, {Table: "cat_countries", Visible: squirrel.And{}, Column: "name"}}
	farLine.Path = far.Path
	const (
		direct  = "SELECT 1 FROM cat_items ref1 WHERE ref1.id = d.item_id AND ref1.organization_id = ? AND ref1.name "
		goods   = "SELECT 1 FROM doc_x__goods src LEFT JOIN cat_items ref1 ON ref1.id = src.item_id AND (ref1.organization_id = ?) WHERE src.document_id = d.id AND ref1.name "
		addOn   = "SELECT 1 FROM cat_items ref1 LEFT JOIN cat_items__auto ref1_ext ON ref1_ext.id = ref1.id WHERE ref1.id = d.item_id AND ref1.organization_id = ? AND ref1_ext.article "
		row     = "SELECT 1 FROM doc_x__auto src LEFT JOIN cat_items ref1 ON ref1.id = src.item_id AND (ref1.organization_id = ?) WHERE src.id = d.id AND ref1.name "
		further = " LEFT JOIN cat_items__auto ref1_ext ON ref1_ext.id = ref1.id LEFT JOIN cat_brands ref2 ON ref2.id = ref1_ext.brand_id AND (ref2.kind = ?) LEFT JOIN cat_countries ref3 ON ref3.id = ref2.country_id AND ((1=1)) WHERE "
		country = "SELECT 1 FROM cat_items ref1" + further + "ref1.id = d.item_id AND ref1.organization_id = ? AND ref3.name "
		origin  = "SELECT 1 FROM doc_x__goods src LEFT JOIN cat_items ref1 ON ref1.id = src.item_id AND (ref1.organization_id = ?)" + further + "src.document_id = d.id AND ref3.name "
	)
	for _, tt := range []struct {
		ref  Reference
		give filter.ComparisonType
		want string
	}{
		{header, filter.Equal, "EXISTS (" + direct + "= ?)"},
		{header, filter.NotEqual, "NOT EXISTS (" + direct + "= ?)"},
		{header, filter.IsNull, "NOT EXISTS (" + direct + "IS NOT NULL)"},
		{header, filter.IsNotNull, "EXISTS (" + direct + "IS NOT NULL)"},
		{line, filter.Equal, "EXISTS (" + goods + "= ?)"},
		{line, filter.NotEqual, "NOT EXISTS (" + goods + "= ?)"},
		{line, filter.IsNull, "EXISTS (" + goods + "IS NULL)"},
		{line, filter.IsNotNull, "NOT EXISTS (" + goods + "IS NULL)"},
		{added, filter.Equal, "EXISTS (" + addOn + "= ?)"},
		{extension, filter.IsNull, "NOT EXISTS (" + row + "IS NOT NULL)"},
		{far, filter.NotEqual, "NOT EXISTS (" + country + "= ?)"},
		{far, filter.IsNull, "NOT EXISTS (" + country + "IS NOT NULL)"},
		{farLine, filter.IsNull, "EXISTS (" + origin + "IS NULL)"},
	} {
		item, args := filter.Item{Field: "item_id.name", Operator: tt.give}, []any{"org"}
		if len(tt.ref.Path) > 1 && tt.ref.Lines {
			args = []any{"org", "own"}
		} else if len(tt.ref.Path) > 1 {
			args = []any{"own", "org"}
		}
		if tt.give == filter.Equal || tt.give == filter.NotEqual {
			item.Value, args = "x", append(args, "x")
		}
		condition, err := Builder{}.BuildReferenceCondition(item, "d", tt.ref)
		require.NoError(t, err)
		sql, got, err := condition.ToSql()
		require.NoError(t, err)
		require.Equal(t, tt.want, sql)
		require.Equal(t, args, got)
	}
}

// A group holds what is nested in it at any depth, as far as the reader sees it.
// An empty reference is in no group; lines follow the rules of table parts.
func TestGroupConditions(t *testing.T) {
	const (
		tree = "(WITH RECURSIVE tree AS (SELECT node.id FROM cat_items node WHERE node.id = ? AND (node.kind = ?)" +
			" UNION SELECT node.id FROM cat_items node JOIN tree ON node.parent_id = tree.id WHERE (node.kind = ?)) SELECT id FROM tree)"
		goods    = "EXISTS (SELECT 1 FROM doc_x__goods src WHERE src.document_id = d.id AND src.item_id IN "
		row      = "EXISTS (SELECT 1 FROM doc_x__auto src WHERE src.id = d.id AND src.item_id IN "
		contract = "EXISTS (SELECT 1 FROM cat_contracts ref1 WHERE ref1.id = d.contract_id AND (1=1) AND ref1.item_id IN "
	)
	own := Reference{Column: "item_id", Spec: filter.FieldSpec{Kind: filter.NativeValue}}
	line, added, behind := own, own, own
	line.Table, line.Link, line.Lines = "doc_x__goods", "document_id", true
	added.Table, added.Link = "doc_x__auto", "id"
	behind.Column, behind.Path = "contract_id", []ReferencedObject{{Table: "cat_contracts", Visible: squirrel.And{}, Column: "item_id"}}
	b, group := Builder{}.Within(Tree{Table: "cat_items", Visible: squirrel.Eq{TreeAlias + ".kind": "own"}}), id.New()
	for _, tt := range []struct {
		ref     Reference
		in, out string
	}{
		{own, "d.item_id IN " + tree, "(d.item_id NOT IN " + tree + " OR d.item_id IS NULL)"},
		{line, goods + tree + ")", "NOT " + goods + tree + ")"},
		{added, row + tree + ")", "NOT " + row + tree + ")"},
		{behind, contract + tree + ")", "NOT " + contract + tree + ")"},
	} {
		for operator, want := range map[filter.ComparisonType]string{filter.InHierarchy: tt.in, filter.NotInHierarchy: tt.out} {
			condition, err := b.BuildReferenceCondition(filter.Item{Field: "item_id", Operator: operator, Value: group.String()}, "d", tt.ref)
			require.NoError(t, err)
			sql, args, err := condition.ToSql()
			require.NoError(t, err)
			require.Equal(t, want, sql)
			require.Equal(t, []any{group, "own", "own"}, args)
		}
	}
	item := filter.Item{Field: "item_id", Operator: filter.InHierarchy, Value: group}
	for _, ref := range []Reference{own, line} {
		_, err := Builder{}.BuildReferenceCondition(item, "d", ref)
		require.Equal(t, 400, apperror.GetHTTPStatus(err), "a field without a hierarchy")
	}
	_, err := Builder{}.BuildConditions([]filter.Item{item}, map[string]filter.FieldSpec{"item_id": own.Spec})
	require.Equal(t, 400, apperror.GetHTTPStatus(err))
}

func TestExtensionNullFilterIncludesMissingRows(t *testing.T) {
	fields := map[string]filter.FieldSpec{"brand_id": {Kind: filter.NativeValue}}
	tests := []struct {
		give filter.ComparisonType
		want string
	}{
		{filter.IsNull, "NOT EXISTS (SELECT 1 FROM catalog__addon WHERE catalog__addon.id = catalog.id AND catalog__addon.brand_id IS NOT NULL)"},
		{filter.IsNotNull, "EXISTS (SELECT 1 FROM catalog__addon WHERE catalog__addon.id = catalog.id AND catalog__addon.brand_id IS NOT NULL)"},
	}
	for _, tt := range tests {
		condition, err := Builder{}.BuildExtensionCondition(filter.Item{Field: "brand_id", Operator: tt.give}, "catalog", "catalog__addon", fields)
		require.NoError(t, err)
		sql, args, err := condition.ToSql()
		require.NoError(t, err)
		require.Equal(t, tt.want, sql)
		require.Empty(t, args)
	}
}

func TestExactFilterListsAndRelatedNegativeSemantics(t *testing.T) {
	fields := map[string]filter.FieldSpec{"amount": {Kind: filter.MoneyValue}}
	condition, err := Builder{}.BuildTablePartCondition(filter.Item{Field: "lines.amount", Operator: filter.NotInList, Value: []string{"1", "9007199254740993"}}, "parent", filter.TablePartInfo{TableName: "lines", ForeignKey: "document_id", Fields: fields}, "amount")
	require.NoError(t, err)
	sql, args, err := condition.ToSql()
	require.NoError(t, err)
	require.Equal(t, "NOT EXISTS (SELECT 1 FROM lines WHERE lines.document_id = parent.id AND lines.amount IN (?,?))", sql)
	require.Equal(t, []any{int64(1), int64(9007199254740993)}, args)
}

func TestResolveDeclaredFieldKindsPreserveSQL(t *testing.T) {
	tests := []struct {
		name      string
		giveKind  filter.ValueKind
		giveValue string
		wantSQL   string
		wantValue any
	}{
		{"native", filter.NativeValue, "1.25", "value = ?", "1.25"},
		{"quantity", filter.QuantityValue, "1.25", "value = ?", int64(12500)},
		{"money", filter.MoneyValue, "125", "value = ?", int64(125)},
		{"crypto", filter.RawAmountValue, "9007199254740993", "value = ?", "9007199254740993"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolved, err := filter.Resolve(
				filter.Item{Field: "value", Operator: filter.Equal, Value: tt.giveValue},
				filter.FieldSpec{Kind: tt.giveKind},
			)
			require.NoError(t, err)
			condition, err := BuildSingleCondition(resolved, "value")
			require.NoError(t, err)
			sql, args, err := condition.ToSql()
			require.NoError(t, err)
			require.Equal(t, tt.wantSQL, sql)
			require.Equal(t, []any{tt.wantValue}, args)
		})
	}
}

func TestContainsEscapesLikeWildcards(t *testing.T) {
	tests := []struct {
		name string
		give filter.Item
		want string
	}{
		{name: "contains percent", give: filter.Item{Field: "code", Operator: filter.Contains, Value: "100%"}, want: `%100\%%`},
		{name: "contains underscore", give: filter.Item{Field: "code", Operator: filter.Contains, Value: "inv_01"}, want: `%inv\_01%`},
		{name: "not_contains backslash", give: filter.Item{Field: "code", Operator: filter.NotContains, Value: `a\b`}, want: `%a\\b%`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolved, err := filter.Resolve(tt.give, filter.FieldSpec{Kind: filter.NativeValue})
			require.NoError(t, err)
			cond, err := BuildSingleCondition(resolved, "code")
			require.NoError(t, err)
			_, args, err := cond.ToSql()
			require.NoError(t, err)
			require.Equal(t, []any{tt.want}, args)
		})
	}
}

func TestRelatedCalendarFilters(t *testing.T) {
	b := Builder{Zone: func() (string, error) { return "Europe/Berlin", nil }}
	fields := map[string]filter.FieldSpec{"created": {Kind: filter.DateValue}}
	item := filter.Item{Field: "created", Operator: filter.NotEqual, Value: "2024-02-29"}
	check := func(cond squirrel.Sqlizer, err error) {
		t.Helper()
		require.NoError(t, err)
		sql, args, err := cond.ToSql()
		require.NoError(t, err)
		require.Contains(t, sql, "NOT EXISTS")
		require.NotContains(t, sql, "DATE(")
		require.Equal(t, []any{"2024-02-29 00:00:00 Europe/Berlin", "2024-03-01 00:00:00 Europe/Berlin"}, args)
	}
	check(b.BuildTablePartCondition(item, "docs", filter.TablePartInfo{TableName: "lines", ForeignKey: "document_id", Fields: fields}, "created"))
	check(b.BuildReferenceCondition(item, "docs", Reference{Column: "target_id", Spec: fields["created"], Path: []ReferencedObject{{Table: "target", Visible: squirrel.And{}, Column: "created"}}}))
	check(b.BuildExtensionCondition(item, "docs", "docs__extra", fields))
	item.Value = "2025-02-29"
	_, err := b.BuildConditions([]filter.Item{item}, fields)
	require.Error(t, err)
}
