// Package scheduling provides pure, deterministic calculations for cyclic
// shift schedules, calendar exceptions, IANA time zones (including DST and
// overnight shifts), resource qualifications, capacity conflict detection,
// and multi-resource common free windows.
package scheduling

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_exceptions"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_shifts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Error codes returned by scheduling checks.
const (
	CodeConflict        = "TRADE_RESOURCE_CONFLICT"
	CodeOutsideSchedule = "TRADE_RESOURCE_OUTSIDE_SCHEDULE"
	CodeQualification   = "TRADE_RESOURCE_QUALIFICATION"
	CodeInactive        = "TRADE_RESOURCE_INACTIVE"
	CodeActiveBookings  = "TRADE_RESOURCE_ACTIVE_BOOKINGS"
)

const _maxNamedActive = 5

// Window is a half-open UTC interval [StartsAt, EndsAt).
type Window struct {
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
}

// FreeWindow is a half-open interval with remaining bookable capacity.
type FreeWindow struct {
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	AvailableUnits int       `json:"availableUnits"`
}

// OccupiedSlot is a single resource reservation segment [StartsAt, EndsAt).
type OccupiedSlot struct {
	BookingID id.ID
	StartsAt  time.Time
	EndsAt    time.Time
	Units     int
}

// Conflict identifies the first time slice where demand exceeds capacity.
type Conflict struct {
	StartsAt time.Time
	EndsAt   time.Time
	Used     int
	Capacity int
}

// ScheduleSpec describes a work schedule's cyclic parameters.
type ScheduleSpec struct {
	ID         id.ID
	TimeZone   string
	CycleDays  int
	AnchorDate types.Date
}

// ShiftSpec is one shift window on a cycle day (1..CycleDays).
type ShiftSpec struct {
	DayOfCycle int
	StartTime  string
	EndTime    string
	BreakStart string
	BreakEnd   string
}

// ExceptionSpec is a date override for either a schedule or a resource.
type ExceptionSpec struct {
	WorkDate   types.Date
	Kind       schedule_exceptions.Kind
	StartTime  string
	EndTime    string
	BreakStart string
	BreakEnd   string
	Reason     string
}

// QualificationGrant describes one qualification assigned to a resource.
type QualificationGrant struct {
	QualificationID id.ID
	Level           int
	Priority        int
	ValidUntil      *types.Date
}

// ResolveLocation picks the effective IANA time zone: resource -> schedule -> tenant -> UTC.
func ResolveLocation(resourceTZ, scheduleTZ string, tenantLoc *time.Location) (*time.Location, error) {
	for _, tz := range []string{resourceTZ, scheduleTZ} {
		if tz != "" {
			loc, err := time.LoadLocation(tz)
			if err != nil {
				return nil, apperror.NewValidation("Некорректный часовой пояс IANA: " + tz)
			}
			return loc, nil
		}
	}
	if tenantLoc != nil {
		return tenantLoc, nil
	}
	return time.UTC, nil
}

// HasValidQualification reports whether the resource holds qualID on every day
// in [fromDate, toDate].
func HasValidQualification(grants []QualificationGrant, qualID id.ID, fromDate, toDate types.Date) bool {
	for _, g := range grants {
		if g.QualificationID != qualID {
			continue
		}
		if g.ValidUntil == nil {
			return true
		}
		if !g.ValidUntil.Before(fromDate) && !g.ValidUntil.Before(toDate) {
			return true
		}
	}
	return false
}

// DayOfCycle returns the 1-based cycle day for date relative to anchor.
func DayOfCycle(date, anchor types.Date, cycleDays int) int {
	if cycleDays <= 1 {
		return 1
	}
	d1 := anchor.Start(time.UTC)
	d2 := date.Start(time.UTC)
	diff := int(d2.Sub(d1) / (24 * time.Hour))
	mod := ((diff % cycleDays) + cycleDays) % cycleDays
	return mod + 1
}

type localSegment struct {
	startMin int // minutes from local midnight (0..1440)
	endMin   int // minutes from local midnight (may exceed 1440 for overnight shifts)
}

