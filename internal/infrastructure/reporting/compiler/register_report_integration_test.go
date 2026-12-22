//go:build integration

package compiler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/reporttest"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func byLot(t *testing.T, ctx context.Context, r reporttest.Registers, q compiler.QueryRequest) map[string]map[string]any {
	t.Helper()
	result, err := r.Compiler.Execute(ctx, q)
	require.NoError(t, err)
	byKey := map[string]map[string]any{}
	for _, item := range result.Items {
		key, _ := item["lot"].(string)
		require.NotContains(t, byKey, key, "one row per lot")
		byKey[key] = item
	}
	return byKey
}

func february(view string, fields ...string) compiler.QueryRequest {
	return compiler.QueryRequest{Dataset: "debts-" + view, Select: append([]string{"lot"}, fields...),
		Filters: map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}}
}

func requireCode(t *testing.T, err error, status int) {
	t.Helper()
	var app *apperror.AppError
	require.True(t, errors.As(err, &app), "%v", err)
	require.Equal(t, status, app.HTTPStatus, "%v", err)
}

func TestRegisterViews(t *testing.T) {
	r := reporttest.NewRegisters(t)
	ctx := r.Context()

	t.Run("balances and turnovers", func(t *testing.T) {
		rows := byLot(t, ctx, r, february("balances_and_turnovers", "quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing"))
		require.Len(t, rows, 3, "L4 moved nothing in February and is zero; L5 has no quantity")
		require.Equal(t, map[string]any{"lot": "L1", "quantity_opening": "10", "quantity_receipt": "12", "quantity_expense": "3", "quantity_closing": "19"}, rows["L1"],
			"the first minute of February in Moscow belongs to February, the first minute of March does not")
		require.Equal(t, map[string]any{"lot": "L2", "quantity_opening": "1.25", "quantity_receipt": "0", "quantity_expense": "1.25", "quantity_closing": "0"}, rows["L2"],
			"the last microsecond of February is in it")
		require.Equal(t, map[string]any{"lot": "L3", "quantity_opening": "0", "quantity_receipt": "10", "quantity_expense": "10", "quantity_closing": "0"}, rows["L3"])

		open := february("balances_and_turnovers", "quantity_opening", "quantity_closing")
		delete(open.Filters, schema.ParamFromDate)
		rows = byLot(t, ctx, r, open)
		require.Equal(t, "0", rows["L1"]["quantity_opening"], "without a start there is no opening balance")
		require.Equal(t, "19", rows["L1"]["quantity_closing"])
	})

	t.Run("money", func(t *testing.T) {
		rows := byLot(t, ctx, r, february("balances_and_turnovers", "amount_closing"))
		require.Equal(t, "1900", rows["L1"]["amount_closing"])
		require.Equal(t, "USD", rows["L1"]["currency_code"])
		require.EqualValues(t, 2, rows["L1"]["currency_decimal_places"])
		require.Equal(t, r.USD.String(), rows["L1"]["currency_id"])
		require.Contains(t, rows, "L5", "L5 holds an amount")
	})

	t.Run("balances", func(t *testing.T) {
		current := byLot(t, ctx, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}})
		require.Equal(t, map[string]map[string]any{"L1": {"lot": "L1", "quantity": "119"}}, current, "the balances table holds every movement, even later ones")
		at := func(value string) map[string]map[string]any {
			return byLot(t, ctx, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}, Filters: map[string]any{schema.ParamAsOfDate: value}})
		}
		require.Equal(t, "19", at("2026-02-28")["L1"]["quantity"], "a date is the end of its day in the tenant's zone")
		require.NotContains(t, at("2026-02-28"), "L2")
		require.Equal(t, "15", at("2026-01-31T21:30:00Z")["L1"]["quantity"], "a moment includes itself")
		require.Equal(t, "10", at("2026-01-31T21:29:59Z")["L1"]["quantity"])
		require.Equal(t, "1.25", at("2026-01-31T21:29:59Z")["L2"]["quantity"])
	})

	t.Run("turnovers", func(t *testing.T) {
		rows := byLot(t, ctx, r, february("turnovers", "quantity_turnover", "quantity_receipt", "quantity_expense"))
		require.Equal(t, map[string]any{"lot": "L1", "quantity_turnover": "9", "quantity_receipt": "12", "quantity_expense": "3"}, rows["L1"])
		require.Equal(t, "-1.25", rows["L2"]["quantity_turnover"])
		require.Equal(t, "0", rows["L3"]["quantity_turnover"])
		net := byLot(t, ctx, r, february("turnovers", "quantity_turnover"))
		require.NotContains(t, net, "L3", "a row is dropped when every requested sum is zero")

		sold := byLot(t, ctx, r, compiler.QueryRequest{Dataset: "sold-turnovers", Select: []string{"lot", "quantity_turnover"}, Filters: map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}})
		require.Equal(t, "2", sold["S1"]["quantity_turnover"])
		require.Equal(t, "1", sold["S2"]["quantity_turnover"])
		empty := byLot(t, ctx, r, compiler.QueryRequest{Dataset: "sold-turnovers", Select: []string{"lot", "quantity_turnover"}, Filters: map[string]any{schema.ParamFromDate: "2026-03-01"}})
		require.Empty(t, empty)
	})

	t.Run("movements", func(t *testing.T) {
		result, err := r.Compiler.Execute(ctx, compiler.QueryRequest{Dataset: "debts-movements", Select: []string{"period", "lot", "record_type", "quantity", "quantity_receipt", "quantity_expense"},
			Filters: map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}})
		require.NoError(t, err)
		require.Len(t, result.Items, 6)
		latest, err := time.Parse(time.RFC3339, result.Items[0]["period"].(string))
		require.NoError(t, err)
		require.True(t, latest.Equal(time.Date(2026, 2, 28, 20, 59, 59, 0, time.UTC)), "sorted by period, latest first: %v", latest)
		require.Equal(t, "expense", result.Items[0]["record_type"])
		require.Equal(t, "1.25", result.Items[0]["quantity"])
		require.Equal(t, "0", result.Items[0]["quantity_receipt"])
		require.Equal(t, "1.25", result.Items[0]["quantity_expense"])
	})

	t.Run("folding", func(t *testing.T) {
		result, err := r.Compiler.Execute(ctx, compiler.QueryRequest{Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"},
			Filters: map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}})
		require.NoError(t, err)
		require.Equal(t, []map[string]any{{"quantity_closing": "19"}}, result.Items, "dimensions the report does not read fold into one row")

		grouped, err := r.Compiler.Execute(ctx, compiler.QueryRequest{Dataset: "debts-balances_and_turnovers", Select: []string{"basis", "quantity_closing"},
			Filters: map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}})
		require.NoError(t, err)
		require.Len(t, grouped.Items, 1)
		require.Equal(t, entity.NewTypedRef("Invoice", r.Invoice), grouped.Items[0]["basis"])
		require.Equal(t, "19", grouped.Items[0]["quantity_closing"])
	})

	t.Run("filters", func(t *testing.T) {
		rows := byLot(t, ctx, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"},
			Filters:         map[string]any{schema.ParamAsOfDate: "2026-02-28"},
			AdvancedFilters: []filter.Item{{Field: "quantity", Operator: filter.Greater, Value: "15"}}})
		require.Equal(t, []string{"L1"}, keys(rows), "a filter on a sum applies to the sums")
	})
}

