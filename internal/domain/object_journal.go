package domain

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

// ChangeDiff finds what a write changed: before is the stored version, after
// the written one, both with their table parts and the values of add-ons.
type ChangeDiff func(before, after any) (eventlog.ObjectChanges, error)

// objectJournal records the writes of one entity, each in its transaction: a
// record that cannot be written rolls the write back.
type objectJournal struct {
	writer eventlog.Writer
	diff   ChangeDiff
}

// newObjectJournal returns nil, which records nothing, without a writer.
func newObjectJournal(writer eventlog.Writer, diff ChangeDiff) *objectJournal {
	if writer == nil {
		return nil
	}
	return &objectJournal{writer: writer, diff: diff}
}

func (j *objectJournal) changes(before, after any) (eventlog.ObjectChanges, error) {
	if j.diff == nil {
		return eventlog.ObjectChanges{}, nil
	}
	return j.diff(before, after)
}

func (j *objectJournal) write(ctx context.Context, event eventlog.Event) error {
	if err := j.writer.Write(ctx, event); err != nil {
		return fmt.Errorf("record %s of %s: %w", event.EventType, event.EntityType, err)
	}
	return nil
}

// recordEvent records a write of a catalog item that changed no fields.
func (s *CatalogService[T]) recordEvent(ctx context.Context, kind eventlog.EventType, item T) error {
	return s.recordChanges(ctx, kind, item, eventlog.ObjectChanges{})
}

func (s *CatalogService[T]) recordUpdate(ctx context.Context, before, after T) error {
	if s.journal == nil {
		return nil
	}
	changes, err := s.journal.changes(before, after)
	if err != nil {
		return fmt.Errorf("compare versions of %s: %w", s.entityName, err)
	}
	return s.recordChanges(ctx, eventlog.EventCatalogUpdate, after, changes)
}

func (s *CatalogService[T]) recordChanges(ctx context.Context, kind eventlog.EventType, item T, changes eventlog.ObjectChanges) error {
	if s.journal == nil {
		return nil
	}
	return s.journal.write(ctx, eventlog.CatalogEvent(kind, s.entityName, item.GetID(), versionOf(item), changes))
}

func versionOf(object any) int {
	if versioned, ok := object.(interface{ GetVersion() int }); ok {
		return versioned.GetVersion()
	}
	return 0
}

// postingOf is the effect of a command that posts a document.
func postingOf(wasPosted bool) eventlog.Posting {
	if wasPosted {
		return eventlog.PostingReposted
	}
	return eventlog.PostingPosted
}

// documentWrite is what a command did to a document.
type documentWrite struct {
	kind    eventlog.EventType
	started time.Time
	// posting is the effect of a command that posts or unposts besides
	// writing the document; empty when the kind says it.
	posting eventlog.Posting
	changes eventlog.ObjectChanges
}

func (s *BaseDocumentService[T]) record(ctx context.Context, doc T, write documentWrite) error {
	if s.journal == nil {
		return nil
	}
	uid := doc.GetID()
	details := eventlog.ObjectDetails(write.kind, doc.GetVersion(), write.changes)
	if write.posting != "" {
		details["posting"] = string(write.posting)
	}
	return s.journal.write(ctx, documentEvent(s.EntityName, write.kind, &uid, extractNumber(doc), write.started, details, write.changes.Payload()))
}

func (s *BaseDocumentService[T]) recordUpdate(ctx context.Context, before, after T, started time.Time, posting eventlog.Posting) error {
	if s.journal == nil {
		return nil
	}
	changes, err := s.journal.changes(before, after)
	if err != nil {
		return fmt.Errorf("compare versions of %s: %w", s.EntityName, err)
	}
	return s.record(ctx, after, documentWrite{kind: eventlog.EventDocumentUpdate, started: started, posting: posting, changes: changes})
}

// documentActionVerb maps event types to human-readable action verbs.
var documentActionVerb = map[eventlog.EventType]string{
	eventlog.EventDocumentCreate:            "created",
	eventlog.EventDocumentUpdate:            "updated",
	eventlog.EventDocumentDelete:            "deleted",
	eventlog.EventDocumentPost:              "posted",
	eventlog.EventDocumentUnpost:            "unposted",
	eventlog.EventDocumentSetDeletionMark:   "marked for deletion",
	eventlog.EventDocumentClearDeletionMark: "unmarked for deletion",
}

func documentEvent(entity string, kind eventlog.EventType, uid *id.ID, number string, started time.Time, details, changes map[string]any) eventlog.Event {
	message := fmt.Sprintf("Document %s: %s", documentActionVerb[kind], entity)
	if number != "" {
		message += " " + number
	}
	duration := int(time.Since(started).Milliseconds())
	return eventlog.Event{
		Category: eventlog.CategoryData, Severity: eventlog.SeverityInfo, EventType: kind,
		EntityType: entity, EntityID: uid, EntityNumber: number,
		Message: message, Details: details, Changes: changes, DurationMs: &duration,
	}
}
