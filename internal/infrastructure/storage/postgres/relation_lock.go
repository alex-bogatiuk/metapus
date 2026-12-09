package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// ErrRelationBusy means the relation's advisory lock exceeded lock_timeout.
var ErrRelationBusy = errors.New("relation lock timed out")

// LockRelation serializes writers using the catalog lock class and the OID
// of their table. A timeout never extends the current lock_timeout.
func LockRelation(ctx context.Context, tx *Tx, table string, shared bool, timeout time.Duration) error {
	var previous string
	var changed bool
	if timeout > 0 {
		var previousMS int64
		if err := tx.QueryRow(ctx, `
			SELECT current_setting('lock_timeout'), setting::bigint FROM pg_settings WHERE name = 'lock_timeout'
		`).Scan(&previous, &previousMS); err != nil {
			return fmt.Errorf("read relation lock timeout: %w", err)
		}
		timeoutMS := max(1, timeout.Milliseconds())
		changed = previousMS == 0 || timeoutMS < previousMS
		if changed {
			if err := SetLocalLockTimeout(ctx, tx, strconv.FormatInt(timeoutMS, 10)+"ms"); err != nil {
				return fmt.Errorf("set relation lock timeout: %w", err)
			}
		}
	}
	const lockClass int32 = 0x4d485952
	function := "pg_advisory_xact_lock"
	if shared {
		function = "pg_advisory_xact_lock_shared"
	}
	tag, err := tx.Exec(ctx, "SELECT "+function+`($1, $2::regclass::oid::int)
		WHERE current_setting('transaction_isolation') = 'read committed'`, lockClass, table)
	if err != nil {
		var pgErr *pgconn.PgError
		if timeout > 0 && errors.As(err, &pgErr) && pgErr.Code == "55P03" {
			return fmt.Errorf("%w: %w", ErrRelationBusy, err)
		}
		return err
	}
	if changed {
		if err := SetLocalLockTimeout(ctx, tx, previous); err != nil {
			return fmt.Errorf("restore relation lock timeout: %w", err)
		}
	}
	if tag.RowsAffected() != 1 {
		return apperror.NewValidation("relation locks require read committed isolation")
	}
	return nil
}
