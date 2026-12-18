package domain

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
)

// DocumentEntity is the constraint on document types used by
// BaseDocumentService: the document lifecycle and posting contracts. Table
// parts are not part of it; the service stores them through DocumentParts.
type DocumentEntity interface {
	entity.Validatable
	posting.Postable
	State() entity.DocumentState
	CanModify() error
	IsDeletionMarked() bool
	MarkDeleted()
	Undelete()
	GetNumber() string
	SetNumber(string)
	GetVersion() int
}

// DocumentRepository defines CRUD operations for a document header. Table
// parts are loaded and stored apart, through DocumentParts.
type DocumentRepository[T any] interface {
	// Create inserts a new document
	Create(ctx context.Context, doc T) error

	// GetByID retrieves document by ID
	GetByID(ctx context.Context, docID id.ID) (T, error)

	// GetByIDForUpdate retrieves the document and locks the row in the current transaction.
	GetByIDForUpdate(ctx context.Context, docID id.ID) (T, error)

	// GetByNumber retrieves document by number
	GetByNumber(ctx context.Context, number string) (T, error)

	// Update modifies existing document (with optimistic locking)
	Update(ctx context.Context, doc T) error

	// Delete performs soft removal
	Delete(ctx context.Context, docID id.ID) error

	// List retrieves documents with cursor-based pagination
	List(ctx context.Context, filter ListFilter) (CursorListResult[T], error)

	// ListIDs returns all document IDs matching the filter (no pagination, no full data).
	// Used for filter-based batch operations (virtual "select all").
	// Safety limit: returns at most maxIDs results. If more match, returns ErrTooManyResults.
	ListIDs(ctx context.Context, filter ListFilter, maxIDs int) ([]id.ID, error)
}
