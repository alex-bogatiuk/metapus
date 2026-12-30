//go:build integration

package compiler_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/reporttest"
)

// drillRow is the dimensions of a report's row as a client sends them back.
func drillRow(t *testing.T, c *compiler.Compiler, ctx context.Context, dataset string, item map[string]any) map[string]any {
	t.Helper()
	meta, err := c.ReadableMeta(ctx, dataset)
	require.NoError(t, err)
	require.NotNil(t, meta.DrillDown, dataset)
	row := map[string]any{}
	for _, key := range meta.DrillDown.Dimensions {
		if value, ok := item[key]; ok {
			row[key] = value
		}
	}
	text, err := json.Marshal(row)
	require.NoError(t, err)
	row = map[string]any{}
	require.NoError(t, json.Unmarshal(text, &row))
	return row
}

// requireReconciled drills into every sum of every row of the report q and
// compares the cell with the movements: their total and the sum of the pages.
func requireReconciled(t *testing.T, c *compiler.Compiler, ctx context.Context, q compiler.QueryRequest) int {
	t.Helper()
	meta, err := c.ReadableMeta(ctx, q.Dataset)
	require.NoError(t, err)
	report, err := c.Execute(ctx, q)
	require.NoError(t, err)
	require.NotEmpty(t, report.Items)
	cells := 0
	for _, item := range report.Items {
		for _, column := range meta.DrillDown.Columns {
			cell, shown := item[column]
			if !shown {
				continue
			}
			cells++
			name := fmt.Sprintf("%s %s of %v", q.Dataset, column, item)
			result, err := c.DrillDown(ctx, compiler.DrillDownRequest{Query: q, Column: column, Row: drillRow(t, c, ctx, q.Dataset, item)})
			require.NoError(t, err, name)
			require.Equal(t, cell, result.Total, name)
			require.Len(t, result.Items, result.TotalItems, name)
			require.NotEmpty(t, result.Columns, name)
			for _, movement := range result.Items {
				require.False(t, sumOf(t, []map[string]any{movement}, column).IsZero(), "%s: %v is no part of the sum", name, movement)
			}
			require.True(t, sumOf(t, result.Items, column).Equal(decimal.RequireFromString(result.Total)), "%s: %v", name, result.Items)
		}
	}
	return cells
}

// sumOf adds up the parts the movements have in the sum of column.
func sumOf(t *testing.T, items []map[string]any, column string) decimal.Decimal {
	t.Helper()
	resource, _, _ := strings.Cut(column, "_")
	total := decimal.Zero
	for _, item := range items {
		for key, sign := range map[string]int64{resource: 1, resource + "_receipt": 1, resource + "_expense": -1} {
			text, ok := item[key].(string)
			if !ok {
				continue
			}
			if column == resource+"_expense" {
				sign = 1
			}
			total = total.Add(decimal.RequireFromString(text).Mul(decimal.NewFromInt(sign)))
		}
	}
	return total
}

func insertDebt(t *testing.T, r reporttest.Registers, period time.Time, kind string, org id.ID, lot string, currency id.ID, quantity, amount int64) {
	t.Helper()
	_, err := r.DB.Pool.Exec(context.Background(), `INSERT INTO reg_report_debts_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, created_at,
		organization_id, lot, basis_type, basis_id, currency_id, quantity, amount) VALUES(gen_random_uuid(),$1,'Invoice',1,$2,$3,now(),$4,$5,'Invoice',$1,$6,$7,$8)`,
		r.Invoice, period, kind, org, lot, currency, quantity, amount)
	require.NoError(t, err)
}

