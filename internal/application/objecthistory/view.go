package objecthistory

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// Page is a page of an object's history as its reader may see it, newest
// first. Records closed to the reader are left out, so a page may be shorter
// than asked for, or empty with more pages after it.
type Page struct {
	Items      []Record `json:"items"`
	NextCursor string   `json:"nextCursor,omitempty"`
}

// Record is one write of the object. Author is empty for the system. Totals
// are the amounts of a document that follow from its lines.
type Record struct {
	ID     id.ID     `json:"id"`
	At     time.Time `json:"at"`
	Author string    `json:"author,omitempty"`
	Title  string    `json:"title"`
	Fields []Change  `json:"fields"`
	Parts  []Part    `json:"parts"`
	Totals []Change  `json:"totals"`
}

// Change is a changed field. A hidden one is a secret: it has no values. A
// column of an added line has only New, one of a removed line only Old.
type Change struct {
	Label  string `json:"label"`
	Old    *Value `json:"old,omitempty"`
	New    *Value `json:"new,omitempty"`
	Hidden bool   `json:"hidden"`
}

// ValueKind says how a client writes a value.
type ValueKind string

const (
	// KindText is ready text: a name, a label, "Да".
	KindText ValueKind = "text"
	// KindNumber, KindMoney, KindDate and KindDatetime are written by the
	// person's own settings. Money is in minor units of Value.DecimalPlaces.
	KindNumber   ValueKind = "number"
	KindMoney    ValueKind = "money"
	KindDate     ValueKind = "date"
	KindDatetime ValueKind = "datetime"
	KindEmpty    ValueKind = "empty"
	// KindUnavailable is an object that is deleted or closed to the reader, or
	// an amount in a currency closed to them.
	KindUnavailable ValueKind = "unavailable"
)

// Value is a value of a field at some moment.
type Value struct {
	Kind          ValueKind `json:"kind"`
	Text          string    `json:"text"`
	DecimalPlaces *int      `json:"decimalPlaces,omitempty"`
}

// Part are the changed lines of a table part. Omitted lines changed too, but
// the record would have been too large with their values.
type Part struct {
	Label   string `json:"label"`
	Lines   []Line `json:"lines"`
	Omitted int    `json:"omitted"`
}

// LineKind is what happened to a line.
type LineKind string

const (
	LineAdded   LineKind = "added"
	LineRemoved LineKind = "removed"
	LineChanged LineKind = "changed"
)

// Line is one line with its changed columns, all the filled ones for an added
// or a removed line.
type Line struct {
	Kind    LineKind `json:"kind"`
	Title   string   `json:"title"`
	Changes []Change `json:"changes"`
}
