package filter

import (
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
)

// Builder shares one lazy calendar across the header and all related predicates.
// Without a tenant (the standalone SDK function) PostgreSQL uses its session zone.
type Builder struct {
	Zone func() (string, error)
	tree *Tree // see Within
}

// Let PostgreSQL infer each bind type from the actual column. A date reads
// the day, a timestamp reads local midnight, and only timestamptz applies
// the IANA zone. In particular, neither the session zone nor a client type
// hint supplies the UTC offset. Keep the indexed expression bare.
func dayBounds(value any, zone string) (string, string, error) {
	var day time.Time
	var err error
	loc := time.UTC
	if zone != "" {
		if loc, err = time.LoadLocation(zone); err != nil {
			return "", "", err
		}
	}
	switch v := value.(type) {
	case string:
		day, err = time.Parse(time.DateOnly, v)
		if err != nil {
			// A moment names the tenant's day it falls on.
			day, err = time.Parse(time.RFC3339, v)
			day = day.In(loc)
		}
	case time.Time:
		day = v.In(loc)
	default:
		return "", "", apperror.NewValidation("expected calendar date")
	}
	if err != nil || day.Year() < 1 {
		return "", "", apperror.NewValidation("invalid calendar date")
	}
	suffix := " 00:00:00"
	if zone != "" {
		suffix += " " + zone
	}
	return day.Format(time.DateOnly) + suffix, day.AddDate(0, 0, 1).Format(time.DateOnly) + suffix, nil
}

func (b Builder) calendarCondition(item filter.ResolvedItem, col string) (squirrel.Sqlizer, error) {
	var zone string
	if b.Zone != nil {
		var err error
		zone, err = b.Zone()
		if err != nil {
			return nil, err
		}
	}
	op := item.Operator()
	if op == filter.InList || op == filter.NotInList {
		var days squirrel.Or
		for _, value := range item.Value().([]any) {
			start, end, err := dayBounds(value, zone)
			if err != nil {
				return nil, err
			}
			days = append(days, squirrel.And{squirrel.GtOrEq{col: start}, squirrel.Lt{col: end}})
		}
		if op == filter.NotInList {
			return squirrel.Or{squirrel.Expr("NOT (?)", days), squirrel.Eq{col: nil}}, nil
		}
		return days, nil
	}
	start, end, err := dayBounds(item.Value(), zone)
	if err != nil {
		return nil, err
	}
	switch op {
	case filter.Equal:
		return squirrel.And{squirrel.GtOrEq{col: start}, squirrel.Lt{col: end}}, nil
	case filter.NotEqual:
		return squirrel.Or{squirrel.Lt{col: start}, squirrel.GtOrEq{col: end}, squirrel.Eq{col: nil}}, nil
	case filter.Less:
		return squirrel.Lt{col: start}, nil
	case filter.LessOrEqual:
		return squirrel.Lt{col: end}, nil
	case filter.Greater:
		return squirrel.GtOrEq{col: end}, nil
	case filter.GreaterOrEqual:
		return squirrel.GtOrEq{col: start}, nil
	default:
		return nil, apperror.NewValidation("invalid calendar operator").WithDetail("field", item.Field())
	}
}
