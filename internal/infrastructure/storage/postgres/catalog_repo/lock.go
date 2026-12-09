package catalog_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// ErrCatalogBusy means the catalog lock could not be acquired within lock_timeout.
var ErrCatalogBusy = errors.New("catalog lock timed out")

// LockCatalog takes an exclusive catalog lock in the current transaction.
func LockCatalog(ctx context.Context, def entity.Definition) error {
	tx, err := catalogLockTransaction(ctx, def)
	if err != nil {
		return err
	}
	return postgres.LockRelation(ctx, tx, def.Table, false, 0)
}

// LockCatalogShared takes a shared catalog lock in the current transaction.
func LockCatalogShared(ctx context.Context, def entity.Definition) error {
	tx, err := catalogLockTransaction(ctx, def)
	if err != nil {
		return err
	}
	return postgres.LockRelation(ctx, tx, def.Table, true, 0)
}

// LockCatalogWithTimeout bounds the exclusive lock wait without extending an
// existing lock_timeout. On a database error the caller must roll back.
func LockCatalogWithTimeout(ctx context.Context, def entity.Definition, timeout time.Duration) error {
	tx, err := catalogLockTransaction(ctx, def)
	if err != nil {
		return err
	}
	err = postgres.LockRelation(ctx, tx, def.Table, false, max(time.Millisecond, timeout))
	if errors.Is(err, postgres.ErrRelationBusy) {
		return fmt.Errorf("%w: %w", ErrCatalogBusy, err)
	}
	return err
}

// LockCodeSeries waits for exclusive writers of the catalog before a code is
// taken from its series; writers numbering codes share the lock.
func (r *BaseCatalogRepo[T]) LockCodeSeries(ctx context.Context) error {
	return LockCatalogShared(ctx, entity.Definition{Kind: entity.CatalogKind, Table: r.tableName})
}

func catalogLockTransaction(ctx context.Context, def entity.Definition) (*postgres.Tx, error) {
	if def.Kind != entity.CatalogKind || def.Table == "" {
		return nil, fmt.Errorf("catalog lock requires a catalog definition with a table")
	}
	manager, err := tenant.GetTxManager(ctx)
	if err != nil {
		return nil, fmt.Errorf("catalog lock requires a transaction: %w", err)
	}
	txm, ok := manager.(*postgres.TxManager)
	if !ok || txm == nil {
		return nil, fmt.Errorf("catalog lock requires a PostgreSQL transaction manager")
	}
	tx := txm.GetTx(ctx)
	if tx == nil {
		return nil, fmt.Errorf("catalog lock requires a transaction")
	}
	return tx, nil
}
