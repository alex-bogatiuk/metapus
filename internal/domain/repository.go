// Package domain provides core business logic interfaces and types.
package domain

import (
	"context"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

// --- Filter & Pagination ---

// ListSearchField matches the list query against a text field of the
// catalog or one of its references. Path names metadata fields, never SQL.
type ListSearchField struct {
	Path string
	// Owned is the key of a subordinate catalog of this one whose field Path
	// is: the owner matches when one of its records has exactly the query's
	// value, as a barcode does.
	Owned string
	// Normalize transforms the query for a field stored in canonical form.
	Normalize func(string) string
	// DigitsOnly ignores punctuation in stored numbers and in the query.
	DigitsOnly bool
}

// ListFilter contains common filtering options for list operations.
// Uses cursor-based (keyset) pagination — no Offset.
type ListFilter struct {
	// Search performs full-text search on searchable fields
	Search string

	// IDs filters by specific IDs
	IDs []id.ID

	// IncludeDeleted includes soft-deleted records
	IncludeDeleted bool

	// ParentID filters by parent (for hierarchical catalogs)
	ParentID *id.ID

	// IsFolder filters folders only or items only
	IsFolder *bool

	// AdvancedFilters - list of arbitrary filters (analogous to 1C filtering)
	AdvancedFilters []filter.Item

	// OrderBy specifies sorting (e.g., "name", "-created_at")
	OrderBy string

	// Limit is the max number of items to return per page
	Limit int

	// CursorReq contains cursor-based pagination parameters (after/before/around)
	CursorReq *cursor.Request

	// DataScope provides row-level security constraints.
	// When set, repositories use it to add WHERE conditions limiting
	// visibility by organization_id, counterparty_id, etc.
	DataScope *security.DataScope

	// SkipCount omits totals for ordinary list pages.
	SkipCount bool
	// CountOnly requests a total without a page. An unavailable total is nil.
	CountOnly    bool
	countColumns []string
	projection   *ListProjection
}

// DefaultListFilter returns sensible defaults.
func DefaultListFilter() ListFilter {
	return ListFilter{
		Limit:   50,
		OrderBy: "name",
	}
}

// CursorListResult contains cursor-paginated results.
type CursorListResult[T any] struct {
	Items       []T    `json:"items"`
	NextCursor  string `json:"nextCursor,omitempty"`
	PrevCursor  string `json:"prevCursor,omitempty"`
	HasMore     bool   `json:"hasMore"`
	HasPrev     bool   `json:"hasPrev"`
	TargetIndex *int   `json:"targetIndex,omitempty"`
	// TotalCount is the total number of matching records.
	// nil means the total was skipped or is unavailable under the read policy.
	TotalCount *int64 `json:"totalCount"`
}

// --- Repository Interfaces ---

// CatalogRepository defines CRUD operations for catalog entities.
type CatalogRepository[T entity.CatalogEntity] interface {
	// Create inserts a new entity
	Create(ctx context.Context, entity T) error

	// GetByID retrieves entity by ID
	GetByID(ctx context.Context, id id.ID) (T, error)

	// GetByCode retrieves entity by code (unique within tenant)
	GetByCode(ctx context.Context, code string) (T, error)

	// Update modifies existing entity (with optimistic locking)
	Update(ctx context.Context, entity T) error

	// Delete performs physical removal.
	Delete(ctx context.Context, id id.ID) error

	// SetDeletionMark sets or clears the deletion mark
	SetDeletionMark(ctx context.Context, id id.ID, marked bool) error

	// List retrieves entities with cursor-based pagination
	List(ctx context.Context, filter ListFilter) (CursorListResult[T], error)

	// ExistsByCode checks if entity with given code exists
	ExistsByCode(ctx context.Context, code string) (bool, error)

	// GetTree retrieves hierarchical structure (for hierarchical catalogs)
	GetTree(ctx context.Context, rootID *id.ID) ([]T, error)
}

// --- Hooks ---

// HookEvent represents lifecycle event type.
type HookEvent string

const (
	BeforeCreate HookEvent = "before_create"
	BeforeUpdate HookEvent = "before_update"
	BeforeDelete HookEvent = "before_delete"
	// Mandatory hooks execute after the write and before the outer commit.
	// Failures roll back the mutation. External work is enqueued to an outbox here.
	TransactionCreate            HookEvent = "transaction_create"
	TransactionUpdate            HookEvent = "transaction_update"
	TransactionDelete            HookEvent = "transaction_delete"
	TransactionSetDeletionMark   HookEvent = "transaction_set_deletion_mark"
	TransactionClearDeletionMark HookEvent = "transaction_clear_deletion_mark"
	// A document's posting and its cancellation, after its movements and its
	// row are written: the row stays locked until the commit.
	TransactionPost   HookEvent = "transaction_post"
	TransactionUnpost HookEvent = "transaction_unpost"
)

// Hook is a function that runs at specific lifecycle points.
type Hook[T any] func(ctx context.Context, entity T) error

// hookEntry stores a hook with its priority and optional name.
// Lower Priority values run first (default = 0).
type hookEntry[T any] struct {
	Priority int
	Name     string
	Fn       Hook[T]
}

// HookRegistry stores lifecycle hooks for an entity type.
// Hooks are executed in priority order (lower = first).
// When multiple extensions register hooks for the same event,
// priority ensures deterministic execution order.
type HookRegistry[T any] struct {
	hooks map[HookEvent][]hookEntry[T]
}

// NewHookRegistry creates an empty hook registry.
func NewHookRegistry[T any]() *HookRegistry[T] {
	return &HookRegistry[T]{
		hooks: make(map[HookEvent][]hookEntry[T]),
	}
}

// On registers a hook for the specified event with default priority (0).
func (r *HookRegistry[T]) On(event HookEvent, hook Hook[T]) {
	r.hooks[event] = append(r.hooks[event], hookEntry[T]{Fn: hook})
	sortHookEntries(r.hooks[event])
}

// OnWithPriority registers a named hook with explicit priority.
// Lower priority values run first. Use this when hook ordering matters
// (e.g., validation before audit logging).
func (r *HookRegistry[T]) OnWithPriority(event HookEvent, priority int, name string, hook Hook[T]) {
	r.hooks[event] = append(r.hooks[event], hookEntry[T]{
		Priority: priority,
		Name:     name,
		Fn:       hook,
	})
	sortHookEntries(r.hooks[event])
}

// Run executes all hooks for the specified event in priority order.
func (r *HookRegistry[T]) Run(ctx context.Context, event HookEvent, entity T) error {
	entries := r.hooks[event]
	if len(entries) == 0 {
		return nil
	}

	// Registration is completed at startup. Execution only reads the registry,
	// so simultaneous first requests cannot race while sorting shared hooks.

	for _, entry := range entries {
		if err := entry.Fn(ctx, entity); err != nil {
			return err
		}
	}
	return nil
}

// sortHookEntries performs insertion sort (stable, optimal for small slices).
func sortHookEntries[T any](entries []hookEntry[T]) {
	for i := 1; i < len(entries); i++ {
		key := entries[i]
		j := i - 1
		for j >= 0 && entries[j].Priority > key.Priority {
			entries[j+1] = entries[j]
			j--
		}
		entries[j+1] = key
	}
}

// Shorthands that register a hook with the default priority 0.

// OnBeforeCreate registers a hook to run before create.
func (r *HookRegistry[T]) OnBeforeCreate(hook Hook[T]) {
	r.On(BeforeCreate, hook)
}

// OnBeforeUpdate registers a hook to run before update.
func (r *HookRegistry[T]) OnBeforeUpdate(hook Hook[T]) {
	r.On(BeforeUpdate, hook)
}

// OnBeforeDelete registers a hook to run before delete.
func (r *HookRegistry[T]) OnBeforeDelete(hook Hook[T]) {
	r.On(BeforeDelete, hook)
}

// RunBeforeCreate executes all before-create hooks.
func (r *HookRegistry[T]) RunBeforeCreate(ctx context.Context, entity T) error {
	return r.Run(ctx, BeforeCreate, entity)
}

// RunBeforeUpdate executes all before-update hooks.
func (r *HookRegistry[T]) RunBeforeUpdate(ctx context.Context, entity T) error {
	return r.Run(ctx, BeforeUpdate, entity)
}

// RunBeforeDelete executes all before-delete hooks.
func (r *HookRegistry[T]) RunBeforeDelete(ctx context.Context, entity T) error {
	return r.Run(ctx, BeforeDelete, entity)
}
