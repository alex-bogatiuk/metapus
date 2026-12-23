//go:build integration

package main

import (
	"context"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/operation_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
)

func TestRegisterImportIdempotentStart(t *testing.T) {
	f := newRegisterImportFixture(t)
	file := f.upload("offers.csv", offerCSV("SUP;one;10;CUR;2;да\n"))
	start := func(ctx context.Context, options loadOptions, want int) *httptest.ResponseRecorder {
		return f.submit(ctx, "start", "sub_offer", file, options, want)
	}
	uid := f.jobID(start(f.ctx, offerMapping(), 202))
	require.Equal(t, uid, f.jobID(start(f.ctx, offerMapping(), 202)))
	changed := offerMapping()
	delete(changed.Mapping, "Признак")
	start(f.ctx, changed, 409)
	start(f.other, offerMapping(), 404)
	f.run(uid, operation.Completed)
	require.Equal(t, uid, f.jobID(start(f.ctx, offerMapping(), 202)))
	worked, err := f.worker.RunOne(f.ctx)
	require.NoError(t, err)
	require.False(t, worked)
}

func TestOperationResume(t *testing.T) {
	f := newRegisterImportFixture(t)
	f.exec("CREATE TABLE operation_effect (position int PRIMARY KEY)")
	write := func(ctx context.Context, n int64) error {
		_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "INSERT INTO operation_effect VALUES ($1)", n)
		return err
	}
	def := operation.Definition[int, int]{
		Kind: "resume", Mode: operation.Batched,
		Authorize: func(context.Context, operation.Action, string) error { return nil },
		Execute: func(ctx context.Context, run operation.Run[int]) (int, error) {
			require.Equal(t, f.author.String(), appctx.GetUser(ctx).UserID)
			for n := run.Checkpoint + 1; n <= int64(run.Options); n++ {
				if err := run.CommitBatch(ctx, n, func(tx context.Context) error { return write(tx, n) }); err != nil {
					return 0, err
				}
				if n == 1 {
					return 0, operation.ErrInterrupted
				}
			}
			return run.Options, nil
		},
	}
	q := operation_repo.NewQueue(def)
	req := operation.Request[int]{Key: "sub_offer", Options: 2}
	uid, err := q.Enqueue(f.ctx, "first", req)
	require.NoError(t, err)
	replay, err := q.Enqueue(f.ctx, "first", req)
	require.NoError(t, err)
	require.Equal(t, uid, replay)
	req.Options++
	_, err = q.Enqueue(f.ctx, "first", req)
	require.Equal(t, 409, apperror.GetHTTPStatus(err))
	_, err = q.Get(f.other, uid)
	require.Error(t, err)
	require.Error(t, q.Cancel(f.other, uid))
	worked, err := f.worker.RunOne(f.ctx)
	require.NoError(t, err)
	require.False(t, worked)
	worked, err = q.RunOne(f.admin)
	require.NoError(t, err)
	require.True(t, worked)
	state, err := q.Get(f.ctx, uid)
	require.NoError(t, err)
	require.Equal(t, operation.Queued, state.Status)
	require.EqualValues(t, 1, state.Checkpoint)
	f.exec("UPDATE sys_operations SET retry_at=clock_timestamp() WHERE id=$1", uid)
	worked, err = q.RunOne(f.admin)
	require.NoError(t, err)
	require.True(t, worked)
	state, err = q.Get(f.ctx, uid)
	require.NoError(t, err)
	require.Equal(t, operation.Completed, state.Status)
	require.Equal(t, 2, state.Result)
	require.EqualValues(t, 2, state.Checkpoint)
	require.EqualValues(t, 2, f.scalar("SELECT count(*) FROM operation_effect"))
}

