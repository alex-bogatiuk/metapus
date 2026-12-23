package domain

import (
	"context"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// DocumentService is the canonical interface for document service operations.
// Handlers and decorators depend on this interface — not on concrete service types.
//
// Decorators wrap DocumentService to add cross-cutting concerns
// (logging, metrics, tracing, caching) without modifying business logic.
type DocumentService[T any] interface {
	Create(ctx context.Context, entity T) error
	GetByID(ctx context.Context, id id.ID) (T, error)
	GetByIDForUpdate(ctx context.Context, id id.ID) (T, error)
	Update(ctx context.Context, entity T) error
	Delete(ctx context.Context, id id.ID) error
	Post(ctx context.Context, id id.ID) error
	Unpost(ctx context.Context, id id.ID) error
	// CreateAndPost saves and posts a new document; a stored one is refused.
	CreateAndPost(ctx context.Context, entity T) error
	// UpdateAndRepost saves a stored document and posts it, posted before or not.
	UpdateAndRepost(ctx context.Context, entity T) error
	SetDeletionMark(ctx context.Context, id id.ID, marked bool) error
	List(ctx context.Context, filter ListFilter) (CursorListResult[T], error)
	// ListIDs returns all IDs matching filter (for filter-based batch operations).
	ListIDs(ctx context.Context, filter ListFilter, maxIDs int) ([]id.ID, error)
}

// ServiceMiddleware is a function that wraps a DocumentService with additional behaviour.
// Multiple middlewares can be composed via Chain.
type ServiceMiddleware[T any] func(next DocumentService[T]) DocumentService[T]

// Chain composes multiple middlewares into a single middleware.
// Middlewares are applied inside-out: the first middleware in the list is the outermost wrapper.
//
// Usage:
//
//	decorated := domain.Chain[*CryptoInvoice](
//	    domain.WithLogging[*CryptoInvoice]("crypto-invoice"),
//	    // future: domain.WithMetrics[*CryptoInvoice]("crypto-invoice"),
//	)(concreteService)
func Chain[T any](middlewares ...ServiceMiddleware[T]) ServiceMiddleware[T] {
	return func(next DocumentService[T]) DocumentService[T] {
		for _, middleware := range slices.Backward(middlewares) {
			next = middleware(next)
		}
		return next
	}
}

// ---------------------------------------------------------------------------
// Logging decorator
// ---------------------------------------------------------------------------

// LoggingDocumentService is a Decorator that logs every service method call
// with structured fields: method name, duration, error (if any).
type LoggingDocumentService[T any] struct {
	next       DocumentService[T]
	entityName string
}

// WithLogging returns a ServiceMiddleware that wraps a DocumentService with logging.
func WithLogging[T any](entityName string) ServiceMiddleware[T] {
	return func(next DocumentService[T]) DocumentService[T] {
		return &LoggingDocumentService[T]{next: next, entityName: entityName}
	}
}

func (s *LoggingDocumentService[T]) log(ctx context.Context, method string, start time.Time, err error) {
	duration := time.Since(start)
	if err != nil {
		logger.Error(ctx, s.entityName+"."+method+" failed",
			"method", method,
			"entity", s.entityName,
			"duration", duration,
			"error", err,
		)
		return
	}
	logger.Info(ctx, s.entityName+"."+method,
		"method", method,
		"entity", s.entityName,
		"duration", duration,
	)
}

func (s *LoggingDocumentService[T]) Create(ctx context.Context, entity T) (err error) {
	defer func(start time.Time) { s.log(ctx, "Create", start, err) }(time.Now())
	return s.next.Create(ctx, entity)
}

func (s *LoggingDocumentService[T]) GetByID(ctx context.Context, docID id.ID) (result T, err error) {
	defer func(start time.Time) { s.log(ctx, "GetByID", start, err) }(time.Now())
	return s.next.GetByID(ctx, docID)
}

func (s *LoggingDocumentService[T]) GetByIDForUpdate(ctx context.Context, docID id.ID) (T, error) {
	return s.next.GetByIDForUpdate(ctx, docID)
}

func (s *LoggingDocumentService[T]) Update(ctx context.Context, entity T) (err error) {
	defer func(start time.Time) { s.log(ctx, "Update", start, err) }(time.Now())
	return s.next.Update(ctx, entity)
}

func (s *LoggingDocumentService[T]) Delete(ctx context.Context, docID id.ID) (err error) {
	defer func(start time.Time) { s.log(ctx, "Delete", start, err) }(time.Now())
	return s.next.Delete(ctx, docID)
}

func (s *LoggingDocumentService[T]) Post(ctx context.Context, docID id.ID) (err error) {
	defer func(start time.Time) { s.log(ctx, "Post", start, err) }(time.Now())
	return s.next.Post(ctx, docID)
}

func (s *LoggingDocumentService[T]) Unpost(ctx context.Context, docID id.ID) (err error) {
	defer func(start time.Time) { s.log(ctx, "Unpost", start, err) }(time.Now())
	return s.next.Unpost(ctx, docID)
}

func (s *LoggingDocumentService[T]) CreateAndPost(ctx context.Context, entity T) (err error) {
	defer func(start time.Time) { s.log(ctx, "CreateAndPost", start, err) }(time.Now())
	return s.next.CreateAndPost(ctx, entity)
}

func (s *LoggingDocumentService[T]) UpdateAndRepost(ctx context.Context, entity T) (err error) {
	defer func(start time.Time) { s.log(ctx, "UpdateAndRepost", start, err) }(time.Now())
	return s.next.UpdateAndRepost(ctx, entity)
}

func (s *LoggingDocumentService[T]) SetDeletionMark(ctx context.Context, docID id.ID, marked bool) (err error) {
	defer func(start time.Time) { s.log(ctx, "SetDeletionMark", start, err) }(time.Now())
	return s.next.SetDeletionMark(ctx, docID, marked)
}

func (s *LoggingDocumentService[T]) List(ctx context.Context, filter ListFilter) (result CursorListResult[T], err error) {
	defer func(start time.Time) { s.log(ctx, "List", start, err) }(time.Now())
	return s.next.List(ctx, filter)
}

func (s *LoggingDocumentService[T]) ListIDs(ctx context.Context, filter ListFilter, maxIDs int) (result []id.ID, err error) {
	defer func(start time.Time) { s.log(ctx, "ListIDs", start, err) }(time.Now())
	return s.next.ListIDs(ctx, filter, maxIDs)
}

func (s *LoggingDocumentService[T]) Lookup(ctx context.Context, filter ListFilter, fields LookupFields) (LookupPage, error) {
	return LookupFrom(s.next).Lookup(ctx, filter, fields)
}
