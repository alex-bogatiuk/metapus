package register_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

const _activeStatuses = "('queued','running','cancel_requested')"

func (r *ImportJobs) Claim(ctx context.Context) (registerimport.Job, bool, error) {
	for {
		job, claimed, err := r.claimNext(ctx)
		if claimed || err != nil || id.IsNil(job.ID) {
			return job, claimed, err
		}
		// A terminal recovery made room in the queue. Try again with
		// a fresh transaction instead of waiting for the polling interval.
	}
}

func (r *ImportJobs) claimNext(ctx context.Context) (job registerimport.Job, claimed bool, err error) {
	err = ImportTransaction(ctx, func(ctx context.Context) error {
		job, err = scanImportJob(importDB(ctx).QueryRow(ctx, "SELECT "+_jobColumns+` FROM sys_register_imports j
			WHERE j.status IN `+_activeStatuses+`
				AND ((j.status='queued' AND (j.retry_at IS NULL OR j.retry_at <= clock_timestamp()))
				  OR (j.status IN ('running','cancel_requested') AND j.lease_until <= clock_timestamp()))
				AND NOT EXISTS (SELECT 1 FROM sys_register_imports head
				    WHERE head.register_key=j.register_key AND head.status IN `+_activeStatuses+`
				      AND head.queue_position < j.queue_position)
				AND NOT EXISTS (SELECT 1 FROM sys_register_imports active
				    WHERE active.register_key=j.register_key AND active.id<>j.id
				      AND active.status IN ('running','cancel_requested') AND active.lease_until > clock_timestamp())
			ORDER BY j.queue_position LIMIT 1 FOR UPDATE OF j SKIP LOCKED`))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if job.Status == registerimport.CancelRequested {
			return r.expireOrCancel(ctx, job, registerimport.Cancelled)
		}
		token := id.New()
		job, err = scanImportJob(importDB(ctx).QueryRow(ctx, `UPDATE sys_register_imports SET
			failures=failures+(status='running')::int, run=run+1,
			status='running', claim_token=$2, lease_until=clock_timestamp()+make_interval(secs => $3),
			started_at=clock_timestamp(), retry_at=NULL, phase='reading', bytes_read=0, rows=0, applied=0, error_count=0
			WHERE id=$1 RETURNING `+_jobColumns, job.ID, token, registerimport.LeaseDuration.Seconds()))
		if err != nil {
			return err
		}
		if job.Failures >= 3 {
			_, err = r.Finish(ctx, job, registerimport.Outcome{Status: registerimport.Failed,
				Code: "IMPORT_INTERRUPTED", Message: "Загрузка прерывалась трижды"})
			return err
		}
		claimed = true
		return nil
	})
	return job, claimed && err == nil, err
}

func (r *ImportJobs) Renew(ctx context.Context, job registerimport.Job) (registerimport.Status, error) {
	var status registerimport.Status
	err := importDB(ctx).QueryRow(ctx, `UPDATE sys_register_imports SET lease_until=clock_timestamp()+make_interval(secs => $3)
		WHERE id=$1 AND claim_token=$2 AND lease_until > clock_timestamp()
		  AND status IN ('running','cancel_requested') RETURNING status`, job.ID, job.Token, registerimport.LeaseDuration.Seconds()).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", registerimport.ErrOwnership
	}
	return status, err
}

func (r *ImportJobs) Publish(ctx context.Context, job registerimport.Job, p registerimport.Progress) (bool, error) {
	tag, err := importDB(ctx).Exec(ctx, `UPDATE sys_register_imports SET phase=$3, bytes_read=greatest(bytes_read,$4),
		rows=greatest(rows,$5), applied=greatest(applied,$6), error_count=greatest(error_count,$7)
		WHERE id=$1 AND claim_token=$2 AND status='running' AND lease_until > clock_timestamp()`,
		job.ID, job.Token, p.Phase, p.Bytes, p.Rows, p.Applied, p.ErrorCount)
	return tag.RowsAffected() == 1, err
}

