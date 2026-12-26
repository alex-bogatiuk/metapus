package objecthistory

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// ReadVersion returns object as the write of a record left it. No version is
// stored: the ones before are what is left of the object when the later
// records are taken back one by one. The caller has read object with the
// person's rights, in one snapshot with the journal.
func (r *Reader) ReadVersion(ctx context.Context, object any, objectID, recordID id.ID) (Version, error) {
	p, err := r.present(ctx, object, nil)
	if err != nil {
		return Version{}, err
	}
	parts, err := r.model.current(object)
	if err != nil {
		return Version{}, fmt.Errorf("lines of %s: %w", r.entity.Name, err)
	}
	totals, err := r.model.totals(object, r.entity)
	if err != nil {
		return Version{}, fmt.Errorf("totals of %s: %w", r.entity.Name, err)
	}
	query := eventlog.HistoryQuery{EntityType: r.entity.Key, EntityID: objectID, Limit: MaxLimit}
	for {
		page, err := r.journal.ObjectHistory(ctx, query)
		if err != nil {
			return Version{}, err
		}
		for _, record := range page.Records {
			if record.ID != recordID {
				p.stepBack(record)
				for name, part := range parts {
					part.undo(record.Changes.Parts[name])
				}
				for column := range totals {
					if change, changed := record.Changes.Fields[column]; changed {
						totals[column] = change.Old
					}
				}
				continue
			}
			now := p.unit
			if _, visible := p.record(record); !visible {
				return Version{}, apperror.NewNotFound("history", recordID)
			}
			version := Version{Parts: p.versionParts(parts, record.Changes, p.unit, now), Totals: p.versionTotals(totals, record.Changes, p.unit, now)}
			return version, p.fillNames(ctx)
		}
		if page.NextCursor == "" {
			return Version{}, apperror.NewNotFound("history", recordID)
		}
		query.Cursor = page.NextCursor
	}
}

// partState are the lines of a table part at some moment. They are lost once a
// record cannot be taken back: it left lines out or does not fit the lines.
type partState struct {
	columns map[string]bool
	lines   []lineState
	lost    bool
}

// lineState has the filled values of a line, like eventlog.LineChange.Values.
type lineState struct {
	id     id.ID
	values map[string]json.RawMessage
}

func (d *Differ) current(object any) (map[string]*partState, error) {
	own := reflect.Indirect(reflect.ValueOf(object))
	if !own.IsValid() || own.Type() != d.model {
		return nil, fmt.Errorf("history of %v cannot read %T", d.model, object)
	}
	parts := map[string]*partState{}
	for _, p := range d.parts {
		state := &partState{columns: map[string]bool{}}
		for _, f := range p.fields {
			if !f.secret && !f.keyed {
				state.columns[f.column] = true
			}
		}
		parts[p.name] = state
		lines := p.lines(object, own)
		if !lines.IsValid() {
			state.lost = true // the object was read without the part
			continue
		}
		for _, line := range lines.Seq2() {
			lineID := p.id(line)
			values, err := p.values(lineSource(object, line, lineID))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p.name, err)
			}
			state.lines = append(state.lines, lineState{lineID, values})
		}
	}
	return parts, nil
}

// totals are the amounts of a document that follow from its lines, by column.
func (d *Differ) totals(object any, def metadata.EntityDef) (map[string]json.RawMessage, error) {
	columns := map[string]bool{}
	for _, field := range def.Fields {
		columns[field.PolicyColumn()] = isTotal(def, field)
	}
	header := headerSource(object, reflect.Indirect(reflect.ValueOf(object)))
	totals := map[string]json.RawMessage{}
	for _, f := range d.fields {
		if !columns[f.column] || f.secret {
			continue
		}
		value, err := encode(header(f.extension).FieldByIndex(f.index))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.column, err)
		}
		totals[f.column] = value
	}
	return totals, nil
}

func (s *partState) clone() *partState {
	copied := &partState{columns: s.columns, lost: s.lost}
	for _, line := range s.lines {
		copied.lines = append(copied.lines, lineState{line.id, maps.Clone(line.values)})
	}
	return copied
}

func (s *partState) find(lineID id.ID) int {
	return slices.IndexFunc(s.lines, func(line lineState) bool { return line.id == lineID })
}

// undo takes a record back. The numbers of lines are not recorded when only
// they change, so a removed line returns to its place and the others keep
// their order.
func (s *partState) undo(changes eventlog.PartChanges) {
	s.lost = s.lost || !s.revert(changes) || changes.Omitted > 0
}

