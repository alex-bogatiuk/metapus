//go:build integration

package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

func pausedImportTicks() (<-chan time.Time, <-chan time.Time, func()) {
	return nil, nil, func() {}
}

type importTicks struct{ publish, renew chan time.Time }

func controlImportTicks(worker *importWorker) importTicks {
	ticks := importTicks{publish: make(chan time.Time, 1), renew: make(chan time.Time, 1)}
	worker.MonitorTicks = func() (<-chan time.Time, <-chan time.Time, func()) {
		return ticks.publish, ticks.renew, func() {}
	}
	return ticks
}

type importAttemptProbe struct {
	operation.Attempts[json.RawMessage, processing.Result]
	finish  func(importFinish)
	publish func(context.Context, importJob, operation.Progress) (bool, error)
	renew   func(context.Context, importJob) (operation.Status, error)
}

type importFinish struct {
	token   id.ID
	outcome operation.Status
	updated bool
	err     error
}

func (p importAttemptProbe) Finish(ctx context.Context, job importJob, outcome operation.Outcome[processing.Result]) (bool, error) {
	updated, err := p.Attempts.Finish(ctx, job, outcome)
	if p.finish != nil {
		p.finish(importFinish{token: job.Token, outcome: outcome.Status, updated: updated, err: err})
	}
	return updated, err
}

func (p importAttemptProbe) Publish(ctx context.Context, job importJob, progress operation.Progress) (bool, error) {
	if p.publish != nil {
		return p.publish(ctx, job, progress)
	}
	return p.Attempts.Publish(ctx, job, progress)
}

func (p importAttemptProbe) Renew(ctx context.Context, job importJob) (operation.Status, error) {
	if p.renew != nil {
		return p.renew(ctx, job)
	}
	return p.Attempts.Renew(ctx, job)
}

func observeImportFinishes(worker *importWorker) <-chan importFinish {
	observed := make(chan importFinish, 4)
	worker.Attempts = importAttemptProbe{Attempts: worker.Attempts, finish: func(f importFinish) { observed <- f }}
	return observed
}

func TestRegisterImportMonitor(t *testing.T) {
	for _, tt := range []struct {
		name   string
		cancel bool
	}{
		{name: "transient_publish_and_renew"},
		{name: "cancellation_during_publish_outage", cancel: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRegisterImportFixture(t)
			uid := f.queuedOffer(29)
			ticks := controlImportTicks(f.worker)
			barrier := f.barrier(f.worker, beforeApply)
			temporary := errors.New("fixture transient database error")
			published := make(chan error, 1)
			renewals := make(chan error, 2)
			var failPublish, failRenew atomic.Bool
			f.worker.Attempts = importAttemptProbe{
				Attempts: f.worker.Attempts,
				publish: func(ctx context.Context, job importJob, p operation.Progress) (bool, error) {
					if failPublish.Swap(false) {
						published <- temporary
						return false, temporary
					}
					return f.jobs.Publish(ctx, job, p)
				},
				renew: func(ctx context.Context, job importJob) (operation.Status, error) {
					if failRenew.Swap(false) {
						renewals <- temporary
						return "", temporary
					}
					status, err := f.jobs.Renew(ctx, job)
					renewals <- err
					return status, err
				},
			}
			finished := runImportAsync(f.ctx, f.worker)
			receiveImport(t, barrier.at)
			if tt.cancel {
				f.cancel(uid, 204)
			}
			failPublish.Store(true)
			ticks.publish <- time.Now()
			require.ErrorIs(t, receiveImport(t, published), temporary)
			if tt.cancel {
				ticks.renew <- time.Now()
				require.NoError(t, receiveImport(t, renewals))
				require.NoError(t, receiveImport(t, finished))
				require.Equal(t, operation.Cancelled, f.job(uid).Status)
				require.False(t, f.held(uid))
				require.Zero(t, f.offerCount())
				return
			}
			failRenew.Store(true)
			ticks.renew <- time.Now()
			require.ErrorIs(t, receiveImport(t, renewals), temporary)
			// A publish tick retries the pending renewal before the next
			// regular 20-second renewal tick.
			ticks.publish <- time.Now()
			require.NoError(t, receiveImport(t, renewals))
			barrier.open()
			require.NoError(t, receiveImport(t, finished))
			job := f.job(uid)
			require.Equal(t, operation.Completed, job.Status)
			require.EqualValues(t, 1, f.attempts(uid))
			require.Zero(t, job.Failures)
			require.EqualValues(t, 29, f.offerAt("one").Price)
		})
	}
}

