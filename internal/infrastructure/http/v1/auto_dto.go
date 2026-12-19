package v1

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
)

// autoShape is the wire projection of a declared entity, derived from its
// model by one rule instead of hand-written DTOs:
//
//   - writable: the kind's standard fields (catalog: code, name, and parentId
//     and isFolder when hierarchical; document: number, date, description),
//     attributes, and every exported field declared on the model itself that
//     has a db column and a json name and is not meta:"readOnly:true";
//   - create request: the writable fields (documents add postImmediately);
//   - update request: the writable fields and the expected version;
//   - a catalog's reference without a binding rule (its parent included) is
//     optional in both: an update that omits it keeps the stored reference,
//     null clears it;
//   - response: id, version, deletionMark (documents add posted and
//     postedVersion), the writable fields and the model's read-only fields;
//     a reference field (id.ID or *id.ID tagged meta:"ref:<entity key>" whose
//     json name ends in "Id") also gets its resolved display under the name
//     without "Id", e.g. counterpartyId → counterparty: {id, name, code};
//   - table parts (documents): each part of the Definition is the model's
//     []Line field named by the part's Field (see document_repo.PartStore).
//     A request line carries the line's writable fields and, optionally, the
//     lineId of a line it keeps; a response line adds lineId, lineNo, the
//     read-only fields and reference displays, by the same rules as the
//     header. An update that omits a part keeps its stored lines; an empty
//     array clears them.
//
// Server-owned base fields (id, version, posting state, timestamps) are never
// writable, and a model field without a db column is never on the wire. Only
// the json tag (name and options such as omitempty) and the binding tag are
// carried over, so validation rules such as binding:"required" apply to the
// request as declared on the model.
type autoShape struct {
	create, update, read reflect.Type
	hasOwner             bool
	writable             []string  // Go field names copied from a request onto the model
	readable             []string  // Go field names copied from the model onto the response
	refs                 []autoRef // reference fields resolved into the response
	parts                []autoPart
	calcs                autoCalcs // calculated header fields (meta:"calc:..."), in order
	model                reflect.Type
	extensions           []autoExtension // fields add-ons declare for the catalog (extendAutoShape)
	// self is a hierarchical catalog, whose parent references the catalog itself.
	self entity.Definition
}

// autoPart is the wire projection of one table part.
type autoPart struct {
	field        string       // Go field of the wire collection (also the model field for base parts)
	added        bool         // the lines live in an extension slot
	elem         reflect.Type // model line type
	create, read reflect.Type // request and response line types
	contract     string       // PascalCase part name used in contract names
	lineID       string       // line field mapped to line_id
	lineNo       string       // line field mapped to line_no
	writable     []string
	readable     []string
	refs         []autoRef
	calcs        autoCalcs // calculated line fields, in order
	extensions   []autoExtension
}

// autoRef is a reference field of the model and its display in the response.
type autoRef struct {
	typed     bool
	field     string // model field holding the id.ID or *id.ID
	display   string // response field holding *postgres.RefDisplay
	key       string // referenced entity key (meta ref)
	extension *extensionSpec
}

func (ref autoRef) pair(model any, source reflect.Value) entity.TypedRef {
	if s := ref.extension; s != nil {
		if s.part == nil {
			source = s.valueOf(model, false)
		} else {
			lineID := source.FieldByName(s.line.lineID).Interface().(id.ID)
			source = s.lineValue(s.lineValues(model.(entity.Extensible), false), lineID, false)
		}
		if !source.IsValid() {
			return entity.TypedRef{}
		}
	}
	return source.FieldByName(ref.field).Interface().(entity.TypedRef)
}

func (ref autoRef) value(model any, source reflect.Value) (id.ID, bool) {
	if ref.extension != nil {
		source = ref.extension.valueOf(model, false)
		if !source.IsValid() {
			return id.ID{}, false
		}
	}
	return autoRefID(source.FieldByName(ref.field))
}

var autoShapes sync.Map // reflect.Type (model struct) → *autoShape

