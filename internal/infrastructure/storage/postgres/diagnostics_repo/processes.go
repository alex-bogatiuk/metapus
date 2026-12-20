// Package diagnostics_repo reads and cancels the processes of the tenant's
// database. pg_stat_activity shows every database of the server, so each
// query here is bound to current_database().
package diagnostics_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

var _ diagnostics.ProcessStore = (*ProcessRepo)(nil)

const (
	_previewRunes          = 500
	_insufficientPrivilege = "42501"
)

// ProcessRepo is the store of the tenant's database processes.
type ProcessRepo struct{}

// NewProcessRepo creates the store.
func NewProcessRepo() *ProcessRepo { return &ProcessRepo{} }

// List lists the connections and the autovacuum workers, which also hold
// locks, the waiting ones first. A connection waits for a lock when a parallel
// worker of its query does. A blocker of another database, which a lock on a
// shared catalog may have, is left out. PostgreSQL hides all but the PID of the
// processes of other roles from a role without pg_read_all_stats: their
// BackendType is empty.
func (r *ProcessRepo) List(ctx context.Context) ([]diagnostics.DBProcess, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		WITH own AS (
			SELECT * FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> pg_backend_pid()
			  AND COALESCE(backend_type, '') IN ('client backend', 'autovacuum worker', '')
		), waiting AS (
			SELECT DISTINCT COALESCE(leader_pid, pid) AS pid FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
		)
		SELECT own.pid, COALESCE(state, ''), COALESCE(backend_type, ''), application_name, waiting.pid IS NOT NULL, query_start,
			COALESCE(1000 * EXTRACT(EPOCH FROM clock_timestamp() - CASE state WHEN 'active' THEN query_start ELSE state_change END), 0)::bigint,
			(1000 * EXTRACT(EPOCH FROM clock_timestamp() - xact_start))::bigint,
			COALESCE(query, ''), blockers.pids
		FROM own LEFT JOIN waiting USING (pid) CROSS JOIN LATERAL (
			SELECT ARRAY(SELECT DISTINCT blocker FROM unnest(pg_blocking_pids(waiting.pid)) AS blocker
				WHERE blocker IN (SELECT pid FROM own) ORDER BY blocker) AS pids
		) AS blockers
		ORDER BY waiting.pid IS NULL, state = 'active' DESC NULLS LAST, 7 DESC, own.pid`)
	if err != nil {
		return nil, fmt.Errorf("list database processes: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (diagnostics.DBProcess, error) {
		var p diagnostics.DBProcess
		err := row.Scan(&p.PID, &p.State, &p.BackendType, &p.ApplicationName, &p.WaitsForLock, &p.QueryStart,
			&p.DurationMs, &p.TransactionMs, &p.QueryPreview, &p.BlockingPIDs)
		p.QueryPreview = diagnostics.SanitizeQueryPreview(p.QueryPreview, _previewRunes)
		return p, err
	})
}

// _runningQuery picks a connection of the tenant's database that still runs
// the query started at $2.
const _runningQuery = `
	FROM pg_stat_activity
	WHERE pid = $1 AND query_start = $2 AND state = 'active'
	  AND datname = current_database() AND pid <> pg_backend_pid() AND backend_type = 'client backend'`

// RunningQuery is the preview of the query, or false when it has ended.
func (r *ProcessRepo) RunningQuery(ctx context.Context, pid int32, queryStart time.Time) (string, bool, error) {
	query, found, err := one[string](ctx, "SELECT query"+_runningQuery, pid, queryStart)
	return diagnostics.SanitizeQueryPreview(query, _previewRunes), found, err
}

// CancelQuery signals the query when its process still runs it: a connection
// of the pool may have taken up the next one since the list was read.
// PostgreSQL signals a process, not a query, so one that ends between the
// check and the signal leaves the signal to the next.
func (r *ProcessRepo) CancelQuery(ctx context.Context, pid int32, queryStart time.Time) (bool, error) {
	signalled, found, err := one[bool](ctx, "SELECT pg_cancel_backend(pid)"+_runningQuery, pid, queryStart)
	if postgres.SQLState(err) == _insufficientPrivilege {
		return false, apperror.NewForbidden("Запрос выполняет другая роль PostgreSQL, у сервера нет права его отменить").WithCause(err)
	}
	return found && signalled, err
}

func one[T any](ctx context.Context, sql string, pid int32, queryStart time.Time) (value T, found bool, err error) {
	err = postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, sql, pid, queryStart).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return value, false, nil
	}
	if err != nil {
		return value, false, fmt.Errorf("query of process %d: %w", pid, err)
	}
	return value, true, nil
}
