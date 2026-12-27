package objecthistory

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Pages of the history.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

const (
	currencyRef     = "currency"
	textEmpty       = "не заполнено"
	textUnavailable = "Недоступно"
)

// Reader shows the history of the objects of one entity.
type Reader struct {
	journal eventlog.HistoryReader
	entity  metadata.EntityDef
	// currency is the header field with the currency of the amounts; nil when
	// the entity has none.
	currency *metadata.FieldDef
	// documentName names a document type a reference points to.
	documentName func(refType string) string
	// model reads the lines an object has now.
	model *Differ
}

// NewReader prepares the history of an entity described with its add-ons.
func NewReader(journal eventlog.HistoryReader, def metadata.EntityDef, documentName func(refType string) string) *Reader {
	r := &Reader{journal: journal, entity: def, documentName: documentName, model: NewDiffer(def)}
	if at := slices.IndexFunc(def.Fields, holdsCurrency); at >= 0 {
		r.currency = &def.Fields[at]
	}
	if def.Attachments {
		r.entity.Fields = append(slices.Clone(def.Fields), metadata.FieldDef{Name: metadata.AttachmentsField, Label: "Файл", Type: metadata.TypeString})
	}
	return r
}

func holdsCurrency(f metadata.FieldDef) bool {
	return f.Type == metadata.TypeReference && f.ReferenceType == currencyRef && f.Extension == nil
}

// Read returns a page of the history of object. The caller has read object
// with the person's rights: without the right to it there is no history.
func (r *Reader) Read(ctx context.Context, object any, objectID id.ID, cursor string, limit int) (Page, error) {
	query := eventlog.HistoryQuery{EntityType: r.entity.Key, EntityID: objectID, Cursor: cursor, Limit: limit}
	if r.currency != nil {
		query.Track = r.currency.PolicyColumn()
	}
	recorded, err := r.journal.ObjectHistory(ctx, query)
	if err != nil {
		return Page{}, err
	}
	p, err := r.present(ctx, object, recorded.Tracked)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: []Record{}, NextCursor: recorded.NextCursor}
	for _, record := range recorded.Records {
		if shown, visible := p.record(record); visible {
			page.Items = append(page.Items, shown)
		}
	}
	if err := p.fillNames(ctx); err != nil {
		return Page{}, err
	}
	return page, nil
}

// presenter turns the records of one page into what the reader may see. Names
// are read once for the page, so the values that wait for them are filled last.
type presenter struct {
	*Reader
	policy *security.FieldPolicy
	refs   map[string]map[id.ID]struct{}
	fill   []func(names)
	// unit is the currency of the amounts at the moment being shown. The page
	// goes back in time, so a change of the currency gives the one before it.
	unit id.ID
	// units is false when the person may not see the currency of the amounts.
	units bool
}

func (r *Reader) present(ctx context.Context, object any, tracked json.RawMessage) (*presenter, error) {
	p := &presenter{Reader: r, policy: security.GetFieldPolicy(ctx, r.entity.Key, "read"), refs: map[string]map[id.ID]struct{}{}}
	return p, p.startCurrency(object, tracked)
}

func (p *presenter) startCurrency(object any, tracked json.RawMessage) error {
	if p.currency == nil || p.policy != nil && !p.policy.IsFieldAllowed(p.currency.PolicyColumn()) {
		return nil
	}
	if tracked == nil {
		value := reflect.Indirect(reflect.ValueOf(object))
		var err error
		tracked, err = encode(value.FieldByIndex(fieldNamed(p.entity.Name, value.Type(), p.currency.Name).Index))
		if err != nil {
			return fmt.Errorf("currency of %s: %w", p.entity.Name, err)
		}
	}
	p.unit, p.units = referenceID(tracked), true
	return nil
}

func referenceID(raw json.RawMessage) id.ID {
	var target id.ID
	if json.Unmarshal(raw, &target) != nil {
		return id.ID{}
	}
	return target
}

