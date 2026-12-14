package document_repo

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/Masterminds/squirrel"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// PartDocument is the constraint on a document model that has table parts.
type PartDocument interface{ GetID() id.ID }

// PartStore loads and stores the table parts a document Definition declares,
// with no code per part. A part is the model's []Line field whose json name
// is the part's Field. Line maps its columns with db tags and must declare
// line_id (id.ID) and line_no (int); its table is Definition.PartTable and
// references the header through document_id.
//
// SaveParts replaces a document's rows: lines keep the line_id they carry
// (a new one is assigned when it is nil) and are numbered by their position.
type PartStore[T PartDocument] struct {
	parts []storedPart
}

type storedPart struct {
	json    string // the part's collection name on the wire
	field   []int  // index of the []Line field in the model
	elem    reflect.Type
	table   string
	columns []string // line columns in field order
	lineID  []int
	lineNo  []int
}

// NewPartStore derives the stores of def's parts from model T (a pointer to
// the model struct). It panics on a part the model does not declare as
// described on PartStore: that is a declaration error found at start-up.
func NewPartStore[T PartDocument](def entity.Definition) *PartStore[T] {
	model := reflect.TypeFor[T]()
	if model.Kind() != reflect.Pointer || model.Elem().Kind() != reflect.Struct {
		panic(fmt.Sprintf("table parts of %s: model %v must be a pointer to a struct", def.Key, model))
	}
	store := &PartStore[T]{}
	for _, part := range def.Parts {
		p, err := derivePart(model.Elem(), def, part)
		if err != nil {
			panic(fmt.Sprintf("table part %s.%s: %v", def.Key, part.Key, err))
		}
		store.parts = append(store.parts, p)
	}
	return store
}

