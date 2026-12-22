package automation

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

// A template writes a moment in the tenant's time zone and leaves a calendar
// day as it is. The parsed template is shared, the time zone is not.
func TestTemplatesWriteDatesInTheTenantsZone(t *testing.T) {
	t.Parallel()
	moscow, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	type zoneKey struct{}
	engine, err := NewEngine(nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	engine.SetLocation(func(ctx context.Context) *time.Location {
		loc, _ := ctx.Value(zoneKey{}).(*time.Location)
		return loc
	})
	inMoscow := context.WithValue(t.Context(), zoneKey{}, moscow)
	midnight := time.Date(2026, 11, 30, 21, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		value                          any
		wantMoscow, wantUTC, wantClock string
	}{
		{midnight, "01.12.2026", "30.11.2026", "01.12.2026 00:00"},
		{midnight.Format(time.RFC3339), "01.12.2026", "30.11.2026", "01.12.2026 00:00"},
		{types.NewDate(2026, 12, 31), "31.12.2026", "31.12.2026", "31.12.2026 00:00"},
		{"2026-12-31", "31.12.2026", "31.12.2026", "31.12.2026 00:00"},
		{"скоро", "скоро", "скоро", "скоро"},
	} {
		data := map[string]any{"at": tt.value}
		got, err := engine.RenderTemplate(inMoscow, "{{ date .at }}", data)
		require.NoError(t, err)
		require.Equal(t, tt.wantMoscow, got)
		got, err = engine.RenderTemplate(t.Context(), "{{ date .at }}", data)
		require.NoError(t, err)
		require.Equal(t, tt.wantUTC, got)
		got, err = engine.RenderTemplate(inMoscow, "{{ datetime .at }}", data)
		require.NoError(t, err)
		require.Equal(t, tt.wantClock, got)
	}
}
