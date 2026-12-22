//go:build integration

package compiler_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/reporttest"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

func TestMonthlyRegisterReports(t *testing.T) {
	r := reporttest.NewMonthlyRegisters(t)
	ctx := r.Context()
	store := register_repo.NewAccumulationStore()
	until := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	rebuild := func(want int) {
		t.Helper()
		for i := 0; i <= want; i++ {
			worked, err := store.AdvanceMonthlyTotals(ctx, r.Debts, until)
			require.NoError(t, err)
			require.Equal(t, i < want, worked)
		}
	}
	// A second currency and a negative opening balance must stay independent.
	eur := id.New()
	_, err := r.DB.Pool.Exec(ctx, `INSERT INTO report_currency VALUES($1,'EUR',2)`, eur)
	require.NoError(t, err)
	_, err = r.DB.Pool.Exec(ctx, `INSERT INTO reg_report_debts_movements(line_id,recorder_id,recorder_type,recorder_version,period,record_type,created_at,organization_id,lot,basis_type,basis_id,currency_id,quantity,amount)
 VALUES($1,$2,'Invoice',1,'2026-01-20T12:00:00Z','expense',now(),$3,'EUR-lot','Invoice',$2,$4,10000,100)`, id.New(), r.Invoice, r.OrgA, eur)
	require.NoError(t, err)
	// A Moscow date and an explicit timestamp exercise both sides of UTC checkpoints.
	balance := compiler.QueryRequest{Dataset: "debts-balances", Select: []string{"lot", "basis", "quantity", "amount"}, Filters: map[string]any{schema.ParamAsOfDate: "2026-03-02"}}
	statement := compiler.QueryRequest{Dataset: "debts-balances_and_turnovers", Select: []string{"lot", "basis", "quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing", "amount_closing"}, Filters: map[string]any{schema.ParamFromDate: "2026-03-02", schema.ParamToDate: "2026-03-31"}}
	scoped := security.WithDataScope(ctx, &security.DataScope{Dimensions: map[string][]string{"organization": {r.OrgA.String()}}})
	cel := security.WithPolicyRules(scoped, []security.PolicyRule{readRule("debts", "doc.recordType == 'expense'", "deny")})
	execute := func(ctx context.Context, q compiler.QueryRequest) []map[string]any {
		t.Helper()
		result, err := r.Compiler.Execute(ctx, q)
		require.NoError(t, err)
		return result.Items
	}
	// Capture the direct sums before a checkpoint exists, for every scope and query.
	queries := []compiler.QueryRequest{balance, statement, february("balances_and_turnovers", "quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing"), {Dataset: "debts-balances", Select: []string{"lot", "quantity"}, Filters: map[string]any{schema.ParamAsOfDate: "2026-02-01T00:00:00Z"}}}
	readers := []context.Context{ctx, scoped, cel}
	var expected [][]map[string]any
	for _, reader := range readers {
		for _, q := range queries {
			expected = append(expected, execute(reader, q))
		}
	}
	rebuild(3)
	n := 0
	for _, reader := range readers {
		for _, q := range queries {
			require.ElementsMatch(t, expected[n], execute(reader, q))
			n++
		}
	}
	require.Equal(t, "119", byLot(t, ctx, r, balance)["L1"]["quantity"])
	require.Equal(t, "112", byLot(t, scoped, r, balance)["L1"]["quantity"])
	eurRow := byLot(t, scoped, r, balance)["EUR-lot"]
	require.Equal(t, "-1", eurRow["quantity"])
	require.Equal(t, "-100", eurRow["amount"])
	require.Equal(t, eur.String(), eurRow["currency_id"])

	// Backdated movements are deleted/replaced, as in a repost. An uncommitted
	// writer overlaps checkpoint construction; its dirty event must survive the
	// rebuild and fence later readers when the transaction commits.
	insert := `INSERT INTO reg_report_debts_movements(line_id,recorder_id,recorder_type,recorder_version,period,record_type,created_at,organization_id,lot,basis_type,basis_id,currency_id,quantity,amount)
 VALUES($1,$2,'Invoice',2,'2026-01-20T12:00:00Z','receipt',now(),$3,'L1','Invoice',$2,$4,10000,100)`
	line := id.New()
	tx, err := r.DB.Pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(context.Background()) //nolint:errcheck
	_, err = tx.Exec(ctx, insert, line, r.Invoice, r.OrgA, r.USD)
	require.NoError(t, err)
	// Rebuild May while the old change is still invisible.
	worked, err := store.AdvanceMonthlyTotals(ctx, r.Debts, until.AddDate(0, 1, 0))
	require.NoError(t, err)
	require.True(t, worked)
	require.Equal(t, "119", byLot(t, ctx, r, balance)["L1"]["quantity"])
	require.NoError(t, tx.Commit(ctx))
	require.Equal(t, "120", byLot(t, ctx, r, balance)["L1"]["quantity"])
	require.Equal(t, "113", byLot(t, scoped, r, statement)["L1"]["quantity_opening"])
	rebuild(3)
	require.Equal(t, "120", byLot(t, ctx, r, balance)["L1"]["quantity"])
	// Reversal rolls back both movement and invalidation on a failed posting.
	tx, err = r.DB.Pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, "DELETE FROM reg_report_debts_movements WHERE line_id=$1", line)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback(ctx))
	var dirty int
	require.NoError(t, r.DB.Pool.QueryRow(ctx, "SELECT count(*) FROM reg_report_debts_month_dirty").Scan(&dirty))
	require.Zero(t, dirty)
	_, err = r.DB.Pool.Exec(ctx, "DELETE FROM reg_report_debts_movements WHERE line_id=$1", line)
	require.NoError(t, err)
	require.Equal(t, "119", byLot(t, ctx, r, balance)["L1"]["quantity"])
	rebuild(3)
	require.Equal(t, "119", byLot(t, ctx, r, balance)["L1"]["quantity"])
}
