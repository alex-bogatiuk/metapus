// Package operation_repo persists strongly typed operations in a shared tenant queue.
package operation_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
)

type Jobs[P, R any] struct {
	tempfile_repo.Store
	Kind     string
	KeepFile bool
	Terminal func(context.Context, operation.State[R]) error
}

func db(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

func transaction(ctx context.Context, run func(context.Context) error) error {
	return postgres.MustGetTxManager(ctx).RunInTransaction(ctx, run)
}

const _jobColumns = `id, queue_key, author_id, file_info, checkpoint,
    status, options, phase, bytes_read, rows, applied, error_count,
    result, failures, claim_token, error_code, error_message, cancelled_by`

func scanJob[P, R any](row pgx.Row) (operation.Job[P, R], error) {
	var job operation.Job[P, R]
	var data, info, result []byte
	var token *id.ID
	err := row.Scan(&job.ID, &job.Key, &job.Author, &info, &job.Checkpoint,
		&job.Status, &data, &job.Progress.Phase, &job.Progress.Bytes, &job.Progress.Rows, &job.Progress.Applied, &job.Progress.ErrorCount,
		&result, &job.Failures, &token, &job.ErrorCode, &job.ErrorMessage, &job.CancelledBy)
	if err != nil {
		return job, err
	}
	if token != nil {
		job.Token = *token
	}
	if err := json.Unmarshal(info, &job.File); err != nil {
		return job, err
	}
	if err := json.Unmarshal(result, &job.Result); err != nil {
		return job, err
	}
	return job, json.Unmarshal(data, &job.Options)
}

// _queueLockClass reserves a separate advisory lock namespace for
// enqueuing jobs. It does not contend with writers of register data.
const _queueLockClass int32 = 0x4d484951

func (r *Jobs[P, R]) Enqueue(ctx context.Context, job operation.Job[P, R]) error {
	info, err := json.Marshal(job.File)
	if err != nil {
		return err
	}
	options, err := json.Marshal(job.Options)
	if err != nil {
		return err
	}
	q := db(ctx)
	// Hold this lock through commit, so a later job cannot become visible
	// to workers before the earlier one that took its queue position.
	if _, err := q.Exec(ctx, "SELECT pg_advisory_xact_lock($1, hashtext($2))", _queueLockClass, r.Kind+":"+job.Key); err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO sys_operations (id,kind,queue_key,author_id,file_info,options,status,queue_position)
		VALUES ($1,$2,$3,$4,$5,$6,'queued',nextval('sys_operation_queue_position_seq'))`, job.ID, r.Kind, job.Key, job.Author, info, options)
	if err != nil || id.IsNil(job.FileID) {
		return err
	}
	tag, err := q.Exec(ctx, "UPDATE sys_temporary_files SET operation_id=$1 WHERE id=$2 AND owner_id=$3 AND operation_id IS NULL", job.ID, job.FileID, job.Author)
	if err == nil && tag.RowsAffected() != 1 {
		return apperror.NewConflict("Файл недоступен")
	}
	return err
}

func (r *Jobs[P, R]) Get(ctx context.Context, uid id.ID, lock bool) (operation.Job[P, R], error) {
	query := "SELECT " + _jobColumns + " FROM sys_operations WHERE id = $1 AND kind=$2"
	if lock {
		query += " FOR UPDATE"
	}
	job, err := scanJob[P, R](db(ctx).QueryRow(ctx, query, uid, r.Kind))
	if errors.Is(err, pgx.ErrNoRows) {
		return job, apperror.NewNotFound("operation", uid)
	}
	return job, err
}

func (r *Jobs[P, R]) Errors(ctx context.Context, uid id.ID, after, limit int) ([]operation.RowError, error) {
	rows, err := db(ctx).Query(ctx, `SELECT seq, line, "column", code, message FROM sys_operation_errors
		WHERE operation_id = $1 AND seq > $2 ORDER BY seq LIMIT $3`, uid, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]operation.RowError, 0, limit)
	for rows.Next() {
		var row operation.RowError
		if err := rows.Scan(&row.Seq, &row.Line, &row.Column, &row.Code, &row.Message); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (r *Jobs[P, R]) Cancel(ctx context.Context, job operation.Job[P, R], by id.ID) error {
	job.CancelledBy = &by
	if job.Status == operation.Running {
		_, err := db(ctx).Exec(ctx, "UPDATE sys_operations SET status='cancel_requested', cancelled_by=$2 WHERE id=$1", job.ID, by)
		return err
	}
	return r.cancelled(ctx, job)
}

// cancelled ends a job that no attempt runs.
func (r *Jobs[P, R]) cancelled(ctx context.Context, job operation.Job[P, R]) error {
	job.Status = operation.Cancelled
	_, err := db(ctx).Exec(ctx, `UPDATE sys_operations SET status=$2, finished_at=clock_timestamp(),
		claim_token=NULL, lease_until=NULL, retry_at=NULL, cancelled_by=$3 WHERE id=$1`, job.ID, job.Status, job.CancelledBy)
	if err != nil {
		return err
	}
	return r.terminal(ctx, job, nil)
}

func (r *Jobs[P, R]) terminal(ctx context.Context, job operation.Job[P, R], failures []operation.RowError) error {
	if err := saveErrors(ctx, job.ID, failures); err != nil {
		return err
	}
	if !id.IsNil(job.FileID) {
		release := "DELETE FROM sys_temporary_files WHERE operation_id=$1"
		if r.KeepFile {
			release = "UPDATE sys_temporary_files SET operation_id=NULL, last_activity_at=clock_timestamp() WHERE operation_id=$1"
		}
		if _, err := db(ctx).Exec(ctx, release, job.ID); err != nil {
			return err
		}
	}
	if r.Terminal != nil {
		return r.Terminal(ctx, job.State())
	}
	return nil
}

// saveErrors appends to the journal, which keeps the first MaxErrors entries.
func saveErrors(ctx context.Context, uid id.ID, rows []operation.RowError) error {
	if len(rows) == 0 {
		return nil
	}
	tx := postgres.MustGetTxManager(ctx).GetTx(ctx)
	if tx == nil {
		return fmt.Errorf("saving operation errors requires a transaction")
	}
	var last int
	if err := tx.QueryRow(ctx, "SELECT coalesce(max(seq), 0) FROM sys_operation_errors WHERE operation_id=$1", uid).Scan(&last); err != nil {
		return err
	}
	rows = rows[:min(len(rows), max(0, operation.MaxErrors-last))]
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"sys_operation_errors"}, []string{"operation_id", "seq", "line", "column", "code", "message"},
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
			row := rows[i]
			return []any{uid, last + i + 1, row.Line, row.Column, row.Code, row.Message}, nil
		}))
	return err
}

func (r *Jobs[P, R]) Commands() *command.Executor {
	return command.NewExecutor(tenant.ContextTxManager{}, postgres.NewCommandRepository())
}
