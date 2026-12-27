package postgres

import (
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/georgysavva/scany/v2/pgxscan"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// RegisterRow is a stored record of a register by the names of its metadata
// fields. A reference comes with its display, as in the lists of catalogs and
// documents: "item" beside "itemId", "recorderDisplay" beside "recorder". "id"
// is the record's key, opaque to the client.
type RegisterRow = map[string]any

// RegisterRecords reads the stored records of any register of the metadata
// page by page. Rights, RLS, read rules and field policies are those of the
// register's reports.
type RegisterRecords struct{ registry *metadata.Registry }

// NewRegisterRecords reads the registers of registry.
func NewRegisterRecords(registry *metadata.Registry) *RegisterRecords {
	return &RegisterRecords{registry: registry}
}

const (
	registerAlias   = "r"
	recorderField   = "recorder"
	registerKeySize = 4096
)

// registerQuery is the authorized selection of one register's records.
type registerQuery struct {
	registry   *metadata.Registry
	def        metadata.EntityDef
	fields     []metadata.FieldDef // the ones the reader may see
	key        []string
	model      reflect.Type
	paths      map[string][]int // column of the model → its field
	conditions []squirrel.Sqlizer
}

// prepare authorizes the selection. Paging gives the key of a record away, so
// a reader whose profile hides a part of the key gets no page at all.
func (r *RegisterRecords) prepare(ctx context.Context, key string, items []filter.Item) (*registerQuery, error) {
	registry := r.registry.VisibleFields(options.HiddenFields(ctx))
	def, ok := registry.ByKey(key)
	if !ok || def.Type != metadata.TypeRegister || def.ReadModel == nil {
		return nil, apperror.NewNotFound("register", key)
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("authorized reader is unavailable")
	}
	definition, err := reads.Require(ctx, key)
	if err != nil {
		return nil, err
	}
	q := &registerQuery{registry: registry, def: def, key: def.KeyColumns, model: reflect.TypeOf(def.ReadModel), paths: map[string][]int{}}
	for q.model.Kind() == reflect.Pointer {
		q.model = q.model.Elem()
	}
	if len(q.key) == 0 {
		q.key = []string{"id"}
	}
	flat := getOrCreateFlatMetadata(q.model)
	for _, f := range flat.fields {
		q.paths[f.dbTag] = f.indexPath
	}
	specs := ExtractFilterFieldsOf(q.model)
	allowed := map[string]filter.FieldSpec{}
	columns := map[string]string{} // name of a filter → column
	// ReadWith also covers the source fields repeated in a history. A hidden
	// value must be absent both from the page and from its filter vocabulary.
	owner, hasOwner := r.registry.ByKey(def.ReadWith)
	for _, f := range def.Fields {
		hiddenSource := false
		if hasOwner {
			if source, ok := metadata.NamedField(owner.Fields, f.DBColumn); ok {
				hiddenSource = source.WriteOnly || options.Hidden(ctx, owner.Key, "", source.Name) ||
					reads.RequireFields(ctx, owner.Key, source.PolicyKey) != nil
			}
		}
		if hiddenSource || !readaccess.FieldAllowed(ctx, definition, readaccess.Field{Name: f.Name, Column: f.DBColumn, WriteOnly: f.WriteOnly}) {
			if slices.ContainsFunc(q.key, func(c string) bool {
				return c == f.DBColumn || strings.TrimSuffix(strings.TrimSuffix(c, "_type"), "_id") == f.DBColumn
			}) {
				return nil, apperror.NewForbidden(fmt.Sprintf("Профиль безопасности скрывает поле «%s», поэтому список записей показать нельзя", f.Label))
			}
			continue
		}
		if f.Type == metadata.TypeID {
			continue
		}
		q.fields = append(q.fields, f)
		columns[entity.SnakeCase(f.Name)] = f.DBColumn
		if f.Type == metadata.TypeTypedRef {
			columns[entity.SnakeCase(f.Name)+"_type"] = f.DBColumn + "_type"
			names := slices.Clone(f.AllowedRefTypes)
			allowed[f.DBColumn] = filter.FieldSpec{Kind: filter.TypedRefValue, AllowedTypes: names}
			allowed[f.DBColumn+"_type"] = filter.FieldSpec{Kind: filter.RefTypeValue, AllowedTypes: names}
		} else if spec, ok := specs[f.DBColumn]; ok {
			allowed[f.DBColumn] = spec
		}
	}
	// An amount without its currency cannot be read, only misread.
	shown := slices.Clone(q.fields)
	q.fields = slices.DeleteFunc(q.fields, func(f metadata.FieldDef) bool {
		return f.UnitField != "" && !slices.ContainsFunc(shown, func(unit metadata.FieldDef) bool { return unit.Name == f.UnitField })
	})
	visible, err := readpolicy.SQLConstraints(ctx, reads, key, registerAlias)
	if err != nil {
		return nil, err
	}
	q.conditions = append(q.conditions, visible)
	if def.ReadWith != "" {
		owned, err := q.ownerConstraint(ctx, reads)
		if err != nil {
			return nil, err
		}
		q.conditions = append(q.conditions, owned)
	}
	builder := ListFilterBuilder(ctx)
	own := make([]filter.Item, 0, len(items))
	for _, item := range items {
		if ByReference(item) {
			condition, err := referenceCondition(ctx, builder, reads, registry, def, registerAlias, item)
			if err != nil {
				return nil, err
			}
			q.conditions = append(q.conditions, condition)
			continue
		}
		if column, ok := columns[item.Field]; ok {
			item.Field = column
		}
		own = append(own, item)
	}
	selected, err := builder.BuildConditions(own, allowed)
	if err != nil {
		return nil, err
	}
	q.conditions = append(q.conditions, selected...)
	return q, nil
}

// ownerConstraint leaves the records of the objects the reader may see, for a
// register read with another object.
func (q *registerQuery) ownerConstraint(ctx context.Context, reads *readaccess.Service) (squirrel.Sqlizer, error) {
	owner, ok := q.registry.ByKey(q.def.ReadWith)
	if !ok || q.def.ReadWithColumn == "" {
		return nil, apperror.NewInternal(fmt.Errorf("register %s has no reference to %s", q.def.Key, q.def.ReadWith))
	}
	visible, err := readpolicy.SQLConstraints(ctx, reads, owner.Key, "o")
	if err != nil {
		return nil, err
	}
	objects := squirrel.Select("1").From(owner.TableName + " o").
		Where("o.id = " + registerAlias + "." + q.def.ReadWithColumn).Where(visible)
	return squirrel.Expr("EXISTS (?)", objects), nil
}

// columns are those of the visible fields and of the key, in the model's
// order, which keeps the two columns of a composite reference together.
func (q *registerQuery) columns() []string {
	want := map[string]bool{}
	for _, c := range q.key {
		want[c] = true
	}
	for _, f := range q.fields {
		if f.Type == metadata.TypeTypedRef {
			want[f.DBColumn+"_type"], want[f.DBColumn+"_id"] = true, true
		} else {
			want[f.DBColumn] = true
		}
	}
	var columns []string
	for _, c := range extractColumnsFromType(q.model) {
		if want[c] {
			columns = append(columns, registerAlias+"."+c)
		}
	}
	return columns
}

func (q *registerQuery) from(columns ...string) squirrel.SelectBuilder {
	query := squirrel.Select(columns...).From(q.def.TableName + " " + registerAlias).PlaceholderFormat(squirrel.Dollar)
	for _, condition := range q.conditions {
		query = query.Where(condition)
	}
	return query
}

// descending is the order a page asks for: the latest records first unless
// orderBy says otherwise. Records without a period go by their dimensions.
func (q *registerQuery) descending(orderBy string) (bool, error) {
	switch {
	case orderBy == "":
		return q.key[0] == "period" || q.key[0] == "id", nil
	case q.key[0] == "period" && strings.TrimLeft(orderBy, "+-") == "period":
		return strings.HasPrefix(orderBy, "-"), nil
	default:
		return false, apperror.NewValidation("Записи регистра упорядочиваются только по периоду").WithDetail("orderBy", orderBy)
	}
}

// Page reads a page of the records f selects, by period, then by the rest of
// the key: every page starts from an index, however far it is.
func (r *RegisterRecords) Page(ctx context.Context, key string, f domain.ListFilter) (domain.CursorListResult[RegisterRow], error) {
	var result domain.CursorListResult[RegisterRow]
	q, err := r.prepare(ctx, key, f.AdvancedFilters)
	if err != nil {
		return result, err
	}
	descending, err := q.descending(f.OrderBy)
	if err != nil {
		return result, err
	}
	query := q.from(q.columns()...)
	backward := f.CursorReq != nil && f.CursorReq.Direction == cursor.DirBefore
	if f.CursorReq != nil {
		if f.CursorReq.Direction == cursor.DirAround {
			return result, apperror.NewValidation("a register page has no target row")
		}
		boundary, err := q.decodeKey(f.CursorReq.Token)
		if err != nil {
			return result, err
		}
		sign := ">"
		if descending != backward {
			sign = "<"
		}
		query = query.Where(squirrel.Expr("("+strings.Join(q.qualifiedKey(""), ", ")+") "+sign+" ("+squirrel.Placeholders(len(boundary))+")", boundary...))
	}
	direction := " ASC"
	if descending != backward {
		direction = " DESC"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	sql, args, err := query.OrderBy(q.qualifiedKey(direction)...).Limit(uint64(limit + 1)).ToSql()
	if err != nil {
		return result, fmt.Errorf("build register page: %w", err)
	}
	records, err := q.read(ctx, sql, args)
	if err != nil {
		return result, fmt.Errorf("read register %s: %w", key, err)
	}
	extra := len(records) > limit
	records = records[:min(limit, len(records))]
	result.HasMore, result.HasPrev = extra, f.CursorReq != nil
	if backward {
		result.HasMore, result.HasPrev = true, extra
		slices.Reverse(records)
	}
	result.Items, err = q.rows(ctx, records)
	if err != nil {
		return result, err
	}
	if n := len(result.Items); n > 0 {
		result.PrevCursor, _ = result.Items[0]["id"].(string)
		result.NextCursor, _ = result.Items[n-1]["id"].(string)
	}
	return result, nil
}

// Count is the number of the records the filters select.
func (r *RegisterRecords) Count(ctx context.Context, key string, items []filter.Item) (int64, error) {
	q, err := r.prepare(ctx, key, items)
	if err != nil {
		return 0, err
	}
	sql, args, err := q.from("COUNT(*)").ToSql()
	if err != nil {
		return 0, fmt.Errorf("build register count: %w", err)
	}
	var total int64
	if err := MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, sql, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("count register %s: %w", key, err)
	}
	return total, nil
}

func (q *registerQuery) qualifiedKey(suffix string) []string {
	key := make([]string, len(q.key))
	for i, c := range q.key {
		key[i] = registerAlias + "." + c + suffix
	}
	return key
}

func (q *registerQuery) read(ctx context.Context, sql string, args []any) ([]reflect.Value, error) {
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	slice := reflect.New(reflect.SliceOf(q.model))
	if err := pgxscan.ScanAll(slice.Interface(), ModelRows(rows, q.model, q.def.TableName)); err != nil {
		return nil, err
	}
	records := make([]reflect.Value, slice.Elem().Len())
	for i := range records {
		records[i] = slice.Elem().Index(i)
	}
	return records, nil
}

// value is what record holds in a logical column; the recorder's pair of
// columns is one reference.
func (q *registerQuery) value(record reflect.Value, column string) any {
	if path, ok := q.paths[column]; ok {
		return readFieldValue(record.FieldByIndex(path).Interface())
	}
	if column == recorderField {
		name, _ := q.value(record, "recorder_type").(string)
		target, _ := q.value(record, "recorder_id").(id.ID)
		return entity.NewTypedRef(name, target)
	}
	return nil
}

// keyColumn is the model's value in a physical column of the key.
func (q *registerQuery) keyColumn(record reflect.Value, column string) any {
	if _, plain := q.paths[column]; plain {
		return q.value(record, column)
	}
	if base, ok := strings.CutSuffix(column, "_type"); ok {
		ref, _ := q.value(record, base).(entity.TypedRef)
		return ref.Type
	}
	ref, _ := q.value(record, strings.TrimSuffix(column, "_id")).(entity.TypedRef)
	return ref.ID
}

func (q *registerQuery) encodeKey(record reflect.Value) (string, error) {
	parts := make([]string, len(q.key))
	for i, c := range q.key {
		switch v := q.keyColumn(record, c).(type) {
		case time.Time:
			parts[i] = v.UTC().Format(time.RFC3339Nano)
		case types.Date:
			// The empty date is stored as a day, which must compare as one.
			parts[i] = v.Start(time.UTC).Format(time.DateOnly)
		default:
			parts[i] = fmt.Sprint(v)
		}
	}
	data, err := json.Marshal(parts)
	if err != nil {
		return "", fmt.Errorf("encode record key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func (q *registerQuery) decodeKey(token string) ([]any, error) {
	invalid := apperror.NewValidation("invalid cursor")
	var parts []string
	if len(token) > registerKeySize {
		return nil, invalid
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(data, &parts) != nil || len(parts) != len(q.key) {
		return nil, invalid
	}
	values := make([]any, len(parts))
	zero := reflect.New(q.model).Elem()
	for i, c := range q.key {
		switch q.keyColumn(zero, c).(type) {
		case time.Time:
			values[i], err = time.Parse(time.RFC3339Nano, parts[i])
		case types.Date:
			values[i], err = time.Parse(time.DateOnly, parts[i])
		case id.ID:
			values[i], err = id.Parse(parts[i])
		default:
			values[i] = parts[i]
		}
		if err != nil {
			return nil, invalid
		}
	}
	return values, nil
}

// rows names the visible values of records and the objects they refer to.
func (q *registerQuery) rows(ctx context.Context, records []reflect.Value) ([]RegisterRow, error) {
	displays, err := q.displays(ctx, records)
	if err != nil {
		return nil, err
	}
	// The period of a register kept by day is stored as the start of the
	// tenant's day and shown as that day.
	daily := slices.ContainsFunc(q.fields, func(f metadata.FieldDef) bool { return f.Name == "period" && f.Type == metadata.TypeDate })
	loc := time.UTC
	if daily {
		if loc, err = TenantLocation(ctx); err != nil {
			return nil, err
		}
	}
	result := make([]RegisterRow, 0, len(records))
	for _, record := range records {
		row := make(RegisterRow, 2*len(q.fields)+1)
		for _, f := range q.fields {
			value := q.value(record, f.DBColumn)
			switch v := value.(type) {
			case id.ID:
				if id.IsNil(v) {
					continue
				}
				if display, ok := displays[entity.TypedRef{Type: f.ReferenceType, ID: v}]; ok {
					row[strings.TrimSuffix(f.Name, "Id")] = display
				}
			case entity.TypedRef:
				if v.IsZero() {
					continue
				}
				if display, ok := displays[v]; ok {
					row[f.Name+"Display"] = display
				}
			case types.Date:
				if v.IsZero() {
					continue
				}
			case time.Time:
				if daily && f.Name == "period" {
					value = types.DateOf(v, loc)
				}
			}
			row[f.Name] = value
		}
		if row["id"], err = q.encodeKey(record); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, nil
}

// displays names the referenced objects the reader may see: catalog items and
// users with their codes and units, documents by their number and date.
func (q *registerQuery) displays(ctx context.Context, records []reflect.Value) (map[entity.TypedRef]RefDisplay, error) {
	catalogs := NewReferenceResolver()
	documents := map[domain.RefResolveRequest]string{} // request → the type the field names
	users := map[id.ID]bool{}
	for _, f := range q.fields {
		if f.Type != metadata.TypeReference && f.Type != metadata.TypeTypedRef {
			continue
		}
		target, known := referenceMetadata(q.registry, f.ReferenceType)
		for _, record := range records {
			switch v := q.value(record, f.DBColumn).(type) {
			case entity.TypedRef:
				if !v.IsZero() {
					documents[domain.RefResolveRequest{RefType: v.Type, RefID: v.ID}] = v.Type
				}
			case id.ID:
				switch {
				case id.IsNil(v):
				case f.ReferenceType == "user":
					users[v] = true
				case known && target.Type == metadata.TypeDocument:
					documents[domain.RefResolveRequest{RefType: target.Name, RefID: v}] = f.ReferenceType
				case known:
					catalogs.Add(f.ReferenceType, v)
				}
			}
		}
	}
	result := map[entity.TypedRef]RefDisplay{}
	named, err := catalogs.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	for refType, items := range named {
		for _, display := range items {
			target, err := id.Parse(display.ID)
			if err != nil {
				return nil, fmt.Errorf("reference display: %w", err)
			}
			result[entity.TypedRef{Type: refType, ID: target}] = display
		}
	}
	requests := make([]domain.RefResolveRequest, 0, len(documents))
	for request := range documents {
		requests = append(requests, request)
	}
	resolved, err := NewPresentationResolver(q.registry).ResolveRefs(ctx, requests)
	if err != nil {
		return nil, err
	}
	for _, r := range resolved {
		def, _ := q.registry.Get(r.RefType)
		request := domain.RefResolveRequest{RefType: r.RefType, RefID: r.RefID}
		result[entity.TypedRef{Type: documents[request], ID: r.RefID}] = RefDisplay{ID: r.RefID.String(), Name: r.Presentation, TypeLabel: def.Presentation.Singular}
	}
	ids := make([]id.ID, 0, len(users))
	for user := range users {
		ids = append(ids, user)
	}
	cards, err := UserCards(ctx, ids)
	if err != nil {
		return nil, err
	}
	for user, card := range cards {
		result[entity.TypedRef{Type: "user", ID: user}] = RefDisplay{ID: user.String(), Name: card.DisplayName}
	}
	return result, nil
}