// TestDrillDownReconcilesWithTheCell: every sum of every view equals the
// movements it opens, whatever the period, the filters and the columns.
func TestDrillDownReconcilesWithTheCell(t *testing.T) {
	r := reporttest.NewRegisters(t)
	ctx := r.Context()
	eur := id.New()
	_, err := r.DB.Pool.Exec(context.Background(), `INSERT INTO report_currency VALUES($1,'EUR',2)`, eur)
	require.NoError(t, err)
	insertDebt(t, r, time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC), "expense", r.OrgA, "L1", eur, 20000, 900)
	insertDebt(t, r, time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC), "receipt", r.OrgB, "", r.USD, 10000, 100)

	periods := map[string]map[string]any{
		"month":         {schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"},
		"no start":      {schema.ParamToDate: "2026-02-28"},
		"no end":        {schema.ParamFromDate: "2026-02-01"},
		"open":          {},
		"exact moments": {schema.ParamFromDate: "2026-01-31T21:30:00Z", schema.ParamToDate: "2026-02-28T20:59:59.999999Z"},
	}
	dates := map[string]map[string]any{
		"current":        {},
		"day":            {schema.ParamAsOfDate: "2026-02-28"},
		"exact movement": {schema.ParamAsOfDate: "2026-01-31T21:30:00Z"},
		"a moment later": {schema.ParamAsOfDate: "2026-02-28T20:59:59.999999Z"},
	}
	for view, parameters := range map[string]map[string]map[string]any{"balances": dates, "turnovers": periods, "balances_and_turnovers": periods} {
		dataset := "debts-" + view
		for name, filters := range parameters {
			t.Run(view+"/"+name, func(t *testing.T) {
				var quantities, all []string
				meta, err := r.Compiler.ReadableMeta(ctx, dataset)
				require.NoError(t, err)
				// What the page selects by default: a presentation with its ID.
				var shown []string
				for _, column := range meta.Columns {
					if column.RefIdKey != "" && column.RefIdKey != column.Key {
						shown = append(shown, column.RefIdKey)
					}
					shown = append(shown, strings.ReplaceAll(column.Key, "__", "."))
				}
				for _, column := range meta.DrillDown.Columns {
					all = append(all, column)
					if column[:3] == "qua" {
						quantities = append(quantities, column)
					}
				}
				for _, q := range []compiler.QueryRequest{
					{Select: shown},
					{Select: append([]string{"lot"}, quantities...)},
					{Select: append([]string{"lot"}, all...)},
					{Select: quantities},
					{Select: append([]string{"organization_id", "basis"}, all...)},
					{Select: append([]string{"organization_id.name", "organization_id"}, quantities...), AdvancedFilters: []filter.Item{{Field: "organization_id.name", Operator: filter.Contains, Value: "A"}}},
					{Select: append([]string{"lot"}, quantities...), AdvancedFilters: []filter.Item{{Field: "organization_id", Operator: filter.Equal, Value: r.OrgA.String()}}},
					{Select: append([]string{"lot"}, quantities...), AdvancedFilters: []filter.Item{{Field: "organization_id", Operator: filter.InList, Value: []any{r.OrgA.String()}}}},
					{Select: append([]string{"lot"}, quantities...), OrderBy: "lot"},
					{Select: append([]string{"lot", "basis"}, quantities...), AdvancedFilters: []filter.Item{{Field: quantities[0], Operator: filter.GreaterOrEqual, Value: "0"}}},
				} {
					q.Dataset, q.Filters = dataset, filters
					require.Positive(t, requireReconciled(t, r.Compiler, ctx, q))
				}
				for _, value := range []any{r.OrgA.String(), []any{r.OrgA.String()}} {
					q := compiler.QueryRequest{Dataset: dataset, Select: append([]string{"lot"}, quantities...), Filters: map[string]any{"organization_id": value}}
					for key, bound := range filters {
						q.Filters[key] = bound
					}
					require.Positive(t, requireReconciled(t, r.Compiler, ctx, q))
				}
			})
		}
	}
	t.Run("a register of turnovers", func(t *testing.T) {
		require.Equal(t, 2, requireReconciled(t, r.Compiler, ctx, compiler.QueryRequest{Dataset: "sold-turnovers", Select: []string{"lot", "quantity_turnover"}, Filters: periods["month"]}))
	})
}