// autoShapeFor returns the shape of model T, deriving it once.
func autoShapeFor[T entity.DefinitionProvider]() *autoShape {
	model := reflect.TypeFor[T]()
	if cached, ok := autoShapes.Load(model); ok {
		return cached.(*autoShape)
	}
	var zero T
	shape, err := deriveAutoShape(model, zero.EntityDefinition())
	if err != nil {
		panic(fmt.Sprintf("declarative registration of %v: %v", model, err))
	}
	actual, _ := autoShapes.LoadOrStore(model, shape)
	return actual.(*autoShape)
}

type autoField struct {
	name, json, binding string
}

func deriveAutoShape(model reflect.Type, def entity.Definition) (*autoShape, error) {
	if model.Kind() != reflect.Struct {
		return nil, fmt.Errorf("model must be a struct")
	}
	hasOwner := def.Owner != "" && embeds(model, reflect.TypeFor[entity.Owned]())
	var base []autoField
	var serverRead []autoField
	switch def.Kind {
	case entity.CatalogKind:
		if !embeds(model, reflect.TypeFor[entity.Catalog]()) {
			return nil, fmt.Errorf("a catalog model must embed entity.Catalog")
		}
		base = []autoField{{"Code", "code", ""}, {"Name", "name", "required"}}
		if hasOwner {
			base = append(base, autoField{"OwnerID", "ownerId", "required"})
		}
		if def.Hierarchy.Hierarchical {
			base = append(base, autoField{"ParentID", "parentId", ""})
		}
		if def.Hierarchy.HierarchyType == entity.HierarchyGroupsAndItems {
			base = append(base, autoField{"IsFolder", "isFolder", ""})
		}
	case entity.DocumentKind:
		if !embeds(model, reflect.TypeFor[entity.Document]()) {
			return nil, fmt.Errorf("a document model must embed entity.Document")
		}
		base = []autoField{{"Number", "number", ""}, {"Date", "date", "required"}, {"Description", "description", ""}}
		serverRead = []autoField{{"Posted", "posted", ""}, {"PostedVersion", "postedVersion", ""}}
	default:
		return nil, fmt.Errorf("unsupported kind %q", def.Kind)
	}
	base = append(base, autoField{"Attributes", "attributes", ""})

	shape := &autoShape{model: model, hasOwner: hasOwner}
	parentKey := ""
	if def.Kind == entity.CatalogKind && def.Hierarchy.Hierarchical {
		parentKey, shape.self = def.Key, def
	}
	fields := newAutoFields()
	for _, b := range base {
		f, ok := model.FieldByName(b.name)
		if !ok {
			return nil, fmt.Errorf("standard field %s is missing", b.name)
		}
		if err := fields.add(&fields.writable, f, b.json, b.binding); err != nil {
			return nil, err
		}
	}
	if err := fields.addColumns(model, false, nil); err != nil {
		return nil, err
	}
	writable, readOnly := fields.writable, fields.readOnly
	for _, f := range writable {
		shape.writable = append(shape.writable, f.Name)
	}
	if len(def.Parts) > 0 && def.Kind != entity.DocumentKind {
		return nil, fmt.Errorf("declarative registration stores table parts of documents only")
	}
	var partRequest, partResponse []reflect.StructField
	for _, part := range def.Parts {
		p, err := deriveAutoPart(model, part)
		if err != nil {
			return nil, fmt.Errorf("table part %s: %w", part.Key, err)
		}
		if other, taken := fields.names[part.Field]; taken {
			return nil, fmt.Errorf("json name %q of table part %s is already used by %s", part.Field, part.Key, other)
		}
		fields.names[part.Field] = p.field
		shape.parts = append(shape.parts, p)
		request, response := p.wireFields(part.Field)
		partRequest = append(partRequest, request)
		partResponse = append(partResponse, response)
	}

	requested := writable
	if def.Kind == entity.CatalogKind {
		requested = optionalReferences(model, writable)
	}
	create := append(append([]reflect.StructField(nil), requested...), partRequest...)
	if def.Kind == entity.DocumentKind {
		create = append(create, reflect.StructField{Name: "PostImmediately", Type: reflect.TypeFor[bool](), Tag: `json:"postImmediately"`})
	}
	update := append(append(append([]reflect.StructField(nil), requested...), partRequest...),
		reflect.StructField{Name: "Version", Type: reflect.TypeFor[int](), Tag: `json:"version" binding:"required,min=1"`})

	read := []reflect.StructField{
		{Name: "ID", Type: reflect.TypeFor[string](), Tag: `json:"id"`},
		{Name: "Version", Type: reflect.TypeFor[int](), Tag: `json:"version"`},
		{Name: "DeletionMark", Type: reflect.TypeFor[bool](), Tag: `json:"deletionMark"`},
	}
	for _, s := range serverRead {
		f, _ := model.FieldByName(s.name)
		read = append(read, reflect.StructField{Name: f.Name, Type: f.Type, Tag: reflect.StructTag(`json:"` + s.json + `"`)})
	}
	read = append(append(read, writable...), readOnly...)
	for _, f := range read[1:] {
		shape.readable = append(shape.readable, f.Name)
	}
	displays, refs, err := fields.refDisplays(model, def.Owner, parentKey)
	if err != nil {
		return nil, err
	}
	read = append(append(read, displays...), partResponse...)
	shape.refs = refs

	calcs, err := deriveAutoCalcs(model, def.Kind)
	if err != nil {
		return nil, err
	}
	shape.calcs = calcs

	shape.create, shape.update, shape.read = reflect.StructOf(create), reflect.StructOf(update), reflect.StructOf(read)
	return shape, nil
}

