//go:build integration

package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	coretx "github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
)

type subordinateQueryTraceKey struct{}

type subordinateQueryTracer struct{}

func (subordinateQueryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if trace, ok := ctx.Value(subordinateQueryTraceKey{}).(func(string) func(error)); ok {
		if end := trace(data.SQL); end != nil {
			return context.WithValue(ctx, subordinateQueryTraceEndKey{}, end)
		}
	}
	return ctx
}

type subordinateQueryTraceEndKey struct{}

func (subordinateQueryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if end, ok := ctx.Value(subordinateQueryTraceEndKey{}).(func(error)); ok {
		end(data.Err)
	}
}

func subordinateAsync[T any](operation func() T) <-chan T {
	done := make(chan T, 1)
	go func() { done <- operation() }()
	return done
}

func subordinateWait[T any](t *testing.T, done <-chan T) T {
	t.Helper()
	select {
	case value := <-done:
		return value
	case <-time.After(14 * time.Second):
		t.Fatal("операция не завершилась после снятия барьера")
		var zero T
		return zero
	}
}

type subordinateBarrier struct {
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
}

func newSubordinateBarrier() *subordinateBarrier {
	return &subordinateBarrier{arrived: make(chan struct{}), release: make(chan struct{})}
}

func (b *subordinateBarrier) stop(ctx context.Context) {
	b.once.Do(func() {
		close(b.arrived)
		select {
		case <-b.release:
		case <-ctx.Done():
		}
	})
}

func subordinateRaceContext(t *testing.T, ctx context.Context, sqlMatches func(string) bool, onMatch func(context.Context, error), deadlock *atomic.Bool) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	t.Cleanup(cancel)
	return context.WithValue(ctx, subordinateQueryTraceKey{}, func(sql string) func(error) {
		return func(err error) {
			if postgres.SQLState(err) == "40P01" {
				deadlock.Store(true)
			}
			if onMatch != nil && sqlMatches(sql) {
				onMatch(ctx, err)
			}
		}
	})
}

func subordinateSQL(fragments ...string) func(string) bool {
	return func(sql string) bool {
		for _, part := range fragments {
			if !strings.Contains(sql, part) {
				return false
			}
		}
		return true
	}
}

func subordinateSuccess(ctx context.Context, err error, barrier *subordinateBarrier) {
	if err == nil {
		barrier.stop(ctx)
	}
}

func subordinateBusy(err error, seen chan struct{}, once *sync.Once) {
	if postgres.SQLState(err) == "55P03" {
		once.Do(func() { close(seen) })
	}
}

