package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/attachment"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// purgeBatch keeps one DELETE of removed files short: each may hold up to
// attachment.MaxFileSize of content.
const purgeBatch = 20

// AttachmentRepo keeps the files of catalog items and documents.
type AttachmentRepo struct{}

func NewAttachmentRepo() *AttachmentRepo { return &AttachmentRepo{} }

func (*AttachmentRepo) db(ctx context.Context) Querier { return MustGetTxManager(ctx).GetQuerier(ctx) }

// LockObject takes the lock an update of the object takes; references to the
// object are not held up.
func (r *AttachmentRepo) LockObject(ctx context.Context, table string, object id.ID) error {
	var found id.ID
	err := r.db(ctx).QueryRow(ctx, fmt.Sprintf(`SELECT id FROM %s WHERE id = $1 FOR NO KEY UPDATE`, pgx.Identifier{table}.Sanitize()), object).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperror.NewNotFound("object", object)
	}
	if err != nil {
		return fmt.Errorf("lock %s for its files: %w", table, err)
	}
	return nil
}

func (r *AttachmentRepo) Add(ctx context.Context, object attachment.ObjectRef, file attachment.File, author id.ID) error {
	if _, err := r.db(ctx).Exec(ctx, `
		INSERT INTO sys_attachments (id, owner_type, owner_id, file_name, media_type, file_size, sha256, chunks, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		file.ID, object.Type, object.ID, file.Name, file.MediaType, file.Size, file.SHA256, file.Chunks, author); err != nil {
		return fmt.Errorf("add attachment: %w", err)
	}
	if _, err := r.db(ctx).Exec(ctx, `
		INSERT INTO sys_attachment_chunks (attachment_id, n, data)
		SELECT file_id, n, data FROM sys_temporary_file_chunks WHERE file_id = $1`, file.ID); err != nil {
		return fmt.Errorf("copy attachment content: %w", err)
	}
	if _, err := r.db(ctx).Exec(ctx, `DELETE FROM sys_temporary_files WHERE id = $1`, file.ID); err != nil {
		return fmt.Errorf("drop attached upload: %w", err)
	}
	return nil
}

// A removed file whose retention has ended is gone before the cleanup job
// reaches it.
const selectAttachments = `
	SELECT a.id, a.file_name, a.media_type, a.file_size, a.sha256, a.chunks, a.created_at,
	       COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', author.first_name, author.last_name)), ''), author.email, ''),
	       a.removed_at,
	       COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', remover.first_name, remover.last_name)), ''), remover.email, '')
	FROM sys_attachments a
	LEFT JOIN auth_users author ON author.id = a.created_by
	LEFT JOIN auth_users remover ON remover.id = a.removed_by
	WHERE a.owner_type = $1 AND a.owner_id = $2 AND (a.removed_at IS NULL OR a.removed_at > now() - $3::interval)`

func scanAttachment(row pgx.CollectableRow) (attachment.File, error) {
	var f attachment.File
	err := row.Scan(&f.ID, &f.Name, &f.MediaType, &f.Size, &f.SHA256, &f.Chunks, &f.CreatedAt, &f.Author, &f.RemovedAt, &f.RemovedBy)
	return f, err
}

func (r *AttachmentRepo) List(ctx context.Context, object attachment.ObjectRef) ([]attachment.File, error) {
	rows, err := r.db(ctx).Query(ctx, selectAttachments+` ORDER BY a.removed_at DESC NULLS FIRST, a.created_at, a.id`, object.Type, object.ID, attachment.Retention)
	if err != nil {
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	files, err := pgx.CollectRows(rows, scanAttachment)
	if err != nil {
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	return files, nil
}

func (r *AttachmentRepo) Find(ctx context.Context, object attachment.ObjectRef, file id.ID) (attachment.File, error) {
	rows, err := r.db(ctx).Query(ctx, selectAttachments+` AND a.id = $4`, object.Type, object.ID, attachment.Retention, file)
	if err != nil {
		return attachment.File{}, fmt.Errorf("find attachment: %w", err)
	}
	found, err := pgx.CollectExactlyOneRow(rows, scanAttachment)
	if errors.Is(err, pgx.ErrNoRows) {
		return found, apperror.NewNotFound("file", file)
	}
	if err != nil {
		return found, fmt.Errorf("find attachment: %w", err)
	}
	return found, nil
}

func (r *AttachmentRepo) CountInUse(ctx context.Context, object attachment.ObjectRef) (int, error) {
	var count int
	if err := r.db(ctx).QueryRow(ctx, `SELECT count(*) FROM sys_attachments WHERE owner_type = $1 AND owner_id = $2 AND removed_at IS NULL`,
		object.Type, object.ID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count attachments: %w", err)
	}
	return count, nil
}

func (r *AttachmentRepo) Remove(ctx context.Context, file, by id.ID) error {
	if _, err := r.db(ctx).Exec(ctx, `UPDATE sys_attachments SET removed_at = clock_timestamp(), removed_by = $2 WHERE id = $1`, file, by); err != nil {
		return fmt.Errorf("remove attachment: %w", err)
	}
	return nil
}

func (r *AttachmentRepo) Restore(ctx context.Context, file id.ID) error {
	if _, err := r.db(ctx).Exec(ctx, `UPDATE sys_attachments SET removed_at = NULL, removed_by = NULL WHERE id = $1`, file); err != nil {
		return fmt.Errorf("restore attachment: %w", err)
	}
	return nil
}

func (r *AttachmentRepo) Chunk(ctx context.Context, file id.ID, n int) ([]byte, error) {
	var data []byte
	err := r.db(ctx).QueryRow(ctx, `SELECT data FROM sys_attachment_chunks WHERE attachment_id = $1 AND n = $2`, file, n).Scan(&data)
	return data, err
}

// DeleteOf deletes the files of deleted objects with their content, in the
// transaction that deletes the objects.
func (r *AttachmentRepo) DeleteOf(ctx context.Context, ownerType string, objects ...id.ID) error {
	if _, err := r.db(ctx).Exec(ctx, `DELETE FROM sys_attachments WHERE owner_type = $1 AND owner_id = ANY($2)`, ownerType, objects); err != nil {
		return fmt.Errorf("delete attachments of %s: %w", ownerType, err)
	}
	return nil
}

// PurgeRemoved deletes the content of removed files whose retention has ended.
func (r *AttachmentRepo) PurgeRemoved(ctx context.Context) (int, error) {
	purged := 0
	for {
		tag, err := r.db(ctx).Exec(ctx, `
			DELETE FROM sys_attachments WHERE id IN (
				SELECT id FROM sys_attachments WHERE removed_at <= now() - $1::interval
				ORDER BY removed_at LIMIT $2 FOR UPDATE SKIP LOCKED)`, attachment.Retention, purgeBatch)
		if err != nil {
			return purged, fmt.Errorf("purge removed attachments: %w", err)
		}
		purged += int(tag.RowsAffected())
		if tag.RowsAffected() < purgeBatch {
			return purged, nil
		}
	}
}
