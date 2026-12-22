package catalog_repo

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/extension_repo"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
)

// RegisterExtensionTable lets the list filters and the search of the catalog
// reach the columns of an extension table (see extension_repo.Table).
func (r *BaseCatalogRepo[T]) RegisterExtensionTable(table *extension_repo.Table) {
	r.extensions.Add(r.tableName, r.filterFields, table)
}

// searchCondition is the list search: every token in the name or the code,
// or the whole query in the search column of an extension.
func (r *BaseCatalogRepo[T]) searchCondition(ctx context.Context, query string) squirrel.Sqlizer {
	return r.extensions.SearchCondition(ctx, query, pgfilter.BuildSearchConditions(query, []string{"name", "code"}))
}

// extensionRegistrar is a catalog repository whose filters reach extension
// tables: BaseCatalogRepo and repositories that embed or wrap it.
type extensionRegistrar interface {
	RegisterExtensionTable(*extension_repo.Table)
}

// ExtendedRepository is a catalog repository that reads and writes an
// extension table with the catalog: in the same transaction, after the
// item's own row.
type ExtendedRepository[T entity.CatalogEntity] struct {
	inner domain.CatalogRepository[T]
	table *extension_repo.Table
}

// NewExtendedRepository extends inner, whose list filters and search learn
// the extension's columns.
func NewExtendedRepository[T entity.CatalogEntity](inner domain.CatalogRepository[T], table *extension_repo.Table) *ExtendedRepository[T] {
	registrar, ok := inner.(extensionRegistrar)
	if !ok {
		panic(fmt.Sprintf("extension %s: the repository %T does not embed BaseCatalogRepo", table.Name(), inner))
	}
	registrar.RegisterExtensionTable(table)
	return &ExtendedRepository[T]{inner: inner, table: table}
}

var _ domain.CatalogRepository[*entity.Catalog] = (*ExtendedRepository[*entity.Catalog])(nil)

// RegisterExtensionTable forwards an additional extension to the base repository.
func (r *ExtendedRepository[T]) RegisterExtensionTable(table *extension_repo.Table) {
	r.inner.(extensionRegistrar).RegisterExtensionTable(table)
}

func (r *ExtendedRepository[T]) attach(ctx context.Context, items ...T) error {
	values := make([]any, len(items))
	for i, item := range items {
		values[i] = item
	}
	return r.table.Attach(ctx, values...)
}

func (r *ExtendedRepository[T]) attachColumns(ctx context.Context, cols []string, items ...T) error {
	if len(cols) == 0 || len(items) == 0 {
		return nil
	}
	values := make([]any, len(items))
	for i, item := range items {
		values[i] = item
	}
	return r.table.AttachColumns(ctx, cols, values...)
}

// Create stores the item, then its extension (a zero one when it has none).
func (r *ExtendedRepository[T]) Create(ctx context.Context, item T) error {
	if err := r.inner.Create(ctx, item); err != nil {
		return err
	}
	return r.table.WriteOf(ctx, item, true)
}

// Update stores the item, then its extension; an item without an extension
// value keeps the stored one.
func (r *ExtendedRepository[T]) Update(ctx context.Context, item T) error {
	if err := r.inner.Update(ctx, item); err != nil {
		return err
	}
	return r.table.WriteOf(ctx, item, false)
}

func (r *ExtendedRepository[T]) GetByID(ctx context.Context, entityID id.ID) (T, error) {
	item, err := r.inner.GetByID(ctx, entityID)
	if err != nil {
		return item, err
	}
	return item, r.attach(ctx, item)
}

func (r *ExtendedRepository[T]) GetByCode(ctx context.Context, code string) (T, error) {
	item, err := r.inner.GetByCode(ctx, code)
	if err != nil {
		return item, err
	}
	return item, r.attach(ctx, item)
}

func (r *ExtendedRepository[T]) GetByOwnerCode(ctx context.Context, owner id.ID, code string) (T, error) {
	repo, ok := r.inner.(domain.OwnedCodeRepository[T])
	if !ok {
		var zero T
		return zero, apperror.NewInternal(fmt.Errorf("repository %T has no owner-scoped code lookup", r.inner))
	}
	item, err := repo.GetByOwnerCode(ctx, owner, code)
	if err != nil {
		return item, err
	}
	return item, r.attach(ctx, item)
}

