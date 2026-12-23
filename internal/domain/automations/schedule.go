package automations

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

const (
	_cronPrefix      = "cron:"
	_maxEveryDays    = 365
	_maxEveryMinutes = 24 * 60
	// _scheduleHorizonYears is how far ahead a run is looked for: a schedule whose
	// days never meet has none.
	_scheduleHorizonYears = 5
)

// errDayRepeat is a repeat within the day of a schedule that names no single
// first run, or ends before it.
var errDayRepeat = errors.New("a repeat within the day needs one first run before its end")

// SchedulePeriod says what cron has no words for, like ДатаНачала, ДатаКонца,
// ПериодПовтораДней and ПериодПовтораВТечениеДня of a 1C job schedule.
type SchedulePeriod struct {
	// StartDate and EndDate are the first and the last day of runs.
	StartDate *types.Date `json:"startDate,omitempty"`
	EndDate   *types.Date `json:"endDate,omitempty"`
	// EveryDays runs on every n-th day counted from StartDate; 1 is every day.
	EveryDays int `json:"everyDays"`
	// DayRepeat repeats the run cron names until a time of the same day.
	DayRepeat *DayRepeat `json:"dayRepeat,omitempty"`
}

// DayRepeat is a run every EveryMinutes from the time of the cron expression
// up to Until, inclusive.
type DayRepeat struct {
	EveryMinutes int `json:"everyMinutes"`
	// Until is a time of the day, HH:MM:SS.
	Until string `json:"until"`
}

// until is Until counted from the start of the day.
func (r *DayRepeat) until() (time.Duration, error) {
	clock, err := time.Parse(time.TimeOnly, r.Until)
	if err != nil {
		return 0, fmt.Errorf("end of the repeat within the day: %w", err)
	}
	return clock.Sub(clock.Truncate(24 * time.Hour)), nil
}

// Validate checks the period by itself.
func (p *SchedulePeriod) Validate(context.Context) error {
	switch {
	case p.EveryDays < 0 || p.EveryDays > _maxEveryDays:
		return apperror.NewValidation("Повтор задаётся в днях, от 1 до 365").WithDetail("field", "schedulePeriod")
	case p.EveryDays > 1 && p.StartDate == nil:
		return apperror.NewValidation("Укажите дату начала: от неё отсчитываются дни повтора").WithDetail("field", "schedulePeriod")
	case p.StartDate != nil && p.EndDate != nil && p.EndDate.Before(*p.StartDate):
		return apperror.NewValidation("Дата окончания раньше даты начала").WithDetail("field", "schedulePeriod")
	}
	if p.DayRepeat == nil {
		return nil
	}
	if p.DayRepeat.EveryMinutes < 1 || p.DayRepeat.EveryMinutes > _maxEveryMinutes {
		return apperror.NewValidation("Повтор в течение дня задаётся в минутах, от 1 до 1440").WithDetail("field", "schedulePeriod")
	}
	if _, err := p.DayRepeat.until(); err != nil {
		return apperror.NewValidation("Время окончания повтора задаётся как ЧЧ:ММ:СС").WithCause(err).WithDetail("field", "schedulePeriod")
	}
	return nil
}

// normalizeSchedulePeriod drops the period of a rule without a schedule and a
// period that limits nothing.
func normalizeSchedulePeriod(trigger TriggerType, p *SchedulePeriod) *SchedulePeriod {
	if trigger != TriggerScheduled || p == nil {
		return nil
	}
	normalized := *p
	if normalized.EveryDays == 0 {
		normalized.EveryDays = 1
	}
	if normalized == (SchedulePeriod{EveryDays: 1}) {
		return nil
	}
	return &normalized
}

// Calendar is the schedule of a scheduled rule. Its hours and days are the
// location's, unless the cron expression names its own zone (CRON_TZ).
func (r *Rule) Calendar(location *time.Location) (Schedule, error) {
	return newCalendar(r.EventType, r.SchedulePeriod, location)
}

func validateSchedule(ctx context.Context, eventType string, period *SchedulePeriod) error {
	if !strings.HasPrefix(eventType, _cronPrefix) {
		return apperror.NewValidation("scheduled trigger event_type must start with 'cron:'").
			WithDetail("field", "eventType")
	}
	// Without a start the days are looked for from any date: an ended rule may
	// still be edited.
	from, limits := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), SchedulePeriod{}
	if period != nil {
		if err := period.Validate(ctx); err != nil {
			return err
		}
		limits.DayRepeat = period.DayRepeat
		if period.StartDate != nil {
			from, limits = period.StartDate.Start(time.UTC), *period
		}
	}
	calendar, err := newCalendar(eventType, &limits, time.UTC)
	if errors.Is(err, errDayRepeat) {
		return apperror.NewValidation("Для повтора в течение дня укажите одно время начала, раньше времени окончания").WithCause(err).WithDetail("field", "schedulePeriod")
	}
	if err != nil {
		return apperror.NewValidation("invalid cron expression").WithCause(err).WithDetail("field", "eventType")
	}
	if calendar.Next(from.Add(-time.Second)).IsZero() {
		return apperror.NewValidation("По этому расписанию правило ни разу не сработает").WithDetail("field", "eventType")
	}
	return nil
}

