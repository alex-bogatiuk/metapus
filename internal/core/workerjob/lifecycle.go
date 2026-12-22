package workerjob

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime/debug"
	"time"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

var ErrLeaseLost = errors.New("background task lease lost")

// Protect runs background work and turns its panic into an error, so that a
// defect in one tenant's component does not end the process that serves every
// tenant. The stack goes to the log only: callers store error texts in job
// records. An error passed to panic is not wrapped, because a defect must not
// match a sentinel such as ErrLeaseLost.
//
// It covers the calling goroutine alone. A goroutine that run starts needs a
// Protect of its own, and run must join it in a defer.
func Protect(ctx context.Context, run func(context.Context) error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("panic: %v", value)
			fields := []any{"panic", fmt.Sprint(value), "stack", string(debug.Stack())}
			// The logger names the tenant itself when the work runs as a user.
			if appctx.GetUser(ctx) == nil {
				fields = append(fields, "tenant_id", tenant.GetTenantID(ctx))
			}
			logger.Error(ctx, "background task panicked", fields...)
		}
	}()
	return run(ctx)
}

// Supervise restarts a component after an unexpected exit or a panic. Each
// attempt owns its resources and must drain its children before returning.
func Supervise(ctx context.Context, minimum, maximum time.Duration, run func(context.Context) error, onExit func(error, time.Duration)) {
	delay := minimum
	for ctx.Err() == nil {
		started := time.Now()
		err := Protect(ctx, run)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("background component exited unexpectedly")
		}
		if time.Since(started) >= maximum {
			delay = minimum
		}
		wait := delay + time.Duration(rand.Int64N(max(1, int64(delay/4))))
		if onExit != nil {
			onExit(err, wait)
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(maximum, delay*2)
	}
}

// WithLease joins its renewal goroutine before returning. Losing the lease
// cancels the handler; callers must fence acknowledgement with the claim token.
// A panic in work is its error, a panic in renew loses the lease.
func WithLease(ctx context.Context, interval time.Duration, renew func(context.Context) error, work func(context.Context) error) error {
	workCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(context.Canceled)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-workCtx.Done():
				return
			case <-ticker.C:
				renewCtx, renewCancel := context.WithTimeout(workCtx, min(interval, 5*time.Second))
				err := Protect(renewCtx, renew)
				renewCancel()
				if err != nil {
					cancel(errors.Join(ErrLeaseLost, err))
					return
				}
			}
		}
	}()
	err := Protect(workCtx, work)
	close(stop)
	<-done
	return errors.Join(err, context.Cause(workCtx))
}
