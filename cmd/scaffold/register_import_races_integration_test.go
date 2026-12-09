//go:build integration

package main

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

type importBarrier struct {
	at      chan registerimport.Job
	resume  chan struct{}
	release sync.Once
}

func (f *registerImportFixture) barrier(worker *registerimport.Worker, point string) *importBarrier {
	b := &importBarrier{at: make(chan registerimport.Job, 1), resume: make(chan struct{})}
	f.t.Cleanup(b.open)
	var once sync.Once
	worker.Barrier = func(ctx context.Context, job registerimport.Job, position string) error {
		if position == point {
			once.Do(func() {
				b.at <- job
				select {
				case <-b.resume:
				case <-ctx.Done():
				}
			})
		}
		return ctx.Err()
	}
	return b
}

func (b *importBarrier) open() { b.release.Do(func() { close(b.resume) }) }

func receiveImport[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(20 * time.Second):
		t.Fatal("barrier or database operation timed out")
		var zero T
		return zero
	}
}

func runImportAsync(ctx context.Context, worker registerimport.Worker) <-chan error {
	done := make(chan error, 1)
	go func() {
		worked, err := worker.RunOne(ctx)
		if !worked && err == nil {
			err = fmt.Errorf("no register import was claimed")
		}
		done <- err
	}()
	return done
}

func (f *registerImportFixture) queuedOffer(price int) id.ID {
	f.t.Helper()
	return f.queue("sub_offer", "offers.csv", offerCSV(fmt.Sprintf("SUP;one;%d;CUR;2;да\n", price)), offerMapping())
}

func (f *registerImportFixture) cancel(uid id.ID, want int) {
	f.t.Helper()
	f.call(f.ctx, "POST", importPath(uid)+"/cancel", nil, want)
}

func (f *registerImportFixture) offerRecord(article string, price types.MinorUnits) importOffer {
	return importOffer{Supplier: f.supplier, Article: article, Price: price, Currency: f.currency, Quantity: 20000}
}

func testRegisterImportDryRun(t *testing.T) {
	f := newRegisterImportFixture(t)
	require.NoError(t, f.offer.Set(f.ctx, f.offerRecord("obsolete", 9)))
	require.NoError(t, f.offer.Set(f.ctx, f.offerRecord("keep", 3)))
	other := f.addSupplier("OTHER", "Другой", f.org, false)
	outside := f.offerRecord("outside", 23)
	outside.Supplier = other
	require.NoError(t, f.offer.Set(f.ctx, outside))
	opts := replaceOptions()
	opts.DryRun = true
	uid := f.queue("sub_offer", "dry.csv", offerCSV("SUP;keep;100;CUR;3;да\nSUP;second;200;CUR;3;да\n"), opts)
	barrier := f.barrier(&f.worker, registerimport.BeforeFinish)
	finished := runImportAsync(f.ctx, f.worker)
	receiveImport(t, barrier.at)
	during := make(chan error, 1)
	go func() { during <- f.offer.Set(f.ctx, f.offerRecord("keep", 19)) }()
	require.NoError(t, receiveImport(t, during), "Set must finish while the dry run data transaction is open")
	barrier.open()
	require.NoError(t, receiveImport(t, finished))
	job := f.job(uid)
	require.Equal(t, registerimport.Checked, job.Status)
	require.Equal(t, registerimport.Result{WouldWrite: 2, WouldDelete: 1}, job.Result)
	require.EqualValues(t, 19, f.offerAt("keep").Price)
	require.EqualValues(t, 9, f.offerAt("obsolete").Price)
	require.EqualValues(t, 23, f.offerAt("outside").Price)
	require.EqualValues(t, 3, f.offerCount())
}

