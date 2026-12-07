package currency

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/domain"
)

// Repository defines the interface for Currency persistence.
type Repository interface {
	domain.CatalogRepository[*Currency]

	// FindByISOCode retrieves currency by ISO code (unique within tenant).
	FindByISOCode(ctx context.Context, isoCode string) (*Currency, error)

	// LockWrites serializes writes that may change the base currency.
	LockWrites(ctx context.Context) error

	// ClearBase clears the base flag on all currencies (before setting new base).
	ClearBase(ctx context.Context) error

	// GetBaseCurrency retrieves the base (accounting) currency.
	GetBaseCurrency(ctx context.Context) (*Currency, error)
}