// manualAttemptClock lets a test end the local lease without waiting a minute.
type manualAttemptClock struct {
	mu     sync.Mutex
	now    time.Time
	expire func()
	armed  chan time.Duration
}

func (c *manualAttemptClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualAttemptClock) AfterFunc(after time.Duration, expire func()) func() {
	c.mu.Lock()
	c.expire = expire
	c.mu.Unlock()
	c.armed <- after
	// The lease ignores a callback that a later confirmation replaced.
	return func() {}
}

func (c *manualAttemptClock) fire() {
	c.mu.Lock()
	expire := c.expire
	c.mu.Unlock()
	expire()
}

// TestRegisterImportLeaseOutage keeps Publish and Renew failing until the
// local lease ends while the attempt holds the register lock. The attempt
// must roll back and leave the outcome to the next claim.
func TestRegisterImportLeaseOutage(t *testing.T) {
	f := newRegisterImportFixture(t)
	uid := f.queuedOffer(41)
	workerB := f.newWorker()
	ticks := controlImportTicks(f.worker)
	clock := &manualAttemptClock{now: time.Now(), armed: make(chan time.Duration, 4)}
	f.worker.AttemptClock = clock
	outage := errors.New("fixture database outage")
	var publishes, renewals atomic.Int64
	renewed := make(chan struct{}, 1)
	finishes := make(chan importFinish, 4)
	f.worker.Attempts = importAttemptProbe{
		Attempts: f.worker.Attempts,
		publish: func(context.Context, importJob, operation.Progress) (bool, error) {
			publishes.Add(1)
			return false, outage
		},
		renew: func(context.Context, importJob) (operation.Status, error) {
			renewals.Add(1)
			renewed <- struct{}{}
			return "", outage
		},
		finish: func(finish importFinish) { finishes <- finish },
	}
	barrier := f.barrier(f.worker, beforeFinish)
	finished := runImportAsync(f.ctx, f.worker)
	require.Equal(t, operation.LeaseDuration, receiveImport(t, clock.armed))
	first := receiveImport(t, barrier.at)
	require.Equal(t, uid, first.ID)
	require.Positive(t, f.scalar(`SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted
		AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`))

	ticks.renew <- time.Now()
	receiveImport(t, renewed)
	ticks.publish <- time.Now() // retries the renewal, then publishes
	receiveImport(t, renewed)
	require.Eventually(t, func() bool { return publishes.Load() > 0 }, 5*time.Second, time.Millisecond)
	clock.fire()

	require.NoError(t, receiveImport(t, finished))
	require.Empty(t, finishes, "the attempt without a lease wrote an outcome")
	require.EqualValues(t, 2, renewals.Load())
	require.Zero(t, f.offerCount(), "the data transaction was not rolled back")
	require.Zero(t, f.scalar(`SELECT count(*) FROM pg_locks WHERE locktype='advisory'
		AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`))
	require.NoError(t, f.offer.Set(f.ctx, f.offerRecord("other", 5)))
	job := f.job(uid)
	require.Equal(t, operation.Running, job.Status)
	require.Equal(t, first.Token, job.Token)
	require.EqualValues(t, 1, f.attempts(uid))
	require.Zero(t, job.Failures)

	f.expireLease(uid)
	require.NoError(t, receiveImport(t, runImportAsync(f.ctx, workerB)))
	job = f.job(uid)
	require.Equal(t, operation.Completed, job.Status)
	require.EqualValues(t, 2, f.attempts(uid))
	require.Equal(t, 1, job.Failures)
	require.EqualValues(t, 41, f.offerAt("one").Price)
	require.EqualValues(t, 5, f.offerAt("other").Price)
}
