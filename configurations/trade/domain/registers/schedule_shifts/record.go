// Package schedule_shifts stores daily working intervals and breaks for each
// day of a work schedule's cycle.
package schedule_shifts

import (
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

// Register is the independent editable register of cyclic shift definitions.
var Register = information.New[Record](information.Definition{
	Key: "schedule_shifts", Label: "Смены графиков работы", Table: "reg_schedule_shifts",
	Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true,
})

// Record defines one shift on day DayOfCycle (1..CycleDays) of ScheduleID.
// Overnight shifts are represented by EndTime < StartTime (e.g. 22:00..06:00).
type Record struct {
	information.RecordBase
	ScheduleID id.ID  `db:"schedule_id" json:"scheduleId" meta:"label:График смен,ref:work_schedule" register:"dimension"`
	DayOfCycle string `db:"day_of_cycle" json:"dayOfCycle" meta:"label:День цикла (1..N)" register:"dimension"`
	ShiftNo    string `db:"shift_no" json:"shiftNo" meta:"label:Номер смены" register:"dimension"`
	StartTime  string `db:"start_time" json:"startTime" binding:"required" meta:"label:Начало (ЧЧ:ММ)" register:"resource"`
	EndTime    string `db:"end_time" json:"endTime" binding:"required" meta:"label:Окончание (ЧЧ:ММ)" register:"resource"`
	BreakStart string `db:"break_start" json:"breakStart" meta:"label:Перерыв с (ЧЧ:ММ)" register:"resource"`
	BreakEnd   string `db:"break_end" json:"breakEnd" meta:"label:Перерыв по (ЧЧ:ММ)" register:"resource"`
}

// ParseClock parses "HH:MM" (00:00..24:00) into minutes since midnight.
func ParseClock(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 {
		return 0, false
	}
	if h == 24 && m != 0 {
		return 0, false
	}
	return h*60 + m, true
}

// Validate checks cycle bounds, time formats, and optional break bounds.
func (r *Record) Validate(cycleDays int) error {
	r.DayOfCycle = strings.TrimSpace(r.DayOfCycle)
	r.ShiftNo = strings.TrimSpace(r.ShiftNo)
	r.StartTime = strings.TrimSpace(r.StartTime)
	r.EndTime = strings.TrimSpace(r.EndTime)
	r.BreakStart = strings.TrimSpace(r.BreakStart)
	r.BreakEnd = strings.TrimSpace(r.BreakEnd)

	day, err := strconv.Atoi(r.DayOfCycle)
	if err != nil || day < 1 || (cycleDays > 0 && day > cycleDays) {
		return apperror.NewValidation("День цикла должен быть целым числом от 1 до длины цикла графика").WithDetail("field", "dayOfCycle")
	}
	r.DayOfCycle = strconv.Itoa(day)

	shift, err := strconv.Atoi(r.ShiftNo)
	if err != nil || shift < 1 || shift > 12 {
		return apperror.NewValidation("Номер смены должен быть целым числом от 1 до 12").WithDetail("field", "shiftNo")
	}
	r.ShiftNo = strconv.Itoa(shift)

	startMin, ok := ParseClock(r.StartTime)
	if !ok || startMin >= 24*60 {
		return apperror.NewValidation("Укажите время начала смены в формате ЧЧ:ММ (00:00–23:59)").WithDetail("field", "startTime")
	}
	endMin, ok := ParseClock(r.EndTime)
	if !ok || endMin == startMin {
		return apperror.NewValidation("Укажите время окончания смены в формате ЧЧ:ММ, отличное от начала").WithDetail("field", "endTime")
	}

	if (r.BreakStart == "") != (r.BreakEnd == "") {
		return apperror.NewValidation("Для перерыва укажите оба времени: начало и окончание").WithDetail("field", "breakStart")
	}
	if r.BreakStart != "" {
		bStart, ok1 := ParseClock(r.BreakStart)
		bEnd, ok2 := ParseClock(r.BreakEnd)
		if !ok1 || !ok2 {
			return apperror.NewValidation("Укажите время перерыва в формате ЧЧ:ММ").WithDetail("field", "breakStart")
		}
		// Normalize relative to startMin (supports overnight shifts).
		shiftLen := endMin - startMin
		if shiftLen <= 0 {
			shiftLen += 24 * 60
		}
		relStart := bStart - startMin
		if relStart < 0 {
			relStart += 24 * 60
		}
		relEnd := bEnd - startMin
		if relEnd <= 0 {
			relEnd += 24 * 60
		}
		if relStart <= 0 || relEnd >= shiftLen || relEnd <= relStart {
			return apperror.NewValidation("Перерыв должен находиться строго внутри интервала смены").WithDetail("field", "breakStart")
		}
	}
	return nil
}