// calendar is a cron schedule within a period. A day must suit both the day of
// the month and the weekday, where cron alone takes either of them.
type calendar struct {
	spec   *cron.SpecSchedule
	period SchedulePeriod
	// first and until bound the runs of a day that repeats, step apart; a zero
	// step leaves the time to cron.
	first, until, step time.Duration
}

func newCalendar(eventType string, period *SchedulePeriod, location *time.Location) (Schedule, error) {
	parser := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(strings.TrimPrefix(eventType, _cronPrefix))
	if err != nil {
		return nil, err
	}
	spec, ok := schedule.(*cron.SpecSchedule)
	if !ok {
		return nil, errors.New("not a calendar schedule")
	}
	// The parser leaves time.Local in an expression without a zone.
	if spec.Location == time.Local {
		spec.Location = location
	}
	c := calendar{spec: spec}
	if period == nil {
		return c, nil
	}
	c.period = *period
	if period.DayRepeat == nil {
		return c, nil
	}
	hour, minute, second := only(spec.Hour), only(spec.Minute), only(spec.Second)
	c.first = time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute + time.Duration(second)*time.Second
	c.step = time.Duration(period.DayRepeat.EveryMinutes) * time.Minute
	if c.until, err = period.DayRepeat.until(); err != nil {
		return nil, err
	}
	if min(hour, minute, second) < 0 || c.until <= c.first || c.step <= 0 {
		return nil, errDayRepeat
	}
	return c, nil
}

// only is the single value of a cron field, -1 when it has several.
func only(field uint64) int {
	if bits.OnesCount64(field) != 1 {
		return -1
	}
	return bits.TrailingZeros64(field)
}

// Next is the first run after t, the zero time when there is none.
func (c calendar) Next(t time.Time) time.Time {
	origin, zone := t.Location(), c.spec.Location
	if c.period.StartDate != nil {
		if start := c.period.StartDate.Start(zone); t.Before(start) {
			t = start.Add(-time.Second)
		}
	}
	horizon := t.AddDate(_scheduleHorizonYears, 0, 0)
	if c.step > 0 {
		next := c.nextRepeated(t, horizon)
		if next.IsZero() {
			return next
		}
		return next.In(origin)
	}
	for {
		next := c.spec.Next(t)
		if next.IsZero() || next.After(horizon) {
			return time.Time{}
		}
		day := types.DateOf(next, zone)
		if c.period.EndDate != nil && day.After(*c.period.EndDate) {
			return time.Time{}
		}
		if c.runsOn(day) {
			return next.In(origin)
		}
		t = day.AddDays(1).Start(zone).Add(-time.Second)
	}
}

// nextRepeated is Next of a day that repeats. Runs are counted by the clock on
// the wall: a time the clock skips has no run, a time it shows twice has one.
func (c calendar) nextRepeated(t, horizon time.Time) time.Time {
	zone := c.spec.Location
	last := types.DateOf(horizon, zone)
	if c.period.EndDate != nil && c.period.EndDate.Before(last) {
		last = *c.period.EndDate
	}
	for day := types.DateOf(t, zone); !day.After(last); day = day.AddDays(1) {
		if !c.runsOn(day) {
			continue
		}
		for clock := c.first; clock <= c.until; clock += c.step {
			wall := day.Start(time.UTC).Add(clock)
			run := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, zone)
			if run.After(t) && run.Hour() == wall.Hour() && run.Minute() == wall.Minute() {
				return run
			}
		}
	}
	return time.Time{}
}

func (c calendar) runsOn(day types.Date) bool {
	date := day.Start(time.UTC)
	if c.spec.Month&(1<<uint(date.Month())) == 0 || c.spec.Dom&(1<<uint(date.Day())) == 0 || c.spec.Dow&(1<<uint(date.Weekday())) == 0 {
		return false
	}
	if c.period.EveryDays <= 1 || c.period.StartDate == nil {
		return true
	}
	days := int(date.Sub(c.period.StartDate.Start(time.UTC)) / (24 * time.Hour))
	return days%c.period.EveryDays == 0
}
