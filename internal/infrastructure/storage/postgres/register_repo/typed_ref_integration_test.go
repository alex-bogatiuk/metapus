//go:build integration

package register_repo_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type pairMovement struct {
	entity.MovementBase
	Target entity.TypedRef `db:"target" json:"target" register:"dimension" meta:"refs:a|b"`
	Units  types.Quantity  `db:"units" json:"units" register:"resource"`
	Weight types.Quantity  `db:"weight" json:"weight" register:"resource"`
}

func TestTypedRefDimension(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{IsAdmin: true})
	reg := accumulation.New[pairMovement](accumulation.Definition{Key: "pairs", Label: "Pairs", Table: "reg_pairs", Kind: accumulation.Balances, NonNegative: true})
	store := register_repo.NewAccumulationStore()
	reg.Bind(store)
	schema := reg.Schema()
	_, err := tenant.Pool.Exec(ctx, migration.AccumulationDDL(schema))
	require.NoError(t, err)
	db := stdlib.OpenDBFromPool(tenant.Pool)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	check := func() error { return migration.CheckAccumulationRegisters(ctx, db, []*accumulation.Schema{schema}) }
	require.NoError(t, check())
	first, second, recorder := id.New(), id.New(), id.New()
	now := time.Now().UTC()
	refs := []entity.TypedRef{{Type: "A", ID: first}, {Type: "B", ID: second}, {Type: "A", ID: second}, {Type: "B", ID: first}}
	var rows []accumulation.Movement
	for i, ref := range refs {
		rows = append(rows, &pairMovement{MovementBase: entity.NewMovementBase(recorder, "Owner", 1, now, entity.RecordTypeReceipt), Target: ref, Units: types.Quantity(i + 1), Weight: 1})
	}
	require.NoError(t, store.CreateMovements(ctx, schema, rows))
	assertRows := func(got []pairMovement, indices ...int) {
		t.Helper()
		var want, actual []pairMovement
		for _, i := range indices {
			want = append(want, pairMovement{Target: refs[i], Units: types.Quantity(i + 1), Weight: 1})
		}
		for _, r := range got {
			r.MovementBase = entity.MovementBase{}
			actual = append(actual, r)
		}
		require.ElementsMatch(t, want, actual)
	}
	for _, tt := range []struct {
		give accumulation.Filter
		want int
	}{{accumulation.Filter{"target": refs[0]}, 1}, {accumulation.Filter{"target": refs[:2]}, 2}, {accumulation.Filter{"target_type": "A"}, 2}} {
		got, err := reg.Balances(ctx, tt.give)
		require.NoError(t, err)
		if _, byType := tt.give["target_type"]; byType {
			assertRows(got, 0, 2)
		} else if tt.want == 1 {
			assertRows(got, 0)
		} else {
			assertRows(got, 0, 1)
		}
		if _, ok := tt.give["target"]; ok {
			for _, row := range got {
				require.Contains(t, refs[:tt.want], row.Target)
			}
		}
	}
	got, err := reg.Movements(ctx, recorder)
	require.NoError(t, err)
	assertRows(got, 0, 1, 2, 3)
	got, err = reg.BalancesAt(ctx, now.Add(time.Hour), nil)
	require.NoError(t, err)
	assertRows(got, 0, 1, 2, 3)
	got, err = reg.Turnovers(ctx, now.Add(-time.Hour), now.Add(time.Hour), nil)
	require.NoError(t, err)
	assertRows(got, 0, 1, 2, 3)
	require.NoError(t, store.SelectRecorderTotals(ctx, schema, recorder, &got))
	assertRows(got, 0, 1, 2, 3)
	require.NoError(t, store.SelectBalancesOf(ctx, schema, [][]any{{refs[0]}}, &got))
	require.Len(t, got, 1)
	assertRows(got, 0)
	t.Run("rebuild keeps references of two types with one ID apart", func(t *testing.T) {
		_, err := tenant.Pool.Exec(ctx, "UPDATE reg_pairs_balances SET units = 9 WHERE target_type = 'A' AND target_id = $1", first)
		require.NoError(t, err)
		_, err = tenant.Pool.Exec(ctx, "DELETE FROM reg_pairs_balances WHERE target_type = 'B' AND target_id = $1", first)
		require.NoError(t, err)
		report, err := store.CheckBalances(ctx, schema)
		require.NoError(t, err)
		require.Equal(t, 2, report.Mismatches)
		require.NoError(t, tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			result, err := store.RebuildBalances(ctx, schema)
			require.Equal(t, accumulation.RebuildBalancesResult{WrittenRows: 2}, result)
			return err
		}))
		got, err := reg.Balances(ctx, nil)
		require.NoError(t, err)
		assertRows(got, 0, 1, 2, 3)
	})
	t.Run("TestZeroBalancesAreRemoved", func(t *testing.T) {
		count := func(want int) {
			var n int
			require.NoError(t, tenant.Pool.QueryRow(ctx, "SELECT count(*) FROM reg_pairs_balances").Scan(&n))
			require.Equal(t, want, n)
		}
		offset := id.New()
		expense := &pairMovement{MovementBase: entity.NewMovementBase(offset, "Owner", 1, now, entity.RecordTypeExpense), Target: refs[0], Units: 1}
		require.NoError(t, store.CreateMovements(ctx, schema, []accumulation.Movement{expense}))
		count(4)
		expense.LineID = id.New()
		expense.Units = 0
		expense.Weight = 1
		require.NoError(t, store.CreateMovements(ctx, schema, []accumulation.Movement{expense}))
		count(3)
		balances, err := reg.Balances(ctx, nil)
		require.NoError(t, err)
		require.Len(t, balances, 3)
		for _, balance := range balances {
			require.NotEqual(t, refs[0], balance.Target)
		}
		moves, err := reg.Movements(ctx, offset)
		require.NoError(t, err)
		require.Len(t, moves, 2)
		for _, read := range []func() ([]pairMovement, error){
			func() ([]pairMovement, error) { return reg.BalancesAt(ctx, now.Add(time.Hour), nil) },
			func() ([]pairMovement, error) {
				return reg.Turnovers(ctx, now.Add(-time.Hour), now.Add(time.Hour), nil)
			},
		} {
			totals, err := read()
			require.NoError(t, err)
			require.ElementsMatch(t, balances, totals)
		}

		require.NoError(t, store.DeleteMovements(ctx, schema, offset, 2))
		count(4)
		require.NoError(t, store.DeleteMovements(ctx, schema, recorder, 2))
		count(0)
	})
	for _, tc := range []struct{ damage, want string }{
		{`DROP TRIGGER trg_reg_pairs_balances_insert ON reg_pairs_movements;
 CREATE TRIGGER trg_reg_pairs_balances_insert AFTER INSERT ON reg_pairs_movements REFERENCING NEW TABLE AS new_rows
 FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_pairs_balances','target_type,target_id','units,weight')`, "no AFTER INSERT statement trigger"},
		{"ALTER TABLE reg_pairs_balances ALTER COLUMN target_type TYPE integer USING 1", "reg_pairs_balances.target_type is integer, not text"},
		{"ALTER TABLE reg_pairs_movements DROP COLUMN target_id", "reg_pairs_movements has no column target_id"},
	} {
		require.NoError(t, check())
		_, err = tenant.Pool.Exec(ctx, tc.damage)
		require.NoError(t, err)
		err = check()
		require.Error(t, err)
		diagnosis, _, _ := strings.Cut(err.Error(), "expected:")
		require.Contains(t, diagnosis, tc.want)
		_, err = tenant.Pool.Exec(ctx, "DROP TABLE reg_pairs_movements, reg_pairs_balances;"+migration.AccumulationDDL(schema))
		require.NoError(t, err)
		require.NoError(t, check())
	}
}
