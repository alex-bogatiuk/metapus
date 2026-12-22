package postgres

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/keyset"
)

// ListPage shares ordering, cursor validation, search planning and lookahead
// between complete models and read rows. Around uses its two-sided window.
type ListPage struct {
	Querier    Querier
	Table      string
	Entity     string
	Dimensions map[string]string
	Columns    []string
	Conditions []squirrel.Sqlizer
	Sort       keyset.SortSpec
	Filter     domain.ListFilter
	Catalog    bool
}

func SelectPage[T any](ctx context.Context, p ListPage, newRow func() T) (domain.CursorListResult[T], error) {
	var result domain.CursorListResult[T]
	q := squirrel.Select(p.Columns...).From(p.Table).PlaceholderFormat(squirrel.Dollar)
	for _, condition := range p.Conditions {
		q = q.Where(condition)
	}
	spec := p.Sort
	order := spec.OrderByClause()
	req := p.Filter.CursorReq
	backward := req != nil && req.Direction == cursor.DirBefore
	if req != nil {
		boundary, err := keyset.DecodeCursor(req.Token, spec)
		if err != nil {
			return result, err
		}
		q = q.Where(keyset.TupleCondition(spec, boundary, !backward))
		if backward {
			order = spec.InvertedOrderByClause()
		}
	}
	limit := p.Filter.Limit
	if limit <= 0 {
		limit = 50
	}
	sql, args, err := q.Column(spec.Field + "::text AS __cursor_sort").OrderBy(order).Limit(uint64(limit + 1)).ToSql()
	if err != nil {
		return result, fmt.Errorf("build page: %w", err)
	}
	// Let PostgreSQL choose a plan for the actual initial substring pattern.
	if p.Catalog && req == nil && p.Filter.Search != "" {
		args = append([]any{pgx.QueryExecModeCacheDescribe}, args...)
	}
	items, cursors, err := ScanCursorPage(ctx, p.Querier, p.Table, newRow, spec, sql, args...)
	if err != nil {
		return result, fmt.Errorf("list page: %w", err)
	}
	extra := len(items) > limit
	result.Items = items[:min(limit, len(items))]
	result.HasMore, result.HasPrev = extra, req != nil
	if backward {
		result.HasMore, result.HasPrev = true, extra
		slices.Reverse(result.Items)
	}
	if err := ApplyPageCursors(&result, cursors); err != nil {
		return result, err
	}
	return result, nil
}

// SelectProjectedColumns filters allCols (in its canonical metadata order) to
// the columns required by requested plus active RLS dimensions, expanding
// paired typed references into "<col>_type" and "<col>_id". Rejects any
// unknown column name fail-closed.
func SelectProjectedColumns[T any](allCols, requested []string, rlsDimensions map[string]string, entityName string, scope *security.DataScope) ([]string, error) {
	refs := getOrCreateFlatMetadata(reflect.TypeFor[T]()).refs
	want := make(map[string]bool, len(requested)+len(rlsDimensions)+2)
	addCol := func(col string) {
		if refs[col] {
			want[col+"_type"] = true
			want[col+"_id"] = true
			return
		}
		want[col] = true
	}
	want["id"] = true
	for _, col := range requested {
		addCol(col)
	}
	if scope != nil && !scope.IsAdmin {
		active := scope.EffectiveDimensions(entityName)
		for dim, col := range rlsDimensions {
			if _, ok := active[dim]; ok {
				addCol(col)
			}
		}
	}
	known := make(map[string]bool, len(allCols))
	selected := make([]string, 0, len(want))
	for _, col := range allCols {
		known[col] = true
		if want[col] {
			selected = append(selected, col)
		}
	}
	for col := range want {
		if !known[col] {
			return nil, apperror.NewValidation("invalid fields parameter")
		}
	}
	return selected, nil
}

// SelectLookup never accepts column names from HTTP. A read with row rules
// also needs the registered model codec (including paired typed references).
func SelectLookup[T any](ctx context.Context, p ListPage, fields domain.LookupFields, policy []string, newRow func() T, project func(T) *domain.LookupRow) (domain.LookupPage, error) {
	if p.Filter.DataScope != nil && !p.Filter.DataScope.IsAdmin {
		active := p.Filter.DataScope.EffectiveDimensions(p.Entity)
		for dim, col := range p.Dimensions {
			if _, ok := active[dim]; ok {
				policy = append(policy, col)
			}
		}
	}
	selected := []string{"id"}
	for _, field := range []struct {
		want   bool
		column string
	}{
		{fields.Name, "name"}, {fields.Code, "code"}, {fields.Number, "number"}, {fields.IsFolder, "is_folder"}, {fields.ParentID, "parent_id"},
	} {
		if field.want {
			selected = append(selected, field.column)
		}
	}
	if len(policy) > 0 {
		refs := getOrCreateFlatMetadata(reflect.TypeFor[T]()).refs
		for _, col := range policy {
			if refs[col] {
				selected = append(selected, col+"_type", col+"_id")
			} else {
				selected = append(selected, col)
			}
		}
	}
	for _, col := range selected {
		if !slices.Contains(p.Columns, col) {
			return domain.LookupPage{}, apperror.NewForbidden("lookup field unavailable")
		}
	}
	slices.Sort(selected)
	p.Columns = slices.Compact(selected)
	if len(policy) == 0 {
		return SelectPage(ctx, p, func() *domain.LookupRow { return &domain.LookupRow{} })
	}
	rows, err := SelectPage(ctx, p, newRow)
	if err != nil {
		return domain.LookupPage{}, err
	}
	return domain.ProjectLookup(ctx, rows, project)
}
