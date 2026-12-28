package v1

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

var _addedPartKey = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// AddedPart declares an add-on's own table part of document T, with rows L.
type AddedPart[T entity.DefinitionProvider, L any, PT extensibleModel[T]] struct {
	spec    *extensionSpec
	onWrite []func(context.Context, PT, []L) error
}

func AddPart[T entity.DefinitionProvider, L any, PT extensibleModel[T]](owner, key, label string) *AddedPart[T, L, PT] {
	var zero T
	def := zero.EntityDefinition()
	s, err := deriveAddedPart(def, reflect.TypeFor[T](), reflect.TypeFor[L](), owner, key, label)
	if err != nil {
		panic(fmt.Sprintf("add-on part %s.%s of %s: %v", owner, key, def.Key, err))
	}
	return &AddedPart[T, L, PT]{spec: s}
}

func deriveAddedPart(def entity.Definition, model, line reflect.Type, owner, key, label string) (*extensionSpec, error) {
	if def.Kind != entity.DocumentKind {
		return nil, fmt.Errorf("target must be a document")
	}
	if !extensionOwner.MatchString(owner) {
		return nil, fmt.Errorf("add-on name %q must be a lowercase identifier", owner)
	}
	if !_addedPartKey.MatchString(key) {
		return nil, fmt.Errorf("part key %q must be in snake case with single underscores", key)
	}
	name := ""
	for word := range strings.SplitSeq(key, "_") {
		if name == "" {
			name = word
		} else {
			name += strings.ToUpper(word[:1]) + word[1:]
		}
	}
	s := &extensionSpec{owner: owner, group: label, target: def, targetModel: model, model: line, added: &entity.Part{Key: key, Field: name}}
	if len(s.table()) > entity.MaxIdentifierBytes {
		return nil, fmt.Errorf("table %q exceeds PostgreSQL's %d-byte identifier limit", s.table(), entity.MaxIdentifierBytes)
	}
	if err := checkAddedLine(line); err != nil {
		return nil, err
	}
	// Wire and metadata use the same DTO derivation as a base part.
	p, err := deriveAutoLine("AddedPart", name, line)
	if err != nil {
		return nil, err
	}
	p.added = true
	s.line = p
	return s, nil
}

func declaredTypedRef(f reflect.StructField) bool {
	return f.Type == reflect.TypeFor[entity.TypedRef]() && !f.Anonymous && autoMetaValue(f, "refs") != "" && autoRefKey(f) == ""
}

func checkAddedLine(line reflect.Type) error {
	if line.Kind() != reflect.Struct {
		return fmt.Errorf("line %v must be a struct", line)
	}
	columns := make(map[string]bool, line.NumField())
	seenTypes := make(map[reflect.Type]bool)
	for field := range postgres.StructFieldsWithEmbedded(line) {
		if !declaredTypedRef(field) && containsCompoundReference(field.Type, seenTypes) {
			return fmt.Errorf("line field %s: compound references are not allowed", field.Name)
		}
		if field.Anonymous {
			if field.Type.Kind() != reflect.Struct {
				return fmt.Errorf("line field %s: embedded fields must be value structs", field.Name)
			}
			continue
		}
		dbTag := field.Tag.Get("db")
		if !field.IsExported() {
			if dbTag != "" && dbTag != "-" {
				return fmt.Errorf("line field %s: column %q must be on an exported field", field.Name, dbTag)
			}
			continue
		}
		column, _, _ := strings.Cut(dbTag, ",")
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		ref := autoRefKey(field)
		isID := field.Type == reflect.TypeFor[id.ID]() || field.Type == reflect.TypeFor[*id.ID]()
		switch {
		case column == "document_id":
			return fmt.Errorf("line must not map document_id: the store sets it")
		case column == "" || name == "" || !_addedPartKey.MatchString(column) || entity.SnakeCase(name) != column:
			return fmt.Errorf("line field %s: column %q must be the json name %q in snake case", field.Name, column, name)
		case column == "line_id":
			if field.Type != reflect.TypeFor[id.ID]() || name != "lineId" || ref != "" {
				return fmt.Errorf("line_id must be id.ID with json name lineId and no ref")
			}
		case column == "line_no":
			if field.Type != reflect.TypeFor[int]() || name != "lineNo" || ref != "" {
				return fmt.Errorf("line_no must be int with json name lineNo and no ref")
			}
		case ref != "" && !isID:
			return fmt.Errorf("line field %s: a reference must use id.ID or *id.ID", field.Name)
		case isID:
			if ref == "" {
				return fmt.Errorf("line field %s: an ID field must declare meta:\"ref:<catalog>\"", field.Name)
			}
			if !strings.HasSuffix(name, "Id") || name == "Id" {
				return fmt.Errorf("line field %s: a reference json name must end in Id and have a prefix", field.Name)
			}
		}
		if columns[column] {
			return fmt.Errorf("line %v: duplicate column %q", line, column)
		}
		columns[column] = true
	}
	return nil
}

