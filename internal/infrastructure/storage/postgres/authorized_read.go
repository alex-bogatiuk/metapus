package postgres

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/Masterminds/squirrel"
	"github.com/georgysavva/scany/v2/pgxscan"
	"github.com/jackc/pgx/v5"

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
	d := readaccess.Definition{Schema: a.registry.ReadSchema(def.Key), Key: def.Key, Permission: def.ReadPermission, Table: def.TableName, Dimensions: def.RLSDimensions, MovementSources: def.MovementSources, AddOnMovementSources: def.AddOnMovementSources, Register: def.Register != nil}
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

// Keep policy inputs on the model for CEL and in Dimensions for RLS.
// Only display fields may be copied into Record.Fields.
func presentationFields(ctx context.Context, d readaccess.Definition, kind metadata.EntityType) []readaccess.Field {
	fields := make([]readaccess.Field, 0, 4)
	for _, f := range d.Fields {
		var display bool
		switch {
		case d.Key == "user":
			display = f.Column == "first_name" || f.Column == "last_name" || f.Column == "email"
		case d.Key == "currency":
			display = f.Column == "name" || f.Column == "code" || f.Column == "symbol" || f.Column == "decimal_places"
		case kind == metadata.TypeDocument:
			display = f.Column == "number" || f.Column == "date"
		default:
			display = f.Column == "name" || f.Column == "code"
		}
		if (f.Column == "id" || display) && readaccess.FieldAllowed(ctx, d, f) {
			fields = append(fields, f)
		}
	}
	return fields
}

type authorizedQuery struct {
	sql   string
	args  []any
	def   readaccess.Definition
	model reflect.Type
}

func (a *authorizedReadAdapter) prepare(ctx context.Context, d readaccess.Definition, request readaccess.Query) (*authorizedQuery, error) {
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
	flat := getOrCreateFlatMetadata(modelType)
	projection := columns
	if request.PresentationOnly || request.ResponseColumns != nil {
		if request.PresentationOnly {
			d.Fields = presentationFields(ctx, d, def.Type)
		} else {
			fields := make([]readaccess.Field, 0, len(request.ResponseColumns))
			for _, f := range d.Fields {
				if slices.Contains(request.ResponseColumns, f.Column) && readaccess.FieldAllowed(ctx, d, f) {
					fields = append(fields, f)
				}
			}
			d.Fields = fields
		}
		needed := map[string]bool{"id": true}
		for _, field := range d.Fields {
			needed[field.Column] = true
		}
		active := request.Scope.EffectiveDimensions(d.Key)
		dimensions := make(map[string]string)
		for dim, col := range d.Dimensions {
			if _, ok := active[dim]; ok && !request.Scope.IsAdmin {
				dimensions[dim] = col
				needed[col] = true
			}
		}
		d.Dimensions = dimensions
		projection = make([]string, 0, len(needed)+len(request.PolicyColumns))
		for _, col := range columns {
			logical := col
			for _, suffix := range []string{"_type", "_id"} {
				if base, ok := strings.CutSuffix(col, suffix); ok && flat.refs[base] {
					logical = base
				}
			}
			if request.PolicyColumns[logical] || needed[col] || needed[logical] {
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
	return &authorizedQuery{sql, args, d, modelType}, nil
}

func (a *authorizedReadAdapter) Read(ctx context.Context, d readaccess.Definition, request readaccess.Query) ([]readaccess.Record, error) {
	q, err := a.prepare(ctx, d, request)
	if err != nil {
		return nil, err
	}
	args := q.args
	// A search needs a plan for its own pattern, see customPlans.
	if len(request.SearchColumns) > 0 {
		args = append([]any{pgx.QueryExecModeCacheDescribe}, args...)
	}
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, q.sql, args...)
	if err != nil {
		return nil, err
	}
	return q.scan(rows)
}

// customPlans plans the statements after it for their actual arguments until the
// transaction ends, for a batch its own one. A generic plan of a cached search
// statement cannot tell a rare pattern, so it walks the primary key past every
// row instead of using the trigram indexes. pgx has no execution mode per batch.
const customPlans = "SELECT set_config('plan_cache_mode', 'force_custom_plan', true)"

func (a *authorizedReadAdapter) ReadPresentationBatch(ctx context.Context, group []readaccess.PresentationQuery) ([][]readaccess.Record, error) {
	results := make([][]readaccess.Record, len(group))
	batch := new(pgx.Batch)
	if slices.ContainsFunc(group, func(r readaccess.PresentationQuery) bool { return len(r.Query.SearchColumns) > 0 }) {
		batch.Queue(customPlans)
	}
	for i, r := range group {
		q, err := a.prepare(ctx, r.Definition, r.Query)
		if err != nil {
			return nil, err
		}
		batch.Queue(q.sql, q.args...).Query(func(rows pgx.Rows) error {
			records, err := q.scan(rows)
			results[i] = records
			return err
		})
	}
	// Close runs queued scans in order, drains errors and releases the connection.
	if err := MustGetTxManager(ctx).GetQuerier(ctx).SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("read authorized presentations: %w", err)
	}
	return results, nil
}

func (q *authorizedQuery) scan(rows pgx.Rows) ([]readaccess.Record, error) {
	d, modelType := q.def, q.model
	flat := getOrCreateFlatMetadata(modelType)
	defer rows.Close()
	destination := reflect.New(reflect.SliceOf(reflect.PointerTo(modelType)))
	if err := pgxscan.ScanAll(destination.Interface(), ModelRows(rows, modelType, d.Table)); err != nil {
		return nil, err
	}
	values := destination.Elem()
	accessors := make(map[string][]int, len(flat.fields))
	for _, field := range flat.fields {
		accessors[field.dbTag] = field.indexPath
	}
	result := make([]readaccess.Record, 0, values.Len())
	for i := 0; i < values.Len(); i++ {
		entity := values.Index(i).Interface()
		identified, ok := entity.(interface{ GetID() id.ID })
		if !ok {
			return nil, fmt.Errorf("read model has no identity")
		}
		model := values.Index(i).Elem()
		valueOf := func(column string) any {
			if path, ok := accessors[column]; ok {
				return readFieldValue(model.FieldByIndex(path).Interface())
			}
			return nil
		}
		fields := make(map[string]any, len(d.Fields))
		dimensions := make(map[string]string, len(d.Dimensions))
		for _, field := range d.Fields {
			fields[field.Name] = valueOf(field.Column)
		}
		for dimension, column := range d.Dimensions {
			value := valueOf(column)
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