// revert tells whether the lines were what the record says it left.
func (s *partState) revert(changes eventlog.PartChanges) bool {
	for _, added := range changes.Added {
		at := s.find(added.LineID)
		if at < 0 || !s.holds(at, added.Values) {
			return false
		}
		s.lines = slices.Delete(s.lines, at, at+1)
	}
	for _, changed := range changes.Changed {
		at := s.find(changed.LineID)
		if at < 0 {
			return false
		}
		for column, change := range changed.Fields {
			if !s.columns[column] {
				continue
			}
			if !sameValue(s.lines[at].values[column], change.New) {
				return false
			}
			s.lines[at].values[column] = change.Old
		}
	}
	removed := slices.SortedStableFunc(slices.Values(changes.Removed), func(a, b eventlog.LineChange) int { return cmp.Compare(a.LineNo, b.LineNo) })
	for _, line := range removed {
		if s.find(line.LineID) >= 0 {
			return false
		}
		at := min(max(line.LineNo-1, 0), len(s.lines))
		values := maps.Clone(line.Values)
		if values == nil {
			values = map[string]json.RawMessage{}
		}
		s.lines = slices.Insert(s.lines, at, lineState{line.LineID, values})
	}
	return true
}

func (s *partState) holds(at int, values map[string]json.RawMessage) bool {
	for column, value := range values {
		if s.columns[column] && !sameValue(s.lines[at].values[column], value) {
			return false
		}
	}
	return true
}

// sameValue compares what the object holds with what the journal says: jsonb
// writes a value its own way, and a line leaves out the zero ones.
func sameValue(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) || blank(a) && blank(b) {
		return true
	}
	if blank(a) || blank(b) {
		return false
	}
	one, errOne := json.Canonicalize(a)
	other, errOther := json.Canonicalize(b)
	return errOne == nil && errOther == nil && bytes.Equal(one, other)
}

func blank(raw json.RawMessage) bool {
	switch string(raw) {
	case "", "null", "false", `""`:
		return true
	}
	number, err := decimal.NewFromString(string(raw))
	return err == nil && number.IsZero()
}

// versionRow is a line of a version before its values are written for a person.
type versionRow struct {
	kind   LineKind
	no     int
	values map[string]json.RawMessage
	fields map[string]eventlog.FieldChange
	// whole is false for a line known only by what the record kept of it.
	whole bool
}

func (p *presenter) versionTotals(totals map[string]json.RawMessage, changes eventlog.ObjectChanges, before, now id.ID) []Change {
	shown := []Change{}
	for _, field := range p.entity.Fields {
		column := field.PolicyColumn()
		value, total := totals[column]
		if !total || p.policy != nil && !p.policy.IsFieldAllowed(column) {
			continue
		}
		change, changed := changes.Fields[column]
		if !changed && blank(value) {
			continue
		}
		row := Change{Label: totalLabel(field), New: p.value(field, value, now)}
		if changed {
			row.Old = p.value(field, change.Old, before)
		}
		shown = append(shown, row)
	}
	return shown
}

func (p *presenter) versionParts(parts map[string]*partState, changes eventlog.ObjectChanges, before, now id.ID) []VersionPart {
	version := []VersionPart{}
	for _, def := range p.entity.TableParts {
		after := parts[def.Name]
		if after == nil {
			continue
		}
		recorded := changes.Parts[def.Name]
		was := after.clone()
		complete := !after.lost && was.revert(recorded)
		rows := recordedRows(recorded)
		if complete {
			rows = versionRows(was, after, recorded)
		}
		part := p.versionPart(def, rows, before, now)
		part.Complete, part.Omitted = complete, recorded.Omitted
		touched := slices.ContainsFunc(part.Lines, func(line VersionLine) bool { return line.Kind != LineSame })
		if p.policy != nil && !touched {
			part.Omitted = 0 // the count alone would tell of closed columns
		}
		closed := p.policy != nil && !slices.ContainsFunc(def.Columns, func(column metadata.FieldDef) bool {
			return after.columns[column.PolicyColumn()] && p.policy.IsTablePartFieldAllowed(def.Name, column.PolicyColumn())
		})
		if !closed && (len(part.Lines) > 0 || part.Omitted > 0 || !complete) {
			version = append(version, part)
		}
	}
	return version
}

