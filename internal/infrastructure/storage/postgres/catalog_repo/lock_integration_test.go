//go:build integration

package catalog_repo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/counterparty"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

const _catalogClass = 0x4d485952

func TestLockCatalog(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx, cancel := context.WithTimeout(db.Context(appctx.UserContext{IsAdmin: true}), 30*time.Second)
	defer cancel()
	def := counterparty.Definition
	exclusive := func(ctx context.Context) error { return catalog_repo.LockCatalog(ctx, def) }
	shared := func(ctx context.Context) error { return catalog_repo.LockCatalogShared(ctx, def) }
	hierarchy := catalog_repo.NewCounterpartyRepo().LockHierarchy

	t.Run("compatible_and_reentrant", func(t *testing.T) {
		require.NoError(t, db.Tx.RunInTransaction(ctx, func(holder context.Context) error {
			require.NoError(t, shared(holder))
			require.NoError(t, db.Tx.RunInTransaction(ctx, func(reader context.Context) error {
				require.NoError(t, postgres.SetLocalLockTimeout(reader, db.Tx.GetQuerier(reader), "100ms"))
				return shared(reader)
			}))
			require.NoError(t, exclusive(holder)) // The other reader has committed.
			require.NoError(t, postgres.SetLocalLockTimeout(holder, db.Tx.GetQuerier(holder), "100ms"))
			require.NoError(t, exclusive(holder))
			require.NoError(t, shared(holder))
			require.NoError(t, hierarchy(holder))
			return db.Tx.RunInTransaction(ctx, func(other context.Context) error {
				require.NoError(t, postgres.SetLocalLockTimeout(other, db.Tx.GetQuerier(other), "100ms"))
				return catalog_repo.LockCatalog(other, currency.Definition)
			})
		}))
	})

	tests := []struct {
		name string
		give func(context.Context) error
		wait func(context.Context) error
	}{
		{"exclusive_waits_for_shared", shared, exclusive},
		{"exclusive_waits_for_exclusive", exclusive, exclusive},
		{"shared_waits_for_exclusive", exclusive, shared},
		{"catalog_waits_for_hierarchy", hierarchy, exclusive},
		{"hierarchy_waits_for_catalog", exclusive, hierarchy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			done := make(chan error, 1)
			require.NoError(t, db.Tx.RunInTransaction(ctx, func(holder context.Context) error {
				require.NoError(t, tt.give(holder))
				var holderPID int
				require.NoError(t, db.Tx.GetQuerier(holder).QueryRow(holder, "SELECT pg_backend_pid()").Scan(&holderPID))
				go func() { done <- db.Tx.RunInTransaction(ctx, tt.wait) }()
				require.Eventually(t, func() bool {
					var waiting bool
					err := db.Pool.QueryRow(ctx, `
						SELECT EXISTS (
							SELECT 1 FROM pg_locks
							WHERE locktype = 'advisory' AND classid = $1 AND objid = $2::regclass
							  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
							  AND objsubid = 2 AND NOT granted AND $3 = ANY(pg_blocking_pids(pid))
						)`, _catalogClass, def.Table, holderPID).Scan(&waiting)
					return err == nil && waiting
				}, 3*time.Second, 10*time.Millisecond)
				return nil
			}))
			require.NoError(t, <-done)
		})
	}

	t.Run("savepoint_rollback", func(t *testing.T) {
		require.NoError(t, db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			require.NoError(t, exclusive(ctx))
			q := db.Tx.GetQuerier(ctx)
			held := func(table string) bool {
				t.Helper()
				var held bool
				require.NoError(t, q.QueryRow(ctx, `
					SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory'
						AND pid = pg_backend_pid() AND classid = $1 AND objid = $2::regclass
						AND objsubid = 2 AND granted)`, _catalogClass, table).Scan(&held))
				return held
			}
			_, err := q.Exec(ctx, "SAVEPOINT row_write")
			require.NoError(t, err)
			require.NoError(t, exclusive(ctx))
			require.NoError(t, catalog_repo.LockCatalog(ctx, currency.Definition))
			require.True(t, held(def.Table))
			require.True(t, held(currency.Definition.Table))
			_, err = q.Exec(ctx, "ROLLBACK TO SAVEPOINT row_write")
			require.NoError(t, err)
			require.True(t, held(def.Table), "the first lock predates the savepoint")
			require.False(t, held(currency.Definition.Table), "the savepoint acquired this lock")
			return nil
		}))
	})

	t.Run("invalid_context_and_definition", func(t *testing.T) {
		require.ErrorContains(t, exclusive(t.Context()), "requires a transaction")
		require.ErrorContains(t, exclusive(ctx), "requires a transaction")
		require.ErrorContains(t, db.Tx.RunInTransactionWithOptions(ctx,
			postgres.TxOptions{IsolationLevel: pgx.RepeatableRead}, shared), "require read committed")
		err := db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			require.ErrorContains(t, catalog_repo.LockCatalog(ctx, entity.Definition{Kind: entity.DocumentKind, Table: def.Table}), "requires a catalog")
			require.ErrorContains(t, catalog_repo.LockCatalogShared(ctx, entity.Definition{Kind: entity.CatalogKind}), "with a table")
			err := catalog_repo.LockCatalog(ctx, entity.Definition{Kind: entity.CatalogKind, Table: "cat_missing"})
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			require.Equal(t, "42P01", pgErr.Code)
			return err
		})
		require.Error(t, err)
	})
}