// optionalReferences gives the writable references of a catalog the request
// types that tell an omitted reference from a cleared one. A reference with a
// binding rule keeps its type: the rule already decides whether it may be
// absent.
func optionalReferences(model reflect.Type, writable []reflect.StructField) []reflect.StructField {
	fields := append([]reflect.StructField(nil), writable...)
	for i, f := range fields {
		if f.Tag.Get("binding") != "" {
			continue
		}
		original, _ := model.FieldByName(f.Name)
		switch f.Type {
		case reflect.TypeFor[entity.TypedRef]():
			fields[i].Type = reflect.TypeFor[httpvalue.Optional[entity.TypedRef]]()
		case reflect.TypeFor[id.ID](), reflect.TypeFor[*id.ID]():
			if f.Name == "ParentID" || autoRefKey(original) != "" {
				fields[i].Type = reflect.TypeFor[httpvalue.OptionalID]()
			}
		}
	}
	return fields
}

// applyReference sets dest from a reference of a request that distinguishes
// omission: an omitted one keeps dest, null clears it. It reports false when
// in is not such a reference.
func applyReference(dest, in reflect.Value) bool {
	var value reflect.Value
	switch change := in.Interface().(type) {
	case httpvalue.OptionalID:
		if !change.Set {
			return true
		}
		value = reflect.ValueOf(change.Value)
	case httpvalue.Optional[entity.TypedRef]:
		if !change.Set {
			return true
		}
		value = reflect.ValueOf(change.Value)
	default:
		return false
	}
	switch {
	case value.IsNil():
		dest.SetZero()
	case dest.Kind() == reflect.Pointer:
		dest.Set(value)
	default:
		dest.Set(value.Elem())
	}
	return true
}

// autoFields collects the wire fields of a model or a line struct, keeping
// json names unique.
type autoFields struct {
	writable, readOnly []reflect.StructField
	names              map[string]string // json name → Go field name
}

func newAutoFields() *autoFields { return &autoFields{names: map[string]string{}} }

func (a *autoFields) add(list *[]reflect.StructField, f reflect.StructField, jsonName, bindingTag string) error {
	if other, taken := a.names[jsonName]; taken {
		return fmt.Errorf("json name %q of %s is already used by %s", jsonName, f.Name, other)
	}
	a.names[jsonName] = f.Name
	// The model's json options (omitempty, …) carry over with the name.
	tag := `json:"` + jsonName
	if _, options, ok := strings.Cut(f.Tag.Get("json"), ","); ok {
		tag += "," + options
	}
	tag += `"`
	if bindingTag != "" {
		tag += ` binding:"` + bindingTag + `"`
	}
	*list = append(*list, reflect.StructField{Name: f.Name, Type: f.Type, Tag: reflect.StructTag(tag)})
	return nil
}

