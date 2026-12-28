package scheduling

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_exceptions"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func date(y int, m time.Month, d int) types.Date {
	return types.DateOf(time.Date(y, m, d, 0, 0, 0, 0, time.UTC), time.UTC)
}

func TestWorkingWindowsAndExceptions(t *testing.T) {
	t.Parallel()
	moscow, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)

	// 2/2 shift schedule anchored on 2026-01-05 (days 1 & 2 work 09:00-18:00 with 13:00-14:00 break, days 3 & 4 off).
	sched2x2 := &ScheduleSpec{
		ID: id.New(), CycleDays: 4, AnchorDate: date(2026, 1, 5),
	}
	shifts2x2 := []ShiftSpec{
		{DayOfCycle: 1, StartTime: "09:00", EndTime: "18:00", BreakStart: "13:00", BreakEnd: "14:00"},
		{DayOfCycle: 2, StartTime: "09:00", EndTime: "18:00", BreakStart: "13:00", BreakEnd: "14:00"},
	}

	tests := []struct {
		name  string
		check func(t *testing.T)
	}{
		{
			name: "2x2 shift with lunch break in Moscow TZ excludes break and off days",
			check: func(t *testing.T) {
				from := time.Date(2026, 1, 5, 0, 0, 0, 0, moscow)
				to := time.Date(2026, 1, 9, 0, 0, 0, 0, moscow)
				ws := WorkingWindows(from, to, moscow, sched2x2, shifts2x2, nil, nil)
				require.Len(t, ws, 4) // Mon AM/PM + Tue AM/PM; Wed/Thu off
				require.True(t, CoveredByWindows(
					time.Date(2026, 1, 5, 9, 0, 0, 0, moscow),
					time.Date(2026, 1, 5, 13, 0, 0, 0, moscow),
					ws,
				))
				// Overlaps lunch break 13:00-14:00 -> NOT covered.
				require.False(t, CoveredByWindows(
					time.Date(2026, 1, 5, 12, 30, 0, 0, moscow),
					time.Date(2026, 1, 5, 14, 30, 0, 0, moscow),
					ws,
				))
				// Day 3 (Jan 7) is off -> NOT covered.
				require.False(t, CoveredByWindows(
					time.Date(2026, 1, 7, 10, 0, 0, 0, moscow),
					time.Date(2026, 1, 7, 11, 0, 0, 0, moscow),
					ws,
				))
			},
		},
		{
			name: "resource exception overrides schedule exception and extra_break cuts window",
			check: func(t *testing.T) {
				from := time.Date(2026, 1, 5, 0, 0, 0, 0, moscow)
				to := time.Date(2026, 1, 8, 0, 0, 0, 0, moscow)
				schedEx := []ExceptionSpec{
					{WorkDate: date(2026, 1, 5), Kind: schedule_exceptions.KindDayOff, Reason: "Праздник"},
					{WorkDate: date(2026, 1, 6), Kind: schedule_exceptions.KindWorking, StartTime: "10:00", EndTime: "16:00"},
				}
				resEx := []ExceptionSpec{
					// Resource explicitly works on holiday Jan 5!
					{WorkDate: date(2026, 1, 5), Kind: schedule_exceptions.KindWorking, StartTime: "10:00", EndTime: "14:00"},
					// Resource has maintenance break on Jan 6 12:00-13:00 on top of schedule working override!
					{WorkDate: date(2026, 1, 6), Kind: schedule_exceptions.KindExtraBreak, StartTime: "12:00", EndTime: "13:00"},
				}
				ws := WorkingWindows(from, to, moscow, sched2x2, shifts2x2, schedEx, resEx)
				require.True(t, CoveredByWindows(
					time.Date(2026, 1, 5, 10, 0, 0, 0, moscow),
					time.Date(2026, 1, 5, 14, 0, 0, 0, moscow),
					ws,
				))
				require.False(t, CoveredByWindows(
					time.Date(2026, 1, 6, 11, 30, 0, 0, moscow),
					time.Date(2026, 1, 6, 12, 30, 0, 0, moscow),
					ws,
				))
				require.True(t, CoveredByWindows(
					time.Date(2026, 1, 6, 13, 0, 0, 0, moscow),
					time.Date(2026, 1, 6, 16, 0, 0, 0, moscow),
					ws,
				))
			},
		},
		{
			name: "overnight shift crosses midnight cleanly",
			check: func(t *testing.T) {
				schedNight := &ScheduleSpec{ID: id.New(), CycleDays: 1, AnchorDate: date(2026, 1, 5)}
				shiftsNight := []ShiftSpec{{DayOfCycle: 1, StartTime: "22:00", EndTime: "06:00"}}
				from := time.Date(2026, 1, 6, 0, 0, 0, 0, moscow)
				to := time.Date(2026, 1, 6, 12, 0, 0, 0, moscow)
				ws := WorkingWindows(from, to, moscow, schedNight, shiftsNight, nil, nil)
				require.True(t, CoveredByWindows(
					time.Date(2026, 1, 6, 1, 0, 0, 0, moscow),
					time.Date(2026, 1, 6, 5, 30, 0, 0, moscow),
					ws,
				))
				require.False(t, CoveredByWindows(
					time.Date(2026, 1, 6, 5, 30, 0, 0, moscow),
					time.Date(2026, 1, 6, 6, 30, 0, 0, moscow),
					ws,
				))
			},
		},
		{
			name: "DST transition in Europe/Berlin keeps local wall clock hours",
			check: func(t *testing.T) {
				// 2026-03-29 is spring-forward in Europe/Berlin (02:00 -> 03:00, UTC+1 -> UTC+2).
				sched := &ScheduleSpec{ID: id.New(), CycleDays: 1, AnchorDate: date(2026, 3, 28)}
				shifts := []ShiftSpec{{DayOfCycle: 1, StartTime: "09:00", EndTime: "12:00"}}
				from := time.Date(2026, 3, 28, 0, 0, 0, 0, berlin)
				to := time.Date(2026, 3, 30, 0, 0, 0, 0, berlin)
				ws := WorkingWindows(from, to, berlin, sched, shifts, nil, nil)
				require.Len(t, ws, 2)
				// Mar 28 09:00 CET = 08:00 UTC; Mar 29 09:00 CEST = 07:00 UTC!
				require.Equal(t, time.Date(2026, 3, 28, 8, 0, 0, 0, time.UTC), ws[0].StartsAt)
				require.Equal(t, time.Date(2026, 3, 29, 7, 0, 0, 0, time.UTC), ws[1].StartsAt)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, tt.check)
	}
}