func (r *ExtendedRepository[T]) ExistsByOwnerCode(ctx context.Context, owner id.ID, code string) (bool, error) {
	repo, ok := r.inner.(domain.OwnedCodeRepository[T])
	if !ok {
		return false, apperror.NewInternal(fmt.Errorf("repository %T has no owner-scoped code lookup", r.inner))
	}
	return repo.ExistsByOwnerCode(ctx, owner, code)
}

func (r *ExtendedRepository[T]) List(ctx context.Context, filter domain.ListFilter) (domain.CursorListResult[T], error) {
	result, err := r.inner.List(ctx, filter)
	if err != nil || filter.CountOnly {
		return result, err
	}
	if proj, ok := domain.ProjectedList(filter); ok {
		cols := proj.ExtensionColumns[r.table.Name()]
		if len(cols) == 0 {
			return result, nil
		}
		return result, r.attachColumns(ctx, cols, result.Items...)
	}
	return result, r.attach(ctx, result.Items...)
}

func (r *ExtendedRepository[T]) GetTree(ctx context.Context, rootID *id.ID) ([]T, error) {
	items, err := r.inner.GetTree(ctx, rootID)
	if err != nil {
		return nil, err
	}
	return items, r.attach(ctx, items...)
}

func (r *ExtendedRepository[T]) GetPath(ctx context.Context, entityID id.ID) ([]T, error) {
	items, err := r.inner.GetPath(ctx, entityID)
	if err != nil {
		return nil, err
	}
	return items, r.attach(ctx, items...)
}

// Delete removes the item; its extension row goes with it (ON DELETE CASCADE).
func (r *ExtendedRepository[T]) Delete(ctx context.Context, entityID id.ID) error {
	return r.inner.Delete(ctx, entityID)
}

func (r *ExtendedRepository[T]) SetDeletionMark(ctx context.Context, entityID id.ID, marked bool) error {
	return r.inner.SetDeletionMark(ctx, entityID, marked)
}

func (r *ExtendedRepository[T]) PreLockDeletionMark(ctx context.Context) error {
	if repo, ok := r.inner.(domain.DeletionMarkPreLocker); ok {
		return repo.PreLockDeletionMark(ctx)
	}
	return nil
}

func (r *ExtendedRepository[T]) Exists(ctx context.Context, entityID id.ID) (bool, error) {
	return r.inner.Exists(ctx, entityID)
}

func (r *ExtendedRepository[T]) ExistsByCode(ctx context.Context, code string) (bool, error) {
	return r.inner.ExistsByCode(ctx, code)
}

// LockCodeSeries forwards the code series lock of the extended catalog.
func (r *ExtendedRepository[T]) LockCodeSeries(ctx context.Context) error {
	locker, ok := r.inner.(domain.CodeSeriesLocker)
	if !ok {
		return apperror.NewInternal(fmt.Errorf("repository %T has no code series lock", r.inner))
	}
	return locker.LockCodeSeries(ctx)
}

// LockHierarchy forwards the hierarchy lock of a hierarchical catalog.
func (r *ExtendedRepository[T]) LockHierarchy(ctx context.Context) error {
	locker, ok := r.inner.(domain.HierarchyLocker)
	if !ok {
		return apperror.NewInternal(fmt.Errorf("repository %T has no locking port", r.inner))
	}
	return locker.LockHierarchy(ctx)
}

// The inner list builder already includes the registered extension predicates.
func (r *ExtendedRepository[T]) LookupRows(ctx context.Context, f domain.ListFilter, fields domain.LookupFields, policy []string, project func(T) *domain.LookupRow) (domain.LookupPage, error) {
	reader, ok := r.inner.(domain.LookupRepository[T])
	if !ok {
		return domain.LookupPage{}, fmt.Errorf("extension: lookup reader unavailable")
	}
	return reader.LookupRows(ctx, f, fields, policy, project)
}
