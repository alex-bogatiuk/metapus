// Package diagnostics keeps the HTTP requests the server is serving.
package diagnostics

import (
	"cmp"
	"slices"
	"sync"
	"time"

	domain "github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
)

var _ domain.InFlightProvider = (*InFlightTracker)(nil)

// InFlightTracker holds the requests of one server instance while they run.
type InFlightTracker struct {
	mu       sync.Mutex
	requests map[*domain.InFlightRequest]string // the tenant of each
}

// NewInFlightTracker creates an empty tracker.
func NewInFlightTracker() *InFlightTracker {
	return &InFlightTracker{requests: map[*domain.InFlightRequest]string{}}
}

// Track adds a request of the tenant; the returned function removes it.
func (t *InFlightTracker) Track(tenantID string, request domain.InFlightRequest) func() {
	key := &request
	t.mu.Lock()
	defer t.mu.Unlock()
	t.requests[key] = tenantID
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.requests, key)
	}
}

// ListByTenant lists the running requests of the tenant, the longest first.
func (t *InFlightTracker) ListByTenant(tenantID string, now time.Time) []domain.InFlightRequest {
	t.mu.Lock()
	result := []domain.InFlightRequest{}
	for request, owner := range t.requests {
		if owner == tenantID {
			result = append(result, *request)
		}
	}
	t.mu.Unlock()
	for i := range result {
		result[i].DurationMs = now.Sub(result[i].StartedAt).Milliseconds()
	}
	slices.SortFunc(result, func(a, b domain.InFlightRequest) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.RequestID, b.RequestID))
	})
	return result
}