// addColumns adds the exported fields of t that have a db column and a json
// name, read-only ones apart; skip names columns the caller maps itself.
// Header base fields are mapped separately. Promoted TypedRefs are business fields.
func (a *autoFields) addColumns(t reflect.Type, flatten bool, skip map[string]bool) error {
	for _, f := range reflect.VisibleFields(t) {
		if !flatten && len(f.Index) > 1 && f.Type != reflect.TypeFor[entity.TypedRef]() {
			continue
		}
		if f.Anonymous || !f.IsExported() {
			continue
		}
		jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		column, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		if jsonName == "" || jsonName == "-" || column == "" || column == "-" || skip[column] {
			continue
		}
		list := &a.writable
		if autoReadOnly(f) {
			list = &a.readOnly
		}
		if err := a.add(list, f, jsonName, f.Tag.Get("binding")); err != nil {
			return err
		}
	}
	return nil
}

// refDisplays derives the response display of every reference field among
// the collected fields of model. owner and parent are the keys the owner and
// the hierarchy's parent reference, "" when the model has none.
func (a *autoFields) refDisplays(model reflect.Type, owner, parent string) ([]reflect.StructField, []autoRef, error) {
	var displays []reflect.StructField
	var refs []autoRef
	for _, f := range append(append([]reflect.StructField(nil), a.writable...), a.readOnly...) {
		original, _ := model.FieldByName(f.Name)
		key := autoRefKey(original)
		if f.Name == "OwnerID" && owner != "" {
			key = owner
		}
		if f.Name == "ParentID" && parent != "" {
			key = parent
		}
		jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		typed := f.Type == reflect.TypeFor[entity.TypedRef]()
		if !typed && (key == "" || (f.Type != reflect.TypeFor[id.ID]() && f.Type != reflect.TypeFor[*id.ID]()) || !strings.HasSuffix(jsonName, "Id")) {
			continue
		}
		displayJSON := strings.TrimSuffix(jsonName, "Id")
		if typed {
			displayJSON = jsonName + "Display"
		}
		if other, taken := a.names[displayJSON]; taken {
			return nil, nil, fmt.Errorf("reference display %q of %s is already used by %s", displayJSON, f.Name, other)
		}
		a.names[displayJSON] = f.Name
		display := strings.TrimSuffix(f.Name, "ID") + "Ref"
		displays = append(displays, reflect.StructField{Name: display, Type: reflect.TypeFor[*postgres.RefDisplay](), Tag: reflect.StructTag(`json:"` + displayJSON + `,omitempty"`)})
		refs = append(refs, autoRef{field: f.Name, display: display, key: key, typed: typed})
	}
	return displays, refs, nil
}

func deriveAutoPart(model reflect.Type, part entity.Part) (autoPart, error) {
	f, ok := document_repo.PartField(model, part)
	if !ok {
		return autoPart{}, fmt.Errorf("the model has no field with json name %q", part.Field)
	}
	if f.Type.Kind() != reflect.Slice || f.Type.Elem().Kind() != reflect.Struct || len(f.Index) != 1 {
		return autoPart{}, fmt.Errorf("field %s must be a slice of a line struct declared on the model", f.Name)
	}
	return deriveAutoLine(f.Name, part.Field, f.Type.Elem())
}

