package operation_repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// RecentJob is an operation without its typed options and result. Message is
// the error, or the "message" of the result.
type RecentJob struct {
	ID         id.ID
	Kind       string
	Author     id.ID
	Status     operation.Status
	FileName   string
	Progress   operation.Progress
	Message    string
	CreatedAt  time.Time
	FinishedAt *time.Time
}

// Recent lists the operations of configuration-defined kinds, newest first. A
// nil author lists everyone's.
func Recent(ctx context.Context, kinds []string, author *id.ID, offset, limit int) ([]RecentJob, error) {
	stored := make([]string, len(kinds))
	for i, kind := range kinds {
		stored[i] = _sdkKind + kind
	}
	rows, err := db(ctx).Query(ctx, `SELECT id, kind, author_id, status, coalesce(file_info->>'Name', ''), phase, bytes_read, rows, applied, error_count,
			coalesce(nullif(error_message, ''), result->>'message', ''), created_at, finished_at
		FROM sys_operations WHERE kind = ANY($1) AND ($2::uuid IS NULL OR author_id = $2)
		ORDER BY created_at DESC, id DESC OFFSET $3 LIMIT $4`, stored, author, offset, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent operations: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (RecentJob, error) {
		var job RecentJob
		err := row.Scan(&job.ID, &job.Kind, &job.Author, &job.Status, &job.FileName, &job.Progress.Phase, &job.Progress.Bytes, &job.Progress.Rows,
			&job.Progress.Applied, &job.Progress.ErrorCount, &job.Message, &job.CreatedAt, &job.FinishedAt)
		job.Kind = strings.TrimPrefix(job.Kind, _sdkKind)
		return job, err
	})
}
