// Package tempfile_repo stores upload parts in the tenant database.
package tempfile_repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

type Store struct{}

func db(ctx context.Context) postgres.Querier { return postgres.MustGetTxManager(ctx).GetQuerier(ctx) }

func (Store) CreateFile(ctx context.Context, f tempfile.File, owner id.ID) error {
	_, err := db(ctx).Exec(ctx, "INSERT INTO sys_temporary_files (id,owner_id,file_name,file_size,sha256,chunks) VALUES ($1,$2,$3,$4,$5,$6)", f.FileID, owner, f.Name, f.Size, f.Hash, f.Chunks)
	return err
}

func (Store) LockOwned(ctx context.Context, uid, owner id.ID) (tempfile.File, error) {
	return findOwned(ctx, " AND operation_id IS NULL FOR UPDATE", uid, owner)
}

func (Store) FindOwned(ctx context.Context, uid, owner id.ID) (tempfile.File, error) {
	return findOwned(ctx, "", uid, owner)
}

func findOwned(ctx context.Context, condition string, uid, owner id.ID) (tempfile.File, error) {
	var file tempfile.File
	err := db(ctx).QueryRow(ctx, "SELECT id,file_name,file_size,sha256,chunks FROM sys_temporary_files WHERE id=$1 AND owner_id=$2"+condition, uid, owner).
		Scan(&file.FileID, &file.Name, &file.Size, &file.Hash, &file.Chunks)
	if errors.Is(err, pgx.ErrNoRows) {
		return file, apperror.NewNotFound("temporary file", uid)
	}
	return file, err
}

func (Store) Cleanup(ctx context.Context) error {
	for {
		tag, err := db(ctx).Exec(ctx, `DELETE FROM sys_temporary_files WHERE id IN (SELECT id FROM sys_temporary_files
            WHERE operation_id IS NULL AND last_activity_at < clock_timestamp()-interval '24 hours'
            ORDER BY last_activity_at LIMIT 100 FOR UPDATE SKIP LOCKED)`)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
	}
}

func (Store) Put(ctx context.Context, uid id.ID, n int, hash, data []byte) error {
	_, err := db(ctx).Exec(ctx, `INSERT INTO sys_temporary_file_chunks (file_id,n,size,sha256,data)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (file_id,n)
		DO UPDATE SET size=excluded.size, sha256=excluded.sha256, data=excluded.data`, uid, n, len(data), hash, data)
	if err != nil {
		return err
	}
	_, err = db(ctx).Exec(ctx, "UPDATE sys_temporary_files SET last_activity_at=clock_timestamp() WHERE id=$1", uid)
	return err
}

func (Store) HasAllChunks(ctx context.Context, job tempfile.File) (bool, error) {
	var valid bool
	err := db(ctx).QueryRow(ctx, `SELECT count(*) = $2 AND coalesce(bool_and(
		n < $2 AND size = least($3::bigint, $4 - n::bigint*$3)), false)
		FROM sys_temporary_file_chunks WHERE file_id=$1`, job.FileID, job.Chunks, tempfile.ChunkSize, job.Size).Scan(&valid)
	return valid, err
}

func (Store) Chunk(ctx context.Context, uid id.ID, n int) ([]byte, error) {
	var data []byte
	err := db(ctx).QueryRow(ctx, "SELECT data FROM sys_temporary_file_chunks WHERE file_id=$1 AND n=$2", uid, n).Scan(&data)
	return data, err
}
