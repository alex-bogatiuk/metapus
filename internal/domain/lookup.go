package domain

import (
	"context"
	"reflect"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
)

// LookupFields is a closed projection. It carries no SQL identifiers.
type LookupFields struct{ Name, Code, Number, IsFolder, ParentID bool }

type LookupRow struct {
	ID       id.ID   `db:"id"`
	Name     *string `db:"name"`
	Code     *string `db:"code"`
	Number   *string `db:"number"`
	IsFolder *bool   `db:"is_folder"`
	ParentID *id.ID  `db:"parent_id"`
}

func (r *LookupRow) GetID() id.ID { return r.ID }

type LookupPage = CursorListResult[*LookupRow]
type LookupService interface {
	Lookup(context.Context, ListFilter, LookupFields) (LookupPage, error)
}

// A decorator must explicitly forward lookup. Never bypass it by unwrapping
// the underlying repository or silently issuing an unrestricted list.
func LookupFrom[T any](service DocumentService[T]) LookupService {
	if reader, ok := service.(LookupService); ok {
		return reader
	}
	return unavailableLookup{}
}

type unavailableLookup struct{}

func (unavailableLookup) Lookup(context.Context, ListFilter, LookupFields) (LookupPage, error) {
	return LookupPage{}, apperror.NewForbidden("lookup unavailable")
}

// LookupRepository keeps partial policy models private to the read path.
// The callback receives exactly the inputs declared by the read rules.
type LookupRepository[T any] interface {
	LookupRows(context.Context, ListFilter, LookupFields, []string, func(T) *LookupRow) (LookupPage, error)
}

func (s *CatalogService[T]) Lookup(ctx context.Context, f ListFilter, fields LookupFields) (LookupPage, error) {
	if err := s.prepareList(ctx, &f); err != nil {
		return LookupPage{}, err
	}
	return lookupPage(ctx, s.entityName, f, fields, s.policyEngine, s.repo)
}
func (s *BaseDocumentService[T]) Lookup(ctx context.Context, f ListFilter, fields LookupFields) (LookupPage, error) {
	if err := s.prepareList(ctx, &f); err != nil {
		return LookupPage{}, err
	}
	return lookupPage(ctx, s.EntityName, f, fields, s.PolicyEngine, s.Repo)
}

func lookupPage[T interface{ GetID() id.ID }](ctx context.Context, key string, f ListFilter, fields LookupFields, engine *security.PolicyEngine, repo interface {
	List(context.Context, ListFilter) (CursorListResult[T], error)
}) (LookupPage, error) {
	reader, ok := repo.(LookupRepository[T])
	if !ok {
		return LookupPage{}, apperror.NewForbidden("lookup unavailable")
	}
	f.SkipCount = true
	f.CountOnly = false
	f.DataScope = security.GetDataScope(ctx)
	if err := f.DataScope.CheckGranted(); err != nil {
		return LookupPage{}, err
	}
	policy := security.GetFieldPolicy(ctx, key, "read")
	allowed := func(name, column string) bool {
		return !options.Hidden(ctx, key, "", name) && (policy == nil || policy.IsFieldAllowed(column))
	}
	if !allowed("id", "id") {
		return LookupPage{}, apperror.NewForbidden("identity unavailable")
	}
	fields.Name = fields.Name && allowed("name", "name")
	fields.Code = fields.Code && allowed("code", "code")
	fields.Number = fields.Number && allowed("number", "number")
	fields.IsFolder = fields.IsFolder && allowed("isFolder", "is_folder")
	fields.ParentID = fields.ParentID && allowed("parentId", "parent_id")
	rules := security.GetApplicableRules(ctx, key, "read")
	if len(rules) > 0 && engine == nil {
		return LookupPage{}, apperror.NewForbidden("policy evaluator is unavailable")
	}
	project := func(item T) *LookupRow {
		if security.CheckRLSAccess(ctx, key, item) != nil || (len(rules) > 0 && engine.Evaluate(ctx, rules, "read", item) != nil) {
			return nil
		}
		return projectLookupRow(fields, item)
	}
	var columns []string
	if len(rules) > 0 {
		var model T
		var narrow bool
		columns, narrow = security.ReadRuleColumns(engine, rules, model)
		if !narrow {
			// Non-column inputs (including extension values) need the ordinary
			// repository with all its attachments. Only the closed row escapes.
			full, err := repo.List(ctx, f)
			if err != nil {
				return LookupPage{}, err
			}
			return ProjectLookup(ctx, full, project)
		}
	}
	return reader.LookupRows(ctx, f, fields, columns, project)
}

// ProjectLookup preserves the last scanned boundary, even on a denied page.
func ProjectLookup[T any](ctx context.Context, page CursorListResult[T], project func(T) *LookupRow) (LookupPage, error) {
	out := LookupPage{NextCursor: page.NextCursor, HasMore: page.HasMore}
	for _, item := range page.Items {
		if err := ctx.Err(); err != nil {
			return LookupPage{}, err
		}
		if row := project(item); row != nil {
			out.Items = append(out.Items, row)
		}
	}
	return out, nil
}

func projectLookupRow[T interface{ GetID() id.ID }](f LookupFields, item T) *LookupRow {
	row := &LookupRow{ID: item.GetID()}
	v := reflect.Indirect(reflect.ValueOf(item))
	if f.Name {
		row.Name = lookupValue[string](v, "Name")
	}
	if f.Number {
		row.Number = lookupValue[string](v, "Number")
	}
	if f.Code {
		row.Code = lookupValue[string](v, "Code")
	}
	if f.IsFolder {
		row.IsFolder = lookupValue[bool](v, "IsFolder")
	}
	if f.ParentID {
		row.ParentID = lookupValue[id.ID](v, "ParentID")
	}
	return row
}
func lookupValue[T any](v reflect.Value, key string) *T {
	x := reflect.Indirect(v.FieldByName(key))
	if x.IsValid() && x.CanInterface() {
		if value, ok := x.Interface().(T); ok {
			return &value
		}
	}
	return nil
}