// Finish uses the data transaction for completed and a fresh transaction for
// all other outcomes. The row UPDATE arbitrates cancellation and completion.
func (r *ImportJobs) Finish(ctx context.Context, job registerimport.Job, out registerimport.Outcome) (bool, error) {
	finished, err := scanImportJob(importDB(ctx).QueryRow(ctx, `UPDATE sys_register_imports SET
		status=CASE WHEN status='cancel_requested' THEN 'cancelled'
			WHEN $3='queued' AND failures+$4 >= 3 THEN 'failed' ELSE $3 END,
		failures=failures+CASE WHEN status='running' THEN $4 ELSE 0 END,
		phase=CASE WHEN $5='' THEN phase ELSE $5 END,
		bytes_read=greatest(bytes_read,$6), rows=greatest(rows,$7), applied=greatest(applied,$8),
		written=$9, deleted=$10,
		would_write=CASE WHEN status='running' THEN $11 ELSE 0 END,
		would_delete=CASE WHEN status='running' THEN $12 ELSE 0 END,
		error_count=greatest(error_count,$13),
		error_code=CASE WHEN status='cancel_requested' THEN '' WHEN $3='queued' AND failures+$4 >= 3 THEN 'IMPORT_INTERRUPTED' ELSE $14 END,
		error_message=CASE WHEN status='cancel_requested' THEN '' WHEN $3='queued' AND failures+$4 >= 3 THEN 'Загрузка прерывалась трижды' ELSE $15 END,
		finished_at=CASE WHEN $3 <> 'queued' OR status='cancel_requested' OR failures+$4 >= 3 THEN clock_timestamp() END,
		retry_at=CASE WHEN status='running' AND $3='queued' AND failures+$4 < 3 AND $16 THEN clock_timestamp()+interval '2 seconds' END,
		claim_token=NULL, lease_until=NULL
		WHERE id=$1 AND claim_token=$2 AND lease_until > clock_timestamp()
		  AND (status='running' OR (NOT $17 AND $3 <> 'completed' AND status='cancel_requested'))
		RETURNING `+_jobColumns, job.ID, job.Token, out.Status, boolInt(out.Interrupted),
		out.Progress.Phase, out.Progress.Bytes, out.Progress.Rows, out.Progress.Applied,
		out.Result.Written, out.Result.Deleted, out.Result.WouldWrite, out.Result.WouldDelete,
		out.Progress.ErrorCount, out.Code, out.Message, out.Backoff, out.Shutdown))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil || finished.Status == registerimport.Queued {
		return err == nil, err
	}
	if finished.Status != registerimport.Failed {
		out.Errors = nil
	}
	return true, r.terminal(ctx, finished, finished.Status, out.Errors)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (r *ImportJobs) Ready(ctx context.Context) error {
	var ready bool
	err := importDB(ctx).QueryRow(ctx, `SELECT to_regclass('sys_register_imports') IS NOT NULL
		AND to_regclass('sys_register_import_chunks') IS NOT NULL
		AND to_regclass('sys_register_import_errors') IS NOT NULL`).Scan(&ready)
	if err == nil && !ready {
		return fmt.Errorf("register import tables are unavailable")
	}
	return err
}

func (r *ImportJobs) Cleanup(ctx context.Context) error {
	for {
		var processed int
		err := ImportTransaction(ctx, func(ctx context.Context) error {
			rows, err := importDB(ctx).Query(ctx, "SELECT "+_jobColumns+` FROM sys_register_imports
				WHERE status='uploading' AND last_activity_at < clock_timestamp()-interval '24 hours'
				ORDER BY last_activity_at LIMIT 100 FOR UPDATE SKIP LOCKED`)
			if err != nil {
				return err
			}
			expired, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (registerimport.Job, error) { return scanImportJob(row) })
			if err != nil {
				return err
			}
			for _, job := range expired {
				if err := r.expireOrCancel(ctx, job, registerimport.Expired); err != nil {
					return err
				}
			}
			tag, err := importDB(ctx).Exec(ctx, `DELETE FROM sys_register_imports WHERE id IN (
				SELECT id FROM sys_register_imports WHERE finished_at < clock_timestamp()-interval '90 days'
				ORDER BY finished_at LIMIT 100 FOR UPDATE SKIP LOCKED)`)
			processed = len(expired) + int(tag.RowsAffected())
			return err
		})
		if err != nil || processed == 0 {
			return err
		}
	}
}
