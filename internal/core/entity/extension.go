package entity

import (
	"reflect"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// Extensions are the values of an object's extensions: the fields an add-on
// declares for an object of its base or of the platform (registry.Extend).
// Each value is a pointer to the extension's struct (a header or a catalog
// item) or, for an extension of a table part's lines, a map of the lines'
// values by line ID, or a pointer to the slice of an add-on's own lines;
// at most one value per type. The values live in the
// extensions' own tables (<table of the object>__<add-on>, or <part
// table>__<add-on> by line_id), and are loaded and written with the object
// in its transaction; the object's own tables never hold them.
type Extensions []any

// Extensible is an object that carries extension values: every catalog and
// document, through BaseEntity.
type Extensible interface {
	ExtensionValues() *Extensions
}

// ExtensionValues returns the object's extension values.
func (b *BaseEntity) ExtensionValues() *Extensions { return &b.Extensions }

// Find returns the value whose type is t (a pointer to the extension's
// struct), or nil.
func (e Extensions) Find(t reflect.Type) any {
	for _, value := range e {
		if value != nil && reflect.TypeOf(value) == t {
			return value
		}
	}
	return nil
}

// Put sets value (a pointer to an extension's struct), replacing the value of
// the same type.
func (e *Extensions) Put(value any) {
	t := reflect.TypeOf(value)
	for i, existing := range *e {
		if existing != nil && reflect.TypeOf(existing) == t {
			(*e)[i] = value
			return
		}
	}
	*e = append(*e, value)
}

// ExtensionOf returns the object's value of the extension E, adding a zero
// one when the object has none yet: a new object, or one stored before the
// add-on was installed.
func ExtensionOf[E any](object Extensible) *E {
	values := object.ExtensionValues()
	if found, ok := values.Find(reflect.TypeFor[*E]()).(*E); ok {
		return found
	}
	value := new(E)
	values.Put(value)
	return value
}

// LineExtensionValues returns the rows of a line extension. Each extension
// occupies one slot of type map[id.ID]*E on the document.
func LineExtensionValues(object Extensible, model reflect.Type, create bool) reflect.Value {
	values := object.ExtensionValues()
	rowType := reflect.MapOf(reflect.TypeFor[id.ID](), reflect.PointerTo(model))
	if existing := values.Find(rowType); existing != nil {
		return reflect.ValueOf(existing)
	}
	if !create {
		return reflect.Zero(rowType)
	}
	rows := reflect.MakeMap(rowType)
	values.Put(rows.Interface())
	return rows
}

// AddedPartLines finds the slice of an add-on's table part. A missing slot
// is distinct from a slot containing an empty slice.
func AddedPartLines(object Extensible, line reflect.Type, create bool) reflect.Value {
	values := object.ExtensionValues()
	slice := reflect.SliceOf(line)
	if found := values.Find(reflect.PointerTo(slice)); found != nil {
		return reflect.ValueOf(found).Elem()
	}
	if !create {
		return reflect.Value{}
	}
	rows := reflect.New(slice)
	rows.Elem().Set(reflect.MakeSlice(slice, 0, 0))
	values.Put(rows.Interface())
	return rows.Elem()
}
