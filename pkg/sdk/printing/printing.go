// Package printing declares print forms of documents.
package printing

import (
	core "github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

type (
	// PDFRenderer converts self-contained HTML without accepting a navigation URL.
	// Browser execution belongs to the infrastructure service, outside the ERP server.
	PDFRenderer = core.PDFRenderer
	// PrintData is the context passed to every print template.
	PrintData = core.PrintData
	// PrintFormDef defines a single print form for a document type.
	PrintFormDef = core.PrintFormDef
	// PrintFormRegistry stores available print forms per document type.
	// Follows the same Abstract Factory pattern as catalogFactories / documentFactories.
	PrintFormRegistry = core.PrintFormRegistry
	// PrintHeaderField is a label-value pair in the document header area.
	PrintHeaderField = core.PrintHeaderField
	// PrintTable is a format-agnostic representation of a document print form.
	// The HTML and DOCX renderers both use this flat structure.
	// All layout decisions (signature orientation, header grid, etc.) are expressed here —
	// renderers must NOT hardcode layout, they interpret this struct.
	PrintTable = core.PrintTable
	// PrintColumn is a column of the line items table: its label and whether
	// its values are numbers, which are put to the right.
	PrintColumn = core.PrintColumn
	// PrintTableRow is a single line item row with pre-formatted cell values.
	PrintTableRow = core.PrintTableRow
	// PrintTotalLine is a label-value pair in the totals section.
	PrintTotalLine = core.PrintTotalLine
	// PrintSignatureBlock describes the signature area with layout mode and entries.
	PrintSignatureBlock = core.PrintSignatureBlock
	// PrintSignatureEntry is a single signature slot with role label and hint text.
	PrintSignatureEntry = core.PrintSignatureEntry
	// SignatureLayout determines how signature entries are arranged.
	SignatureLayout = core.SignatureLayout
	// PrintPicture is a picture of a form: PrintTable.Figures above the
	// signatures or PrintTable.Photos after them. render.Photo makes one of an
	// attached photograph.
	PrintPicture = core.PrintPicture
	// Labels is a set of labels or price tags of one format; render.Labels
	// makes a page of it.
	Labels = core.Labels
	// Label is one label with its copies.
	Label = core.Label
	// LabelFormat is a label's size and its place on paper.
	LabelFormat = core.LabelFormat
)

const (
	// CategoryStandard marks a built-in (platform) print form.
	CategoryStandard = core.CategoryStandard
	// TableTemplate is the platform template that renders the form label and
	// PrintData.Table on an A4 page.
	TableTemplate = core.TableTemplate
	// SignatureLayoutHorizontal renders signature entries side-by-side.
	SignatureLayoutHorizontal = core.SignatureLayoutHorizontal
	// SignatureLayoutVertical renders signature entries stacked vertically.
	SignatureLayoutVertical = core.SignatureLayoutVertical
)

var (
	// LabelRoll is the 58 × 40 mm label of a thermal printer.
	LabelRoll = core.LabelRoll
	// LabelSheet lays 21 price tags on an A4 page.
	LabelSheet = core.LabelSheet
)

// NewPrintFormRegistry creates an empty registry. Document registrations
// declare their forms through v1.PrintFormsProvider.
func NewPrintFormRegistry() *core.PrintFormRegistry { return core.NewPrintFormRegistry() }

// HorizontalSignatures is a row of signature lines with the given roles.
func HorizontalSignatures(roles ...string) *core.PrintSignatureBlock {
	return core.HorizontalSignatures(roles...)
}