func TestOperationFile(t *testing.T) {
	f := newRegisterImportFixture(t)
	files := tempfile.New(tempfile_repo.Store{})
	data := []byte("example")
	hash := importHash(data)
	f.exec("CREATE TABLE operation_effect (payload text)")
	q := operation_repo.NewQueue(operation.Definition[string, string]{
		Kind: "file", Mode: operation.Atomic,
		Authorize: func(context.Context, operation.Action, string) error { return nil },
		Execute: func(ctx context.Context, run operation.Run[string]) (string, error) {
			raw, err := io.ReadAll(run.File)
			if err != nil {
				return "", err
			}
			_, err = postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "INSERT INTO operation_effect VALUES ($1)", string(raw))
			return string(raw), err
		},
	})
	for _, sum := range []string{importHash([]byte("other")), hash} {
		file, err := files.Create(f.ctx, "upload", int64(len(data)), sum)
		require.NoError(t, err)
		require.Error(t, files.Put(f.other, file.FileID, 0, data, hash))
		require.Error(t, files.Put(f.ctx, file.FileID, 0, data, importHash(nil)))
		require.NoError(t, files.Put(f.ctx, file.FileID, 0, data, hash))
		read := func(_ context.Context, _ tempfile.File, r io.Reader) error {
			b, err := io.ReadAll(r)
			require.Equal(t, data, b)
			return err
		}
		require.Error(t, files.Read(f.other, file.FileID, read))
		err = files.Read(f.ctx, file.FileID, read)
		require.Equal(t, sum == hash, err == nil)
		req := operation.Request[string]{Key: "one", FileID: file.FileID}
		_, err = q.Enqueue(f.other, sum, req)
		require.Error(t, err)
		uid, err := q.Enqueue(f.ctx, sum, req)
		require.NoError(t, err)
		require.Error(t, files.Put(f.ctx, file.FileID, 0, data, hash))
		worked, err := q.RunOne(f.ctx)
		require.NoError(t, err)
		require.True(t, worked)
		state, err := q.Get(f.ctx, uid)
		require.NoError(t, err)
		if sum != hash {
			require.Equal(t, operation.Failed, state.Status)
			require.Equal(t, "FILE_HASH_MISMATCH", state.ErrorCode)
			require.Zero(t, f.scalar("SELECT count(*) FROM operation_effect"))
		} else {
			require.Equal(t, operation.Completed, state.Status)
			require.Equal(t, string(data), state.Result)
			require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM operation_effect"))
		}
		require.Zero(t, f.scalar("SELECT count(*) FROM sys_temporary_files WHERE id=$1", file.FileID))
	}
	file, err := files.Create(f.ctx, "stale", int64(len(data)), hash)
	require.NoError(t, err)
	f.exec("UPDATE sys_temporary_files SET last_activity_at=clock_timestamp()-interval '25 hours' WHERE id=$1", file.FileID)
	require.NoError(t, f.jobs.Cleanup(f.ctx))
	require.Error(t, files.Put(f.ctx, file.FileID, 0, data, hash))
}

func TestOperationBatchCancellation(t *testing.T) {
	f := newRegisterImportFixture(t)
	f.exec("CREATE TABLE operation_effect (position int PRIMARY KEY)")
	var q *operation.Queue[int, int]
	q = operation_repo.NewQueue(operation.Definition[int, int]{
		Kind: "cancel", Mode: operation.Batched,
		Authorize: func(context.Context, operation.Action, string) error { return nil },
		Execute: func(ctx context.Context, run operation.Run[int]) (int, error) {
			for n := int64(1); n <= 2; n++ {
				err := run.CommitBatch(ctx, n, func(tx context.Context) error {
					_, err := postgres.MustGetTxManager(tx).GetQuerier(tx).Exec(tx, "INSERT INTO operation_effect VALUES ($1)", n)
					if err == nil && n == 2 {
						// A separate request wins before the second checkpoint.
						return q.Cancel(f.ctx, run.ID)
					}
					return err
				})
				if err != nil {
					return 0, err
				}
			}
			return 2, nil
		},
	})
	uid, err := q.Enqueue(f.ctx, "cancel", operation.Request[int]{Key: "batch"})
	require.NoError(t, err)
	worked, err := q.RunOne(f.ctx)
	require.NoError(t, err)
	require.True(t, worked)
	state, err := q.Get(f.ctx, uid)
	require.NoError(t, err)
	require.Equal(t, operation.Cancelled, state.Status)
	require.EqualValues(t, 1, state.Checkpoint)
	require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM operation_effect"))
}

func TestOperationDiagnostics(t *testing.T) {
	f := newRegisterImportFixture(t)
	q := operation_repo.NewQueue(operation.Definition[int, int]{
		Kind: "diagnostics", Mode: operation.External,
		Authorize: func(context.Context, operation.Action, string) error { return nil },
		Execute: func(ctx context.Context, run operation.Run[int]) (int, error) {
			require.Nil(t, postgres.MustGetTxManager(ctx).GetTx(ctx))
			return 0, &operation.RowErrors{Rows: []operation.RowError{{Line: 2, Code: "BAD_INPUT", Message: "Проверьте значение"}}}
		},
	})
	uid, err := q.Enqueue(f.ctx, "diagnostics", operation.Request[int]{Key: "sample"})
	require.NoError(t, err)
	worked, err := q.RunOne(f.admin)
	require.NoError(t, err)
	require.True(t, worked)
	state, err := q.Get(f.ctx, uid)
	require.NoError(t, err)
	require.Equal(t, operation.Failed, state.Status)
	require.EqualValues(t, 1, state.Progress.ErrorCount)
	_, err = q.Errors(f.other, uid, 0, 10)
	require.Error(t, err)
	rows, err := q.Errors(f.ctx, uid, 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "BAD_INPUT", rows[0].Code)
}

