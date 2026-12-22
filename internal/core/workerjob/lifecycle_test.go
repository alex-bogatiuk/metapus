package workerjob

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

func explode() { panic(ErrLeaseLost) }

func TestProtectReportsPanicAndLogsItsStack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.log")
	log, err := logger.New(logger.Config{Level: "error", OutputPaths: []string{path}})
	require.NoError(t, err)
	ctx := tenant.WithTenant(logger.WithLogger(t.Context(), log), &tenant.Tenant{ID: "tenant-1"})

	err = Protect(ctx, func(context.Context) error { explode(); return nil })
	require.EqualError(t, err, "panic: "+ErrLeaseLost.Error())
	require.NotErrorIs(t, err, ErrLeaseLost, "a defect must not pass for a sentinel")

	written, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(written), "background task panicked")
	require.Contains(t, string(written), "tenant-1")
	require.Contains(t, string(written), "workerjob.explode", "the stack names the function that panicked")

	// The logger adds the tenant of a user, and one record must not name it twice.
	require.NoError(t, os.Truncate(path, 0))
	ctx = appctx.WithUser(ctx, &appctx.UserContext{UserID: "user-1", TenantID: "tenant-1"})
	require.Error(t, Protect(ctx, func(context.Context) error { explode(); return nil }))
	written, err = os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(written), `"tenant_id"`))
}

func TestProtectKeepsErrorsOfWork(t *testing.T) {
	failure := errors.New("ordinary failure")
	require.ErrorIs(t, Protect(t.Context(), func(context.Context) error { return failure }), failure)
	require.NoError(t, Protect(t.Context(), func(context.Context) error { return nil }))
}

func TestSuperviseRestartsAfterPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	var exits []string
	Supervise(ctx, time.Millisecond, 10*time.Millisecond, func(context.Context) error {
		if calls++; calls < 3 {
			panic("defect")
		}
		cancel()
		return nil
	}, func(err error, _ time.Duration) { exits = append(exits, err.Error()) })
	require.Equal(t, 3, calls)
	require.Equal(t, []string{"panic: defect", "panic: defect"}, exits)
}

func TestWithLeaseStopsRenewalAfterWorkPanics(t *testing.T) {
	renewing, renewed := make(chan struct{}), false
	err := WithLease(t.Context(), time.Millisecond, func(ctx context.Context) error {
		if !renewed {
			close(renewing)
		}
		<-ctx.Done()
		renewed = true
		return nil
	}, func(context.Context) error {
		<-renewing
		panic("defect")
	})
	// Reading renewed without a lock is safe only because WithLease has joined
	// the renewal goroutine; the race detector checks it.
	require.True(t, renewed)
	require.ErrorContains(t, err, "panic: defect")
	require.NotErrorIs(t, err, ErrLeaseLost, "the holder still owns the lease and may record the failure")
}

func TestWithLeaseLosesLeaseWhenRenewalPanics(t *testing.T) {
	err := WithLease(t.Context(), time.Millisecond, func(context.Context) error { panic("defect") },
		func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	require.ErrorIs(t, err, ErrLeaseLost)
	require.ErrorContains(t, err, "panic: defect")
}

func TestSuperviseRestartsAfterDependencyRecoversAndStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	ready, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		Supervise(ctx, time.Millisecond, 10*time.Millisecond, func(ctx context.Context) error {
			if calls.Add(1) == 1 {
				return errors.New("temporary database outage")
			}
			close(ready)
			<-ctx.Done()
			return ctx.Err()
		}, nil)
	}()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("component did not restart")
	}
	cancel()
	<-done
	require.EqualValues(t, 2, calls.Load())
}
func TestWithLeaseCancelsHandlerAfterOwnershipLossAndJoinsRenewal(t *testing.T) {
	var renewals atomic.Int32
	err := WithLease(context.Background(), time.Millisecond, func(context.Context) error { renewals.Add(1); return ErrLeaseLost }, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	require.ErrorIs(t, err, ErrLeaseLost)
	require.EqualValues(t, 1, renewals.Load())
}
func TestWithLeaseDoesNotRenewAfterWorkCompletes(t *testing.T) {
	var renewals atomic.Int32
	require.NoError(t, WithLease(context.Background(), time.Hour, func(context.Context) error { renewals.Add(1); return nil }, func(context.Context) error { return nil }))
	require.Zero(t, renewals.Load())
}
