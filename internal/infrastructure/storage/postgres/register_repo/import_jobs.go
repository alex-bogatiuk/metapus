package register_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/notifications"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// ImportNotifier writes in-app notifications in the caller's transaction.
type ImportNotifier interface {
	CreateBatch(context.Context, []*notifications.Notification) error
}

type ImportJobs struct {
	events  eventlog.Writer
	notices ImportNotifier
	labels  map[string]string
}

// NewImportJobs stores import jobs. With notices, the author of a started
// import is notified of its outcome in the transaction that records it.
func NewImportJobs(events eventlog.Writer, notices ImportNotifier, registers ...information.Declared) *ImportJobs {
	labels := make(map[string]string, len(registers))
	for _, register := range registers {
		labels[register.Schema().Key] = register.Schema().Label
	}
	return &ImportJobs{events: events, notices: notices, labels: labels}
}

func importDB(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

func ImportTransaction(ctx context.Context, run func(context.Context) error) error {
	return postgres.MustGetTxManager(ctx).RunInTransaction(ctx, run)
}

const _jobColumns = `id, register_key, author_id, file_name, file_size, sha256, chunks,
    status, options, phase, bytes_read, rows, applied, error_count,
    written, deleted, would_write, would_delete, run, failures, claim_token,
    created_at, last_activity_at, queued_at, started_at, finished_at, error_code, error_message`

func scanImportJob(row pgx.Row) (registerimport.Job, error) {
	var job registerimport.Job
	var data []byte
	var token *id.ID
	err := row.Scan(&job.ID, &job.Key, &job.Author, &job.Name, &job.Size, &job.Hash, &job.Chunks,
		&job.Status, &data, &job.Progress.Phase, &job.Progress.Bytes, &job.Progress.Rows, &job.Progress.Applied, &job.Progress.ErrorCount,
		&job.Result.Written, &job.Result.Deleted, &job.Result.WouldWrite, &job.Result.WouldDelete, &job.Run, &job.Failures, &token,
		&job.CreatedAt, &job.LastActivityAt, &job.QueuedAt, &job.StartedAt, &job.FinishedAt, &job.ErrorCode, &job.ErrorMessage)
	if err != nil {
		return job, err
	}
	if token != nil {
		job.Token = *token
	}
	return job, json.Unmarshal(data, &job.Options)
}

func (r *ImportJobs) Create(ctx context.Context, job registerimport.Job) error {
	_, err := importDB(ctx).Exec(ctx, `INSERT INTO sys_register_imports
		(id, register_key, author_id, file_name, file_size, sha256, chunks, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'uploading')`, job.ID, job.Key, job.Author, job.Name, job.Size, job.Hash, job.Chunks)
	return err
}

func (r *ImportJobs) Get(ctx context.Context, uid id.ID, lock bool) (registerimport.Job, error) {
	query := "SELECT " + _jobColumns + " FROM sys_register_imports WHERE id = $1"
	if lock {
		query += " FOR UPDATE"
	}
	job, err := scanImportJob(importDB(ctx).QueryRow(ctx, query, uid))
	if errors.Is(err, pgx.ErrNoRows) {
		return job, apperror.NewNotFound("register import", uid)
	}
	return job, err
}

func (r *ImportJobs) List(ctx context.Context, key string, offset, limit uint64) ([]registerimport.Job, error) {
	rows, err := importDB(ctx).Query(ctx, "SELECT "+_jobColumns+` FROM sys_register_imports
		WHERE register_key = $1 ORDER BY created_at DESC, id DESC OFFSET $2 LIMIT $3`, key, offset, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]registerimport.Job, 0, limit)
	for rows.Next() {
		job, err := scanImportJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (r *ImportJobs) Errors(ctx context.Context, uid id.ID, after, limit int) ([]registerimport.RowError, error) {
	rows, err := importDB(ctx).Query(ctx, `SELECT seq, line, "column", code, message FROM sys_register_import_errors
		WHERE import_id = $1 AND seq > $2 ORDER BY seq LIMIT $3`, uid, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]registerimport.RowError, 0, limit)
	for rows.Next() {
		var row registerimport.RowError
		if err := rows.Scan(&row.Seq, &row.Line, &row.Column, &row.Code, &row.Message); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (r *ImportJobs) Put(ctx context.Context, uid id.ID, n int, hash, data []byte) error {
	_, err := importDB(ctx).Exec(ctx, `INSERT INTO sys_register_import_chunks (import_id,n,size,sha256,data)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (import_id,n)
		DO UPDATE SET size=excluded.size, sha256=excluded.sha256, data=excluded.data`, uid, n, len(data), hash, data)
	if err != nil {
		return err
	}
	_, err = importDB(ctx).Exec(ctx, "UPDATE sys_register_imports SET last_activity_at=clock_timestamp() WHERE id=$1", uid)
	return err
}

func (r *ImportJobs) HasAllChunks(ctx context.Context, job registerimport.Job) (bool, error) {
	var valid bool
	err := importDB(ctx).QueryRow(ctx, `SELECT count(*) = $2 AND coalesce(bool_and(
		n < $2 AND size = least($3::bigint, $4 - n::bigint*$3)), false)
		FROM sys_register_import_chunks WHERE import_id=$1`, job.ID, job.Chunks, registerimport.ChunkSize, job.Size).Scan(&valid)
	return valid, err
}

func (r *ImportJobs) Chunk(ctx context.Context, uid id.ID, n int) ([]byte, error) {
	var data []byte
	err := importDB(ctx).QueryRow(ctx, "SELECT data FROM sys_register_import_chunks WHERE import_id=$1 AND n=$2", uid, n).Scan(&data)
	return data, err
}

// _importQueueLockClass reserves a separate advisory lock namespace for
// enqueuing jobs. It does not contend with writers of register data.
const _importQueueLockClass int32 = 0x4d484951

func (r *ImportJobs) Start(ctx context.Context, job registerimport.Job) error {
	raw, err := json.Marshal(job.Options)
	if err != nil {
		return err
	}
	q := importDB(ctx)
	// Hold this lock through commit, so a later start cannot become visible
	// to workers before the earlier job that established its queue position.
	if _, err := q.Exec(ctx, "SELECT pg_advisory_xact_lock($1, hashtext($2))", _importQueueLockClass, job.Key); err != nil {
		return err
	}
	_, err = q.Exec(ctx, `UPDATE sys_register_imports SET status='queued', options=$2,
		queued_at=clock_timestamp(), queue_position=nextval('sys_register_import_queue_position_seq') WHERE id=$1`, job.ID, raw)
	return err
}

func (r *ImportJobs) Cancel(ctx context.Context, job registerimport.Job) error {
	if job.Status == registerimport.Running {
		_, err := importDB(ctx).Exec(ctx, "UPDATE sys_register_imports SET status='cancel_requested' WHERE id=$1", job.ID)
		return err
	}
	return r.expireOrCancel(ctx, job, registerimport.Cancelled)
}

func (r *ImportJobs) expireOrCancel(ctx context.Context, job registerimport.Job, status registerimport.Status) error {
	_, err := importDB(ctx).Exec(ctx, `UPDATE sys_register_imports SET status=$2, finished_at=clock_timestamp(),
		claim_token=NULL, lease_until=NULL, retry_at=NULL WHERE id=$1`, job.ID, status)
	if err != nil {
		return err
	}
	return r.terminal(ctx, job, status, nil)
}

func (r *ImportJobs) terminal(ctx context.Context, job registerimport.Job, status registerimport.Status, failures []registerimport.RowError) error {
	if len(failures) > 0 {
		tx := postgres.MustGetTxManager(ctx).GetTx(ctx)
		if tx == nil {
			return fmt.Errorf("saving import errors requires a transaction")
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"sys_register_import_errors"}, []string{"import_id", "seq", "line", "column", "code", "message"},
			pgx.CopyFromSlice(len(failures), func(i int) ([]any, error) {
				row := failures[i]
				return []any{job.ID, i + 1, row.Line, row.Column, row.Code, row.Message}, nil
			}))
		if err != nil {
			return err
		}
	}
	_, err := importDB(ctx).Exec(ctx, "DELETE FROM sys_register_import_chunks WHERE import_id=$1", job.ID)
	if err != nil {
		return err
	}
	if err := r.events.Write(ctx, eventlog.Event{
		Category: eventlog.CategoryBackground, Severity: eventlog.SeverityInfo, EventType: "register_import.finished",
		Source: "register-import", UserID: job.Author.String(), EntityType: "register", EntityID: &job.ID,
		Message: "Загрузка регистра завершена", Details: map[string]any{"register": job.Key, "status": status},
	}); err != nil {
		return err
	}
	return r.notify(ctx, job, status)
}

// notify tells the author how a started import ended. A cancelled import
// was cancelled by its author, and an expired one was never started.
func (r *ImportJobs) notify(ctx context.Context, job registerimport.Job, status registerimport.Status) error {
	if r.notices == nil {
		return nil
	}
	label := r.labels[job.Key]
	if label == "" {
		label = job.Key
	}
	notice := &notifications.Notification{UserID: job.Author, Link: new("/registers/imports/" + job.ID.String())}
	switch status {
	case registerimport.Completed:
		notice.Title, notice.Severity = "Загрузка завершена", notifications.SeveritySuccess
		notice.Message = fmt.Sprintf("«%s», %s: записано %d, удалено %d", label, job.Name, job.Result.Written, job.Result.Deleted)
	case registerimport.Checked:
		notice.Title, notice.Severity = "Проверка файла завершена", notifications.SeverityInfo
		notice.Message = fmt.Sprintf("«%s», %s: будет записано %d, удалено %d", label, job.Name, job.Result.WouldWrite, job.Result.WouldDelete)
	case registerimport.Failed:
		notice.Title, notice.Severity = "Загрузка не выполнена", notifications.SeverityError
		notice.Message = fmt.Sprintf("«%s», %s: %s", label, job.Name, job.ErrorMessage)
		if job.Progress.ErrorCount > 0 {
			notice.Message += fmt.Sprintf(", ошибок: %d", job.Progress.ErrorCount)
		}
	default:
		return nil
	}
	return r.notices.CreateBatch(ctx, []*notifications.Notification{notice})
}
