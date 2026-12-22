package filter

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A day in a filter is that day; a moment is the tenant's day it falls on.
func TestDayBoundsOfADayAndAMoment(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ value, zone, start, end string }{
		{"2026-12-31", "Europe/Moscow", "2026-12-31 00:00:00 Europe/Moscow", "2027-01-01 00:00:00 Europe/Moscow"},
		{"2026-12-30T21:00:00Z", "Europe/Moscow", "2026-12-31 00:00:00 Europe/Moscow", "2027-01-01 00:00:00 Europe/Moscow"},
		{"2026-12-31T00:00:00Z", "America/New_York", "2026-12-30 00:00:00 America/New_York", "2026-12-31 00:00:00 America/New_York"},
		{"2026-12-30T21:00:00Z", "", "2026-12-30 00:00:00", "2026-12-31 00:00:00"},
	} {
		start, end, err := dayBounds(tt.value, tt.zone)
		require.NoError(t, err)
		require.Equal(t, tt.start, start)
		require.Equal(t, tt.end, end)
	}
	_, _, err := dayBounds("31.12.2026", "Europe/Moscow")
	require.Error(t, err)
}
