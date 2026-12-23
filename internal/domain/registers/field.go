package registers

import (
	"cmp"
	"context"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
)

// FieldType is how a field of a register is stored and shown.
type FieldType string

const (
	// FieldRef is a reference to a catalog or document (id.ID, uuid).
	FieldRef FieldType = "ref"
	// FieldTypedRef is a composite reference (entity.TypedRef): the type and
	// the ID of its object in two columns.
	FieldTypedRef FieldType = "typed_ref"
	// FieldText is a string (text). One of a type registered with
	// metadata.RegisterEnum is shown by its label.
	FieldText FieldType = "text"
	// FieldDate is a calendar day (types.Date, date).
	FieldDate FieldType = "date"
	// FieldQuantity is a types.Quantity (bigint, 4 decimal places).
	FieldQuantity FieldType = "quantity"
	// FieldAmount is a types.MinorUnits (bigint in minor units of the
	// currency another field names).
	FieldAmount FieldType = "amount"
	// FieldFlag is a bool (boolean); only information registers keep one.
	FieldFlag FieldType = "flag"
)

// TypeOf is how a register keeps a field of the Go type t.
func TypeOf(t reflect.Type) (FieldType, bool) {
	switch {
	case t == reflect.TypeFor[entity.TypedRef]():
		return FieldTypedRef, true
	case t == reflect.TypeFor[id.ID]():
		return FieldRef, true
	case t == reflect.TypeFor[types.Quantity]():
		return FieldQuantity, true
	case t == reflect.TypeFor[types.MinorUnits]():
		return FieldAmount, true
	case t == reflect.TypeFor[types.Date]():
		return FieldDate, true
	case t.Kind() == reflect.String:
		return FieldText, true
	case t.Kind() == reflect.Bool:
		return FieldFlag, true
	}
	return "", false
}

// PhysicalColumn is a column of a register's table.
type PhysicalColumn struct{ Column, SQLType string }

// Columns are the columns that keep a field named column.
func (t FieldType) Columns(column string) []PhysicalColumn {
	switch t {
	case FieldTypedRef:
		return []PhysicalColumn{{column + "_type", "text"}, {column + "_id", "uuid"}}
	case FieldRef:
		return []PhysicalColumn{{column, "uuid"}}
	case FieldText:
		return []PhysicalColumn{{column, "text"}}
	case FieldDate:
		return []PhysicalColumn{{column, "date"}}
	case FieldFlag:
		return []PhysicalColumn{{column, "boolean"}}
	default:
		return []PhysicalColumn{{column, "bigint"}}
	}
}

var (
	namePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	tablePattern = regexp.MustCompile(`^reg_[a-z0-9_]+$`)
)

// ValidColumn reports whether column names a column.
func ValidColumn(column string) bool { return namePattern.MatchString(column) }

// CheckNames reports the mistakes in a register's key, label and table.
func CheckNames(key, label, table string, add func(string, ...any)) {
	if !namePattern.MatchString(key) {
		add("key %q is not snake case", key)
	}
	if strings.TrimSpace(label) == "" {
		add("the label is empty")
	}
	if !tablePattern.MatchString(table) {
		add("table %q does not start with reg_ or is not snake case", table)
	}
}

// RefTargets is what a register knows of the objects its composite
// references point at. The platform sets it when it assembles the registers.
type RefTargets struct {
	lockRank map[string]int
	names    map[string]string
}

// SetLockOrder records the platform's global table lock order (targets
// before sources): register writes lock references in the order of
// MarkedObjectsRepo and the reference guard.
func (t *RefTargets) SetLockOrder(tables []string) {
	t.lockRank = make(map[string]int, len(tables))
	for i, table := range tables {
		if _, ok := t.lockRank[table]; !ok {
			t.lockRank[table] = i
		}
	}
}

// SetRefNames records the entity names of the keys meta:"ref:<key>" uses:
// a recorder's ordinary references are compared with the composite ones.
func (t *RefTargets) SetRefNames(names map[string]string) { t.names = maps.Clone(names) }

// StoredReferences are the objects the saved document stored refers to.
func (t *RefTargets) StoredReferences(stored posting.Postable) map[entity.TypedRef]bool {
	return posting.StoredReferences(stored, t.names)
}

// OrderedTables returns the target tables in the global lock order; tables
// outside it follow by name.
func (t *RefTargets) OrderedTables(targets map[string]map[id.ID]string) []string {
	return slices.SortedFunc(maps.Keys(targets), func(a, b string) int {
		ra, oka := t.lockRank[a]
		rb, okb := t.lockRank[b]
		switch {
		case oka && okb:
			return cmp.Compare(ra, rb)
		case oka:
			return -1
		case okb:
			return 1
		default:
			return strings.Compare(a, b)
		}
	})
}

// LockPlanned locks the planned targets through store. A store that cannot
// lock leaves ctx as it is.
func (t *RefTargets) LockPlanned(ctx context.Context, store any, source entity.TypedRef, exists bool, refs []posting.PlannedTypedRef) (context.Context, error) {
	locker, ok := store.(interface {
		LockTypedRefs(ctx context.Context, order func(map[string]map[id.ID]string) []string, source entity.TypedRef, exists bool, refs []posting.PlannedTypedRef) (context.Context, error)
	})
	if !ok {
		return ctx, nil
	}
	return locker.LockTypedRefs(ctx, t.OrderedTables, source, exists, refs)
}