func testSubordinateWriteRaces(t *testing.T, f *subordinateFixture) {
	t.Helper()
	t.Run("create_against_cascade_or_direct_mark", func(t *testing.T) {
		for _, rootDef := range []entity.Definition{_subMake, _subModel} {
			for _, code := range []string{"MANUAL", ""} {
				for _, writerFirst := range []bool{true, false} {
					t.Run(fmt.Sprintf("%s/code=%q/write-first=%t", rootDef.Key, code, writerFirst), func(t *testing.T) {
						makeItem := f.create(_subMake, id.New().String(), "Марка для гонки", id.Nil())
						childDef, root := _subModel, makeItem.ID
						if rootDef.Key == _subModel.Key {
							childDef = _subTrim
							root = f.create(_subModel, "R", "Модель для гонки", root).ID
						}
						created := f.raceOwnerWrite(t, rootDef, root, writerFirst, func(ctx context.Context) *httptest.ResponseRecorder {
							return f.call(ctx, "POST", catalogPath(childDef), map[string]any{
								"code": code, "name": "Проверка гонки", "ownerId": root,
							})
						})
						if writerFirst {
							item := optionResponse[subordinateRecord](t, created, 201)
							actual := f.state(childDef, item.ID)
							require.True(t, actual.Marked)
							require.Equal(t, item.Version+1, actual.Version)
						} else {
							subordinateFailure(t, created, 422, "OWNER_DELETION_MARKED", "ownerId")
						}
						require.True(t, f.state(rootDef, root).Marked)
						var live int
						require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM "+childDef.Table+" WHERE owner_id=$1 AND NOT deletion_mark", root).Scan(&live))
						require.Zero(t, live)
					})
				}
			}
		}
	})
	t.Run("transfer_against_new_owner_mark", func(t *testing.T) {
		for _, writerFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("write-first=%t", writerFirst), func(t *testing.T) {
				old := f.create(_subMake, id.New().String(), "Прежний владелец", id.Nil())
				next := f.create(_subMake, id.New().String(), "Новый владелец", id.Nil())
				model := f.create(_subModel, "M", "Переносимая модель", old.ID)
				trim := f.create(_subTrim, "T", "Комплектация", model.ID)
				response := f.raceOwnerWrite(t, _subMake, next.ID, writerFirst, func(ctx context.Context) *httptest.ResponseRecorder {
					return f.update(ctx, _subModel, model, next.ID)
				})
				got := f.state(_subModel, model.ID)
				gotTrim := f.state(_subTrim, trim.ID)
				require.Equal(t, got.ID, gotTrim.OwnerID)
				require.True(t, f.state(_subMake, next.ID).Marked)
				if writerFirst {
					require.Equal(t, 200, response.Code, response.Body.String())
					require.Equal(t, next.ID, got.OwnerID)
					require.True(t, got.Marked)
					require.True(t, gotTrim.Marked)
					require.Equal(t, model.Version+2, got.Version)
					require.Equal(t, trim.Version+1, gotTrim.Version)
				} else {
					subordinateFailure(t, response, 422, "OWNER_DELETION_MARKED", "ownerId")
					require.Equal(t, model, got)
					require.Equal(t, trim, gotTrim)
				}
			})
		}
	})
	t.Run("transfer_commits_during_old_owner_retry", func(t *testing.T) {
		old := f.create(_subMake, "old-wait", "Прежний владелец", id.Nil())
		next := f.create(_subMake, "new-wait", "Новый владелец", id.Nil())
		model := f.create(_subModel, "M", "Модель", old.ID)
		trim := f.create(_subTrim, "T", "Комплектация", model.ID)
		var deadlock atomic.Bool
		written := newSubordinateBarrier()
		writer := subordinateRaceContext(t, f.ctx, subordinateSQL("UPDATE cat_sub_models", "RETURNING version"), func(ctx context.Context, err error) {
			subordinateSuccess(ctx, err, written)
		}, &deadlock)
		moved := subordinateAsync(func() *httptest.ResponseRecorder { return f.update(writer, _subModel, model, next.ID) })
		subordinateWait(t, written.arrived)
		// The writer holds the model repository lock and the moved row; the
		// cascade gives up on whichever it reaches first and retries.
		busy, once := make(chan struct{}), &sync.Once{}
		markCtx := subordinateRaceContext(t, f.ctx, func(string) bool { return true }, func(_ context.Context, err error) {
			subordinateBusy(err, busy, once)
		}, &deadlock)
		marked := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, _subMake, old.ID, true) })
		subordinateWait(t, busy)
		close(written.release)
		after := optionResponse[subordinateRecord](t, subordinateWait(t, moved), 200)
		require.Equal(t, 200, subordinateWait(t, marked).Code)
		require.True(t, f.state(_subMake, old.ID).Marked)
		require.False(t, deadlock.Load())
		require.Equal(t, next.ID, after.OwnerID)
		require.Equal(t, model.Version+1, after.Version)
		require.False(t, after.Marked)
		require.Equal(t, after, f.state(_subModel, model.ID))
		require.Equal(t, trim, f.state(_subTrim, trim.ID))
	})
	t.Run("rls_uses_version_after_share_lock", func(t *testing.T) {
		for _, useImport := range []bool{false, true} {
			t.Run(fmt.Sprintf("import=%t", useImport), func(t *testing.T) {
				root := f.create(_subMake, id.New().String(), "Открытая", id.Nil())
				lock, err := f.db.Pool.Begin(t.Context())
				require.NoError(t, err)
				defer func() { _ = lock.Rollback(t.Context()) }()
				var pid int
				require.NoError(t, lock.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&pid))
				_, err = lock.Exec(t.Context(), "UPDATE cat_sub_makes SET name = 'Закрытая' WHERE id = $1", root.ID)
				require.NoError(t, err)
				user := f.user("catalog:sub_make:read", "catalog:sub_model:create", "catalog:sub_model:update")
				restricted := security.WithDataScope(user, &security.DataScope{Dimensions: map[string][]string{"scope": {"Открытая"}}})
				response := func(owner id.ID) *httptest.ResponseRecorder {
					if useImport {
						body := scaffoldImportBody(t, "Owner;Code;Name\n"+owner.String()+";RLS;Строка\n", map[string]string{
							"Owner": "ownerId", "Code": "code", "Name": "name",
						}, false, false)
						return f.call(restricted, "POST", catalogPath(_subModel)+"/import", body)
					}
					return f.call(restricted, "POST", catalogPath(_subModel), map[string]any{"ownerId": owner, "name": "Строка", "code": "RLS"})
				}
				pending := subordinateAsync(func() *httptest.ResponseRecorder { return response(root.ID) })
				scaffoldImportWait(t, f.db, pid, _subMake.Table)
				require.NoError(t, lock.Commit(t.Context()))
				denied, missing := subordinateWait(t, pending), response(id.New())
				require.Equal(t, missing.Code, denied.Code)
				require.JSONEq(t, missing.Body.String(), denied.Body.String())
				if useImport {
					out := optionResponse[dto.ImportCatalogResponse](t, denied, 200)
					require.False(t, out.Applied)
					require.Len(t, out.Errors, 1)
					require.Equal(t, "INVALID_OWNER", out.Errors[0].Code)
				} else {
					subordinateFailure(t, denied, 422, "INVALID_OWNER", "ownerId")
				}
			})
		}
	})
}

