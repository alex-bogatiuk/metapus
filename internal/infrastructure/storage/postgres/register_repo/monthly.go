package register_repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// AdvanceMonthlyTotals invalidates obsolete checkpoints and builds at most
// one complete month boundary. It consumes only dirty events visible in its
// repeatable-read snapshot. Concurrent commits leave their own dirty events,
// which the read query checks atomically with the checkpoint and tail.
// Cancellation or failure rolls back the boundary and its rows together.
func (s *AccumulationStore) AdvanceMonthlyTotals(ctx context.Context, schema *accumulation.Schema, until time.Time) (bool, error) {
	if !schema.MonthlyTotals {
		return false, nil
	}
	manager := postgres.MustGetTxManager(ctx)
	if manager.GetTx(ctx) != nil {
		return false, fmt.Errorf("monthly totals need their own transaction")
	}
	opts := postgres.DefaultTxOptions()
	opts.IsolationLevel = pgx.RepeatableRead
	months, totals, dirty := quote(schema.MonthlyBoundariesTable()), quote(schema.MonthlyTotalsTable()), quote(schema.MonthlyDirtyTable())
	worked := false
	err := manager.RunInTransactionWithOptions(ctx, opts, func(ctx context.Context) error {
		q := manager.GetQuerier(ctx)
		var locked bool
		if err := q.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtext($1), $2)", schema.Table, int32(0x4d48544f)).Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return nil
		}
		// The cascading foreign key removes checkpoint data with its publication
		// marker. Events arriving after this snapshot are not deleted.
		if _, err := q.Exec(ctx, "DELETE FROM "+months+" WHERE _boundary >= (SELECT min(_boundary) FROM "+dirty+")"); err != nil {
			return fmt.Errorf("invalidate monthly totals: %w", err)
		}
		if _, err := q.Exec(ctx, "DELETE FROM "+dirty); err != nil {
			return fmt.Errorf("consume monthly invalidations: %w", err)
		}
		var previous *time.Time
		if err := q.QueryRow(ctx, "SELECT max(_boundary) FROM "+months).Scan(&previous); err != nil {
			return err
		}
		var boundary time.Time
		if previous != nil {
			boundary = utcMonth(*previous).AddDate(0, 1, 0)
		} else {
			var earliest *time.Time
			if err := q.QueryRow(ctx, "SELECT min(period) FROM "+quote(schema.MovementsTable())).Scan(&earliest); err != nil {
				return err
			}
			if earliest == nil {
				return nil
			}
			boundary = utcMonth(*earliest).AddDate(0, 1, 0)
		}
		if boundary.After(utcMonth(until)) {
			return nil
		}
		if _, err := q.Exec(ctx, "INSERT INTO "+months+" (_boundary) VALUES ($1::date)", boundary); err != nil {
			return fmt.Errorf("publish checkpoint marker: %w", err)
		}
		dimensions := quoted(schema.DimensionColumns())
		resources := quoted(schema.ResourceColumns())
		dimensionsSQL, resourcesSQL := strings.Join(dimensions, ", "), strings.Join(resources, ", ")
		signed, sums, nonzero := make([]string, 0, len(resources)), make([]string, 0, len(resources)), make([]string, 0, len(resources))
		for _, field := range resources {
			signed = append(signed, "CASE WHEN record_type = 'receipt' THEN "+field+"::numeric ELSE -"+field+"::numeric END AS "+field)
			sums = append(sums, "SUM("+field+")")
			nonzero = append(nonzero, "SUM("+field+") <> 0")
		}
		const boundaryInstant = "($1::date::timestamp AT TIME ZONE 'UTC')"
		movements := "SELECT " + dimensionsSQL + ", " + strings.Join(signed, ", ") + " FROM " + quote(schema.MovementsTable()) + " WHERE period < " + boundaryInstant
		var args []any
		args = append(args, boundary)
		if previous != nil {
			movements += " AND period >= ($2::date::timestamp AT TIME ZONE 'UTC')"
			movements += " UNION ALL SELECT " + dimensionsSQL + ", " + resourcesSQL + " FROM " + totals + " WHERE _boundary=$2::date"
			args = append(args, *previous)
		}
		insert := "INSERT INTO " + totals + " (_boundary, " + dimensionsSQL + ", " + resourcesSQL + ") SELECT $1::date, " + dimensionsSQL + ", " + strings.Join(sums, ", ") + " FROM (" + movements + ") AS source GROUP BY " + dimensionsSQL + " HAVING " + strings.Join(nonzero, " OR ")
		if _, err := q.Exec(ctx, insert, args...); err != nil {
			return fmt.Errorf("build monthly checkpoint: %w", err)
		}
		worked = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return worked, nil
}

func utcMonth(date time.Time) time.Time {
	date = date.UTC()
	return time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC)
}