func TestCapacityAndCommonFreeWindows(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	at := func(hours int) time.Time { return base.Add(time.Duration(hours) * time.Hour) }

	// Capacity 2: two overlapping 1-unit slots fit; third conflicts; adjacent [9,11) and [11,13) do NOT conflict.
	existing := []OccupiedSlot{
		{BookingID: id.New(), StartsAt: at(0), EndsAt: at(2), Units: 1},
		{BookingID: id.New(), StartsAt: at(1), EndsAt: at(3), Units: 1},
	}
	require.Nil(t, CheckCapacity(2, existing, []OccupiedSlot{{StartsAt: at(2), EndsAt: at(4), Units: 1}}))
	conflict := CheckCapacity(2, existing, []OccupiedSlot{{StartsAt: at(1), EndsAt: at(2), Units: 1}})
	require.NotNil(t, conflict)
	require.Equal(t, 3, conflict.Used)
	require.Equal(t, at(1), conflict.StartsAt)
	require.Equal(t, at(2), conflict.EndsAt)

	// Common free windows across two resources:
	// R1 working 09:00-17:00, busy 10:00-12:00 -> free [09-10, 12-17]
	// R2 working 09:00-17:00, busy 13:00-15:00 -> free [09-13, 15-17]
	// Intersection (minDuration 90m): only [15:00-17:00]!
	wFull := []Window{{StartsAt: at(0), EndsAt: at(8)}}
	free1 := FreeWindows(wFull, 1, []OccupiedSlot{{StartsAt: at(1), EndsAt: at(3), Units: 1}}, 0)
	free2 := FreeWindows(wFull, 1, []OccupiedSlot{{StartsAt: at(4), EndsAt: at(6), Units: 1}}, 0)
	common := IntersectFreeWindows([][]FreeWindow{free1, free2}, 90*time.Minute)
	require.Len(t, common, 1)
	require.Equal(t, at(6), common[0].StartsAt)
	require.Equal(t, at(8), common[0].EndsAt)
}

func TestHasValidQualification(t *testing.T) {
	t.Parallel()
	q1, q2 := id.New(), id.New()
	exp := date(2026, 6, 30)
	grants := []QualificationGrant{
		{QualificationID: q1, Level: 3, ValidUntil: &exp},
		{QualificationID: q2, Level: 2, ValidUntil: nil},
	}
	require.True(t, HasValidQualification(grants, q1, date(2026, 6, 30), date(2026, 6, 30)))
	require.False(t, HasValidQualification(grants, q1, date(2026, 6, 30), date(2026, 7, 1)))
	require.True(t, HasValidQualification(grants, q2, date(2028, 1, 1), date(2028, 1, 2)))
}
