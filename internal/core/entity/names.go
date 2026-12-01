package entity

import (
	"fmt"
	"strings"
	"unicode"
)

// SnakeCase is the column of a json name, as the frontend's filters and
// field policies derive it (camelToSnake).
func SnakeCase(name string) string {
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// TablePartFilterPrefixes maps each accepted filter prefix to the part's
// JSON name. SQL filters and field policies use the same registration rules.
type TablePartFilterPrefixes map[string]string

func (p TablePartFilterPrefixes) Register(name string) error {
	alias := SnakeCase(name)
	for _, prefix := range [2]string{name, alias} {
		if existing, ok := p[prefix]; ok {
			return fmt.Errorf("part filter prefix %q conflicts between parts %q and %q", prefix, existing, name)
		}
	}
	p[name], p[alias] = name, name
	return nil
}
