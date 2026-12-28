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
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/extension_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Extensions: an add-on declares fields of its own for a catalog or a
// document of its base or of the platform, and the platform serves them with
// the catalog's items or the document's header.
//
//	type ItemAutomotive struct {
//		Brand             string `db:"brand" json:"brand" meta:"label:Бренд"`
//		NormalizedArticle string `db:"normalized_article" json:"normalizedArticle" meta:"label:Нормализованный артикул,readOnly:true"`
//	}
//
//	reg.RegisterExtension(v1.Extend[item.Item, ItemAutomotive]("automotive", "Автобизнес").
//		OnWrite(func(ctx context.Context, it *item.Item, ext *ItemAutomotive) error { ... }).
//		Search("normalized_article", NormalizeArticle))
//
// The fields are stored in the add-on's table <entity table>__<add-on>
// (cat_items__automotive, doc_customer_orders__automotive), one row per item
// or document, whose id is its id; the add-on's migration creates it, and
// the entity's table is never altered. The platform reads and writes the row
// with the item or the document in its transaction, and the fields are on
// the wire flat, beside the entity's own: the create, update and read
// bodies, the list and its filters and search, the form (in a group named
// after the add-on), a catalog's file import and the field policies all take
// them by their json and column names, so a form, a filter or a file column
// treats them as the entity's fields. An update that omits an extension
// field keeps its stored value. A document's extension is header fields: it
// is written with the header by every save, posting and repost. A json name
// or a column already used by the entity fails the registration, so a base
// that later adds a field of the same name rejects its add-on at startup.

// extensionOwner is an add-on name: it names the extension table.
var extensionOwner = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// extensionSpec is the description of an extension that the registry, the
// catalog's shape and its metadata share.
type extensionSpec struct {
	owner       string // the add-on that declares it
	group       string // the form group of its fields
	target      entity.Definition
	model       reflect.Type // the extension's struct
	fields      []extensionField
	search      *extension_repo.Search
	part        *entity.Part // base part whose lines are extended
	added       *entity.Part // add-on-owned part
	line        autoPart
	targetModel reflect.Type
	massEdit    []string // json names of the fields open for bulk change
	noCopy      bool     // an added part stays out of a copy of the document
}

// extensionField is one field of an extension.
type extensionField struct {
	name, json, column string
	refKey             string
	display            string // Go name of the reference display in the response
	field              reflect.StructField
	readOnly           bool
}

func (f extensionField) typed() bool      { return f.field.Type == reflect.TypeFor[entity.TypedRef]() }
func (f extensionField) hasDisplay() bool { return f.typed() || f.refKey != "" }
func (f extensionField) displayJSON() string {
	if f.typed() {
		return f.json + "Display"
	}
	return strings.TrimSuffix(f.json, "Id")
}

// table is the extension's table: <entity table>__<add-on>.
func (s *extensionSpec) table() string {
	if s.part != nil {
		return s.target.MustPartTable(s.part.Key) + "__" + s.owner
	}
	table := s.target.Table + "__" + s.owner
	if s.added != nil {
		return table + "__" + s.added.Key
	}
	return table
}

// newTable is the storage of the extension's rows.
func (s *extensionSpec) newTable() *extension_repo.Table {
	return extension_repo.NewTable(s.target.Key, s.table(), s.model, s.search, s.targetModel)
}