// stepBack takes the currency back over a record: the one after its write and
// the one before it.
func (p *presenter) stepBack(record eventlog.HistoryRecord) (before, now id.ID) {
	now = p.unit
	if p.units {
		if change, changed := record.Changes.Fields[p.currency.PolicyColumn()]; changed {
			p.unit = referenceID(change.Old)
		}
	}
	return p.unit, now
}

func (p *presenter) record(record eventlog.HistoryRecord) (Record, bool) {
	before, now := p.stepBack(record)
	changed := len(record.Changes.Fields)+len(record.Changes.Parts) > 0
	shown := Record{ID: record.ID, At: record.At, Author: record.Author, Title: title(record, changed), Parts: []Part{}}
	allowed := func(column string) bool { return p.policy == nil || p.policy.IsFieldAllowed(column) }
	fields := p.changes(p.entity.Fields, record.Changes.Fields, allowed, before, now)
	if file, ok := record.Changes.Fields[metadata.AttachmentsField]; ok && len(fields) > 0 {
		// A file came or went: nothing was in its place.
		change := &fields[0].change
		change.Label = shown.Title
		if file.Old == nil {
			change.Old = nil
		} else {
			change.New = nil
		}
	}
	shown.Fields, shown.Totals = splitTotals(p.entity, fields)
	for _, part := range p.partsOf(record.Changes) {
		if view, visible := p.part(part, record.Changes.Parts[part.Name], before, now); visible {
			shown.Parts = append(shown.Parts, view)
		}
	}
	return shown, !changed || len(fields)+len(shown.Parts) > 0
}

// title names a write. The record of an update that only posted the document
// says so.
func title(record eventlog.HistoryRecord, changed bool) string {
	switch record.Type {
	case eventlog.EventCatalogCreate, eventlog.EventDocumentCreate:
		if record.Posting == eventlog.PostingPosted {
			return "Создан и проведён"
		}
		return "Создан"
	case eventlog.EventCatalogUpdate, eventlog.EventDocumentUpdate:
		switch {
		case record.Posting == eventlog.PostingReposted && changed:
			return "Изменён, перепроведён"
		case record.Posting == eventlog.PostingReposted:
			return "Перепроведён"
		case record.Posting == eventlog.PostingPosted && changed:
			return "Изменён и проведён"
		case record.Posting == eventlog.PostingPosted:
			return "Проведён"
		}
		return "Изменён"
	case eventlog.EventDocumentPost:
		if record.Posting == eventlog.PostingReposted {
			return "Перепроведён"
		}
		return "Проведён"
	case eventlog.EventDocumentUnpost:
		return "Проведение отменено"
	case eventlog.EventCatalogClearDeletionMark, eventlog.EventDocumentClearDeletionMark:
		return "Пометка удаления снята"
	case eventlog.EventFileAdd:
		return "Добавлен файл"
	case eventlog.EventFileRemove:
		return "Удалён файл"
	case eventlog.EventFileRestore:
		return "Восстановлен файл"
	default:
		return "Помечен на удаление"
	}
}

// namedChange remembers the field a change belongs to.
type namedChange struct {
	field  metadata.FieldDef
	change Change
}

// isTotal tells an amount of a document that follows from its lines.
func isTotal(def metadata.EntityDef, field metadata.FieldDef) bool {
	return def.Type == metadata.TypeDocument && field.Type == metadata.TypeMoney && field.ReadOnly
}

// totalLabel tells a total from the column of the lines: they have a «Сумма»
// of their own.
func totalLabel(field metadata.FieldDef) string {
	name := label(field)
	if !strings.Contains(strings.ToLower(name), "документ") {
		name += " документа"
	}
	return name
}

