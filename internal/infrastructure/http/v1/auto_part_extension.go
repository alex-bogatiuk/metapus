package v1

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/extension_repo"
)

// PartExtension declares the fields E of an add-on for lines L of a document T.
type PartExtension[T entity.DefinitionProvider, L, E any, PT extensibleModel[T]] struct {
	spec    *extensionSpec
	onWrite []func(context.Context, PT, *L, *E) error
}

// ExtendPart declares an extension of the document's part identified by partKey.
func ExtendPart[T entity.DefinitionProvider, L, E any, PT extensibleModel[T]](owner, partKey string) *PartExtension[T, L, E, PT] {
	var zero T
	def := zero.EntityDefinition()
	fail := func(err error) {
		panic(fmt.Sprintf("line extension of %s.%s: %v", def.Key, partKey, err))
	}
	if def.Kind != entity.DocumentKind {
		fail(fmt.Errorf("target must be a document"))
	}
	index := slices.IndexFunc(def.Parts, func(part entity.Part) bool { return part.Key == partKey })
	if index < 0 {
		fail(fmt.Errorf("unknown part %q", partKey))
	}
	part := def.Parts[index]
	model := reflect.TypeFor[T]()
	line, err := deriveAutoPart(model, part)
	if err != nil {
		fail(err)
	}
	if line.elem != reflect.TypeFor[L]() {
		fail(fmt.Errorf("line type %v does not match %v", reflect.TypeFor[L](), line.elem))
	}
	s, err := deriveExtension(owner, "", def, reflect.TypeFor[E](), &part)
	if err != nil {
		fail(err)
	}
	s.line, s.targetModel = line, model
	if err := s.checkLineTarget(); err != nil {
		fail(err)
	}
	return &PartExtension[T, L, E, PT]{spec: s}
}

func checkLineExtensionField(t reflect.Type) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t {
	case reflect.TypeFor[id.ID]():
		return fmt.Errorf("ID fields are not allowed in line extensions")
	case reflect.TypeFor[time.Time](), reflect.TypeFor[types.Date](), reflect.TypeFor[decimal.Decimal](), reflect.TypeFor[types.RawAmount](), reflect.TypeFor[types.RawDelta]():
		return nil
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Array, reflect.Slice, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return fmt.Errorf("nested field type %v is not allowed in line extensions", t)
	}
	return nil
}

func (s *extensionSpec) checkLineTarget() error {
	names := map[string]bool{"documentId": true}
	columns := map[string]bool{"line_id": true, "line_no": true, "document_id": true}
	for field := range s.line.read.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		names[name] = true
	}
	for _, field := range reflect.VisibleFields(s.line.elem) {
		column, _, _ := strings.Cut(field.Tag.Get("db"), ",")
		columns[column] = true
	}
	for _, field := range s.fields {
		if names[field.json] || field.hasDisplay() && names[field.displayJSON()] {
			return fmt.Errorf("json name %q is already a field of the line", field.json)
		}
		if columns[field.column] {
			return fmt.Errorf("column %q is already a column of the line", field.column)
		}
		columns[field.column] = true
	}
	return nil
}

func partKey(s *extensionSpec) string {
	if s.part == nil {
		return ""
	}
	return s.part.Key
}

// OnWriteLine registers a hook that computes values after line validation
// and before saving the document's parts.
func (x *PartExtension[T, L, E, PT]) OnWriteLine(fn func(context.Context, PT, *L, *E) error) *PartExtension[T, L, E, PT] {
	x.onWrite = append(x.onWrite, fn)
	return x
}

// OfLine gets the line's extension, adding a zero value on first access.
func (x *PartExtension[T, L, E, PT]) OfLine(doc PT, lineID id.ID) *E {
	if id.IsNil(lineID) {
		panic("OfLine requires a nonzero line_id")
	}
	return x.spec.lineValue(x.spec.lineValues(doc, true), lineID, true).Addr().Interface().(*E)
}

// ReadLine returns the extension's value or its zero value without adding a slot.
func (x *PartExtension[T, L, E, PT]) ReadLine(doc PT, lineID id.ID) E {
	if !id.IsNil(lineID) {
		value := x.spec.lineValue(x.spec.lineValues(doc, false), lineID, false)
		if value.IsValid() {
			return security.ProjectForRead(value.Interface().(E), nil)
		}
	}
	var zero E
	return zero
}

