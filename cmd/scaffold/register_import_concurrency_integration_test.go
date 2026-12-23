//go:build integration

package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func TestRegisterImportConcurrency(t *testing.T) {
	t.Run("concurrent_starts", testRegisterImportConcurrentStarts)
	t.Run("live_lease_guard", testRegisterImportLiveLeaseGuard)
	t.Run("claim_before_commit", testRegisterImportClaimBeforeCommit)
	t.Run("ordinary_writes", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		first := f.queuedOffer(41)
		barrier := f.barrier(f.worker, beforeApply)
		done := runImportAsync(f.ctx, f.worker)
		receiveImport(t, barrier.at)
		set := make(chan error, 1)
		go func() { set <- f.offer.Set(f.ctx, f.offerRecord("one", 17)) }()
		require.NoError(t, receiveImport(t, set))
		require.EqualValues(t, 17, f.offerAt("one").Price)
		barrier.open()
		require.NoError(t, receiveImport(t, done))
		require.Equal(t, operation.Completed, f.job(first).Status)
		require.EqualValues(t, 41, f.offerAt("one").Price)

		require.NoError(t, f.offer.Set(f.ctx, f.offerRecord("obsolete", 9)))
		second := f.queue("sub_offer", "replace.csv", offerCSV("SUP;one;57;CUR;2;да\n"), replaceOptions())
		barrier = f.barrier(f.worker, afterFinish)
		done = runImportAsync(f.ctx, f.worker)
		receiveImport(t, barrier.at)
		deleted := make(chan error, 1)
		go func() { deleted <- f.offer.Delete(f.ctx, f.offerRecord("one", 0)) }()
		f.waitForLock("pg_advisory_xact_lock_shared")
		// Respect the caller's shorter lock timeout and return the same
		// conflict that applies at the default ten-second limit.
		for _, write := range []func(context.Context, importOffer) error{f.offer.Set, f.offer.Delete} {
			err := tenant.ContextTxManager{}.RunInTransaction(f.ctx, func(ctx context.Context) error {
				tx := postgres.MustGetTxManager(ctx).GetTx(ctx)
				if err := postgres.SetLocalLockTimeout(ctx, tx, "50ms"); err != nil {
					return err
				}
				return write(ctx, f.offerRecord("one", 18))
			})
			app, ok := apperror.AsAppError(err)
			require.True(t, ok)
			require.Equal(t, apperror.CodeImportInProgress, app.Code)
			require.Equal(t, 409, app.HTTPStatus)
		}

		go func() { set <- f.offer.Set(f.ctx, f.offerRecord("new", 27)) }()
		require.Eventually(t, func() bool {
			return f.scalar("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%pg_advisory_xact_lock_shared%'") == 2
		}, 5*time.Second, 10*time.Millisecond)
		barrier.open()
		require.NoError(t, receiveImport(t, done))
		require.NoError(t, receiveImport(t, set))
		require.NoError(t, receiveImport(t, deleted))
		require.Equal(t, operation.Completed, f.job(second).Status)
		require.EqualValues(t, 1, f.result(f.job(second)).Deleted)
		require.EqualValues(t, 1, f.offerCount())
		require.EqualValues(t, 27, f.offerAt("new").Price)
	})
	t.Run("queue_order", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		first := f.queuedOffer(11)
		secondWorker := f.newWorker()
		barrier := f.barrier(f.worker, afterBatch)
		firstDone := runImportAsync(f.ctx, f.worker)
		receiveImport(t, barrier.at)
		second := f.queuedOffer(19)
		options := offerMapping()
		options.DryRun = true
		check := f.queue("sub_offer", "check.csv", offerCSV("SUP;one;23;CUR;1;да\n"), options)
		worked, err := secondWorker.RunOne(f.ctx)
		require.NoError(t, err)
		require.True(t, worked)
		worked, err = secondWorker.RunOne(f.ctx)
		require.NoError(t, err)
		require.False(t, worked)
		require.Equal(t, operation.Queued, f.job(second).Status)
		require.Equal(t, operation.Completed, f.job(check).Status, "a check writes nothing and waits for no load")
		parallel := f.queue("sub_tick", "ticks.csv", []byte("Ключ;Число\nother;5\n"), loadOptions{
			Mode: registerimport.Upsert, Mapping: map[string]string{"Ключ": "name", "Число": "quantity"}, Period: "02.12.2026 10:11:12",
		})
		require.NoError(t, receiveImport(t, runImportAsync(f.ctx, secondWorker)))
		require.Equal(t, operation.Completed, f.job(parallel).Status)
		require.Equal(t, operation.Running, f.job(first).Status)
		barrier.open()
		require.NoError(t, receiveImport(t, firstDone))
		require.EqualValues(t, 11, f.offerAt("one").Price)
		require.NoError(t, receiveImport(t, runImportAsync(f.ctx, secondWorker)))
		require.Equal(t, operation.Completed, f.job(second).Status)
		require.EqualValues(t, 19, f.offerAt("one").Price)
	})
	t.Run("delete_referenced", testRegisterImportDeleteReferenced)
	t.Run("interrupted", testRegisterImportInterrupted)
}