func TestRegisterImportCancel(t *testing.T) {
	t.Run("uploading_and_queued", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		first := f.upload("sub_offer", "cancel.csv", offerCSV("SUP;x;1;CUR;1;да\n"))
		second := f.queuedOffer(2)
		for _, uid := range []id.ID{first, second} {
			require.Positive(t, f.chunks(uid))
			f.cancel(uid, 204)
			require.Equal(t, registerimport.Cancelled, f.job(uid).Status)
			require.Zero(t, f.chunks(uid))
			f.cancel(uid, 409)
		}
		worked, err := f.worker.RunOne(f.ctx)
		require.NoError(t, err)
		require.False(t, worked)
		require.Zero(t, f.offerCount())
	})
	for _, tt := range []struct {
		name, point string
		dry         bool
	}{
		{"reading", registerimport.AfterBatch, false},
		{"before_final_update", registerimport.BeforeFinish, false},
		{"dry_run", registerimport.BeforeFinish, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRegisterImportFixture(t)
			opts := offerMapping()
			opts.DryRun = tt.dry
			uid := f.queue("sub_offer", "cancel.csv", offerCSV("SUP;one;1;CUR;1;да\n"), opts)
			f.worker.MonitorTicks = pausedImportTicks
			finishes := observeImportFinishes(&f.worker)
			barrier := f.barrier(&f.worker, tt.point)
			finished := runImportAsync(f.ctx, f.worker)
			attempt := receiveImport(t, barrier.at)
			var lease time.Time
			require.NoError(t, f.tenants[0].Pool.QueryRow(f.ctx, "SELECT lease_until FROM sys_register_imports WHERE id=$1", uid).Scan(&lease))
			require.Zero(t, f.offerCount())
			f.cancel(uid, 204)
			require.Equal(t, registerimport.CancelRequested, f.job(uid).Status)
			barrier.open()
			if tt.name == "before_final_update" {
				final := receiveImport(t, finishes)
				require.Equal(t, attempt.Token, final.token)
				require.Equal(t, registerimport.Completed, final.outcome)
				require.False(t, final.updated)
				require.NoError(t, final.err)
			}
			require.NoError(t, receiveImport(t, finished))
			job := f.job(uid)
			require.Equal(t, registerimport.Cancelled, job.Status)
			require.NotNil(t, job.FinishedAt)
			require.True(t, job.FinishedAt.Before(lease))
			require.Zero(t, f.offerCount())
			require.Zero(t, f.chunks(uid))
			require.Empty(t, job.Result)
		})
	}
	t.Run("after_final_update", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(33)
		barrier := f.barrier(&f.worker, registerimport.AfterFinish)
		finished := runImportAsync(f.ctx, f.worker)
		receiveImport(t, barrier.at)
		cancelled := make(chan error, 1)
		go func() { cancelled <- f.service.Cancel(f.ctx, uid) }()
		f.waitForLock("FOR UPDATE")
		barrier.open()
		require.NoError(t, receiveImport(t, finished))
		require.Equal(t, 409, apperror.GetHTTPStatus(receiveImport(t, cancelled)))
		require.Equal(t, registerimport.Completed, f.job(uid).Status)
		require.EqualValues(t, 33, f.offerAt("one").Price)
		require.Zero(t, f.chunks(uid))
	})
	t.Run("stopped_executor", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(1)
		barrier := f.barrier(&f.worker, registerimport.BeforeApply)
		ctx, stop := context.WithCancel(f.ctx)
		defer stop()
		finished := runImportAsync(ctx, f.worker)
		receiveImport(t, barrier.at)
		f.cancel(uid, 204)
		stop()
		require.NoError(t, receiveImport(t, finished))
		require.Equal(t, registerimport.CancelRequested, f.job(uid).Status)
		require.Positive(t, f.chunks(uid))
		f.expireLease(uid)
		_, err := f.worker.RunOne(f.ctx)
		require.NoError(t, err)
		require.Equal(t, registerimport.Cancelled, f.job(uid).Status)
		require.Zero(t, f.chunks(uid))
		require.Zero(t, f.offerCount())
	})
}

