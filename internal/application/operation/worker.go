package operation

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sync/errgroup"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/logger"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// AttemptTicks supplies monitor ticks. A worker normally uses real
// tickers, while the tests drive lease and progress races explicitly.
type AttemptTicks func() (publish, renew <-chan time.Time, stop func())

type Worker[P, R any] struct {
	Attempts       Attempts[P, R]
	Transaction    Transaction
	Execute        func(context.Context, Job[P, R], *Attempt[P, R]) (Outcome[R], error)
	MonitorTicks   AttemptTicks
	AttemptClock   AttemptClock
	InitialPhase   string
	FailureMessage string
}

func (w *Worker[P, R]) Run(ctx context.Context, ready func(bool)) error {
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
func (w *Worker[P, R]) RunOne(ctx context.Context) (bool, error) {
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

func (w *Worker[P, R]) execute(parent context.Context, job Job[P, R], clock AttemptClock, claimStarted time.Time) error {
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
	progress := &Attempt[P, R]{
		progress: Progress{Phase: w.InitialPhase}, ctx: ctx, attempt: job, store: w.Attempts,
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

	progress.stop = stopMonitor
	progress.transaction = w.Transaction
	progress.checkpoint = job.Checkpoint
	out, err := w.Execute(ctx, job, progress)
	stopMonitor()

	switch {
	case parent.Err() != nil:
		out = Outcome[R]{Status: Queued, Shutdown: true}
	case errors.Is(err, leaseUnconfirmed{}) || errors.Is(context.Cause(ctx), leaseUnconfirmed{}):
		// The last known lease elapsed without a response. Leave recovery
		// to Claim, whose expiry check uses the database clock.
		return nil
	case errors.Is(err, ErrBusy):
		out = Outcome[R]{Status: Queued, Backoff: true}
	case errors.Is(err, ErrInterrupted):
		out = Outcome[R]{Status: Queued, Interrupted: true, Backoff: true}
	case errors.Is(err, ErrOwnership) || errors.Is(context.Cause(ctx), ErrOwnership):
		// Finish can only win here if the current owner received a cancellation.
		out = Outcome[R]{Status: Cancelled}
	case err != nil:
		var issues *RowErrors
		if errors.As(err, &issues) {
			out = Outcome[R]{Status: Failed, Code: "ROW_ERRORS", Message: "Ошибки при обработке строк", Errors: issues.Rows[:min(len(issues.Rows), MaxErrors)]}
			progress.Advance(func(p *Progress) { p.ErrorCount = int64(len(issues.Rows)) })
		} else {
			out = w.failed(err)
		}
		if out.Code == apperror.CodeInternal {
			logger.Warn(ctx, "operation failed", "queue", job.Key, "error", err)
		}
	case progress.completed:
		return nil
	case out.Status == Checked || out.Status == Failed:
		// Validation outcomes are persisted after the data transaction rolled back.
	default:
		return fmt.Errorf("operation attempt returned no outcome")
	}
	out.Progress = progress.Snapshot()
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finishCancel()
	return w.Transaction(finishCtx, func(ctx context.Context) error {
		_, err := w.Attempts.Finish(ctx, job, out)
		return err
	})
}

func (w *Worker[P, R]) failed(err error) Outcome[R] {
	if app, ok := apperror.PublicRowError(err); ok {
		return Outcome[R]{Status: Failed, Code: app.Code, Message: app.Message}
	}
	return Outcome[R]{Status: Failed, Code: apperror.CodeInternal, Message: w.FailureMessage}
}

type Attempt[P, R any] struct {
	mu          sync.Mutex
	progress    Progress
	bytes       atomic.Int64
	ctx         context.Context
	attempt     Job[P, R]
	store       Attempts[P, R]
	stop        func()
	completed   bool
	transaction Transaction
	checkpoint  int64
	lease       *attemptLease
}

func (p *Attempt[P, R]) Snapshot() Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	progress := p.progress
	progress.Bytes = p.bytes.Load()
	return progress
}

func (p *Attempt[P, R]) Advance(update func(*Progress)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	update(&p.progress)
}

func (p *Attempt[P, R]) publish(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	progress := p.progress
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
func (p *Attempt[P, R]) observationError(ctx context.Context, operation string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	logger.Warn(ctx, "operation observation failed", "operation", operation, "register", p.attempt.Key, "error", err)
	return nil
}

func (p *Attempt[P, R]) renew(ctx context.Context) (retry bool, err error) {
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

func (p *Attempt[P, R]) monitor(ctx context.Context, ticks AttemptTicks) error {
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

// Publish reports progress over a separate connection without borrowing a data transaction.
func (p *Attempt[P, R]) Publish() error   { return p.publish(p.ctx) }
func (p *Attempt[P, R]) AddBytes(n int64) { p.bytes.Add(n) }

// Complete must be the last write in the same transaction as the business result.
// A stale or cancelled attempt cannot commit its effects.
func (p *Attempt[P, R]) Complete(ctx context.Context, result R) error {
	p.stop()
	ok, err := p.store.Finish(ctx, p.attempt, Outcome[R]{Status: Completed, Progress: p.Snapshot(), Result: result})
	if err != nil {
		return err
	}
	if !ok {
		return ErrOwnership
	}
	p.completed = true
	return nil
}

// CommitBatch commits work and a monotonically increasing resume position together.
func (p *Attempt[P, R]) CommitBatch(ctx context.Context, next int64, work func(context.Context) error) error {
	if next <= p.checkpoint {
		return fmt.Errorf("operation checkpoint must advance")
	}
	err := p.transaction(ctx, func(tx context.Context) error {
		if err := work(tx); err != nil {
			return err
		}
		return p.store.SaveCheckpoint(tx, p.attempt, p.checkpoint, next)
	})
	if err == nil {
		p.checkpoint = next
	}
	return err
}
