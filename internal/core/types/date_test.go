package types

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	require.NoError(t, err)
	return loc
}

func TestDateOfIsTheDayInTheZone(t *testing.T) {
	t.Parallel()
	moscow, newYork := zone(t, "Europe/Moscow"), zone(t, "America/New_York")
	midnight := time.Date(2026, 12, 1, 0, 0, 0, 0, moscow)
	require.Equal(t, "2026-12-01", DateOf(midnight, moscow).String())
	require.Equal(t, "2026-11-30", DateOf(midnight, time.UTC).String())
	require.Equal(t, "2026-11-30", DateOf(midnight, newYork).String())
	require.True(t, DateOf(time.Time{}, moscow).IsZero())
}

func TestDateBoundsAMonthInTheZone(t *testing.T) {
	t.Parallel()
	newYork := zone(t, "America/New_York")
	day := NewDate(2026, 12, 31)
	require.Equal(t, NewDate(2026, 12, 1), day.MonthStart())
	require.Equal(t, NewDate(2027, 1, 1), day.NextMonthStart())
	require.Equal(t, NewDate(2027, 1, 1), day.AddDays(1))
	// March 2026 has the change to summer time: an hour less than 31 days.
	march := NewDate(2026, 3, 15)
	require.Equal(t, 31*24*time.Hour-time.Hour, march.NextMonthStart().Start(newYork).Sub(march.MonthStart().Start(newYork)))
}

func TestDateOrders(t *testing.T) {
	t.Parallel()
	a, b := NewDate(2026, 9, 30), NewDate(2026, 10, 1)
	require.True(t, a.Before(b))
	require.True(t, b.After(a))
	require.Zero(t, a.Compare(NewDate(2026, 9, 30)))
	require.True(t, Date{}.Before(a))
	require.Less(t, a.String(), b.String())
}

func TestDateReadsAndWritesOnlyADay(t *testing.T) {
	t.Parallel()
	var got struct {
		Day  Date  `json:"day"`
		Till *Date `json:"till"`
	}
	require.NoError(t, json.Unmarshal([]byte(`{"day":"2026-12-31","till":null}`), &got))
	require.Equal(t, NewDate(2026, 12, 31), got.Day)
	require.Nil(t, got.Till)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, `{"day":"2026-12-31","till":null}`, string(raw))

	for _, text := range []string{"2026-12-30T21:00:00Z", "31.12.2026", "2026-02-30", "0000-01-01"} {
		_, err := ParseDate(text)
		require.Error(t, err, text)
	}
}

func TestDateStoresADay(t *testing.T) {
	t.Parallel()
	value, err := NewDate(2026, 12, 31).Value()
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), value)
	empty, err := Date{}.Value()
	require.NoError(t, err)
	require.Nil(t, empty)

	var d Date
	require.NoError(t, d.Scan(value))
	require.Equal(t, NewDate(2026, 12, 31), d)
	require.NoError(t, d.Scan(nil))
	require.True(t, d.IsZero())
	require.Error(t, d.Scan(int64(1)))
}