func splitTotals(def metadata.EntityDef, changes []namedChange) (fields, totals []Change) {
	fields, totals = []Change{}, []Change{}
	for _, c := range changes {
		if isTotal(def, c.field) {
			c.change.Label = totalLabel(c.field)
			totals = append(totals, c.change)
		} else {
			fields = append(fields, c.change)
		}
	}
	return fields, totals
}

// known gives the described fields of a record in their order, then the ones
// the metadata no longer has. Those go by their columns, and a person with a
// field policy never sees them: the policy cannot say anything about them.
func (p *presenter) known(defs []metadata.FieldDef, recorded []string, allowed func(string) bool) []metadata.FieldDef {
	var fields []metadata.FieldDef
	left := map[string]bool{}
	for _, column := range recorded {
		left[column] = true
	}
	for _, def := range defs {
		column := def.PolicyColumn()
		if !left[column] {
			continue
		}
		delete(left, column)
		if allowed(column) {
			fields = append(fields, def)
		}
	}
	if p.policy == nil {
		for _, column := range slices.Sorted(maps.Keys(left)) {
			fields = append(fields, metadata.FieldDef{Name: column, DBColumn: column, Label: column})
		}
	}
	return fields
}

func (p *presenter) changes(defs []metadata.FieldDef, recorded map[string]eventlog.FieldChange, allowed func(string) bool, before, now id.ID) []namedChange {
	var changes []namedChange
	for _, field := range p.known(defs, slices.Collect(maps.Keys(recorded)), allowed) {
		column := field.PolicyColumn()
		change := recorded[column]
		if column == "attributes" {
			changes = append(changes, attributeChanges(change)...)
			continue
		}
		shown := Change{Label: label(field), Hidden: change.Hidden}
		if !change.Hidden {
			shown.Old, shown.New = p.value(field, change.Old, before), p.value(field, change.New, now)
		}
		changes = append(changes, namedChange{field, shown})
	}
	return changes
}

// attributeChanges are the changed additional attributes, each on its own. No
// metadata describes them, so they go by their keys.
func attributeChanges(change eventlog.FieldChange) []namedChange {
	old, current := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	_ = json.Unmarshal(change.Old, &old) // null is a map without keys
	_ = json.Unmarshal(change.New, &current)
	keys := map[string]bool{}
	for key := range old {
		keys[key] = true
	}
	for key := range current {
		keys[key] = true
	}
	var changes []namedChange
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		changes = append(changes, namedChange{change: Change{Label: key, Old: plain(old[key]), New: plain(current[key])}})
	}
	return changes
}

func label(field metadata.FieldDef) string {
	if field.Label != "" {
		return field.Label
	}
	return field.Name
}

// partsOf gives the changed table parts in the order of the form. A part that
// is gone from the metadata follows them, for a person without a field policy.
func (p *presenter) partsOf(changes eventlog.ObjectChanges) []metadata.TablePartDef {
	var parts []metadata.TablePartDef
	left := maps.Clone(changes.Parts)
	for _, part := range p.entity.TableParts {
		if _, changed := left[part.Name]; changed {
			parts = append(parts, part)
			delete(left, part.Name)
		}
	}
	if p.policy == nil {
		for _, name := range slices.Sorted(maps.Keys(left)) {
			parts = append(parts, metadata.TablePartDef{Name: name})
		}
	}
	return parts
}

