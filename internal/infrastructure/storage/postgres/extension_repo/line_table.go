package extension_repo

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// LineTable stores the nonzero extension values of a document's table part.
type LineTable struct {
	table                *Table
	partTable, partField string
}

func NewLineTable(table, partTable, partField string, model reflect.Type) *LineTable {
	return &LineTable{table: newTable(partField, table, model), partTable: partTable, partField: partField}
}

// Load reads only the extension rows that belong to this document.
func (t *LineTable) Load(ctx context.Context, documentID id.ID) (map[id.ID]any, error) {
	sql := "SELECT ext.line_id, ext." + strings.Join(t.table.Columns(), ", ext.") +
		" FROM " + t.table.table + " ext JOIN " + t.partTable +
		" part ON part.line_id = ext.line_id WHERE part.document_id = $1"
	return t.table.load(ctx, sql, documentID, t.table.columns, make(map[id.ID]any))
}

// Replace writes the current rows, after the base part has been saved.
func (t *LineTable) Replace(ctx context.Context, documentID id.ID, lines []id.ID, values reflect.Value) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := q.Exec(ctx, "DELETE FROM "+t.table.table+" WHERE line_id IN (SELECT line_id FROM "+t.partTable+" WHERE document_id = $1)", documentID); err != nil {
		return fmt.Errorf("clear %s: %w", t.table.table, err)
	}
	columns := append([]string{"line_id"}, t.table.Columns()...)
	perChunk := postgres.MaxBindParameters / len(columns)
	newInsert := func() squirrel.InsertBuilder {
		return squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).Insert(t.table.table).Columns(columns...)
	}
	insert := newInsert()
	pending := 0
	for _, lineID := range lines {
		value := values.MapIndex(reflect.ValueOf(lineID))
		if !value.IsValid() || value.IsNil() || value.Elem().IsZero() {
			continue
		}
		args := make([]any, 0, len(columns))
		args = append(args, lineID)
		row := postgres.StructToMap(value.Interface())
		for _, col := range columns[1:] {
			args = append(args, row[col])
		}
		insert = insert.Values(args...)
		pending++
		if pending == perChunk {
			if err := t.insert(ctx, insert); err != nil {
				return err
			}
			insert, pending = newInsert(), 0
		}
	}
	if pending > 0 {
		return t.insert(ctx, insert)
	}
	return nil
}

func (t *LineTable) insert(ctx context.Context, insert squirrel.InsertBuilder) error {
	query, args, err := insert.ToSql()
	if err != nil {
		return fmt.Errorf("build %s insert: %w", t.table.table, err)
	}
	if _, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, query, args...); err != nil {
		for _, c := range t.table.columns {
			if postgres.UniqueViolationOn(err, c.name) {
				jsonName, _, _ := strings.Cut(t.table.model.FieldByIndex(c.index).Tag.Get("json"), ",")
				return t.table.uniqueError(err, t.partField+"."+jsonName)
			}
		}
		return t.table.writeError(err)
	}
	return nil
}
