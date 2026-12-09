package registerimport

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type timerCall struct {
	after  time.Duration
	expire func()
}

type manualClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []timerCall
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *manualClock) AfterFunc(after time.Duration, expire func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timers = append(c.timers, timerCall{after: after, expire: expire})
	return func() {}
}

func (c *manualClock) timer(i int) timerCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.timers[i]
}

func newTestLease() (*attemptLease, *manualClock, context.Context) {
	clock := &manualClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	ctx, cancel := context.WithCancelCause(context.Background())
	return &attemptLease{clock: clock, cancel: cancel}, clock, ctx
}

func TestAttemptLeaseCountsFromTheRequest(t *testing.T) {
	lease, clock, ctx := newTestLease()
	claimStarted := clock.Now()
	clock.advance(10 * time.Second) // the claim response took 10 s
	lease.confirm(claimStarted)
	require.NoError(t, ctx.Err())
	require.Equal(t, LeaseDuration-10*time.Second, clock.timer(0).after)

	renewStarted := clock.Now().Add(30 * time.Second)
	clock.advance(45 * time.Second) // the renewal response took 15 s
	lease.confirm(renewStarted)
	require.NoError(t, ctx.Err())
	require.Equal(t, LeaseDuration-15*time.Second, clock.timer(1).after)

	// The first deadline was replaced by the renewal.
	clock.timer(0).expire()
	require.NoError(t, ctx.Err())

	clock.timer(1).expire()
	require.ErrorIs(t, context.Cause(ctx), leaseUnconfirmed{})
}

func TestAttemptLeaseLateConfirmation(t *testing.T) {
	lease, clock, ctx := newTestLease()
	started := clock.Now()
	clock.advance(LeaseDuration)
	lease.confirm(started)
	require.ErrorIs(t, context.Cause(ctx), leaseUnconfirmed{})
}

func TestAttemptLeaseRenewalAfterLocalExpiry(t *testing.T) {
	lease, clock, ctx := newTestLease()
	lease.confirm(clock.Now())
	clock.advance(LeaseDuration + time.Second)
	// A request started before the deadline but answered after it cannot
	// revive the attempt: the database may already have recovered the job.
	lease.confirm(clock.Now().Add(-2 * time.Second))
	require.ErrorIs(t, context.Cause(ctx), leaseUnconfirmed{})
}

func TestAttemptLeaseClose(t *testing.T) {
	lease, clock, ctx := newTestLease()
	lease.confirm(clock.Now())
	lease.close()
	clock.timer(0).expire()
	require.NoError(t, ctx.Err())
}
