package operation_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

const _activeStatuses = "('queued','running','cancel_requested')"

func (r *Jobs[P, R]) Claim(ctx context.Context) (operation.Job[P, R], bool, error) {
	for {
		job, claimed, err := r.claimNext(ctx)
		if claimed || err != nil || id.IsNil(job.ID) {
			return job, claimed, err
		}
		// A terminal recovery made room in the queue. Try again with
		// a fresh transaction instead of waiting for the polling interval.
	}
}

func (r *Jobs[P, R]) claimNext(ctx context.Context) (job operation.Job[P, R], claimed bool, err error) {
	err = transaction(ctx, func(ctx context.Context) error {
		job, err = scanJob[P, R](db(ctx).QueryRow(ctx, "SELECT "+_jobColumns+` FROM sys_operations j
			WHERE j.kind=$1 AND j.status IN `+_activeStatuses+`
				AND ((j.status='queued' AND (j.retry_at IS NULL OR j.retry_at <= clock_timestamp()))
				  OR (j.status IN ('running','cancel_requested') AND j.lease_until <= clock_timestamp()))
				AND NOT EXISTS (SELECT 1 FROM sys_operations head
				    WHERE head.kind=j.kind AND head.queue_key=j.queue_key AND head.status IN `+_activeStatuses+`
				      AND head.queue_position < j.queue_position)
				AND NOT EXISTS (SELECT 1 FROM sys_operations active
				    WHERE active.kind=j.kind AND active.queue_key=j.queue_key AND active.id<>j.id
				      AND active.status IN ('running','cancel_requested') AND active.lease_until > clock_timestamp())
			ORDER BY j.queue_position LIMIT 1 FOR UPDATE OF j SKIP LOCKED`, r.Kind))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if job.Status == operation.CancelRequested {
			return r.expireOrCancel(ctx, job, operation.Cancelled)
		}
		token := id.New()
		job, err = scanJob[P, R](db(ctx).QueryRow(ctx, `UPDATE sys_operations SET
			failures=failures+(status='running')::int, run=run+1,
			status='running', claim_token=$2, lease_until=clock_timestamp()+make_interval(secs => $3),
			started_at=clock_timestamp(), retry_at=NULL, phase=$4, bytes_read=0,
			rows=saved_rows, applied=saved_applied, error_count=saved_error_count
			WHERE id=$1 RETURNING `+_jobColumns, job.ID, token, operation.LeaseDuration.Seconds(), r.FirstPhase))
		if err != nil {
			return err
		}
		if job.Failures >= 3 {
			_, err = r.Finish(ctx, job, operation.Outcome[R]{Status: operation.Failed,
				Code: r.InterruptedCode, Message: r.InterruptedMessage})
			return err
		}
		claimed = true
		return nil
	})
	return job, claimed && err == nil, err
}

func (r *Jobs[P, R]) Renew(ctx context.Context, job operation.Job[P, R]) (operation.Status, error) {
	var status operation.Status
	err := db(ctx).QueryRow(ctx, `UPDATE sys_operations SET lease_until=clock_timestamp()+make_interval(secs => $3)
		WHERE id=$1 AND claim_token=$2 AND lease_until > clock_timestamp()
		  AND status IN ('running','cancel_requested') RETURNING status`, job.ID, job.Token, operation.LeaseDuration.Seconds()).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", operation.ErrOwnership
	}
	return status, err
}

func (r *Jobs[P, R]) Publish(ctx context.Context, job operation.Job[P, R], p operation.Progress) (bool, error) {
	tag, err := db(ctx).Exec(ctx, `UPDATE sys_operations SET phase=$3, bytes_read=greatest(bytes_read,$4),
		rows=greatest(rows,$5), applied=greatest(applied,$6), error_count=greatest(error_count,$7)
		WHERE id=$1 AND claim_token=$2 AND status='running' AND lease_until > clock_timestamp()`,
		job.ID, job.Token, p.Phase, p.Bytes, p.Rows, p.Applied, p.ErrorCount)
	return tag.RowsAffected() == 1, err
}

