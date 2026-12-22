// Package extension_repo stores the fields an add-on declares for a catalog
// or a document of its base or of the platform (an extension): in the
// add-on's own table one to one with the entity's, read and written with the
// entity in its transaction. catalog_repo and document_repo serve the tables
// with their entities; the entity's own table is never altered.
package extension_repo

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	filterPkg "github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// Table stores an extension of an entity: the fields an add-on declares for
// the entity in a table of its own, one row per entity, whose id is the
// entity's id (PRIMARY KEY, REFERENCES the entity's table ON DELETE
// CASCADE). The add-on's migration creates it. An entity stored before the
// add-on was installed has no row and reads as the extension's zero value.
type Table struct {
	entityName string
	table      string
	model      reflect.Type // the extension's struct
	columns    []column
	filter     map[string]filterPkg.FieldSpec
	search     *Search
}

type column struct {
	name  string
	index []int
}

// Search makes the entity's list search also find entities by a column of
// the extension: the query, normalized as the column's values are, is a
// prefix of the column (an index on it serves the search).
type Search struct {
	Column    string
	Normalize func(string) string
}

// NewTable describes the extension table of entityName whose rows hold
// model (a struct of db-tagged fields); search, when set, is one of its
// columns.
func NewTable(entityName, table string, model reflect.Type, search *Search, owner reflect.Type) *Table {
	t := newTable(entityName, table, model)
	t.search = search
	t.filter = postgres.OwnedFilterFields(owner, "", postgres.ExtractFilterFieldsOf(model, t.Columns()...))
	if search != nil {
		spec, ok := t.filter[search.Column]
		if !ok || spec.IsReferencePair() {
			panic(fmt.Sprintf("extension %s: search column %q is not a searchable scalar column of %v", table, search.Column, model))
		}
	}
	return t
}

func newTable(entityName, table string, model reflect.Type) *Table {
	t := &Table{entityName: entityName, table: table, model: model}
	for _, field := range reflect.VisibleFields(model) {
		name, _, _ := strings.Cut(field.Tag.Get("db"), ",")
		if field.Anonymous || !field.IsExported() || name == "" || name == "-" {
			continue
		}
		t.columns = append(t.columns, column{name: name, index: field.Index})
	}
	return t
}

// Name is the extension's table.
func (t *Table) Name() string { return t.table }

// Model is the extension's struct.
func (t *Table) Model() reflect.Type { return t.model }

// Columns are the extension's columns, without id.
func (t *Table) Columns() []string {
	names := make([]string, 0, len(t.columns))
	for _, c := range t.columns {
		if t.model.FieldByIndex(c.index).Type == reflect.TypeFor[entity.TypedRef]() {
			names = append(names, c.name+"_type", c.name+"_id")
		} else {
			names = append(names, c.name)
		}
	}
	return names
}

// HasColumn reports whether name is one of the extension's columns.
func (t *Table) HasColumn(name string) bool {
	_, ok := t.filter[name]
	return ok
}

// Write stores value, a pointer to the extension's struct, as the row of
// the entity entityID, in the transaction of ctx.
func (t *Table) Write(ctx context.Context, entityID id.ID, value any) error {
	v := reflect.ValueOf(value)
	if v.Kind() != reflect.Pointer || v.Type().Elem() != t.model || v.IsNil() {
		return apperror.NewInternal(fmt.Errorf("extension %s: value %T is not *%v", t.table, value, t.model))
	}
	values := postgres.StructToMap(value)
	columns := make([]string, 0, len(t.columns)+1)
	placeholders := make([]string, 0, len(t.columns)+1)
	updates := make([]string, 0, len(t.columns))
	args := make([]any, 0, len(t.columns)+1)
	columns, placeholders, args = append(columns, "id"), append(placeholders, "$1"), append(args, entityID)
	for i, name := range t.Columns() {
		columns = append(columns, name)
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+2))
		updates = append(updates, name+" = EXCLUDED."+name)
		args = append(args, values[name])
	}
	sql := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) ON CONFLICT (id) DO UPDATE SET %s",
		t.table, strings.Join(columns, ", "), strings.Join(placeholders, ", "), strings.Join(updates, ", "))
	if _, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, sql, args...); err != nil {
		return t.writeError(err)
	}
	return nil
}

