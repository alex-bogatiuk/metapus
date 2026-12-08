package catalog_repo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// WithCascadeLockTimeout runs inside a savepoint. A failed attempt leaves the
// setting and its locks to the savepoint rollback.
func WithCascadeLockTimeout(ctx context.Context, budget time.Duration, attempt func(context.Context) error) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var previous string
	var lockMS, deadlockMS int64
	started := time.Now()
	err := q.QueryRow(ctx, `
		SELECT current_setting('lock_timeout'),
		       (SELECT setting::bigint FROM pg_settings WHERE name = 'lock_timeout'),
		       (SELECT setting::bigint FROM pg_settings WHERE name = 'deadlock_timeout')
	`).Scan(&previous, &lockMS, &deadlockMS)
	if err != nil {
		return err
	}
	if deadlockMS < 3 {
		return apperror.NewInternal(fmt.Errorf("catalog cascade requires deadlock_timeout >= 3ms, got %dms", deadlockMS))
	}
	ms := min(int64(200), (deadlockMS-1)/2, (budget - time.Since(started)).Milliseconds())
	if ms <= 0 {
		return domain.ErrOwnedBranchBusy
	}
	changed := lockMS == 0 || ms < lockMS
	if changed {
		if err := postgres.SetLocalLockTimeout(ctx, q, strconv.FormatInt(ms, 10)+"ms"); err != nil {
			return err
		}
	}
	if err := attempt(ctx); err != nil {
		if postgres.SQLState(err) == "55P03" {
			return domain.ErrOwnedBranchBusy
		}
		return err
	}
	if changed {
		return postgres.SetLocalLockTimeout(ctx, q, previous)
	}
	return nil
}

func RequireCascadeReadCommitted(ctx context.Context) error {
	var isolation string
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if err := q.QueryRow(ctx, "SHOW transaction_isolation").Scan(&isolation); err != nil {
		return fmt.Errorf("read cascade isolation: %w", err)
	}
	if isolation != "read committed" {
		return apperror.NewValidation("catalog deletion mark cascade requires read committed isolation")
	}
	return nil
}

func LockOwnerRow(ctx context.Context, def entity.Definition, uid id.ID) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	sql := "SELECT id FROM " + def.Table + " WHERE id = $1 FOR SHARE"
	var found id.ID
	err := q.QueryRow(ctx, sql, uid).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.InvalidCatalogOwner()
	}
	return err
}

type OwnedRow struct {
	ID     id.ID
	Marked bool
}

// ReadBranchRoot either locks the row immediately or reads its final state.
func ReadBranchRoot(ctx context.Context, def entity.Definition, uid id.ID, lock bool) (OwnedRow, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	sql := "SELECT id, deletion_mark FROM " + def.Table + " WHERE id = $1"
	if lock {
		sql += " FOR UPDATE NOWAIT"
	}
	var row OwnedRow
	err := q.QueryRow(ctx, sql, uid).Scan(&row.ID, &row.Marked)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, apperror.NewNotFound(def.Key, uid)
	}
	return row, err
}

// ReadOwnedRows uses a fresh statement for each type on the next level of the
// graph. The caller has already locked every parent when lock is true.
func ReadOwnedRows(ctx context.Context, def entity.Definition, parents []id.ID, lock bool) ([]OwnedRow, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	sql := "SELECT id, deletion_mark FROM " + def.Table + " WHERE owner_id = ANY($1) ORDER BY id"
	if lock {
		sql += " FOR UPDATE NOWAIT"
	}
	rows, err := q.Query(ctx, sql, parents)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[OwnedRow])
}
