package automations

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

func day(month time.Month, d int) *types.Date {
	date := types.NewDate(2026, month, d)
	return &date
}

func TestCalendarKeepsToItsPeriod(t *testing.T) {
	moscow, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		expression string
		period     *SchedulePeriod
		want       []string
	}{
		"every day":             {"0 0 9 * * *", nil, []string{"2026-12-24T09:00:00", "2026-12-25T09:00:00", "2026-12-26T09:00:00"}},
		"start and end":         {"0 0 0 * * *", &SchedulePeriod{StartDate: day(12, 30), EndDate: day(12, 31)}, []string{"2026-12-30T00:00:00", "2026-12-31T00:00:00"}},
		"every third day":       {"0 30 8,20 * * *", &SchedulePeriod{StartDate: day(12, 20), EveryDays: 3}, []string{"2026-12-23T20:30:00", "2026-12-26T08:30:00", "2026-12-26T20:30:00"}},
		"every second Monday":   {"0 0 9 * * 1", &SchedulePeriod{StartDate: day(12, 21), EveryDays: 14}, []string{"2027-01-04T09:00:00", "2027-01-18T09:00:00", "2027-02-01T09:00:00"}},
		"the first, if Friday":  {"0 0 9 1 * 5", nil, []string{"2027-01-01T09:00:00", "2027-10-01T09:00:00", "2028-09-01T09:00:00"}},
		"ended":                 {"0 0 9 * * *", &SchedulePeriod{EndDate: day(12, 22)}, nil},
		"days that never match": {"0 0 9 * * 2", &SchedulePeriod{StartDate: day(12, 21), EveryDays: 7}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			rule := Rule{EventType: "cron:" + tc.expression, SchedulePeriod: tc.period}
			calendar, err := rule.Calendar(moscow)
			require.NoError(t, err)
			var got []string
			for at := time.Date(2026, 12, 23, 12, 0, 0, 0, moscow).UTC(); len(got) < 3; {
				if at = calendar.Next(at); at.IsZero() {
					break
				}
				got = append(got, at.In(moscow).Format("2006-01-02T15:04:05"))
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestCalendarAtTheClockChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	calendar, err := (&Rule{EventType: "cron:0 30 2 * * *"}).Calendar(berlin)
	require.NoError(t, err)
	// 29 March has no 02:30; 25 October has it twice.
	require.Equal(t, time.Date(2026, 3, 30, 0, 30, 0, 0, time.UTC), calendar.Next(time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)))
	first := calendar.Next(time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC))
	require.Equal(t, time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC), first)
	require.Equal(t, time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC), calendar.Next(first))
}

func TestSchedulePeriodOfARequest(t *testing.T) {
	for name, tc := range map[string]struct {
		expression string
		period     *SchedulePeriod
		field      string
	}{
		"limits":                 {"0 0 9 * * *", &SchedulePeriod{StartDate: day(12, 1), EndDate: day(12, 31), EveryDays: 2}, ""},
		"ended rule is editable": {"0 0 9 * * *", &SchedulePeriod{EndDate: day(1, 1)}, ""},
		"step without a start":   {"0 0 9 * * *", &SchedulePeriod{EveryDays: 2}, "schedulePeriod"},
		"end before start":       {"0 0 9 * * *", &SchedulePeriod{StartDate: day(12, 2), EndDate: day(12, 1)}, "schedulePeriod"},
		"negative step":          {"0 0 9 * * *", &SchedulePeriod{EveryDays: -1}, "schedulePeriod"},
		"never runs":             {"0 0 9 * * 2", &SchedulePeriod{StartDate: day(12, 21), EveryDays: 7}, "eventType"},
		"no such date":           {"0 0 9 30 2 *", nil, "eventType"},
		"repeat within the day":  {"0 30 9 * * *", &SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 90, Until: "18:00:00"}}, ""},
		"repeat without a step":  {"0 30 9 * * *", &SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 0, Until: "18:00:00"}}, "schedulePeriod"},
		"repeat with a bad end":  {"0 30 9 * * *", &SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 30, Until: "18:00"}}, "schedulePeriod"},
		"repeat ends too early":  {"0 30 9 * * *", &SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 30, Until: "09:30:00"}}, "schedulePeriod"},
		"repeat of several runs": {"0 0 9,12 * * *", &SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 30, Until: "18:00:00"}}, "schedulePeriod"},
		"repeat on no day":       {"0 0 9 30 2 *", &SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 30, Until: "18:00:00"}}, "eventType"},
	} {
		t.Run(name, func(t *testing.T) {
			create := CreateRuleRequest{RuleSettings: RuleSettings{Name: "Rule", TriggerType: TriggerScheduled, EventType: "cron:" + tc.expression, ReactionType: ReactionNotify, SchedulePeriod: tc.period}}
			update := UpdateRuleRequest{RuleSettings: RuleSettings{Name: "Rule", TriggerType: TriggerScheduled, EventType: "cron:" + tc.expression, ReactionType: ReactionNotify, SchedulePeriod: tc.period}, Version: 1}
			for _, err := range []error{create.Validate(t.Context()), update.Validate(t.Context())} {
				if tc.field == "" {
					require.NoError(t, err)
					continue
				}
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok)
				require.Equal(t, tc.field, appErr.Details["field"])
			}
		})
	}
	document := CreateRuleRequest{RuleSettings: RuleSettings{TriggerType: TriggerEntityEvent, SchedulePeriod: &SchedulePeriod{EndDate: day(12, 31)}}}
	document.Normalize()
	require.Nil(t, document.SchedulePeriod, "only a schedule has a period")
	unlimited := UpdateRuleRequest{RuleSettings: RuleSettings{TriggerType: TriggerScheduled, SchedulePeriod: &SchedulePeriod{}}}
	unlimited.Normalize()
	require.Nil(t, unlimited.SchedulePeriod)
	dated := UpdateRuleRequest{RuleSettings: RuleSettings{TriggerType: TriggerScheduled, SchedulePeriod: &SchedulePeriod{EndDate: day(12, 31)}}}
	dated.Normalize()
	require.Equal(t, &SchedulePeriod{EndDate: day(12, 31), EveryDays: 1}, dated.SchedulePeriod)
}

