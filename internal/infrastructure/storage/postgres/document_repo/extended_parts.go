package document_repo

import (
	"context"
	"reflect"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/extension_repo"
)

// ExtendedParts persists a line extension with the underlying document parts.
type ExtendedParts[T PartDocument] struct {
	inner         domain.DocumentParts[T]
	table         *extension_repo.LineTable
	model         reflect.Type
	field, lineID string
}

func NewExtendedParts[T PartDocument](inner domain.DocumentParts[T], table *extension_repo.LineTable, model reflect.Type, field, lineID string) *ExtendedParts[T] {
	return &ExtendedParts[T]{inner: inner, table: table, model: model, field: field, lineID: lineID}
}

func (p *ExtendedParts[T]) LoadParts(ctx context.Context, doc T) error {
	if err := p.inner.LoadParts(ctx, doc); err != nil {
		return err
	}
	return p.loadLineExtensions(ctx, doc)
}

func (p *ExtendedParts[T]) RestoreMissingParts(ctx context.Context, doc T) error {
	if restorer, ok := p.inner.(domain.DocumentPartsRestorer[T]); ok {
		if err := restorer.RestoreMissingParts(ctx, doc); err != nil {
			return err
		}
	}
	if !entity.LineExtensionValues(any(doc).(entity.Extensible), p.model, false).IsNil() {
		return nil
	}
	return p.loadLineExtensions(ctx, doc)
}

func (p *ExtendedParts[T]) loadLineExtensions(ctx context.Context, doc T) error {
	rows, err := p.table.Load(ctx, doc.GetID())
	if err != nil {
		return err
	}
	values := entity.LineExtensionValues(any(doc).(entity.Extensible), p.model, true)
	values.Clear()
	for lineID, value := range rows {
		values.SetMapIndex(reflect.ValueOf(lineID), reflect.ValueOf(value))
	}
	return nil
}

func (p *ExtendedParts[T]) SaveParts(ctx context.Context, doc T) error {
	if err := p.inner.SaveParts(ctx, doc); err != nil {
		return err
	}
	lines := reflect.ValueOf(doc).Elem().FieldByName(p.field)
	ids := make([]id.ID, lines.Len())
	for i := range ids {
		ids[i] = lines.Index(i).FieldByName(p.lineID).Interface().(id.ID)
	}
	return p.table.Replace(ctx, doc.GetID(), ids, entity.LineExtensionValues(any(doc).(entity.Extensible), p.model, false))
}