// TestDrillDownRefusesAnAmbiguousRow: a row the request does not tell from
// the others is refused, not answered with the movements of all of them.
func TestDrillDownRefusesAnAmbiguousRow(t *testing.T) {
	r := reporttest.NewRegisters(t)
	q := february("balances_and_turnovers", "quantity_closing")
	drill := func(q compiler.QueryRequest, column string, row map[string]any) error {
		_, err := r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: q, Column: column, Row: row})
		return err
	}
	require.NoError(t, drill(q, "quantity_closing", map[string]any{"lot": "L1"}))
	requireCode(t, drill(q, "quantity_closing", nil), 400)

	several := q
	several.AdvancedFilters = []filter.Item{{Field: "organization_id", Operator: filter.InList, Value: []any{r.OrgA.String(), r.OrgB.String()}}}
	err := drill(several, "quantity_closing", map[string]any{"lot": "L1"})
	requireCode(t, err, 400)
	require.ErrorContains(t, err, "Организация")
	require.NoError(t, drill(several, "quantity_closing", map[string]any{"lot": "L1", "organization_id": r.OrgB.String()}))

	requireCode(t, drill(q, "amount_closing", map[string]any{"lot": "L1", "currency_id": r.USD.String()}), 400) // a sum the report does not show
	requireCode(t, drill(february("balances_and_turnovers", "amount_closing"), "amount_closing", map[string]any{"lot": "L1"}), 400)
	requireCode(t, drill(q, "lot", map[string]any{"lot": "L1"}), 400)
	requireCode(t, drill(q, "unknown", map[string]any{"lot": "L1"}), 400)
	requireCode(t, drill(compiler.QueryRequest{Dataset: "debts-movements", Select: []string{"quantity_receipt"}}, "quantity_receipt", nil), 400)
	grouped := q
	grouped.GroupBy = []string{"lot"}
	requireCode(t, drill(grouped, "quantity_closing", map[string]any{"lot": "L1"}), 400)
	requireCode(t, drill(compiler.QueryRequest{Dataset: "unknown"}, "quantity_closing", nil), 404)
	q.Filters = map[string]any{"unknown": "1"}
	requireCode(t, drill(q, "quantity_closing", map[string]any{"lot": "L1"}), 400)
}

// TestDrillDownAnswersOnlyForTheReportsRows: a row the report does not hold,
// by its filters, the reader's rules or the movements written since, is told
// to be gone, whatever its movements are.
func TestDrillDownAnswersOnlyForTheReportsRows(t *testing.T) {
	r := reporttest.NewRegisters(t)
	eur := id.New()
	_, err := r.DB.Pool.Exec(context.Background(), `INSERT INTO report_currency VALUES($1,'EUR',2)`, eur)
	require.NoError(t, err)
	insertDebt(t, r, time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC), "receipt", r.OrgA, "L6", eur, 10000, 900)
	insertDebt(t, r, time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC), "receipt", r.OrgA, "L6", r.USD, 10000, 100)
	q := february("turnovers", "quantity_receipt", "organization_id")
	drill := func(ctx context.Context, q compiler.QueryRequest, column string, row map[string]any) error {
		_, err := r.Compiler.DrillDown(ctx, compiler.DrillDownRequest{Query: q, Column: column, Row: row})
		return err
	}
	b := map[string]any{"lot": "L1", "organization_id": r.OrgB.String()}
	require.NoError(t, drill(r.Context(), q, "quantity_receipt", b))
	for name, item := range map[string]filter.Item{
		"dimension":    {Field: "organization_id", Operator: filter.Equal, Value: r.OrgA.String()},
		"presentation": {Field: "organization_id.name", Operator: filter.Contains, Value: "A"},
		"sum":          {Field: "quantity_receipt", Operator: filter.Greater, Value: "7"},
	} {
		filtered := q
		filtered.AdvancedFilters = []filter.Item{item}
		err := drill(r.Context(), filtered, "quantity_receipt", b)
		require.Error(t, err, name)
		requireCode(t, err, 409)
	}
	requireCode(t, drill(r.Context(), q, "quantity_receipt", map[string]any{"lot": "L4", "organization_id": r.OrgA.String()}), 409)

	money := february("turnovers", "amount_receipt")
	noEuro := security.WithPolicyRules(r.Context(), []security.PolicyRule{readRule("currency", "doc.isoCode == 'EUR'", "deny")})
	require.NoError(t, drill(r.Context(), money, "amount_receipt", map[string]any{"lot": "L6", "currency_id": eur.String()}))
	requireCode(t, drill(noEuro, money, "amount_receipt", map[string]any{"lot": "L6", "currency_id": eur.String()}), 409)
	require.Positive(t, requireReconciled(t, r.Compiler, noEuro, money))
	require.Positive(t, requireReconciled(t, r.Compiler, noEuro, february("turnovers", "quantity_receipt")))

	// A filter by an amount splits the rows by its currency.
	split := february("turnovers", "quantity_receipt")
	split.AdvancedFilters = []filter.Item{{Field: "amount_receipt", Operator: filter.Greater, Value: "0"}}
	requireCode(t, drill(r.Context(), split, "quantity_receipt", map[string]any{"lot": "L6"}), 400)
	split.Select = append(split.Select, "currency_id")
	require.Positive(t, requireReconciled(t, r.Compiler, r.Context(), split))
}

