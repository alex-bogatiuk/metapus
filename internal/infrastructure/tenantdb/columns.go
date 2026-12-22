package tenantdb

import (
	"context"
	"errors"
	"sync"
)

// Column describes a physical column, independent of cursor direction or NULL ordering.
type Column struct {
	Type     string
	Nullable bool
}

type columnKey struct{ relation, field string }
type pendingColumn struct {
	ready chan struct{}
	value Column
	err   error
}

// Columns belongs to one pool with a fixed search path and schema version.
// A rejected/replaced pool never transfers its entries to its successor.
type Columns struct {
	entries sync.Map // columnKey -> *pendingColumn
}

// Lookup coalesces cold reads. A cancelled caller can leave independently.
// Failed reads are evicted before waking waiters.
func (c *Columns) Lookup(ctx context.Context, relation, field string, load func() (Column, error)) (Column, error) {
	key := columnKey{relation, field}
	for {
		if err := ctx.Err(); err != nil {
			return Column{}, err
		}
		entry, ok := c.entries.Load(key)
		if !ok {
			candidate := &pendingColumn{ready: make(chan struct{})}
			entry, ok = c.entries.LoadOrStore(key, candidate)
			if !ok {
				candidate.value, candidate.err = load()
				if candidate.err == nil {
					candidate.err = ctx.Err()
				}
				if candidate.err != nil {
					c.entries.Delete(key)
				}
				close(candidate.ready)
				return candidate.value, candidate.err
			}
		}
		pending := entry.(*pendingColumn)
		select {
		case <-ctx.Done():
			return Column{}, ctx.Err()
		case <-pending.ready:
			if errors.Is(pending.err, context.Canceled) || errors.Is(pending.err, context.DeadlineExceeded) {
				continue
			}
			return pending.value, pending.err
		}
	}
}
