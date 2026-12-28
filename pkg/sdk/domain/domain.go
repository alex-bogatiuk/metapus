// Package domain holds the platform's catalog and document services a
// configuration builds its own on: hooks, deletion, references, events and
// outbox publishing.
package domain

import (
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	core "github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

type (
	LookupFields = core.LookupFields
	LookupPage   = core.LookupPage
	// BaseDocumentService provides generic business logic for documents. The
	// header is one row; table parts, any number of them, are loaded and stored
	// with it through Parts.
	BaseDocumentService[T core.DocumentEntity] = core.BaseDocumentService[T]
	// BaseDocumentServiceConfig configures the BaseDocumentService.
	BaseDocumentServiceConfig[T core.DocumentEntity] = core.BaseDocumentServiceConfig[T]
	// CatalogRepository defines CRUD operations for catalog entities.
	CatalogRepository[T entity.CatalogEntity] = core.CatalogRepository[T]
	// CatalogService provides business logic for catalog entities.
	// In Database-per-Tenant architecture, TxManager can be nil - it will be obtained from context.
	CatalogService[T entity.CatalogEntity] = core.CatalogService[T]
	// CatalogServiceConfig configures the catalog service.
	CatalogServiceConfig[T entity.CatalogEntity] = core.CatalogServiceConfig[T]
	// CursorListResult contains cursor-paginated results.
	CursorListResult[T any] = core.CursorListResult[T]
	// DeleteMarkedResult is the result of executing a deletion plan.
	DeleteMarkedResult = core.DeleteMarkedResult
	// DeletedObjectResult reports the outcome for one requested object.
	DeletedObjectResult = core.DeletedObjectResult
	// DeletionPlan is the predicted result of deleting the selected marked objects.
	DeletionPlan = core.DeletionPlan
	// DocumentService is the canonical interface for document service operations.
	// Handlers and decorators depend on this interface — not on concrete service types.
	//
	// Decorators wrap DocumentService to add cross-cutting concerns
	// (logging, metrics, tracing, caching) without modifying business logic.
	DocumentService[T any] = core.DocumentService[T]
	// DomainEvent represents an event to be published via outbox.
	DomainEvent = core.DomainEvent
	// FindReferencesRequest specifies which entity to search references for.
	FindReferencesRequest = core.FindReferencesRequest
	// Hook is a function that runs at specific lifecycle points.
	Hook[T any] = core.Hook[T]
	// HookRegistry stores lifecycle hooks for an entity type.
	// Hooks are executed in priority order (lower = first).
	// When multiple extensions register hooks for the same event,
	// priority ensures deterministic execution order.
	HookRegistry[T any] = core.HookRegistry[T]
	// HookEvent names a moment of the lifecycle, TransactionPost for one.
	HookEvent = core.HookEvent
	// ListFilter contains common filtering options for list operations.
	// Uses cursor-based (keyset) pagination — no Offset.
	ListFilter = core.ListFilter
	// MarkedObject is one deletion-marked object together with what references it.
	MarkedObject = core.MarkedObject
	// MarkedObjectRef identifies one object by its registry entity name and ID.
	MarkedObjectRef = core.MarkedObjectRef
	// OutboxPublisher writes events to the transactional outbox.
	// Handled by the infrastructure layer (e.g. postgres.OutboxPublisher).
	OutboxPublisher = core.OutboxPublisher
	// RefResolver resolves typed references into human-readable presentations.
	// Uses metadata registry to determine entity type and table, then queries DB.
	RefResolver = core.RefResolver
	// RefResolveResult is a reference with the presentation of its object.
	RefResolveResult = core.RefResolveResult
	// RelatedDocFinder searches for all documents that reference the given entity.
	// Uses RefFinder + metadata.Registry to compute reverse document links.
	RelatedDocFinder = core.RelatedDocFinder
)

const (
	// BlockLiveReference: an object without a deletion mark references it.
	BlockLiveReference = core.BlockLiveReference
	// BlockNotSelected: a marked object that is not selected references it.
	BlockNotSelected = core.BlockNotSelected
	// DeletionBlocked: something that stays in the database references it.
	DeletionBlocked = core.DeletionBlocked
	// DeletionExcluded: the object is marked but was not selected.
	DeletionExcluded       = core.DeletionExcluded
	DeletionOutcomeFailed  = core.DeletionOutcomeFailed
	DeletionOutcomeSkipped = core.DeletionOutcomeSkipped
	// DeletionReady: nothing references the object.
	DeletionReady = core.DeletionReady
	// DeletionWithGroup: only objects deleted in the same plan reference it.
	DeletionWithGroup = core.DeletionWithGroup
	// SourceKindSystem is a table outside the metadata registry that holds a
	// foreign key to the object. Such rows can never be marked for deletion.
	SourceKindSystem = core.SourceKindSystem
	// Mandatory hooks execute after the write and before the outer commit.
	// Failures roll back the mutation. External work is enqueued to an outbox here.
	TransactionCreate            = core.TransactionCreate
	TransactionUpdate            = core.TransactionUpdate
	TransactionDelete            = core.TransactionDelete
	TransactionSetDeletionMark   = core.TransactionSetDeletionMark
	TransactionClearDeletionMark = core.TransactionClearDeletionMark
	// TransactionPost and TransactionUnpost run in the transaction that posts
	// a document or cancels its posting, once its movements and its row are
	// written; the row is locked until the commit.
	TransactionPost   = core.TransactionPost
	TransactionUnpost = core.TransactionUnpost
)

// Chain composes multiple middlewares into a single middleware.
// Middlewares are applied inside-out: the first middleware in the list is the outermost wrapper.
//
// Usage:
//
//	decorated := domain.Chain[*CryptoInvoice](
//	    domain.WithLogging[*CryptoInvoice]("crypto-invoice"),
//	    // future: domain.WithMetrics[*CryptoInvoice]("crypto-invoice"),
//	)(concreteService)
func Chain[T any](middlewares ...core.ServiceMiddleware[T]) core.ServiceMiddleware[T] {
	return core.Chain[T](middlewares...)
}

// NewBaseDocumentService creates a new BaseDocumentService.
func NewBaseDocumentService[T core.DocumentEntity](cfg core.BaseDocumentServiceConfig[T]) *core.BaseDocumentService[T] {
	return core.NewBaseDocumentService[T](cfg)
}

// NewCatalogService creates a new catalog service.
// Identity and hierarchy are read from the entity definition.
func NewCatalogService[T entity.CatalogEntity](cfg core.CatalogServiceConfig[T]) *core.CatalogService[T] {
	return core.NewCatalogService[T](cfg)
}

// WithFailureLog returns a ServiceMiddleware that records failed commands in
// the event log. The service records the successful ones: call its RecordEvents.
func WithFailureLog[T any](entityName string, writer eventlog.Writer) core.ServiceMiddleware[T] {
	return core.WithFailureLog[T](entityName, writer)
}

// WithLogging returns a ServiceMiddleware that wraps a DocumentService with logging.
func WithLogging[T any](entityName string) core.ServiceMiddleware[T] {
	return core.WithLogging[T](entityName)
}

// WithOutboxEvents returns a ServiceMiddleware that records successfully completed
// business operations to the transactional outbox system for automation.
func WithOutboxEvents[T any](entityName string, publisher core.OutboxPublisher) core.ServiceMiddleware[T] {
	return core.WithOutboxEvents[T](entityName, publisher)
}

// LookupFrom forwards an optional read capability through service decorators.
func LookupFrom[T any](service core.DocumentService[T]) core.LookupService {
	return core.LookupFrom(service)
}
