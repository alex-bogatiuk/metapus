package numerator

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	corenumerator "github.com/alex-bogatiuk/metapus/internal/core/numerator"
)

type zoneRow string

func (z zoneRow) Scan(dest ...any) error {
	*dest[0].(*string) = string(z)
	return nil
}

// zoneQuerier answers a query without arguments with the tenant's time zone.
type zoneQuerier struct {
	mockQuerier
	zone  string
	reads int
}

func (q *zoneQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if len(args) == 0 {
		q.reads++
		return zoneRow(q.zone)
	}
	return q.mockQuerier.QueryRow(ctx, sql, args...)
}

// The year of a number is the document's year in the tenant's time zone.
func TestGetNextNumberTakesTheYearOfTheTenant(t *testing.T) {
	newYearInMoscow := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	for zone, want := range map[string]string{
		"Europe/Moscow": "TEST-2027-00001", "UTC": "TEST-2026-00001", "America/New_York": "TEST-2026-00001",
	} {
		q := &zoneQuerier{zone: zone}
		number, err := newTestService(q).GetNextNumber(t.Context(), corenumerator.DefaultConfig("TEST"), newYearInMoscow)
		require.NoError(t, err)
		require.Equal(t, want, number, zone)
		require.Equal(t, 1, q.reads)
	}
	q := &zoneQuerier{zone: "Europe/Moscow"}
	number, err := newTestService(q).GetNextNumber(t.Context(), corenumerator.DefaultConfig("TEST"), time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.Equal(t, "TEST-2026-00001", number)
	require.Zero(t, q.reads, "in the middle of a year the zone does not matter")
}
