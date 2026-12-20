package diagnostics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	domain "github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
)

func TestInFlightTrackerKeepsRunningRequestsByTenant(t *testing.T) {
	t.Parallel()
	tracker := NewInFlightTracker()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	track := func(tenantID, requestID string, ago time.Duration) func() {
		return tracker.Track(tenantID, domain.InFlightRequest{RequestID: requestID, StartedAt: now.Add(-ago)})
	}
	ids := func() []string {
		result := []string{}
		for _, r := range tracker.ListByTenant("a", now) {
			result = append(result, r.RequestID)
		}
		return result
	}
	fast, slow := track("a", "fast", 100*time.Millisecond), track("a", "slow", 2500*time.Millisecond)
	track("b", "other", 5*time.Second)
	require.Equal(t, []string{"slow", "fast"}, ids())
	require.EqualValues(t, 2500, tracker.ListByTenant("a", now)[0].DurationMs)
	slow()
	require.Equal(t, []string{"fast"}, ids())
	fast()
	require.Empty(t, ids())
}