func TestOperationAtomicTerminal(t *testing.T) {
	f := newRegisterImportFixture(t)
	f.exec("CREATE TABLE operation_effect (position int PRIMARY KEY)")
	write := func(ctx context.Context, n int) error {
		_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "INSERT INTO operation_effect VALUES ($1)", n)
		return err
	}
	allowed := true
	q := operation_repo.NewQueue(operation.Definition[int, int]{
		Kind: "atomic", Mode: operation.Atomic,
		Authorize: func(ctx context.Context, action operation.Action, key string) error {
			if action == operation.Start && !allowed {
				return apperror.NewForbidden("Нет доступа к операции")
			}
			return nil
		},
		Execute: func(ctx context.Context, run operation.Run[int]) (int, error) {
			require.NotNil(t, postgres.MustGetTxManager(ctx).GetTx(ctx))
			return 1, write(ctx, 1)
		},
		Terminal: func(tx context.Context, state operation.State[int]) error {
			if state.Status == operation.Completed {
				// A failed transactional notification must also undo the business write.
				return write(tx, 1)
			}
			return nil
		},
	})
	for _, key := range []string{"terminal", "revoked"} {
		uid, err := q.Enqueue(f.ctx, key, operation.Request[int]{Key: "atomic"})
		require.NoError(t, err)
		allowed = key != "revoked"
		worked, err := q.RunOne(f.admin)
		require.NoError(t, err)
		require.True(t, worked)
		state, err := q.Get(f.ctx, uid)
		require.NoError(t, err)
		require.Equal(t, operation.Failed, state.Status)
		if allowed {
			require.Equal(t, apperror.CodeInternal, state.ErrorCode)
		} else {
			require.Equal(t, "Нет доступа к операции", state.ErrorMessage)
		}
		require.Zero(t, f.scalar("SELECT count(*) FROM operation_effect"))
	}
}

// A resumed batched job keeps what its committed batches counted and reported,
// and nothing of the batch that rolled back.
func TestOperationBatchJournal(t *testing.T) {
	f := newRegisterImportFixture(t)
	interrupted := false
	issue := func(run operation.Run[int], line int) {
		run.Report(operation.RowError{Line: line, Code: "CONFLICT", Message: "Запись изменил другой пользователь"})
	}
	q := operation_repo.NewQueue(operation.Definition[int, int]{
		Kind: "journal", Mode: operation.Batched,
		Authorize: func(context.Context, operation.Action, string) error { return nil },
		Execute: func(ctx context.Context, run operation.Run[int]) (int, error) {
			for n := run.Checkpoint + 1; n <= 3; n++ {
				err := run.CommitBatch(ctx, n, func(context.Context) error {
					run.Advance(func(p *operation.Progress) { p.Rows += 2; p.Applied++ })
					issue(run, int(n))
					if n == 3 && !interrupted {
						interrupted = true
						return operation.ErrInterrupted
					}
					return nil
				})
				if err != nil {
					return 0, err
				}
			}
			issue(run, 4)
			return 0, nil
		},
	})
	uid, err := q.Enqueue(f.ctx, "journal", operation.Request[int]{Key: "batch"})
	require.NoError(t, err)
	check := func(status operation.Status, applied, failed int64, lines ...int) {
		t.Helper()
		worked, err := q.RunOne(f.ctx)
		require.NoError(t, err)
		require.True(t, worked)
		state, err := q.Get(f.ctx, uid)
		require.NoError(t, err)
		require.Equal(t, status, state.Status)
		require.Equal(t, applied, state.Progress.Applied)
		require.Equal(t, applied*2, state.Progress.Rows)
		require.Equal(t, failed, state.Progress.ErrorCount)
		rows, err := q.Errors(f.ctx, uid, 0, 10)
		require.NoError(t, err)
		require.Len(t, rows, len(lines))
		for i, row := range rows {
			require.Equal(t, i+1, row.Seq)
			require.Equal(t, lines[i], row.Line)
		}
	}
	check(operation.Queued, 2, 2, 1, 2)
	f.exec("UPDATE sys_operations SET retry_at=NULL WHERE id=$1", uid)
	check(operation.Completed, 3, 4, 1, 2, 3, 4)
}