func (f *subordinateFixture) raceOwnerWrite(t *testing.T, rootDef entity.Definition, root id.ID, writerFirst bool, write func(context.Context) *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	var deadlock atomic.Bool
	barrier := newSubordinateBarrier()
	busy, once := make(chan struct{}), &sync.Once{}
	success := func(ctx context.Context, err error) { subordinateSuccess(ctx, err, barrier) }
	reportBusy := func(_ context.Context, err error) { subordinateBusy(err, busy, once) }
	share := subordinateSQL("FROM "+rootDef.Table, "FOR SHARE")
	update := subordinateSQL("FROM "+rootDef.Table, "NOWAIT")
	if writerFirst {
		writeCtx := subordinateRaceContext(t, f.ctx, share, success, &deadlock)
		markCtx := subordinateRaceContext(t, f.ctx, update, reportBusy, &deadlock)
		writeDone := subordinateAsync(func() *httptest.ResponseRecorder { return write(writeCtx) })
		subordinateWait(t, barrier.arrived)
		markDone := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, rootDef, root, true) })
		subordinateWait(t, busy)
		close(barrier.release)
		response := subordinateWait(t, writeDone)
		marked := subordinateWait(t, markDone)
		require.Equal(t, 200, marked.Code, marked.Body.String())
		require.False(t, deadlock.Load())
		return response
	}
	markCtx := subordinateRaceContext(t, f.ctx, update, success, &deadlock)
	markDone := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, rootDef, root, true) })
	subordinateWait(t, barrier.arrived)
	var blocker int
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), `
		SELECT pid FROM pg_stat_activity WHERE datname=current_database() AND state='idle in transaction'
		  AND query LIKE $1`, "%FROM "+rootDef.Table+"%NOWAIT%").Scan(&blocker))
	writeCtx := subordinateRaceContext(t, f.ctx, nil, nil, &deadlock)
	writeDone := subordinateAsync(func() *httptest.ResponseRecorder { return write(writeCtx) })
	scaffoldImportWait(t, f.db, blocker, rootDef.Table)
	close(barrier.release)
	marked := subordinateWait(t, markDone)
	require.Equal(t, 200, marked.Code, marked.Body.String())
	response := subordinateWait(t, writeDone)
	require.False(t, deadlock.Load())
	return response
}

