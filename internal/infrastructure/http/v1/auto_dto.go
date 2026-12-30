package v1

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"reflect"
	"slices"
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
	create, update, read, listRow reflect.Type
	hasOwner                      bool
	writable                      []string        // Go field names copied from a request onto the model
	readFields                    []autoReadField // precomputed model and response paths
	idIndex                       []int           // precomputed path to model.ID
	minFields                     []autoListField // mandatory minimum list fields besides ID (version, deletionMark, posted, postedVersion)
	listFields                    []autoListField // optional projected header fields of listRow
	refs                          []autoRef       // reference fields resolved into the response
	parts                         []autoPart
	calcs                         autoCalcs // calculated header fields (meta:"calc:..."), in order
	model                         reflect.Type
	extensions                    []autoExtension // fields add-ons declare for the catalog (extendAutoShape)
	// self is a hierarchical catalog, whose parent references the catalog itself.
	self entity.Definition
}

// autoListField maps one header field on the model to its wire field in listRow.
type autoListField struct {
	name     string // Go struct field name on both model and listRow
	jsonName string // public JSON key (e.g. "number", "customerId", "totalAmount")
	index    []int  // precomputed reflect.StructField.Index on model
	omitNil  bool   // true for pointer fields with json:",omitempty"
}

// autoPart is the wire projection of one table part.
type autoPart struct {
	field         string       // Go field of the wire collection (also the model field for base parts)
	added         bool         // the lines live in an extension slot
	elem          reflect.Type // model line type
	create, read  reflect.Type // request and response line types
	contract      string       // PascalCase part name used in contract names
	lineID        string       // line field mapped to line_id
	lineNo        string       // line field mapped to line_no
	writable      []string
	readFields    []autoReadField
	responseIndex []int
	modelIndex    []int
	lineIDIndex   []int
	refs          []autoRef
	calcs         autoCalcs // calculated line fields, in order
	extensions    []autoExtension
}

// autoRef is a reference field of the model and its display in the response.
type autoRef struct {
	typed        bool
	field        string // model field holding the id.ID or *id.ID
	jsonName     string // public JSON key of the reference field (e.g. "customerId" or "basis")
	display      string // response field holding *postgres.RefDisplay
	displayJSON  string // public JSON key of the resolved display (e.g. "customer" or "basisDisplay")
	key          string // referenced entity key (meta ref)
	extension    *extensionSpec
	index        []int
	displayIndex []int
}

func (ref autoRef) pair(model any, source reflect.Value) entity.TypedRef {
	if s := ref.extension; s != nil {
		if s.part == nil {
			source = s.valueOf(model, false)
		} else {
			lineID := source.FieldByIndex(s.line.lineIDIndex).Interface().(id.ID)
			source = s.lineValue(s.lineValues(model.(entity.Extensible), false), lineID, false)
		}
		if !source.IsValid() {
			return entity.TypedRef{}
		}
	}
	v, err := source.FieldByIndexErr(ref.index)
	if err != nil {
		return entity.TypedRef{}
	}
	return v.Interface().(entity.TypedRef)
}

