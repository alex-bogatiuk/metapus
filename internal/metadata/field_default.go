package metadata

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// fieldDefault reads meta:"default:<value>", the value a form puts into a new
// record or line. def must already carry the field's type. A value the form
// could not write back is a mistake in the model, so it panics at registration.
func fieldDefault(def *FieldDef, field reflect.StructField, owner string) string {
	value, ok := metaLookup(field, "default")
	if !ok {
		return ""
	}
	if err := checkFieldDefault(def, field, value); err != nil {
		panic(fmt.Sprintf("%s.%s: default %q: %v", owner, field.Name, value, err))
	}
	return value
}

func checkFieldDefault(def *FieldDef, field reflect.StructField, value string) error {
	if def.ReadOnly || def.WriteOnly {
		return fmt.Errorf("the form does not fill a read-only, calculated or write-only field")
	}
	if value == "" {
		return fmt.Errorf("the value is empty")
	}
	actual := field.Type
	if actual.Kind() == reflect.Pointer {
		actual = actual.Elem()
	}
	var err error
	switch {
	case actual == rawAmountType:
		return fmt.Errorf("an amount in raw units depends on its token")
	case def.Type == TypeString, def.Type == TypeText:
	case def.Type == TypeEnum:
		if !slices.ContainsFunc(def.EnumValues, func(v EnumValue) bool { return v.Value == value }) {
			return fmt.Errorf("not a value of the enum")
		}
	case def.Type == TypeBoolean:
		if value != "true" && value != "false" {
			return fmt.Errorf("expected true or false")
		}
	case def.Type == TypeInteger:
		// 54 bits: the form holds integers as JavaScript numbers.
		_, err = strconv.ParseInt(value, 10, 54)
	case def.Type == TypeNumber, def.Type == TypeDecimal:
		if strings.ContainsAny(value, "eE") {
			return fmt.Errorf("expected plain decimal notation")
		}
		_, err = decimal.NewFromString(value)
	default:
		return fmt.Errorf("fields of type %s have no default", def.Type)
	}
	return err
}