func (t *Table) uniqueError(err error, field string) error {
	return apperror.NewConflict("Значение уже занято другим элементом").WithDetail("field", field).WithCause(err)
}

func (t *Table) writeError(err error) error {
	for _, c := range t.columns {
		if postgres.UniqueViolationOn(err, c.name) {
			return t.uniqueError(err, c.name)
		}
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" { // check_violation
		return apperror.NewValidation("Значение не подходит").WithCause(err)
	}
	if postgres.IsForeignKeyViolation(err) {
		invalid := apperror.NewBusinessRule("INVALID_REFERENCE", "Связанный элемент удален. Выберите другой.").WithCause(err)
		var fkErr *pgconn.PgError
		if !errors.As(err, &fkErr) || fkErr == nil {
			return invalid
		}
		conventionalName := postgres.ExtractForeignKeyField(err, t.table)
		// PostgreSQL's detail carries the referencing column even for a named FK.
		_, detail, _ := strings.Cut(fkErr.Detail, "(")
		columnName, _, foundColumn := strings.Cut(detail, ")=")
		for _, c := range t.columns {
			jsonName, _, _ := strings.Cut(t.model.FieldByIndex(c.index).Tag.Get("json"), ",")
			if (foundColumn && c.name == columnName) || (!foundColumn && jsonName == conventionalName) {
				return invalid.WithDetail("field", jsonName)
			}
		}
		return invalid
	}
	return fmt.Errorf("write %s: %w", t.table, err)
}

// Load reads the rows of ids, in the transaction of ctx when there is one;
// an entity without a row is absent from the result.
func (t *Table) Load(ctx context.Context, ids []id.ID) (map[id.ID]any, error) {
	return t.loadColumns(ctx, ids, t.columns, t.Columns())
}

// LoadColumns reads only the requested logical columns of the extension rows
// for ids, in the table's canonical column order.
func (t *Table) LoadColumns(ctx context.Context, ids []id.ID, cols []string) (map[id.ID]any, error) {
	if len(cols) == 0 {
		return make(map[id.ID]any), nil
	}
	want := make(map[string]bool, len(cols))
	for _, c := range cols {
		want[c] = true
	}
	selected := make([]column, 0, len(want))
	sqlCols := make([]string, 0, len(want))
	for _, c := range t.columns {
		if !want[c.name] {
			continue
		}
		delete(want, c.name)
		selected = append(selected, c)
		if t.model.FieldByIndex(c.index).Type == reflect.TypeFor[entity.TypedRef]() {
			sqlCols = append(sqlCols, c.name+"_type", c.name+"_id")
		} else {
			sqlCols = append(sqlCols, c.name)
		}
	}
	if len(want) > 0 {
		return nil, apperror.NewValidation("invalid extension fields parameter")
	}
	return t.loadColumns(ctx, ids, selected, sqlCols)
}

func (t *Table) loadColumns(ctx context.Context, ids []id.ID, cols []column, sqlCols []string) (map[id.ID]any, error) {
	result := make(map[id.ID]any, len(ids))
	if len(ids) == 0 || len(cols) == 0 {
		return result, nil
	}
	sql := fmt.Sprintf("SELECT id, %s FROM %s WHERE id = ANY($1)", strings.Join(sqlCols, ", "), t.table)
	return t.load(ctx, sql, ids, cols, result)
}

func (t *Table) load(ctx context.Context, sql string, arg any, cols []column, result map[id.ID]any) (map[id.ID]any, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, sql, arg)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", t.table, err)
	}
	defer rows.Close()
	rows = postgres.ModelRows(rows, t.model, t.table)
	for rows.Next() {
		var rowID id.ID
		value := reflect.New(t.model)
		targets := make([]any, 0, len(cols)+1)
		targets = append(targets, &rowID)
		for _, c := range cols {
			targets = append(targets, value.Elem().FieldByIndex(c.index).Addr().Interface())
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, fmt.Errorf("read %s: %w", t.table, err)
		}
		result[rowID] = value.Interface()
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", t.table, err)
	}
	return result, nil
}