func TestLockCatalogWithTimeout(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx, cancel := context.WithTimeout(db.Context(appctx.UserContext{IsAdmin: true}), 10*time.Second)
	defer cancel()
	def := currency.Definition
	for _, setting := range []string{"0", "2s", "100ms"} {
		t.Run("restores_"+setting, func(t *testing.T) {
			require.NoError(t, db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
				q := db.Tx.GetQuerier(ctx)
				require.NoError(t, postgres.SetLocalLockTimeout(ctx, q, setting))
				require.NoError(t, catalog_repo.LockCatalogWithTimeout(ctx, def, 500*time.Millisecond))
				var after string
				require.NoError(t, q.QueryRow(ctx, "SHOW lock_timeout").Scan(&after))
				require.Equal(t, setting, after)
				return nil
			}))
		})
	}
	t.Run("refused_isolation_restores", func(t *testing.T) {
		err := db.Tx.RunInTransactionWithOptions(ctx, postgres.TxOptions{IsolationLevel: pgx.RepeatableRead}, func(ctx context.Context) error {
			q := db.Tx.GetQuerier(ctx)
			require.NoError(t, postgres.SetLocalLockTimeout(ctx, q, "2s"))
			err := catalog_repo.LockCatalogWithTimeout(ctx, def, 500*time.Millisecond)
			require.ErrorContains(t, err, "require read committed")
			var after string
			var held bool
			require.NoError(t, q.QueryRow(ctx, `
				SELECT current_setting('lock_timeout'), EXISTS (SELECT 1 FROM pg_locks
					WHERE locktype = 'advisory' AND pid = pg_backend_pid() AND classid = $1)`, _catalogClass).Scan(&after, &held))
			require.Equal(t, "2s", after)
			require.False(t, held, "the refused statement takes no lock")
			return err
		})
		require.ErrorContains(t, err, "require read committed")
	})
	tests := []struct {
		giveSetting string
		giveTimeout time.Duration
		wantWait    time.Duration
	}{
		{"0", 200 * time.Millisecond, 200 * time.Millisecond},
		{"100ms", 10 * time.Second, 100 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s_with_%s", tt.giveSetting, tt.giveTimeout), func(t *testing.T) {
			require.NoError(t, db.Tx.RunInTransaction(ctx, func(holder context.Context) error {
				require.NoError(t, catalog_repo.LockCatalog(holder, def))
				err := db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
					q := db.Tx.GetQuerier(ctx)
					require.NoError(t, postgres.SetLocalLockTimeout(ctx, q, tt.giveSetting))
					start := time.Now()
					err := catalog_repo.LockCatalogWithTimeout(ctx, def, tt.giveTimeout)
					elapsed := time.Since(start)
					require.ErrorIs(t, err, catalog_repo.ErrCatalogBusy)
					require.GreaterOrEqual(t, elapsed, tt.wantWait)
					require.Less(t, elapsed, tt.wantWait+500*time.Millisecond)
					_, probeErr := q.Exec(ctx, "SELECT 1")
					var pgErr *pgconn.PgError
					require.ErrorAs(t, probeErr, &pgErr)
					require.Equal(t, "25P02", pgErr.Code)
					return err
				})
				require.ErrorIs(t, err, catalog_repo.ErrCatalogBusy)
				return nil
			}))
		})
	}
}