func TestOperationJournalLimit(t *testing.T) {
	f := newRegisterImportFixture(t)
	rows := make([]operation.RowError, 600)
	q := operation_repo.NewQueue(operation.Definition[int, int]{
		Kind: "limit", Mode: operation.Batched,
		Authorize: func(context.Context, operation.Action, string) error { return nil },
		Execute: func(ctx context.Context, run operation.Run[int]) (int, error) {
			if err := run.CommitBatch(ctx, 1, func(context.Context) error { run.Report(rows...); return nil }); err != nil {
				return 0, err
			}
			run.Report(rows...)
			return 0, &operation.RowErrors{Rows: rows}
		},
	})
	uid, err := q.Enqueue(f.ctx, "limit", operation.Request[int]{Key: "batch"})
	require.NoError(t, err)
	_, err = q.RunOne(f.ctx)
	require.NoError(t, err)
	state, err := q.Get(f.ctx, uid)
	require.NoError(t, err)
	require.Equal(t, operation.Failed, state.Status)
	require.EqualValues(t, 1800, state.Progress.ErrorCount)
	require.EqualValues(t, 1000, f.scalar("SELECT count(*) FROM sys_operation_errors WHERE operation_id=$1", uid))
}

// A storage failure that may pass repeats the attempt in every mode. Other
// errors end the operation at once.
func TestOperationTransientFailure(t *testing.T) {
	f := newRegisterImportFixture(t)
	f.exec("CREATE TABLE operation_effect (attempt int PRIMARY KEY)")
	raise := func(state string) string { return "DO $$ BEGIN RAISE SQLSTATE '" + state + "'; END $$" }
	tests := []struct {
		name   string
		mode   operation.Mode
		sql    string
		times  int
		status operation.Status
		code   string
	}{
		{"deadlock", operation.Atomic, raise("40P01"), 1, operation.Completed, ""},
		{"deadlock_batch", operation.Batched, raise("40P01"), 2, operation.Completed, ""},
		{"deadlock_external", operation.External, raise("40001"), 1, operation.Completed, ""},
		{"lost_connection", operation.Atomic, "SELECT pg_terminate_backend(pg_backend_pid())", 1, operation.Completed, ""},
		{"exhausted", operation.Atomic, raise("40P01"), 3, operation.Failed, "OPERATION_INTERRUPTED"},
		{"slow_statement", operation.Atomic, raise("57014"), 1, operation.Failed, "INTERNAL_ERROR"},
		{"constraint", operation.Atomic, raise("23514"), 1, operation.Failed, "INTERNAL_ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f.exec("TRUNCATE operation_effect")
			attempts := 0
			write := func(ctx context.Context) error {
				attempts++
				db := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
				if _, err := db.Exec(ctx, "INSERT INTO operation_effect VALUES ($1)", attempts); err != nil {
					return err
				}
				if attempts > tt.times {
					return nil
				}
				if _, err := db.Exec(ctx, tt.sql); err != nil {
					return apperror.NewInternal(err)
				}
				return nil
			}
			q := operation_repo.NewQueue(operation.Definition[int, int]{
				Kind: tt.name, Mode: tt.mode,
				Authorize: func(context.Context, operation.Action, string) error { return nil },
				Execute: func(ctx context.Context, run operation.Run[int]) (int, error) {
					switch tt.mode {
					case operation.Batched:
						return 0, run.CommitBatch(ctx, 1, write)
					case operation.External:
						return 0, postgres.MustGetTxManager(ctx).RunInTransaction(ctx, write)
					}
					return 0, write(ctx)
				},
			})
			uid, err := q.Enqueue(f.ctx, tt.name, operation.Request[int]{Key: "one"})
			require.NoError(t, err)
			var state operation.State[int]
			for {
				worked, err := q.RunOne(f.ctx)
				require.NoError(t, err)
				require.True(t, worked)
				state, err = q.Get(f.ctx, uid)
				require.NoError(t, err)
				if state.Status != operation.Queued {
					break
				}
				worked, err = q.RunOne(f.ctx)
				require.NoError(t, err)
				require.False(t, worked, "a repeated attempt waits for its pause")
				f.exec("UPDATE sys_operations SET retry_at=NULL WHERE id=$1", uid)
			}
			require.Equal(t, tt.status, state.Status)
			require.Equal(t, tt.code, state.ErrorCode)
			if tt.status == operation.Completed {
				require.Equal(t, tt.times+1, attempts)
				require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM operation_effect"))
				return
			}
			require.Equal(t, tt.times, attempts)
			require.Zero(t, f.scalar("SELECT count(*) FROM operation_effect"))
		})
	}
}

