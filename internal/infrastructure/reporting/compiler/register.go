package compiler

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
)

// registerQuery is what the report reads of its register view: the period
// of its parameters and the view columns of every field it selects, groups,
// sorts, filters or exports. A dimension it does not read folds into the
// view's sums.
func (c *Compiler) registerQuery(ctx context.Context, ds *schema.Dataset, req QueryRequest, selected []string, location *time.Location) (readpolicy.RegisterQuery, error) {
	var query readpolicy.RegisterQuery
	from, to, err := Period(req.Filters, location)
	if err != nil {
		return query, err
	}
	query.From, query.To = from, to

	paths := append([]string(nil), selected...)
	paths = append(paths, req.GroupBy...)
	paths = append(paths, req.ExportGroupBy...)
	paths = append(paths, req.ExportColumns...)
	paths = append(paths, req.DisplayFields...)
	if req.OrderBy != "" {
		paths = append(paths, req.OrderBy)
	} else if sort := c.readableDataset(ctx, ds).DefaultSort; sort != nil && len(req.GroupBy) == 0 {
		// The sort BuildQuery applies: none when grouped or unreadable.
		paths = append(paths, sort.Column)
	}
	for _, item := range req.AdvancedFilters {
		paths = append(paths, item.Field)
	}
	for key, value := range req.Filters {
		// An empty list selects nothing and filters nothing (applySimpleFilters).
		if v := reflect.ValueOf(value); value != nil && (v.Kind() == reflect.Slice || v.Kind() == reflect.Array) && v.Len() == 0 {
			continue
		}
		paths = append(paths, key)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		root, _, _ := strings.Cut(strings.ReplaceAll(path, "__", "."), ".")
		field := ds.FindField(root)
		if field == nil {
			if base, typed := strings.CutSuffix(root, "_type"); typed {
				field = ds.FindField(base)
			}
		}
		if field == nil || seen[field.Name] {
			continue
		}
		seen[field.Name] = true
		query.Columns = append(query.Columns, field.Name)
	}
	return query, nil
}

// foldRegisterRows adds up the rows an executor made of several registers by
// the dimensions the report reads. As in a view of one register, a row stays
// for a sum the report reads that is not zero, and for any sum its reader may
// see when the report reads none.
func (c *Compiler) foldRegisterRows(ctx context.Context, ds *schema.Dataset, req QueryRequest, selected []string, rows squirrel.SelectBuilder) (squirrel.SelectBuilder, error) {
	query, err := c.registerQuery(ctx, ds, req, selected, time.UTC)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	var kept squirrel.Or
	keep := func(field schema.Field) {
		if field.Kind == schema.FieldMeasure {
			kept = append(kept, squirrel.Expr("SUM(base."+field.Name+") <> 0"))
		}
	}
	for _, field := range ds.Fields {
		if !slices.Contains(query.Columns, field.Name) {
			continue
		}
		column := "base." + field.Name
		if field.Kind == schema.FieldMeasure {
			rows = rows.Column("SUM(" + column + ") AS " + field.Name)
		} else {
			rows = rows.Column(column).GroupBy(column)
		}
		keep(field)
	}
	if len(kept) == 0 {
		for _, field := range c.readableDataset(ctx, ds).Fields {
			keep(field)
		}
	}
	if len(kept) == 0 {
		// The reader sees none of the sums: no row may stand for them.
		return squirrel.Select().FromSelect(rows.Having("FALSE"), "base"), nil
	}
	return squirrel.Select().FromSelect(rows.Having(kept), "base"), nil
}

// Period reads the period parameters of a register view, or of an executor
// that declares the same (schema.ParamFromDate, ParamToDate, ParamAsOfDate), as
// [from, to); a bound without a parameter is zero. A date is a day in loc: from_date starts it, to_date and as_of_date
// include it. A moment is from_date itself, to_date excluded, as_of_date
// included. The parameters were validated against the dataset before.
func Period(params map[string]any, loc *time.Location) (from, to time.Time, err error) {
	parse := func(key string) (time.Time, bool, bool) {
		text, ok := params[key].(string)
		if !ok {
			return time.Time{}, false, false
		}
		if day, err := time.ParseInLocation(time.DateOnly, text, loc); err == nil {
			return day, true, true
		}
		moment, err := time.Parse(time.RFC3339Nano, text)
		return moment, false, err == nil
	}
	// The period ends before its start: a day to_date ends at the start of
	// the next day, a moment to_date is itself excluded.
	inverted := false
	if t, _, ok := parse(schema.ParamFromDate); ok {
		from = t
	}
	if t, day, ok := parse(schema.ParamToDate); ok {
		to = t
		if day {
			to = t.AddDate(0, 0, 1)
		}
		inverted = !from.IsZero() && (from.After(to) || (day && from.Equal(to)))
	}
	if t, day, ok := parse(schema.ParamAsOfDate); ok {
		// A moment includes itself: the bound is the next microsecond, the
		// precision PostgreSQL keeps.
		to = t.Truncate(time.Microsecond).Add(time.Microsecond)
		if day {
			to = t.AddDate(0, 0, 1)
		}
	}
	if inverted {
		return time.Time{}, time.Time{}, apperror.NewValidation("the period starts after it ends").WithDetail("field", schema.ParamFromDate)
	}
	return ceilMicrosecond(from), ceilMicrosecond(to), nil
}

// ceilMicrosecond rounds a bound up to the microseconds PostgreSQL stores,
// so that a moment between two microseconds does not move the bound back.
func ceilMicrosecond(t time.Time) time.Time {
	if floor := t.Truncate(time.Microsecond); !floor.Equal(t) {
		return floor.Add(time.Microsecond)
	}
	return t
}
