package information

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
)

// PhysicalColumns are the columns that keep the field.
func (f Field) PhysicalColumns() []registers.PhysicalColumn { return f.Type.Columns(f.Column) }

// Columns are their names.
func (f Field) Columns() []string {
	physical := f.PhysicalColumns()
	columns := make([]string, len(physical))
	for i, c := range physical {
		columns[i] = c.Column
	}
	return columns
}

func (f Field) appendValues(values []any, v reflect.Value) []any {
	return registers.AppendStored(values, v.FieldByIndex(f.index).Interface())
}

func (s *Schema) HasTypedRefs() bool {
	typed := func(f Field) bool { return f.Type == registers.FieldTypedRef }
	return slices.ContainsFunc(s.Dimensions, typed) || slices.ContainsFunc(s.Resources, typed)
}

// BindTypedRefs resolves declaration keys to entity names and trusted SQL tables at assembly.
func (s *Schema) BindTypedRefs(resolve func(string, []string) []string, tables map[string]string) {
	for _, fields := range [][]Field{s.Dimensions, s.Resources} {
		for i := range fields {
			f := &fields[i]
			if f.Type != registers.FieldTypedRef {
				continue
			}
			names := resolve(s.Key+"."+f.Column, slices.Clone(f.refKeys))
			if f.targets != nil {
				for _, name := range names {
					if f.targets[name] != tables[name] {
						panic(s.Key + "." + f.Column + ": inconsistent reference table")
					}
				}
				if !slices.Equal(names, f.AllowedRefTypes) {
					panic(s.Key + "." + f.Column + ": inconsistent reference types")
				}
				continue
			}
			f.targets = map[string]string{}
			for _, name := range names {
				if tables[name] == "" {
					panic(s.Key + "." + f.Column + ": missing table for " + name)
				}
				f.targets[name] = tables[name]
			}
			f.AllowedRefTypes = names
		}
	}
}

func (f Field) Reference(record Record) (entity.TypedRef, string) {
	ref := reflect.ValueOf(record).Elem().FieldByIndex(f.index).Interface().(entity.TypedRef)
	return ref, f.targets[ref.Type]
}

func (f Field) validate(ref entity.TypedRef) error {
	if ref.IsZero() && f.Optional {
		return nil
	}
	if ref.IsZero() || ref.Validate() != nil || !slices.Contains(f.AllowedRefTypes, ref.Type) {
		return apperror.NewValidation("Недопустимая ссылка").WithDetail("field", f.Column)
	}
	return nil
}

// validate refuses a record with an empty dimension that is not optional or
// a composite reference its field does not admit; keyOnly leaves the
// resources unchecked.
func (s *Schema) validate(record Record, keyOnly bool) error {
	v := reflect.ValueOf(record).Elem()
	for _, f := range s.Dimensions {
		if !f.Optional && registers.Empty(v.FieldByIndex(f.index).Interface()) {
			return registers.Unfilled(s.Label, f.Label, f.Column)
		}
	}
	for _, fields := range [][]Field{s.Dimensions, s.Resources} {
		for _, f := range fields {
			if f.Type == registers.FieldTypedRef {
				ref, _ := f.Reference(record)
				if err := f.validate(ref); err != nil {
					return err
				}
			}
		}
		if keyOnly {
			break
		}
	}
	return nil
}

func (f Field) matches(column string) bool {
	return column == f.Column || f.Type == registers.FieldTypedRef && column == f.Column+"_type"
}

func (s *Schema) checkFilter(column string, value any) error {
	for _, fields := range [][]Field{s.Dimensions, s.Resources} {
		for _, f := range fields {
			if !f.matches(column) {
				continue
			}
			if f.Type != registers.FieldTypedRef {
				switch value.(type) {
				case entity.TypedRef, []entity.TypedRef:
					return apperror.NewValidation("Поле не является составной ссылкой").WithDetail("field", column)
				}
				return nil
			}
			if column != f.Column {
				names, ok := value.([]string)
				if name, single := value.(string); single {
					names = []string{name}
					ok = true
				}
				if !ok || slices.ContainsFunc(names, func(name string) bool { return !slices.Contains(f.AllowedRefTypes, name) }) {
					return apperror.NewValidation("Недопустимый тип ссылки").WithDetail("field", f.Column)
				}
				return nil
			}
			switch v := value.(type) {
			case entity.TypedRef:
				return f.validate(v)
			case []entity.TypedRef:
				for _, ref := range v {
					if err := f.validate(ref); err != nil {
						return err
					}
				}
			default:
				return apperror.NewValidation("Укажите тип и объект ссылки").WithDetail("field", column)
			}
		}
	}
	return nil
}

