package execution

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestClock(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	// A night shift crosses midnight and the autumn change of UTC offset.
	start := time.Date(2026, 10, 24, 23, 30, 0, 0, loc)
	now := start.Add(8 * time.Hour)
	var c Clock
	for i, action := range []string{"start", "pause", "resume", "idle", "resume", "finish"} {
		at := start.Add(time.Duration(i) * time.Hour)
		c, err = c.Apply(Change{Action: action, At: at, Reason: "Деталь"}, Terms{}, now)
		require.NoError(t, err)
	}
	require.Equal(t, 3, c.Marks[5].At.Hour())
	hour := time.Hour.Milliseconds()
	require.Equal(t, Totals{WorkMS: 3 * hour, IdleMS: hour, PauseMS: hour}, c.Totals(now))
	for _, tt := range []struct{ give Change }{
		{Change{Action: "correct", At: start.Add(time.Minute), Target: 1, Reason: " "}},
		{Change{Action: "correct", At: start.Add(time.Hour), Target: 1, Reason: "Поздно"}},
		{Change{Action: "correct", At: now.Add(time.Hour), Target: 6, Reason: "Поздно"}},
		{Change{Action: "correct", At: start, Target: 7, Reason: "Нет отметки"}},
		{Change{Action: "start", At: now}}, {Change{Action: "finish", At: now}},
		{Change{Action: "resume", At: now}}, {Change{Action: "void", At: now}},
	} {
		_, err := c.Apply(tt.give, Terms{}, now)
		require.Error(t, err, tt.give)
	}
	changed, err := c.Apply(Change{Action: "correct", At: start.Add(15 * time.Minute), Target: 1, Reason: "Сверка"}, Terms{}, now)
	require.NoError(t, err)
	require.Equal(t, start, c.Marks[0].At)
	require.Equal(t, 3*hour-hour/4, changed.Totals(now).WorkMS)
	void, err := changed.Apply(Change{Action: "void", At: now, Reason: "Ошибка"}, Terms{}, now)
	require.NoError(t, err)
	require.Equal(t, Ready, void.State())
	require.Equal(t, Totals{}, void.Totals(now))
}

func TestEarned(t *testing.T) {
	for _, tt := range []struct {
		give   Terms
		workMS int64
		want   types.MinorUnits
	}{
		{Terms{1, 5000, 1}, 60000, 1},
		{Terms{1, 5000, 1}, 59999, 0},
		{Terms{3, 2500, 1}, 40000, 1},
		{Terms{math.MaxInt64, 10000, 525600}, math.MaxInt64, math.MaxInt64},
		{Terms{60000, 2500, 60}, 1800000, 7500},
		{Terms{60000, 2500, 60}, 2700000, 11250},
		{Terms{60000, 2500, 60}, 9999999, 15000},
		{Terms{60000, 2500, 60}, 0, 0},
	} {
		require.NoError(t, tt.give.Validate())
		require.Equal(t, tt.want, tt.give.Earned(tt.workMS))
	}
	for _, terms := range []Terms{{1, 10001, 1}, {1, -1, 1}, {1, 1, 0}, {1, 1, math.MaxInt}, {}} {
		require.Error(t, terms.Validate())
	}
}

func TestAdditionalSession(t *testing.T) {
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	now := start.Add(6 * time.Hour)
	var c Clock
	for i, action := range []string{"start", "finish", "restart", "idle", "finish"} {
		var err error
		c, err = c.Apply(Change{Action: action, At: start.Add(time.Duration(i) * time.Hour), Reason: "Проверка"}, Terms{}, now)
		require.NoError(t, err)
	}
	require.Equal(t, Totals{WorkMS: (2 * time.Hour).Milliseconds(), IdleMS: time.Hour.Milliseconds()}, c.Totals(now))
	terms := Terms{Basis: 911, PercentBP: 2500, TargetMinutes: 120}
	_, err := c.Apply(Change{Action: "agree", At: now}, terms, now)
	require.Error(t, err)
	c, err = c.Apply(Change{Action: "agree", At: now, Reason: "Договор"}, terms, now)
	require.NoError(t, err)
	require.Equal(t, types.MinorUnits(228), c.Terms.Earned(c.Totals(now).WorkMS))
	c, err = c.Apply(Change{Action: "void", At: now, Reason: "Ошибка"}, Terms{}, now)
	require.NoError(t, err)
	require.Empty(t, c.Terms)
	require.Equal(t, 7, c.Revision)
}
