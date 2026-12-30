package printing

// PrintTable is a format-agnostic representation of a document print form.
// The HTML and DOCX renderers both use this flat structure.
// All layout decisions (signature orientation, header grid, etc.) are expressed here —
// renderers must NOT hardcode layout, they interpret this struct.
type PrintTable struct {
	// Title is the document type name, e.g. "Goods Receipt".
	Title string
	// Subtitle is "№ ... from ...", e.g. "№ GR-001 from 19.03.2026".
	Subtitle string
	// Badge is an optional status or revision tag rendered in the header area.
	Badge string
	// Landscape switches the page layout to A4 landscape for wide forms.
	Landscape bool
	// Compact uses tighter typography and column padding for multi-column tables.
	Compact bool
	// HeaderRows contains key-value pairs displayed above the table.
	// Each inner slice represents one visual row (typically 2 pairs per row for 2-column layout).
	HeaderRows [][]PrintHeaderField
	// Columns are the columns of the line items table.
	Columns []PrintColumn
	// ColumnNumbers is an optional second header row with formal column indices (e.g. "1", "1а", "2").
	ColumnNumbers []string
	// Rows contains pre-formatted string values for each line item.
	Rows []PrintTableRow
	// Totals are label-value pairs shown below the table.
	Totals []PrintTotalLine
	// Figures are pictures the text refers to, such as a scheme; each takes
	// the width of the page, above the signatures.
	Figures []PrintPicture
	// SignatureBlock describes the signature area with layout mode and entries.
	SignatureBlock *PrintSignatureBlock
	// ExtraSignatures are additional signature blocks rendered below SignatureBlock
	// (for example, transfer/handover signatures below the tax-invoice block).
	ExtraSignatures []*PrintSignatureBlock
	// Footnotes are optional notes shown below signatures (revision remarks, legal footnotes).
	Footnotes []string
	// Photos follow the signatures, two in a row, under PhotosTitle.
	PhotosTitle string
	Photos      []PrintPicture
}

// PrintColumn is a column of the line items table.
type PrintColumn struct {
	Label string
	// Number puts the values to the right, digit under digit, and never breaks
	// them; a text column stays on the left.
	Number bool
}

// NumberColumn tells whether the values of column i are numbers. The renderers
// ask it by a value's place in its row.
func (t *PrintTable) NumberColumn(i int) bool {
	return i >= 0 && i < len(t.Columns) && t.Columns[i].Number
}

// SignatureLayout determines how signature entries are arranged.
type SignatureLayout string

const (
	// SignatureLayoutHorizontal renders all entries side-by-side (e.g. 3-column flex/table).
	// This matches HTML's `display: flex; justify-content: space-between`.
	SignatureLayoutHorizontal SignatureLayout = "horizontal"
	// SignatureLayoutVertical renders entries stacked one below another.
	SignatureLayoutVertical SignatureLayout = "vertical"
)

// PrintSignatureBlock describes the complete signature area of a print form.
type PrintSignatureBlock struct {
	// Layout controls whether entries are rendered side-by-side or stacked.
	Layout SignatureLayout
	// Entries are the individual signature slots.
	Entries []PrintSignatureEntry
}

// PrintSignatureEntry is a single signature slot with role label and hint text.
type PrintSignatureEntry struct {
	// Role is the signer role label, e.g. "Отпустил".
	Role string
	// Hint is the text below the signature line, e.g. "подпись / ФИО".
	Hint string
}

// PrintHeaderField is a label-value pair in the document header area.
type PrintHeaderField struct {
	Label string
	Value string
}

// PrintTableRow is a single line item row with pre-formatted cell values.
type PrintTableRow struct {
	Values   []string
	Emphasis bool
}

// PrintTotalLine is a label-value pair in the totals section.
type PrintTotalLine struct {
	Label string
	Value string
	Grand bool // if true, render with emphasis (bold / larger font)
}

// ── Convenience constructors ─────────────────────────────────────────────

// HorizontalSignatures builds a horizontal signature block with the default hint "подпись / ФИО".
func HorizontalSignatures(roles ...string) *PrintSignatureBlock {
	entries := make([]PrintSignatureEntry, len(roles))
	for i, r := range roles {
		entries[i] = PrintSignatureEntry{Role: r, Hint: "подпись / ФИО"}
	}
	return &PrintSignatureBlock{Layout: SignatureLayoutHorizontal, Entries: entries}
}