func (ref autoRef) value(model any, source reflect.Value) (id.ID, bool) {
	if ref.extension != nil {
		source = ref.extension.valueOf(model, false)
		if !source.IsValid() {
			return id.ID{}, false
		}
	}
	v, err := source.FieldByIndexErr(ref.index)
	if err != nil {
		return id.ID{}, false
	}
	return autoRefID(v)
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
	if idField, ok := model.FieldByName("ID"); ok {
		shape.idIndex = idField.Index
	}
	listMinCount := len(read)
	listRow := append([]reflect.StructField(nil), read...)
	for _, f := range read[1:listMinCount] {
		jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		mf, _ := model.FieldByName(f.Name)
		shape.minFields = append(shape.minFields, autoListField{
			name:     f.Name,
			jsonName: jsonName,
			index:    mf.Index,
		})
	}
	headerFields := append(append([]reflect.StructField(nil), writable...), readOnly...)
	for _, f := range headerFields {
		jsonName, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		mf, _ := model.FieldByName(f.Name)
		shape.listFields = append(shape.listFields, autoListField{
			name:     f.Name,
			jsonName: jsonName,
			index:    mf.Index,
			omitNil:  f.Type.Kind() == reflect.Pointer && slices.Contains(strings.Split(opts, ","), "omitempty"),
		})
		listRow = append(listRow, listRowField(f))
	}
	read = append(read, headerFields...)
	displays, refs, err := fields.refDisplays(model, def.Owner, parentKey)
	if err != nil {
		return nil, err
	}
	listRow = append(listRow, displays...)
	read = append(append(read, displays...), partResponse...)
	shape.refs = refs

	calcs, err := deriveAutoCalcs(model, def.Kind)
	if err != nil {
		return nil, err
	}
	shape.calcs = calcs

	shape.create, shape.update, shape.read, shape.listRow = reflect.StructOf(create), reflect.StructOf(update), reflect.StructOf(read), reflect.StructOf(listRow)
	for _, f := range append(append([]reflect.StructField(nil), read[1:listMinCount]...), headerFields...) {
		shape.readFields = append(shape.readFields, readFieldPath(model, shape.read, f.Name, f.Name))
	}
	shape.bindReadPaths()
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
// The fields of the platform's own base of a header are mapped separately; those of
// a struct several models share are business fields like the model's.
func (a *autoFields) addColumns(t reflect.Type, flatten bool, skip map[string]bool) error {
	for _, f := range reflect.VisibleFields(t) {
		if !flatten && len(f.Index) > 1 && f.Type != reflect.TypeFor[entity.TypedRef]() && ofPlatformBase(t, f) {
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
		refs = append(refs, autoRef{field: f.Name, jsonName: jsonName, display: display, displayJSON: displayJSON, key: key, typed: typed, index: original.Index})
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
	p, err := deriveAutoLine(f.Name, part.Field, f.Type.Elem())
	p.modelIndex = f.Index
	return p, err
}

func deriveAutoLine(field, name string, elem reflect.Type) (autoPart, error) {
	p := autoPart{field: field, elem: elem, contract: strings.ToUpper(name[:1]) + name[1:]}
	for _, lf := range reflect.VisibleFields(p.elem) {
		switch column, _, _ := strings.Cut(lf.Tag.Get("db"), ","); column {
		case "line_id":
			p.lineID = lf.Name
			p.lineIDIndex = lf.Index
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
	read = append(append(append(read, fields.writable...), fields.readOnly...), displays...)
	p.create, p.read, p.refs = reflect.StructOf(create), reflect.StructOf(read), refs
	p.readFields = append(p.readFields, readFieldPath(elem, p.read, p.lineID, "LineID"), readFieldPath(elem, p.read, p.lineNo, "LineNo"))
	for _, rf := range append(append([]reflect.StructField(nil), fields.writable...), fields.readOnly...) {
		p.readFields = append(p.readFields, readFieldPath(elem, p.read, rf.Name, rf.Name))
	}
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

// ofPlatformBase reports whether t has the field f through a struct of the
// platform's core, such as entity.Document.
func ofPlatformBase(t reflect.Type, f reflect.StructField) bool {
	return t.Field(f.Index[0]).Type.PkgPath() == reflect.TypeFor[entity.Document]().PkgPath()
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
	return reflect.ValueOf(model).Elem().FieldByIndex(p.modelIndex)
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

// listRowField builds the wire field of a header property inside <Name>ListRow:
// pointer fields that already omit nil keep their pointer+omitempty contract;
// every other field wraps its type in httpvalue.PresentType with omitzero so
// omitted projection fields disappear while explicit null, false, 0, "" and "0"
// stay intact when included.
func listRowField(f reflect.StructField) reflect.StructField {
	name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
	if f.Type.Kind() == reflect.Pointer && slices.Contains(strings.Split(opts, ","), "omitempty") {
		return reflect.StructField{Name: f.Name, Type: f.Type, Tag: reflect.StructTag(`json:"` + name + `,omitempty"`)}
	}
	return reflect.StructField{Name: f.Name, Type: httpvalue.PresentType(f.Type), Tag: reflect.StructTag(`json:"` + name + `,omitzero"`)}
}

// listRowResponse projects a model onto <Name>ListRow. When included is nil,
// every header field and resolved display is emitted; when non-nil, only the
// mandatory minimum fields plus keys present in included are emitted.
func (s *autoShape) listRowResponse(model any, tables map[string]string, refs postgres.ResolvedRefs, included map[string]bool) any {
	source := reflect.ValueOf(model).Elem()
	capHint := 1 + len(s.minFields)
	if included == nil {
		capHint += len(s.listFields) + len(s.refs)
	} else {
		capHint += len(included)
	}
	out := make(httpvalue.ProjectedObject, 0, capHint)
	var idStr string
	if uid, ok := source.FieldByIndex(s.idIndex).Interface().(id.ID); ok {
		idStr = uid.String()
	} else {
		idStr = fmt.Sprint(source.FieldByIndex(s.idIndex).Interface())
	}
	out = append(out, httpvalue.ProjectedField{Name: "id", Value: idStr})
	for _, field := range s.minFields {
		out = append(out, httpvalue.ProjectedField{Name: field.jsonName, Value: source.FieldByIndex(field.index).Interface()})
	}
	for _, field := range s.listFields {
		if included != nil && !included[field.jsonName] {
			continue
		}
		v, err := source.FieldByIndexErr(field.index)
		if err != nil {
			continue
		}
		if field.omitNil && v.IsNil() {
			continue
		}
		out = append(out, httpvalue.ProjectedField{Name: field.jsonName, Value: v.Interface()})
	}
	out = s.appendListExtensions(model, out, included)
	out = appendListRefDisplays(s.refs, model, source, out, tables, refs, included)
	return out
}

func appendListRefDisplays(list []autoRef, model any, source reflect.Value, out httpvalue.ProjectedObject, tables map[string]string, refs postgres.ResolvedRefs, included map[string]bool) httpvalue.ProjectedObject {
	if refs == nil {
		return out
	}
	for _, ref := range list {
		if included != nil && !included[ref.displayJSON] {
			continue
		}
		var display postgres.RefDisplay
		if ref.typed {
			pair := ref.pair(model, source)
			display = refs.Get(pair.Type, pair.ID)
		} else if target, ok := ref.value(model, source); ok {
			display = refs.Get(tables[ref.key], target)
		}
		if display.ID != "" {
			d := display
			out = append(out, httpvalue.ProjectedField{Name: ref.displayJSON, Value: &d})
		}
	}
	return out
}

// hasRequestedRef reports whether any header reference display is included in
// the requested response field set.
func (s *autoShape) hasRequestedRef(included map[string]bool) bool {
	for _, ref := range s.refs {
		if included[ref.displayJSON] {
			return true
		}
	}
	return false
}

// listRowFieldNames lists every public JSON key declared by shape.listRow.
func (s *autoShape) listRowFieldNames() []string {
	names := make([]string, 0, s.listRow.NumField())
	for i := range s.listRow.NumField() {
		name, _, _ := strings.Cut(s.listRow.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			names = append(names, name)
		}
	}
	return names
}

// collectHeaderRefs registers only the header references whose display is
// needed (all header references when included is nil; only keys in included
// otherwise). Table part references are never collected for list rows.
func (s *autoShape) collectHeaderRefs(resolver *postgres.ReferenceResolver, tables map[string]string, model any, included map[string]bool) []entity.TypedRef {
	var pairs []entity.TypedRef
	source := reflect.ValueOf(model).Elem()
	for _, ref := range s.refs {
		if included != nil && !included[ref.displayJSON] {
			continue
		}
		if ref.typed {
			pair := ref.pair(model, source)
			if !pair.IsZero() {
				pairs = append(pairs, pair)
			}
			continue
		}
		if target, ok := ref.value(model, source); ok {
			resolver.Add(tables[ref.key], target)
		}
	}
	return pairs
}

// autoReadField binds paths independently because the generated DTO is flat
// while the model can promote fields from embedded structures.
type autoReadField struct{ source, destination []int }

func readFieldPath(model, dto reflect.Type, source, destination string) autoReadField {
	from, _ := model.FieldByName(source)
	to, _ := dto.FieldByName(destination)
	return autoReadField{from.Index, to.Index}
}

func copyReadFields(source, destination reflect.Value, fields []autoReadField) {
	for _, field := range fields {
		value, err := source.FieldByIndexErr(field.source)
		if err == nil {
			destination.FieldByIndex(field.destination).Set(value)
		}
	}
}

func bindRefDisplays(refs []autoRef, dto reflect.Type) []autoRef {
	refs = slices.Clone(refs)
	for i := range refs {
		f, _ := dto.FieldByName(refs[i].display)
		refs[i].displayIndex = f.Index
	}
	return refs
}

// Extensions append fields to a copied shape. Bind the destination paths in
// that shape without changing the base or another tenant's registered stack.
func (s *autoShape) bindReadPaths() {
	s.refs = bindRefDisplays(s.refs, s.read)
	for i := range s.parts {
		part := &s.parts[i]
		f, _ := s.read.FieldByName(part.field)
		part.responseIndex = f.Index
		part.refs = bindRefDisplays(part.refs, part.read)
	}
}

// response projects the model onto the response type. tables maps each
// reference key to its table; refs are the displays resolved for the batch,
// nil when the entity has no references.
func (s *autoShape) response(model any, tables map[string]string, refs postgres.ResolvedRefs) any {
	source := reflect.ValueOf(model).Elem()
	out := reflect.New(s.read).Elem()
	if uid, ok := source.FieldByIndex(s.idIndex).Interface().(id.ID); ok {
		out.Field(0).SetString(uid.String())
	} else {
		out.Field(0).SetString(fmt.Sprint(source.FieldByIndex(s.idIndex).Interface()))
	}
	copyReadFields(source, out, s.readFields)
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
			copyReadFields(line, into, part.readFields)
			setRefDisplays(part.refs, model, line, into, tables, refs)
			if len(part.extensions) != 0 {
				part.respondExtensions(model, line.FieldByIndex(part.lineIDIndex).Interface().(id.ID), into)
			}
		}
		out.FieldByIndex(part.responseIndex).Set(projected)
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
			out.FieldByIndex(ref.displayIndex).Set(reflect.ValueOf(&display))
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
