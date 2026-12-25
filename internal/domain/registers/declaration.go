// Package registers interprets the field declarations common to accumulation
// and information registers.
package registers

import (
	"reflect"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accounting"
)

// Declaration resolves currency=accounting once, before the schema is
// published. Storage, access policies and reports see ordinary field names.
type Declaration struct {
	unitIndex []int
	usesUnit  bool
}

var _currencyField = reflect.TypeFor[accounting.Unit]().Field(0)

// Field expands an embedded accounting.Unit and parses the register tag.
// The unit groups balances, but is a value of an information record.
func (d *Declaration) Field(field reflect.StructField, unitRole string, add func(string, ...any)) (reflect.StructField, string, map[string]string) {
	if field.Type == reflect.TypeFor[accounting.Unit]() {
		if !field.Anonymous || field.Tag != "" {
			add("embed accounting.Unit without tags")
		}
		unit := _currencyField
		unit.Index = slices.Concat(field.Index, unit.Index)
		d.unitIndex = unit.Index
		return unit, unitRole, nil
	}
	parts := strings.Split(field.Tag.Get("register"), ",")
	role := strings.TrimSpace(parts[0])
	var options map[string]string
	for _, part := range parts[1:] {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		if options == nil {
			options = map[string]string{}
		}
		if _, ok := options[name]; ok {
			add("field %s: repeated option %s", field.Name, name)
		}
		if name == "currency" && value == "accounting" {
			d.usesUnit = true
			value = _currencyField.Tag.Get("db")
		}
		options[name] = value
	}
	return field, role, options
}

func (d Declaration) Check(add func(string, ...any)) {
	if d.usesUnit && d.unitIndex == nil {
		add("currency=accounting requires an embedded accounting.Unit")
	}
	if !d.usesUnit && d.unitIndex != nil {
		add("accounting.Unit requires a resource with currency=accounting")
	}
}

// AccountingColumn is empty when there are no accounting amounts.
func (d Declaration) AccountingColumn() string {
	if d.unitIndex == nil {
		return ""
	}
	return _currencyField.Tag.Get("db")
}

func (d Declaration) ValidateUnit(row reflect.Value) error {
	if d.unitIndex != nil && id.IsNil(row.FieldByIndex(d.unitIndex).Interface().(id.ID)) {
		return apperror.NewValidation("Укажите валюту учёта движения или записи").WithDetail("field", d.AccountingColumn())
	}
	return nil
}

// JSONName is the field's name in metadata and CEL. taken holds the names
// already given.
func JSONName(field reflect.StructField, taken map[string]bool, add func(string, ...any)) string {
	tag, present := field.Tag.Lookup("json")
	name, _, _ := strings.Cut(tag, ",")
	switch {
	case !present:
		add("field %s has no json tag", field.Name)
	case name == "-":
		add("field %s is excluded from JSON", field.Name)
	case name == "":
		add("field %s has an empty JSON name", field.Name)
	case taken[name]:
		add("JSON name %q of field %s is taken", name, field.Name)
	default:
		taken[name] = true
	}
	return name
}

func Meta(field reflect.StructField, key string) string {
	for part := range strings.SplitSeq(field.Tag.Get("meta"), ",") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(part), key+":"); ok {
			return value
		}
	}
	return ""
}
