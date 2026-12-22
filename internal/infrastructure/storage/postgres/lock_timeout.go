package postgres

import (
	"context"
	"errors"
	"strings"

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

// IsConcurrencyAbort reports that PostgreSQL gave up on a statement because of
// concurrent transactions: a deadlock (40P01), a serialization failure (40001)
// or a lock or statement timeout. Rolling back to a savepoint does not repair
// it: the work must be retried as a whole.
func IsConcurrencyAbort(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	switch pgErr.Code {
	case "40P01", "40001", "55P03", "57014":
		return true
	}
	return false
}

// IsTransient reports a failure that repeating the same work can outlive: a
// deadlock, a serialization failure, a lock_timeout or a lost connection. A
// statement_timeout is not one, since the statement would be as slow again.
func IsTransient(err error) bool {
	switch state := SQLState(err); state {
	case "40P01", "40001", "55P03", // Concurrent transactions.
		"57P01", "57P02", "57P03", "53300": // The server is stopping, starting or full.
		return true
	case "":
		var connect *pgconn.ConnectError
		return errors.As(err, &connect) ||
			pgconn.SafeToRetry(err) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
	default:
		return strings.HasPrefix(state, "08")
	}
}

// SQLState returns the SQLSTATE of a PostgreSQL error, or "" for other errors.
func SQLState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}
