// Package objecthistory is the history of catalog items and documents: what
// each write changed. The values are kept in the event log, in the transaction
// of the write.
package objecthistory

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/formula"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// MaxLines is how many lines of table parts one record keeps; the rest are
// counted. A loaded price list would otherwise fill the journal with itself.
const MaxLines = 500

// serviceColumns say how and when an object was written, not what it is. The
// posting and the deletion mark have events of their own.
var serviceColumns = []string{
	"id", "version", "deletion_mark", "posted", "posted_version",
	"created_at", "updated_at", "created_by", "updated_by",
	"line_id", "line_no", "document_id",
}

// Differ finds what differs between two versions of an object of one entity.
// It compares the fields the metadata describes and no others: a field nobody
// described cannot leak into the history.
type Differ struct {
	model  reflect.Type
	fields []field
	parts  []part
}

// field reads one value out of an object or a line.
type field struct {
	column    string
	index     []int
	extension reflect.Type // the add-on's struct that holds it; nil for own fields
	secret    bool
	reference bool
	keyed     bool // a map whose changed keys are recorded, not the whole
	// refill is the formula the form refills a column of a line by when any of
	// the columns it reads changes; places is the scale of its result.
	name   string
	refill *formula.Expr
	places int32
}

type part struct {
	name           string
	index          []int
	added          reflect.Type // line type of a part an add-on owns
	lineID, lineNo []int
	fields         []field
}

// NewDiffer prepares the comparison for an inspected entity with the fields
// and the table parts of its add-ons. It panics on metadata that does not
// describe the model, like other startup errors.
func NewDiffer(def metadata.EntityDef) *Differ {
	model := structOf(reflect.TypeOf(def.ReadModel))
	d := &Differ{model: model, fields: fieldsOf(def.Name, model, def.Fields)}
	for _, tp := range def.TableParts {
		p := part{name: tp.Name, added: tp.AddedModel}
		line := tp.AddedModel
		if line == nil {
			if tp.SQLTable == "" {
				continue // a derived collection is not stored with the object
			}
			collection := fieldNamed(def.Name, model, tp.Name)
			p.index, line = collection.Index, collection.Type.Elem()
		}
		owner := def.Name + "." + tp.Name
		p.lineID, p.lineNo = fieldNamed(owner, line, "lineId").Index, fieldNamed(owner, line, "lineNo").Index
		// A calculated column follows from the others, so it is not recorded.
		p.fields = fieldsOf(owner, line, slices.DeleteFunc(slices.Clone(tp.Columns), func(c metadata.FieldDef) bool { return c.Calc != "" }))
		d.parts = append(d.parts, p)
	}
	return d
}

func fieldsOf(owner string, model reflect.Type, defs []metadata.FieldDef) []field {
	var fields []field
	for _, def := range defs {
		column := def.PolicyColumn()
		stored := def.DBColumn != "" || def.Extension != nil && def.Extension.Column != ""
		if !stored || slices.Contains(serviceColumns, column) || def.Type == metadata.TypeID {
			continue
		}
		f := field{name: def.Name, column: column, reference: def.Type == metadata.TypeReference, keyed: column == "attributes"}
		if def.Recalc != "" && len(def.RecalcOn) == 0 {
			expr, err := formula.Parse(def.Recalc)
			if err != nil {
				panic(fmt.Sprintf("history of %s: %s: %v", owner, def.Name, err))
			}
			f.refill = expr
			if def.Type != metadata.TypeMoney && def.Type != metadata.TypeInteger {
				f.places = 4
			}
		}
		source := model
		if def.Extension != nil {
			source = def.Extension.Model
			f.extension = source
		}
		found := fieldNamed(owner, source, def.Name)
		f.index = found.Index
		// Bytes are never shown by the API: they hold files, keys and hashes.
		f.secret = def.WriteOnly || found.Type == reflect.TypeFor[[]byte]()
		fields = append(fields, f)
	}
	return fields
}