func TestRegisterImportLease(t *testing.T) {
	t.Run("takeover_before_lock", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		f.worker.MonitorTicks = pausedImportTicks
		workerB := f.worker
		barrierA := f.barrier(&f.worker, registerimport.BeforeApply)
		barrierB := f.barrier(&workerB, registerimport.BeforeApply)
		finishedA := runImportAsync(f.ctx, f.worker)
		first := receiveImport(t, barrierA.at)
		f.expireLease(uid)
		assertStaleImportTransitions(t, f, first)
		finishedB := runImportAsync(f.ctx, workerB)
		second := receiveImport(t, barrierB.at)
		require.Equal(t, uid, second.ID)
		require.NotEqual(t, first.Token, second.Token)
		require.Equal(t, registerimport.Running, f.job(uid).Status)
		require.Equal(t, 2, second.Run)
		require.Equal(t, 1, second.Failures)
		assertStaleImportTransitions(t, f, first)
		require.Equal(t, second.Token, f.job(uid).Token)
		barrierB.open()
		require.NoError(t, receiveImport(t, finishedB))
		job := f.job(uid)
		require.Equal(t, registerimport.Completed, job.Status)
		require.NoError(t, f.offer.Set(f.ctx, f.offerRecord("one", 89)))
		barrierA.open()
		require.NoError(t, receiveImport(t, finishedA))
		require.EqualValues(t, 89, f.offerAt("one").Price)
		require.Equal(t, job, f.job(uid))
		require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM sys_event_log WHERE entity_id=$1", uid))
	})
	t.Run("late_renewal", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(3)
		ticks := controlImportTicks(&f.worker)
		observed := make(chan error, 1)
		f.worker.Attempts = importAttemptProbe{Attempts: f.jobs, renew: func(ctx context.Context, job registerimport.Job) (registerimport.Status, error) {
			status, err := f.jobs.Renew(ctx, job)
			observed <- err
			return status, err
		}}
		barrier := f.barrier(&f.worker, registerimport.BeforeApply)
		finished := runImportAsync(f.ctx, f.worker)
		first := receiveImport(t, barrier.at)
		require.Equal(t, uid, first.ID)
		f.expireLease(uid)
		ticks.renew <- time.Now()
		require.ErrorIs(t, receiveImport(t, observed), registerimport.ErrOwnership)
		// The monitor itself releases a barrier waiting on context cancellation.
		require.NoError(t, receiveImport(t, finished))
		require.Zero(t, f.offerCount())
		job := f.job(uid)
		require.Equal(t, 1, job.Run)
		require.Equal(t, registerimport.Running, job.Status)
		f.worker.Barrier = nil
		require.Equal(t, 2, f.run(uid, registerimport.Completed).Run)
	})
	t.Run("takeover_under_lock", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		f.worker.MonitorTicks = pausedImportTicks
		workerB := f.worker
		finishes := observeImportFinishes(&f.worker)
		barrier := f.barrier(&f.worker, registerimport.BeforeFinish)
		finishedA := runImportAsync(f.ctx, f.worker)
		first := receiveImport(t, barrier.at)
		f.expireLease(uid)
		finishedB := runImportAsync(f.ctx, workerB)
		f.waitForLock("pg_advisory_xact_lock(")
		require.Equal(t, 2, f.job(uid).Run)
		require.Zero(t, f.offerCount())
		barrier.open()
		final := receiveImport(t, finishes)
		require.Equal(t, first.Token, final.token)
		require.Equal(t, registerimport.Completed, final.outcome)
		require.False(t, final.updated)
		require.NoError(t, final.err)
		require.NoError(t, receiveImport(t, finishedA))
		require.NoError(t, receiveImport(t, finishedB))
		job := f.job(uid)
		require.Equal(t, registerimport.Completed, job.Status)
		require.Equal(t, 1, job.Failures)
		require.EqualValues(t, 7, f.offerAt("one").Price)
		require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM sys_event_log WHERE entity_id=$1", uid))
	})
	t.Run("interruption_limit", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		for i := range 3 {
			job, ok, err := f.jobs.Claim(f.ctx)
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, i+1, job.Run)
			require.Equal(t, i, job.Failures)
			f.expireLease(uid)
		}
		worked, err := f.worker.RunOne(f.ctx)
		require.NoError(t, err)
		require.False(t, worked)
		job := f.job(uid)
		require.Equal(t, registerimport.Failed, job.Status)
		require.Equal(t, 3, job.Failures)
		require.Zero(t, f.offerCount())
		require.Zero(t, f.chunks(uid))
	})
}

func assertStaleImportTransitions(t *testing.T, f *registerImportFixture, job registerimport.Job) {
	t.Helper()
	_, err := f.jobs.Renew(f.ctx, job)
	require.ErrorIs(t, err, registerimport.ErrOwnership)
	ok, err := f.jobs.Publish(f.ctx, job, registerimport.Progress{Rows: 123})
	require.NoError(t, err)
	require.False(t, ok)
	for _, outcome := range []registerimport.Status{
		registerimport.Queued, registerimport.Failed, registerimport.Checked, registerimport.Completed, registerimport.Cancelled,
	} {
		require.NoError(t, register_repo.ImportTransaction(f.ctx, func(ctx context.Context) error {
			ok, err := f.jobs.Finish(ctx, job, registerimport.Outcome{Status: outcome})
			require.NoError(t, err)
			require.False(t, ok, outcome)
			return nil
		}))
	}
}

func TestRegisterImportPermissionRevoked(t *testing.T) {
	t.Run("import_permission", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		f.exec(`DELETE FROM auth_role_permissions rp USING auth_permissions p
			WHERE rp.permission_id=p.id AND p.code='register:sub_offer:import' AND rp.role_id IN
			(SELECT id FROM auth_roles WHERE code='operator')`)
		require.Equal(t, "FORBIDDEN", f.run(uid, registerimport.Failed).ErrorCode)
		require.Zero(t, f.offerCount())
	})
	t.Run("organization_change", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		uid := f.queuedOffer(7)
		f.worker.Barrier = func(_ context.Context, _ registerimport.Job, point string) error {
			if point == registerimport.BeforeApply {
				f.exec("UPDATE cat_sub_suppliers SET organization_id=$2 WHERE id=$1", f.supplier, f.otherOrg)
			}
			return nil
		}
		f.run(uid, registerimport.Failed)
		issues := f.errors(uid, 0, 10)
		require.Len(t, issues, 1)
		require.Equal(t, "supplier_id", issues[0].Column)
		require.Equal(t, 2, issues[0].Line)
		require.Equal(t, "REFERENCE_NOT_FOUND", issues[0].Code)
		require.Zero(t, f.offerCount())
	})
}