// TestDrillDownFollowsTheReader: the movements are read under the same
// rights as the report.
func TestDrillDownFollowsTheReader(t *testing.T) {
	r := reporttest.NewRegisters(t)
	q := february("balances_and_turnovers", "quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing")
	drill := func(ctx context.Context, column string) (*compiler.DrillDownResponse, error) {
		return r.Compiler.DrillDown(ctx, compiler.DrillDownRequest{Query: q, Column: column, Row: map[string]any{"lot": "L1"}})
	}
	for _, permission := range []string{"register:debts:read", "report:debts-balances_and_turnovers:read"} {
		_, err := drill(r.Context(withoutPermission(permission)...), "quantity_closing")
		requireCode(t, err, 403)
		// Neither the zero opening nor a missing dimension is told instead.
		_, err = r.Compiler.DrillDown(r.Context(withoutPermission(permission)...), compiler.DrillDownRequest{
			Query: compiler.QueryRequest{Dataset: q.Dataset, Select: q.Select}, Column: "quantity_opening"})
		requireCode(t, err, 403)
	}
	_, err := drill(r.Context(withoutPermission("report:debts-movements:read")...), "quantity_closing")
	require.NoError(t, err, "the movements belong to the report, not to another one")

	onlyA := security.WithDataScope(r.Context(), &security.DataScope{Dimensions: map[string][]string{"organization": {r.OrgA.String()}}})
	require.Positive(t, requireReconciled(t, r.Compiler, onlyA, q))
	closing, err := drill(onlyA, "quantity_closing")
	require.NoError(t, err)
	require.Equal(t, "12", closing.Total, "organization B's movement is hidden")
	require.Equal(t, 3, closing.TotalItems)

	expenses := security.WithPolicyRules(r.Context(), []security.PolicyRule{readRule("debts", "doc.recordType == 'expense'", "deny")})
	require.Positive(t, requireReconciled(t, r.Compiler, expenses, q))
	closing, err = drill(expenses, "quantity_closing")
	require.NoError(t, err)
	require.Equal(t, "22", closing.Total)

	hide := func(field string) context.Context {
		return security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{"debts:read": {EntityName: "debts", Action: "read", AllowedFields: []string{"*", "-" + field}}})
	}
	// A balance shows no kind of movements; its movements would.
	_, err = drill(hide("record_type"), "quantity_closing")
	requireCode(t, err, 403)
	_, err = drill(hide("lot"), "quantity_closing")
	requireCode(t, err, 403)
	_, err = drill(hide("quantity"), "quantity_closing")
	requireCode(t, err, 403)
	meta, err := r.Compiler.ReadableMeta(hide("record_type"), q.Dataset)
	require.NoError(t, err)
	require.Nil(t, meta.DrillDown, "no sum opens movements the reader may not see")
	meta, err = r.Compiler.ReadableMeta(hide("amount"), q.Dataset)
	require.NoError(t, err)
	require.Equal(t, []string{"quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing"}, meta.DrillDown.Columns)
	closing, err = drill(hide("recorder"), "quantity_closing")
	require.NoError(t, err)
	require.False(t, slices.ContainsFunc(closing.Items, func(item map[string]any) bool { _, ok := item["recorder"]; return ok }))
	closing, err = drill(hide("period"), "quantity_closing")
	requireCode(t, err, 403)
	require.Nil(t, closing)
}

