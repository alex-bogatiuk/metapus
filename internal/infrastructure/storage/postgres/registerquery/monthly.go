// Package registerquery builds SQL shared by storage and reporting adapters.
package registerquery

import (
	"fmt"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Monthly is the registered physical schema of a cumulative balance source.
type Monthly struct {
	Movements, Totals, Boundaries, Dirty string
	Dimensions, Resources                []string
}

func ForSchema(s *accumulation.Schema) Monthly {
	return Monthly{Movements: s.MovementsTable(), Totals: s.MonthlyTotalsTable(), Boundaries: s.MonthlyBoundariesTable(), Dirty: s.MonthlyDirtyTable(), Dimensions: s.DimensionColumns(), Resources: s.ResourceColumns()}
}

func ForMetadata(m *metadata.RegisterMeta) Monthly {
	source := Monthly{Movements: m.MovementsTable, Totals: m.MonthlyTotalsTable, Boundaries: m.MonthlyBoundariesTable, Dirty: m.MonthlyDirtyTable}
	for _, f := range m.Dimensions {
		if f.Type == metadata.RegisterTypedRef {
			source.Dimensions = append(source.Dimensions, f.Column+"_type", f.Column+"_id")
		} else {
			source.Dimensions = append(source.Dimensions, f.Column)
		}
	}
	for _, f := range m.Resources {
		source.Resources = append(source.Resources, f.Column)
	}
	return source
}

func quote(name string) string { return pgx.Identifier{name}.Sanitize() }

// Choose executes exactly one of two aggregate plans in one SQL snapshot.
// A missing or invalid checkpoint uses the original bigint movement aggregate
// and its normal query plan. Only the valid-checkpoint branch combines numeric
// checkpoint rows with movements. The guarded branches let PostgreSQL skip
// scanning the unused source entirely.
func (m Monthly) Choose(aggregate squirrel.SelectBuilder, cutoff, until time.Time, alias string) squirrel.SelectBuilder {
	boundarySQL := fmt.Sprintf(`WITH checkpoint AS MATERIALIZED (
 SELECT max(_boundary) AS day FROM %s
 WHERE _boundary <= date_trunc('month', ?::timestamptz AT TIME ZONE 'UTC')::date
 AND _boundary < COALESCE((SELECT min(_boundary) FROM %s), 'infinity'::date)
 )`, quote(m.Boundaries), quote(m.Dirty))
	const day = "(SELECT day FROM checkpoint)"
	// A checkpoint represents the net balance strictly before its boundary.
	// Its synthetic receipt participates only in opening/closing balances.
	live := squirrel.Select("m.period", "m.record_type").From(quote(m.Movements) + " AS m").
		Where("m.period >= (SELECT day::timestamp AT TIME ZONE 'UTC' FROM checkpoint)")
	if !until.IsZero() {
		live = live.Where(squirrel.Lt{"m.period": until})
	}
	saved := squirrel.Select("t._boundary::timestamp AT TIME ZONE 'UTC' - interval '1 microsecond' AS period", "'receipt'::text AS record_type").
		From(quote(m.Totals) + " AS t").Where("t._boundary = " + day)
	for _, field := range m.Dimensions {
		live = live.Column("m." + quote(field))
		saved = saved.Column("t." + quote(field))
	}
	for _, field := range m.Resources {
		live = live.Column("m." + quote(field))
		saved = saved.Column("t." + quote(field))
	}
	tail := live.SuffixExpr(squirrel.Expr("UNION ALL ?", saved))
	// OFFSET 0 prevents the optimizer from pushing the validity guard
	// down into a parallel scan. In the covered case no history workers
	// should be started just to evaluate a false one-time filter.
	direct := squirrel.Select("*").FromSelect(aggregate.Offset(0), "original").Where(day + " IS NULL")
	cached := squirrel.Select("*").FromSelect(aggregate.FromSelect(tail, alias).Offset(0), "cached").Where(day + " IS NOT NULL")
	choice := direct.Prefix(boundarySQL, cutoff).SuffixExpr(squirrel.Expr("UNION ALL ?", cached))
	return squirrel.Select("*").FromSelect(choice, "monthly")
}