// Table is the extension's table, <part table>__<add-on>.
func (x *PartExtension[T, L, E, PT]) Table() string { return x.spec.table() }

func (x *PartExtension[T, L, E, PT]) extension() *extensionSpec { return x.spec }

func (x *PartExtension[T, L, E, PT]) HTTPContracts() spec.Bundle {
	return groupedExtensionContracts([]ExtensionRegistration{x}, nil)
}

func (s *extensionSpec) lineValues(doc entity.Extensible, create bool) reflect.Value {
	return entity.LineExtensionValues(doc, s.model, create)
}

func (s *extensionSpec) lineValue(values reflect.Value, lineID id.ID, create bool) reflect.Value {
	key := reflect.ValueOf(lineID)
	if value := values.MapIndex(key); value.IsValid() {
		return value.Elem()
	}
	if !create {
		return reflect.Value{}
	}
	value := reflect.New(s.model)
	values.SetMapIndex(key, value)
	return value.Elem()
}

func (s *extensionSpec) maskLines(policy *security.FieldPolicy, doc entity.Extensible) {
	values := s.lineValues(doc, false)
	for _, field := range s.fields {
		if policy.IsTablePartFieldAllowed(s.part.Field, field.column) {
			continue
		}
		for _, row := range values.Seq2() {
			row.Elem().FieldByName(field.name).SetZero()
		}
	}
}

type partExtensionHooks[PT any] interface {
	writeLines(context.Context, PT, *extension_repo.LineTable, bool) error
}

func (x *PartExtension[T, L, E, PT]) writeLines(ctx context.Context, doc PT, table *extension_repo.LineTable, existing bool) error {
	s := x.spec
	lines := reflect.ValueOf(doc).Elem().FieldByName(s.line.field)
	if lines.Len() == 0 {
		return nil
	}
	read := security.GetFieldPolicy(ctx, s.target.Key, "read")
	write := security.GetFieldPolicy(ctx, s.target.Key, "write")
	var stored map[id.ID]any
	for _, f := range s.fields {
		if existing && !f.readOnly && !write.IsTablePartFieldAllowed(s.part.Field, f.column) {
			var err error
			stored, err = table.Load(ctx, doc.GetID())
			if err != nil {
				return err
			}
			break
		}
	}
	for i := 0; i < lines.Len(); i++ {
		line := lines.Index(i)
		lineID := line.FieldByName(s.line.lineID).Interface().(id.ID)
		ext := x.OfLine(doc, lineID)
		if err := s.checkLineWrite(reflect.ValueOf(ext).Elem(), stored[lineID], read, write); err != nil {
			return err
		}
		if validatable, ok := any(ext).(entity.Validatable); ok {
			if err := validatable.Validate(ctx); err != nil {
				if apperror.IsAppError(err) {
					return err
				}
				return apperror.NewValidation(fmt.Sprintf("Строка %d: ошибка проверки реквизитов", i+1)).WithCause(err)
			}
		}
		for _, fn := range x.onWrite {
			if err := fn(ctx, doc, line.Addr().Interface().(*L), ext); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *extensionSpec) checkLineWrite(value reflect.Value, stored any, read, write *security.FieldPolicy) error {
	for _, f := range s.fields {
		if f.readOnly || write.IsTablePartFieldAllowed(s.part.Field, f.column) {
			continue
		}
		current := value.FieldByName(f.name)
		if stored == nil {
			if current.IsZero() {
				continue
			}
		} else {
			previous := reflect.ValueOf(stored).Elem().FieldByName(f.name)
			if !read.IsTablePartFieldAllowed(s.part.Field, f.column) && current.IsZero() {
				current.Set(previous)
				continue
			}
			if reflect.DeepEqual(current.Interface(), previous.Interface()) {
				continue
			}
		}
		return apperror.NewForbidden(fmt.Sprintf("field %q is read-only", s.part.Field+"."+f.column)).
			WithDetail("field", s.part.Field+"."+f.column)
	}
	return nil
}

func (r *AutoDocument[T, PT]) installPartExtensions(service *domain.BaseDocumentService[PT], shape *autoShape) {
	if r.registry == nil {
		return
	}
	type partWriter struct {
		hook  partExtensionHooks[PT]
		table *extension_repo.LineTable
	}
	var writers []partWriter
	for _, ext := range r.registry.extensionsOf(r.EntityDefinition().Key) {
		s := ext.extension()
		if s.part == nil {
			continue
		}
		hook := ext.(partExtensionHooks[PT])
		table := extension_repo.NewLineTable(s.table(), s.target.MustPartTable(s.part.Key), s.part.Field, s.model)
		service.WrapParts(func(inner domain.DocumentParts[PT]) domain.DocumentParts[PT] {
			return document_repo.NewExtendedParts(inner, table, s.model, s.line.field, s.line.lineID)
		})
		writers = append(writers, partWriter{hook, table})
	}
	if len(writers) == 0 {
		return
	}
	write := func(ctx context.Context, doc PT, existing bool) error {
		model := reflect.ValueOf(doc).Elem()
		for _, part := range shape.parts {
			if part.added {
				continue
			}
			lines := model.FieldByName(part.field)
			for i := 0; i < lines.Len(); i++ {
				lineID := lines.Index(i).FieldByName(part.lineID)
				if id.IsNil(lineID.Interface().(id.ID)) {
					lineID.Set(reflect.ValueOf(id.New()))
				}
			}
		}
		for _, w := range writers {
			if err := w.hook.writeLines(ctx, doc, w.table, existing); err != nil {
				return err
			}
		}
		return nil
	}
	service.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error {
		return write(ctx, doc, doc.GetVersion() > 1)
	})
	service.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error {
		return write(ctx, doc, true)
	})
}

