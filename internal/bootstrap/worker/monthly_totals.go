package worker

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/workerjob"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

func monthlyTotalsSchemas(declared []accumulation.Declared) []*accumulation.Schema {
	var schemas []*accumulation.Schema
	for _, register := range declared {
		if schema := register.Schema(); schema.MonthlyTotals {
			schemas = append(schemas, schema)
		}
	}
	return schemas
}

// Run a bounded catch-up pass at startup and once per minute. Each boundary
// has its own transaction so historical rebuilds release database resources
// between months and can resume after worker restarts.
func runMonthlyTotals(ctx context.Context, recorder *workerjob.Recorder, schemas []*accumulation.Schema) {
	store := register_repo.NewAccumulationStore()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		for _, schema := range schemas {
			if ctx.Err() != nil {
				return
			}
			recorder.RecordIfWork(ctx, "register.monthly_totals."+schema.Key, "registers", func(ctx context.Context) (int, error) {
				until := time.Now()
				for i := range 12 {
					worked, err := store.AdvanceMonthlyTotals(ctx, schema, until)
					if err != nil || !worked {
						return i, err
					}
				}
				return 12, nil
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