func shiftSegments(startStr, endStr, breakStartStr, breakEndStr string) []localSegment {
	sMin, ok1 := schedule_shifts.ParseClock(startStr)
	eMin, ok2 := schedule_shifts.ParseClock(endStr)
	if !ok1 || !ok2 || sMin == eMin {
		return nil
	}
	if eMin < sMin {
		eMin += 24 * 60
	}
	if breakStartStr == "" || breakEndStr == "" {
		return []localSegment{{startMin: sMin, endMin: eMin}}
	}
	bStart, ok3 := schedule_shifts.ParseClock(breakStartStr)
	bEnd, ok4 := schedule_shifts.ParseClock(breakEndStr)
	if !ok3 || !ok4 {
		return []localSegment{{startMin: sMin, endMin: eMin}}
	}
	if bStart < sMin {
		bStart += 24 * 60
	}
	if bEnd <= bStart {
		bEnd += 24 * 60
	}
	return subtractLocal([]localSegment{{startMin: sMin, endMin: eMin}}, bStart, bEnd)
}

func subtractLocal(segs []localSegment, cutStart, cutEnd int) []localSegment {
	if cutEnd <= cutStart {
		return segs
	}
	out := make([]localSegment, 0, len(segs)+1)
	for _, s := range segs {
		if cutEnd <= s.startMin || cutStart >= s.endMin {
			out = append(out, s)
			continue
		}
		if cutStart > s.startMin {
			out = append(out, localSegment{startMin: s.startMin, endMin: cutStart})
		}
		if cutEnd < s.endMin {
			out = append(out, localSegment{startMin: cutEnd, endMin: s.endMin})
		}
	}
	return out
}

func localMinuteToTime(day types.Date, mins int, loc *time.Location) time.Time {
	extraDays := mins / (24 * 60)
	rem := mins % (24 * 60)
	y, m, d := day.AddDays(extraDays).Start(time.UTC).Date()
	return time.Date(y, m, d, rem/60, rem%60, 0, 0, loc)
}

// WorkingWindows expands cyclic shifts and schedule/resource exceptions into
// sorted, merged UTC windows clipped to [from, to).
// If sched is nil, the resource is open 24/7 unless constrained by resource exceptions.
func WorkingWindows(
	from, to time.Time,
	loc *time.Location,
	sched *ScheduleSpec,
	shifts []ShiftSpec,
	schedExceptions []ExceptionSpec,
	resExceptions []ExceptionSpec,
) []Window {
	if !to.After(from) {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}

	shiftsByDay := make(map[int][]ShiftSpec, len(shifts))
	for _, sh := range shifts {
		shiftsByDay[sh.DayOfCycle] = append(shiftsByDay[sh.DayOfCycle], sh)
	}
	schedExByDate := make(map[types.Date]ExceptionSpec, len(schedExceptions))
	for _, ex := range schedExceptions {
		schedExByDate[ex.WorkDate] = ex
	}
	resExByDate := make(map[types.Date]ExceptionSpec, len(resExceptions))
	for _, ex := range resExceptions {
		resExByDate[ex.WorkDate] = ex
	}

	// Start one local day earlier to capture overnight shifts crossing midnight into from.
	startDate := types.DateOf(from, loc).AddDays(-1)
	endDate := types.DateOf(to, loc)

	raw := make([]Window, 0, 16)
	// Carry only the part after local midnight. A day off, a replacement
	// shift or an extra break on that date also applies to the overnight tail.
	var carry []localSegment
	for cur := startDate; !cur.After(endDate); cur = cur.AddDays(1) {
		segs := carry
		carry = nil
		if sched == nil {
			segs = []localSegment{{startMin: 0, endMin: 24 * 60}}
		} else {
			doc := DayOfCycle(cur, sched.AnchorDate, sched.CycleDays)
			for _, sh := range shiftsByDay[doc] {
				segs = append(segs, shiftSegments(sh.StartTime, sh.EndTime, sh.BreakStart, sh.BreakEnd)...)
			}
			if ex, ok := schedExByDate[cur]; ok {
				segs = applyException(segs, ex)
			}
		}
		if ex, ok := resExByDate[cur]; ok {
			segs = applyException(segs, ex)
		}
		for _, s := range segs {
			const midnight = 24 * 60
			if s.endMin > midnight {
				carry = append(carry, localSegment{max(0, s.startMin-midnight), s.endMin - midnight})
				s.endMin = midnight
				if s.startMin >= midnight {
					continue
				}
			}
			ws := localMinuteToTime(cur, s.startMin, loc).UTC()
			we := localMinuteToTime(cur, s.endMin, loc).UTC()
			if !we.After(ws) {
				continue
			}
			if ws.Before(from.UTC()) {
				ws = from.UTC()
			}
			if we.After(to.UTC()) {
				we = to.UTC()
			}
			if we.After(ws) {
				raw = append(raw, Window{StartsAt: ws, EndsAt: we})
			}
		}
	}
	return MergeWindows(raw)
}

