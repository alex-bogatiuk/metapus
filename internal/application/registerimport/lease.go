package registerimport

import (
	"context"
	"sync"
	"time"
)

type leaseUnconfirmed struct{}

func (leaseUnconfirmed) Error() string { return "register import lease is no longer confirmed" }

// AttemptClock schedules the local lease deadline independently of
// the database calls in the progress monitor.
type AttemptClock interface {
	Now() time.Time
	AfterFunc(time.Duration, func()) (stop func())
}

type systemAttemptClock struct{}

func (systemAttemptClock) Now() time.Time { return time.Now() }

func (systemAttemptClock) AfterFunc(after time.Duration, expire func()) func() {
	timer := time.AfterFunc(after, expire)
	return func() { timer.Stop() }
}

type attemptLease struct {
	mu     sync.Mutex
	clock  AttemptClock
	cancel context.CancelCauseFunc
	until  time.Time
	stop   func()
}

func (l *attemptLease) confirm(requestStarted time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.clock.Now()
	until := requestStarted.Add(LeaseDuration)
	if !now.Before(until) || (!l.until.IsZero() && !now.Before(l.until)) {
		l.cancel(leaseUnconfirmed{})
		return
	}
	if l.stop != nil {
		l.stop()
	}

	l.until = until
	l.stop = l.clock.AfterFunc(until.Sub(now), func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.stop != nil && l.until.Equal(until) {
			l.cancel(leaseUnconfirmed{})
		}
	})
}

func (l *attemptLease) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop != nil {
		l.stop()
		l.stop = nil
	}
}