// TestDrillDownPages: pages follow each other from the latest movement to the
// earliest without a repeat or a gap, though all movements share a moment, and
// each carries the total of all of them.
func TestDrillDownPages(t *testing.T) {
	r := reporttest.NewRegisters(t)
	at := time.Date(2026, 2, 12, 9, 0, 0, 0, time.UTC)
	const count = compiler.DrillDownPage*2 + 3
	total := int64(0)
	for i := range int64(count) {
		insertDebt(t, r, at, "receipt", r.OrgA, "L9", r.USD, (i+1)*10000, 0)
		total += i + 1
	}
	q := february("turnovers", "quantity_receipt")
	var shown []string
	for offset := 0; offset < count; offset += compiler.DrillDownPage {
		page, err := r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: q, Column: "quantity_receipt", Row: map[string]any{"lot": "L9"}, Offset: offset})
		require.NoError(t, err)
		require.Equal(t, count, page.TotalItems)
		require.Equal(t, decimal.NewFromInt(total).String(), page.Total)
		require.LessOrEqual(t, len(page.Items), compiler.DrillDownPage)
		for _, item := range page.Items {
			shown = append(shown, item["quantity_receipt"].(string))
		}
	}
	rows, err := r.DB.Pool.Query(context.Background(), `SELECT (quantity / 10000)::text FROM reg_report_debts_movements WHERE lot = 'L9' ORDER BY line_id`)
	require.NoError(t, err)
	byLine, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	require.Equal(t, byLine, shown, "the line orders movements of one moment")

	latest, err := r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: february("balances_and_turnovers", "quantity_closing"), Column: "quantity_closing", Row: map[string]any{"lot": "L1"}})
	require.NoError(t, err)
	var periods []string
	for _, item := range latest.Items {
		periods = append(periods, item["period"].(string))
	}
	require.True(t, slices.IsSortedFunc(periods, func(a, b string) int {
		x, _ := time.Parse(time.RFC3339, a)
		y, _ := time.Parse(time.RFC3339, b)
		return y.Compare(x)
	}), "%v", periods)
	var columns []string
	for _, column := range latest.Columns {
		columns = append(columns, column.Key)
	}
	require.Equal(t, []string{"period", "recorder", "organization_id__name", "basis", "currency_id__name", "quantity_receipt", "quantity_expense"}, columns,
		"the dimensions the report folded are shown, the row's own are not")
	require.NotNil(t, latest.Items[0]["recorderDisplay"])
}

