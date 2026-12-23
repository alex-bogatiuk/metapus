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
	Kind               string
	FirstPhase         string
	InterruptedCode    string
	InterruptedMessage string
	KeepFile           bool
	Terminal           func(context.Context, operation.Job[P, R], operation.Status) error
}

func db(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

func transaction(ctx context.Context, run func(context.Context) error) error {
	return postgres.MustGetTxManager(ctx).RunInTransaction(ctx, run)
}

const _jobColumns = `id, queue_key, author_id, file_info, checkpoint,
    status, options, phase, bytes_read, rows, applied, error_count,
    result, run, failures, claim_token,
    created_at, last_activity_at, queued_at, started_at, finished_at, error_code, error_message, cancelled_by`

func scanJob[P, R any](row pgx.Row) (operation.Job[P, R], error) {
	var job operation.Job[P, R]
	var data, info, result []byte
	var token *id.ID
	err := row.Scan(&job.ID, &job.Key, &job.Author, &info, &job.Checkpoint,
		&job.Status, &data, &job.Progress.Phase, &job.Progress.Bytes, &job.Progress.Rows, &job.Progress.Applied, &job.Progress.ErrorCount,
		&result, &job.Run, &job.Failures, &token,
		&job.CreatedAt, &job.LastActivityAt, &job.QueuedAt, &job.StartedAt, &job.FinishedAt, &job.ErrorCode, &job.ErrorMessage, &job.CancelledBy)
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

func (r *Jobs[P, R]) Create(ctx context.Context, job operation.Job[P, R]) error {
	raw, err := json.Marshal(job.File)
	if err != nil {
		return err
	}
	_, err = db(ctx).Exec(ctx, `INSERT INTO sys_operations (id,kind,queue_key,author_id,file_info,status)
    VALUES ($1,$2,$3,$4,$5,'uploading')`, job.ID, r.Kind, job.Key, job.Author, raw)
	if err != nil || id.IsNil(job.FileID) {
		return err
	}
	tag, err := db(ctx).Exec(ctx, "UPDATE sys_temporary_files SET operation_id=$1 WHERE id=$2 AND owner_id=$3 AND operation_id IS NULL", job.ID, job.FileID, job.Author)
	if err == nil && tag.RowsAffected() != 1 {
		return apperror.NewConflict("Файл недоступен")
	}
	return err
}

func (r *Jobs[P, R]) Touch(ctx context.Context, uid id.ID) error {
	_, err := db(ctx).Exec(ctx, "UPDATE sys_operations SET last_activity_at=clock_timestamp() WHERE id=$1 AND kind=$2 AND status='uploading'", uid, r.Kind)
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

func (r *Jobs[P, R]) List(ctx context.Context, key string, offset, limit uint64) ([]operation.Job[P, R], error) {
	rows, err := db(ctx).Query(ctx, "SELECT "+_jobColumns+` FROM sys_operations
		WHERE queue_key = $1 AND kind=$4 ORDER BY created_at DESC, id DESC OFFSET $2 LIMIT $3`, key, offset, limit, r.Kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]operation.Job[P, R], 0, limit)
	for rows.Next() {
		job, err := scanJob[P, R](rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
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

// _queueLockClass reserves a separate advisory lock namespace for
// enqueuing jobs. It does not contend with writers of register data.
const _queueLockClass int32 = 0x4d484951

func (r *Jobs[P, R]) Start(ctx context.Context, job operation.Job[P, R]) error {
	raw, err := json.Marshal(job.Options)
	if err != nil {
		return err
	}
	q := db(ctx)
	// Hold this lock through commit, so a later start cannot become visible
	// to workers before the earlier job that established its queue position.
	if _, err := q.Exec(ctx, "SELECT pg_advisory_xact_lock($1, hashtext($2))", _queueLockClass, r.Kind+":"+job.Key); err != nil {
		return err
	}
	tag, err := q.Exec(ctx, `UPDATE sys_operations SET status='queued', options=$2,
		queued_at=clock_timestamp(), queue_position=nextval('sys_operation_queue_position_seq') WHERE id=$1 AND kind=$3 AND status='uploading'`, job.ID, raw, r.Kind)
	if err == nil && tag.RowsAffected() != 1 {
		return apperror.NewConflict("Задание уже запущено")
	}
	return err
}

func (r *Jobs[P, R]) Cancel(ctx context.Context, job operation.Job[P, R], by id.ID) error {
	job.CancelledBy = &by
	if job.Status == operation.Running {
		_, err := db(ctx).Exec(ctx, "UPDATE sys_operations SET status='cancel_requested', cancelled_by=$2 WHERE id=$1", job.ID, by)
		return err
	}
	return r.expireOrCancel(ctx, job, operation.Cancelled)
}

func (r *Jobs[P, R]) expireOrCancel(ctx context.Context, job operation.Job[P, R], status operation.Status) error {
	_, err := db(ctx).Exec(ctx, `UPDATE sys_operations SET status=$2, finished_at=clock_timestamp(),
		claim_token=NULL, lease_until=NULL, retry_at=NULL, cancelled_by=$3 WHERE id=$1`, job.ID, status, job.CancelledBy)
	if err != nil {
		return err
	}
	return r.terminal(ctx, job, status, nil)
}

func (r *Jobs[P, R]) terminal(ctx context.Context, job operation.Job[P, R], status operation.Status, failures []operation.RowError) error {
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
		job.Status = status
		return r.Terminal(ctx, job, status)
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