// Stored reads the stored extension of the entity, a zero one when it has
// no row, without the reader's field policy: the write path compares it
// with an edited value.
func (t *Table) Stored(ctx context.Context, entityID id.ID) (any, error) {
	rows, err := t.Load(ctx, []id.ID{entityID})
	if err != nil {
		return nil, err
	}
	if value, ok := rows[entityID]; ok {
		return value, nil
	}
	return reflect.New(t.model).Interface(), nil
}

// ValueOf is the extension's value on an entity, nil when it has none.
func (t *Table) ValueOf(item any) any {
	extensible, ok := item.(entity.Extensible)
	if !ok {
		return nil
	}
	return extensible.ExtensionValues().Find(reflect.PointerTo(t.model))
}

// WriteOf stores the extension of an entity: its value, or a zero one, put
// on the entity, when create is set and it has none. Without create an
// entity without a value keeps the stored row.
func (t *Table) WriteOf(ctx context.Context, item interface{ GetID() id.ID }, create bool) error {
	value := t.ValueOf(item)
	if value == nil {
		if !create {
			return nil
		}
		value = reflect.New(t.model).Interface()
		if extensible, ok := item.(entity.Extensible); ok {
			extensible.ExtensionValues().Put(value)
		}
	}
	return t.Write(ctx, item.GetID(), value)
}

// Attach loads the extension of each entity and puts it on the entity: its
// row, or a zero value for an entity without one.
func (t *Table) Attach(ctx context.Context, items ...any) error {
	return t.attach(ctx, nil, items...)
}

// AttachColumns loads only the requested extension columns for each entity and
// puts them on the entity (or a zero value for an entity without a row). When
// cols is empty, no SQL query is issued.
func (t *Table) AttachColumns(ctx context.Context, cols []string, items ...any) error {
	if len(cols) == 0 {
		return nil
	}
	return t.attach(ctx, cols, items...)
}

func (t *Table) attach(ctx context.Context, cols []string, items ...any) error {
	type target struct {
		id   id.ID
		into entity.Extensible
	}
	targets := make([]target, 0, len(items))
	ids := make([]id.ID, 0, len(items))
	for _, item := range items {
		extensible, ok := item.(entity.Extensible)
		identified, hasID := item.(interface{ GetID() id.ID })
		if !ok || !hasID {
			continue
		}
		targets = append(targets, target{id: identified.GetID(), into: extensible})
		ids = append(ids, identified.GetID())
	}
	var (
		rows map[id.ID]any
		err  error
	)
	if cols == nil {
		rows, err = t.Load(ctx, ids)
	} else {
		rows, err = t.LoadColumns(ctx, ids, cols)
	}
	if err != nil {
		return err
	}
	for _, target := range targets {
		value, ok := rows[target.id]
		if !ok {
			value = reflect.New(t.model).Interface()
		}
		target.into.ExtensionValues().Put(value)
	}
	return nil
}

// searchCondition finds the entities of parent whose search column starts
// with the normalized query; nil without a search, when the query
// normalizes to nothing, or when the reader's field policy hides the column.
func (t *Table) searchCondition(ctx context.Context, parent, query string) squirrel.Sqlizer {
	if t.search == nil {
		return nil
	}
	if policy := security.GetFieldPolicy(ctx, t.entityName, "read"); policy != nil && !policy.IsFieldAllowed(t.search.Column) {
		return nil
	}
	normalized := strings.TrimSpace(query)
	if t.search.Normalize != nil {
		normalized = t.search.Normalize(normalized)
	}
	if normalized == "" {
		return nil
	}
	pattern := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(normalized) + "%"
	return squirrel.Expr(fmt.Sprintf("%s.id IN (SELECT id FROM %s WHERE %s LIKE ?)", parent, t.table, t.search.Column), pattern)
}
