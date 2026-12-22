// Package registers stores the movements of hand-written accumulation
// registers in PostgreSQL. The platform stores declarative ones itself.
package registers

import (
	"context"

	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

type (
	// BaseAccumulationRepo writes a register's movements (COPY inside the
	// posting transaction). Embed it in the register's repository and add its own queries.
	BaseAccumulationRepo[T any] = core.BaseAccumulationRepo[T]
	// MovementRowMapper flattens a movement into its columns' values.
	MovementRowMapper[T any] = core.MovementRowMapper[T]
)

// NewBaseAccumulationRepo returns the repository of the movements table with
// columns, in the order mapper returns their values.
func NewBaseAccumulationRepo[T any](table string, columns []string, mapper MovementRowMapper[T]) BaseAccumulationRepo[T] {
	return core.NewBaseAccumulationRepo(table, columns, mapper)
}

type (
	ExchangeRateRepo = core.ExchangeRateRepo
)

func NewExchangeRateRepo() *core.ExchangeRateRepo { return core.NewExchangeRateRepo() }

func RateSnapshot(ctx context.Context, fn func(context.Context) error) error {
	return core.RateSnapshot(ctx, fn)
}