// TestDrillDownPagesOfAChangedReport: a movement posted again, with the same
// sum and the same number of movements, changes the version of the pages.
func TestDrillDownPagesOfAChangedReport(t *testing.T) {
	r := reporttest.NewRegisters(t)
	drill := func() *compiler.DrillDownResponse {
		result, err := r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: february("turnovers", "quantity_receipt"), Column: "quantity_receipt", Row: map[string]any{"lot": "L1"}})
		require.NoError(t, err)
		return result
	}
	before := drill()
	require.Equal(t, before.Version, drill().Version)
	for _, item := range before.Items {
		require.NotContains(t, item, "line_id")
	}
	_, err := r.DB.Pool.Exec(context.Background(), `DELETE FROM reg_report_debts_movements WHERE lot = 'L1' AND organization_id = $1`, r.OrgB)
	require.NoError(t, err)
	insertDebt(t, r, time.Date(2026, 2, 15, 12, 0, 0, 0, reporttest.Moscow), "receipt", r.OrgB, "L1", r.USD, 70000, 700)
	after := drill()
	require.Equal(t, before.Items, after.Items, "only the line is new")
	require.Equal(t, before.Total, after.Total)
	require.NotEqual(t, before.Version, after.Version)
}

// TestDrillDownOfAChangedDataset: a configuration may rename the report's
// fields and ask for more rights to read them.
func TestDrillDownOfAChangedDataset(t *testing.T) {
	r := reporttest.NewRegisters(t)
	change := func(view, column string, with func(*schema.Field)) {
		for _, ds := range r.Compiler.AllDatasets() {
			for i := range ds.Fields {
				if ds.Key == "debts-"+view && ds.Fields[i].Name == column {
					with(&ds.Fields[i])
				}
			}
		}
	}
	change("balances_and_turnovers", "quantity_closing", func(f *schema.Field) { f.Alias = "balance" })
	change("balances_and_turnovers", "lot", func(f *schema.Field) { f.Alias = "batch" })
	change("turnovers", "lot", func(f *schema.Field) {
		f.Access = append(f.Access, schema.FieldAccess{Entity: "debts", Fields: []string{"amount"}})
	})
	change("turnovers", "basis", func(f *schema.Field) { f.FilterOnly = true })

	renamed := february("balances_and_turnovers")
	renamed.Select = []string{"batch", "balance"}
	meta, err := r.Compiler.ReadableMeta(r.Context(), renamed.Dataset)
	require.NoError(t, err)
	require.Contains(t, meta.DrillDown.Columns, "balance")
	require.Contains(t, meta.DrillDown.Dimensions, "batch")
	result, err := r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: renamed, Column: "balance", Row: map[string]any{"batch": "L1"}})
	require.NoError(t, err)
	require.Equal(t, "19", result.Total)
	renamed.Select, renamed.AdvancedFilters = []string{"balance"}, []filter.Item{{Field: "batch", Operator: filter.Equal, Value: "L1"}}
	result, err = r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: renamed, Column: "balance"})
	require.NoError(t, err)
	require.Equal(t, "19", result.Total)

	change("turnovers", "organization_id", func(f *schema.Field) { f.FilterOnly = true })
	filtered := february("turnovers", "quantity_receipt")
	filtered.Filters["organization_id"] = []any{r.OrgB.String()}
	filtered.Select = []string{"quantity_receipt"}
	for _, row := range []map[string]any{nil, {"organization_id": r.OrgA.String()}} {
		result, err = r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: filtered, Column: "quantity_receipt", Row: row})
		require.NoError(t, err)
		require.Equal(t, "7", result.Total, "the report is filtered by organization B, whatever its row says")
	}
	filtered.Filters["organization_id"] = []any{r.OrgA.String(), r.OrgB.String()}
	_, err = r.Compiler.DrillDown(r.Context(), compiler.DrillDownRequest{Query: filtered, Column: "quantity_receipt", Row: map[string]any{"organization_id": r.OrgA.String()}})
	requireCode(t, err, 400)
	require.ErrorContains(t, err, "Отберите отчёт по одному значению поля «Организация»")

	q := compiler.DrillDownRequest{Query: february("turnovers"), Column: "quantity_receipt"}
	q.Query.Select = []string{"quantity_receipt"}
	shown := func(ctx context.Context) []string {
		t.Helper()
		result, err := r.Compiler.DrillDown(ctx, q)
		require.NoError(t, err)
		var keys []string
		for _, column := range result.Columns {
			keys = append(keys, column.Key)
		}
		for key := range result.Items[0] {
			keys = append(keys, key)
		}
		return keys
	}
	require.Contains(t, shown(r.Context()), "lot")
	require.NotContains(t, shown(r.Context()), "basis")
	noAmount := security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{"debts:read": {EntityName: "debts", Action: "read", AllowedFields: []string{"*", "-amount"}}})
	require.NotContains(t, shown(noAmount), "lot", "the report would not show it")
}