func applyException(segs []localSegment, ex ExceptionSpec) []localSegment {
	switch ex.Kind {
	case schedule_exceptions.KindDayOff:
		return nil
	case schedule_exceptions.KindWorking:
		return shiftSegments(ex.StartTime, ex.EndTime, ex.BreakStart, ex.BreakEnd)
	case schedule_exceptions.KindExtraBreak:
		sMin, ok1 := schedule_shifts.ParseClock(ex.StartTime)
		eMin, ok2 := schedule_shifts.ParseClock(ex.EndTime)
		if !ok1 || !ok2 || eMin <= sMin {
			return segs
		}
		return subtractLocal(segs, sMin, eMin)
	default:
		return segs
	}
}

// MergeWindows sorts and coalesces overlapping or adjacent windows.
func MergeWindows(windows []Window) []Window {
	if len(windows) == 0 {
		return nil
	}
	cp := make([]Window, len(windows))
	copy(cp, windows)
	slices.SortFunc(cp, func(a, b Window) int {
		if c := a.StartsAt.Compare(b.StartsAt); c != 0 {
			return c
		}
		return a.EndsAt.Compare(b.EndsAt)
	})
	merged := make([]Window, 0, len(cp))
	cur := cp[0]
	for _, w := range cp[1:] {
		if !w.StartsAt.After(cur.EndsAt) {
			if w.EndsAt.After(cur.EndsAt) {
				cur.EndsAt = w.EndsAt
			}
			continue
		}
		merged = append(merged, cur)
		cur = w
	}
	merged = append(merged, cur)
	return merged
}

// CoveredByWindows reports whether [from, to) is completely covered by windows.
func CoveredByWindows(from, to time.Time, windows []Window) bool {
	if !to.After(from) {
		return false
	}
	f, t := from.UTC(), to.UTC()
	for _, w := range MergeWindows(windows) {
		if !w.StartsAt.After(f) && !w.EndsAt.Before(t) {
			return true
		}
	}
	return false
}

type capEvent struct {
	at    time.Time
	delta int
}

// CheckCapacity checks whether existing + requested slots ever exceed capacity.
// Adjacent slots [A, B) and [B, C) do not overlap.
func CheckCapacity(capacity int, existing, requested []OccupiedSlot) *Conflict {
	if capacity < 1 {
		return &Conflict{Capacity: capacity}
	}
	events := make([]capEvent, 0, (len(existing)+len(requested))*2)
	add := func(slots []OccupiedSlot) {
		for _, s := range slots {
			if !s.EndsAt.After(s.StartsAt) || s.Units <= 0 {
				continue
			}
			events = append(events,
				capEvent{at: s.StartsAt.UTC(), delta: s.Units},
				capEvent{at: s.EndsAt.UTC(), delta: -s.Units},
			)
		}
	}
	add(existing)
	add(requested)
	if len(events) == 0 {
		return nil
	}
	slices.SortFunc(events, func(a, b capEvent) int {
		if c := a.at.Compare(b.at); c != 0 {
			return c
		}
		// Endings (negative delta) come before starts (positive delta) at equal timestamps.
		return cmp.Compare(a.delta, b.delta)
	})
	used := 0
	for i := 0; i < len(events); {
		t := events[i].at
		for i < len(events) && events[i].at.Equal(t) {
			used += events[i].delta
			i++
		}
		if used > capacity && i < len(events) {
			return &Conflict{
				StartsAt: t,
				EndsAt:   events[i].at,
				Used:     used,
				Capacity: capacity,
			}
		}
	}
	return nil
}