// A panic in configuration code ends its own operation, not the worker.
func TestOperationPanic(t *testing.T) {
	f := newRegisterImportFixture(t)
	f.exec("CREATE TABLE operation_effect (position int PRIMARY KEY)")
	write := func(ctx context.Context, n int) {
		_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "INSERT INTO operation_effect VALUES ($1)", n)
		require.NoError(t, err)
	}
	for _, mode := range []operation.Mode{operation.Atomic, operation.Batched, operation.External} {
		t.Run(string(mode), func(t *testing.T) {
			f.exec("TRUNCATE operation_effect")
			ended := map[operation.Status]int{}
			q := operation_repo.NewQueue(operation.Definition[bool, int]{
				Kind: "panic_" + string(mode), Mode: mode,
				Authorize: func(context.Context, operation.Action, string) error { return nil },
				Terminal:  func(_ context.Context, state operation.State[int]) error { ended[state.Status]++; return nil },
				Execute: func(ctx context.Context, run operation.Run[bool]) (int, error) {
					work := func(ctx context.Context) error {
						write(ctx, 2)
						run.Advance(func(p *operation.Progress) { p.Applied++ })
						if run.Options {
							// Not repeated, although the same error returned would be.
							panic(operation.ErrInterrupted)
						}
						return nil
					}
					if mode == operation.Atomic {
						return 0, work(ctx)
					}
					if mode == operation.External {
						return 0, postgres.MustGetTxManager(ctx).RunInTransaction(ctx, work)
					}
					if err := run.CommitBatch(ctx, 1, func(ctx context.Context) error {
						if run.Options {
							write(ctx, 1)
							run.Advance(func(p *operation.Progress) { p.Applied++ })
						}
						return nil
					}); err != nil {
						return 0, err
					}
					return 0, run.CommitBatch(ctx, 2, work)
				},
			})
			run := func(fails bool) operation.State[int] {
				t.Helper()
				uid, err := q.Enqueue(f.ctx, id.New().String(), operation.Request[bool]{Key: "one", Options: fails})
				require.NoError(t, err)
				worked, err := q.RunOne(f.ctx)
				require.NoError(t, err)
				require.True(t, worked)
				state, err := q.Get(f.ctx, uid)
				require.NoError(t, err)
				return state
			}
			state := run(true)
			require.Equal(t, operation.Failed, state.Status)
			require.Equal(t, "INTERNAL_ERROR", state.ErrorCode)
			require.Equal(t, "Не удалось выполнить операцию", state.ErrorMessage)
			require.Zero(t, f.scalar("SELECT count(*) FROM operation_effect WHERE position=2"))
			if mode == operation.Batched {
				require.EqualValues(t, 1, state.Checkpoint)
				require.EqualValues(t, 1, state.Progress.Applied)
				require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM operation_effect"))
			}
			require.Equal(t, operation.Completed, run(false).Status)
			require.Equal(t, map[operation.Status]int{operation.Failed: 1, operation.Completed: 1}, ended)
		})
	}
	t.Run("terminal", func(t *testing.T) {
		q := operation_repo.NewQueue(operation.Definition[int, int]{
			Kind: "panic_terminal", Mode: operation.Atomic,
			Authorize: func(context.Context, operation.Action, string) error { return nil },
			Execute: func(context.Context, operation.Run[int]) (int, error) {
				return 0, apperror.NewValidation("Нет данных")
			},
			Terminal: func(context.Context, operation.State[int]) error { panic("broken terminal") },
		})
		uid, err := q.Enqueue(f.ctx, "one", operation.Request[int]{Key: "one"})
		require.NoError(t, err)
		_, err = q.RunOne(f.ctx)
		require.ErrorContains(t, err, "broken terminal")
		state, err := q.Get(f.ctx, uid)
		require.NoError(t, err)
		require.Equal(t, operation.Running, state.Status, "the lease decides when the final state is written again")
	})
}