func (p *presenter) part(def metadata.TablePartDef, changes eventlog.PartChanges, before, now id.ID) (Part, bool) {
	if slices.ContainsFunc(def.Columns, holdsCurrency) {
		before, now = id.ID{}, id.ID{} // the amounts of a line may be in a currency of its own
	}
	allowed := func(column string) bool { return p.policy.IsTablePartFieldAllowed(def.Name, column) }
	view := Part{Label: def.Label, Lines: []Line{}, Omitted: changes.Omitted}
	if view.Label == "" {
		view.Label = def.Name
	}
	add := func(line Line, key map[string]json.RawMessage) {
		view.Lines = append(view.Lines, line)
		at := len(view.Lines) - 1
		p.lineTitle(def, key, allowed, func(name string) { view.Lines[at].Title = name })
	}
	for _, line := range changes.Changed {
		shown := Line{Kind: LineChanged, No: line.LineNo, Changes: []Change{}}
		title := p.titleField(def, line.Key, allowed)
		for _, c := range p.changes(def.Columns, line.Fields, allowed, before, now) {
			if title != nil && c.field.PolicyColumn() == title.PolicyColumn() {
				shown.Was = c.change.Old
				continue
			}
			c.change.Derived = line.Fields[c.field.PolicyColumn()].Derived || followsFromLine(c.field)
			shown.Changes = append(shown.Changes, c.change)
		}
		if len(shown.Changes) > 0 || shown.Was != nil {
			add(shown, line.Key)
		}
	}
	whole := func(kind LineKind, lines []eventlog.LineChange, unit id.ID) {
		for _, line := range lines {
			shown := Line{Kind: kind, No: line.LineNo, Changes: []Change{}}
			title := p.titleField(def, line.Values, allowed)
			fields := p.known(def.Columns, slices.Collect(maps.Keys(line.Values)), allowed)
			for _, field := range fields {
				column := field.PolicyColumn()
				named := title != nil && column == title.PolicyColumn()
				// A number the server gives a line to tell it from the others.
				numbered := field.NoTotal && field.ReadOnly
				if named || numbered {
					continue
				}
				change, value := Change{Label: label(field), Derived: followsFromLine(field)}, p.value(field, line.Values[column], unit)
				if kind == LineAdded {
					change.New = value
				} else {
					change.Old = value
				}
				shown.Changes = append(shown.Changes, change)
			}
			if len(fields) > 0 || len(line.Values) == 0 {
				add(shown, line.Values)
			}
		}
	}
	whole(LineAdded, changes.Added, now)
	whole(LineRemoved, changes.Removed, before)
	// Without a single visible line the count alone would tell of closed columns.
	return view, len(view.Lines) > 0 || view.Omitted > 0 && p.policy == nil
}

// titleField is the reference that names a line: the item of a goods line.
func (p *presenter) titleField(def metadata.TablePartDef, values map[string]json.RawMessage, allowed func(string) bool) *metadata.FieldDef {
	for i, column := range def.Columns {
		name := column.PolicyColumn()
		if _, filled := values[name]; filled && column.Type == metadata.TypeReference && allowed(name) {
			return &def.Columns[i]
		}
	}
	return nil
}

// followsFromLine tells an amount the server works out from the rest of a line.
func followsFromLine(field metadata.FieldDef) bool {
	return field.Type == metadata.TypeMoney && field.ReadOnly
}

func (p *presenter) lineTitle(def metadata.TablePartDef, key map[string]json.RawMessage, allowed func(string) bool, set func(string)) {
	field := p.titleField(def, key, allowed)
	if field == nil {
		return
	}
	name := p.reference(field.ReferenceType, referenceID(key[field.PolicyColumn()]))
	p.fill = append(p.fill, func(names) { set(name.Text) })
}

// value shows a recorded value; unit is the currency of an amount.
func (p *presenter) value(field metadata.FieldDef, raw json.RawMessage, unit id.ID) *Value {
	if len(raw) == 0 || string(raw) == "null" {
		return &Value{Kind: KindEmpty, Text: textEmpty}
	}
	switch field.Type {
	case metadata.TypeReference:
		return p.reference(field.ReferenceType, referenceID(raw))
	case metadata.TypeTypedRef:
		var ref entity.TypedRef
		if err := json.Unmarshal(raw, &ref); err != nil {
			return &Value{Kind: KindUnavailable, Text: textUnavailable}
		}
		return p.reference(ref.Type, ref.ID)
	case metadata.TypeMoney:
		return p.money(plain(raw).Text, unit)
	case metadata.TypeInteger, metadata.TypeNumber, metadata.TypeDecimal:
		text := plain(raw).Text
		if strings.Contains(text, ".") { // a quantity is stored as 1.0000
			text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
		}
		return &Value{Kind: KindNumber, Text: text}
	case metadata.TypeDate:
		return &Value{Kind: KindDate, Text: plain(raw).Text}
	case metadata.TypeDatetime:
		return &Value{Kind: KindDatetime, Text: plain(raw).Text}
	}
	value := plain(raw)
	for _, option := range field.EnumValues {
		if option.Value == value.Text {
			value.Text = option.Label
		}
	}
	return value
}

