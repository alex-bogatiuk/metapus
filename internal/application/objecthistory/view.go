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
// column of an added line has only New, one of a removed line only Old. A
// derived one is an amount of a line that follows from its other columns.
type Change struct {
	Label   string `json:"label"`
	Old     *Value `json:"old,omitempty"`
	New     *Value `json:"new,omitempty"`
	Hidden  bool   `json:"hidden"`
	Derived bool   `json:"derived"`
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
	// LineSame is a line of a version the write did not touch.
	LineSame LineKind = "same"
)

// Line is one line with its changed columns, all the filled ones for an added
// or a removed line. No is the number the line had at that moment: lines move,
// so it may have another one today. Title is the object that names the line,
// empty when none does; Was is the one before it when the write replaced it.
type Line struct {
	Kind    LineKind `json:"kind"`
	No      int      `json:"no"`
	Title   string   `json:"title"`
	Was     *Value   `json:"was,omitempty"`
	Changes []Change `json:"changes"`
}

// Version is an object right after one of its writes: the lines of its table
// parts, each beside what the write made of it, and the amounts of a document
// that follow from them, with Old when the write changed one. The changed
// fields of the header are in the Record.
type Version struct {
	Parts  []VersionPart `json:"parts"`
	Totals []Change      `json:"totals"`
}

// VersionPart is a table part of a version with the columns that hold
// something. Without Complete the lines of that moment are not known, and
// there are only the ones the record kept; a cell it did not keep has no
// value. Omitted lines changed too, but the record would have been too large
// with their values.
type VersionPart struct {
	Label    string          `json:"label"`
	Columns  []VersionColumn `json:"columns"`
	Lines    []VersionLine   `json:"lines"`
	Complete bool            `json:"complete"`
	Omitted  int             `json:"omitted"`
}

// VersionColumn is a column of a table part. The one that Names holds the
// object a line is called by.
type VersionColumn struct {
	Label   string `json:"label"`
	Numeric bool   `json:"numeric"`
	Names   bool   `json:"names"`
}

// VersionLine is a line in the order of the version; a removed one stands where
// it was, with the number it had. Cells go by VersionPart.Columns.
type VersionLine struct {
	Kind  LineKind      `json:"kind"`
	No    int           `json:"no"`
	Cells []VersionCell `json:"cells"`
}

// VersionCell is a value of a line. Was is the one before the write, when the
// write changed it. A hidden one is a changed secret: it has no values. A
// derived one follows from the other columns.
type VersionCell struct {
	Value   *Value `json:"value,omitempty"`
	Was     *Value `json:"was,omitempty"`
	Hidden  bool   `json:"hidden"`
	Derived bool   `json:"derived"`
}
