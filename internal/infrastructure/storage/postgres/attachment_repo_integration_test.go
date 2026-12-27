//go:build integration

package postgres_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/attachment"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
)

// An attached file outlives the cleanup of temporary ones; a removed one is
// kept until its retention ends and is purged with its content after it.
func TestAttachmentRetention(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	require.NotEmpty(t, dsn)
	pool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	ctx := tenant.WithTxManager(t.Context(), postgres.NewTxManagerFromRawPool(pool))
	repo, uploads := postgres.NewAttachmentRepo(), tempfile_repo.Store{}
	object, author := attachment.ObjectRef{Type: "retention_test", ID: id.New()}, id.New()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM sys_attachments WHERE owner_id = $1`, object.ID)
	})
	upload := func() attachment.File {
		t.Helper()
		sum := sha256.Sum256([]byte("abc"))
		file, err := tempfile.Describe("a.txt", 3, hex.EncodeToString(sum[:]), 10)
		require.NoError(t, err)
		require.NoError(t, uploads.CreateFile(ctx, file, author))
		require.NoError(t, uploads.Put(ctx, file.FileID, 0, sum[:], []byte("abc")))
		_, err = pool.Exec(ctx, `UPDATE sys_temporary_files SET last_activity_at = now() - interval '25 hours' WHERE id = $1`, file.FileID)
		require.NoError(t, err)
		return attachment.File{ID: file.FileID, Name: file.Name, MediaType: "text/plain", Size: file.Size, SHA256: file.Hash, Chunks: file.Chunks}
	}
	kept, recent, expired, abandoned := upload(), upload(), upload(), upload()
	for _, file := range []attachment.File{kept, recent, expired} {
		require.NoError(t, repo.Add(ctx, object, file, author))
	}
	require.NoError(t, uploads.Cleanup(ctx))
	_, err = uploads.FindOwned(ctx, abandoned.ID, author)
	require.True(t, apperror.IsNotFound(err))
	content, err := repo.Chunk(ctx, kept.ID, 0)
	require.NoError(t, err)
	require.Equal(t, "abc", string(content))

	for file, age := range map[id.ID]string{recent.ID: "29 days 23 hours", expired.ID: "30 days 1 minute"} {
		require.NoError(t, repo.Remove(ctx, file, author))
		_, err := pool.Exec(ctx, `UPDATE sys_attachments SET removed_at = now() - $2::interval WHERE id = $1`, file, age)
		require.NoError(t, err)
	}
	// The end of the retention does not wait for the hourly job.
	files, err := repo.List(ctx, object)
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Equal(t, []id.ID{kept.ID, recent.ID}, []id.ID{files[0].ID, files[1].ID})
	_, err = repo.Find(ctx, object, expired.ID)
	require.True(t, apperror.IsNotFound(err))

	_, err = repo.PurgeRemoved(ctx)
	require.NoError(t, err)
	var chunks int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM sys_attachment_chunks WHERE attachment_id = ANY($1)`, []id.ID{kept.ID, recent.ID, expired.ID}).Scan(&chunks))
	require.Equal(t, 2, chunks)
	_, err = repo.Chunk(ctx, expired.ID, 0)
	require.Error(t, err)
}
