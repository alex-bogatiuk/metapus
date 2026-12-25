package domain

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// failureLog records the document commands that failed. The service records
// the ones that succeed itself (BaseDocumentService.RecordEvents), but what it
// writes about a failed one is rolled back with it. So is a record made here
// when the command runs in a wider transaction, as those of the API do.
type failureLog[T any] struct {
	DocumentService[T]
	writer     eventlog.Writer
	entityName string
}

// WithFailureLog returns a ServiceMiddleware that records failed commands in
// the event log. If writer is nil, returns the service unchanged (no-op).
func WithFailureLog[T any](entityName string, writer eventlog.Writer) ServiceMiddleware[T] {
	return func(next DocumentService[T]) DocumentService[T] {
		if writer == nil {
			return next
		}
		return &failureLog[T]{DocumentService: next, writer: writer, entityName: entityName}
	}
}

// check records err, if any, and returns it.
func (s *failureLog[T]) check(ctx context.Context, kind eventlog.EventType, uid *id.ID, number string, started time.Time, err error) error {
	if err == nil {
		return nil
	}
	event := documentEvent(s.entityName, kind, uid, number, started, nil, nil)
	event.Severity = eventlog.SeverityError
	event.Message += " — failed: " + err.Error()
	if writeErr := s.writer.Write(ctx, event); writeErr != nil {
		logger.Warn(ctx, "eventlog: failed to write event", "entity", s.entityName, "eventType", kind, "error", writeErr)
	}
	return err
}

// extractID attempts to extract the ID from a generic entity using the GetID interface.
func extractID[T any](entity T) *id.ID {
	if getter, ok := any(entity).(interface{ GetID() id.ID }); ok {
		eid := getter.GetID()
		return &eid
	}
	return nil
}

// extractNumber attempts to extract the document number from a generic entity.
func extractNumber[T any](entity T) string {
	if getter, ok := any(entity).(interface{ GetNumber() string }); ok {
		return getter.GetNumber()
	}
	return ""
}

func (s *failureLog[T]) Create(ctx context.Context, doc T) error {
	started := time.Now()
	return s.check(ctx, eventlog.EventDocumentCreate, extractID(doc), extractNumber(doc), started, s.DocumentService.Create(ctx, doc))
}

func (s *failureLog[T]) Update(ctx context.Context, doc T) error {
	started := time.Now()
	return s.check(ctx, eventlog.EventDocumentUpdate, extractID(doc), extractNumber(doc), started, s.DocumentService.Update(ctx, doc))
}

func (s *failureLog[T]) Delete(ctx context.Context, docID id.ID) error {
	started := time.Now()
	return s.check(ctx, eventlog.EventDocumentDelete, &docID, "", started, s.DocumentService.Delete(ctx, docID))
}

func (s *failureLog[T]) Post(ctx context.Context, docID id.ID) error {
	started := time.Now()
	return s.check(ctx, eventlog.EventDocumentPost, &docID, "", started, s.DocumentService.Post(ctx, docID))
}

func (s *failureLog[T]) Unpost(ctx context.Context, docID id.ID) error {
	started := time.Now()
	return s.check(ctx, eventlog.EventDocumentUnpost, &docID, "", started, s.DocumentService.Unpost(ctx, docID))
}

func (s *failureLog[T]) CreateAndPost(ctx context.Context, doc T) error {
	started := time.Now()
	return s.check(ctx, eventlog.EventDocumentCreate, extractID(doc), extractNumber(doc), started, s.DocumentService.CreateAndPost(ctx, doc))
}

func (s *failureLog[T]) UpdateAndRepost(ctx context.Context, doc T) error {
	started := time.Now()
	return s.check(ctx, eventlog.EventDocumentUpdate, extractID(doc), extractNumber(doc), started, s.DocumentService.UpdateAndRepost(ctx, doc))
}

func (s *failureLog[T]) SetDeletionMark(ctx context.Context, docID id.ID, marked bool) error {
	kind, started := eventlog.EventDocumentClearDeletionMark, time.Now()
	if marked {
		kind = eventlog.EventDocumentSetDeletionMark
	}
	return s.check(ctx, kind, &docID, "", started, s.DocumentService.SetDeletionMark(ctx, docID, marked))
}

func (s *failureLog[T]) Lookup(ctx context.Context, filter ListFilter, fields LookupFields) (LookupPage, error) {
	return LookupFrom(s.DocumentService).Lookup(ctx, filter, fields)
}