// TestDrillDownOfAPivotTotal: a pivot adds up the rows of the report it
// shows, by one or two of its columns. Its total is the row of the same
// report with only those columns, and the movements that row opens.
func TestDrillDownOfAPivotTotal(t *testing.T) {
	r := reporttest.NewRegisters(t)
	ctx := r.Context()
	insertDebt(t, r, time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC), "expense", r.OrgA, "L1", r.USD, 20000, 900)
	insertDebt(t, r, time.Date(2026, 2, 11, 9, 0, 0, 0, time.UTC), "receipt", r.OrgB, "L1", r.USD, 5000, 50)
	insertDebt(t, r, time.Date(2026, 2, 12, 9, 0, 0, 0, time.UTC), "receipt", r.OrgB, "", r.USD, 10000, 100)
	month := map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}
	for _, view := range []string{"balances", "turnovers", "balances_and_turnovers"} {
		t.Run(view, func(t *testing.T) {
			dataset := "debts-" + view
			meta, err := r.Compiler.ReadableMeta(ctx, dataset)
			require.NoError(t, err)
			var quantities []string
			for _, column := range meta.DrillDown.Columns {
				if column[:3] == "qua" {
					quantities = append(quantities, column)
				}
			}
			filters := month
			if view == "balances" {
				filters = map[string]any{}
			}
			full, err := r.Compiler.Execute(ctx, compiler.QueryRequest{Dataset: dataset, Filters: filters, Select: append([]string{"organization_id", "lot", "basis"}, quantities...)})
			require.NoError(t, err)
			require.Greater(t, len(full.Items), 2)
			for _, by := range [][]string{{"lot"}, {"organization_id"}, {"lot", "organization_id"}, {}} {
				// The pivot's totals: the full report's rows added up by these columns.
				totals := map[string]map[string]decimal.Decimal{}
				rows := map[string]map[string]any{}
				for _, item := range full.Items {
					row := drillRow(t, r.Compiler, ctx, dataset, item)
					for key := range row {
						if !slices.Contains(by, key) {
							delete(row, key)
						}
					}
					key := fmt.Sprint(row)
					rows[key] = row
					if totals[key] == nil {
						totals[key] = map[string]decimal.Decimal{}
					}
					for _, column := range quantities {
						if text, ok := item[column].(string); ok {
							totals[key][column] = totals[key][column].Add(decimal.RequireFromString(text))
						}
					}
				}
				narrowed := compiler.QueryRequest{Dataset: dataset, Filters: filters, Select: append(slices.Clone(by), quantities...)}
				for key, row := range rows {
					for _, column := range quantities {
						name := fmt.Sprintf("%s by %v: %s of %v", view, by, column, row)
						result, err := r.Compiler.DrillDown(ctx, compiler.DrillDownRequest{Query: narrowed, Column: column, Row: row})
						require.NoError(t, err, name)
						require.True(t, totals[key][column].Equal(decimal.RequireFromString(result.Total)), "%s: pivot %s, movements %s", name, totals[key][column], result.Total)
					}
				}
			}
		})
	}
}