func keys(rows map[string]map[string]any) []string {
	out := make([]string, 0, len(rows))
	for key := range rows {
		out = append(out, key)
	}
	return out
}

func TestRegisterReportPermissions(t *testing.T) {
	r := reporttest.NewRegisters(t)
	q := compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}}
	without := func(permission string) context.Context {
		var kept []string
		for _, p := range reporttest.RegisterPermissions {
			if p != permission {
				kept = append(kept, p)
			}
		}
		return r.Context(kept...)
	}
	_, err := r.Compiler.Execute(without("register:debts:read"), q)
	requireCode(t, err, 403)
	_, err = r.Compiler.Execute(without("report:debts-balances:read"), q)
	requireCode(t, err, 403)
	_, err = r.Compiler.Execute(r.Context(), q)
	require.NoError(t, err)

	bad := q
	bad.Filters = map[string]any{schema.ParamAsOfDate: "someday"}
	_, err = r.Compiler.Execute(without("register:debts:read"), bad)
	requireCode(t, err, 403)
	_, err = r.Compiler.Execute(r.Context(), bad)
	requireCode(t, err, 400)

	money := compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "amount"}}
	_, err = r.Compiler.Execute(without("currency:read"), money)
	requireCode(t, err, 403)
}

func TestRegisterReportRLS(t *testing.T) {
	r := reporttest.NewRegisters(t)
	scoped := func(scope *security.DataScope) context.Context {
		return security.WithDataScope(r.Context(), scope)
	}
	onlyA := scoped(&security.DataScope{Dimensions: map[string][]string{"organization": {r.OrgA.String()}}})
	bt := byLot(t, onlyA, r, february("balances_and_turnovers", "quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing"))
	require.Equal(t, map[string]any{"lot": "L1", "quantity_opening": "10", "quantity_receipt": "5", "quantity_expense": "3", "quantity_closing": "12"}, bt["L1"])
	require.Equal(t, "5", byLot(t, onlyA, r, february("turnovers", "quantity_receipt"))["L1"]["quantity_receipt"])
	require.Equal(t, "112", byLot(t, onlyA, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}})["L1"]["quantity"])
	require.Equal(t, "12", byLot(t, onlyA, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}, Filters: map[string]any{schema.ParamAsOfDate: "2026-02-28"}})["L1"]["quantity"])
	movements, err := r.Compiler.Execute(onlyA, compiler.QueryRequest{Dataset: "debts-movements", Select: []string{"lot", "quantity"}, Filters: map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}})
	require.NoError(t, err)
	require.Len(t, movements.Items, 5, "organization B's movement is hidden")

	none := scoped(&security.DataScope{Dimensions: map[string][]string{"organization": {}}})
	for _, view := range []string{"balances", "turnovers", "balances_and_turnovers", "movements"} {
		q := february(view)
		q.Select = []string{"lot"}
		if view == "balances" {
			q.Filters = nil
		}
		result, err := r.Compiler.Execute(none, q)
		require.NoError(t, err)
		require.Empty(t, result.Items, view)
	}

	unrestricted := scoped(&security.DataScope{Dimensions: map[string][]string{"warehouse": {id.New().String()}}})
	require.Equal(t, "119", byLot(t, unrestricted, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}})["L1"]["quantity"])

	override := scoped(&security.DataScope{Dimensions: map[string][]string{"organization": {r.OrgA.String()}}, EntityDimensions: map[string]map[string][]string{"debts": {"organization": {r.OrgB.String()}}}})
	require.Equal(t, "7", byLot(t, override, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}})["L1"]["quantity"])
}