func deriveAutoLine(field, name string, elem reflect.Type) (autoPart, error) {
	p := autoPart{field: field, elem: elem, contract: strings.ToUpper(name[:1]) + name[1:]}
	for _, lf := range reflect.VisibleFields(p.elem) {
		switch column, _, _ := strings.Cut(lf.Tag.Get("db"), ","); column {
		case "line_id":
			p.lineID = lf.Name
		case "line_no":
			p.lineNo = lf.Name
		}
	}
	if p.lineID == "" || p.lineNo == "" {
		return autoPart{}, fmt.Errorf("line %v must map line_id and line_no", p.elem)
	}
	fields := newAutoFields()
	fields.names["lineId"], fields.names["lineNo"] = p.lineID, p.lineNo
	if err := fields.addColumns(p.elem, true, map[string]bool{"line_id": true, "line_no": true, "document_id": true}); err != nil {
		return autoPart{}, err
	}
	displays, refs, err := fields.refDisplays(p.elem, "", "")
	if err != nil {
		return autoPart{}, err
	}
	for _, wf := range fields.writable {
		p.writable = append(p.writable, wf.Name)
	}
	if p.calcs, err = deriveAutoCalcs(p.elem, entity.DocumentKind); err != nil {
		return autoPart{}, err
	}
	create := append([]reflect.StructField{{Name: "LineID", Type: reflect.TypeFor[*id.ID](), Tag: `json:"lineId,omitempty"`}}, fields.writable...)
	read := []reflect.StructField{
		{Name: "LineID", Type: reflect.TypeFor[id.ID](), Tag: `json:"lineId"`},
		{Name: "LineNo", Type: reflect.TypeFor[int](), Tag: `json:"lineNo"`},
	}
	for _, rf := range append(append([]reflect.StructField(nil), fields.writable...), fields.readOnly...) {
		p.readable = append(p.readable, rf.Name)
	}
	read = append(append(append(read, fields.writable...), fields.readOnly...), displays...)
	p.create, p.read, p.refs = reflect.StructOf(create), reflect.StructOf(read), refs
	return p, nil
}

func embeds(model, base reflect.Type) bool {
	for i := 0; i < model.NumField(); i++ {
		if f := model.Field(i); f.Anonymous && f.Type == base {
			return true
		}
	}
	return false
}

// autoRefKey is the entity key of meta:"ref:<key>", or "".
func autoRefKey(f reflect.StructField) string {
	for part := range strings.SplitSeq(f.Tag.Get("meta"), ",") {
		if key, ok := strings.CutPrefix(strings.TrimSpace(part), "ref:"); ok {
			return key
		}
	}
	return ""
}

func autoReadOnly(f reflect.StructField) bool {
	// A calculated field is the server's: requests never carry it.
	if calcTag(f) != "" {
		return true
	}
	for part := range strings.SplitSeq(f.Tag.Get("meta"), ",") {
		if strings.TrimSpace(part) == "readOnly:true" {
			return true
		}
	}
	return false
}

// newAutoModel allocates a model with the kind's initial state: a new catalog
// item with the requested code and name, or a new draft document.
func newAutoModel[T any](request reflect.Value, kind entity.Kind) *T {
	model := new(T)
	v := reflect.ValueOf(model).Elem()
	switch kind {
	case entity.CatalogKind:
		v.FieldByName("Catalog").Set(reflect.ValueOf(entity.NewCatalog(
			request.FieldByName("Code").String(), request.FieldByName("Name").String())))
	case entity.DocumentKind:
		v.FieldByName("Document").Set(reflect.ValueOf(entity.NewDocument()))
	}
	return model
}

func (p autoPart) lines(model any, create bool) reflect.Value {
	if p.added {
		return entity.AddedPartLines(model.(entity.Extensible), p.elem, create)
	}
	return reflect.ValueOf(model).Elem().FieldByName(p.field)
}

func (p autoPart) wireFields(name string) (request, response reflect.StructField) {
	return reflect.StructField{Name: p.field, Type: reflect.SliceOf(p.create),
			Tag: reflect.StructTag(`json:"` + name + `,omitempty" binding:"omitempty,dive"`)},
		reflect.StructField{Name: p.field, Type: reflect.SliceOf(p.read),
			Tag: reflect.StructTag(`json:"` + name + `,omitzero"`)}
}

// applyAutoRequest copies the writable fields of a decoded request onto the
// model. An omitted attributes object, optional reference or table part keeps
// the stored one.
func (s *autoShape) applyAutoRequest(request reflect.Value, model any) {
	target := reflect.ValueOf(model).Elem()
	for _, name := range s.writable {
		value := request.FieldByName(name)
		if name == "Attributes" && value.IsNil() || applyReference(target.FieldByName(name), value) {
			continue
		}
		target.FieldByName(name).Set(value)
	}
	for _, part := range s.parts {
		requested := request.FieldByName(part.field)
		if stored := part.lines(model, !requested.IsNil()); stored.IsValid() {
			part.apply(requested, stored, model)
		}
	}
	s.applyExtensions(request, model)
}