// versionRows are the lines after a write with the removed ones among them.
func versionRows(before, after *partState, changes eventlog.PartChanges) []versionRow {
	fields := map[id.ID]map[string]eventlog.FieldChange{}
	for _, line := range changes.Changed {
		fields[line.LineID] = line.Fields
	}
	added, removed := map[id.ID]bool{}, map[id.ID]bool{}
	for _, line := range changes.Added {
		added[line.LineID] = true
	}
	for _, line := range changes.Removed {
		removed[line.LineID] = true
	}
	var rows []versionRow
	was := 0
	gone := func() {
		for ; was < len(before.lines) && removed[before.lines[was].id]; was++ {
			rows = append(rows, versionRow{kind: LineRemoved, no: was + 1, values: before.lines[was].values, whole: true})
		}
	}
	for i, line := range after.lines {
		gone()
		row := versionRow{kind: LineAdded, no: i + 1, values: line.values, whole: true}
		if !added[line.id] {
			was++
			row.kind, row.fields = LineSame, fields[line.id]
		}
		rows = append(rows, row)
	}
	gone()
	return rows
}

// recordedRows are the lines of a record alone.
func recordedRows(changes eventlog.PartChanges) []versionRow {
	var rows []versionRow
	for _, line := range changes.Removed {
		rows = append(rows, versionRow{kind: LineRemoved, no: line.LineNo, values: line.Values, whole: true})
	}
	for _, line := range changes.Changed {
		rows = append(rows, versionRow{kind: LineSame, no: line.LineNo, values: line.Key, fields: line.Fields})
	}
	for _, line := range changes.Added {
		rows = append(rows, versionRow{kind: LineAdded, no: line.LineNo, values: line.Values, whole: true})
	}
	slices.SortStableFunc(rows, func(a, b versionRow) int { return cmp.Compare(a.no, b.no) })
	return rows
}

func (p *presenter) versionPart(def metadata.TablePartDef, rows []versionRow, before, now id.ID) VersionPart {
	if slices.ContainsFunc(def.Columns, holdsCurrency) {
		before, now = id.ID{}, id.ID{} // the amounts of a line may be in a currency of its own
	}
	part := VersionPart{Label: def.Label, Columns: []VersionColumn{}, Lines: []VersionLine{}}
	if part.Label == "" {
		part.Label = def.Name
	}
	columns := p.filledColumns(def, rows)
	names := slices.IndexFunc(columns, func(column metadata.FieldDef) bool { return column.Type == metadata.TypeReference })
	for i, column := range columns {
		part.Columns = append(part.Columns, VersionColumn{Label: label(column), Numeric: isNumeric(column), Names: i == names})
	}
	if len(columns) == 0 {
		return part
	}
	for _, row := range rows {
		line := VersionLine{Kind: row.kind, No: row.no}
		unit := now
		if row.kind == LineRemoved {
			unit = before
		}
		for _, field := range columns {
			column := field.PolicyColumn()
			change, changed := row.fields[column]
			var cell VersionCell
			value, known := row.values[column]
			switch {
			case changed && change.Hidden:
				cell.Hidden = true
			case changed:
				cell.Value, cell.Was = p.value(field, change.New, now), p.value(field, change.Old, before)
				cell.Derived = change.Derived || followsFromLine(field)
			case known || row.whole:
				cell.Value = p.value(field, orZero(field, value), unit)
			}
			if changed {
				line.Kind = LineChanged
			}
			line.Cells = append(line.Cells, cell)
		}
		part.Lines = append(part.Lines, line)
	}
	return part
}

// filledColumns are the columns open to the reader that hold something in one
// of the rows.
func (p *presenter) filledColumns(def metadata.TablePartDef, rows []versionRow) []metadata.FieldDef {
	used := map[string]bool{}
	for _, row := range rows {
		for column, value := range row.values {
			if !blank(value) {
				used[column] = true
			}
		}
		for column := range row.fields {
			used[column] = true
		}
	}
	allowed := func(column string) bool { return p.policy.IsTablePartFieldAllowed(def.Name, column) }
	columns := p.known(def.Columns, slices.Collect(maps.Keys(used)), allowed)
	return slices.DeleteFunc(columns, func(field metadata.FieldDef) bool {
		// A number the server gives a line to tell it from the others, and the
		// attributes, which are recorded by their keys.
		return field.NoTotal && field.ReadOnly || field.PolicyColumn() == "attributes"
	})
}

func isNumeric(field metadata.FieldDef) bool {
	switch field.Type {
	case metadata.TypeMoney, metadata.TypeInteger, metadata.TypeNumber, metadata.TypeDecimal:
		return true
	}
	return false
}

// orZero gives back the zero a line left out: a column that cannot be empty
// holds a number or a flag.
func orZero(field metadata.FieldDef, value json.RawMessage) json.RawMessage {
	switch {
	case len(value) > 0 || field.Nullable:
		return value
	case isNumeric(field):
		return json.RawMessage("0")
	case field.Type == metadata.TypeBoolean:
		return json.RawMessage("false")
	}
	return value
}
