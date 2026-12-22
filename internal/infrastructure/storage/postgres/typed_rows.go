package postgres

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/georgysavva/scany/v2/pgxscan"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// typedRows presents adjacent type/ID columns to scany as one model field.
type typedRows struct {
	pgx.Rows
	table  string
	fields []pgconn.FieldDescription
}

func ModelRows(rows pgx.Rows, model reflect.Type, table string) pgx.Rows {
	for model.Kind() == reflect.Pointer || model.Kind() == reflect.Slice {
		model = model.Elem()
	}
	refs := getOrCreateFlatMetadata(model).refs
	if len(refs) == 0 {
		return rows
	}
	raw := rows.FieldDescriptions()
	fields := make([]pgconn.FieldDescription, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		f := raw[i]
		if base, ok := strings.CutSuffix(f.Name, "_type"); ok && refs[base] && i+1 < len(raw) && raw[i+1].Name == base+"_id" {
			f.Name = base
			i++
		}
		fields = append(fields, f)
	}
	return &typedRows{Rows: rows, table: table, fields: fields}
}
func (r *typedRows) FieldDescriptions() []pgconn.FieldDescription { return r.fields }
func (r *typedRows) Scan(dest ...any) error {
	type pair struct {
		target *entity.TypedRef
		name   *string
		key    *id.ID
		column string
	}
	physical := make([]any, 0, len(r.Rows.FieldDescriptions()))
	var pairs []*pair
	for i, d := range dest {
		if ref, ok := d.(*entity.TypedRef); ok {
			p := &pair{target: ref, column: r.fields[i].Name}
			pairs = append(pairs, p)
			physical = append(physical, &p.name, &p.key)
		} else {
			physical = append(physical, d)
		}
	}
	if err := r.Rows.Scan(physical...); err != nil {
		return err
	}
	for _, p := range pairs {
		// NULLs are an empty reference of an object, an empty type with the
		// nil UUID one of a register, whose key columns are NOT NULL.
		if p.name == nil && p.key == nil || p.name != nil && p.key != nil && *p.name == "" && id.IsNil(*p.key) {
			*p.target = entity.TypedRef{}
			continue
		}
		if p.name == nil || p.key == nil || *p.name == "" || id.IsNil(*p.key) {
			return fmt.Errorf("%s.%s: incomplete typed reference", r.table, p.column)
		}
		*p.target = entity.NewTypedRef(*p.name, *p.key)
	}
	return nil
}

func ReadModel(ctx context.Context, q Querier, table string, dest any, query string, args ...any) error {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	model := reflect.TypeOf(dest).Elem()
	wrapped := ModelRows(rows, model, table)
	if model.Kind() == reflect.Slice {
		return pgxscan.ScanAll(dest, wrapped)
	}
	return pgxscan.ScanOne(dest, wrapped)
}