// FreeWindows computes remaining available intervals inside working windows
// after subtracting occupied slots, keeping segments of at least minDuration.
func FreeWindows(working []Window, capacity int, occupied []OccupiedSlot, minDuration time.Duration) []FreeWindow {
	if capacity < 1 || len(working) == 0 {
		return nil
	}
	out := make([]FreeWindow, 0, len(working))
	for _, w := range MergeWindows(working) {
		events := make([]capEvent, 0, len(occupied)*2+2)
		events = append(events, capEvent{at: w.StartsAt.UTC(), delta: 0}, capEvent{at: w.EndsAt.UTC(), delta: 0})
		for _, s := range occupied {
			if !s.EndsAt.After(w.StartsAt) || !s.StartsAt.Before(w.EndsAt) || s.Units <= 0 {
				continue
			}
			cs := s.StartsAt.UTC()
			if cs.Before(w.StartsAt.UTC()) {
				cs = w.StartsAt.UTC()
			}
			ce := s.EndsAt.UTC()
			if ce.After(w.EndsAt.UTC()) {
				ce = w.EndsAt.UTC()
			}
			if ce.After(cs) {
				events = append(events, capEvent{at: cs, delta: s.Units}, capEvent{at: ce, delta: -s.Units})
			}
		}
		slices.SortFunc(events, func(a, b capEvent) int {
			if c := a.at.Compare(b.at); c != 0 {
				return c
			}
			return cmp.Compare(a.delta, b.delta)
		})
		used := 0
		for i := 0; i < len(events); {
			t := events[i].at
			for i < len(events) && events[i].at.Equal(t) {
				used += events[i].delta
				i++
			}
			if i >= len(events) {
				break
			}
			nextT := events[i].at
			avail := capacity - used
			if avail > 0 && nextT.After(t) {
				if len(out) > 0 && out[len(out)-1].EndsAt.Equal(t) && out[len(out)-1].AvailableUnits == avail {
					out[len(out)-1].EndsAt = nextT
				} else {
					out = append(out, FreeWindow{StartsAt: t, EndsAt: nextT, AvailableUnits: avail})
				}
			}
		}
	}
	if minDuration <= 0 {
		return out
	}
	filtered := make([]FreeWindow, 0, len(out))
	for _, fw := range out {
		if fw.EndsAt.Sub(fw.StartsAt) >= minDuration {
			filtered = append(filtered, fw)
		}
	}
	return filtered
}

// IntersectFreeWindows finds windows where ALL given resources have at least 1
// free unit simultaneously, keeping windows of at least minDuration.
func IntersectFreeWindows(lists [][]FreeWindow, minDuration time.Duration) []Window {
	if len(lists) == 0 {
		return nil
	}
	toWindows := func(fws []FreeWindow) []Window {
		ws := make([]Window, 0, len(fws))
		for _, fw := range fws {
			if fw.AvailableUnits > 0 && fw.EndsAt.After(fw.StartsAt) {
				ws = append(ws, Window{StartsAt: fw.StartsAt, EndsAt: fw.EndsAt})
			}
		}
		return MergeWindows(ws)
	}
	acc := toWindows(lists[0])
	for _, list := range lists[1:] {
		if len(acc) == 0 {
			return nil
		}
		other := toWindows(list)
		next := make([]Window, 0, min(len(acc), len(other)))
		i, j := 0, 0
		for i < len(acc) && j < len(other) {
			s := acc[i].StartsAt
			if other[j].StartsAt.After(s) {
				s = other[j].StartsAt
			}
			e := acc[i].EndsAt
			if other[j].EndsAt.Before(e) {
				e = other[j].EndsAt
			}
			if e.After(s) {
				next = append(next, Window{StartsAt: s, EndsAt: e})
			}
			if acc[i].EndsAt.Before(other[j].EndsAt) {
				i++
			} else {
				j++
			}
		}
		acc = next
	}
	if minDuration <= 0 {
		return acc
	}
	filtered := make([]Window, 0, len(acc))
	for _, w := range acc {
		if w.EndsAt.Sub(w.StartsAt) >= minDuration {
			filtered = append(filtered, w)
		}
	}
	return filtered
}

// CanDisable prevents turning off resource_scheduling while active posted
// bookings (confirmed or in_progress) still exist.
func CanDisable(activeBookings func(ctx context.Context, limit int) ([]string, error)) func(context.Context) error {
	return func(ctx context.Context) error {
		numbers, err := activeBookings(ctx, _maxNamedActive+1)
		if err != nil || len(numbers) == 0 {
			return err
		}
		more := ""
		if len(numbers) > _maxNamedActive {
			numbers, more = numbers[:_maxNamedActive], " и другие"
		}
		quoted := make([]string, len(numbers))
		for i, n := range numbers {
			quoted[i] = "«" + n + "»"
		}
		return apperror.NewBusinessRule(CodeActiveBookings, fmt.Sprintf(
			"Планирование ресурсов нельзя выключить, пока есть активные бронирования: %s%s. Завершите или отмените их",
			strings.Join(quoted, ", "), more))
	}
}

// FormatConflict builds a user-facing Russian conflict message in the resource's time zone.
func FormatConflict(resourceName string, c Conflict, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	return fmt.Sprintf("Ресурс «%s» уже занят в интервале %s–%s (%s): занято %d из %d",
		resourceName,
		c.StartsAt.In(loc).Format("02.01.2006 15:04"),
		c.EndsAt.In(loc).Format("15:04"),
		loc.String(),
		c.Used,
		c.Capacity,
	)
}
