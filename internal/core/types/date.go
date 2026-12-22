package types

import (
	"database/sql/driver"
	"fmt"
	"time"
)

// Date is a calendar day without a time or a time zone: a contract's last
// day, a due date, an expiry date. It is stored in a DATE column and written
// "2026-12-31" in JSON, so it names the same day in every time zone. A
// moment, such as a document's date, is a time.Time; DateOf gives the day it
// falls on in the tenant's time zone.
//
// The zero Date is "no date": it is NULL in the database and "" in JSON.
type Date struct {
	year  int
	month time.Month
	day   int
}

// NewDate returns the day; out-of-range values are normalized as by
// time.Date, so NewDate(2026, 2, 30) is 2 March.
func NewDate(year int, month time.Month, day int) Date {
	return DateOf(time.Date(year, month, day, 0, 0, 0, 0, time.UTC), time.UTC)
}

// DateOf is the calendar day the moment t falls on in loc; the zero time has
// none.
func DateOf(t time.Time, loc *time.Location) Date {
	if t.IsZero() {
		return Date{}
	}
	year, month, day := t.In(loc).Date()
	return Date{year, month, day}
}

// ParseDate reads a day written YYYY-MM-DD. A timestamp is refused: which day
// it is depends on a time zone it does not name.
func ParseDate(text string) (Date, error) {
	t, err := time.Parse(time.DateOnly, text)
	if err != nil || t.Year() < 1 {
		return Date{}, fmt.Errorf("invalid date %q: expected YYYY-MM-DD", text)
	}
	return DateOf(t, time.UTC), nil
}

// IsZero reports whether d is no date.
func (d Date) IsZero() bool { return d == Date{} }

// String is the day as YYYY-MM-DD, "" for no date. The text sorts as the days
// do.
func (d Date) String() string { return d.Format(time.DateOnly) }

// Format writes the day in a layout of package time, "" for no date.
func (d Date) Format(layout string) string {
	if d.IsZero() {
		return ""
	}
	return d.utc().Format(layout)
}

// Start is the moment the day begins in loc.
func (d Date) Start(loc *time.Location) time.Time {
	if d.IsZero() {
		return time.Time{}
	}
	return time.Date(d.year, d.month, d.day, 0, 0, 0, 0, loc)
}

// AddDays returns the day n days later.
func (d Date) AddDays(n int) Date {
	if d.IsZero() {
		return d
	}
	return NewDate(d.year, d.month, d.day+n)
}

// MonthStart is the first day of the month.
func (d Date) MonthStart() Date {
	if d.IsZero() {
		return d
	}
	return Date{d.year, d.month, 1}
}

// NextMonthStart is the first day of the next month.
func (d Date) NextMonthStart() Date {
	if d.IsZero() {
		return d
	}
	return NewDate(d.year, d.month+1, 1)
}

// Compare orders days: -1 when d is before other, 0 when equal, 1 when after.
// No date is before every day.
func (d Date) Compare(other Date) int { return d.utc().Compare(other.utc()) }

// Before reports whether d is an earlier day than other.
func (d Date) Before(other Date) bool { return d.Compare(other) < 0 }

// After reports whether d is a later day than other.
func (d Date) After(other Date) bool { return d.Compare(other) > 0 }

func (d Date) utc() time.Time {
	if d.IsZero() {
		return time.Time{}
	}
	return time.Date(d.year, d.month, d.day, 0, 0, 0, 0, time.UTC)
}

// MarshalText writes YYYY-MM-DD, "" for no date.
func (d Date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText reads YYYY-MM-DD; "" is no date.
func (d *Date) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*d = Date{}
		return nil
	}
	parsed, err := ParseDate(string(text))
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Value stores the day in a DATE column, no date as NULL.
func (d Date) Value() (driver.Value, error) {
	if d.IsZero() {
		return nil, nil
	}
	return d.utc(), nil
}

// Scan reads a DATE column.
func (d *Date) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*d = Date{}
		return nil
	case time.Time:
		*d = DateOf(v, v.Location())
		return nil
	case string:
		return d.UnmarshalText([]byte(v))
	default:
		return fmt.Errorf("cannot scan %T into a date", src)
	}
}
