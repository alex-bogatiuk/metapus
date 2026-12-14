package postgres

import (
	"iter"
	"reflect"
	"sync"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

// ExtractDBColumns extracts all column names from struct "db" tags.
// It handles embedded structs (like entity.Catalog) recursively.
// This function is called once at initialization time, so reflection overhead is acceptable.
//
// Usage:
//
//	columns := ExtractDBColumns[currency.Currency]()
//	// Returns: ["id", "code", "name", "iso_code", "symbol", ...]
func ExtractDBColumns[T any]() []string {
	var zero T
	t := reflect.TypeOf(zero)
	return extractColumnsFromType(t)
}

// extractColumnsFromType recursively extracts column names from a type.
func extractColumnsFromType(t reflect.Type) []string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return nil
	}

	var cols []string

	for field := range t.Fields() {

		// Handle embedded structs (e.g., entity.Catalog, entity.BaseCatalog)
		if field.Anonymous {
			embeddedCols := extractColumnsFromType(field.Type)
			cols = append(cols, embeddedCols...)
			continue
		}

		tag := field.Tag.Get("db")
		if tag == "" || tag == "-" {
			continue
		}

		if field.Type == reflect.TypeFor[entity.TypedRef]() {
			cols = append(cols, tag+"_type", tag+"_id")
			continue
		}
		cols = append(cols, tag)
	}

	return cols
}

// flatFieldInfo contains a pre-computed accessor for a struct field,
// including fields from embedded structs. The index path is a chain of
// field indices from outermost to innermost struct, compatible with
// reflect.Value.FieldByIndex for direct access without recursion.
type flatFieldInfo struct {
	indexPath []int  // e.g. [0, 2] means Struct.Field(0).Field(2)
	dbTag     string // Database column name from "db" struct tag
}

// flatTypeMetadata contains the fully flattened field list for a struct type,
// computed once and cached for all subsequent StructToMap calls.
type flatTypeMetadata struct {
	fields []flatFieldInfo
	refs   map[string]bool
}

// Global cache for flattened type metadata (thread-safe).
var (
	flatTypeCache sync.Map // map[reflect.Type]*flatTypeMetadata
)

// getOrCreateFlatMetadata returns cached flat metadata or creates it.
// First call for a type does full reflection walk (including embedded structs).
// All subsequent calls return the cached flat list — O(1) lookup + O(N) field access.
func getOrCreateFlatMetadata(t reflect.Type) *flatTypeMetadata {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if cached, ok := flatTypeCache.Load(t); ok {
		return cached.(*flatTypeMetadata)
	}

	meta := &flatTypeMetadata{}
	if t.Kind() == reflect.Struct {
		meta.fields = flattenFields(t)
		for _, f := range meta.fields {
			if t.FieldByIndex(f.indexPath).Type == reflect.TypeFor[entity.TypedRef]() {
				if meta.refs == nil {
					meta.refs = map[string]bool{}
				}
				meta.refs[f.dbTag] = true
			}
		}
	}

	flatTypeCache.Store(t, meta)
	return meta
}

// StructFieldsWithEmbedded walks a struct's declared fields in storage order,
// descending into embedded structs without dropping shadowed fields. Every
// field carries its full index path from the root struct.
func StructFieldsWithEmbedded(t reflect.Type) iter.Seq[reflect.StructField] {
	return func(yield func(reflect.StructField) bool) {
		walkStructFieldsWithEmbedded(t, nil, yield)
	}
}

func walkStructFieldsWithEmbedded(t reflect.Type, parentPath []int, yield func(reflect.StructField) bool) bool {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		field.Index = append(append([]int(nil), parentPath...), i)
		if !yield(field) {
			return false
		}
		if field.Anonymous {
			embedded := field.Type
			if embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct && !walkStructFieldsWithEmbedded(embedded, field.Index, yield) {
				return false
			}
		}
	}
	return true
}

func flattenFields(t reflect.Type) []flatFieldInfo {
	var result []flatFieldInfo
	for field := range StructFieldsWithEmbedded(t) {
		tag := field.Tag.Get("db")
		if field.Anonymous || tag == "" || tag == "-" {
			continue
		}
		result = append(result, flatFieldInfo{indexPath: field.Index, dbTag: tag})
	}
	return result
}

// StructToMap converts a struct to a map using "db" tags.
// It only includes fields that have a "db" tag and are not ignored ("-").
//
// Performance: Uses cached FLAT type metadata — embedded structs are resolved
// at cache-build time, not at every call. The hot path is a single loop over
// pre-computed index paths with direct FieldByIndex access, eliminating:
//   - recursive StructToMap calls for embedded structs
//   - intermediate map allocations and merging
//
// First call for a type does full reflection walk. All subsequent calls
// use the cached flat field list — the only per-call reflection is
// FieldByIndex().Interface() for each mapped field.
func StructToMap(v any) map[string]any {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}

	if rv.Kind() != reflect.Struct {
		return nil
	}

	meta := getOrCreateFlatMetadata(rv.Type())

	// Pre-allocate result map with exact capacity
	res := make(map[string]any, len(meta.fields))

	// Single flat loop — no recursion, no intermediate maps
	for _, fi := range meta.fields {
		value := rv.FieldByIndex(fi.indexPath).Interface()
		if ref, ok := value.(entity.TypedRef); ok {
			var name, target any
			if !ref.IsZero() {
				name, target = ref.Type, ref.ID
			}
			res[fi.dbTag+"_type"], res[fi.dbTag+"_id"] = name, target
			continue
		}
		res[fi.dbTag] = value
	}

	return res
}

// StringField returns the value of v's string-kind field with the db tag
// column, and whether v has one.
func StringField(v any, column string) (string, bool) {
	field, ok := fieldByDBTag(v, column)
	if !ok || field.Kind() != reflect.String {
		return "", false
	}
	return field.String(), true
}

// SetStringField sets v's string-kind field with the db tag column to value;
// v must be a pointer to a struct. It reports whether v has the field.
func SetStringField(v any, column, value string) bool {
	field, ok := fieldByDBTag(v, column)
	if !ok || field.Kind() != reflect.String || !field.CanSet() {
		return false
	}
	field.SetString(value)
	return true
}

func fieldByDBTag(v any, column string) (reflect.Value, bool) {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	for _, fi := range getOrCreateFlatMetadata(rv.Type()).fields {
		if fi.dbTag == column {
			field := rv.FieldByIndex(fi.indexPath)
			return field, true
		}
	}
	return reflect.Value{}, false
}