// PartField returns the model field of a declared part, for derivations that
// follow the same binding (the wire shape of declarative registrations).
func PartField(model reflect.Type, part entity.Part) (reflect.StructField, bool) {
	for _, f := range reflect.VisibleFields(model) {
		if f.Anonymous || !f.IsExported() {
			continue
		}
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name == part.Field {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

func derivePart(model reflect.Type, def entity.Definition, part entity.Part) (storedPart, error) {
	f, ok := PartField(model, part)
	if !ok {
		return storedPart{}, fmt.Errorf("the model has no field with json name %q", part.Field)
	}
	if f.Type.Kind() != reflect.Slice || f.Type.Elem().Kind() != reflect.Struct {
		return storedPart{}, fmt.Errorf("field %s must be a slice of a line struct", f.Name)
	}
	if column, _, _ := strings.Cut(f.Tag.Get("db"), ","); column != "-" {
		return storedPart{}, fmt.Errorf("field %s must be tagged db:\"-\": its rows live in their own table", f.Name)
	}
	p, err := deriveStoredPart(part.Field, def.MustPartTable(part.Key), f.Type.Elem())
	p.field = f.Index
	return p, err
}

func deriveStoredPart(name, table string, model reflect.Type) (storedPart, error) {
	p := storedPart{json: name, table: table, elem: model}
	for _, lf := range reflect.VisibleFields(p.elem) {
		if lf.Anonymous || !lf.IsExported() {
			continue
		}
		column, _, _ := strings.Cut(lf.Tag.Get("db"), ",")
		if column == "" || column == "-" {
			continue
		}
		switch column {
		case "document_id":
			return storedPart{}, fmt.Errorf("line %v must not map document_id: the store sets it", p.elem)
		case "line_id":
			if lf.Type != reflect.TypeFor[id.ID]() {
				return storedPart{}, fmt.Errorf("line_id of %v must be id.ID", p.elem)
			}
			p.lineID = lf.Index
		case "line_no":
			if lf.Type != reflect.TypeFor[int]() {
				return storedPart{}, fmt.Errorf("line_no of %v must be int", p.elem)
			}
			p.lineNo = lf.Index
		}
		if lf.Type == reflect.TypeFor[entity.TypedRef]() {
			p.columns = append(p.columns, column+"_type", column+"_id")
			continue
		}
		p.columns = append(p.columns, column)
	}
	if p.lineID == nil || p.lineNo == nil {
		return storedPart{}, fmt.Errorf("line %v must map line_id and line_no", p.elem)
	}
	return p, nil
}

// RegisterFilters lets list filters reach parts by collection name and line column.
func (s *PartStore[T]) RegisterFilters(repo *BaseDocumentRepo[T]) {
	for _, p := range s.parts {
		p.registerFilters(repo.RegisterTablePart)
	}
}

// LoadParts reads every table part of doc, ordered by line number.
func (s *PartStore[T]) LoadParts(ctx context.Context, doc T) error {
	target := reflect.ValueOf(doc).Elem()
	for _, p := range s.parts {
		lines, err := p.load(ctx, doc.GetID())
		if err != nil {
			return err
		}
		target.FieldByIndex(p.field).Set(lines.Elem())
	}
	return nil
}

// SaveParts replaces the stored rows of every table part with doc's lines.
func (s *PartStore[T]) SaveParts(ctx context.Context, doc T) error {
	source := reflect.ValueOf(doc).Elem()
	for _, p := range s.parts {
		if err := p.save(ctx, doc.GetID(), source.FieldByIndex(p.field)); err != nil {
			return err
		}
	}
	return nil
}

// AddedPartStore adds an add-on's own rows after the wrapped document parts.
type AddedPartStore[T PartDocument] struct {
	inner domain.DocumentParts[T]
	rows  storedPart
}

func NewAddedPartStore[T PartDocument](inner domain.DocumentParts[T], name, table string, line reflect.Type, repo *BaseDocumentRepo[T]) *AddedPartStore[T] {
	rows, err := deriveStoredPart(name, table, line)
	if err != nil {
		panic(fmt.Sprintf("table part %s: %v", name, err))
	}
	rows.registerFilters(repo.RegisterTablePart)
	return &AddedPartStore[T]{inner: inner, rows: rows}
}

func (s *AddedPartStore[T]) ReadLines(ctx context.Context, docID id.ID) (reflect.Value, error) {
	return s.rows.load(ctx, docID)
}

func (s *AddedPartStore[T]) LoadParts(ctx context.Context, doc T) error {
	if s.inner != nil {
		if err := s.inner.LoadParts(ctx, doc); err != nil {
			return err
		}
	}
	return s.loadPart(ctx, doc)
}

func (s *AddedPartStore[T]) RestoreMissingParts(ctx context.Context, doc T) error {
	if restorer, ok := s.inner.(domain.DocumentPartsRestorer[T]); ok {
		if err := restorer.RestoreMissingParts(ctx, doc); err != nil {
			return err
		}
	}
	if entity.AddedPartLines(any(doc).(entity.Extensible), s.rows.elem, false).IsValid() {
		return nil
	}
	return s.loadPart(ctx, doc)
}

func (s *AddedPartStore[T]) loadPart(ctx context.Context, doc T) error {
	lines, err := s.ReadLines(ctx, doc.GetID())
	if err != nil {
		return err
	}
	any(doc).(entity.Extensible).ExtensionValues().Put(lines.Interface())
	return nil
}

func (s *AddedPartStore[T]) SaveParts(ctx context.Context, doc T) error {
	if s.inner != nil {
		if err := s.inner.SaveParts(ctx, doc); err != nil {
			return err
		}
	}
	if lines := entity.AddedPartLines(any(doc).(entity.Extensible), s.rows.elem, false); lines.IsValid() {
		return s.rows.save(ctx, doc.GetID(), lines)
	}
	return nil
}

func (p storedPart) registerFilters(register func(string, string, string, map[string]filter.FieldSpec)) {
	register(p.json, p.table, "document_id", postgres.ExtractFilterFieldsOf(p.elem))
}

func (p storedPart) load(ctx context.Context, docID id.ID) (reflect.Value, error) {
	querier := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	query, args, err := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).
		Select(p.columns...).From(p.table).Where(squirrel.Eq{"document_id": docID}).OrderBy("line_no").ToSql()
	if err != nil {
		return reflect.Value{}, fmt.Errorf("build %s query: %w", p.table, err)
	}
	slice := reflect.SliceOf(p.elem)
	lines := reflect.New(slice)
	lines.Elem().Set(reflect.MakeSlice(slice, 0, 0))
	if err := postgres.ReadModel(ctx, querier, p.table, lines.Interface(), query, args...); err != nil {
		return reflect.Value{}, fmt.Errorf("load %s: %w", p.table, err)
	}
	return lines, nil
}

func (p storedPart) save(ctx context.Context, docID id.ID, lines reflect.Value) error {
	querier := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := querier.Exec(ctx, "DELETE FROM "+p.table+" WHERE document_id = $1", docID); err != nil {
		return fmt.Errorf("clear %s: %w", p.table, err)
	}
	columns := append([]string{"document_id"}, p.columns...)
	perChunk := postgres.MaxBindParameters / len(columns)
	for start := 0; start < lines.Len(); start += perChunk {
		insert := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).Insert(p.table).Columns(columns...)
		for i := start; i < min(start+perChunk, lines.Len()); i++ {
			line := lines.Index(i)
			if lineID := line.FieldByIndex(p.lineID); id.IsNil(lineID.Interface().(id.ID)) {
				lineID.Set(reflect.ValueOf(id.New()))
			}
			line.FieldByIndex(p.lineNo).SetInt(int64(i + 1))
			values := postgres.StructToMap(line.Interface())
			row := make([]any, 0, len(columns))
			row = append(row, docID)
			for _, column := range p.columns {
				row = append(row, values[column])
			}
			insert = insert.Values(row...)
		}
		query, args, err := insert.ToSql()
		if err != nil {
			return fmt.Errorf("build %s insert: %w", p.table, err)
		}
		if _, err := querier.Exec(ctx, query, args...); err != nil {
			return p.writeError(err)
		}
	}
	return nil
}

func (p storedPart) writeError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" {
		return apperror.NewValidation("Значение не подходит").WithCause(err)
	}
	if postgres.IsForeignKeyViolation(err) {
		invalid := apperror.NewBusinessRule("INVALID_REFERENCE", "Связанный элемент удален. Выберите другой.").WithCause(err)
		if pgErr != nil {
			if name := p.foreignKeyJSONField(pgErr); name != "" {
				return invalid.WithDetail("field", p.json+"."+name)
			}
		}
		return invalid
	}
	return fmt.Errorf("store %s: %w", p.table, err)
}

func (p storedPart) foreignKeyJSONField(err *pgconn.PgError) string {
	_, detail, _ := strings.Cut(err.Detail, "(")
	if column, _, ok := strings.Cut(detail, ")="); ok && column != "" {
		return p.jsonFieldForColumn(column)
	}
	if name := p.jsonFieldForColumn(err.ConstraintName); name != "" {
		return name
	}
	// PostgreSQL's standard constraint name contains the column between the
	// table name and the _fkey suffix. Confirm it against this part's model.
	if suffix, ok := strings.CutPrefix(err.ConstraintName, p.table+"_"); ok {
		if column, ok := strings.CutSuffix(suffix, "_fkey"); ok {
			return p.jsonFieldForColumn(column)
		}
	}
	return ""
}

func (p storedPart) jsonFieldForColumn(column string) string {
	if !slices.Contains(p.columns, column) {
		return ""
	}
	for _, field := range reflect.VisibleFields(p.elem) {
		dbName, _, _ := strings.Cut(field.Tag.Get("db"), ",")
		if field.IsExported() && !field.Anonymous && dbName == column {
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name != "-" {
				return name
			}
		}
	}
	return ""
}