// contractName prefixes the extension's contracts: ItemAutomotive.
func (s *extensionSpec) contractName() string {
	var b strings.Builder
	b.WriteString(s.target.Name)
	if s.part != nil {
		b.WriteString(s.line.contract + "Line")
	}
	for part := range strings.SplitSeq(s.owner, "_") {
		if part != "" {
			b.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	if s.added != nil {
		b.WriteString(s.line.contract + "Line")
	}
	return b.String()
}

func deriveExtensionSpec(owner, group string, target entity.Definition, model reflect.Type) (*extensionSpec, error) {
	return deriveExtension(owner, group, target, model, nil)
}

func deriveExtension(owner, group string, target entity.Definition, model reflect.Type, linePart *entity.Part) (*extensionSpec, error) {
	if !extensionOwner.MatchString(owner) {
		return nil, fmt.Errorf("add-on name %q must be a lowercase identifier", owner)
	}
	switch target.Kind {
	case entity.CatalogKind, entity.DocumentKind:
	default:
		return nil, fmt.Errorf("%s is neither a catalog nor a document", target.Key)
	}
	for _, part := range target.Parts {
		if linePart == nil && part.Key == owner {
			return nil, fmt.Errorf("the table of the extension %s of %s would be the table of its part %s", owner, target.Key, part.Key)
		}
	}
	if model.Kind() != reflect.Struct {
		return nil, fmt.Errorf("extension %v must be a struct", model)
	}
	s := &extensionSpec{owner: owner, group: group, target: target, model: model, part: linePart}
	names := map[string]string{}
	for i := 0; i < model.NumField(); i++ {
		f := model.Field(i)
		if !declaredTypedRef(f) && containsCompoundReference(f.Type, map[reflect.Type]bool{}) {
			return nil, fmt.Errorf("%s.%s: declare a named TypedRef with refs", target.Name, f.Name)
		}
		if f.Anonymous {
			return nil, fmt.Errorf("extension %v: embedded field %s; declare the fields themselves", model, f.Name)
		}
		if !f.IsExported() {
			continue
		}
		jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		column, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		if jsonName == "" || jsonName == "-" || column == "" || column == "-" {
			return nil, fmt.Errorf("extension %v: field %s needs a db column and a json name", model, f.Name)
		}
		if column == "id" {
			return nil, fmt.Errorf("extension %v: id is the entity's id, not a field", model)
		}
		if entity.SnakeCase(jsonName) != column {
			return nil, fmt.Errorf("extension %v: field %s: column %q must be the json name %q in snake case", model, f.Name, column, jsonName)
		}
		if slices.Contains(strings.Split(f.Tag.Get("binding"), ","), "required") {
			return nil, fmt.Errorf("extension %v: field %s: binding required is not allowed; check required fields in Validate or OnWrite", model, f.Name)
		}
		if calcTag(f) != "" {
			return nil, fmt.Errorf("extension %v: calculated field %s: an extension computes its fields in its OnWrite hook", model, f.Name)
		}
		if linePart != nil && f.Type != reflect.TypeFor[entity.TypedRef]() {
			if !extensionOwner.MatchString(column) {
				return nil, fmt.Errorf("extension %v: column %q must be in snake case", model, column)
			}
			if autoRefKey(f) != "" {
				return nil, fmt.Errorf("extension %v: references are not allowed in line fields (%s)", model, f.Name)
			}
			if err := checkLineExtensionField(f.Type); err != nil {
				return nil, fmt.Errorf("extension %v: field %s: %w", model, f.Name, err)
			}
		}
		if other, taken := names[jsonName]; taken {
			return nil, fmt.Errorf("extension %v: json name %q of %s is already used by %s", model, jsonName, f.Name, other)
		}
		names[jsonName] = f.Name
		field := extensionField{name: f.Name, json: jsonName, column: column, field: f, readOnly: autoReadOnly(f), refKey: autoRefKey(f)}
		if err := field.checkReference(); err != nil {
			return nil, fmt.Errorf("extension %v: field %s: %w", model, f.Name, err)
		}
		if field.hasDisplay() {
			displayJSON := field.displayJSON()
			if other, taken := names[displayJSON]; taken {
				return nil, fmt.Errorf("extension %v: reference display %q of %s is already used by %s", model, displayJSON, f.Name, other)
			}
			names[displayJSON] = f.Name
			field.display = f.Name + "_Display"
			for {
				if _, taken := model.FieldByName(field.display); !taken {
					break
				}
				field.display += "_"
			}
		}
		s.fields = append(s.fields, field)
	}
	if len(s.fields) == 0 {
		return nil, fmt.Errorf("extension %v declares no fields", model)
	}
	return s, nil
}

func (f extensionField) checkReference() error {
	isPointer := f.field.Type == reflect.TypeFor[*id.ID]()
	if f.refKey == "" {
		if isPointer || f.field.Type == reflect.TypeFor[id.ID]() {
			return fmt.Errorf("an ID field must declare meta:\"ref:<catalog>\"")
		}
		return nil
	}
	if !isPointer {
		return fmt.Errorf("a reference must use *id.ID")
	}
	if !strings.HasSuffix(f.json, "Id") || f.json == "Id" {
		return fmt.Errorf("a reference json name must end in Id and have a prefix")
	}
	return nil
}

// checkTarget refuses an extension whose json names or columns the
// entity's shape already uses.
func (s *extensionSpec) checkTarget(shape *autoShape) error {
	jsonNames, columns := map[string]bool{}, map[string]bool{"id": true}
	for _, t := range []reflect.Type{shape.read, shape.create, shape.update} {
		for i := 0; i < t.NumField(); i++ {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			jsonNames[name] = true
		}
	}
	for _, f := range reflect.VisibleFields(shape.model) {
		column, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		columns[column] = true
	}
	for _, f := range s.fields {
		if jsonNames[f.json] {
			return fmt.Errorf("extension %s of %s: json name %q is already a field of the %s", s.owner, s.target.Key, f.json, s.target.Kind)
		}
		if columns[f.column] {
			return fmt.Errorf("extension %s of %s: column %q is already a column of the %s", s.owner, s.target.Key, f.column, s.target.Kind)
		}
		if f.hasDisplay() && jsonNames[f.displayJSON()] {
			return fmt.Errorf("extension %s of %s: reference display %q is already a field of the %s", s.owner, s.target.Key, f.displayJSON(), s.target.Kind)
		}
	}
	return nil
}

// valueOf is the extension's value on model, a new zero one when it has
// none and create is set; invalid when it has none.
func (s *extensionSpec) valueOf(model any, create bool) reflect.Value {
	extensible, ok := model.(entity.Extensible)
	if !ok {
		return reflect.Value{}
	}
	values := extensible.ExtensionValues()
	if found := values.Find(reflect.PointerTo(s.model)); found != nil {
		return reflect.ValueOf(found).Elem()
	}
	if !create {
		return reflect.Value{}
	}
	value := reflect.New(s.model)
	values.Put(value.Interface())
	return value.Elem()
}

// metadataFields are the extension's fields in the entity's metadata, in
// the add-on's form group. They have no column of the entity's table, so
// reports and authorized reads, which select the entity's columns, leave
// them out; the entity's routes serve them.
func (s *extensionSpec) metadataFields() []metadata.FieldDef {
	kind := metadata.TypeCatalog
	if s.target.Kind == entity.DocumentKind {
		kind = metadata.TypeDocument
	}
	inspected := metadata.Inspect(reflect.New(s.model).Elem().Interface(), s.model.Name(), kind)
	fields := make([]metadata.FieldDef, 0, len(inspected.Fields))
	for _, f := range inspected.Fields {
		f.Extension = &metadata.ExtensionColumn{Model: s.model, Table: s.table(), Column: f.DBColumn}
		f.DBColumn = ""
		if f.Group == "" {
			f.Group = s.group
		}
		fields = append(fields, f)
	}
	return fields
}

// requestType is the extension's part of a create or update body: every
// writable field optional, so an update that omits one keeps it.
func (s *extensionSpec) requestType(wire func(string) string) reflect.Type {
	var fields []reflect.StructField
	for _, f := range s.fields {
		if f.readOnly {
			continue
		}
		tag := `json:"` + f.json + `,omitempty"`
		if b := f.field.Tag.Get("binding"); b != "" {
			tag += ` binding:"` + b + `"`
		}
		t := optional(f.field.Type)
		if s.part != nil {
			t = httpvalue.OptionalType(f.field.Type)
		} else if f.typed() {
			t = reflect.TypeFor[httpvalue.Optional[entity.TypedRef]]()
		} else if f.refKey != "" {
			t = reflect.TypeFor[httpvalue.OptionalID]()
		}
		fields = append(fields, reflect.StructField{Name: wire(f.name), Type: t, Tag: reflect.StructTag(tag)})
	}
	return reflect.StructOf(fields)
}

// responseType is the extension's part of a response: every field.
func (s *extensionSpec) responseType(wire func(string) string) reflect.Type {
	fields := make([]reflect.StructField, 0, len(s.fields))
	for _, f := range s.fields {
		tag := `json:"` + f.json
		if f.hasDisplay() {
			if !f.typed() {
				tag += ",omitempty"
			}
			fields = append(fields, reflect.StructField{
				Name: wire(f.display),
				Type: reflect.TypeFor[*postgres.RefDisplay](),
				Tag:  reflect.StructTag(`json:"` + f.displayJSON() + `,omitempty"`),
			})
		} else if _, options, ok := strings.Cut(f.field.Tag.Get("json"), ","); ok {
			tag += "," + options
		}
		fields = append(fields, reflect.StructField{Name: wire(f.name), Type: f.field.Type, Tag: reflect.StructTag(tag + `"`)})
	}
	return reflect.StructOf(fields)
}

// listRowType is the extension's part of a <Name>ListRow: every header field
// made projection-optional using listRowField, plus reference displays.
func (s *extensionSpec) listRowType(wire func(string) string) reflect.Type {
	fields := make([]reflect.StructField, 0, len(s.fields))
	for _, f := range s.fields {
		tag := `json:"` + f.json
		if f.hasDisplay() {
			if !f.typed() {
				tag += ",omitempty"
			}
			fields = append(fields, reflect.StructField{
				Name: wire(f.display),
				Type: reflect.TypeFor[*postgres.RefDisplay](),
				Tag:  reflect.StructTag(`json:"` + f.displayJSON() + `,omitempty"`),
			})
		} else if _, options, ok := strings.Cut(f.field.Tag.Get("json"), ","); ok {
			tag += "," + options
		}
		fields = append(fields, listRowField(reflect.StructField{Name: wire(f.name), Type: f.field.Type, Tag: reflect.StructTag(tag + `"`)}))
	}
	return reflect.StructOf(fields)
}

// optional is the request type of a field: a pointer, nil when omitted.
func optional(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		return t
	}
	return reflect.PointerTo(t)
}

func ownName(name string) string { return name }

// HTTPContracts of an extension are its parts of the entity's create,
// update and read bodies, <Entity><AddOn>Request and Response, and the
// entity's routes they extend (a document's repost too): the add-on's
// frontend route table merges them into the base's (registerHTTPRoutes).
func (s *extensionSpec) HTTPContracts() spec.Bundle {
	name := s.contractName()
	request, response, listRow := name+"Request", name+"Response", name+"ListRow"
	bundle := spec.Bundle{Contracts: []spec.Contract{
		{Name: request, Type: s.requestType(ownName), Direction: spec.Input},
		{Name: response, Type: s.responseType(ownName), Direction: spec.Output},
		{Name: listRow, Type: s.listRowType(ownName), Direction: spec.Output},
	}}
	base := "/" + string(s.target.Kind) + "/" + s.target.Route
	bundle.Routes = append(bundle.Routes,
		spec.RouteContract{Scope: "api", Method: "GET", Path: base, ResponseItem: listRow, Extends: true},
		spec.RouteContract{Scope: "api", Method: "GET", Path: base + "/:id", Response: response, Extends: true},
		spec.RouteContract{Scope: "api", Method: "POST", Path: base, Request: request, Response: response, Extends: true},
		spec.RouteContract{Scope: "api", Method: "PUT", Path: base + "/:id", Request: request, Response: response, Extends: true},
	)
	if s.target.Kind == entity.DocumentKind {
		bundle.Routes = append(bundle.Routes,
			spec.RouteContract{Scope: "api", Method: "PUT", Path: base + "/:id/repost", Request: request, Response: response, Extends: true})
	}
	return bundle
}

// ExtensionRegistration is an add-on declaration accepted by
// FactoryRegistry.RegisterExtension.
type ExtensionRegistration interface {
	spec.Provider
	extension() *extensionSpec
}

// extensibleModel is satisfied by *T for a catalog or a document model T.
type extensibleModel[T any] interface {
	*T
	entity.Extensible
	GetID() id.ID
}

// extensionHooks installs the checks and hooks of an extension on the hook
// registry of its entity's service; the entity's registration wraps the
// service's repository (catalog_repo or document_repo.ExtendedRepository).
type extensionHooks[PT any] interface {
	installHooks(hooks *domain.HookRegistry[PT], table *extension_repo.Table)
}

// Extension declares fields of the add-on owner for the catalog or the
// document of model T: the exported fields of E with a db column and a json
// name (meta labels, readOnly and binding rules as on a model). See the
// package comment above.
type Extension[T entity.DefinitionProvider, E any, PT extensibleModel[T]] struct {
	spec    *extensionSpec
	onWrite []func(context.Context, PT, *E) error
	on      []transactionHook[PT]
}

type transactionHook[PT any] struct {
	event domain.HookEvent
	fn    func(context.Context, PT) error
}

// Extend declares the add-on owner's extension E of the catalog or the
// document of model T; its fields are shown in the form group named group.
func Extend[T entity.DefinitionProvider, E any, PT extensibleModel[T]](owner, group string) *Extension[T, E, PT] {
	var zero T
	s, err := deriveExtensionSpec(owner, group, zero.EntityDefinition(), reflect.TypeFor[E]())
	if err != nil {
		panic(fmt.Sprintf("extension of %v: %v", reflect.TypeFor[T](), err))
	}
	s.targetModel = reflect.TypeFor[T]()
	return &Extension[T, E, PT]{spec: s}
}

// OnWrite runs fn before every save of an item or a document, in its
// transaction, after the base's own hooks and after the extension is
// validated: fn computes the extension's server-owned fields
// (meta:"readOnly:true") from the item or the document. A document runs it
// when it is created or edited, posted with the save or reposted after an
// edit; posting or unposting a saved document does not change it.
func (x *Extension[T, E, PT]) OnWrite(fn func(ctx context.Context, item PT, ext *E) error) *Extension[T, E, PT] {
	x.onWrite = append(x.onWrite, fn)
	return x
}

// On runs fn in the transaction of a Transaction* event of the item or the
// document, after the base's own hooks: the row, its extensions and its parts
// are written, and a document is locked until the commit. fn keeps the add-on's
// own data in step with the object. The Before* events belong to OnWrite.
func (x *Extension[T, E, PT]) On(event domain.HookEvent, fn func(ctx context.Context, item PT) error) *Extension[T, E, PT] {
	if !strings.HasPrefix(string(event), "transaction_") {
		panic(fmt.Sprintf("extension %v: %q is not a transaction event", x.spec.model, event))
	}
	x.on = append(x.on, transactionHook[PT]{event, fn})
	return x
}

// Search makes the list search of the catalog or the document also find an
// item or a document whose column starts with the query, normalized by
// normalize as the column's values are (nil keeps the query as typed). The
// column should be indexed.
func (x *Extension[T, E, PT]) Search(column string, normalize func(string) string) *Extension[T, E, PT] {
	found := false
	for _, f := range x.spec.fields {
		found = found || f.column == column
	}
	if !found {
		panic(fmt.Sprintf("extension %v: search column %q is not one of its columns", x.spec.model, column))
	}
	x.spec.search = &extension_repo.Search{Column: column, Normalize: normalize}
	return x
}

// Of is the extension's value on an item or a document, a zero one added
// when it has none.
func (x *Extension[T, E, PT]) Of(item PT) *E {
	return x.spec.valueOf(any(item), true).Addr().Interface().(*E)
}

// Read returns the extension's value or its zero value without adding a slot.
func (x *Extension[T, E, PT]) Read(item PT) E {
	value := x.spec.valueOf(item, false)
	if value.IsValid() {
		return security.ProjectForRead(value.Interface().(E), nil)
	}
	var zero E
	return zero
}

// Table is the extension's table, <entity table>__<add-on>.
func (x *Extension[T, E, PT]) Table() string { return x.spec.table() }

func (x *Extension[T, E, PT]) extension() *extensionSpec { return x.spec }

func (x *Extension[T, E, PT]) HTTPContracts() spec.Bundle { return x.spec.HTTPContracts() }

// installHooks runs the extension's checks and hooks before every write:
// the field policies of its fields, its Validate and its OnWrite hooks.
func (x *Extension[T, E, PT]) installHooks(hooks *domain.HookRegistry[PT], table *extension_repo.Table) {
	entityName := x.spec.target.Key
	hooks.OnBeforeCreate(func(ctx context.Context, item PT) error {
		return x.beforeWrite(ctx, entityName, item, reflect.Value{})
	})
	hooks.OnBeforeUpdate(func(ctx context.Context, item PT) error {
		stored, err := table.Stored(ctx, item.GetID())
		if err != nil {
			return err
		}
		return x.beforeWrite(ctx, entityName, item, reflect.ValueOf(stored).Elem())
	})
	for _, h := range x.on {
		hooks.On(h.event, h.fn)
	}
}

func (x *Extension[T, E, PT]) beforeWrite(ctx context.Context, entityName string, item PT, stored reflect.Value) error {
	value := x.spec.valueOf(item, false)
	if !value.IsValid() {
		value = x.spec.valueOf(item, true)
		if stored.IsValid() {
			value.Set(stored)
		}
	}
	if err := checkExtensionWrite(ctx, entityName, x.spec, value, stored); err != nil {
		return err
	}
	ext := value.Addr().Interface().(*E)
	if validatable, ok := any(ext).(entity.Validatable); ok {
		if err := validatable.Validate(ctx); err != nil {
			if apperror.IsAppError(err) {
				return err
			}
			return apperror.NewValidation("extension validation failed").WithCause(err)
		}
	}
	for _, fn := range x.onWrite {
		if err := fn(ctx, item, ext); err != nil {
			return err
		}
	}
	return nil
}

// checkExtensionWrite applies the write field policy to the extension's
// writable fields, as the platform does to the entity's own: a new item or
// document may not fill a field the editor may not write; an edit may not
// change one, and a field the editor can neither read nor write, which the
// masked form sent back empty, keeps its stored value. stored is invalid for
// a new item or document.
func checkExtensionWrite(ctx context.Context, entityName string, s *extensionSpec, value, stored reflect.Value) error {
	write := security.GetFieldPolicy(ctx, entityName, "write")
	if write == nil {
		return nil
	}
	read := security.GetFieldPolicy(ctx, entityName, "read")
	for _, f := range s.fields {
		if f.readOnly || write.IsFieldAllowed(f.column) {
			continue
		}
		current := value.FieldByName(f.name)
		if !stored.IsValid() {
			if !current.IsZero() {
				return apperror.NewForbidden(fmt.Sprintf("field '%s' is read-only", f.column)).WithDetail("field", f.column)
			}
			continue
		}
		previous := stored.FieldByName(f.name)
		if read != nil && !read.IsFieldAllowed(f.column) && current.IsZero() {
			current.Set(previous)
			continue
		}
		if !reflect.DeepEqual(current.Interface(), previous.Interface()) {
			return apperror.NewForbidden(fmt.Sprintf("field '%s' is read-only", f.column)).WithDetail("field", f.column)
		}
	}
	return nil
}

// maskExtensions zeroes, in read projections, the extension fields the
// reader's field policy hides.
func maskExtensions[PT any](ctx context.Context, entityName string, specs []*extensionSpec, items []PT) {
	policy := security.GetFieldPolicy(ctx, entityName, "read")
	if policy == nil {
		return
	}
	for _, s := range specs {
		for _, item := range items {
			if s.added != nil {
				s.maskAddedLines(policy, item)
				continue
			}
			if s.part != nil {
				s.maskLines(policy, any(item).(entity.Extensible))
				continue
			}
			value := s.valueOf(any(item), false)
			if !value.IsValid() {
				continue
			}
			for _, f := range s.fields {
				if !policy.IsFieldAllowed(f.column) {
					value.FieldByName(f.name).SetZero()
				}
			}
		}
	}
}

// RegisterExtension adds an add-on's entity extension or movement source.
// Extend, ExtendPart and AddPart may precede their entity registration.
// AddMovements requires the target Document and the registers named in
// Sources to be registered before the source.
func (r *FactoryRegistry) RegisterExtension(ext ExtensionRegistration) {
	if source, ok := ext.(movementDeclaration); ok {
		r.addMovementSource(source)
		return
	}
	s := ext.extension()
	for _, existing := range r.extensions {
		other := existing.extension()
		if s.part != nil && other.part != nil && other.model == s.model &&
			(other.target.Key != s.target.Key || other.part.Key != s.part.Key) {
			panic(fmt.Sprintf("line extension type %v is already used for %s.%s", s.model, other.target.Key, other.part.Key))
		}
		if s.added != nil && other.added != nil && s.model == other.model {
			panic(fmt.Sprintf("add-on line type %v is already used for %s.%s", s.model, other.target.Key, other.added.Field))
		}
		if other.target.Key == s.target.Key && s.target.Kind == entity.DocumentKind && s.table() == other.table() &&
			(s.added != nil || other.added != nil || partKey(s) != partKey(other)) {
			panic(fmt.Sprintf("document %s: table %q is already used by another extension", s.target.Key, s.table()))
		}
		if s.added != nil || other.added != nil {
			if other.target.Key == s.target.Key {
				if s.added != nil {
					s.checkAddedOverlap(other)
				} else {
					other.checkAddedOverlap(s)
				}
			}
			continue
		}
		if other.target.Key != s.target.Key || partKey(other) != partKey(s) {
			continue
		}
		if other.owner == s.owner || other.model == s.model {
			panic(fmt.Sprintf("duplicate extension %s of %s", s.owner, s.target.Key))
		}
		for _, f := range s.fields {
			for _, g := range other.fields {
				if f.json == g.json || f.column == g.column {
					panic(fmt.Sprintf("extension %s of %s: field %s is already declared by %s", s.owner, s.target.Key, f.json, other.owner))
				}
				switch {
				case f.hasDisplay() && (f.displayJSON() == g.json || g.hasDisplay() && f.displayJSON() == g.displayJSON()):
					panic(fmt.Sprintf("extension %s of %s: reference display %q is already declared by %s", s.owner, s.target.Key, f.displayJSON(), other.owner))
				case g.hasDisplay() && f.json == g.displayJSON():
					panic(fmt.Sprintf("extension %s of %s: field %q is a reference display of %s", s.owner, s.target.Key, f.json, other.owner))
				}
			}
		}
	}
	r.extensions = append(r.extensions, ext)
}

// Extensions returns the registered extensions.
func (r *FactoryRegistry) Extensions() []ExtensionRegistration { return slices.Clone(r.extensions) }

// extensionsOf are the extensions of the entity key.
func (r *FactoryRegistry) extensionsOf(key string) []ExtensionRegistration {
	var result []ExtensionRegistration
	for _, ext := range r.extensions {
		if ext.extension().target.Key == key {
			result = append(result, ext)
		}
	}
	return result
}

// checkExtensionTargets refuses an extension whose catalog or document is
// not registered or not declared with Catalog or Document.
func (r *FactoryRegistry) checkExtensionTargets() {
	for _, ext := range r.extensions {
		s := ext.extension()
		var targets []entity.DefinitionProvider
		if s.target.Kind == entity.DocumentKind {
			for _, d := range r.documents {
				targets = append(targets, d)
			}
		} else {
			for _, c := range r.catalogs {
				targets = append(targets, c)
			}
		}
		found := false
		for _, target := range targets {
			if target.EntityDefinition().Key != s.target.Key {
				continue
			}
			declared, ok := target.(extensibleEntity)
			if !ok {
				panic(fmt.Sprintf("extension %s of %s: the %s is not declared with %s", s.owner, s.target.Key, s.target.Kind, declaredWith(s.target.Kind)))
			}
			if s.added != nil {
				declared.extensionSpecs() // validate after base and add-on registrations are present
			}
			found = true
		}
		if !found {
			panic(fmt.Sprintf("extension %s of %s: the %s is not registered", s.owner, s.target.Key, s.target.Kind))
		}
	}
}

func declaredWith(kind entity.Kind) string {
	if kind == entity.DocumentKind {
		return "Document"
	}
	return "Catalog"
}

// extensibleEntity is a declared catalog or document: it serves the
// extensions registered for it.
type extensibleEntity interface {
	extensionSpecs() []*extensionSpec
}

// listProjectionEntity is an entity registration whose GET /list serves
// <Name>ListRow and supports the ?fields=... projection parameter.
type listProjectionEntity interface {
	listRowFields() []string
}

// extensionSpecsOf are the extensions of the entity key, checked against
// the entity's shape.
func (a *autoRegistry) extensionSpecsOf(key string, base *autoShape) []*extensionSpec {
	if a.registry == nil {
		return nil
	}
	var specs []*extensionSpec
	for _, ext := range a.registry.extensionsOf(key) {
		s := ext.extension()
		var err error
		if s.added != nil {
			if s.targetModel != base.model {
				err = fmt.Errorf("add-on part is not declared for the document model %v", base.model)
			} else {
				err = s.checkAddedTarget(a, base)
			}
		} else if s.part == nil {
			err = s.checkTarget(base)
		} else if s.targetModel != base.model {
			err = fmt.Errorf("extension %s of %s is not declared for its model %v", s.owner, key, base.model)
		}
		if err != nil {
			if s.added != nil {
				panic(fmt.Sprintf("add-on part %s.%s of %s: %v", s.owner, s.added.Key, key, err))
			}
			panic(err.Error())
		}
		specs = append(specs, s)
	}
	return specs
}

// extensionSpecs are the extensions of the catalog, checked against its shape.
func (r *AutoCatalog[T, PT]) extensionSpecs() []*extensionSpec {
	return r.extensionSpecsOf(r.EntityDefinition().Key, autoShapeFor[T]())
}

func (r *AutoCatalog[T, PT]) listRowFields() []string {
	return extendAutoShape(autoShapeFor[T](), r.extensionSpecs()).listRowFieldNames()
}

// extensionSpecs are the extensions of the document, checked against its shape.
func (r *AutoDocument[T, PT]) extensionSpecs() []*extensionSpec {
	return r.extensionSpecsOf(r.EntityDefinition().Key, autoShapeFor[T]())
}

func (r *AutoDocument[T, PT]) listRowFields() []string {
	return extendAutoShape(autoShapeFor[T](), r.extensionSpecs()).listRowFieldNames()
}

// appendExtensionMetadata adds the fields of the entity's extensions to its
// metadata, and marks declarative list-projection entities.
func appendExtensionMetadata(def *metadata.EntityDef, factory any) {
	if lp, ok := factory.(listProjectionEntity); ok {
		def.ListProjection = true
		def.ListFields = lp.listRowFields()
	}
	extensible, ok := factory.(extensibleEntity)
	if !ok {
		return
	}
	for _, s := range extensible.extensionSpecs() {
		if s.added != nil {
			def.TableParts = append(def.TableParts, s.addedMetadata())
			continue
		}
		if s.part == nil {
			def.Fields = append(def.Fields, s.metadataFields()...)
			continue
		}
		for i := range def.TableParts {
			part := &def.TableParts[i]
			if part.Name == s.part.Field {
				part.Columns = append(part.Columns, s.metadataFields()...)
			}
		}
	}
}

// autoExtension is an extension's part of an entity's shape: its fields go
// into the merged request and response types under wire names of their own,
// ExtN_<field>, so they never clash with the catalog's Go field names.
type autoExtension struct {
	spec  *extensionSpec
	index int
}

func (e autoExtension) wire(name string) string { return fmt.Sprintf("Ext%d_%s", e.index, name) }

// extendAutoShape is the shape of a catalog or a document with its
// extensions: its request and response types with the extensions' fields
// added.
func extendAutoShape(base *autoShape, specs []*extensionSpec) *autoShape {
	if len(specs) == 0 {
		return base
	}
	shape := *base
	shape.parts = slices.Clone(base.parts)
	create, update, read, listRow := fieldsOf(base.create), fieldsOf(base.update), fieldsOf(base.read), fieldsOf(base.listRow)
	shape.extensions = nil
	shape.refs = slices.Clone(base.refs)
	for i, s := range specs {
		ext := autoExtension{spec: s, index: i}
		if s.added != nil {
			part := s.line
			part.field = ext.wire("Part")
			shape.parts = append(shape.parts, part)
			request, response := part.wireFields(s.added.Field)
			create = append(create, request)
			update = append(update, request)
			read = append(read, response)
			continue
		}
		if s.part != nil {
			shape.extendPart(ext)
			continue
		}
		shape.extensions = append(shape.extensions, ext)
		request := fieldsOf(s.requestType(ext.wire))
		create = append(create, request...)
		update = append(update, request...)
		read = append(read, fieldsOf(s.responseType(ext.wire))...)
		listRow = append(listRow, fieldsOf(s.listRowType(ext.wire))...)
		for _, f := range s.fields {
			if f.hasDisplay() {
				shape.refs = append(shape.refs, autoRef{
					field: f.name, jsonName: f.json, typed: f.typed(), display: ext.wire(f.display), displayJSON: f.displayJSON(), key: f.refKey, extension: s, index: f.field.Index,
				})
			}
		}
	}
	for _, part := range shape.parts {
		if len(part.extensions) == 0 {
			continue
		}
		setPartType(create, part.field, part.create)
		setPartType(update, part.field, part.create)
		setPartType(read, part.field, part.read)
	}
	shape.create, shape.update, shape.read, shape.listRow = reflect.StructOf(create), reflect.StructOf(update), reflect.StructOf(read), reflect.StructOf(listRow)
	shape.bindReadPaths()
	return &shape
}

// applyExtensions copies the extension fields of a request onto the model;
// an omitted field keeps the model's value.
func (s *autoShape) applyExtensions(request reflect.Value, model any) {
	for _, ext := range s.extensions {
		value := ext.spec.valueOf(model, true)
		for _, f := range ext.spec.fields {
			if f.readOnly {
				continue
			}
			in := request.FieldByName(ext.wire(f.name))
			if !in.IsValid() {
				continue
			}
			if applyReference(value.FieldByName(f.name), in) || in.IsNil() {
				continue
			}
			if in.Type() == f.field.Type {
				value.FieldByName(f.name).Set(in)
			} else {
				value.FieldByName(f.name).Set(in.Elem())
			}
		}
	}
}

// respondExtensions copies the model's extension fields onto a response; a
// model without an extension value shows its zero value.
func (s *autoShape) respondExtensions(model any, out reflect.Value) {
	for _, ext := range s.extensions {
		value := ext.spec.valueOf(model, false)
		if !value.IsValid() {
			continue
		}
		for _, f := range ext.spec.fields {
			out.FieldByName(ext.wire(f.name)).Set(value.FieldByName(f.name))
		}
	}
}

// respondListExtensions copies included extension fields onto a <Name>ListRow.
// A model without a stored extension row still shows its zero value for every
// included extension field, matching the full authorized response.
func (s *autoShape) appendListExtensions(model any, out httpvalue.ProjectedObject, included map[string]bool) httpvalue.ProjectedObject {
	for _, ext := range s.extensions {
		value := ext.spec.valueOf(model, false)
		var zero reflect.Value
		for _, f := range ext.spec.fields {
			if included != nil && !included[f.json] {
				continue
			}
			var src reflect.Value
			if value.IsValid() {
				src = value.FieldByName(f.name)
			} else {
				if !zero.IsValid() {
					zero = reflect.Zero(ext.spec.model)
				}
				src = zero.FieldByName(f.name)
			}
			_, opts, _ := strings.Cut(f.field.Tag.Get("json"), ",")
			if f.field.Type.Kind() == reflect.Pointer && slices.Contains(strings.Split(opts, ","), "omitempty") && src.IsNil() {
				continue
			}
			out = append(out, httpvalue.ProjectedField{Name: f.json, Value: src.Interface()})
		}
	}
	return out
}

// extensionHooksOf are the hooks of the extensions of the entity key, whose
// model is *T.
func extensionHooksOf[PT any](a *autoRegistry, key string) []extensionHooks[PT] {
	if a.registry == nil {
		return nil
	}
	var result []extensionHooks[PT]
	for _, ext := range a.registry.extensionsOf(key) {
		if ext.extension().part != nil || ext.extension().added != nil {
			continue
		}
		hooks, ok := ext.(extensionHooks[PT])
		if !ok {
			panic(fmt.Sprintf("extension %s of %s is not declared for its model %v", ext.extension().owner, key, reflect.TypeFor[PT]()))
		}
		result = append(result, hooks)
	}
	return result
}

// installExtensions stores the catalog's extensions with its items and runs
// their checks and hooks before every write.
func (r *AutoCatalog[T, PT]) installExtensions(service *domain.CatalogService[PT]) {
	key := r.EntityDefinition().Key
	for _, hooks := range extensionHooksOf[PT](&r.autoRegistry, key) {
		table := hooks.(ExtensionRegistration).extension().newTable()
		service.WrapRepository(func(inner domain.CatalogRepository[PT]) domain.CatalogRepository[PT] {
			return catalog_repo.NewExtendedRepository(inner, table)
		})
		hooks.installHooks(service.Hooks(), table)
	}
}

// installExtensions stores the document's extensions with its header and
// runs their checks and hooks before every save.
func (r *AutoDocument[T, PT]) installExtensions(service *domain.BaseDocumentService[PT]) {
	key := r.EntityDefinition().Key
	for _, hooks := range extensionHooksOf[PT](&r.autoRegistry, key) {
		table := hooks.(ExtensionRegistration).extension().newTable()
		service.WrapRepository(func(inner domain.DocumentRepository[PT]) domain.DocumentRepository[PT] {
			return document_repo.NewExtendedRepository(inner, table)
		})
		hooks.installHooks(service.GetHooks(), table)
	}
}

// maskedExtensionMappers wraps the reference mappers of an entity with
// extensions: the read projections lose the extension fields the reader's
// field policy hides before references resolve and the response is built.
func maskedExtensionMappers[PT any](entityName string, specs []*extensionSpec, shape *autoShape, tables map[string]string,
	resolve func(context.Context, ...PT) (any, error), mapWithRefs func(PT, any) any) (func(context.Context, ...PT) (any, error), func(PT, any) any) {
	if len(specs) == 0 {
		return resolve, mapWithRefs
	}
	masked := func(ctx context.Context, items ...PT) (any, error) {
		maskExtensions(ctx, entityName, specs, items)
		if resolve == nil {
			return noRefs{}, nil
		}
		return resolve(ctx, items...)
	}
	if mapWithRefs == nil {
		mapWithRefs = func(model PT, _ any) any { return shape.response(model, tables, nil) }
	}
	return masked, mapWithRefs
}

// noRefs is the reference bag of an entity without references: the masking
// of its extensions still runs before its responses are built.
type noRefs struct{}

func fieldsOf(t reflect.Type) []reflect.StructField {
	fields := make([]reflect.StructField, t.NumField())
	for i := range fields {
		fields[i] = t.Field(i)
	}
	return fields
}
