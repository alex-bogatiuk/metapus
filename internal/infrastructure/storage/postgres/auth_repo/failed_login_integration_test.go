//go:build integration

package auth_repo

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// Concurrent wrong passwords must all count: a read-modify-write with an
// optimistic version lost every attempt but one and kept the account open.
func TestRecordFailedLoginCountsConcurrentFailures(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	require.NotEmpty(t, dsn, "explicit disposable PostgreSQL database is required")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	schema := "failed_login_" + id.New().String()[:8]
	admin, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer admin.Close()
	_, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`)
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	_, err = pool.Exec(ctx, `
		CREATE TABLE auth_users (
			id uuid PRIMARY KEY,
			failed_login_attempts int NOT NULL DEFAULT 0,
			locked_until timestamptz,
			deletion_mark boolean NOT NULL DEFAULT false,
			version int NOT NULL DEFAULT 1)`)
	require.NoError(t, err)
	userID := id.New()
	_, err = pool.Exec(ctx, `INSERT INTO auth_users(id) VALUES ($1)`, userID)
	require.NoError(t, err)

	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))
	repo := NewUserRepo()
	const failures, maxAttempts = 20, 5
	lockUntil := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	var wg sync.WaitGroup
	errs := make(chan error, failures)
	for range failures {
		wg.Go(func() {
			_, err := repo.RecordFailedLogin(ctx, userID, maxAttempts, lockUntil)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	var attempts, version int
	var locked *time.Time
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT failed_login_attempts, locked_until, version FROM auth_users WHERE id = $1`, userID,
	).Scan(&attempts, &locked, &version))
	require.Equal(t, failures, attempts)
	require.Equal(t, 1+failures, version, "a stale Update must conflict instead of resetting the counter")
	require.NotNil(t, locked)
	require.True(t, locked.Equal(lockUntil))
}
