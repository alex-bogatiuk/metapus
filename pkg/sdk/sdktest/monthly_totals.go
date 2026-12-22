package sdktest

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

// AdvanceMonthlyTotals does one step of the worker's upkeep of a register
// with Definition.MonthlyTotals: it builds the earliest missing month
// boundary up to until, and reports false when there is none left.
func AdvanceMonthlyTotals(ctx context.Context, register accumulation.Declared, until time.Time) (bool, error) {
	return register_repo.NewAccumulationStore().AdvanceMonthlyTotals(ctx, register.Schema(), until)
}
