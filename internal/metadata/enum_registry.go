package metadata

import (
	"reflect"
	"sync"
)

// EnumValue represents a single value within an enumeration,
// conveying both its backend identifier and a human-readable label.
type EnumValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// EnumDef contains the ordered sequence of allowed enum values.
type EnumDef struct {
	Values []EnumValue
}

var (
	enumRegistryMu sync.RWMutex
	enumRegistry   = make(map[reflect.Type]EnumDef)
)

// RegisterEnum registers a generic, string-based enumeration type.
// The provided slice controls the order in which options render
// in frontend drop-downs and selection menus.
func RegisterEnum[T ~string](values []EnumValue) {
	t := reflect.TypeOf(T(""))
	enumRegistryMu.Lock()
	defer enumRegistryMu.Unlock()

	enumRegistry[t] = EnumDef{
		Values: values,
	}
}

// lookupEnum checks the enum registry for a given reflection type
// and safely returns the enum definition, if any was registered.
func lookupEnum(t reflect.Type) (EnumDef, bool) {
	enumRegistryMu.RLock()
	defer enumRegistryMu.RUnlock()

	def, exists := enumRegistry[t]
	return def, exists
}

// EnumValuesOf are the registered values of the enumeration type t, nil when
// t is no enumeration.
func EnumValuesOf(t reflect.Type) []EnumValue {
	if t == nil {
		return nil
	}
	def, _ := lookupEnum(t)
	return def.Values
}

// EnumLabelOf is the label of value among values. A value none of them names
// is returned as it is.
func EnumLabelOf(values []EnumValue, value any) any {
	if len(values) == 0 {
		return value
	}
	text := reflect.ValueOf(value)
	if text.Kind() != reflect.String {
		return value
	}
	for _, v := range values {
		if v.Value == text.String() {
			return v.Label
		}
	}
	return value
}

// EnumLabel returns the registered human-readable label of an enum value.
// Unregistered types and unknown values report false so callers can choose
// their own fallback instead of displaying an invented label.
func EnumLabel[T ~string](value T) (string, bool) {
	def, ok := lookupEnum(reflect.TypeOf(value))
	if !ok {
		return "", false
	}
	for _, v := range def.Values {
		if v.Value == string(value) {
			return v.Label, true
		}
	}
	return "", false
}