func TestRegisterReportFieldPolicyAndCEL(t *testing.T) {
	r := reporttest.NewRegisters(t)
	hide := func(fields ...string) context.Context {
		allowed := []string{"*"}
		for _, f := range fields {
			allowed = append(allowed, "-"+f)
		}
		return security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{"debts:read": {EntityName: "debts", Action: "read", AllowedFields: allowed}})
	}
	period := map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}
	noLot := hide("lot")
	for name, q := range map[string]compiler.QueryRequest{
		"select":       {Dataset: "debts-balances_and_turnovers", Select: []string{"lot", "quantity_closing"}, Filters: period},
		"filter":       {Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"}, Filters: period, AdvancedFilters: []filter.Item{{Field: "lot", Operator: filter.Equal, Value: "L1"}}},
		"group":        {Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"}, Filters: period, GroupBy: []string{"lot"}},
		"order":        {Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"}, Filters: period, OrderBy: "lot"},
		"export group": {Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"}, Filters: period, ExportGroupBy: []string{"lot"}, Export: true},
		"parameter":    {Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"}, Filters: map[string]any{"lot": "L1"}},
	} {
		_, err := r.Compiler.Execute(noLot, q)
		require.Error(t, err, name)
		requireCode(t, err, 403)
	}
	folded, err := r.Compiler.Execute(noLot, compiler.QueryRequest{Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"}, Filters: period})
	require.NoError(t, err)
	require.Equal(t, []map[string]any{{"quantity_closing": "19"}}, folded.Items)
	meta, err := r.Compiler.ReadableMeta(noLot, "debts-balances_and_turnovers")
	require.NoError(t, err)
	for _, column := range meta.Columns {
		require.NotEqual(t, "lot", column.Key, "metadata leaves out what the reader may not see")
	}

	shown := func(ctx context.Context) []string {
		return keys(byLot(t, ctx, r, compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot"}}))
	}
	require.ElementsMatch(t, []string{"L1", "L5"}, shown(r.Context()), "L5 holds an amount")
	require.ElementsMatch(t, []string{"L1"}, shown(hide("amount")), "a hidden amount keeps no row")

	_, err = r.Compiler.Execute(hide("currency_id"), compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "amount"}})
	requireCode(t, err, 403)
	_, err = r.Compiler.Execute(hide("record_type"), february("balances_and_turnovers", "quantity_receipt"))
	requireCode(t, err, 403)
	_, err = r.Compiler.Execute(hide("record_type"), february("balances_and_turnovers", "quantity_closing"))
	require.NoError(t, err, "a balance does not disclose the kind of movements")

	rule := func(expression string) context.Context {
		return security.WithPolicyRules(r.Context(), []security.PolicyRule{readRule("debts", expression, "deny")})
	}
	denyL1 := rule("doc.lot == 'L1'")
	require.ElementsMatch(t, []string{"L5"}, shown(denyL1), "a rule on movements limits the balances table too")
	require.NotContains(t, byLot(t, denyL1, r, february("balances_and_turnovers", "quantity_closing")), "L1")
	expenses := rule("doc.recordType == 'expense'")
	movements := func(ctx context.Context) []map[string]any {
		t.Helper()
		result, err := r.Compiler.Execute(ctx, february("movements", "quantity", "record_type"))
		require.NoError(t, err)
		return result.Items
	}
	require.ElementsMatch(t, []map[string]any{
		{"lot": "L1", "quantity": "5", "record_type": "receipt", "record_type__name": "Приход"},
		{"lot": "L1", "quantity": "7", "record_type": "receipt", "record_type__name": "Приход"},
		{"lot": "L3", "quantity": "10", "record_type": "receipt", "record_type__name": "Приход"},
	}, movements(expenses))
	require.ElementsMatch(t, []map[string]any{
		{"lot": "L2", "quantity": "1.25", "record_type": "expense", "record_type__name": "Расход"},
		{"lot": "L3", "quantity": "10", "record_type": "receipt", "record_type__name": "Приход"},
		{"lot": "L3", "quantity": "10", "record_type": "expense", "record_type__name": "Расход"},
	}, movements(denyL1))
	_, err = r.Compiler.Execute(rule("doc.record_type == 'expense'"), february("movements", "quantity"))
	requireCode(t, err, 403)
	var unsupported *apperror.AppError
	require.ErrorAs(t, err, &unsupported)
	require.Equal(t, "REPORT_POLICY_UNSUPPORTED", unsupported.Code)
	require.Equal(t, "22", byLot(t, expenses, r, february("balances_and_turnovers", "quantity_opening", "quantity_closing"))["L1"]["quantity_closing"])

	_, err = r.Compiler.Execute(rule("doc.quantity > 0"), compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "quantity"}})
	var app *apperror.AppError
	require.True(t, errors.As(err, &app), "%v", err)
	require.Equal(t, "REPORT_POLICY_UNSUPPORTED", app.Code)
}

func TestRegisterMovementsRecorder(t *testing.T) {
	r := reporttest.NewRegisters(t)
	q := compiler.QueryRequest{Dataset: "debts-movements", Select: []string{"recorder", "lot", "quantity"}, Filters: map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}}
	result, err := r.Compiler.Execute(r.Context(), q)
	require.NoError(t, err)
	require.Len(t, result.Items, 6)
	require.Equal(t, entity.NewTypedRef("Invoice", r.Invoice), result.Items[0]["recorder"])
	display, ok := result.Items[0]["recorderDisplay"].(postgres.RefDisplay)
	require.True(t, ok)
	require.Contains(t, display.Name, "N-1")

	var withoutInvoice []string
	for _, p := range reporttest.RegisterPermissions {
		if p != "invoice:read" {
			withoutInvoice = append(withoutInvoice, p)
		}
	}
	hidden, err := r.Compiler.Execute(r.Context(withoutInvoice...), q)
	require.NoError(t, err)
	require.Len(t, hidden.Items, 6, "the register's right shows its movements")
	require.Equal(t, "объект типа «Счёт»", hidden.Items[0]["recorderDisplay"].(postgres.RefDisplay).Name)
	require.NotEmpty(t, hidden.Items[0]["quantity"])
}

func TestRegisterPeriodParameters(t *testing.T) {
	r := reporttest.NewRegisters(t)
	ctx := r.Context()
	run := func(filters map[string]any) error {
		_, err := r.Compiler.Execute(ctx, compiler.QueryRequest{Dataset: "debts-turnovers", Select: []string{"lot", "quantity_turnover"}, Filters: filters})
		return err
	}
	err := run(map[string]any{schema.ParamFromDate: "2026-03-01", schema.ParamToDate: "2026-02-01"})
	requireCode(t, err, 400)
	var app *apperror.AppError
	require.True(t, errors.As(err, &app))
	require.Equal(t, schema.ParamFromDate, app.Details["field"])
	requireCode(t, run(map[string]any{schema.ParamFromDate: nil}), 400)
	requireCode(t, run(map[string]any{schema.ParamFromDate: ""}), 400)
	require.NoError(t, run(map[string]any{schema.ParamFromDate: "2026-02-01T00:00:00+03:00"}))
	require.NoError(t, run(nil))
	all := byLot(t, ctx, r, compiler.QueryRequest{Dataset: "debts-turnovers", Select: []string{"lot", "quantity_receipt"}})
	require.Equal(t, "122", all["L1"]["quantity_receipt"], "an open period sums every movement")
}

// TestRegisterAmountsKeepTheirCurrency: an amount is read in its own
// currency wherever the report uses it — selected, filtered, sorted or only
// keeping a row — under the currency's right, field policy and read rules,
// and amounts of two currencies never add up.
func TestRegisterAmountsKeepTheirCurrency(t *testing.T) {
	r := reporttest.NewRegisters(t)
	eur := id.New()
	_, err := r.DB.Pool.Exec(context.Background(), `INSERT INTO report_currency VALUES($1,'EUR',2)`, eur)
	require.NoError(t, err)
	for _, m := range []struct {
		kind     string
		currency id.ID
	}{{"receipt", r.USD}, {"expense", eur}} {
		_, err := r.DB.Pool.Exec(context.Background(), `INSERT INTO reg_report_debts_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, created_at,
			organization_id, lot, basis_type, basis_id, currency_id, quantity, amount) VALUES($1,$2,'Invoice',1,'2026-01-20T12:00:00Z',$3,now(),$4,'L6','Invoice',$2,$5,0,10000)`,
			id.New(), r.Invoice, m.kind, r.OrgA, m.currency)
		require.NoError(t, err)
	}
	// L7: +1 in dollars, −1 in euros, no amounts — nothing is held. L8: a
	// quantity in euros without an amount.
	for _, m := range []struct {
		lot, kind string
		currency  id.ID
	}{{"L7", "receipt", r.USD}, {"L7", "expense", eur}, {"L8", "receipt", eur}} {
		_, err := r.DB.Pool.Exec(context.Background(), `INSERT INTO reg_report_debts_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, created_at,
			organization_id, lot, basis_type, basis_id, currency_id, quantity, amount) VALUES($1,$2,'Invoice',1,'2026-01-21T12:00:00Z',$3,now(),$4,$5,'Invoice',$2,$6,10000,0)`,
			id.New(), r.Invoice, m.kind, r.OrgA, m.lot, m.currency)
		require.NoError(t, err)
	}
	withoutCurrency := r.Context(withoutPermission("currency:read")...)
	for name, q := range map[string]compiler.QueryRequest{
		"filter":    {Dataset: "debts-balances", Select: []string{"lot"}, AdvancedFilters: []filter.Item{{Field: "amount", Operator: filter.Greater, Value: "100"}}},
		"order":     {Dataset: "debts-balances", Select: []string{"lot"}, OrderBy: "amount"},
		"movements": {Dataset: "debts-movements", Select: []string{"lot"}, AdvancedFilters: []filter.Item{{Field: "amount", Operator: filter.Greater, Value: "100"}}},
	} {
		_, err := r.Compiler.Execute(withoutCurrency, q)
		require.Error(t, err, name)
		requireCode(t, err, 403)
	}

	lots := func(ctx context.Context, q compiler.QueryRequest) []string {
		t.Helper()
		result, err := r.Compiler.Execute(ctx, q)
		require.NoError(t, err)
		var out []string
		for _, item := range result.Items {
			out = append(out, item["lot"].(string))
		}
		return out
	}
	balances := compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot"}}
	require.ElementsMatch(t, []string{"L1", "L5", "L6", "L8"}, lots(r.Context(), balances), "+100 USD and −100 EUR do not cancel out, and L6 is listed once; L7 holds nothing")
	positive := balances
	positive.AdvancedFilters = []filter.Item{{Field: "amount", Operator: filter.Greater, Value: "0"}}
	require.ElementsMatch(t, []string{"L1", "L5", "L6"}, lots(r.Context(), positive), "the dollars of L6 are positive in their own currency")
	negative := balances
	negative.AdvancedFilters = []filter.Item{{Field: "amount", Operator: filter.Less, Value: "0"}}
	require.Equal(t, []string{"L6"}, lots(r.Context(), negative), "and its euros are negative")

	noEuro := security.WithPolicyRules(r.Context(), []security.PolicyRule{readRule("currency", "doc.isoCode == 'EUR'", "deny")})
	require.Empty(t, lots(noEuro, negative), "a filter cannot reach the amounts of a hidden currency")
	require.ElementsMatch(t, []string{"L1", "L5", "L6", "L8"}, lots(noEuro, balances), "L6 still holds dollars; a hidden currency hides amounts, not L8's quantity")
	onlyEuro := security.WithPolicyRules(r.Context(), []security.PolicyRule{readRule("currency", "doc.isoCode == 'USD'", "deny")})
	require.ElementsMatch(t, []string{"L1", "L6", "L8"}, lots(onlyEuro, balances), "L5, held by hidden dollars alone, is dropped; L1 holds a quantity")

	// Grouped and sorted by an amount: each currency's sum is its own key.
	ordered, err := r.Compiler.Execute(r.Context(), compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot"}, GroupBy: []string{"lot"}, OrderBy: "amount", OrderDir: "asc"})
	require.NoError(t, err)
	require.Equal(t, "L6", ordered.Items[0]["lot"], "−100 EUR sorts first, not a mixed 0: %v", ordered.Items)

	hidden := security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{"debts:read": {AllowedFields: []string{"*", "-quantity", "-amount"}}})
	require.Empty(t, lots(hidden, balances), "no visible sum keeps a row")
	require.Empty(t, lots(hidden, compiler.QueryRequest{Dataset: "debts-balances_and_turnovers", Select: []string{"lot"}, Filters: map[string]any{schema.ParamFromDate: "2026-02-01"}}))
	require.ElementsMatch(t, []string{"L1", "L8"}, lots(r.Context(withoutPermission("currency:read")...), balances), "without the currency's right only quantities keep rows")
}

func withoutPermission(permission string) []string {
	var kept []string
	for _, p := range reporttest.RegisterPermissions {
		if p != permission {
			kept = append(kept, p)
		}
	}
	return kept
}

// TestRegisterDefaultsFollowTheReader: a report that selects nothing reads
// what its reader may see, a reference whose presentation is hidden by its
// ID, and the default sort over a hidden field is dropped; the metadata
// offers the same columns.
func TestRegisterDefaultsFollowTheReader(t *testing.T) {
	r := reporttest.NewRegisters(t)
	keysOf := func(items []map[string]any) []string {
		var out []string
		for key := range items[0] {
			out = append(out, key)
		}
		return out
	}
	full, err := r.Compiler.Execute(r.Context(), compiler.QueryRequest{Dataset: "debts-balances"})
	require.NoError(t, err)
	require.Contains(t, keysOf(full.Items), "organization_id__name")
	require.Contains(t, keysOf(full.Items), "amount")

	restricted := security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{
		"debts:read":        {AllowedFields: []string{"*", "-amount"}},
		"organization:read": {AllowedFields: []string{"*", "-name"}},
	})
	result, err := r.Compiler.Execute(restricted, compiler.QueryRequest{Dataset: "debts-balances"})
	require.NoError(t, err, "the default report reads only what its reader may see")
	keys := keysOf(result.Items)
	require.NotContains(t, keys, "amount")
	require.NotContains(t, keys, "organization_id__name")
	require.Contains(t, keys, "organization_id", "a hidden presentation leaves the ID")
	meta, err := r.Compiler.ReadableMeta(restricted, "debts-balances")
	require.NoError(t, err)
	var columns []string
	for _, c := range meta.Columns {
		columns = append(columns, c.Key)
	}
	require.Contains(t, columns, "organization_id")
	require.NotContains(t, columns, "organization_id__name")
	require.NotContains(t, columns, "amount")

	noPeriod := security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{"debts:read": {AllowedFields: []string{"*", "-period"}}})
	_, err = r.Compiler.Execute(noPeriod, compiler.QueryRequest{Dataset: "debts-movements", Select: []string{"lot", "quantity_receipt"}})
	require.NoError(t, err, "the default sort by a hidden period is dropped, not refused")
	_, err = r.Compiler.Execute(noPeriod, compiler.QueryRequest{Dataset: "debts-movements", Select: []string{"lot"}, OrderBy: "period"})
	requireCode(t, err, 403)
}

// TestRegisterParameterRightsComeFirst: a hidden field is refused before a
// malformed period, whatever the map order, and a hidden period refuses each
// of its parameters.
func TestRegisterParameterRightsComeFirst(t *testing.T) {
	r := reporttest.NewRegisters(t)
	noLot := security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{"debts:read": {AllowedFields: []string{"*", "-lot"}}})
	for range 20 {
		_, err := r.Compiler.Execute(noLot, compiler.QueryRequest{Dataset: "debts-balances_and_turnovers", Select: []string{"quantity_closing"},
			Filters: map[string]any{"lot": "L1", schema.ParamFromDate: "февраль"}})
		requireCode(t, err, 403)
	}
	noPeriod := security.WithFieldPolicies(r.Context(), map[string]*security.FieldPolicy{"debts:read": {AllowedFields: []string{"*", "-period"}}})
	for dataset, param := range map[string]string{
		"debts-turnovers": schema.ParamFromDate, "debts-balances_and_turnovers": schema.ParamToDate, "debts-balances": schema.ParamAsOfDate,
	} {
		_, err := r.Compiler.Execute(noPeriod, compiler.QueryRequest{Dataset: dataset, Select: []string{"lot"}, Filters: map[string]any{param: "2026-02-01"}})
		requireCode(t, err, 403)
	}
}
