package postgres

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
)

const _optionLockClass int32 = 0x4d484f50

type optionWriteLockKey struct{}

type OptionsRepo struct{}

var _ options.Repository = (*OptionsRepo)(nil)

func NewOptionsRepo() *OptionsRepo { return &OptionsRepo{} }

func (*OptionsRepo) Stored(ctx context.Context) (map[string]bool, error) {
	q := MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT key, enabled FROM sys_functional_options`)
	if err != nil {
		return nil, fmt.Errorf("read functional options: %w", err)
	}
	defer rows.Close()

	result := make(map[string]bool)
	for rows.Next() {
		var key string
		var enabled bool
		if err := rows.Scan(&key, &enabled); err != nil {
			return nil, fmt.Errorf("scan functional option: %w", err)
		}
		result[key] = enabled
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read functional options: %w", err)
	}
	return result, nil
}

// StoredHeld takes the writers' lock shared. The statement that reads the
// options comes after the wait, so it sees what the writer committed.
func (r *OptionsRepo) StoredHeld(ctx context.Context) (map[string]bool, error) {
	tx := MustGetTxManager(ctx).GetTx(ctx)
	if tx == nil {
		return nil, fmt.Errorf("holding functional options requires a transaction")
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared($1, 0)`, _optionLockClass); err != nil {
		return nil, fmt.Errorf("hold functional options: %w", err)
	}
	return r.Stored(ctx)
}

func (*OptionsRepo) WithWriteLock(ctx context.Context, fn func(context.Context) error) error {
	txm := MustGetTxManager(ctx)
	return txm.RunInTransaction(ctx, func(ctx context.Context) error {
		tx := txm.GetTx(ctx)
		// A snapshot from before the lock wait must not hide the preceding
		// writer's commit. Check isolation in the lock statement itself.
		tag, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, 0)
			WHERE current_setting('transaction_isolation') = 'read committed'`, _optionLockClass)
		if err != nil {
			return fmt.Errorf("lock functional options: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("functional option writes require read committed isolation")
		}
		return fn(context.WithValue(ctx, optionWriteLockKey{}, tx))
	})
}

func (*OptionsRepo) Set(ctx context.Context, key string, enabled bool, userID *id.ID) error {
	lockedTx, _ := ctx.Value(optionWriteLockKey{}).(*Tx)
	if lockedTx == nil || MustGetTxManager(ctx).GetTx(ctx) != lockedTx {
		return fmt.Errorf("functional option writes require WithWriteLock")
	}
	_, err := lockedTx.Exec(ctx, `
		INSERT INTO sys_functional_options (key, enabled, updated_by)
		VALUES ($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET enabled = EXCLUDED.enabled,
			updated_at = now(), updated_by = EXCLUDED.updated_by
	`, key, enabled, userID)
	if err != nil {
		return fmt.Errorf("write functional option: %w", err)
	}
	return nil
}
