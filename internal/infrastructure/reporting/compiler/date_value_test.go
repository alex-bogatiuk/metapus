package compiler

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

// A report names a DATE column's day and a TIMESTAMPTZ column's moment, so the
// reader does not shift the day by a time zone.
func TestReportValuesKeepDaysAndMoments(t *testing.T) {
	t.Parallel()
	midnight := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	require.Equal(t, "2026-12-31", normalizeValue(midnight, pgtype.DateOID))
	require.Equal(t, "2026-12-31T00:00:00Z", normalizeValue(midnight, pgtype.TimestamptzOID))
}
