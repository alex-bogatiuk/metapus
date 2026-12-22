package httpvalue

import "reflect"

// PresentCarrier is implemented by Present[T] so jsoncodec invokes the Present
// marshaler only for Present[T] fields instead of inspecting every JSON value.
type PresentCarrier interface {
	PresentValue() any
}

// Present distinguishes an omitted output field (Set is false) from an
// included value, including false, 0, "", "0" and explicit null for pointer or
// nullable T. Pair with json:"...,omitzero" and jsoncodec marshaling.
type Present[T any] struct {
	Value T
	Set   bool `httpvalue:"present"`
}

// PresentOf wraps an included output value.
func PresentOf[T any](value T) Present[T] {
	return Present[T]{Value: value, Set: true}
}

// IsZero reports whether the field is omitted so json:",omitzero" skips it
// while preserving zero inner values (false, 0, "", nil) when Set is true.
func (p Present[T]) IsZero() bool { return !p.Set }

// PresentValue returns the wrapped value for jsoncodec marshaling.
func (p Present[T]) PresentValue() any { return p.Value }

// PresentType builds the same field layout for contract reflection of output
// DTOs derived from model fields at run time (see contracts/generator.go).
func PresentType(elem reflect.Type) reflect.Type {
	template := reflect.TypeFor[Present[struct{}]]()
	value := template.Field(0)
	value.Type = elem
	return reflect.StructOf([]reflect.StructField{value, template.Field(1)})
}

// PresentElement identifies both declared Present[T] and derived PresentType
// values and returns the wrapped element type.
func PresentElement(t reflect.Type) (reflect.Type, bool) {
	if t == nil || t.Kind() != reflect.Struct || t.NumField() != 2 {
		return nil, false
	}
	value, set := t.Field(0), t.Field(1)
	if value.Name != "Value" || set.Name != "Set" || set.Type.Kind() != reflect.Bool || set.Tag.Get("httpvalue") != "present" {
		return nil, false
	}
	return value.Type, true
}

// ProjectedField is one pre-validated key/value pair of a projected JSON object.
type ProjectedField struct {
	Name  string
	Value any
}

// ProjectedObject serializes a flat JSON object whose keys were selected by a
// projection plan, preserving jsoncodec semantics (MinorUnits, explicit null,
// false, 0, "") without per-row runtime struct allocation.
type ProjectedObject []ProjectedField