func testRegisterImportDeleteReferenced(t *testing.T) {
	t.Run("marked_after_resolution", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		barrier := f.barrier(f.worker, beforeApply)
		done := runImportAsync(f.ctx, f.worker)
		receiveImport(t, barrier.at)
		f.exec("UPDATE cat_sub_suppliers SET deletion_mark=true WHERE id=$1", f.supplier)
		barrier.open()
		require.NoError(t, receiveImport(t, done))
		assertImportReferenceFailure(t, f, uid)
	})
	t.Run("deleted_while_locking", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		barrier := f.barrier(f.worker, beforeApply)
		done := runImportAsync(f.ctx, f.worker)
		receiveImport(t, barrier.at)
		deleted := make(chan domain.DeleteMarkedResult, 1)
		finishDelete := make(chan struct{})
		release := sync.OnceFunc(func() { close(finishDelete) })
		defer release()
		deletionErr := make(chan error, 1)
		go func() {
			deletionErr <- tenant.ContextTxManager{}.RunInTransaction(f.admin, func(ctx context.Context) error {
				tx := postgres.MustGetTxManager(ctx).GetTx(ctx)
				if _, err := tx.Exec(ctx, "UPDATE cat_sub_suppliers SET deletion_mark=true WHERE id=$1", f.supplier); err != nil {
					return err
				}
				result, err := f.deleter.DeleteMarked(ctx, []domain.MarkedObjectRef{{EntityName: _supplierDef.Name, EntityID: f.supplier}})
				if err != nil {
					return err
				}
				deleted <- result
				<-finishDelete
				return nil
			})
		}()
		require.EqualValues(t, 1, receiveImport(t, deleted).Deleted)
		barrier.open()
		f.waitForLock("FOR SHARE")
		release()
		require.NoError(t, receiveImport(t, deletionErr))
		require.NoError(t, receiveImport(t, done))
		assertImportReferenceFailure(t, f, uid)
		require.Zero(t, f.scalar("SELECT count(*) FROM cat_sub_suppliers WHERE id=$1", f.supplier))
	})
	t.Run("committed_link", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		f.run(uid, operation.Completed)
		require.Zero(t, f.scalar("SELECT count(*) FROM pg_constraint WHERE conrelid='reg_sub_offer'::regclass AND contype='f'"))
		f.exec("UPDATE cat_sub_suppliers SET deletion_mark=true WHERE id=$1", f.supplier)
		plan := f.deletionPlan(f.supplier)
		require.Len(t, plan.Items, 1)
		item := plan.Items[0]
		require.Equal(t, domain.BlockLiveReference, item.Reason)
		require.Len(t, item.References, 1)
		require.Equal(t, domain.SourceKindRegister, item.References[0].SourceEntityType)
		require.Equal(t, "sub_offer", item.References[0].SourceEntityName)
		require.Empty(t, item.References[0].SourceID)
		require.Equal(t, 1, item.References[0].Count)
		result, err := f.deleter.DeleteMarked(f.admin, []domain.MarkedObjectRef{{EntityName: _supplierDef.Name, EntityID: f.supplier}})
		require.NoError(t, err)
		require.Equal(t, 1, result.Skipped)
		require.Equal(t, domain.BlockLiveReference, result.Items[0].Reason)
		require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM cat_sub_suppliers WHERE id=$1", f.supplier))
	})
}

func assertImportReferenceFailure(t *testing.T, f *registerImportFixture, uid id.ID) {
	t.Helper()
	require.Equal(t, operation.Failed, f.job(uid).Status)
	issues := f.errors(uid, 0, 10)
	require.Len(t, issues, 1)
	require.Equal(t, 2, issues[0].Line)
	require.Equal(t, "Поставщик", issues[0].Column)
	require.Equal(t, "REFERENCE_NOT_FOUND", issues[0].Code)
	require.Zero(t, f.offerCount())
}

