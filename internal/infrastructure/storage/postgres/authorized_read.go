package postgres

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Masterminds/squirrel"
	"github.com/georgysavva/scany/v2/pgxscan"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type authorizedReadAdapter struct{ registry *metadata.Registry }

func NewAuthorizedReadService(reg *metadata.Registry, policies *security.PolicyEngine) *readaccess.Service {
	adapter := &authorizedReadAdapter{reg}
	return readaccess.New(adapter, adapter, policies)
}

// userPresentation is an explicit auth projection; credentials are never selected.
type userPresentation struct {
	ID        id.ID   `db:"id" json:"id"`
	FirstName *string `db:"first_name" json:"firstName"`
	LastName  *string `db:"last_name" json:"lastName"`
	Email     string  `db:"email" json:"email"`
}

func (u *userPresentation) GetID() id.ID { return u.ID }
func (a *authorizedReadAdapter) model(key string) (metadata.EntityDef, bool) {
	if key == "users" || key == "user" {
		return metadata.EntityDef{Key: "user", TableName: "auth_users", ReadModel: userPresentation{}, Fields: []metadata.FieldDef{
			{Name: "id", DBColumn: "id"}, {Name: "firstName", DBColumn: "first_name"},
			{Name: "lastName", DBColumn: "last_name"}, {Name: "email", DBColumn: "email"},
		}}, true
	}
	return referenceMetadata(a.registry, key)
}

func (a *authorizedReadAdapter) Definition(key string) (readaccess.Definition, bool) {
	def, ok := a.model(key)
	if !ok {
		for _, candidate := range a.registry.List() {
			if candidate.TableName == key {
				def, ok = candidate, true
				break
			}
		}
	}
	if !ok || def.ReadModel == nil || def.TableName == "" {
		return readaccess.Definition{}, false
	}
	d := readaccess.Definition{Key: def.Key, Permission: def.ReadPermission, Table: def.TableName, Dimensions: def.RLSDimensions, MovementSources: def.MovementSources, AddOnMovementSources: def.AddOnMovementSources, Register: def.Register != nil}
	t := reflect.TypeOf(def.ReadModel)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	columns := extractColumnsFromType(t)
	d.SoftDelete = slices.Contains(columns, "_deleted_at")
	d.HasDeletionMark = slices.Contains(columns, "deletion_mark")
	d.HasFolder = slices.Contains(columns, "is_folder")
	if def.Key == "user" {
		d.RequiredRoles = []string{"admin"}
	}
	for _, f := range def.Fields {
		if f.DBColumn != "" {
			d.Fields = append(d.Fields, readaccess.Field{Name: f.Name, Column: f.DBColumn, WriteOnly: f.WriteOnly})
		}
	}
	return d, true
}

func (a *authorizedReadAdapter) Read(ctx context.Context, d readaccess.Definition, request readaccess.Query) ([]readaccess.Record, error) {
	def, ok := a.model(d.Key)
	if !ok {
		return nil, fmt.Errorf("read entity is no longer registered")
	}
	if def.Register != nil {
		return nil, fmt.Errorf("register %s is read through its report views", d.Key)
	}
	modelType := reflect.TypeOf(def.ReadModel)
	for modelType.Kind() == reflect.Pointer {
		modelType = modelType.Elem()
	}
	columns := extractColumnsFromType(modelType)
	projection := columns
	if request.PresentationOnly {
		projection = make([]string, 0, 4+len(d.Dimensions))
		dimensions := slices.Collect(maps.Values(d.Dimensions))
		refs := getOrCreateFlatMetadata(modelType).refs
		for _, col := range columns {
			logical := col
			for _, suffix := range []string{"_type", "_id"} {
				if base, ok := strings.CutSuffix(col, suffix); ok && refs[base] {
					logical = base
				}
			}
			if request.PolicyColumns[logical] || col == "id" || col == "name" || col == "number" || col == "date" || slices.Contains(dimensions, col) {
				projection = append(projection, col)
			}
		}
	}
	q := squirrel.Select(projection...).From(d.Table).OrderBy("id ASC")
	if slices.Contains(columns, "_deleted_at") && !request.IncludeDeletionMarked {
		q = q.Where(squirrel.Eq{"_deleted_at": nil})
	}
	if d.Key == "user" {
		q = q.Where(squirrel.Eq{"deletion_mark": false})
	}
	for _, condition := range readpolicy.ApplyConditions(request.Scope, d.Key, d.Dimensions) {
		q = q.Where(condition)
	}
	if len(request.IDs) > 0 {
		q = q.Where(squirrel.Expr("id = ANY(?::uuid[])", request.IDs))
	}
	if !id.IsNil(request.After) {
		q = q.Where(squirrel.Gt{"id": request.After})
	}
	if len(request.SearchColumns) > 0 {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(request.Search) + "%"
		conditions := squirrel.Or{}
		for _, column := range request.SearchColumns {
			conditions = append(conditions, squirrel.ILike{column: pattern})
		}
		q = q.Where(conditions).Where(squirrel.Eq{"deletion_mark": false})
	}
	if request.Limit > 0 {
		q = q.Limit(request.Limit)
	}
	sql, args, err := q.PlaceholderFormat(squirrel.Dollar).ToSql()
	if err != nil {
		return nil, err
	}
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	destination := reflect.New(reflect.SliceOf(reflect.PointerTo(modelType)))
	if err := pgxscan.ScanAll(destination.Interface(), ModelRows(rows, modelType, d.Table)); err != nil {
		return nil, err
	}
	values := destination.Elem()
	result := make([]readaccess.Record, 0, values.Len())
	for i := 0; i < values.Len(); i++ {
		entity := values.Index(i).Interface()
		identified, ok := entity.(interface{ GetID() id.ID })
		if !ok {
			return nil, fmt.Errorf("read model has no identity")
		}
		dbFields := make(map[string]any, len(columns))
		for _, field := range getOrCreateFlatMetadata(modelType).fields {
			dbFields[field.dbTag] = values.Index(i).Elem().FieldByIndex(field.indexPath).Interface()
		}
		fields := make(map[string]any, len(d.Fields))
		dimensions := make(map[string]string, len(d.Dimensions))
		for _, field := range d.Fields {
			fields[field.Name] = readFieldValue(dbFields[field.Column])
		}
		for dimension, column := range d.Dimensions {
			value := readFieldValue(dbFields[column])
			if value == nil {
				dimensions[dimension] = ""
			} else {
				dimensions[dimension] = fmt.Sprint(value)
			}
		}
		result = append(result, readaccess.Record{ID: identified.GetID(), Entity: entity, Fields: fields, Dimensions: dimensions})
	}
	return result, nil
}

func readFieldValue(value any) any {
	if value == nil {
		return nil
	}
	v := reflect.ValueOf(value)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	return v.Interface()
}

// RegisterMeta describes the accumulation register key for its report views.
func (a *authorizedReadAdapter) RegisterMeta(key string) (*metadata.RegisterMeta, bool) {
	def, ok := a.registry.Get(key)
	if !ok || def.Register == nil || def.Key != key {
		return nil, false
	}
	return def.Register, true
}
