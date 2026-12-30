// Package schedule_exceptions stores calendar overrides (holidays, vacations,
// sick leave, maintenance downtime, shortened/extra shifts) for a work schedule
// or a specific resource.
package schedule_exceptions

import (
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_shifts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Kind defines how an exception modifies the day's working windows.
type Kind string

const (
	KindDayOff     Kind = "day_off"
	KindWorking    Kind = "working"
	KindExtraBreak Kind = "extra_break"
)

var KindValues = []struct{ Value, Label string }{
	{string(KindDayOff), "Выходной / отсутствие"},
	{string(KindWorking), "Рабочий день / особая смена"},
	{string(KindExtraBreak), "Дополнительный перерыв / простой"},
}

var _validKinds = []Kind{KindDayOff, KindWorking, KindExtraBreak}

// Register is the independent editable register of schedule and resource exceptions.
var Register = information.New[Record](information.Definition{
	Key: "schedule_exceptions", Label: "Исключения графиков работы", Table: "reg_schedule_exceptions",
	Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true,
})

// Record overrides WorkDate for either ScheduleID or ResourceID (never both).
type Record struct {
	information.RecordBase
	WorkDate   types.Date `db:"work_date" json:"workDate" meta:"label:Дата" register:"dimension"`
	ScheduleID id.ID      `db:"schedule_id" json:"scheduleId" meta:"label:График смен,ref:work_schedule" register:"dimension,optional,index"`
	ResourceID id.ID      `db:"resource_id" json:"resourceId" meta:"label:Ресурс,ref:resource" register:"dimension,optional,index"`
	Kind       Kind       `db:"kind" json:"kind" binding:"required" meta:"label:Вид исключения" register:"resource"`
	StartTime  string     `db:"start_time" json:"startTime" meta:"label:Начало (ЧЧ:ММ)" register:"resource"`
	EndTime    string     `db:"end_time" json:"endTime" meta:"label:Окончание (ЧЧ:ММ)" register:"resource"`
	BreakStart string     `db:"break_start" json:"breakStart" meta:"label:Перерыв с (ЧЧ:ММ)" register:"resource"`
	BreakEnd   string     `db:"break_end" json:"breakEnd" meta:"label:Перерыв по (ЧЧ:ММ)" register:"resource"`
	Reason     string     `db:"reason" json:"reason" meta:"label:Причина" register:"resource"`
}

// Validate enforces target exclusivity and time bounds per exception kind.
func (r *Record) Validate() error {
	if r.WorkDate.IsZero() {
		return apperror.NewValidation("Укажите дату исключения").WithDetail("field", "workDate")
	}
	hasSched := !id.IsNil(r.ScheduleID)
	hasRes := !id.IsNil(r.ResourceID)
	if hasSched == hasRes {
		return apperror.NewValidation("Укажите либо график смен, либо конкретный ресурс (не оба одновременно)")
	}
	if !slices.Contains(_validKinds, r.Kind) {
		return apperror.NewValidation("Выберите допустимый вид исключения").WithDetail("field", "kind")
	}
	r.StartTime = strings.TrimSpace(r.StartTime)
	r.EndTime = strings.TrimSpace(r.EndTime)
	r.BreakStart = strings.TrimSpace(r.BreakStart)
	r.BreakEnd = strings.TrimSpace(r.BreakEnd)
	r.Reason = strings.TrimSpace(r.Reason)

	switch r.Kind {
	case KindDayOff:
		r.StartTime, r.EndTime, r.BreakStart, r.BreakEnd = "", "", "", ""
	case KindExtraBreak:
		sMin, ok1 := schedule_shifts.ParseClock(r.StartTime)
		eMin, ok2 := schedule_shifts.ParseClock(r.EndTime)
		if !ok1 || !ok2 || eMin <= sMin {
			return apperror.NewValidation("Для дополнительного перерыва укажите начало и окончание в формате ЧЧ:ММ (окончание позже начала)").WithDetail("field", "startTime")
		}
		r.BreakStart, r.BreakEnd = "", ""
	case KindWorking:
		probe := schedule_shifts.Record{
			DayOfCycle: "1",
			ShiftNo:    "1",
			StartTime:  r.StartTime,
			EndTime:    r.EndTime,
			BreakStart: r.BreakStart,
			BreakEnd:   r.BreakEnd,
		}
		if err := probe.Validate(1); err != nil {
			return err
		}
	}
	return nil
}