type importStageHooks struct {
	registerimport.Stage
	beforeLock  func(context.Context) error
	beforeApply func(context.Context) error
}

func (s importStageHooks) Lock(ctx context.Context) error {
	if s.beforeLock != nil {
		if err := s.beforeLock(ctx); err != nil {
			return err
		}
	}
	return s.Stage.Lock(ctx)
}

func (s importStageHooks) Apply(ctx context.Context, size int, progress func(int64) error) (registerimport.Result, error) {
	if s.beforeApply != nil {
		if err := s.beforeApply(ctx); err != nil {
			return registerimport.Result{}, err
		}
	}
	return s.Stage.Apply(ctx, size, progress)
}

func (f *registerImportFixture) reopenQueue(uid id.ID) {
	f.t.Helper()
	f.exec("UPDATE sys_operations SET retry_at=clock_timestamp()-interval '1 second' WHERE id=$1", uid)
}

func testRegisterImportInterrupted(t *testing.T) {
	t.Run("retry_and_progress_reset", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		var data strings.Builder
		for i := range registerimport.BatchSize + 1 {
			fmt.Fprintf(&data, "SUP;%05d;4;CUR;2;да\n", i)
		}
		uid := f.queue("sub_offer", "retry.csv", offerCSV(data.String()), offerMapping())
		f.exec(`CREATE FUNCTION mp_test_interrupted() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN IF NEW.article='10000' THEN RAISE EXCEPTION 'fixture lock error' USING ERRCODE='55P03'; END IF; RETURN NEW; END $$;
			CREATE TRIGGER interrupted BEFORE INSERT ON reg_sub_offer FOR EACH ROW EXECUTE FUNCTION mp_test_interrupted();`)
		first := f.run(uid, operation.Queued)
		require.EqualValues(t, 1, f.attempts(uid))
		require.Equal(t, 1, first.Failures)
		require.EqualValues(t, registerimport.BatchSize, f.status(uid).Progress.Applied)
		require.Zero(t, f.offerCount())
		f.exec("DROP TRIGGER interrupted ON reg_sub_offer")
		f.reopenQueue(uid)
		open := f.worker.loader.Open
		f.worker.loader.Open = func(ctx context.Context, file id.ID, source io.Reader) (tempfile.File, tempfile.Sheet, error) {
			require.EqualValues(t, 2, f.attempts(uid))
			require.Equal(t, 1, f.job(uid).Failures)
			require.Equal(t, operation.Progress{Phase: "running"}, f.status(uid).Progress)
			return open(ctx, file, source)
		}
		job := f.run(uid, operation.Completed)
		require.EqualValues(t, registerimport.BatchSize+1, f.result(job).Written)
		require.Equal(t, 1, job.Failures)
	})
	t.Run("busy_and_shutdown", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		released := sync.OnceFunc(func() { close(release) })
		defer released()
		go func() {
			done <- tenant.ContextTxManager{}.RunInTransaction(f.ctx, func(ctx context.Context) error {
				if err := f.offer.Set(ctx, f.offerRecord("prior", 3)); err != nil {
					return err
				}
				close(held)
				<-release
				return nil
			})
		}()
		receiveImport(t, held)
		open := f.worker.loader.Stage
		f.worker.loader.Stage = func(ctx context.Context, p registerimport.Plan) (registerimport.Stage, error) {
			stage, err := open(ctx, p)
			return importStageHooks{Stage: stage, beforeLock: func(ctx context.Context) error {
				return postgres.SetLocalLockTimeout(ctx, postgres.MustGetTxManager(ctx).GetTx(ctx), "50ms")
			}}, err
		}
		for i := range 3 {
			job := f.run(uid, operation.Queued)
			require.EqualValues(t, i+1, f.attempts(uid))
			require.Zero(t, job.Failures)
			f.reopenQueue(uid)
		}
		released()
		require.NoError(t, receiveImport(t, done))
		barrier := f.barrier(f.worker, beforeApply)
		ctx, stop := context.WithCancel(f.ctx)
		defer stop()
		finished := runImportAsync(ctx, f.worker)
		receiveImport(t, barrier.at)
		stop()
		require.NoError(t, receiveImport(t, finished))
		job := f.job(uid)
		require.Equal(t, operation.Queued, job.Status)
		require.EqualValues(t, 4, f.attempts(uid))
		require.Zero(t, job.Failures)
		f.worker.Barrier = nil
		f.run(uid, operation.Completed)
		require.EqualValues(t, 5, f.attempts(uid))
	})
	t.Run("statement_timeout", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		f.exec(`CREATE FUNCTION mp_test_timeout() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN PERFORM pg_sleep(0.2); RETURN NEW; END $$;
			CREATE TRIGGER too_slow BEFORE INSERT ON reg_sub_offer FOR EACH ROW EXECUTE FUNCTION mp_test_timeout();`)
		open := f.worker.loader.Stage
		f.worker.loader.Stage = func(ctx context.Context, p registerimport.Plan) (registerimport.Stage, error) {
			stage, err := open(ctx, p)
			return importStageHooks{Stage: stage, beforeApply: func(ctx context.Context) error {
				_, err := postgres.MustGetTxManager(ctx).GetTx(ctx).Exec(ctx, "SET LOCAL statement_timeout='30ms'")
				return err
			}}, err
		}
		job := f.run(uid, operation.Failed)
		require.EqualValues(t, 1, f.attempts(uid))
		require.Zero(t, job.Failures)
		require.Zero(t, f.offerCount())
		worked, err := f.worker.RunOne(f.ctx)
		require.NoError(t, err)
		require.False(t, worked)
	})
}