// heldImportPut pauses the real Service.Put after its job read. The
// underlying repository owns all SQL, including the lock under test.
type heldImportPut struct {
	registerimport.Jobs
	entered chan<- struct{}
	resume  <-chan struct{}
}

func (r heldImportPut) Put(ctx context.Context, uid id.ID, n int, hash, data []byte) error {
	close(r.entered)
	select {
	case <-r.resume:
		return r.Jobs.Put(ctx, uid, n, hash, data)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func testRegisterImportUploadSerialization(t *testing.T) {
	for _, tt := range []struct {
		name   string
		expire bool
	}{
		{"put_and_start", false}, {"put_and_cleanup", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRegisterImportFixture(t)
			data := offerCSV("SUP;one;1;CUR;1;да\n")
			upload := f.create("sub_offer", "serialize.csv", int64(len(data)), importHash(data))
			f.exec("UPDATE sys_register_imports SET last_activity_at=clock_timestamp()-interval '25 hours' WHERE id=$1", upload.ID)
			locked := make(chan struct{})
			release := make(chan struct{})
			released := sync.OnceFunc(func() { close(release) })
			defer released()
			put := make(chan error, 1)
			service := f.newService(heldImportPut{Jobs: f.jobs, entered: locked, resume: release})
			go func() { put <- service.Put(f.ctx, upload.ID, 0, data, importHash(data)) }()
			receiveImport(t, locked)
			if tt.expire {
				require.NoError(t, f.jobs.Cleanup(f.ctx))
				require.Equal(t, registerimport.Uploading, f.job(upload.ID).Status)
				released()
				require.NoError(t, receiveImport(t, put))
				require.NoError(t, f.jobs.Cleanup(f.ctx))
				require.Equal(t, registerimport.Uploading, f.job(upload.ID).Status)
				require.EqualValues(t, 1, f.chunks(upload.ID))
				return
			}
			started := make(chan error, 1)
			go func() { started <- f.service.Start(f.ctx, upload.ID, offerMapping()) }()
			f.waitForLock("FOR UPDATE")
			released()
			require.NoError(t, receiveImport(t, put))
			require.NoError(t, receiveImport(t, started))
			f.run(upload.ID, registerimport.Completed)
		})
	}
}

func TestRegisterImportReferences(t *testing.T) {
	f := newRegisterImportFixture(t)
	f.exec("INSERT INTO reg_sub_posted VALUES ('2026-12-01Z',$1,'ProbeDocument',$2,0)", id.New(), f.supplier)
	f.exec("INSERT INTO reg_sub_plain VALUES ('2026-12-01Z',$1,0)", f.supplier)
	f.exec("INSERT INTO reg_sub_fk VALUES ('2026-12-01Z',$1,0),('2026-12-02Z',$1,0)", f.supplier)
	f.exec("INSERT INTO reg_sub_offer VALUES ($1,'resource-link',0,$2,0,false)", f.currency, f.supplier)
	require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM pg_constraint WHERE conrelid='reg_sub_fk'::regclass AND contype='f'"))
	f.exec("UPDATE cat_sub_suppliers SET deletion_mark=true WHERE id=$1", f.supplier)
	input := dto.PlanMarkedRequest{Items: []domain.MarkedObjectRef{{EntityName: _supplierDef.Name, EntityID: f.supplier}}}
	response := f.call(f.admin, "POST", "/system/marked-objects/plan", input, 200)
	require.NotContains(t, response.Body.String(), `"sourceId"`)
	var plan domain.DeletionPlan
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &plan))
	require.Len(t, plan.Items, 1)
	item := plan.Items[0]
	require.Equal(t, domain.BlockLiveReference, item.Reason)
	require.Equal(t, 5, item.LiveRefCount)
	require.Len(t, item.References, 4)
	sources := map[string]int{}
	for _, source := range item.References {
		require.Equal(t, domain.SourceKindRegister, source.SourceEntityType)
		require.Equal(t, "Регистр "+source.SourceEntityName, source.Presentation)
		require.True(t, id.IsNil(source.SourceID))
		sources[source.SourceEntityName+"."+source.SourceField] = source.Count
	}
	require.Equal(t, map[string]int{"sub_posted.supplier_id": 1, "sub_plain.supplier_id": 1, "sub_fk.supplier_id": 2, "sub_offer.currency_id": 1}, sources)
}