// Finish uses the data transaction for completed and a fresh transaction for
// all other outcomes. The row UPDATE arbitrates cancellation and completion.
func (r *Jobs[P, R]) Finish(ctx context.Context, job operation.Job[P, R], out operation.Outcome[R]) (bool, error) {
	raw, err := json.Marshal(out.Result)
	if err != nil {
		return false, err
	}
	finished, err := scanJob[P, R](db(ctx).QueryRow(ctx, `UPDATE sys_operations SET
		status=CASE WHEN status='cancel_requested' THEN 'cancelled'
			WHEN $3='queued' AND failures+$4 >= 3 THEN 'failed' ELSE $3 END,
		failures=failures+CASE WHEN status='running' THEN $4 ELSE 0 END,
		phase=CASE WHEN $5='' THEN phase ELSE $5 END,
		bytes_read=greatest(bytes_read,$6), rows=greatest(rows,$7), applied=greatest(applied,$8),
		result=CASE WHEN status='running' THEN $9::jsonb ELSE 'null'::jsonb END,
        error_count=greatest(error_count,$10),
        error_code=CASE WHEN status='cancel_requested' THEN '' WHEN $3='queued' AND failures+$4 >= 3 THEN $15 ELSE $11 END,
        error_message=CASE WHEN status='cancel_requested' THEN '' WHEN $3='queued' AND failures+$4 >= 3 THEN $16 ELSE $12 END,
        finished_at=CASE WHEN $3 <> 'queued' OR status='cancel_requested' OR failures+$4 >= 3 THEN clock_timestamp() END,
		retry_at=CASE WHEN status='running' AND $3='queued' AND failures+$4 < 3 AND $13 THEN clock_timestamp()+interval '2 seconds' END,
		claim_token=NULL, lease_until=NULL
		WHERE id=$1 AND claim_token=$2 AND lease_until > clock_timestamp()
		  AND (status='running' OR (NOT $14 AND $3 <> 'completed' AND status='cancel_requested'))
		RETURNING `+_jobColumns, job.ID, job.Token, out.Status, boolInt(out.Interrupted),
		out.Progress.Phase, out.Progress.Bytes, out.Progress.Rows, out.Progress.Applied,
		raw,
		out.Progress.ErrorCount, out.Code, out.Message, out.Backoff, out.Shutdown, r.InterruptedCode, r.InterruptedMessage))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil || finished.Status == operation.Queued {
		return err == nil, err
	}
	return true, r.terminal(ctx, finished, finished.Status, out.Errors)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (r *Jobs[P, R]) Transient(err error) bool { return postgres.IsTransient(err) }

func (r *Jobs[P, R]) Ready(ctx context.Context) error {
	var ready bool
	err := db(ctx).QueryRow(ctx, `SELECT to_regclass('sys_operations') IS NOT NULL
		AND to_regclass('sys_temporary_files') IS NOT NULL AND to_regclass('sys_temporary_file_chunks') IS NOT NULL
		AND to_regclass('sys_operation_errors') IS NOT NULL`).Scan(&ready)
	if err == nil && !ready {
		return fmt.Errorf("operation tables are unavailable")
	}
	return err
}

func (r *Jobs[P, R]) Cleanup(ctx context.Context) error {
	if err := r.Store.Cleanup(ctx); err != nil {
		return err
	}
	for {
		var processed int
		err := transaction(ctx, func(ctx context.Context) error {
			rows, err := db(ctx).Query(ctx, "SELECT "+_jobColumns+` FROM sys_operations
				WHERE kind=$1 AND status='uploading' AND last_activity_at < clock_timestamp()-interval '24 hours'
				ORDER BY last_activity_at LIMIT 100 FOR UPDATE SKIP LOCKED`, r.Kind)
			if err != nil {
				return err
			}
			expired, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (operation.Job[P, R], error) { return scanJob[P, R](row) })
			if err != nil {
				return err
			}
			for _, job := range expired {
				if err := r.expireOrCancel(ctx, job, operation.Expired); err != nil {
					return err
				}
			}
			tag, err := db(ctx).Exec(ctx, `DELETE FROM sys_operations WHERE id IN (
				SELECT id FROM sys_operations WHERE kind=$1 AND finished_at < clock_timestamp()-interval '90 days'
				ORDER BY finished_at LIMIT 100 FOR UPDATE SKIP LOCKED)`, r.Kind)
			processed = len(expired) + int(tag.RowsAffected())
			return err
		})
		if err != nil || processed == 0 {
			return err
		}
	}
}

// SaveCheckpoint runs last in the batch transaction. Losing a lease, a
// concurrent cancellation or a replay of a committed batch aborts its writes.
func (r *Jobs[P, R]) SaveCheckpoint(ctx context.Context, job operation.Job[P, R], batch operation.Batch) error {
	if postgres.MustGetTxManager(ctx).GetTx(ctx) == nil {
		return fmt.Errorf("operation checkpoint requires a transaction")
	}
	tag, err := db(ctx).Exec(ctx, `UPDATE sys_operations SET checkpoint=$4,
        saved_rows=$6, saved_applied=$7, saved_error_count=$8
        WHERE id=$1 AND claim_token=$2 AND kind=$5 AND status='running' AND lease_until>clock_timestamp()
        AND checkpoint=$3 AND checkpoint<$4`, job.ID, job.Token, batch.From, batch.To, r.Kind,
		batch.Progress.Rows, batch.Progress.Applied, batch.Progress.ErrorCount)
	if err == nil && tag.RowsAffected() != 1 {
		return operation.ErrOwnership
	}
	if err != nil {
		return err
	}
	return saveErrors(ctx, job.ID, batch.Errors)
}