func testRegisterImportConcurrentStarts(t *testing.T) {
	f := newRegisterImportFixture(t)
	start := func(name, row string) (assigned <-chan id.ID, commit func(), done <-chan error) {
		file := f.upload(name, offerCSV(row))
		raw, err := json.Marshal(offerMapping().params("sub_offer", file))
		require.NoError(t, err)
		entered, release := make(chan id.ID, 1), make(chan struct{})
		out := make(chan error, 1)
		commit = sync.OnceFunc(func() { close(release) })
		t.Cleanup(commit)
		go func() {
			out <- tenant.ContextTxManager{}.RunInTransaction(f.ctx, func(ctx context.Context) error {
				uid, err := f.queues["load"].Enqueue(ctx, name, operation.Request[json.RawMessage]{Key: "sub_offer", Options: raw, FileID: file})
				if err != nil {
					return err
				}
				entered <- uid
				<-release
				return nil
			})
		}()
		return entered, commit, out
	}
	assignedA, commitA, startedA := start("first.csv", "SUP;one;31;CUR;1;да\n")
	first := receiveImport(t, assignedA)
	assignedB, commitB, startedB := start("second.csv", "SUP;one;47;CUR;1;да\n")
	f.waitForLock("hashtext($2)")
	workerB := f.newWorker()
	worked, err := workerB.RunOne(f.ctx)
	require.NoError(t, err)
	require.False(t, worked)
	commitA()
	require.NoError(t, receiveImport(t, startedA))
	second := receiveImport(t, assignedB)

	barrier := f.barrier(f.worker, beforeApply)
	doneA := runImportAsync(f.ctx, f.worker)
	require.Equal(t, first, receiveImport(t, barrier.at).ID)
	commitB()
	require.NoError(t, receiveImport(t, startedB))
	require.EqualValues(t, 1, f.scalar(`SELECT count(*) FROM sys_operations a, sys_operations b
		WHERE a.id=$1 AND b.id=$2 AND a.queue_position < b.queue_position`, first, second))
	require.Equal(t, operation.Queued, f.job(second).Status)
	worked, err = workerB.RunOne(f.ctx)
	require.NoError(t, err)
	require.False(t, worked)
	require.EqualValues(t, 1, f.activeImportCount())
	barrier.open()
	require.NoError(t, receiveImport(t, doneA))
	require.EqualValues(t, 31, f.offerAt("one").Price)
	barrierB := f.barrier(workerB, beforeApply)
	doneB := runImportAsync(f.ctx, workerB)
	require.Equal(t, second, receiveImport(t, barrierB.at).ID)
	require.Equal(t, operation.Completed, f.job(first).Status)
	require.EqualValues(t, 1, f.activeImportCount())
	barrierB.open()
	require.NoError(t, receiveImport(t, doneB))
	require.Equal(t, operation.Completed, f.job(second).Status)
	require.EqualValues(t, 47, f.offerAt("one").Price)
}

