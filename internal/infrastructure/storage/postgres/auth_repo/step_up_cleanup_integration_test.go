//go:build integration

package auth_repo

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func TestStepUpCleanupKeepsConfirmationsInForce(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	require.NotEmpty(t, dsn)
	pool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	defer pool.Close()
	txm := postgres.NewTxManagerFromRawPool(pool)
	ctx := tenant.WithTxManager(t.Context(), txm)
	rollback := errors.New("rollback fixture")
	err = txm.RunInTransaction(ctx, func(ctx context.Context) error {
		q := txm.GetQuerier(ctx)
		userID, sessionID := id.New(), id.New()
		_, err := q.Exec(ctx, `INSERT INTO auth_users(id,email,password_hash) VALUES($1,$1::text||'@cleanup.test','fixture');
		INSERT INTO auth_sessions(id,user_id,user_auth_version,policy_version,expires_at) VALUES($2,$1,1,1,NOW()+interval '30 days');`, pgx.QueryExecModeSimpleProtocol, userID, sessionID)
		require.NoError(t, err)
		repo := NewMFARepo()
		require.NoError(t, repo.CreateStepUpConfirmation(ctx, sessionID, userID, "t", "in-force", time.Now().Add(time.Hour)))
		require.NoError(t, repo.CreateStepUpConfirmation(ctx, sessionID, userID, "t", "expired", time.Now().Add(-time.Hour)))

		n, err := repo.DeleteExpiredStepUps(ctx)
		require.NoError(t, err)
		require.GreaterOrEqual(t, n, 1)
		rows, err := q.Query(ctx, `SELECT action_code FROM auth_step_up_confirmations WHERE user_id=$1`, userID)
		require.NoError(t, err)
		actions, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err)
		require.Equal(t, []string{"in-force"}, actions)
		return rollback
	})
	require.ErrorIs(t, err, rollback)
}