// plain shows a value nothing is known about but its JSON.
func plain(raw json.RawMessage) *Value {
	switch string(raw) {
	case "", "null":
		return &Value{Kind: KindEmpty, Text: textEmpty}
	case "true":
		return &Value{Kind: KindText, Text: "Да"}
	case "false":
		return &Value{Kind: KindText, Text: "Нет"}
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return &Value{Kind: KindText, Text: text}
	}
	return &Value{Kind: KindText, Text: string(raw)}
}

func (p *presenter) want(refType string, target id.ID) {
	if p.refs[refType] == nil {
		p.refs[refType] = map[id.ID]struct{}{}
	}
	p.refs[refType][target] = struct{}{}
}

// reference is the object as it is called today, once fillNames has read it.
func (p *presenter) reference(refType string, target id.ID) *Value {
	value := &Value{Kind: KindUnavailable, Text: textUnavailable}
	if refType == "" || id.IsNil(target) {
		return value
	}
	p.want(refType, target)
	p.fill = append(p.fill, func(found names) {
		if name := p.name(refType, found[refType][target]); name != "" {
			*value = Value{Kind: KindText, Text: name}
		}
	})
	return value
}

func (p *presenter) money(minor string, unit id.ID) *Value {
	value := &Value{Kind: KindUnavailable, Text: textUnavailable}
	if id.IsNil(unit) {
		return value
	}
	p.want(currencyRef, unit)
	p.fill = append(p.fill, func(found names) {
		// A guessed scale would show a wrong amount.
		if places, ok := found[currencyRef][unit]["decimalPlaces"].(int); ok {
			*value = Value{Kind: KindMoney, Text: minor, DecimalPlaces: &places}
		}
	})
	return value
}

// names are the display fields of the referenced objects by type and ID.
type names map[string]map[id.ID]map[string]any

func (p *presenter) fillNames(ctx context.Context) error {
	groups, err := readaccess.ReadReferenceGroups(ctx, p.refs)
	if err != nil {
		return fmt.Errorf("names in the history of %s: %w", p.entity.Name, err)
	}
	found := names{}
	for refType, rows := range groups {
		found[refType] = make(map[id.ID]map[string]any, len(rows))
		for _, row := range rows {
			found[refType][row.ID] = row.Fields
		}
	}
	for _, fill := range p.fill {
		fill(found)
	}
	return nil
}

// name writes the display fields of an object: the name of a catalog item, the
// number and the date of a document, the name of a user.
func (p *presenter) name(refType string, fields map[string]any) string {
	if name, ok := fields["name"].(string); ok && name != "" {
		return name
	}
	if number, ok := fields["number"].(string); ok && number != "" {
		text := strings.TrimSpace(p.documentName(refType) + " " + number)
		if date, ok := fields["date"].(time.Time); ok {
			text += " от " + date.Format("02.01.2006")
		}
		return text
	}
	var person []string
	for _, field := range []string{"lastName", "firstName"} {
		if part, ok := fields[field].(string); ok && part != "" {
			person = append(person, part)
		}
	}
	if len(person) > 0 {
		return strings.Join(person, " ")
	}
	for _, field := range []string{"email", "code"} {
		if text, ok := fields[field].(string); ok && text != "" {
			return text
		}
	}
	return ""
}