func testSubordinateCascadeRaces(t *testing.T, f *subordinateFixture) {
	t.Helper()
	t.Run("clear_against_delete_marked_with_cross_reference", func(t *testing.T) {
		root := f.create(_subMake, "delete-race", "Марка", id.Nil())
		b := f.create(_subSibling, "B", "Вторая ветвь", root.ID)
		a := optionResponse[subordinateRecord](t, f.call(f.ctx, "POST", catalogPath(_subModel), map[string]any{
			"name": "Первая ветвь", "code": "A", "ownerId": root.ID, "siblingId": b.ID,
		}), 201)
		require.Equal(t, 200, f.mark(f.ctx, _subMake, root.ID, true).Code)
		var deadlock atomic.Bool
		firstA, firstB := newSubordinateBarrier(), newSubordinateBarrier()
		busy, once := make(chan struct{}), &sync.Once{}
		markCtx := subordinateRaceContext(t, f.ctx, subordinateSQL("NOWAIT"), func(_ context.Context, err error) {
			subordinateBusy(err, busy, once)
		}, &deadlock)
		trace := markCtx.Value(subordinateQueryTraceKey{}).(func(string) func(error))
		markCtx = context.WithValue(markCtx, subordinateQueryTraceKey{}, func(sql string) func(error) {
			return func(err error) {
				trace(sql)(err)
				if err == nil && subordinateSQL("FROM cat_sub_models", "NOWAIT")(sql) {
					firstA.stop(markCtx)
				}
			}
		})
		marked := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, _subMake, root.ID, false) })
		subordinateWait(t, firstA.arrived)
		delCtx := subordinateRaceContext(t, f.ctx, subordinateSQL(`FROM "cat_sub_siblings"`, "FOR UPDATE"), func(ctx context.Context, err error) {
			subordinateSuccess(ctx, err, firstB)
		}, &deadlock)
		type deleteResult struct {
			result domain.DeleteMarkedResult
			err    error
		}
		deleted := subordinateAsync(func() deleteResult {
			result, err := postgres.NewMarkedObjectsRepo(f.registry, nil).DeleteMarked(delCtx, []domain.MarkedObjectRef{
				{EntityName: _subModel.Name, EntityID: a.ID}, {EntityName: _subSibling.Name, EntityID: b.ID},
			})
			return deleteResult{result, err}
		})
		subordinateWait(t, firstB.arrived)
		close(firstA.release)
		subordinateWait(t, busy)
		close(firstB.release)
		result := subordinateWait(t, deleted)
		require.NoError(t, result.err)
		require.Equal(t, 2, result.result.Deleted, result.result)
		response := subordinateWait(t, marked)
		require.Equal(t, 200, response.Code, response.Body.String())
		require.False(t, deadlock.Load())
		require.False(t, f.state(_subMake, root.ID).Marked)
		require.Equal(t, root.Version+2, f.state(_subMake, root.ID).Version)
		var cleared int
		require.NoError(t, f.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM sys_event_log
			WHERE entity_id = ANY($1) AND event_type = 'catalog.clear_deletion_mark'`, []id.ID{a.ID, b.ID}).Scan(&cleared))
		require.Zero(t, cleared)
	})
	t.Run("import_hook_and_fresh_snapshot_after_retry", func(t *testing.T) {
		for _, lockDef := range []entity.Definition{_subModel, _subMake} {
			t.Run(lockDef.Key, func(t *testing.T) {
				root := f.create(_subMake, "import-race-"+lockDef.Key, "Марка", id.Nil())
				model := f.create(_subModel, "M", "Модель", root.ID)
				ancestors := []subordinateBranchItem{{_subMake, root}, {_subModel, model}}
				before := f.snapshot(ancestors)
				var hookCalls atomic.Int32
				f.trims.Hooks().On(domain.BeforeCreate, func(ctx context.Context, trim *subordinateTrim) error {
					if trim.OwnerID != model.ID || trim.Code != "ROW2" {
						return nil
					}
					hookCalls.Add(1)
					return catalog_repo.LockCatalogShared(ctx, lockDef)
				})
				var deadlock atomic.Bool
				first, busy, once := newSubordinateBarrier(), make(chan struct{}), &sync.Once{}
				fileCtx := subordinateRaceContext(t, f.ctx, subordinateSQL("INSERT INTO cat_sub_trims"), func(ctx context.Context, err error) {
					subordinateSuccess(ctx, err, first)
				}, &deadlock)
				body := scaffoldImportBody(t, "Owner;Code;Name\n"+model.ID.String()+";ROW1;Первая\n"+model.ID.String()+";ROW2;Вторая\n",
					map[string]string{"Owner": "ownerId", "Code": "code", "Name": "name"}, false, false)
				file := subordinateAsync(func() *httptest.ResponseRecorder {
					return f.call(fileCtx, "POST", catalogPath(_subTrim)+"/import", body)
				})
				subordinateWait(t, first.arrived)
				markCtx := subordinateRaceContext(t, f.ctx, subordinateSQL("FROM cat_sub_models", "NOWAIT"), func(_ context.Context, err error) {
					subordinateBusy(err, busy, once)
				}, &deadlock)
				// Before the first row of the first attempt, the cascade already
				// holds the hierarchy lock of the make catalog and no rows.
				var firstRow sync.Once
				var hierarchyFirst atomic.Bool
				trace := markCtx.Value(subordinateQueryTraceKey{}).(func(string) func(error))
				markCtx = context.WithValue(markCtx, subordinateQueryTraceKey{}, func(sql string) func(error) {
					if strings.Contains(sql, "NOWAIT") {
						firstRow.Do(func() {
							var holder, rows int
							err := f.db.Pool.QueryRow(t.Context(), `
								SELECT l.pid, (SELECT count(*) FROM pg_locks r WHERE r.pid = l.pid AND r.locktype = 'relation'
								  AND r.mode IN ('RowShareLock', 'RowExclusiveLock') AND r.relation = $3::regclass)
								FROM pg_locks l WHERE l.locktype = 'advisory' AND l.mode = 'ExclusiveLock' AND l.granted
								  AND l.classid = $1 AND l.objid = $2::regclass AND l.objsubid = 2`,
								_subCatalogLockClass, _subMake.Table, _subMake.Table).Scan(&holder, &rows)
							hierarchyFirst.Store(err == nil && holder != 0 && rows == 0)
						})
					}
					return trace(sql)
				})
				marked := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, _subMake, root.ID, true) })
				subordinateWait(t, busy)
				close(first.release)
				out := optionResponse[dto.ImportCatalogResponse](t, subordinateWait(t, file), 200)
				require.True(t, out.Applied, out)
				require.Equal(t, 2, out.Created)
				require.EqualValues(t, 1, hookCalls.Load())
				require.Equal(t, 200, subordinateWait(t, marked).Code)
				require.False(t, deadlock.Load())
				require.True(t, hierarchyFirst.Load(), "hierarchy lock before the first row")
				rows, err := f.db.Pool.Query(t.Context(), "SELECT id, deletion_mark, version FROM cat_sub_trims WHERE owner_id=$1 ORDER BY code", model.ID)
				require.NoError(t, err)
				type trimState struct {
					ID      id.ID
					Marked  bool
					Version int
				}
				trims, err := pgx.CollectRows(rows, pgx.RowToStructByPos[trimState])
				require.NoError(t, err)
				require.Len(t, trims, 2)
				for _, trim := range trims {
					require.True(t, trim.Marked)
					require.Equal(t, 2, trim.Version)
					marks := f.snapshot([]subordinateBranchItem{{_subTrim, subordinateRecord{ID: trim.ID}}})
					require.Equal(t, []string{"catalog.set_deletion_mark:2"}, marks[0].Marks)
				}
				f.assertBranchTransition(ancestors, before, true)
			})
		}
	})
	t.Run("repeatable_read_rejected_before_locks", func(t *testing.T) {
		branch := f.branch("repeatable-read")
		var sawLock, deadlock atomic.Bool
		ctx := subordinateRaceContext(t, f.ctx, func(sql string) bool {
			return strings.Contains(sql, "FOR UPDATE") || strings.Contains(sql, "pg_advisory_xact_lock")
		}, func(context.Context, error) { sawLock.Store(true) }, &deadlock)
		opts := postgres.DefaultTxOptions()
		opts.IsolationLevel = pgx.RepeatableRead
		err := f.db.Tx.RunInTransactionWithOptions(ctx, opts, func(ctx context.Context) error {
			return f.makes.SetDeletionMark(ctx, branch[0].record.ID, true)
		})
		require.ErrorContains(t, err, "requires read committed")
		require.False(t, sawLock.Load())
		require.False(t, f.state(_subMake, branch[0].record.ID).Marked)
	})
	t.Run("nowait_retry_budget", func(t *testing.T) {
		branch := f.branch("lock-budget")
		locker, err := f.db.Pool.Begin(t.Context())
		require.NoError(t, err)
		defer func() { _ = locker.Rollback(t.Context()) }()
		_, err = locker.Exec(t.Context(), "SELECT id FROM cat_sub_trims WHERE id=$1 FOR UPDATE", branch[2].record.ID)
		require.NoError(t, err)
		before := f.snapshot(branch)
		started := time.Now()
		response := subordinateFailure(t, f.mark(f.ctx, _subMake, branch[0].record.ID, true), 409, apperror.CodeConcurrentModification, "")
		require.Empty(t, response["details"])
		require.InDelta(t, 10.0, time.Since(started).Seconds(), 1.5)
		require.Equal(t, before, f.snapshot(branch))
	})
	t.Run("restore_with_uncommitted_code_outside_branch", func(t *testing.T) {
		for _, outcome := range []string{"commit", "rollback", "request_branch_row"} {
			t.Run(outcome, func(t *testing.T) {
				testSubordinateCodeWait(t, f, outcome)
			})
		}
	})
	t.Run("repository_advisory_lock_and_business_check", func(t *testing.T) {
		testSubordinateRepositoryWait(t, f)
	})
	t.Run("restore_prior_lock_timeout", func(t *testing.T) {
		for _, tt := range []struct {
			previous, deadlock string
			limit              time.Duration
		}{
			{"0", "1s", 200 * time.Millisecond},
			{"80ms", "1s", 80 * time.Millisecond},
			{"0", "70ms", 34 * time.Millisecond},
			{"0", "3ms", time.Millisecond},
		} {
			t.Run(tt.previous+"_"+tt.deadlock, func(t *testing.T) {
				root := f.create(_subMake, "timeout-"+tt.previous+"-"+tt.deadlock, "Марка", id.Nil())
				var inside string
				f.makes.Hooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, item *subordinateMake) error {
					if item.ID != root.ID {
						return nil
					}
					return f.db.Tx.GetQuerier(ctx).QueryRow(ctx, "SHOW lock_timeout").Scan(&inside)
				})
				err := f.db.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
					q := f.db.Tx.GetQuerier(ctx)
					if err := postgres.SetLocalLockTimeout(ctx, q, tt.previous); err != nil {
						return err
					}
					if _, err := q.Exec(ctx, "SELECT set_config('deadlock_timeout', $1, true)", tt.deadlock); err != nil {
						return err
					}
					if err := f.makes.SetDeletionMark(ctx, root.ID, true); err != nil {
						return err
					}
					var after string
					if err := q.QueryRow(ctx, "SHOW lock_timeout").Scan(&after); err != nil {
						return err
					}
					require.Equal(t, tt.previous, after)
					return nil
				})
				require.NoError(t, err)
				slice, err := time.ParseDuration(inside)
				require.NoError(t, err)
				require.Positive(t, slice)
				require.LessOrEqual(t, slice, tt.limit)
				deadlock, err := time.ParseDuration(tt.deadlock)
				require.NoError(t, err)
				require.Less(t, 2*slice, deadlock)
			})
		}
		t.Run("deadlock_timeout_too_small", func(t *testing.T) {
			root := f.create(_subMake, "timeout-2ms", "Марка", id.Nil())
			err := f.db.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
				if _, err := f.db.Tx.GetQuerier(ctx).Exec(ctx, "SELECT set_config('deadlock_timeout', '2ms', true)"); err != nil {
					return err
				}
				return f.makes.SetDeletionMark(ctx, root.ID, true)
			})
			appErr, ok := apperror.AsAppError(err)
			require.True(t, ok, "%v", err)
			require.Equal(t, apperror.CodeInternal, appErr.Code)
			require.False(t, f.state(_subMake, root.ID).Marked)
		})
	})
	t.Run("budget_bounds_successful_attempt", func(t *testing.T) {
		branch := f.branch("slow-attempt")
		model := branch[1].record
		f.models.Hooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, item *subordinateModel) error {
			if item.ID != model.ID {
				return nil
			}
			// Short statements, each well within the lock slice, add up past the budget.
			started := time.Now()
			for time.Since(started) < 10200*time.Millisecond {
				if _, err := f.db.Tx.GetQuerier(ctx).Exec(ctx, "SELECT pg_sleep(0.15)"); err != nil {
					return err
				}
			}
			return nil
		})
		before := f.snapshot(branch)
		started := time.Now()
		response := subordinateFailure(t, f.mark(f.ctx, _subMake, branch[0].record.ID, true), 409, apperror.CodeConcurrentModification, "")
		require.Empty(t, response["details"])
		require.InDelta(t, 10.2, time.Since(started).Seconds(), 1.5)
		require.Equal(t, before, f.snapshot(branch))
	})
}

func testSubordinateCodeWait(t *testing.T, f *subordinateFixture, outcome string) {
	t.Helper()
	root := f.create(_subMake, "outside-code-"+outcome, "Марка", id.Nil())
	model := f.create(_subModel, "X", "Исходная модель", root.ID)
	trim := f.create(_subTrim, "T", "Комплектация", model.ID)
	require.Equal(t, 200, f.mark(f.ctx, _subModel, model.ID, true).Code)
	branch := []subordinateBranchItem{{_subModel, model}, {_subTrim, trim}}
	before := f.snapshot(branch)

	writer, err := f.db.Pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = writer.Rollback(t.Context()) }()
	sibling := id.New()
	_, err = writer.Exec(t.Context(), "INSERT INTO cat_sub_models (id, owner_id, code, name, _txid) VALUES ($1, $2, $3, $4, txid_current())",
		sibling, root.ID, model.Code, "Повторная выдача")
	require.NoError(t, err)

	var deadlock, indexTimedOut atomic.Bool
	acquired, rolledBack := newSubordinateBarrier(), newSubordinateBarrier()
	markCtx, cancel := context.WithTimeout(f.ctx, 15*time.Second)
	t.Cleanup(cancel)
	markCtx = context.WithValue(markCtx, subordinateQueryTraceKey{}, func(sql string) func(error) {
		return func(err error) {
			switch {
			case postgres.SQLState(err) == "40P01":
				deadlock.Store(true)
			case strings.HasPrefix(sql, "UPDATE "+_subModel.Table) && postgres.SQLState(err) == "55P03":
				indexTimedOut.Store(true)
			case err == nil && subordinateSQL("FROM cat_sub_trims", "NOWAIT")(sql):
				acquired.stop(markCtx)
			case err == nil && strings.HasPrefix(sql, "ROLLBACK TO SAVEPOINT") && indexTimedOut.Load():
				rolledBack.stop(markCtx)
			}
		}
	})
	marked := subordinateAsync(func() *httptest.ResponseRecorder {
		return f.mark(markCtx, _subModel, model.ID, false)
	})
	subordinateWait(t, acquired.arrived)
	var shared <-chan error
	if outcome == "request_branch_row" {
		var blocker int
		require.NoError(t, f.db.Pool.QueryRow(t.Context(), `
			SELECT pid FROM pg_stat_activity WHERE datname=current_database() AND state='idle in transaction'
			  AND query LIKE '%FROM cat_sub_trims%NOWAIT%'`).Scan(&blocker))
		shared = subordinateAsync(func() error {
			var got id.ID
			return writer.QueryRow(markCtx, "SELECT id FROM cat_sub_models WHERE id = $1 FOR SHARE", model.ID).Scan(&got)
		})
		scaffoldImportWait(t, f.db, blocker, _subModel.Table)
	}

	close(acquired.release)
	subordinateWait(t, rolledBack.arrived)
	if shared != nil {
		require.NoError(t, subordinateWait(t, shared))
	}
	if outcome == "rollback" {
		require.NoError(t, writer.Rollback(t.Context()))
	} else {
		require.NoError(t, writer.Commit(t.Context()))
	}
	close(rolledBack.release)

	response := subordinateWait(t, marked)
	require.True(t, indexTimedOut.Load())
	require.False(t, deadlock.Load())
	if outcome == "rollback" {
		require.Equal(t, 200, response.Code, response.Body.String())
		f.assertBranchTransition(branch, before, false)
		_, err := f.models.GetByID(f.ctx, sibling)
		require.True(t, apperror.IsNotFound(err), "%v", err)
	} else {
		subordinateFailure(t, response, 409, apperror.CodeConflict, "code")
		require.Equal(t, before, f.snapshot(branch))
		require.Equal(t, 1, f.state(_subModel, sibling).Version)
	}
}

// _subCatalogLockClass is the advisory lock class of catalog and hierarchy locks.
const _subCatalogLockClass = 1296587090

// subordinateCatalogLockHolder returns the PID that holds the exclusive catalog lock of table.
func subordinateCatalogLockHolder(t *testing.T, f *subordinateFixture, table string) int {
	t.Helper()
	var pid int
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), `
		SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND mode = 'ExclusiveLock' AND granted
		  AND classid = $1 AND objid = $2::regclass AND objsubid = 2`, _subCatalogLockClass, table).Scan(&pid))
	return pid
}

// subordinateRowLocks counts the tables in which pid has locked or changed rows.
func subordinateRowLocks(t *testing.T, f *subordinateFixture, pid int, tables ...string) int {
	t.Helper()
	var count int
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), `
		SELECT count(*) FROM pg_locks WHERE pid = $1 AND locktype = 'relation'
		  AND mode IN ('RowShareLock', 'RowExclusiveLock') AND relation = ANY($2::regclass[])`, pid, tables).Scan(&count))
	return count
}

func testSubordinateRepositoryWait(t *testing.T, f *subordinateFixture) {
	t.Helper()
	root := f.create(_subMake, "repository-race", "Марка", id.Nil())
	forbidden := f.create(_subModel, "IN-USE", "Запрещено", root.ID)
	protected := []subordinateBranchItem{{_subModel, forbidden}}
	before := f.snapshot(protected)
	subordinateFailure(t, f.mark(f.ctx, _subModel, forbidden.ID, true), 422, "MODEL_IN_USE", "")
	require.Equal(t, before, f.snapshot(protected))

	t.Run("cascade_takes_repository_lock_before_rows", func(t *testing.T) {
		model := f.create(_subModel, "PRELOCK", "До каскада", root.ID)
		trim := f.create(_subTrim, "T", "Комплектация", model.ID)
		branch := []subordinateBranchItem{{_subModel, model}, {_subTrim, trim}}
		before := f.snapshot(branch)
		var deadlock atomic.Bool
		prelocked := newSubordinateBarrier()
		markCtx := subordinateRaceContext(t, f.ctx, subordinateSQL("pg_advisory_xact_lock("), func(ctx context.Context, err error) {
			subordinateSuccess(ctx, err, prelocked)
		}, &deadlock)
		cascade := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, _subModel, model.ID, true) })
		subordinateWait(t, prelocked.arrived)
		pid := subordinateCatalogLockHolder(t, f, _subSibling.Table)
		require.Zero(t, subordinateRowLocks(t, f, pid, _subModel.Table, _subTrim.Table))

		updated := model
		updated.Name = "После каскада"
		writerCtx := subordinateRaceContext(t, f.ctx, func(string) bool { return false }, nil, &deadlock)
		writer := subordinateAsync(func() *httptest.ResponseRecorder { return f.update(writerCtx, _subModel, updated, root.ID) })
		_, _, waitsForCatalogLock := scaffoldImportWait(t, f.db, pid, _subSibling.Table)
		require.True(t, waitsForCatalogLock)
		close(prelocked.release)

		require.Equal(t, 200, subordinateWait(t, cascade).Code)
		subordinateFailure(t, subordinateWait(t, writer), 409, apperror.CodeConcurrentModification, "")
		require.False(t, deadlock.Load())
		f.assertBranchTransition(branch, before, true)
	})
	t.Run("writer_holding_repository_lock_first", func(t *testing.T) {
		model := f.create(_subModel, "RACE", "До записи", root.ID)
		trim := f.create(_subTrim, "T", "Комплектация", model.ID)
		branch := []subordinateBranchItem{{_subModel, model}, {_subTrim, trim}}
		before := f.snapshot(branch)
		var deadlock atomic.Bool
		held := newSubordinateBarrier()
		writerCtx := subordinateRaceContext(t, f.ctx, subordinateSQL("pg_advisory_xact_lock("),
			func(ctx context.Context, err error) { subordinateSuccess(ctx, err, held) }, &deadlock)
		updated := model
		updated.Name = "После записи"
		writer := subordinateAsync(func() *httptest.ResponseRecorder { return f.update(writerCtx, _subModel, updated, root.ID) })
		subordinateWait(t, held.arrived)

		busy, once := make(chan struct{}), &sync.Once{}
		markCtx := subordinateRaceContext(t, f.ctx, subordinateSQL("pg_advisory_xact_lock("),
			func(_ context.Context, err error) { subordinateBusy(err, busy, once) }, &deadlock)
		cascade := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, _subModel, model.ID, true) })
		subordinateWait(t, busy)
		close(held.release)

		before[0].Record = optionResponse[subordinateRecord](t, subordinateWait(t, writer), 200)
		require.Equal(t, model.Version+1, before[0].Record.Version)
		require.Equal(t, updated.Name, before[0].Record.Name)
		require.Equal(t, 200, subordinateWait(t, cascade).Code)
		require.False(t, deadlock.Load())
		f.assertBranchTransition(branch, before, true)
	})
	t.Run("hook_lock_retries_and_drops_commit_callbacks", func(t *testing.T) {
		model := f.create(_subModel, "HOOK-LOCK", "Модель", root.ID)
		trim := f.create(_subTrim, "T", "Комплектация", model.ID)
		branch := []subordinateBranchItem{{_subModel, model}, {_subTrim, trim}}
		before := f.snapshot(branch)
		var hookCalls, callbacks atomic.Int32
		var slice atomic.Int64
		f.trims.Hooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, item *subordinateTrim) error {
			if item.ID != trim.ID {
				return nil
			}
			hookCalls.Add(1)
			var setting string
			if err := f.db.Tx.GetQuerier(ctx).QueryRow(ctx, "SHOW lock_timeout").Scan(&setting); err != nil {
				return err
			}
			value, err := time.ParseDuration(setting)
			if err != nil {
				return err
			}
			slice.Store(int64(value))
			if err := coretx.OnCommit(ctx, func(context.Context) { callbacks.Add(1) }); err != nil {
				return err
			}
			return catalog_repo.LockCatalogWithTimeout(ctx, _subBadge, 5*time.Second)
		})

		holder, err := f.db.Pool.Begin(t.Context())
		require.NoError(t, err)
		defer func() { _ = holder.Rollback(t.Context()) }()
		_, err = holder.Exec(t.Context(), "SELECT pg_advisory_xact_lock($1, $2::regclass::oid::int)", _subCatalogLockClass, _subBadge.Table)
		require.NoError(t, err)

		var deadlock atomic.Bool
		busy, once := make(chan struct{}), &sync.Once{}
		markCtx := subordinateRaceContext(t, f.ctx, subordinateSQL("pg_advisory_xact_lock("),
			func(_ context.Context, err error) { subordinateBusy(err, busy, once) }, &deadlock)
		cascade := subordinateAsync(func() *httptest.ResponseRecorder { return f.mark(markCtx, _subModel, model.ID, true) })
		subordinateWait(t, busy)
		require.EqualValues(t, 0, callbacks.Load())
		require.NoError(t, holder.Rollback(t.Context()))

		require.Equal(t, 200, subordinateWait(t, cascade).Code)
		require.False(t, deadlock.Load())
		require.GreaterOrEqual(t, hookCalls.Load(), int32(2))
		require.EqualValues(t, 1, callbacks.Load())
		require.Positive(t, slice.Load())
		require.LessOrEqual(t, time.Duration(slice.Load()), 200*time.Millisecond)
		f.assertBranchTransition(branch, before, true)
	})
}