func (f *registerImportFixture) activeImportCount() int64 {
	f.t.Helper()
	return f.scalar(`SELECT count(*) FROM sys_operations WHERE kind='sdk.processing.load_register.load' AND queue_key='sub_offer'
		AND status IN ('running','cancel_requested') AND lease_until>clock_timestamp()`)
}

func testRegisterImportLiveLeaseGuard(t *testing.T) {
	for _, status := range []operation.Status{operation.Running, operation.CancelRequested} {
		t.Run(string(status), func(t *testing.T) {
			f := newRegisterImportFixture(t)
			active := f.queuedOffer(31)
			workerB := f.newWorker()
			f.worker.MonitorTicks = pausedImportTicks
			barrier := f.barrier(f.worker, beforeApply)
			done := runImportAsync(f.ctx, f.worker)
			require.Equal(t, active, receiveImport(t, barrier.at).ID)
			if status == operation.CancelRequested {
				f.cancel(active, 204)
			}
			earlier := f.queuedOffer(47)
			// Model an earlier queue position to exercise the lease
			// predicate independently of the queue-admission lock.
			f.exec(`UPDATE sys_operations SET queue_position=(SELECT queue_position-1
				FROM sys_operations WHERE id=$1) WHERE id=$2`, active, earlier)
			worked, err := workerB.RunOne(f.ctx)
			require.NoError(t, err)
			require.False(t, worked)
			require.Equal(t, status, f.job(active).Status)
			require.Equal(t, operation.Queued, f.job(earlier).Status)
			require.EqualValues(t, 1, f.activeImportCount())
			barrier.open()
			require.NoError(t, receiveImport(t, done))
			require.NoError(t, receiveImport(t, runImportAsync(f.ctx, workerB)))
			require.Equal(t, operation.Completed, f.job(earlier).Status)
			require.EqualValues(t, 47, f.offerAt("one").Price)
		})
	}
}

// testRegisterImportClaimBeforeCommit holds the claim of the head job before
// COMMIT. The queue order comes from a sequence, so a later job whose
// creation time is earlier still waits behind the head.
func testRegisterImportClaimBeforeCommit(t *testing.T) {
	const hold = 7022029
	f := newRegisterImportFixture(t)
	first := f.queuedOffer(31)
	second := f.queuedOffer(47)
	f.exec(`UPDATE sys_operations SET created_at=(SELECT created_at-interval '1 hour'
		FROM sys_operations WHERE id=$1) WHERE id=$2`, first, second)
	f.exec(fmt.Sprintf(`CREATE FUNCTION hold_import_claim() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_advisory_xact_lock_shared(%d); RETURN NEW; END $$;
		CREATE TRIGGER hold_import_claim BEFORE UPDATE ON sys_operations FOR EACH ROW
		WHEN (OLD.status='queued' AND NEW.status='running') EXECUTE FUNCTION hold_import_claim();`, hold))
	conn, err := f.tenants[0].Pool.Acquire(f.ctx)
	require.NoError(t, err)
	defer conn.Release()
	_, err = conn.Exec(f.ctx, "SELECT pg_advisory_lock($1)", hold)
	require.NoError(t, err)
	released := false
	release := func() {
		if !released {
			released = true
			_, err := conn.Exec(f.ctx, "SELECT pg_advisory_unlock($1)", hold)
			require.NoError(t, err)
		}
	}
	defer release()

	f.worker.MonitorTicks = pausedImportTicks
	workerB := f.newWorker()
	workerB.MonitorTicks = pausedImportTicks
	doneA := runImportAsync(f.ctx, f.worker)
	f.waitForLock("run=run+1")
	job, claimed, err := f.jobs.Claim(f.ctx)
	require.NoError(t, err)
	require.False(t, claimed, "second claim took %s", job.ID)
	require.Equal(t, operation.Queued, f.job(second).Status)

	release()
	require.NoError(t, receiveImport(t, doneA))
	require.Equal(t, operation.Completed, f.job(first).Status)
	require.Equal(t, operation.Queued, f.job(second).Status)
	require.EqualValues(t, 31, f.offerAt("one").Price)
	require.NoError(t, receiveImport(t, runImportAsync(f.ctx, workerB)))
	require.Equal(t, operation.Completed, f.job(second).Status)
	require.EqualValues(t, 47, f.offerAt("one").Price)
	require.EqualValues(t, 1, f.scalar(`SELECT count(*) FROM sys_operations a, sys_operations b
		WHERE a.id=$1 AND b.id=$2 AND a.finished_at <= b.started_at`, first, second))
}