// containsCompoundReference walks the declared types, including recursive
// structs. The same type only needs to be inspected once per line model.
func containsCompoundReference(t reflect.Type, seen map[reflect.Type]bool) bool {
	if t.Kind() == reflect.Struct && reflect.TypeFor[entity.TypedRef]().ConvertibleTo(t) {
		return true
	}
	if seen[t] {
		return false
	}
	seen[t] = true

	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return containsCompoundReference(t.Elem(), seen)
	case reflect.Map:
		return containsCompoundReference(t.Key(), seen) || containsCompoundReference(t.Elem(), seen)
	case reflect.Struct:
		for field := range t.Fields() {
			if containsCompoundReference(field.Type, seen) {
				return true
			}
		}
	}
	return false
}

// Of returns the document's lines, attaching an empty slice on first access.
func (x *AddedPart[T, L, PT]) Of(doc PT) *[]L {
	return entity.AddedPartLines(doc, x.spec.model, true).Addr().Interface().(*[]L)
}

// Read returns a copy of the lines without adding a slot. A missing slot
// returns nil.
func (x *AddedPart[T, L, PT]) Read(doc PT) []L {
	lines := entity.AddedPartLines(doc, x.spec.model, false)
	if lines.IsValid() {
		return security.ProjectForRead(lines.Interface().([]L), nil)
	}
	return nil
}

// OnWrite runs after validation and before the document's parts are stored.
func (x *AddedPart[T, L, PT]) OnWrite(fn func(context.Context, PT, []L) error) *AddedPart[T, L, PT] {
	x.onWrite = append(x.onWrite, fn)
	return x
}

// NoCopy leaves the part out of a copy of the document, as meta:"copy:false"
// does for a part of the document's own.
func (x *AddedPart[T, L, PT]) NoCopy() *AddedPart[T, L, PT] {
	x.spec.noCopy = true
	return x
}

func (x *AddedPart[T, L, PT]) extension() *extensionSpec { return x.spec }

func (x *AddedPart[T, L, PT]) HTTPContracts() spec.Bundle {
	return groupedExtensionContracts([]ExtensionRegistration{x}, nil)
}

func (s *extensionSpec) addedMetadata() metadata.TablePartDef {
	part := metadata.InspectTablePart(s.added.Field, s.table(), s.group, s.model)
	part.AddedModel = s.model
	part.NoCopy = s.noCopy
	return part
}

func (s *extensionSpec) checkAddedOverlap(other *extensionSpec) {
	name := s.added.Field
	if other.added != nil {
		if name == other.added.Field {
			panic(fmt.Sprintf("document %s: json name %q is already an add-on part", s.target.Key, name))
		}
		prefixes := make(entity.TablePartFilterPrefixes, 2)
		_ = prefixes.Register(other.added.Field)
		if err := prefixes.Register(name); err != nil {
			panic(fmt.Sprintf("document %s: %v", s.target.Key, err))
		}
	} else if other.part == nil {
		for _, f := range other.fields {
			if name == f.json || f.hasDisplay() && name == f.displayJSON() {
				panic(fmt.Sprintf("document %s: json name %q is already a header extension field", s.target.Key, name))
			}
		}
	}
}

func (s *extensionSpec) checkAddedTarget(a *autoRegistry, base *autoShape) error {
	name := s.added.Field
	for _, shape := range []reflect.Type{base.create, base.update, base.read} {
		for field := range shape.Fields() {
			jsonName, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if jsonName == name {
				return fmt.Errorf("json name %q is already a field or part of the document", name)
			}
		}
	}
	collections := slices.Clone(s.target.DerivedParts)
	for _, part := range s.target.Parts {
		collections = append(collections, part.Field)
	}
	prefixes := make(entity.TablePartFilterPrefixes, len(collections)+1)
	for _, collection := range collections {
		if collection == name {
			return fmt.Errorf("json name %q is already a document collection", name)
		}
		if err := prefixes.Register(collection); err != nil {
			return err
		}
	}
	if err := prefixes.Register(name); err != nil {
		return err
	}
	known := a.knownReferences()
	for _, ref := range s.line.refs {
		if ref.typed {
			continue
		}
		target, exists := known[ref.key]
		if !exists {
			for _, doc := range a.registry.customDocuments {
				def := doc.EntityDefinition()
				provider, hasAliases := any(doc).(platform.ReferenceProvider)
				if def.Key == ref.key || hasAliases && slices.Contains(provider.ReferenceTypes(), ref.key) {
					target, exists = def, true
					break
				}
			}
		}
		if !exists {
			return fmt.Errorf("reference %s: no registered entity answers to %q", ref.field, ref.key)
		}
		if target.Kind == entity.DocumentKind {
			return fmt.Errorf("reference %s: add-on references to documents are not supported yet", ref.field)
		}
		if target.Kind != entity.CatalogKind {
			return fmt.Errorf("reference %s: %q must be a catalog", ref.field, ref.key)
		}
	}
	return nil
}

