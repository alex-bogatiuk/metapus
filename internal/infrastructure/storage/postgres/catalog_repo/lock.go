package catalog_repo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// _catalogLockClass is shared by catalog and hierarchy writes.
const _catalogLockClass int32 = 0x4d485952

// ErrCatalogBusy means the catalog lock could not be acquired within lock_timeout.
var ErrCatalogBusy = errors.New("catalog lock timed out")

// LockCatalog takes an exclusive catalog lock in the current transaction.
func LockCatalog(ctx context.Context, def entity.Definition) error {
	tx, err := catalogLockTransaction(ctx, def)
	if err != nil {
		return err
	}
	return lockCatalog(ctx, tx, def.Table)
}

// LockCatalogShared takes a shared catalog lock in the current transaction.
func LockCatalogShared(ctx context.Context, def entity.Definition) error {
	tx, err := catalogLockTransaction(ctx, def)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1, $2::regclass::oid::int)", _catalogLockClass, def.Table)
	return err
}

// LockCatalogWithTimeout bounds the exclusive lock wait without extending an
// existing lock_timeout. On a database error the caller must roll back.
func LockCatalogWithTimeout(ctx context.Context, def entity.Definition, timeout time.Duration) error {
	tx, err := catalogLockTransaction(ctx, def)
	if err != nil {
		return err
	}
	var previous string
	var previousMS int64
	if err := tx.QueryRow(ctx, `
		SELECT current_setting('lock_timeout'), setting::bigint FROM pg_settings WHERE name = 'lock_timeout'
	`).Scan(&previous, &previousMS); err != nil {
		return fmt.Errorf("read catalog lock timeout: %w", err)
	}
	timeoutMS := max(1, timeout.Milliseconds())
	changed := previousMS == 0 || timeoutMS < previousMS
	if changed {
		if err := postgres.SetLocalLockTimeout(ctx, tx, strconv.FormatInt(timeoutMS, 10)+"ms"); err != nil {
			return fmt.Errorf("set catalog lock timeout: %w", err)
		}
	}
	if err := lockCatalog(ctx, tx, def.Table); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
			return ErrCatalogBusy
		}
		return err
	}
	if changed {
		if err := postgres.SetLocalLockTimeout(ctx, tx, previous); err != nil {
			return fmt.Errorf("restore catalog lock timeout: %w", err)
		}
	}
	return nil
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
	// A snapshot established before waiting must see the previous writer's commit.
	var isolation string
	if err := tx.QueryRow(ctx, "SHOW transaction_isolation").Scan(&isolation); err != nil {
		return nil, err
	}
	if isolation != string(pgx.ReadCommitted) {
		return nil, apperror.NewValidation("catalog locks require read committed isolation")
	}
	return tx, nil
}

func lockCatalog(ctx context.Context, tx *postgres.Tx, table string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1, $2::regclass::oid::int)", _catalogLockClass, table)
	return err
}
