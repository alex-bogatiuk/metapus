package metadata

import (
	"reflect"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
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
	Presentation   Presentation `json:"presentation"`          // rich display names
	RoutePrefix    string       `json:"routePrefix,omitempty"` // URL path segment, e.g. "counterparties"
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

	// RefEndpoints maps referenceType → API endpoint path for filter UI.
	// E.g. "merchant" → "/catalogs/merchants".
	// Set via SetRefEndpoints(); used by ToFilterMeta().
	RefEndpoints map[string]string `json:"-"`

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

	// Register describes a declarative accumulation register (Type ==
	// TypeRegister); report views read it. Nil for every other entity.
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
	// PickColumns are the columns the catalog in the form shows beside the
	// items this part picks (AutoDocument.PickColumns).
	PickColumns []FieldDef `json:"pickColumns,omitempty"`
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
	// Recalc is the formula a form refills an editable table-part column by
	// (meta:"recalc:quantity*price") when the user changes a column it reads,
	// or only RecalcOn (meta:"recalcOn:amount"). The user may then type over
	// the result. It only fills the form: the server stores what a request
	// carries.
	Recalc   string `json:"recalc,omitempty"`
	RecalcOn string `json:"recalcOn,omitempty"`
	// ClearOn are the columns of the line whose change empties this editable
	// one in the form (meta:"clearOn:amount|vatRateId"): its value belonged to
	// the old ones, and the server works out a new one when it is saved.
	ClearOn []string `json:"clearOn,omitempty"`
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

	// Dropdown choices and label hints strictly for the frontend Filter Sidebar Select component
	EnumValues []EnumValue `json:"enumValues,omitempty"`

	// ListHidden excludes the field from list column choosers. The field remains
	// in GET /meta/:name so forms still render it. Set via meta:"list:false".
	ListHidden bool `json:"listHidden,omitzero"`

	// NoTotal marks a number that names something, such as the code of a line:
	// lists and table parts do not add it up. Set via meta:"total:false".
	NoTotal bool `json:"noTotal,omitzero"`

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
	ValueScale      int                `json:"valueScale,omitzero"`     // storage multiplier
	EnumValues      []EnumValue        `json:"enumValues,omitempty"`
}

// filterFieldType maps internal FieldType to the simplified frontend filter types.
func filterFieldType(ft FieldType) string {
	switch ft {
	case TypeString:
		return "string"
	case TypeInteger, TypeNumber:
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

// ToFilterMeta converts EntityDef into a flat list of FilterFieldMeta
// suitable for the frontend filter configuration dialog.
// If reg is provided, reference fields are eagerly enriched with
// RefEntityName and RefFields from the referenced entity.
func (d *EntityDef) ToFilterMeta(reg *Registry) []FilterFieldMeta {
	result := make([]FilterFieldMeta, 0, len(d.Fields))

	// Header fields (no group)
	for _, f := range d.Fields {
		if skipFilterFields[f.Name] || f.WriteOnly || f.Type == TypeID {
			continue
		}
		meta := FilterFieldMeta{
			Key:       f.Name,
			Label:     f.Label,
			FieldType: filterFieldType(f.Type), AllowedRefTypes: reg.RefOptions(f.AllowedRefTypes),
			ValueScale: f.ValueScale,
			EnumValues: f.EnumValues,
		}
		if f.Type == TypeReference && d.RefEndpoints != nil {
			meta.RefEndpoint = d.RefEndpoints[f.ReferenceType]
			// Eagerly inline ref entity fields
			if reg != nil && f.Extension == nil && (d.Owner == "" || f.Name != "ownerId") {
				meta.enrichRefFields(f.ReferenceType, reg)
			}
		}
		result = append(result, meta)
	}

	// Table parts → each column becomes a filter field with group = table part label
	for _, tp := range d.TableParts {
		groupLabel := tp.Label
		for _, col := range tp.Columns {
			if skipFilterFields[col.Name] || col.WriteOnly || col.Type == TypeID || (col.Extension != nil && col.Type != TypeTypedRef) {
				continue
			}
			meta := FilterFieldMeta{
				Key:       tp.Name + "." + col.Name,
				Label:     col.Label,
				FieldType: filterFieldType(col.Type), AllowedRefTypes: reg.RefOptions(col.AllowedRefTypes),
				Group:      groupLabel,
				ValueScale: col.ValueScale,
			}
			if col.Type == TypeReference && d.RefEndpoints != nil {
				meta.RefEndpoint = d.RefEndpoints[col.ReferenceType]
				if reg != nil {
					meta.enrichRefFields(col.ReferenceType, reg)
				}
			}
			result = append(result, meta)
		}
	}
	return result
}

// enrichRefFields looks up the referenced entity in the registry and populates
// RefEntityName and RefFields with the referee’s own filterable scalar fields.
// Only non-reference, non-system fields are included (no recursive nesting).
func (m *FilterFieldMeta) enrichRefFields(refType string, reg *Registry) {
	// Look up entity name from reference mapping first
	entityName, ok := reg.refMappings[refType]
	if !ok {
		return
	}

	refDef, ok := reg.Get(entityName)
	if !ok {
		return
	}

	m.RefEntityName = entityName
	refFields := make([]FilterFieldMeta, 0)
	for _, f := range refDef.Fields {
		if f.Type == TypeTypedRef || f.Type == TypeID || skipFilterFields[f.Name] || f.WriteOnly || f.Extension != nil {
			continue
		}
		// Only include scalar fields (not references — no recursive nesting)
		if f.Type == TypeReference {
			continue
		}
		refFields = append(refFields, FilterFieldMeta{
			Key:       f.Name,
			Label:     f.Label,
			FieldType: filterFieldType(f.Type), AllowedRefTypes: reg.RefOptions(f.AllowedRefTypes),
			ValueScale: f.ValueScale,
		})
	}
	if len(refFields) > 0 {
		m.RefFields = refFields
	}
}

// SetRefEndpoints configures the referenceType → API endpoint mapping.
// Called during registry setup so that ToFilterMeta() can emit refEndpoint for reference fields.
func (d *EntityDef) SetRefEndpoints(endpoints map[string]string) {
	d.RefEndpoints = endpoints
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

// FieldPolicyVocabulary returns what a field policy of the entity with
// exactly this key may name: header fields (by PolicyKey) and table-part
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

// RegisterReferenceMapping maps a reference type to its entity name.
// E.g. RegisterReferenceMapping("supplier", "Counterparty").
// This is used by ToFilterMeta() to eagerly inline ref entity fields.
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

// GetEntityByRefType resolves a reference type (e.g. "supplier", "merchant")
// to its entity name (e.g. "Counterparty", "Merchant").
// Uses the refMappings registered via RegisterReferenceMapping().
func (r *Registry) GetEntityByRefType(refType string) (string, bool) {
	name, ok := r.refMappings[refType]
	return name, ok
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
	}
	return d
}
