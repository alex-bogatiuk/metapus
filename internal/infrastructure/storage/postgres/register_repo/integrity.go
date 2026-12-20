package register_repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// _rebuildLockTimeout bounds each lock wait of a rebuild: new postings of the
// register queue behind a waiting table lock, so the wait is short.
const _rebuildLockTimeout = "500ms"

var _ accumulation.IntegrityStore = (*AccumulationStore)(nil)

// CheckBalances compares the stored balances with the sums of the movements.
// One statement reads one snapshot, so a posting running at the same time is
// seen in both tables or in neither.
func (s *AccumulationStore) CheckBalances(ctx context.Context, schema *accumulation.Schema) (accumulation.IntegrityReport, error) {
	report := accumulation.IntegrityReport{
		RegisterKey: schema.Key, RegisterLabel: schema.Label, BalancesTable: schema.BalancesTable(),
		CheckedAt: time.Now().UTC(), Samples: []accumulation.BalanceDrift{},
	}
	driftSQL, err := s.driftSQL(schema)
	if err != nil {
		return report, err
	}
	dimensions, resources := schema.DimensionColumns(), schema.ResourceColumns()
	txm := postgres.MustGetTxManager(ctx)
	err = txm.ReadOnly(ctx, func(ctx context.Context) error {
		q := txm.GetQuerier(ctx)
		rows, err := q.Query(ctx, driftSQL, accumulation.IntegritySampleLimit)
		if err != nil {
			return fmt.Errorf("compare balances of %s: %w", schema.Key, err)
		}
		defer rows.Close()
		values := make([]string, len(dimensions)+2*len(resources))
		targets := []any{&report.Mismatches}
		for i := range values {
			targets = append(targets, &values[i])
		}
		for rows.Next() {
			if err := rows.Scan(targets...); err != nil {
				return fmt.Errorf("scan balance drift of %s: %w", schema.Key, err)
			}
			rest := values[len(dimensions):]
			report.Samples = append(report.Samples, accumulation.BalanceDrift{
				Dimensions: byColumn(dimensions, values), Stored: byColumn(resources, rest), Computed: byColumn(resources, rest[len(resources):]),
			})
		}
		return rows.Err()
	})
	return report, err
}

// RebuildBalances writes the balances the movements sum up to, touching only
// the rows that differ. The lock lets readers through and holds back writers:
// a posting between the sum and the write would be lost.
func (s *AccumulationStore) RebuildBalances(ctx context.Context, schema *accumulation.Schema) (accumulation.RebuildBalancesResult, error) {
	var result accumulation.RebuildBalancesResult
	tx := postgres.MustGetTxManager(ctx).GetTx(ctx)
	if tx == nil {
		return result, fmt.Errorf("a balance rebuild needs a transaction")
	}
	rebuildSQL, err := s.rebuildSQL(schema)
	if err != nil {
		return result, err
	}
	// Any other isolation could sum the movements as they were before the lock.
	var isolation string
	if err := tx.QueryRow(ctx, "SHOW transaction_isolation").Scan(&isolation); err != nil {
		return result, fmt.Errorf("read rebuild isolation: %w", err)
	}
	if isolation != "read committed" {
		return result, fmt.Errorf("a balance rebuild needs read committed isolation, not %s", isolation)
	}
	if err := postgres.SetLocalLockTimeout(ctx, tx, _rebuildLockTimeout); err != nil {
		return result, fmt.Errorf("set rebuild lock timeout: %w", err)
	}
	// The order of a posting: the movements first, then their trigger writes
	// the balances.
	_, err = tx.Exec(ctx, fmt.Sprintf("LOCK TABLE %s, %s IN SHARE ROW EXCLUSIVE MODE", quote(schema.MovementsTable()), quote(schema.BalancesTable())))
	if err == nil {
		err = tx.QueryRow(ctx, rebuildSQL).Scan(&result.WrittenRows, &result.DeletedRows)
	}
	if state := postgres.SQLState(err); state == "55P03" || state == "40P01" {
		return result, fmt.Errorf("%w: %w", accumulation.ErrRegisterBusy, err)
	}
	if err != nil {
		return result, fmt.Errorf("rebuild balances of %s: %w", schema.Key, err)
	}
	return result, nil
}