func TestLatestDueOfAnEndedSchedule(t *testing.T) {
	calendar, err := (&Rule{EventType: "cron:0 0 9 * * *", SchedulePeriod: &SchedulePeriod{StartDate: day(12, 1), EndDate: day(12, 7), EveryDays: 2}}).Calendar(time.UTC)
	require.NoError(t, err)
	at := func(d int) time.Time { return time.Date(2026, 12, d, 9, 0, 0, 0, time.UTC) }
	for _, now := range []time.Time{at(7), at(8), at(31), at(31).AddDate(3, 0, 0)} {
		require.Equal(t, at(7), LatestDue(calendar, at(1), now))
	}
}

func TestDayRepeatKeepsToItsWindow(t *testing.T) {
	moscow, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		expression string
		period     SchedulePeriod
		from       time.Time
		want       []string
	}{
		"half an hour to the end": {"0 0 17 * * *", SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 30, Until: "18:00:00"}},
			time.Date(2026, 12, 23, 12, 0, 0, 0, moscow), []string{"23 17:00:00", "23 17:30:00", "23 18:00:00", "24 17:00:00"}},
		"ninety minutes from 9:30": {"15 30 9 * * *", SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 90, Until: "13:00:00"}},
			time.Date(2026, 12, 23, 10, 0, 0, 0, moscow), []string{"23 11:00:15", "23 12:30:15", "24 09:30:15", "24 11:00:15"}},
		"with days and a start": {"0 0 9 * 12 1-5", SchedulePeriod{StartDate: day(12, 24), EndDate: day(12, 28), EveryDays: 2, DayRepeat: &DayRepeat{EveryMinutes: 600, Until: "20:00:00"}},
			time.Date(2026, 12, 1, 0, 0, 0, 0, moscow), []string{"24 09:00:00", "24 19:00:00", "28 09:00:00", "28 19:00:00"}},
	} {
		t.Run(name, func(t *testing.T) {
			calendar, err := (&Rule{EventType: "cron:" + tc.expression, SchedulePeriod: &tc.period}).Calendar(moscow)
			require.NoError(t, err)
			var got []string
			for at := tc.from.UTC(); len(got) < 4; {
				at = calendar.Next(at)
				require.False(t, at.IsZero())
				got = append(got, at.In(moscow).Format("02 15:04:05"))
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestDayRepeatAtTheClockChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	calendar, err := (&Rule{EventType: "cron:0 0 1 * * *", SchedulePeriod: &SchedulePeriod{DayRepeat: &DayRepeat{EveryMinutes: 60, Until: "04:00:00"}}}).Calendar(berlin)
	require.NoError(t, err)
	for date, want := range map[types.Date][]string{
		*day(3, 29):  {"01:00", "03:00", "04:00"},
		*day(10, 25): {"01:00", "02:00", "03:00", "04:00"},
	} {
		var got []string
		for at := calendar.Next(date.Start(berlin)); types.DateOf(at, berlin) == date; at = calendar.Next(at) {
			got = append(got, at.In(berlin).Format("15:04"))
		}
		require.Equal(t, want, got)
	}
}
