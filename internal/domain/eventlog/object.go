package eventlog

import (
	"fmt"
	"maps"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// Data events — the deletion mark of a document
const (
	EventDocumentSetDeletionMark   EventType = "document.set_deletion_mark"
	EventDocumentClearDeletionMark EventType = "document.clear_deletion_mark"
)

// Data events — the files kept with a catalog item or a document
const (
	EventFileAdd     EventType = "file.add"
	EventFileRemove  EventType = "file.remove"
	EventFileRestore EventType = "file.restore"
)

// Posting is the effect a write of a document had on its posting; empty when
// there was none or the event type says it.
type Posting string

const (
	PostingPosted   Posting = "posted"
	PostingReposted Posting = "reposted" // the document was posted before the write too
	PostingUnposted Posting = "unposted"
)

// ObjectChanges is what one write changed in a catalog item or a document.
// Fields and columns go by the names field policies use, so a reader's policy
// applies to a record as it does to the object. References are kept as IDs:
// their names are read, with the reader's rights, when the record is shown.
type ObjectChanges struct {
	Fields map[string]FieldChange `json:"fields,omitempty"`
	Parts  map[string]PartChanges `json:"parts,omitempty"`
}

// FieldChange holds the values in the JSON form of their types: an amount is in
// minor units. An empty text, date or reference is null. Hidden marks a secret: that it changed is recorded, the values are not.
// Derived marks a column that the form refilled by its formula after the others
// of the line changed.
type FieldChange struct {
	Old     json.RawMessage `json:"old,omitzero"`
	New     json.RawMessage `json:"new,omitzero"`
	Hidden  bool            `json:"hidden,omitzero"`
	Derived bool            `json:"derived,omitzero"`
}

// PartChanges are the changed lines of a table part. Omitted counts the ones
// left out of a record that would be too large.
type PartChanges struct {
	Added   []LineChange `json:"added,omitempty"`
	Removed []LineChange `json:"removed,omitempty"`
	Changed []LineChange `json:"changed,omitempty"`
	Omitted int          `json:"omitted,omitzero"`
}

// LineChange is one line. An added or a removed one has its Values, without
// the empty and the zero ones; a changed one has the changed Fields and, in
// Key, the reference that names the line.
type LineChange struct {
	LineID id.ID                      `json:"lineId"`
	LineNo int                        `json:"lineNo"`
	Values map[string]json.RawMessage `json:"values,omitempty"`
	Key    map[string]json.RawMessage `json:"key,omitempty"`
	Fields map[string]FieldChange     `json:"fields,omitempty"`
}

// Names lists the changed fields, then the changed table parts.
func (c ObjectChanges) Names() []string {
	return append(slices.Sorted(maps.Keys(c.Fields)), slices.Sorted(maps.Keys(c.Parts))...)
}

// Payload is the value of Event.Changes; nil when nothing changed.
func (c ObjectChanges) Payload() map[string]any {
	payload := map[string]any{}
	if len(c.Fields) > 0 {
		payload["fields"] = c.Fields
	}
	if len(c.Parts) > 0 {
		payload["parts"] = c.Parts
	}
	if len(payload) == 0 {
		return nil
	}
	return payload
}

// CatalogEvent describes a write of a catalog item, for the journal and for
// the item's history. The general journal shows Details to people who may not
// read the item, so they name the changed fields without the values.
func CatalogEvent(kind EventType, catalog string, item id.ID, version int, changes ObjectChanges) Event {
	return Event{
		Category: CategoryData, Severity: SeverityInfo, EventType: kind,
		EntityType: catalog, EntityID: &item,
		Message: fmt.Sprintf("%s: %s", catalog, kind),
		Details: ObjectDetails(kind, version, changes), Changes: changes.Payload(),
	}
}

// FileEvent describes a change of the files of an object. The name of the file
// is a value like any other: only the history of the object shows it, under
// the field that field policies check the files by.
func FileEvent(kind EventType, entityType string, object id.ID, number, field, name string) (Event, error) {
	value, err := json.Marshal(name)
	if err != nil {
		return Event{}, fmt.Errorf("name of a file: %w", err)
	}
	change := FieldChange{New: value}
	if kind == EventFileRemove {
		change = FieldChange{Old: value}
	}
	changes := ObjectChanges{Fields: map[string]FieldChange{field: change}}
	return Event{
		Category: CategoryData, Severity: SeverityInfo, EventType: kind,
		EntityType: entityType, EntityID: &object, EntityNumber: number,
		Message: fmt.Sprintf("%s: %s", entityType, kind),
		Details: map[string]any{"operation": string(kind), "fields": changes.Names()}, Changes: changes.Payload(),
	}, nil
}

// ObjectDetails are the Details of an event about a write of an object.
func ObjectDetails(kind EventType, version int, changes ObjectChanges) map[string]any {
	details := map[string]any{"operation": string(kind), "version": version}
	if names := changes.Names(); len(names) > 0 {
		details["fields"] = names
	}
	return details
}
