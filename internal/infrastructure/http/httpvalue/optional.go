package httpvalue

import (
	"encoding/json/jsontext"
	"errors"
	"reflect"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// Optional distinguishes an omitted field (Set is false) from null (Set
// is true and Value is nil) and a supplied value.
type Optional[T any] struct {
	Value *T
	Set   bool `httpvalue:"optional"`
}

func (o *Optional[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var value *T
	if err := json.UnmarshalDecode(dec, &value); err != nil {
		return err
	}
	*o = Optional[T]{Value: value, Set: true}
	return nil
}

// OptionalType builds the same layout for DTOs derived from model fields
// at run time. Use OptionalDecoding when decoding those DTOs.
func OptionalType(elem reflect.Type) reflect.Type {
	template := reflect.TypeFor[Optional[struct{}]]()
	value := template.Field(0)
	value.Type = reflect.PointerTo(elem)
	return reflect.StructOf([]reflect.StructField{value, template.Field(1)})
}

// OptionalElement identifies both declared and derived optional values.
func OptionalElement(t reflect.Type) (reflect.Type, bool) {
	if t.Kind() != reflect.Struct || t.NumField() != 2 {
		return nil, false
	}
	value, set := t.Field(0), t.Field(1)
	if value.Name != "Value" || value.Type.Kind() != reflect.Pointer ||
		set.Name != "Set" || set.Type.Kind() != reflect.Bool || set.Tag.Get("httpvalue") != "optional" {
		return nil, false
	}
	return value.Type.Elem(), true
}

// OptionalDecoding decodes the run-time layout, retaining the JSON options
// of the enclosing DTO (including strict member validation).
func OptionalDecoding() json.Options { return _optionalDecoding }

var _optionalDecoding = json.UnmarshalFromOption(func(dec *jsontext.Decoder, target any) error {
	dst := reflect.ValueOf(target).Elem()
	if dst.Type().Name() != "" {
		return errors.ErrUnsupported
	}
	if _, ok := OptionalElement(dst.Type()); !ok {
		return errors.ErrUnsupported
	}
	if err := json.UnmarshalDecode(dec, dst.Field(0).Addr().Interface()); err != nil {
		return err
	}
	dst.Field(1).SetBool(true)
	return nil
})
