//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

const _functionalOptionLockClass = 0x4d484f50

func TestOptionWritesSerialize(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	repo := postgres.NewOptionsRepo()

	// The outer transaction holds A's lock while the test observes B in
	// PostgreSQL's wait queue. Rolling back A also releases B on failure.
	runQueuedWrite := func(t *testing.T, writeA, writeB func(context.Context) error) error {
		t.Helper()
		ctx, cancel := context.WithTimeout(db.Context(appctx.UserContext{}), 10*time.Second)
		defer cancel()
		done := make(chan error, 1)
		require.NoError(t, repo.WithWriteLock(ctx, func(ctx context.Context) error {
			var blocker int
			require.NoError(t, db.Tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&blocker))
			workerCtx, stop := context.WithTimeout(db.Context(appctx.UserContext{}), 10*time.Second)
			t.Cleanup(func() {
				stop()
				// Wait for cleanup even when a fatal assertion exits early.
				for range done {
				}
			})
			go func() {
				defer close(done)
				done <- writeB(workerCtx)
			}()
			require.Eventually(t, func() bool {
				var waiting bool
				err := db.Pool.QueryRow(ctx, `
					SELECT EXISTS (
						SELECT 1 FROM pg_locks
						WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
						  AND classid = $1 AND objid = 0 AND objsubid = 2 AND NOT granted
						  AND $2 = ANY(pg_blocking_pids(pid))
					)`, _functionalOptionLockClass, blocker).Scan(&waiting)
				return err == nil && waiting
			}, 4*time.Second, 15*time.Millisecond, "writer B did not wait for writer A")
			return writeA(ctx)
		}))
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			t.Fatal("writer B did not complete after writer A committed")
			return ctx.Err()
		}
	}

	t.Run("reader after wait sees the committed writer", func(t *testing.T) {
		var stored map[string]bool
		require.NoError(t, runQueuedWrite(t, func(ctx context.Context) error {
			return repo.Set(ctx, "snapshot", true, nil)
		}, func(ctx context.Context) error {
			return repo.WithWriteLock(ctx, func(ctx context.Context) error {
				var err error
				stored, err = repo.Stored(ctx)
				return err
			})
		}))
		require.Contains(t, stored, "snapshot")
		require.True(t, stored["snapshot"])
	})

	t.Run("a holder waits for the writer and sees what it committed", func(t *testing.T) {
		var held map[string]bool
		require.NoError(t, runQueuedWrite(t, func(ctx context.Context) error {
			return repo.Set(ctx, "held", true, nil)
		}, func(ctx context.Context) error {
			return db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
				// The read before the wait must not decide what is seen after it.
				if _, err := repo.Stored(ctx); err != nil {
					return err
				}
				var err error
				held, err = repo.StoredHeld(ctx)
				return err
			})
		}))
		require.True(t, held["held"])
	})

	t.Run("holders do not wait for each other, a writer waits for them", func(t *testing.T) {
		ctx := db.Context(appctx.UserContext{})
		_, err := repo.StoredHeld(ctx)
		require.ErrorContains(t, err, "requires a transaction")
		require.NoError(t, db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			if _, err := repo.StoredHeld(ctx); err != nil {
				return err
			}
			other, err := db.Pool.Begin(t.Context())
			require.NoError(t, err)
			defer func() { require.NoError(t, other.Rollback(t.Context())) }()
			var shared, exclusive bool
			require.NoError(t, other.QueryRow(t.Context(), "SELECT pg_try_advisory_xact_lock_shared($1, 0)", _functionalOptionLockClass).Scan(&shared))
			require.NoError(t, other.QueryRow(t.Context(), "SELECT pg_try_advisory_xact_lock($1, 0)", _functionalOptionLockClass).Scan(&exclusive))
			require.True(t, shared)
			require.False(t, exclusive)
			return nil
		}))
	})

	t.Run("reject writes without the option lock", func(t *testing.T) {
		ctx := db.Context(appctx.UserContext{})
		require.ErrorContains(t, repo.Set(ctx, "outside", true, nil), "require WithWriteLock")
		require.NoError(t, db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			require.ErrorContains(t, repo.Set(ctx, "outside", true, nil), "require WithWriteLock")
			return nil
		}))
		stored, err := repo.Stored(ctx)
		require.NoError(t, err)
		require.NotContains(t, stored, "outside")
	})

	t.Run("repeatable read is refused without a lock", func(t *testing.T) {
		opts := postgres.DefaultTxOptions()
		opts.IsolationLevel = pgx.RepeatableRead
		require.NoError(t, db.Tx.RunInTransactionWithOptions(db.Context(appctx.UserContext{}), opts, func(ctx context.Context) error {
			called := false
			err := repo.WithWriteLock(ctx, func(context.Context) error {
				called = true
				return nil
			})
			require.ErrorContains(t, err, "require read committed")
			require.False(t, called)
			var locked bool
			require.NoError(t, db.Tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM pg_locks
				  WHERE pid = pg_backend_pid() AND locktype = 'advisory'
				    AND classid = $1 AND objid = 0 AND objsubid = 2)
			`, _functionalOptionLockClass).Scan(&locked))
			require.False(t, locked)
			return nil
		}))
	})

	t.Run("enabling a child races with disabling its parent", func(t *testing.T) {
		a := options.NewOption("a", "A", options.EnabledByDefault())
		b := options.NewOption("b", "B", options.DependsOn(a))
		svc := options.NewService([]options.Declared{
			{Option: a, Layer: options.LayerBase}, {Option: b, Layer: options.LayerAddOn},
		}, repo, postgres.NewEventLogRepo())
		ctx := db.Context(appctx.UserContext{})
		enableChild := func(ctx context.Context) error {
			_, err := svc.Set(ctx, "b", true, nil)
			return err
		}
		disableParent := func(ctx context.Context) error {
			_, err := svc.Set(ctx, "a", false, nil)
			return err
		}
		tests := []struct {
			name       string
			first      func(context.Context) error
			second     func(context.Context) error
			wantCode   string
			wantActive bool
		}{
			{"child wins", enableChild, disableParent, apperror.CodeOptionDependentsEnabled, true},
			{"parent wins", disableParent, enableChild, apperror.CodeOptionDependencyDisabled, false},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				require.NoError(t, repo.WithWriteLock(ctx, func(ctx context.Context) error {
					if err := repo.Set(ctx, "a", true, nil); err != nil {
						return err
					}
					return repo.Set(ctx, "b", false, nil)
				}))

				err := runQueuedWrite(t, tt.first, tt.second)
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok, "%v", err)
				require.Equal(t, tt.wantCode, appErr.Code)
				stored, err := repo.Stored(ctx)
				require.NoError(t, err)
				require.Contains(t, stored, "a")
				require.Contains(t, stored, "b")
				require.Equal(t, tt.wantActive, stored["a"])
				require.Equal(t, tt.wantActive, stored["b"])
			})
		}
	})
}
