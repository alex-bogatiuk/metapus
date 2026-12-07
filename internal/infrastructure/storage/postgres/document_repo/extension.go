package document_repo

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/extension_repo"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
)

// RegisterExtensionTable lets the list filters and the search of the
// document reach the columns of an extension table (see extension_repo.Table).
func (r *BaseDocumentRepo[T]) RegisterExtensionTable(table *extension_repo.Table) {
	r.extensions.Add(r.tableName, r.filterFields, table)
}

// searchCondition is the list search: every token in the number, or the
// whole query in the search column of an extension.
func (r *BaseDocumentRepo[T]) searchCondition(ctx context.Context, query string) squirrel.Sqlizer {
	return r.extensions.SearchCondition(ctx, query, pgfilter.BuildSearchConditions(query, []string{"number"}))
}

// extensionRegistrar is a document repository whose filters reach extension
// tables: BaseDocumentRepo and repositories that embed or wrap it.
type extensionRegistrar interface {
	RegisterExtensionTable(*extension_repo.Table)
}

// ExtendedRepository is a document repository that reads and writes an
// extension table with the document's header: in the same transaction,
// after the header's own row. The posting, the deletion mark and the
// status change write the document as it was read, so its extension is
// written back unchanged.
type ExtendedRepository[T interface{ GetID() id.ID }] struct {
	inner domain.HeaderDocumentRepository[T]
	table *extension_repo.Table
}

// NewExtendedRepository extends inner, whose list filters and search learn
// the extension's columns.
func NewExtendedRepository[T interface{ GetID() id.ID }](inner domain.HeaderDocumentRepository[T], table *extension_repo.Table) *ExtendedRepository[T] {
	registrar, ok := inner.(extensionRegistrar)
	if !ok {
		panic(fmt.Sprintf("extension %s: the repository %T does not embed BaseDocumentRepo", table.Name(), inner))
	}
	registrar.RegisterExtensionTable(table)
	return &ExtendedRepository[T]{inner: inner, table: table}
}

// RegisterExtensionTable forwards an additional extension to the base repository.
func (r *ExtendedRepository[T]) RegisterExtensionTable(table *extension_repo.Table) {
	r.inner.(extensionRegistrar).RegisterExtensionTable(table)
}

func (r *ExtendedRepository[T]) attach(ctx context.Context, docs ...T) error {
	values := make([]any, len(docs))
	for i, doc := range docs {
		values[i] = doc
	}
	return r.table.Attach(ctx, values...)
}

// Create stores the document, then its extension (a zero one when it has none).
func (r *ExtendedRepository[T]) Create(ctx context.Context, doc T) error {
	if err := r.inner.Create(ctx, doc); err != nil {
		return err
	}
	return r.table.WriteOf(ctx, doc, true)
}

// Update stores the document, then its extension; a document without an
// extension value keeps the stored one.
func (r *ExtendedRepository[T]) Update(ctx context.Context, doc T) error {
	if err := r.inner.Update(ctx, doc); err != nil {
		return err
	}
	return r.table.WriteOf(ctx, doc, false)
}

func (r *ExtendedRepository[T]) GetByID(ctx context.Context, docID id.ID) (T, error) {
	doc, err := r.inner.GetByID(ctx, docID)
	if err != nil {
		return doc, err
	}
	return doc, r.attach(ctx, doc)
}

func (r *ExtendedRepository[T]) GetByIDForUpdate(ctx context.Context, docID id.ID) (T, error) {
	doc, err := r.inner.GetByIDForUpdate(ctx, docID)
	if err != nil {
		return doc, err
	}
	return doc, r.attach(ctx, doc)
}

func (r *ExtendedRepository[T]) GetByNumber(ctx context.Context, number string) (T, error) {
	doc, err := r.inner.GetByNumber(ctx, number)
	if err != nil {
		return doc, err
	}
	return doc, r.attach(ctx, doc)
}

// Delete marks the document deleted; its extension row stays with it.
func (r *ExtendedRepository[T]) Delete(ctx context.Context, docID id.ID) error {
	return r.inner.Delete(ctx, docID)
}

func (r *ExtendedRepository[T]) List(ctx context.Context, filter domain.ListFilter) (domain.CursorListResult[T], error) {
	result, err := r.inner.List(ctx, filter)
	if err != nil {
		return result, err
	}
	return result, r.attach(ctx, result.Items...)
}

func (r *ExtendedRepository[T]) ListIDs(ctx context.Context, filter domain.ListFilter, maxIDs int) ([]id.ID, error) {
	return r.inner.ListIDs(ctx, filter, maxIDs)
}

var _ domain.HeaderDocumentRepository[*entity.Document] = (*ExtendedRepository[*entity.Document])(nil)
