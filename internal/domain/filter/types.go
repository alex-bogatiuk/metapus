package filter

// ComparisonType defines the comparison modes.
type ComparisonType string

const (
	Equal          ComparisonType = "eq"        // Equal
	NotEqual       ComparisonType = "neq"       // Not equal
	LessOrEqual    ComparisonType = "lte"       // Less or equal
	GreaterOrEqual ComparisonType = "gte"       // Greater or equal
	Less           ComparisonType = "lt"        // Less
	Greater        ComparisonType = "gt"        // Greater
	InList         ComparisonType = "in"        // In list
	NotInList      ComparisonType = "nin"       // Not in list
	Contains       ComparisonType = "contains"  // Contains (ILIKE %val%)
	NotContains    ComparisonType = "ncontains" // Does not contain (NOT ILIKE %val%)

	// A reference to a hierarchical catalog compared with one object of it.
	InHierarchy    ComparisonType = "in_hierarchy"  // The object or anything nested in it, at any depth
	NotInHierarchy ComparisonType = "nin_hierarchy" // Neither, or an empty reference

	// Additional
	IsNull    ComparisonType = "null"     // Not filled (null)
	IsNotNull ComparisonType = "not_null" // Filled (not null)
)

// Hierarchical reports whether the comparison looks through a hierarchy.
func (c ComparisonType) Hierarchical() bool { return c == InHierarchy || c == NotInHierarchy }

// SearchFieldName is the special pseudo-field name used by the frontend
// to pass a fuzzy search query. It is NOT a real column — it must be
// intercepted before reaching BuildConditions and handled via BuildSearchConditions.
const SearchFieldName = "__search"

// Item represents a single filter condition.
type Item struct {
	Field     string         `json:"field"`               // Field name (snake_case)
	FieldType string         `json:"fieldType,omitempty"` // Display hint only; server registration determines storage semantics
	Operator  ComparisonType `json:"operator"`            // Comparison mode
	Value     any            `json:"value"`               // Value (string, number, array of IDs)
}

// TablePartInfo describes a child table (table part / tabular section)
// for generating EXISTS subqueries when filtering by table part columns.
type TablePartInfo struct {
	ExtensionTables map[string]string    // field → table joined by line_id
	TableName       string               // SQL table from entity.Definition.PartTable, e.g. "doc_crypto_sweeps__lines"
	ForeignKey      string               // FK column linking to parent, e.g. "document_id"
	Fields          map[string]FieldSpec // allowed columns and trusted storage semantics
}
