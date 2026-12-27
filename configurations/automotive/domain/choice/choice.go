// Package choice keeps the values of a document's field with their names for
// people: the form offers them, the document checks them, a print form shows them.
package choice

import "slices"

type Choice[T ~string] struct {
	Value T
	Label string
}

type List[T ~string] []Choice[T]

// Has tells whether the value is in the list.
func (l List[T]) Has(value T) bool {
	return slices.ContainsFunc(l, func(c Choice[T]) bool { return c.Value == value })
}

// Label names a value, empty for one that is not in the list.
func (l List[T]) Label(value T) string {
	for _, c := range l {
		if c.Value == value {
			return c.Label
		}
	}
	return ""
}