func structOf(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

func fieldNamed(owner string, model reflect.Type, name string) reflect.StructField {
	for _, f := range reflect.VisibleFields(model) {
		if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag == name && f.IsExported() {
			return f
		}
	}
	panic(fmt.Sprintf("history of %s: %v has no field %q", owner, model, name))
}

// Diff compares the stored version of an object with the written one.
func (d *Differ) Diff(before, after any) (eventlog.ObjectChanges, error) {
	was, now := reflect.Indirect(reflect.ValueOf(before)), reflect.Indirect(reflect.ValueOf(after))
	if !was.IsValid() || !now.IsValid() || was.Type() != d.model || now.Type() != d.model {
		return eventlog.ObjectChanges{}, fmt.Errorf("history of %v cannot compare %T with %T", d.model, before, after)
	}
	changes := eventlog.ObjectChanges{}
	var err error
	if changes.Fields, err = diffFields(d.fields, headerSource(before, was), headerSource(after, now)); err != nil {
		return eventlog.ObjectChanges{}, err
	}
	room := MaxLines
	for _, p := range d.parts {
		lines, changed, err := p.diff(before, after, was, now, &room)
		if err != nil {
			return eventlog.ObjectChanges{}, fmt.Errorf("%s: %w", p.name, err)
		}
		if changed {
			if changes.Parts == nil {
				changes.Parts = map[string]eventlog.PartChanges{}
			}
			changes.Parts[p.name] = lines
		}
	}
	return changes, nil
}

// source finds the struct a field lives in: the object or line itself or the
// value of an add-on. An add-on that has stored nothing yet gives zero values.
type source func(extension reflect.Type) reflect.Value

func headerSource(object any, own reflect.Value) source {
	return func(extension reflect.Type) reflect.Value {
		if extension == nil {
			return own
		}
		if extensible, ok := object.(entity.Extensible); ok {
			if value := extensible.ExtensionValues().Find(reflect.PointerTo(extension)); value != nil {
				return reflect.ValueOf(value).Elem()
			}
		}
		return reflect.Zero(extension)
	}
}

func lineSource(object any, own reflect.Value, lineID id.ID) source {
	return func(extension reflect.Type) reflect.Value {
		if extension == nil {
			return own
		}
		if extensible, ok := object.(entity.Extensible); ok {
			if row := entity.LineExtensionValues(extensible, extension, false).MapIndex(reflect.ValueOf(lineID)); row.IsValid() {
				return row.Elem()
			}
		}
		return reflect.Zero(extension)
	}
}

func diffFields(fields []field, before, after source) (map[string]eventlog.FieldChange, error) {
	var changes map[string]eventlog.FieldChange
	for _, f := range fields {
		was, now := before(f.extension).FieldByIndex(f.index), after(f.extension).FieldByIndex(f.index)
		if f.keyed {
			was, now = changedKeys(was, now), changedKeys(now, was)
		}
		old, err := encode(was)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.column, err)
		}
		current, err := encode(now)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.column, err)
		}
		if bytes.Equal(old, current) {
			continue
		}
		if changes == nil {
			changes = map[string]eventlog.FieldChange{}
		}
		if f.secret {
			changes[f.column] = eventlog.FieldChange{Hidden: true}
			continue
		}
		changes[f.column] = eventlog.FieldChange{Old: old, New: current}
	}
	return changes, nil
}

// changedKeys leaves in values the keys whose value differs in other.
func changedKeys(values, other reflect.Value) reflect.Value {
	left := reflect.MakeMap(values.Type())
	for key, value := range values.Seq2() {
		counterpart := other.MapIndex(key)
		if counterpart.IsValid() {
			a, errA := encode(value)
			b, errB := encode(counterpart)
			if errA == nil && errB == nil && bytes.Equal(a, b) {
				continue
			}
		}
		left.SetMapIndex(key, value)
	}
	return left
}

var null = json.RawMessage("null")

// encode gives a value the form the API sends it in, one per meaning: a value
// read from the database and the same one from a request must come out equal,
// though their time zones and the precision of their seconds differ.
func encode(value reflect.Value) (json.RawMessage, error) {
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return null, nil
		}
		value = value.Elem()
	}
	if value.IsZero() && emptyWhenZero(value) {
		return null, nil
	}
	if moment, ok := value.Interface().(time.Time); ok {
		value = reflect.ValueOf(moment.UTC().Truncate(time.Microsecond))
	}
	raw, err := json.MarshalDeterministic(value.Interface())
	if err != nil {
		return nil, fmt.Errorf("encode %v: %w", value.Type(), err)
	}
	switch value.Kind() {
	case reflect.Map, reflect.Slice:
		if raw, err = json.Canonicalize(raw); err != nil {
			return nil, err
		}
		if string(raw) == "{}" || string(raw) == "[]" {
			return null, nil
		}
	}
	return raw, nil
}

// emptyWhenZero tells an empty text, date or reference from a number 0 and a
// flag that is off, which are values.
func emptyWhenZero(value reflect.Value) bool {
	switch value.Type() {
	case reflect.TypeFor[id.ID](), reflect.TypeFor[entity.TypedRef](), reflect.TypeFor[time.Time](), reflect.TypeFor[types.Date]():
		return true
	}
	return value.Kind() == reflect.String
}

func (p part) lines(object any, own reflect.Value) reflect.Value {
	if p.added == nil {
		return own.FieldByIndex(p.index)
	}
	extensible, ok := object.(entity.Extensible)
	if !ok {
		return reflect.Value{}
	}
	return entity.AddedPartLines(extensible, p.added, false)
}