// computeAutoCalcs computes the calculated fields of every line and then of
// the header, after the request is applied (a kept line's inputs may have
// changed); lines go first so a header total sees their calculated values.
func (s *autoShape) computeAutoCalcs(model any) error {
	target := reflect.ValueOf(model).Elem()
	for _, part := range s.parts {
		if len(part.calcs) == 0 {
			continue
		}
		lines := part.lines(model, false)
		if !lines.IsValid() {
			continue
		}
		for i := 0; i < lines.Len(); i++ {
			if err := part.calcs.apply(lines.Index(i)); err != nil {
				return err
			}
		}
	}
	return s.calcs.apply(target)
}

// apply replaces the model's lines with the requested ones. A requested
// lineId is kept only when it names a stored line of this document not yet
// taken by an earlier line; that line keeps its read-only fields (filled by
// the server, e.g. at posting) and takes the request's writable ones. Every
// other line is new, with a new id. Lines are numbered by position.
func (p autoPart) apply(requested, stored reflect.Value, model any) {
	if requested.IsNil() {
		if stored.IsNil() {
			stored.Set(reflect.MakeSlice(stored.Type(), 0, 0))
		}
		return
	}
	known := make(map[id.ID]reflect.Value, stored.Len())
	for i := 0; i < stored.Len(); i++ {
		line := stored.Index(i)
		known[line.FieldByName(p.lineID).Interface().(id.ID)] = line
	}
	lines := reflect.MakeSlice(stored.Type(), requested.Len(), requested.Len())
	for i := 0; i < requested.Len(); i++ {
		in, line := requested.Index(i), lines.Index(i)
		lineID := id.New()
		if keep := in.FieldByName("LineID"); !keep.IsNil() {
			candidate := keep.Elem().Interface().(id.ID)
			if previous, ok := known[candidate]; ok {
				line.Set(previous)
				lineID = candidate
				delete(known, candidate)
			}
		}
		for _, name := range p.writable {
			line.FieldByName(name).Set(in.FieldByName(name))
		}
		line.FieldByName(p.lineID).Set(reflect.ValueOf(lineID))
		line.FieldByName(p.lineNo).SetInt(int64(i + 1))
		if len(p.extensions) != 0 {
			p.applyExtensions(model.(entity.Extensible), lineID, in)
		}
	}
	for _, ext := range p.extensions {
		values := ext.spec.lineValues(model.(entity.Extensible), false)
		for removed := range known {
			values.SetMapIndex(reflect.ValueOf(removed), reflect.Value{})
		}
	}
	stored.Set(lines)
}

// response projects the model onto the response type. tables maps each
// reference key to its table; refs are the displays resolved for the batch,
// nil when the entity has no references.
func (s *autoShape) response(model any, tables map[string]string, refs postgres.ResolvedRefs) any {
	source := reflect.ValueOf(model).Elem()
	out := reflect.New(s.read).Elem()
	out.FieldByName("ID").SetString(fmt.Sprint(source.FieldByName("ID").Interface()))
	for _, name := range s.readable {
		out.FieldByName(name).Set(source.FieldByName(name))
	}
	s.respondExtensions(model, out)
	setRefDisplays(s.refs, model, source, out, tables, refs)
	for _, part := range s.parts {
		lines := part.lines(model, false)
		if !lines.IsValid() || (!part.added && lines.IsNil()) {
			continue // not loaded, e.g. a list row
		}
		projected := reflect.MakeSlice(reflect.SliceOf(part.read), lines.Len(), lines.Len())
		for i := 0; i < lines.Len(); i++ {
			line, into := lines.Index(i), projected.Index(i)
			into.FieldByName("LineID").Set(line.FieldByName(part.lineID))
			into.FieldByName("LineNo").Set(line.FieldByName(part.lineNo))
			for _, name := range part.readable {
				into.FieldByName(name).Set(line.FieldByName(name))
			}
			setRefDisplays(part.refs, model, line, into, tables, refs)
			if len(part.extensions) != 0 {
				part.respondExtensions(model, line.FieldByName(part.lineID).Interface().(id.ID), into)
			}
		}
		out.FieldByName(part.field).Set(projected)
	}
	return out.Interface()
}

