package metadata

import (
	"reflect"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

// EntityType defines the category of the entity.
type EntityType string

const (
	TypeCatalog    EntityType = "catalog"
	TypeDocument   EntityType = "document"
	TypeRegister   EntityType = "register"
	TypeProcessing EntityType = "processing"
	// TypeSettings is a declared group of settings: a form without records.
	TypeSettings EntityType = "settings"
)

// RegisterKind tells the two kinds of registers apart.
type RegisterKind string

const (
	// KindAccumulation is a register of movements that add up to balances or
	// turnovers.
	KindAccumulation RegisterKind = "accumulation"
	// KindInformation is a register of records found by their dimensions:
	// prices, rates, a history of states.
	KindInformation RegisterKind = "information"
)

// FieldWidget names a dedicated form input for a field.
type FieldWidget string

// WidgetColor shows an enum of palette colours as swatches.
const WidgetColor FieldWidget = "color"

// FieldType defines the data type of a field.
type FieldType string

const (
	TypeString    FieldType = "string"
	TypeText      FieldType = "text"    // multiline text
	TypeInteger   FieldType = "integer" // simplified to "integer" (JSON "number" usually)
	TypeNumber    FieldType = "number"  // float/decimal
	TypeDecimal   FieldType = "decimal" // high-precision decimal
	TypeBoolean   FieldType = "boolean"
	TypeDate      FieldType = "date"
	TypeDatetime  FieldType = "datetime"
	TypeReference FieldType = "reference"
	TypeID        FieldType = "id"        // technical identifier: a UUID that names no catalog or document
	TypeTypedRef  FieldType = "typed_ref" // polymorphic reference (document_type + document_id)
	TypeEnum      FieldType = "enum"
	TypeMoney     FieldType = "money"
	TypeJSON      FieldType = "json" // arbitrary JSON
	TypeFile      FieldType = "file" // temporary file in the parameters of a processing
)

// Presentation holds the human-readable display names for an entity.
// Used by frontend to render titles, buttons, breadcrumbs, etc.
type Presentation struct {
	Singular string `json:"singular"`           // e.g. "Counterparty"
	Plural   string `json:"plural"`             // e.g. "Counterparties"
	NewLabel string `json:"new,omitempty"`      // e.g. "New Counterparty"
	Genitive string `json:"genitive,omitempty"` // e.g. "counterparty" (for delete confirmations)
	// GenitivePlural names what is missing: "Здесь пока нет расходных накладных".
	GenitivePlural string `json:"genitivePlural,omitempty"`
	// Description says in a sentence or two what the objects are and what they
	// are for. The list shows it while it has no records.
	Description string `json:"description,omitempty"`
}

// ListViewDef is a view of a list the configuration ships: a name and the
// conditions by field (its JSON name).
type ListViewDef struct {
	Key     string // permanent: the browser remembers the chosen view by it
	Name    string
	Filters map[string]ListViewFilter
}

// ListViewFilter is one condition. Operator is "eq", "neq", or "in", "nin"
// with a list as Value.
type ListViewFilter struct {
	Operator string `json:"operator"`
	Value    any    `json:"value"`
}

// DocumentCapabilities describes which generic document operations are
// available for an entity. A document can be metadata-driven without exposing
// the full CRUD/posting surface.
type DocumentCapabilities struct {
	List                bool `json:"list"`
	Read                bool `json:"read"`
	Create              bool `json:"create"`
	Update              bool `json:"update"`
	Delete              bool `json:"delete"`
	SetDeletionMark     bool `json:"setDeletionMark"`
	Post                bool `json:"post"`
	Unpost              bool `json:"unpost"`
	Repost              bool `json:"repost"`
	Copy                bool `json:"copy"`
	BatchAction         bool `json:"batchAction"`
	BatchActionByFilter bool `json:"batchActionByFilter"`
	ExportList          bool `json:"exportList"`
	PrintForms          bool `json:"printForms"`
	RelatedDocuments    bool `json:"relatedDocuments"`
	Movements           bool `json:"movements"`
}

// EntityActionScope tells generic consumers whether an action belongs to an
// individual item or to the whole collection.
type EntityActionScope string

const (
	EntityActionScopeItem       EntityActionScope = "item"
	EntityActionScopeCollection EntityActionScope = "collection"
)

// EntityActionUI contains explicit generic UI placements. Omitted/false values
// mean the action is discoverable in metadata but not rendered automatically.
type EntityActionUI struct {
	FormToolbar bool `json:"formToolbar,omitzero"`
}

// EntityActionInput describes supported typed command inputs, not arbitrary
// client-generated payloads. reasonedDecision sends only {version, reason}.
type EntityActionInput struct {
	Kind           string   `json:"kind"`
	SummaryFields  []string `json:"summaryFields,omitempty"`
	ReasonMaxBytes int      `json:"reasonMaxBytes"`
}

// EntityActionDef describes an explicit custom operation in the same contract
// as standard document capabilities.
type EntityActionDef struct {
	Key           string             `json:"key"`
	Label         string             `json:"label"`
	Method        string             `json:"method"`
	Path          string             `json:"path"`
	Scope         EntityActionScope  `json:"scope"`
	Permission    string             `json:"permission,omitempty"`
	Idempotent    bool               `json:"idempotent,omitzero"`
	Destructive   bool               `json:"destructive,omitzero"`
	AllowedStates []string           `json:"allowedStates,omitempty"`
	UI            *EntityActionUI    `json:"ui,omitempty"`
	Input         *EntityActionInput `json:"input,omitempty"`
}

// CreateBasedOnDef is a document that can be filled from this one: its key,
// the action's label, its route and the permission creating it needs. The
// draft is GET /document/<routePrefix>/based-on/<this key>/:id.
type CreateBasedOnDef struct {
	Option      string `json:"option,omitempty"`
	Target      string `json:"target"`
	Label       string `json:"label"`
	RoutePrefix string `json:"routePrefix"`
	Permission  string `json:"permission"`
}

// PreviewFieldDef describes a field that should appear in document preview cards
// (e.g. hover card in Related Documents). Auto-populated by Inspect() for all
// reference fields in the document header. Can be overridden via meta:"preview:false".
type PreviewFieldDef struct {
	Name          string `json:"name"`          // JSON field name, e.g. "counterpartyId"
	Label         string `json:"label"`         // Human label, e.g. "Поставщик"
	Column        string `json:"column"`        // DB column name, e.g. "counterparty_id"
	ReferenceType string `json:"referenceType"` // e.g. "supplier" — resolves via cat_{plural}.name
}

// EntityDef describes a business entity.
type EntityDef struct {
	Option         string       `json:"option,omitempty"`
	Owner          string       `json:"owner,omitempty"`
	Name           string       `json:"name"`
	Key            string       `json:"key"` // snake_case identifier, e.g. "counterparty", "crypto_invoice"
	Type           EntityType   `json:"type"`
	RegisterKind   RegisterKind `json:"registerKind,omitempty"` // of a register only
	Presentation   Presentation `json:"presentation"`           // rich display names
	RoutePrefix    string       `json:"routePrefix,omitempty"`  // URL path segment, e.g. "counterparties"
	TableName      string       `json:"-"`
	ReadPermission string       `json:"-"`
	ReadModel      any          `json:"-"`
	Fields         []FieldDef   `json:"fields"`
	// JSON paths excluded from drafts and list overlays by functional options.
	DisabledFields []string       `json:"disabledFields,omitempty"`
	TableParts     []TablePartDef `json:"tableParts,omitempty"`

	// Capabilities and Actions are populated for document entities. Catalogs
	// omit them because catalog CRUD is still a fixed generic contract.
	Capabilities *DocumentCapabilities `json:"capabilities,omitempty"`
	Actions      []EntityActionDef     `json:"actions,omitempty"`
	// ListProjection reports whether GET /list accepts the ?fields=... projection parameter.
	ListProjection bool `json:"listProjection,omitzero"`
	// ListFields lists the public JSON keys selectable via ?fields=... on <Name>ListRow.
	ListFields []string `json:"-"`
	// CreateBasedOn lists the documents a document of this type fills
	// (ввод на основании); the form offers them.
	CreateBasedOn []CreateBasedOnDef `json:"createBasedOn,omitempty"`
	// Statuses is a document's status model (entity.StatusModel); nil when
	// it declares none.
	Statuses *StatusModelDef `json:"statuses,omitempty"`
	// RestoresSequence is the sequence of documents a document closing a
	// period restores (entity.SequenceRule.Restores); the form shows how far
	// it is restored.
	RestoresSequence string `json:"restoresSequence,omitempty"`
	// History tells that the object's changes are recorded and served at
	// GET /:id/history.
	History bool `json:"history,omitzero"`
	// Scan tells that the catalog finds its items by a scanned code at GET
	// /scan (AutoCatalog.Scan).
	Scan bool `json:"scan,omitzero"`
	// Attachments tells that files are kept with the object, at GET
	// /:id/files. Field policies check them as the field AttachmentsField.
	Attachments bool `json:"attachments,omitzero"`
	// ListViews are the ready views of the document's list
	// (AutoDocument.ListViews). GET /me/list-views/:entityType gives them.
	ListViews []ListViewDef `json:"-"`

	// Code is how the server fills a catalog's code (see BindCode); nil for
	// documents.
	Code *CodeAssignment `json:"code,omitempty"`

	// Hierarchy is how the items of a hierarchical catalog nest (see
	// BindHierarchy); nil for flat catalogs and documents.
	Hierarchy *HierarchyRule `json:"hierarchy,omitempty"`

	// PreviewFields defines which fields appear in hover preview cards.
	// Auto-populated by Inspect(): all reference fields from document header
	// (except parent, organization — org is always shown via self).
	PreviewFields []PreviewFieldDef `json:"previewFields,omitempty"`

	// RLSDimensions maps security dimension names to DB column names.
	// Used by global search to inject WHERE conditions from DataScope.
	// E.g. {"organization": "organization_id"}.
	// Populated via platform.RLSProvider during factory registration.
	RLSDimensions map[string]string `json:"-"`

	// MovementSources maps movement column keys to the source document fields
	// that disclose them. Populated via platform.MovementSourceProvider.
	MovementSources map[string][]string `json:"-"`
	// AddOnMovementSources selects column dependencies by register key. An
	// empty entry hides all columns of that register under a document policy.
	AddOnMovementSources map[string]map[string][]string `json:"-"`

	// SearchColumns configures which DB columns are searchable in global search.
	// If nil, defaults are used: catalogs → name+code, documents → number.
	// Set by the Search declaration of a catalog.
	SearchColumns *SearchColumns `json:"-"`

	// Keyless marks a declarative register: its records have no ID, so it is
	// not read by ID, joined or taken as a report table.
	Keyless bool `json:"-"`

	// KeyColumns identify a register's record and give its page an order.
	KeyColumns []string `json:"-"`
	// ReadWith is the key of the object whose rights cover the register's
	// records (information.Definition.ReadWith), ReadWithColumn the column of
	// a record that holds the object.
	ReadWith       string `json:"-"`
	ReadWithColumn string `json:"-"`
	// Editable marks an information register a person may change by hand.
	Editable bool `json:"editable,omitzero"`

	// Register describes a declarative accumulation register (Type ==
	// TypeRegister); report views read it. Nil for every other entity, an
	// information register included.
	Register *RegisterMeta `json:"-"`
}

// SearchColumns mirrors platform.SearchFields for storage in EntityDef.
type SearchColumns struct {
	SearchCols  []string // DB columns for ILIKE matching
	TitleCol    string   // column for display title
	SubtitleCol string   // column for secondary text (empty = none)
}

// TablePartDef describes a nested collection (lines).
type TablePartDef struct {
	AddedModel reflect.Type `json:"-"`
	Name       string       `json:"name"`
	// SQLTable is the physical table of a declared entity.Part; empty for a
	// derived collection that has no table of its own.
	SQLTable string     `json:"-"`
	Label    string     `json:"label,omitempty"`
	Columns  []FieldDef `json:"columns"`
	// NoCopy marks rows that belong to the record they were entered in, such
	// as what a payment settles: a copy starts without them. Set via
	// meta:"copy:false" on the part.
	NoCopy bool `json:"noCopy,omitzero"`
	// PickColumns are the columns the catalog in the form shows beside the
	// items this part picks (AutoDocument.PickColumns).
	PickColumns []FieldDef `json:"pickColumns,omitempty"`
	// FillLabel names the command that fills the part on the server
	// (AutoDocument.FillPart); empty when there is none.
	FillLabel string `json:"fillLabel,omitempty"`
}

// FieldDef describes a field.
type FieldDef struct {
	Option        string    `json:"-"` // resolved by tenant before exposing metadata
	DBColumn      string    `json:"-"`
	Nullable      bool      `json:"-"`
	Name          string    `json:"name"`
	Label         string    `json:"label,omitempty"`
	Type          FieldType `json:"type"`
	ReferenceType string    `json:"referenceType,omitempty"` // For references, e.g. "merchant"
	Required      bool      `json:"required,omitzero"`
	ReadOnly      bool      `json:"readOnly,omitzero"`
	// Calc is the formula of a calculated field (meta:"calc:quantity*price"):
	// arithmetic over sibling fields' json names. The server computes and
	// stores it; forms recompute it as the user types (lib/formula.ts).
	Calc string `json:"calc,omitempty"`
	// Blank marks a number that may be empty, which is not zero: a field of
	// a pointer type. A form can empty it, and a calculated one stays empty
	// while a field its formula reads is empty.
	Blank bool `json:"blank,omitzero"`
	// Recalc is the formula a form refills an editable table-part column by
	// (meta:"recalc:quantity*price") when the user changes a column it reads,
	// or only those of RecalcOn (meta:"recalcOn:amount"). The user may then type
	// over the result. It only fills the form: the server stores what a request
	// carries.
	Recalc   string   `json:"recalc,omitempty"`
	RecalcOn []string `json:"recalcOn,omitempty"`
	// From is a reference of the same line and a field of what it refers to
	// (meta:"from:packageId.ratio,readOnly:true"): the form shows that field in
	// this read-only column as soon as the reference is chosen. The server
	// works the value out itself when the line is saved.
	From string `json:"from,omitempty"`
	// ClearOn are the columns of the line whose change empties this editable
	// one in the form (meta:"clearOn:amount|vatRateId"): its value belonged to
	// the old ones, and the server works out a new one when it is saved.
	ClearOn []string `json:"clearOn,omitempty"`
	// OwnerField is the reference that owns what this one may refer to
	// (meta:"ref:storage_bin,ownedBy:warehouseId"), a column of the same line
	// or, when the line has none of the name, a field of the header: the target is a
	// subordinate catalog, and the form offers only the records of the chosen
	// owner and empties the field when the owner changes. It only guides the
	// form: the server's own check belongs to the document.
	OwnerField string `json:"ownerField,omitempty"`
	// Default is what a form puts into the field of a new record or line
	// (meta:"default:company"), in text: an enum's value, true, 30, 0.20. It
	// only fills the form; a write request without the field stays without it.
	Default string `json:"default,omitempty"`
	// WriteOnly renders an input in forms but prevents consumers from assuming
	// that the current value is returned by read APIs. Typical use: provider
	// credentials that can be replaced through the ordinary optimistic-locking
	// catalog update without echoing the stored value.
	WriteOnly bool `json:"writeOnly,omitzero"`
	Scale     int  `json:"scale,omitzero"` // For numbers

	// AllowedRefTypes lists permitted entity types for typed_ref fields.
	// Can include both document types ("CashReceipt") and catalog types ("Counterparty").
	// E.g. ["CashReceipt", "CashPayment"] for a bank statement line.
	// nil/empty = any registered entity type ("Произвольный" in 1C terms).
	// Only set when Type == TypeTypedRef.
	AllowedRefTypes []string `json:"allowedRefTypes,omitempty"`

	// ValueScale describes fixed-point quantities for the UI (Quantity ×10000).
	// Money is already a string of minor units and has no static multiplier.
	// A client copy of this hint never controls server-side filter conversion.
	ValueScale int `json:"valueScale,omitzero"`

	// UnitField names the sibling field with the currency of a register's
	// amount. Other entities pair an amount with its unit by their form layout.
	UnitField string `json:"unitField,omitempty"`

	// Dropdown choices and label hints strictly for the frontend Filter Sidebar Select component
	EnumValues []EnumValue `json:"enumValues,omitempty"`

	// ListHidden excludes the field from list column choosers. The field remains
	// in GET /meta/:name so forms still render it. Set via meta:"list:false".
	ListHidden bool `json:"listHidden,omitzero"`

	// NoTotal marks a number that names something, such as the code of a line:
	// lists and table parts do not add it up. Set via meta:"total:false".
	NoTotal bool `json:"noTotal,omitzero"`

	// NoCopy marks a value that belongs to the record it was entered in, such
	// as the state of an order: a copy starts it as a new record does. Set via
	// meta:"copy:false".
	NoCopy bool `json:"noCopy,omitzero"`

	// Widget asks forms for a dedicated input instead of the default one for
	// Type; consumers that do not know it fall back to Type. Set from the Go type.
	Widget FieldWidget `json:"widget,omitempty"`

	// Group places the field in a named group of the generic form, overriding
	// its automatic layout. Set via meta:"group:<title>".
	Group string `json:"group,omitempty"`

	// MassEdit marks a catalog field the registration opened for the bulk
	// change of selected items.
	MassEdit bool `json:"massEdit,omitzero"`

	// Extension is set for fields stored outside the entity's own table.
	Extension *ExtensionColumn `json:"-"`

	// PolicyKey is the identifier field-level security checks the field by
	// (security.FieldPolicy): its column in the entity's table, else its
	// column in an add-on's table, else its JSON name. Register sets it; the
	// security profile editor writes it into profiles.
	PolicyKey string `json:"policyKey,omitempty"`
}

// ExtensionColumn identifies a column in an add-on's one-to-one table.
type ExtensionColumn struct {
	Model  reflect.Type
	Table  string
	Column string
}

// FilterFieldMeta is a flat, frontend-compatible representation of a filterable field.
// Matches the frontend FilterFieldMeta interface in filter-config-dialog.tsx.
type FilterFieldMeta struct {
	AllowedRefTypes []entity.RefOption `json:"allowedRefTypes,omitempty"`
	Key             string             `json:"key"`
	Label           string             `json:"label"`
	FieldType       string             `json:"fieldType"` // string | number | date | boolean | reference | enum
	Group           string             `json:"group,omitempty"`
	RefEndpoint     string             `json:"refEndpoint,omitempty"`   // API path for reference fields
	RefEntityName   string             `json:"refEntityName,omitempty"` // referenced entity name, e.g. "Counterparty"
	RefFields       []FilterFieldMeta  `json:"refFields,omitempty"`     // filterable fields of the referenced entity
	HasRefFields    bool               `json:"hasRefFields,omitzero"`   // they are not sent: ReferenceFilterMeta lists them by path
	RefHierarchy    *HierarchyRule     `json:"refHierarchy,omitempty"`  // how the referenced objects nest, to filter by a group of them
	ValueScale      int                `json:"valueScale,omitzero"`     // storage multiplier
	EnumValues      []EnumValue        `json:"enumValues,omitempty"`
}

// filterFieldType maps internal FieldType to the simplified frontend filter types.
func filterFieldType(ft FieldType) string {
	switch ft {
	case TypeString:
		return "string"
	case TypeInteger, TypeNumber, TypeDecimal:
		return "number"
	case TypeMoney:
		return "money"
	case TypeDate, TypeDatetime:
		return "date"
	case TypeBoolean:
		return "boolean"
	case TypeReference:
		return "reference"
	case TypeTypedRef:
		return "typed_ref"
	case TypeEnum:
		return "enum"
	default:
		return "string"
	}
}

// skipFilterFields are system/audit fields that should not appear in filter UI.
var skipFilterFields = map[string]bool{
	"id": true, "version": true, "attributes": true,
	"createdAt": true, "updatedAt": true,
	"createdBy": true, "updatedBy": true,
	"postedVersion": true,
	"txid":          true, "deletedAt": true,
}

// ToFilterMeta lists the fields the records of d are selected by: its own, the
// columns of its table parts and, through every reference, the fields of the
// object it names. The fields behind the references of that object are listed
// by ReferenceFilterMeta. Without reg references are left bare.
func (d *EntityDef) ToFilterMeta(reg *Registry) []FilterFieldMeta {
	result := make([]FilterFieldMeta, 0, len(d.Fields))
	for _, f := range d.Fields {
		if f.filterable() {
			result = append(result, reg.filterMeta(*d, f))
		}
	}
	// Table parts → each column becomes a filter field with group = table part label
	for _, tp := range d.TableParts {
		for _, col := range tp.Columns {
			if !col.filterable() || col.Extension != nil && col.Type != TypeTypedRef {
				continue
			}
			meta := reg.filterMeta(*d, col)
			meta.Key, meta.Group = tp.Name+"."+col.Name, tp.Label
			result = append(result, meta)
		}
	}
	return result
}

// ReferenceFilterMeta lists the fields the records of d are selected by behind
// the references of path, "contractId.counterpartyId"; none when the path leads
// nowhere or the view of the registry hides its fields.
func (d *EntityDef) ReferenceFilterMeta(reg *Registry, path string) []FilterFieldMeta {
	_, steps, ok := reg.FieldPath(*d, path)
	if !ok || len(steps) > MaxReferencePath {
		return []FilterFieldMeta{}
	}
	last := steps[len(steps)-1]
	target, ok := reg.ReferenceTarget(last.Owner, last.Field)
	if !ok {
		return []FilterFieldMeta{}
	}
	return reg.referencedMeta(target, len(steps))
}

// filterMeta describes f, a field of d, with the fields of the object it names.
func (r *Registry) filterMeta(d EntityDef, f FieldDef) FilterFieldMeta {
	meta, target, ok := r.filterField(d, f)
	if ok {
		meta.RefFields = r.referencedMeta(target, 1)
	}
	return meta
}

// referencedMeta describes the fields of target, reached by passed references.
func (r *Registry) referencedMeta(target EntityDef, passed int) []FilterFieldMeta {
	inner := target.ReferencedFields()
	fields := make([]FilterFieldMeta, len(inner))
	for i, f := range inner {
		field, next, ok := r.filterField(target, f)
		field.HasRefFields = ok && passed < MaxReferencePath && len(next.ReferencedFields()) > 0
		fields[i] = field
	}
	return fields
}

func (r *Registry) filterField(d EntityDef, f FieldDef) (FilterFieldMeta, EntityDef, bool) {
	meta := FilterFieldMeta{
		Key:       f.Name,
		Label:     f.Label,
		FieldType: filterFieldType(f.Type), AllowedRefTypes: r.RefOptions(f.AllowedRefTypes),
		ValueScale: f.ValueScale,
		EnumValues: f.EnumValues,
	}
	target, ok := r.ReferenceTarget(d, f)
	if ok {
		meta.RefEntityName, meta.RefEndpoint, meta.RefHierarchy = target.Name, target.listEndpoint(), target.FilterHierarchy()
	}
	return meta, target, ok
}

// ReferencedFields are the fields of d by which records referring to it are
// selected ("Контрагент → ИНН").
func (d EntityDef) ReferencedFields() []FieldDef {
	return slices.DeleteFunc(slices.Clone(d.Fields), func(f FieldDef) bool {
		return !f.filterable() || f.Type == TypeTypedRef
	})
}

// FilterHierarchy tells how the objects of d nest, so that references to them
// are filtered by a group; nil for a flat entity and where the view of the
// registry hides the parent of an object.
func (d EntityDef) FilterHierarchy() *HierarchyRule {
	if _, ok := d.ParentField(); !ok {
		return nil
	}
	return d.Hierarchy
}

// ParentField is the reference of a hierarchical catalog to its own object that
// holds the item.
func (d EntityDef) ParentField() (FieldDef, bool) {
	if d.Hierarchy == nil {
		return FieldDef{}, false
	}
	return NamedField(d.Fields, "parentId")
}

// filterable reports whether records are selected by f: a business value
// stored in a column of its own.
func (f FieldDef) filterable() bool {
	return !skipFilterFields[f.Name] && !f.WriteOnly && f.Type != TypeID && f.Type != TypeJSON && (f.DBColumn != "" || f.Extension != nil)
}

// listEndpoint is the API path that lists the objects of d; empty when none does.
func (d EntityDef) listEndpoint() string {
	switch {
	case d.RoutePrefix == "" || d.Capabilities != nil && !d.Capabilities.List:
		return ""
	case d.Type == TypeCatalog:
		return "/catalog/" + d.RoutePrefix
	case d.Type == TypeDocument:
		return "/document/" + d.RoutePrefix
	}
	return ""
}

func policyKey(f FieldDef) string {
	switch {
	case f.DBColumn != "":
		return f.DBColumn
	case f.Extension != nil && f.Extension.Column != "":
		return f.Extension.Column
	default:
		return f.Name
	}
}

func bindPolicyKeys(fields []FieldDef) []FieldDef {
	bound := slices.Clone(fields)
	for i := range bound {
		bound[i].PolicyKey = policyKey(bound[i])
	}
	return bound
}

// AttachmentsField is the name field policies give the files of an object.
const AttachmentsField = "attachments"

// FieldPolicyVocabulary returns what a field policy of the entity with
// exactly this key may name: header fields (by PolicyKey), the files of the
// object (AttachmentsField) and table-part
// names, which gate whole parts in the header list, and the columns of each
// table part. ok is false for an unknown key: a policy is looked up by the
// exact key, so another spelling of the entity would never apply.
func (r *Registry) FieldPolicyVocabulary(key string) (fields map[string]bool, parts map[string]map[string]bool, ok bool) {
	def, ok := r.ByKey(key)
	if !ok {
		return nil, nil, false
	}
	fields = make(map[string]bool, len(def.Fields)+len(def.TableParts))
	for _, f := range def.Fields {
		fields[f.PolicyKey] = true
	}
	parts = make(map[string]map[string]bool, len(def.TableParts))
	if def.Attachments {
		fields[AttachmentsField] = true
	}
	for _, tp := range def.TableParts {
		fields[tp.Name] = true
		columns := make(map[string]bool, len(tp.Columns))
		for _, c := range tp.Columns {
			columns[c.PolicyKey] = true
		}
		parts[tp.Name] = columns
	}
	return fields, parts, true
}

// Registry stores entity definitions and reference type mappings.
type Registry struct {
	readSchemas map[string]*ReadSchema
	hidden      func(entity, part, name string) bool
	entities    map[string]EntityDef
	byKey       map[string]EntityDef // key (snake_case) → EntityDef for lookup by key
	refMappings map[string]string    // refType → entityName, e.g. "supplier" → "Counterparty"
}

func NewRegistry() *Registry {
	return &Registry{
		readSchemas: make(map[string]*ReadSchema),
		entities:    make(map[string]EntityDef),
		byKey:       make(map[string]EntityDef),
		refMappings: make(map[string]string),
	}
}

func (r *Registry) Register(def EntityDef) {
	def.Fields = bindPolicyKeys(def.Fields)
	if def.TableParts != nil {
		def.TableParts = slices.Clone(def.TableParts)
		for i := range def.TableParts {
			def.TableParts[i].Columns = bindPolicyKeys(def.TableParts[i].Columns)
		}
	}
	if def.Key != "" && (def.Type == TypeCatalog || def.Type == TypeDocument) {
		schema, err := compileReadSchema(def)
		if err != nil {
			panic(err)
		}
		r.readSchemas[def.Key] = schema
	}
	r.entities[def.Name] = def
	if def.Key != "" {
		r.byKey[def.Key] = def
	}
}

// RegisterReferenceMapping adds a reference type of an entity besides its key,
// e.g. RegisterReferenceMapping("supplier", "Counterparty").
func (r *Registry) RegisterReferenceMapping(refType, entityName string) {
	r.refMappings[refType] = entityName
}

// ByKey returns the entity with exactly this key. Security profiles name
// entities so (field policies, rules): unlike Get, no other spelling matches.
func (r *Registry) ByKey(key string) (EntityDef, bool) {
	def, ok := r.byKey[key]
	return r.project(def), ok
}

func (r *Registry) Get(name string) (EntityDef, bool) {
	if d, ok := r.entities[name]; ok {
		return r.project(d), true
	}
	// Fallback: lookup by key (snake_case, e.g. "crypto_invoice")
	if d, ok := r.byKey[name]; ok {
		return r.project(d), true
	}
	// Fallback: case-insensitive lookup
	lower := strings.ToLower(name)
	for k, d := range r.entities {
		if strings.ToLower(k) == lower {
			return r.project(d), true
		}
	}
	return EntityDef{}, false
}

func (r *Registry) List() []EntityDef {
	list := make([]EntityDef, 0, len(r.entities))
	for _, def := range r.entities {
		list = append(list, r.project(def))
	}
	return list
}

// GetEntityByRefType resolves a reference type to its entity name: the
// entity's key ("counterparty" → "Counterparty") or another type registered
// for it by RegisterReferenceMapping.
func (r *Registry) GetEntityByRefType(refType string) (string, bool) {
	if name, ok := r.refMappings[refType]; ok {
		return name, true
	}
	def, ok := r.byKey[refType]
	return def.Name, ok
}

// ReferenceTarget is the entity the reference f of d names. The parent of a
// hierarchical catalog is an item of d itself.
func (r *Registry) ReferenceTarget(d EntityDef, f FieldDef) (EntityDef, bool) {
	if r == nil || f.Type != TypeReference {
		return EntityDef{}, false
	}
	if f.ReferenceType == "parent" {
		return r.Get(d.Name)
	}
	name, ok := r.GetEntityByRefType(f.ReferenceType)
	if !ok {
		return EntityDef{}, false
	}
	return r.Get(name)
}

// MaxReferencePath is how many references in a row a field path follows, in the
// filters of lists and registers and in the fields of reports alike:
// "contract_id.counterparty_id.parent_id.name".
const MaxReferencePath = 3

// FieldStep is a field of a path and the entity it belongs to.
type FieldStep struct {
	Owner EntityDef
	Field FieldDef
}

// FieldPath finds the field path names for the records of d: one of their own,
// one of the lines of a table part it returns, "goods.item_id", or the last of
// several, "contract_id.counterparty_id.inn", where each but the last is a
// reference to the owner of the next. ok is false when records are not selected
// by one of them or the path follows more than MaxReferencePath references.
func (r *Registry) FieldPath(d EntityDef, path string) (part *TablePartDef, steps []FieldStep, ok bool) {
	names, fields := strings.Split(path, "."), d.Fields
	for i, tp := range d.TableParts {
		if len(names) > 1 && (names[0] == tp.Name || names[0] == entity.SnakeCase(tp.Name)) {
			part, names, fields = &d.TableParts[i], names[1:], tp.Columns
			break
		}
	}
	if len(names)-1 > MaxReferencePath {
		return nil, nil, false
	}
	for i, name := range names {
		if i > 0 {
			if d, ok = r.ReferenceTarget(d, steps[i-1].Field); !ok {
				return nil, nil, false
			}
			fields = d.ReferencedFields()
		}
		field, ok := NamedField(fields, name)
		if !ok || !field.filterable() {
			return nil, nil, false
		}
		steps = append(steps, FieldStep{Owner: d, Field: field})
	}
	return part, steps, true
}

// NamedField finds a field by the name a filter gives it: its JSON name, the
// same in snake case, as lists send it, or its column.
func NamedField(fields []FieldDef, name string) (FieldDef, bool) {
	for _, f := range fields {
		if name == f.Name || name == entity.SnakeCase(f.Name) || name == f.DBColumn || f.Extension != nil && name == f.Extension.Column {
			return f, name != ""
		}
	}
	return FieldDef{}, false
}

func (r *Registry) RefOptions(names []string) []entity.RefOption {
	if r == nil || len(names) == 0 {
		return nil
	}
	out := make([]entity.RefOption, 0, len(names))
	for _, name := range names {
		if def, ok := r.Get(name); ok {
			label := def.Presentation.Singular
			if label == "" {
				label = def.Name
			}
			out = append(out, entity.RefOption{Name: def.Name, Label: label, Category: string(def.Type), Route: def.RoutePrefix})
		}
	}
	return out
}

// VisibleFields is a request-local view of the shared registry. Project on
// lookup, including nested reference filters and report field discovery.
func (r *Registry) VisibleFields(hidden func(entity, part, name string) bool) *Registry {
	if hidden == nil || r == nil {
		return r
	}
	view := *r
	view.hidden = hidden
	return &view
}

func (r *Registry) project(d EntityDef) EntityDef {
	if r.hidden == nil {
		return d
	}
	keep := func(part string, fields []FieldDef) []FieldDef {
		return slices.DeleteFunc(slices.Clone(fields), func(f FieldDef) bool {
			if !r.hidden(d.Key, part, f.Name) {
				return false
			}
			if d.Type != TypeRegister {
				path := f.Name
				if part != "" {
					path = part + "." + path
				}
				d.DisabledFields = append(d.DisabledFields, path)
			}
			return true
		})
	}
	d.Fields = keep("", d.Fields)
	d.PreviewFields = slices.DeleteFunc(slices.Clone(d.PreviewFields), func(f PreviewFieldDef) bool { return r.hidden(d.Key, "", f.Name) })
	d.TableParts = slices.Clone(d.TableParts)
	for i, part := range d.TableParts {
		d.TableParts[i].Columns = keep(part.Name, part.Columns)
		if part.FillLabel != "" && r.hidden(d.Key, part.Name, "") {
			d.TableParts[i].FillLabel = ""
		}
	}
	// A part whose options are all off has nothing but its line numbers left.
	d.TableParts = slices.DeleteFunc(d.TableParts, func(part TablePartDef) bool {
		return slices.ContainsFunc(d.DisabledFields, func(path string) bool { return strings.HasPrefix(path, part.Name+".") }) &&
			!slices.ContainsFunc(part.Columns, func(f FieldDef) bool { return !security.IsTablePartEnvelopeField(f.DBColumn) })
	})
	return d
}