// TestDrillDownAggregateTotalsAndSubtotals verifies clicking a footer ("ИТОГО")
// or group subtotal ("Итого по группе") opens all underlying movements matching
// the report's active filters and reconciles to the exact aggregate sum.
func TestDrillDownAggregateTotalsAndSubtotals(t *testing.T) {
	r := reporttest.NewRegisters(t)
	ctx := r.Context()
	insertDebt(t, r, time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC), "expense", r.OrgA, "L1", r.USD, 20000, 900)
	insertDebt(t, r, time.Date(2026, 2, 11, 9, 0, 0, 0, time.UTC), "receipt", r.OrgB, "L1", r.USD, 5000, 50)
	insertDebt(t, r, time.Date(2026, 2, 12, 9, 0, 0, 0, time.UTC), "receipt", r.OrgB, "L2", r.USD, 10000, 100)

	q := compiler.QueryRequest{
		Dataset: "debts-balances_and_turnovers",
		Filters: map[string]any{
			schema.ParamFromDate: "2026-02-01",
			schema.ParamToDate:   "2026-02-28",
		},
		Select: []string{"organization_id.name", "organization_id", "lot", "quantity_receipt", "quantity_expense", "quantity_closing", "amount_receipt"},
	}
	report, err := r.Compiler.Execute(ctx, q)
	require.NoError(t, err)
	require.NotEmpty(t, report.Items)

	sumCol := func(items []map[string]any, col string) decimal.Decimal {
		total := decimal.Zero
		for _, item := range items {
			total = total.Add(decimal.RequireFromString(item[col].(string)))
		}
		return total
	}

	// Grand total (footer): empty row with Aggregate=true across all report rows.
	for _, col := range []string{"quantity_receipt", "quantity_expense", "quantity_closing"} {
		res, err := r.Compiler.DrillDown(ctx, compiler.DrillDownRequest{
			Query:     q,
			Column:    col,
			Row:       map[string]any{},
			Aggregate: true,
		})
		require.NoError(t, err, col)
		require.True(t, sumCol(report.Items, col).Equal(decimal.RequireFromString(res.Total)), "%s: expected %s got %s", col, sumCol(report.Items, col), res.Total)
		require.Equal(t, len(res.Items), res.TotalItems)
	}

	// Monetary grand total with currency pinned.
	moneyRes, err := r.Compiler.DrillDown(ctx, compiler.DrillDownRequest{
		Query:     q,
		Column:    "amount_receipt",
		Row:       map[string]any{"currency_id": r.USD.String()},
		Aggregate: true,
	})
	require.NoError(t, err)
	require.True(t, sumCol(report.Items, "amount_receipt").Equal(decimal.RequireFromString(moneyRes.Total)))

	// Filtered grand total: dimension filter must propagate to movements.
	filtered := q
	filtered.AdvancedFilters = []filter.Item{{Field: "organization_id.name", Operator: filter.Contains, Value: "B"}}
	filteredReport, err := r.Compiler.Execute(ctx, filtered)
	require.NoError(t, err)
	require.NotEmpty(t, filteredReport.Items)
	filteredRes, err := r.Compiler.DrillDown(ctx, compiler.DrillDownRequest{
		Query:     filtered,
		Column:    "quantity_receipt",
		Row:       map[string]any{},
		Aggregate: true,
	})
	require.NoError(t, err)
	require.True(t, sumCol(filteredReport.Items, "quantity_receipt").Equal(decimal.RequireFromString(filteredRes.Total)))

	// Group subtotal: pin one grouping dimension (lot=L1).
	var l1Rows []map[string]any
	for _, item := range report.Items {
		if item["lot"] == "L1" {
			l1Rows = append(l1Rows, item)
		}
	}
	subRes, err := r.Compiler.DrillDown(ctx, compiler.DrillDownRequest{
		Query:     q,
		Column:    "quantity_receipt",
		Row:       map[string]any{"lot": "L1"},
		Aggregate: true,
	})
	require.NoError(t, err)
	require.True(t, sumCol(l1Rows, "quantity_receipt").Equal(decimal.RequireFromString(subRes.Total)))
}
