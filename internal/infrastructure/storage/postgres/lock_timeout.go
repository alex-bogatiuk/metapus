package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// SetLocalLockTimeout sets lock_timeout for the current transaction.
func SetLocalLockTimeout(ctx context.Context, querier Querier, value string) error {
	_, err := querier.Exec(ctx, "SELECT set_config('lock_timeout',$1,true)", value)
	return err
}

// IsLockOrStatementTimeout reports a wait cut by lock_timeout (55P03) or a
// statement cancelled by statement_timeout (57014); the transaction is aborted.
func IsLockOrStatementTimeout(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "57014")
}
