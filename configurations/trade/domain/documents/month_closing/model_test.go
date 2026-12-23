package month_closing

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

func TestTheClosingClosesTheCalendarMonthOfItsDate(t *testing.T) {
	t.Parallel()
	moscow := time.FixedZone("MSK", 3*3600)
	// Midnight of 1 February in Moscow is still January in UTC.
	closing := MonthClosing{Document: entity.Document{Date: time.Date(2026, 1, 31, 21, 0, 0, 0, time.UTC)}}
	from, to := closing.SequencePeriod(moscow)
	require.Equal(t, time.Date(2026, 2, 1, 0, 0, 0, 0, moscow), from)
	require.Equal(t, time.Date(2026, 3, 1, 0, 0, 0, 0, moscow), to)
	from, _ = closing.SequencePeriod(time.UTC)
	require.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), from)
	require.NoError(t, Definition.Validate())
}