// AnalyzeTable refreshes the planner statistics of a register's table.
func (s *AccumulationStore) AnalyzeTable(ctx context.Context, table string) error {
	if _, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "ANALYZE "+quote(table)); err != nil {
		return fmt.Errorf("analyze %s: %w", table, err)
	}
	return nil
}

// computedSQL sums the movements into the balances they make, without the
// combinations that come to zero.
func (s *AccumulationStore) computedSQL(schema *accumulation.Schema) (string, error) {
	sql, _, err := s.sums(schema).GroupBy(quoted(schema.DimensionColumns())...).Having(nonZero(schema, "SUM")).ToSql()
	if err != nil {
		return "", fmt.Errorf("build movement sums: %w", err)
	}
	return sql, nil
}

// driftSQL selects the combinations whose balance differs: how many there are,
// the dimensions, the stored resources and the computed ones.
func (s *AccumulationStore) driftSQL(schema *accumulation.Schema) (string, error) {
	computed, err := s.computedSQL(schema)
	if err != nil {
		return "", err
	}
	dimensions := quoted(schema.DimensionColumns())
	columns := make([]string, 0, len(dimensions))
	for _, d := range dimensions {
		columns = append(columns, d+"::text")
	}
	var stored, summed, differs []string
	for _, r := range quoted(schema.ResourceColumns()) {
		stored = append(stored, fmt.Sprintf("COALESCE(b.%s, 0)::text", r))
		summed = append(summed, fmt.Sprintf("COALESCE(m.%s, 0)::text", r))
		differs = append(differs, fmt.Sprintf("COALESCE(b.%[1]s, 0) <> COALESCE(m.%[1]s, 0)", r))
	}
	list := strings.Join(dimensions, ", ")
	return fmt.Sprintf(`
		WITH computed AS (%s)
		SELECT COUNT(*) OVER (), %s, %s, %s
		FROM %s b FULL JOIN computed m USING (%s)
		WHERE %s
		ORDER BY %s
		LIMIT $1`,
		computed, strings.Join(columns, ", "), strings.Join(stored, ", "), strings.Join(summed, ", "),
		quote(schema.BalancesTable()), list, strings.Join(differs, " OR "), list), nil
}

// rebuildSQL sums the movements once, writes the balances that differ and
// deletes the rows no sum stands behind; it returns how many of each. Zero
// rows stay as they are.
func (s *AccumulationStore) rebuildSQL(schema *accumulation.Schema) (string, error) {
	computed, err := s.computedSQL(schema)
	if err != nil {
		return "", err
	}
	dimensions, resources := quoted(schema.DimensionColumns()), quoted(schema.ResourceColumns())
	each := func(columns []string, format, separator string) string {
		parts := make([]string, len(columns))
		for i, c := range columns {
			parts[i] = fmt.Sprintf(format, c)
		}
		return strings.Join(parts, separator)
	}
	same := each(dimensions, "b.%[1]s = m.%[1]s", " AND ")
	list, sums := strings.Join(dimensions, ", "), strings.Join(resources, ", ")
	return fmt.Sprintf(`
		WITH computed AS MATERIALIZED (%[1]s),
		written AS (
			INSERT INTO %[2]s (%[3]s, %[4]s, updated_at)
			SELECT %[3]s, %[4]s, NOW() FROM computed m
			WHERE NOT EXISTS (SELECT 1 FROM %[2]s b WHERE %[5]s AND %[6]s)
			ON CONFLICT (%[3]s) DO UPDATE SET %[7]s, updated_at = NOW()
			RETURNING 1
		),
		deleted AS (
			DELETE FROM %[2]s b
			WHERE (%[8]s) AND NOT EXISTS (SELECT 1 FROM computed m WHERE %[5]s)
			RETURNING 1
		)
		SELECT (SELECT COUNT(*) FROM written), (SELECT COUNT(*) FROM deleted)`,
		computed, quote(schema.BalancesTable()), list, sums, same,
		each(resources, "b.%[1]s = m.%[1]s", " AND "),
		each(resources, "%[1]s = EXCLUDED.%[1]s", ", "),
		each(resources, "b.%s <> 0", " OR ")), nil
}

// byColumn names the first values by columns.
func byColumn(columns, values []string) map[string]string {
	named := make(map[string]string, len(columns))
	for i, c := range columns {
		named[c] = values[i]
	}
	return named
}
