package registerimport

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

const (
	AfterResolve = "after_resolve"
	AfterBatch   = "after_batch"
	BeforeApply  = "before_apply"
	BeforeFinish = "before_finish"
	AfterFinish  = "after_finish"
)

type rollbackData struct{}

func (rollbackData) Error() string { return "roll back register import data" }

// AttemptTicks supplies monitor ticks. A worker normally uses real
// tickers, while the tests drive lease and progress races explicitly.
type AttemptTicks func() (publish, renew <-chan time.Time, stop func())

type Worker struct {
	Service            *Service
	Attempts           Attempts
	Open               OpenUpload
	Stage              OpenStage
	Principal          func(context.Context, id.ID) (context.Context, error)
	FieldOptions       *options.Fields
	ClassifyApplyError func(error) error
	// Barrier observes a milestone inside the attempt. Production leaves it nil.
	Barrier      func(context.Context, Job, string) error
	MonitorTicks AttemptTicks
	AttemptClock AttemptClock
}

func (w *Worker) Run(ctx context.Context, ready func(bool)) error {
	if err := w.Attempts.Ready(ctx); err != nil {
		return err
	}
	ready(true)
	defer ready(false)

	group, ctx := errgroup.WithContext(ctx)
	for range 2 {
		group.Go(func() error {
			for ctx.Err() == nil {
				worked, err := w.RunOne(ctx)
				if err != nil {
					if ctx.Err() != nil {
						return nil
					}
					return err
				}
				if !worked {
					if !wait(ctx, time.Second) {
						break
					}
				}
			}
			return nil
		})
	}
	group.Go(func() error {
		for ctx.Err() == nil {
			if err := w.Attempts.Cleanup(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			if !wait(ctx, time.Hour) {
				break
			}
		}
		return nil
	})
	return group.Wait()
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// RunOne claims and runs at most one attempt in the tenant bound to ctx.
func (w *Worker) RunOne(ctx context.Context) (bool, error) {
	clock := w.AttemptClock
	if clock == nil {
		clock = systemAttemptClock{}
	}
	claimStarted := clock.Now()
	job, ok, err := w.Attempts.Claim(ctx)
	if err != nil || !ok {
		return false, err
	}
	return true, w.execute(ctx, job, clock, claimStarted)
}

func (w *Worker) execute(parent context.Context, job Job, clock AttemptClock, claimStarted time.Time) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	lease := &attemptLease{clock: clock, cancel: cancel}
	lease.confirm(claimStarted)
	defer lease.close()
	if ctx.Err() != nil {
		return nil
	}
	monitorCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	progress := &attemptProgress{
		Progress: Progress{Phase: "reading"}, ctx: ctx, attempt: job, store: w.Attempts,
		lease: lease,
	}
	ticks := w.MonitorTicks
	if ticks == nil {
		ticks = regularAttemptTicks
	}
	go func() {
		defer close(done)
		if err := progress.monitor(monitorCtx, ticks); err != nil && monitorCtx.Err() == nil {
			cancel(err)
		}
	}()
	stopMonitor := func() { stop(); <-done }
	defer stopMonitor()

	out, err := w.runData(ctx, job, progress, stopMonitor)
	stopMonitor()

	switch {
	case parent.Err() != nil:
		out = Outcome{Status: Queued, Shutdown: true}
	case errors.Is(err, leaseUnconfirmed{}) || errors.Is(context.Cause(ctx), leaseUnconfirmed{}):
		// The last known lease elapsed without a response. Leave recovery
		// to Claim, whose expiry check uses the database clock.
		return nil
	case errors.Is(err, rollbackData{}):
		// The output was computed inside the data transaction.
	case errors.Is(err, ErrWriterBusy):
		out = Outcome{Status: Queued, Backoff: true}
	case errors.Is(err, ErrInterrupted):
		out = Outcome{Status: Queued, Interrupted: true, Backoff: true}
	case errors.Is(err, ErrOwnership) || errors.Is(context.Cause(ctx), ErrOwnership):
		// Finish can only win here if the current owner received a cancellation.
		out = Outcome{Status: Cancelled}
	case err != nil:
		out = failed(err)
		if out.Code == apperror.CodeInternal {
			logger.Warn(ctx, "register import failed", "register", job.Key, "error", err)
		}
	case out.Status == Completed:
		return nil
	default:
		return fmt.Errorf("register import attempt returned no outcome")
	}
	out.Progress = progress.snapshot()
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finishCancel()
	return w.Service.transaction(finishCtx, func(ctx context.Context) error {
		_, err := w.Attempts.Finish(ctx, job, out)
		return err
	})
}

func failed(err error) Outcome {
	if app, ok := apperror.PublicRowError(err); ok {
		return Outcome{Status: Failed, Code: app.Code, Message: app.Message}
	}
	return Outcome{Status: Failed, Code: apperror.CodeInternal, Message: "Не удалось выполнить загрузку"}
}

func (w *Worker) barrier(ctx context.Context, job Job, point string) error {
	if w.Barrier != nil {
		if err := w.Barrier(ctx, job, point); err != nil {
			return err
		}
	}
	return ctx.Err()
}

type attemptProgress struct {
	mu sync.Mutex
	Progress
	bytes   atomic.Int64
	ctx     context.Context
	attempt Job
	store   Attempts
	lease   *attemptLease
}

func (p *attemptProgress) snapshot() Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	progress := p.Progress
	progress.Bytes = p.bytes.Load()
	return progress
}

func (p *attemptProgress) advance(update func(*Progress)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	update(&p.Progress)
}

func (p *attemptProgress) publish(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	progress := p.Progress
	progress.Bytes = p.bytes.Load()
	query, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ok, err := p.store.Publish(query, p.attempt, progress)
	if errors.Is(err, ErrOwnership) {
		return ErrOwnership
	}
	if err != nil {
		return p.observationError(ctx, "publish", err)
	}
	if !ok {
		return ErrOwnership
	}
	return nil
}

// observationError runs under mu and leaves a still-valid attempt running
// through transient outages. The database remains the authority for writes.
func (p *attemptProgress) observationError(ctx context.Context, operation string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	logger.Warn(ctx, "register import observation failed", "operation", operation, "register", p.attempt.Key, "error", err)
	return nil
}

func (p *attemptProgress) renew(ctx context.Context) (retry bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	query, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	started := p.lease.clock.Now()
	status, err := p.store.Renew(query, p.attempt)
	if errors.Is(err, ErrOwnership) || status == CancelRequested {
		return false, ErrOwnership
	}
	if err != nil {
		return true, p.observationError(ctx, "renew", err)
	}
	p.lease.confirm(started)
	return false, ctx.Err()
}

func regularAttemptTicks() (<-chan time.Time, <-chan time.Time, func()) {
	publish := time.NewTicker(2 * time.Second)
	renew := time.NewTicker(20 * time.Second)
	return publish.C, renew.C, func() { publish.Stop(); renew.Stop() }
}

func (p *attemptProgress) monitor(ctx context.Context, ticks AttemptTicks) error {
	publish, renew, stop := ticks()
	defer stop()
	retryRenewal := false
	for {
		var err error
		select {
		case <-ctx.Done():
			return nil
		case <-publish:
			if retryRenewal {
				retryRenewal, err = p.renew(ctx)
				if err != nil {
					return err
				}
			}
			err = p.publish(ctx)
		case <-renew:
			retryRenewal, err = p.renew(ctx)
		}
		if err != nil {
			return err
		}
	}
}