func setRefDisplays(list []autoRef, model any, source, out reflect.Value, tables map[string]string, refs postgres.ResolvedRefs) {
	if refs == nil {
		return
	}
	for _, ref := range list {
		var display postgres.RefDisplay
		if ref.typed {
			pair := ref.pair(model, source)
			display = refs.Get(pair.Type, pair.ID)
		} else if target, ok := ref.value(model, source); ok {
			display = refs.Get(tables[ref.key], target)
		}
		if display.ID != "" {
			out.FieldByName(ref.display).Set(reflect.ValueOf(&display))
		}
	}
}

// allRefs lists the reference fields of the header and of every table part.
func (s *autoShape) allRefs() []autoRef {
	all := append([]autoRef(nil), s.refs...)
	for _, part := range s.parts {
		all = append(all, part.refs...)
	}
	return all
}

// collectRefs registers the model's references, its lines' included, with
// the resolver.
func (s *autoShape) collectRefs(resolver *postgres.ReferenceResolver, tables map[string]string, model any) []entity.TypedRef {
	var pairs []entity.TypedRef
	source := reflect.ValueOf(model).Elem()
	add := func(list []autoRef, v reflect.Value) {
		for _, ref := range list {
			if ref.typed {
				pair := ref.pair(model, v)
				if !pair.IsZero() {
					pairs = append(pairs, pair)
				}
				continue
			}
			if target, ok := ref.value(model, v); ok {
				resolver.Add(tables[ref.key], target)
			}
		}
	}
	add(s.refs, source)
	for _, part := range s.parts {
		lines := part.lines(model, false)
		if !lines.IsValid() {
			continue
		}
		for i := 0; i < lines.Len(); i++ {
			add(part.refs, lines.Index(i))
		}
	}
	return pairs
}

func autoRefID(v reflect.Value) (id.ID, bool) {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return id.ID{}, false
		}
		v = v.Elem()
	}
	target := v.Interface().(id.ID)
	return target, !id.IsNil(target)
}

// AutoCreate is the create request body of a declared entity. It decodes
// into the derived create type with the strict options of the enclosing
// request and validates its binding rules. A body prepared with a shape
// (the catalog's with its extensions) decodes into that shape's type.
type AutoCreate[T entity.DefinitionProvider] struct {
	value reflect.Value
	shape *autoShape
}

// AutoUpdate is the update request body of a declared entity.
type AutoUpdate[T entity.DefinitionProvider] struct {
	value reflect.Value
	shape *autoShape
}

func (r *AutoCreate[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	shape := r.shape
	if shape == nil {
		shape = autoShapeFor[T]()
	}
	return decodeAuto(dec, shape.create, &r.value, shape.parts, shape.hasOwner)
}

func (r *AutoUpdate[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	shape := r.shape
	if shape == nil {
		shape = autoShapeFor[T]()
	}
	return decodeAuto(dec, shape.update, &r.value, shape.parts, shape.hasOwner)
}

func decodeAuto(dec *jsontext.Decoder, t reflect.Type, out *reflect.Value, parts []autoPart, hasOwner bool) error {
	value := reflect.New(t)
	var options []json.Options
	for _, part := range parts {
		if len(part.extensions) != 0 {
			options = append(options, httpvalue.OptionalDecoding())
			break
		}
	}
	if err := json.UnmarshalDecode(dec, value.Interface(), options...); err != nil {
		var semantic *json.SemanticError
		if hasOwner && errors.As(err, &semantic) && semantic.JSONPointer == "/ownerId" {
			return apperror.NewValidation("Укажите владельца").WithDetail("field", "ownerId").WithCause(err)
		}
		return err
	}
	if hasOwner && value.Elem().FieldByName("OwnerID").IsZero() {
		return apperror.NewValidation("Укажите владельца").WithDetail("field", "ownerId")
	}
	if err := binding.Validator.ValidateStruct(value.Interface()); err != nil {
		return err
	}
	if len(options) != 0 {
		validate := binding.Validator.Engine().(*validator.Validate)
		for _, part := range parts {
			if err := part.validateExtensions(value.Elem().FieldByName(part.field), validate); err != nil {
				return err
			}
		}
	}
	*out = value.Elem()
	return nil
}