func (s *extensionSpec) maskAddedLines(policy *security.FieldPolicy, doc any) {
	if _, restricted := policy.TableParts[s.added.Field]; !restricted {
		return
	}
	lines := s.line.lines(doc, false)
	if !lines.IsValid() {
		return
	}
	for _, f := range reflect.VisibleFields(s.model) {
		column, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		if !f.Anonymous && f.IsExported() && !policy.IsTablePartFieldAllowed(s.added.Field, column) {
			for i := 0; i < lines.Len(); i++ {
				lines.Index(i).FieldByIndex(f.Index).SetZero()
			}
		}
	}
}

type addedPartReader interface {
	ReadLines(context.Context, id.ID) (reflect.Value, error)
}

type addedPartHooks[PT any] interface {
	writePart(context.Context, PT, addedPartReader, bool) error
}

func (x *AddedPart[T, L, PT]) writePart(ctx context.Context, doc PT, store addedPartReader, existing bool) error {
	s := x.spec
	name := s.added.Field
	read := security.GetFieldPolicy(ctx, s.target.Key, "read")
	write := security.GetFieldPolicy(ctx, s.target.Key, "write")
	lines := s.line.lines(doc, true)
	columns := s.restrictedLineColumns(write)
	var previous map[id.ID]reflect.Value
	if existing && lines.Len() != 0 && len(columns) != 0 {
		rows, err := store.ReadLines(ctx, doc.GetID())
		if err != nil {
			return err
		}
		stored := rows.Elem()
		previous = make(map[id.ID]reflect.Value, stored.Len())
		for i := 0; i < stored.Len(); i++ {
			row := stored.Index(i)
			previous[row.FieldByName(s.line.lineID).Interface().(id.ID)] = row
		}
	}
	for i := 0; i < lines.Len(); i++ {
		row := lines.Index(i)
		lineID := row.FieldByName(s.line.lineID)
		if id.IsNil(lineID.Interface().(id.ID)) {
			lineID.Set(reflect.ValueOf(id.New()))
		}
		row.FieldByName(s.line.lineNo).SetInt(int64(i + 1))
		if err := checkAddedLineWrite(name, columns, read, row, previous[lineID.Interface().(id.ID)]); err != nil {
			return err
		}

		if validatable, ok := row.Addr().Interface().(entity.Validatable); ok {
			if err := validatable.Validate(ctx); err != nil {
				if apperror.IsAppError(err) {
					return err
				}
				return apperror.NewValidation(fmt.Sprintf("Строка %d: ошибка проверки реквизитов", i+1)).WithCause(err)
			}
		}
	}
	for _, hook := range x.onWrite {
		if err := hook(ctx, doc, lines.Interface().([]L)); err != nil {
			return err
		}
	}
	return nil
}

func checkAddedLineWrite(name string, columns []reflect.StructField, read *security.FieldPolicy, row, old reflect.Value) error {
	for _, f := range columns {
		current := row.FieldByIndex(f.Index)
		column, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		if old.IsValid() {
			before := old.FieldByIndex(f.Index)
			if current.IsZero() && !read.IsTablePartFieldAllowed(name, column) {
				current.Set(before)
				continue
			}
			if reflect.DeepEqual(current.Interface(), before.Interface()) {
				continue
			}
		} else if column == "line_id" || column == "line_no" || current.IsZero() {
			continue
		}
		path := name + "." + column
		return apperror.NewForbidden(fmt.Sprintf("field %q is read-only", path)).WithDetail("field", path)
	}
	return nil
}

func (s *extensionSpec) restrictedLineColumns(policy *security.FieldPolicy) []reflect.StructField {
	if policy == nil {
		return nil
	}
	if _, restricted := policy.TableParts[s.added.Field]; !restricted {
		return nil
	}
	var fields []reflect.StructField
	for _, f := range reflect.VisibleFields(s.model) {
		column, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		if !f.Anonymous && f.IsExported() &&
			!policy.IsTablePartFieldAllowed(s.added.Field, column) {
			fields = append(fields, f)
		}
	}
	return fields
}

func (r *AutoDocument[T, PT]) installAddedParts(service *domain.BaseDocumentService[PT], repo *document_repo.BaseDocumentRepo[PT]) {
	if r.registry == nil {
		return
	}
	for _, ext := range r.registry.extensionsOf(r.EntityDefinition().Key) {
		s := ext.extension()
		if s.added == nil {
			continue
		}
		hook := ext.(addedPartHooks[PT])
		var store *document_repo.AddedPartStore[PT]
		service.WrapParts(func(inner domain.DocumentParts[PT]) domain.DocumentParts[PT] {
			store = document_repo.NewAddedPartStore(inner, s.added.Field, s.table(), s.model, repo)
			return store
		})
		service.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error {
			return hook.writePart(ctx, doc, store, false)
		})
		service.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error {
			return hook.writePart(ctx, doc, store, true)
		})
	}
}