func (s *autoShape) extendPart(extension autoExtension) {
	for i := range s.parts {
		part := &s.parts[i]
		if part.field != extension.spec.line.field {
			continue
		}
		part.extensions = append(part.extensions, extension)
		part.refs = slices.Clone(part.refs)
		for _, f := range extension.spec.fields {
			if f.typed() {
				part.refs = append(part.refs, autoRef{field: f.name, display: extension.wire(f.display), typed: true, extension: extension.spec, index: f.field.Index})
			}
		}
		request := fieldsOf(extension.spec.requestType(extension.wire))
		for i := range request {
			// Validate the optional's decoded scalar, not its wrapper.
			request[i].Tag = reflect.StructTag(fmt.Sprintf("json:%q binding:\"-\"", request[i].Tag.Get("json")))
		}
		part.create = reflect.StructOf(append(fieldsOf(part.create), request...))
		part.read = reflect.StructOf(append(fieldsOf(part.read), fieldsOf(extension.spec.responseType(extension.wire))...))
		return
	}
}

func setPartType(fields []reflect.StructField, field string, line reflect.Type) {
	for i := range fields {
		if fields[i].Name == field {
			fields[i].Type = reflect.SliceOf(line)
			return
		}
	}
}

func (p autoPart) validateExtensions(requested reflect.Value, validate *validator.Validate) error {
	for _, ext := range p.extensions {
		for _, field := range ext.spec.fields {
			rules := field.field.Tag.Get("binding")
			if field.readOnly || rules == "" || rules == "-" {
				continue
			}
			wire := ext.wire(field.name)
			for i := 0; i < requested.Len(); i++ {
				value := requested.Index(i).FieldByName(wire).FieldByName("Value")
				if !value.IsNil() {
					if err := validate.Var(value.Elem().Interface(), rules); err != nil {
						return fmt.Errorf("%s[%d].%s: %w", ext.spec.part.Field, i, field.json, err)
					}
				}
			}
		}
	}
	return nil
}

func (p autoPart) applyExtensions(doc entity.Extensible, lineID id.ID, in reflect.Value) {
	for _, ext := range p.extensions {
		values := ext.spec.lineValues(doc, true)
		for _, field := range ext.spec.fields {
			if field.readOnly {
				continue
			}
			change := in.FieldByName(ext.wire(field.name))
			if !change.FieldByName("Set").Bool() {
				continue
			}
			value := ext.spec.lineValue(values, lineID, true).FieldByName(field.name)
			if input := change.FieldByName("Value"); input.IsNil() {
				value.SetZero()
			} else {
				value.Set(input.Elem())
			}
		}
	}
}

func (p autoPart) respondExtensions(doc any, lineID id.ID, out reflect.Value) {
	for _, ext := range p.extensions {
		value := ext.spec.lineValue(ext.spec.lineValues(doc.(entity.Extensible), false), lineID, false)
		if value.IsValid() {
			for _, f := range ext.spec.fields {
				out.FieldByName(ext.wire(f.name)).Set(value.FieldByName(f.name))
			}
		}
	}
}
