package options

import (
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

// Field binds a model field to its option. Name is the public JSON name,
// Column the field policy key. Part is empty for headers and dimensions.
// Without a Name the option is that of the whole Entity, a register, or, with
// a Part, of the command that fills the part.
type Field struct {
	Entity, Part, Name, Column, Option string
}

// Fields is immutable after assembly. Tenant values belong to the request.
type Fields struct {
	service  *Service
	bindings []Field
}

func NewFields(service *Service, bindings []Field) *Fields {
	return &Fields{service: service, bindings: slices.Clone(bindings)}
}

type snapshotKey struct{}
type snapshot struct {
	fields        *Fields
	enabled       map[string]bool
	hidden        map[string]map[string]bool
	hiddenColumns map[string]map[string]bool
}

// Bind uses one effective option snapshot throughout a request or report.
// Never edit a cached security profile, registry or register schema.
func (f *Fields) Bind(ctx context.Context) (context.Context, error) {
	if f == nil || len(f.bindings) == 0 {
		return ctx, nil
	}
	if prev, ok := ctx.Value(snapshotKey{}).(*snapshot); ok && prev != nil && prev.fields == f {
		return ctx, nil
	}
	return f.bind(ctx, false)
}

// Rebind reloads the effective option snapshot from storage, replacing any
// snapshot already bound to ctx. Use in long-running background jobs before
// committing work whose validity depends on a functional option.
func (f *Fields) Rebind(ctx context.Context) (context.Context, error) {
	if f == nil || len(f.bindings) == 0 {
		return ctx, nil
	}
	return f.bind(context.WithValue(ctx, snapshotKey{}, (*snapshot)(nil)), true)
}

func (f *Fields) bind(ctx context.Context, replaceHidden bool) (context.Context, error) {
	enabled, err := f.service.EnabledKeys(ctx)
	if err != nil {
		return ctx, err
	}
	state := &snapshot{
		fields:        f,
		enabled:       enabled,
		hidden:        map[string]map[string]bool{},
		hiddenColumns: map[string]map[string]bool{},
	}
	var hidden []security.HiddenField
	for _, b := range f.bindings {
		if enabled[b.Option] {
			continue
		}
		if state.hidden[b.Entity] == nil {
			state.hidden[b.Entity] = map[string]bool{}
		}
		state.hidden[b.Entity][b.Part+"."+b.Name] = true
		if b.Name == "" {
			continue
		}
		if b.Column != "" {
			if state.hiddenColumns[b.Entity] == nil {
				state.hiddenColumns[b.Entity] = map[string]bool{}
			}
			col := b.Column
			if b.Part != "" {
				col = b.Part + "." + b.Column
			}
			state.hiddenColumns[b.Entity][col] = true
		}
		hidden = append(hidden, security.HiddenField{Entity: b.Entity, Part: b.Part, Column: b.Column})
	}
	if len(hidden) > 0 || replaceHidden {
		ctx = security.WithHiddenFields(ctx, hidden)
	}
	return context.WithValue(ctx, snapshotKey{}, state), nil
}

func Hidden(ctx context.Context, entity, part, name string) bool {
	s, _ := ctx.Value(snapshotKey{}).(*snapshot)
	return s != nil && s.hidden[entity][part+"."+name]
}

func HasHidden(ctx context.Context, entity string) bool {
	s, _ := ctx.Value(snapshotKey{}).(*snapshot)
	return s != nil && len(s.hidden[entity]) > 0
}

// EntityHidden reports whether a disabled option takes the whole entity away.
func EntityHidden(ctx context.Context, entity string) bool { return Hidden(ctx, entity, "", "") }

// ColumnHidden reports whether a disabled functional option hides a column (or
// part.column policy key) on entity. User FLS denials return false.
func ColumnHidden(ctx context.Context, entity, column string) bool {
	s, _ := ctx.Value(snapshotKey{}).(*snapshot)
	return s != nil && s.hiddenColumns[entity][column]
}

// HasHiddenColumns reports whether any field option is currently disabled.
func HasHiddenColumns(ctx context.Context) bool {
	s, _ := ctx.Value(snapshotKey{}).(*snapshot)
	return s != nil && len(s.hiddenColumns) > 0
}

// HiddenFields returns the tenant's predicate when a projection is needed.
func HiddenFields(ctx context.Context) func(string, string, string) bool {
	s, _ := ctx.Value(snapshotKey{}).(*snapshot)
	if s == nil || len(s.hidden) == 0 {
		return nil
	}
	return func(entity, part, name string) bool { return s.hidden[entity][part+"."+name] }
}
