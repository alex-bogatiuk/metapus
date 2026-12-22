package operation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/alex-bogatiuk/metapus/pkg/logger"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/workerjob"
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
			if err := workerjob.Protect(ctx, w.Attempts.Cleanup); err != nil {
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
func (w *Worker[P, R]) RunOne(ctx context.Context) (worked bool, err error) {
	// Terminal runs configuration code too. Its panic stops this component,
	// which the supervisor restarts, and not the whole worker process.
	err = workerjob.Protect(ctx, func(ctx context.Context) error {
		worked, err = w.runOne(ctx)
		return err
	})
	return worked, err
}

func (w *Worker[P, R]) runOne(ctx context.Context) (bool, error) {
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
		progress: Progress{Phase: w.InitialPhase, Rows: job.Progress.Rows, Applied: job.Progress.Applied, ErrorCount: job.Progress.ErrorCount},
		ctx:      ctx, attempt: job, store: w.Attempts,
		lease: lease,
	}
	ticks := w.MonitorTicks
	if ticks == nil {
		ticks = regularAttemptTicks
	}
	go func() {
		defer close(done)
		err := workerjob.Protect(monitorCtx, func(ctx context.Context) error { return progress.monitor(ctx, ticks) })
		if err != nil && monitorCtx.Err() == nil {
			cancel(err)
		}
	}()
	stopMonitor := func() { stop(); <-done }
	defer stopMonitor()

	progress.stop = stopMonitor
	progress.transaction = w.Transaction
	progress.checkpoint = job.Checkpoint
	out, err := w.run(ctx, job, progress)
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
	case err != nil && w.Attempts.Transient(err):
		logger.Warn(ctx, "operation interrupted", "queue", job.Key, "operation_id", job.ID, "error", err)
		out = Outcome[R]{Status: Queued, Interrupted: true, Backoff: true}
	case err != nil:
		var issues *RowErrors
		if errors.As(err, &issues) {
			out = Outcome[R]{Status: Failed, Code: "ROW_ERRORS", Message: "Ошибки при обработке строк", Errors: issues.Rows[:min(len(issues.Rows), MaxErrors)]}
			progress.Advance(func(p *Progress) { p.ErrorCount += int64(len(issues.Rows)) })
		} else {
			out = w.failed(err)
		}
		if out.Code == apperror.CodeInternal {
			logger.Error(ctx, "operation failed", "queue", job.Key, "operation_id", job.ID, "error", err)
		}
	case progress.completed:
		return nil
	case out.Status == Checked || out.Status == Failed:
		// Validation outcomes are persisted after the data transaction rolled back.
	default:
		return fmt.Errorf("operation attempt returned no outcome")
	}
	out.Progress = progress.Snapshot()
	out.Errors = append(progress.reported(), out.Errors...)
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finishCancel()
	return w.Transaction(finishCtx, func(ctx context.Context) error {
		_, err := w.Attempts.Finish(ctx, job, out)
		return err
	})
}

// run turns a panic of the executor into a failure of its own job. The
// transactions it left open have rolled back by then. An error passed to panic
// is a defect and not a reason to repeat the attempt: Protect does not wrap it.
func (w *Worker[P, R]) run(ctx context.Context, job Job[P, R], p *Attempt[P, R]) (out Outcome[R], err error) {
	err = workerjob.Protect(ctx, func(ctx context.Context) error {
		out, err = w.Execute(ctx, job, p)
		return err
	})
	return out, err
}

func (w *Worker[P, R]) failed(err error) Outcome[R] {
	if app, ok := apperror.PublicRowError(err); ok {
		return Outcome[R]{Status: Failed, Code: app.Code, Message: app.Message}
	}
	return Outcome[R]{Status: Failed, Code: apperror.CodeInternal, Message: w.FailureMessage}
}

type Attempt[P, R any] struct {
	mu       sync.Mutex
	progress Progress
	errors   []RowError
	// batch stages what the running CommitBatch reports until it commits.
	batch       *Batch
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
	if p.batch != nil {
		update(&p.batch.Progress)
		return
	}
	update(&p.progress)
}

// Report keeps errors for the journal, which is written with the current batch
// or with the outcome of the operation.
func (p *Attempt[P, R]) Report(rows ...RowError) {
	p.mu.Lock()
	defer p.mu.Unlock()
	progress, errors := &p.progress, &p.errors
	if p.batch != nil {
		progress, errors = &p.batch.Progress, &p.batch.Errors
	}
	progress.ErrorCount += int64(len(rows))
	*errors = append(*errors, rows[:min(len(rows), max(0, MaxErrors-len(*errors)))]...)
}

func (p *Attempt[P, R]) reported() []RowError {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.errors)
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
	ok, err := p.store.Finish(ctx, p.attempt, Outcome[R]{Status: Completed, Progress: p.Snapshot(), Result: result, Errors: p.reported()})
	if err != nil {
		return err
	}
	if !ok {
		return ErrOwnership
	}
	p.completed = true
	return nil
}

// CommitBatch commits work, a monotonically increasing resume position and what
// work reported together.
func (p *Attempt[P, R]) CommitBatch(ctx context.Context, next int64, work func(context.Context) error) error {
	if next <= p.checkpoint {
		return fmt.Errorf("operation checkpoint must advance")
	}
	p.mu.Lock()
	p.batch = &Batch{From: p.checkpoint, To: next, Progress: p.progress, Errors: slices.Clone(p.errors)}
	p.mu.Unlock()
	err := p.transaction(ctx, func(tx context.Context) error {
		if err := work(tx); err != nil {
			return err
		}
		p.mu.Lock()
		batch := *p.batch
		p.mu.Unlock()
		return p.store.SaveCheckpoint(tx, p.attempt, batch)
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		p.checkpoint, p.progress, p.errors = next, p.batch.Progress, nil
	}
	p.batch = nil
	return err
}