// CollectTypedRefTargets validates and collects every polymorphic reference in
// records into targets[table][id] = fieldColumn, except a record's own recorder.
func (s *Schema) CollectTypedRefTargets(records []Record, targets map[string]map[id.ID]string) error {
	for _, f := range slices.Concat(s.Dimensions, s.Resources) {
		if f.Type != registers.FieldTypedRef {
			continue
		}
		for _, record := range records {
			ref, table := f.Reference(record)
			if ref.IsZero() && f.Optional {
				continue
			}
			if table == "" || ref.Validate() != nil {
				return apperror.NewValidation("Недопустимая ссылка").WithDetail("field", f.Column)
			}
			// A record that names its own recorder needs no lookup: the engine
			// holds the document, a new one is inserted later in the same
			// transaction, and CheckRecorder reads it back after the save.
			if h := record.Header(); !id.IsNil(h.RecorderID) && ref == entity.NewTypedRef(h.RecorderType, h.RecorderID) {
				continue
			}
			if targets[table] == nil {
				targets[table] = map[id.ID]string{}
			}
			targets[table][ref.ID] = f.Column
		}
	}
	return nil
}

// PlannedTypedRefs collects polymorphic reference targets from the planned
// movements of a Recorder information register.
func (r *Register[R]) PlannedTypedRefs(set *posting.MovementSet) ([]posting.PlannedTypedRef, error) {
	if !r.HasTypedRefs() {
		return nil, nil
	}
	raw, ok := set.Movements(r.schema.Key)
	if !ok {
		return nil, nil
	}
	plan, ok := raw.([]R)
	if !ok {
		return nil, fmt.Errorf("register %s records have type %T", r.schema.Key, raw)
	}
	if len(plan) == 0 {
		return nil, nil
	}
	var refs []posting.PlannedTypedRef
	for _, f := range slices.Concat(r.schema.Dimensions, r.schema.Resources) {
		if f.Type != registers.FieldTypedRef {
			continue
		}
		for i := range plan {
			ref, table := f.Reference(any(&plan[i]).(Record))
			if err := f.validate(ref); err != nil {
				return nil, err
			}
			if ref.IsZero() {
				continue
			}
			if table == "" {
				return nil, apperror.NewValidation("Недопустимая ссылка").WithDetail("field", f.Column)
			}
			refs = append(refs, posting.PlannedTypedRef{Ref: ref, Table: table, Field: r.schema.Key + "." + f.Column})
		}
	}
	return refs, nil
}

// LockPlannedTypedRefs locks planned polymorphic reference targets in global
// entity lock order through the bound store.
func (r *Register[R]) LockPlannedTypedRefs(ctx context.Context, source entity.TypedRef, exists bool, refs []posting.PlannedTypedRef) (context.Context, error) {
	store, err := r.storage()
	if err != nil {
		return ctx, err
	}
	return r.schema.LockPlanned(ctx, store, source, exists, refs)
}

func (r *Register[R]) HasTypedRefs() bool {
	return r.schema.Mode == Recorder && r.schema.HasTypedRefs()
}

// CheckRecorder verifies the final stored rows against the saved document.
func (r *Register[R]) CheckRecorder(ctx context.Context, stored posting.Postable) error {
	rows, err := r.RecordsOf(ctx, stored.GetID())
	if err != nil {
		return err
	}
	allowed := r.schema.StoredReferences(stored)
	for _, f := range slices.Concat(r.schema.Dimensions, r.schema.Resources) {
		if f.Type != registers.FieldTypedRef {
			continue
		}
		for i := range rows {
			ref, _ := f.Reference(any(&rows[i]).(Record))
			if ref.IsZero() && f.Optional {
				continue
			}
			if !allowed[ref] || f.validate(ref) != nil {
				return apperror.NewValidation(fmt.Sprintf("%s.%s: ссылка отсутствует в документе", r.schema.Key, f.Column))
			}
		}
	}
	return nil
}
