package postgres

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
)

// ExtractFilterFields derives trusted filter storage semantics from actual Go
// types and db tags. An optional column whitelist restricts the exposed fields.
// It is used once when repositories are registered, never for each SQL row.
func ExtractFilterFields[T any](columns ...string) map[string]filter.FieldSpec {
	return ExtractFilterFieldsOf(reflect.TypeFor[T](), columns...)
}

// ExtractFilterFieldsOf is ExtractFilterFields for a type known at run time,
// such as the line type of a table part.
func ExtractFilterFieldsOf(model reflect.Type, columns ...string) map[string]filter.FieldSpec {
	refs := getOrCreateFlatMetadata(model).refs
	owner := model
	fields := make(map[string]filter.FieldSpec)
	var inspect func(reflect.Type)
	inspect = func(model reflect.Type) {
		for model.Kind() == reflect.Pointer {
			model = model.Elem()
		}
		if model.Kind() != reflect.Struct {
			return
		}
		for field := range model.Fields() {
			if field.Anonymous {
				inspect(field.Type)
				continue
			}
			column := field.Tag.Get("db")
			if column == "" || column == "-" {
				continue
			}
			if refs[column] {
				fields[column] = referenceSpec(owner, column, filter.TypedRefValue)
				fields[column+"_type"] = referenceSpec(owner, column, filter.RefTypeValue)
				continue
			}
			fieldType := field.Type
			for fieldType.Kind() == reflect.Pointer {
				fieldType = fieldType.Elem()
			}
			kind := filter.NativeValue
			switch fieldType {
			case reflect.TypeFor[types.MinorUnits]():
				kind = filter.MoneyValue
			case reflect.TypeFor[types.Quantity]():
				kind = filter.QuantityValue
			case reflect.TypeFor[time.Time](), reflect.TypeFor[types.Date]():
				// PostgreSQL infers date, timestamp or timestamptz from the physical column.
				kind = filter.DateValue
			}
			fields[column] = filter.FieldSpec{Kind: kind}
		}
	}
	inspect(model)
	if len(columns) == 0 {
		return fields
	}
	selected := make(map[string]filter.FieldSpec, len(columns))
	for _, column := range columns {
		base := column
		if !refs[base] {
			if name, ok := strings.CutSuffix(column, "_id"); ok {
				base = name
			} else {
				base = strings.TrimSuffix(column, "_type")
			}
		}
		if refs[base] {
			selected[base] = fields[base]
			selected[base+"_type"] = fields[base+"_type"]
			continue
		}
		spec, ok := fields[column]
		if !ok {
			panic(fmt.Sprintf("filter column %q is not declared by %v", column, model))
		}
		selected[column] = spec
	}
	return selected
}

func referenceSpec(owner reflect.Type, path string, kind filter.ValueKind) filter.FieldSpec {
	return filter.FieldSpec{Kind: kind, LookupTypes: func() []string { return domain.TypedFilterTypes(owner, path) }}
}

func PartFilterFields[T any](part string, fields map[string]filter.FieldSpec) map[string]filter.FieldSpec {
	return OwnedFilterFields(reflect.TypeFor[T](), part+".", fields)
}

// OwnedFilterFields binds fields stored outside the header to their owner’s reference declarations.
func OwnedFilterFields(owner reflect.Type, prefix string, fields map[string]filter.FieldSpec) map[string]filter.FieldSpec {
	out := maps.Clone(fields)
	for col, spec := range fields {
		if spec.IsReferencePair() {
			outKey := col
			if spec.Kind == filter.RefTypeValue {
				col = strings.TrimSuffix(col, "_type")
			}

			out[outKey] = referenceSpec(owner, prefix+col, spec.Kind)
		}
	}
	return out
}

// ListFilterBuilder reads only the tenant calendar, once, and only for a day predicate.
func ListFilterBuilder(ctx context.Context) pgfilter.Builder {
	return pgfilter.Builder{Zone: sync.OnceValues(func() (string, error) {
		var zone string
		err := MustGetTxManager(ctx).QueryRow(ctx, `SELECT COALESCE(NULLIF(general->>'timezone',''),'UTC') FROM sys_settings WHERE singleton`).Scan(&zone)
		if err != nil {
			return "", fmt.Errorf("read list calendar: %w", err)
		}
		if _, err = time.LoadLocation(zone); err != nil {
			return "UTC", nil
		}
		return zone, nil
	})}
}