func (p part) diff(before, after any, was, now reflect.Value, room *int) (eventlog.PartChanges, bool, error) {
	var changes eventlog.PartChanges
	old, current := p.lines(before, was), p.lines(after, now)
	if !current.IsValid() {
		return changes, false, nil // the write left the part as it was
	}
	stored := map[id.ID]reflect.Value{}
	if old.IsValid() {
		for _, line := range old.Seq2() {
			stored[p.id(line)] = line
		}
	}
	keep := func(list *[]eventlog.LineChange, line eventlog.LineChange) {
		if *room == 0 {
			changes.Omitted++
			return
		}
		*room--
		*list = append(*list, line)
	}
	for _, line := range current.Seq2() {
		lineID := p.id(line)
		values := lineSource(after, line, lineID)
		change := eventlog.LineChange{LineID: lineID, LineNo: int(line.FieldByIndex(p.lineNo).Int())}
		previous, found := stored[lineID]
		if !found {
			var err error
			if change.Values, err = p.values(values); err != nil {
				return changes, false, err
			}
			keep(&changes.Added, change)
			continue
		}
		delete(stored, lineID)
		fields, err := diffFields(p.fields, lineSource(before, previous, lineID), values)
		if err != nil {
			return changes, false, err
		}
		if len(fields) == 0 {
			continue
		}
		if err := p.markDerived(fields, values); err != nil {
			return changes, false, err
		}
		change.Fields = fields
		if change.Key, err = p.key(values); err != nil {
			return changes, false, err
		}
		keep(&changes.Changed, change)
	}
	if old.IsValid() {
		for _, line := range old.Seq2() {
			lineID := p.id(line)
			if _, gone := stored[lineID]; !gone {
				continue
			}
			values, err := p.values(lineSource(before, line, lineID))
			if err != nil {
				return changes, false, err
			}
			keep(&changes.Removed, eventlog.LineChange{LineID: lineID, LineNo: int(line.FieldByIndex(p.lineNo).Int()), Values: values})
		}
	}
	return changes, len(changes.Added)+len(changes.Removed)+len(changes.Changed)+changes.Omitted > 0, nil
}

// markDerived marks the changed columns of a line that are what their formulas
// give for the other columns it changed. A result typed over differs from the
// formula and stays a change of its own.
func (p part) markDerived(changes map[string]eventlog.FieldChange, line source) error {
	for _, f := range p.fields {
		change, changed := changes[f.column]
		if f.refill == nil || !changed || change.Hidden {
			continue
		}
		operands, follows := map[string]decimal.Decimal{}, false
		for _, operand := range p.fields {
			if !slices.Contains(f.refill.Vars(), operand.name) {
				continue
			}
			value, err := numeric(line(operand.extension).FieldByIndex(operand.index))
			if err != nil {
				return fmt.Errorf("%s: %w", operand.column, err)
			}
			operands[operand.name] = value
			_, moved := changes[operand.column]
			follows = follows || moved
		}
		written, err := numeric(line(f.extension).FieldByIndex(f.index))
		if err != nil {
			return fmt.Errorf("%s: %w", f.column, err)
		}
		result := f.refill.Eval(formula.Env{Value: func(name string) decimal.Decimal { return operands[name] }})
		if follows && result.Round(f.places).Equal(written) {
			change.Derived = true
			changes[f.column] = change
		}
	}
	return nil
}

// numeric reads a number the way formulas take it: money in minor units, a
// quantity as its decimal value.
func numeric(value reflect.Value) (decimal.Decimal, error) {
	raw, err := encode(value)
	if err != nil || bytes.Equal(raw, null) {
		return decimal.Zero, err
	}
	return decimal.NewFromString(plain(raw).Text)
}

func (p part) id(line reflect.Value) id.ID { return line.FieldByIndex(p.lineID).Interface().(id.ID) }

// values are the filled values of a line.
func (p part) values(line source) (map[string]json.RawMessage, error) {
	values := map[string]json.RawMessage{}
	for _, f := range p.fields {
		value := line(f.extension).FieldByIndex(f.index)
		if f.secret || value.IsZero() {
			continue
		}
		raw, err := encode(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.column, err)
		}
		if !bytes.Equal(raw, null) {
			values[f.column] = raw
		}
	}
	return values, nil
}

// key is the first filled reference of a line: the item of a goods line.
func (p part) key(line source) (map[string]json.RawMessage, error) {
	for _, f := range p.fields {
		value := line(f.extension).FieldByIndex(f.index)
		if !f.reference || value.IsZero() {
			continue
		}
		raw, err := encode(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.column, err)
		}
		return map[string]json.RawMessage{f.column: raw}, nil
	}
	return nil, nil
}
