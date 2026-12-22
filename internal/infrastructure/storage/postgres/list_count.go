package postgres

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/Masterminds/squirrel"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

// CountRows reuses the list predicates without selecting a page or resolving
// cursor types. The single bounded SELECT also gives CEL a single MVCC snapshot.
func CountRows[T any](ctx context.Context, q Querier, table string, columns []string, conditions []squirrel.Sqlizer, f domain.ListFilter) (domain.CursorListResult[T], error) {
	var result domain.CursorListResult[T]
	selected := []string{"COUNT(*)"}
	if f.CountOnly && f.SkipCount {
		selected = nil
		refs := getOrCreateFlatMetadata(reflect.TypeFor[T]()).refs
		for _, name := range domain.CountColumns(f) {
			if refs[name] {
				selected = append(selected, name+"_type", name+"_id")
			} else {
				selected = append(selected, name)
			}
		}
		for _, col := range selected {
			if !slices.Contains(columns, col) {
				result.HasMore = true
				return result, nil
			}
		}
		if len(selected) == 0 {
			result.HasMore = true
			return result, nil
		}
	}
	builder := squirrel.Select(selected...).From(table).PlaceholderFormat(squirrel.Dollar)
	for _, condition := range conditions {
		builder = builder.Where(condition)
	}
	if f.CountOnly && f.SkipCount {
		builder = builder.Limit(domain.CountCandidateLimit + 1)
	}
	sql, args, err := builder.ToSql()
	if err != nil {
		return result, fmt.Errorf("build count: %w", err)
	}
	if f.CountOnly && f.SkipCount {
		if err := ReadModel(ctx, q, table, &result.Items, sql, args...); err != nil {
			return result, fmt.Errorf("read count candidates: %w", err)
		}
		return result, nil
	}
	var total int64
	if err := q.QueryRow(ctx, sql, args...).Scan(&total); err != nil {
		return result, fmt.Errorf("count: %w", err)
	}
	result.TotalCount = &total
	return result, nil
}
