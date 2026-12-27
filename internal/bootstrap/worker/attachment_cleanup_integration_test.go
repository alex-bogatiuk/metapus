//go:build integration

package worker

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/workerjob"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// The hourly cleanup of a tenant purges the files whose retention has ended
// and records it with the other jobs.
func TestTheHourlyCleanupPurgesRemovedAttachments(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.WithTxManager(t.Context(), postgres.NewTxManagerFromRawPool(db.Pool))
	kept, removed := id.New(), id.New()
	_, err := db.Pool.Exec(ctx, `INSERT INTO sys_attachments (id, owner_type, owner_id, file_name, media_type, file_size, sha256, chunks, created_by, removed_at, removed_by)
		SELECT f.id, 'currency', $1, 'a.txt', 'text/plain', 1, sha256('x'), 1, $1, f.removed_at, CASE WHEN f.removed_at IS NOT NULL THEN $1::uuid END
		FROM (VALUES ($2::uuid, NULL::timestamptz), ($3::uuid, now() - interval '31 days')) f(id, removed_at)`, id.New(), kept, removed)
	require.NoError(t, err)

	jobs := postgres.NewWorkerJobRepo(db.Pool)
	w := &MultiTenantWorker{log: logger.Default()}
	w.cleanupPlatform(ctx, db.Pool, db.ID.String(), workerjob.NewRecorder(jobs, w.log), postgres.NewOutboxRelay(db.Pool, 1, nil), jobs)

	var left []id.ID
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT array_agg(id) FROM sys_attachments`).Scan(&left))
	require.Equal(t, []id.ID{kept}, left)
	var status string
	var processed int
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT status, items_processed FROM sys_worker_jobs WHERE job_name = 'cleanup.attachments'`).Scan(&status, &processed))
	require.Equal(t, "success", status)
	require.Equal(t, 1, processed)
}
