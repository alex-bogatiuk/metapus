// Package render renders print forms to PDF and DOCX.
package render

import (
	"io"

	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/printing"
)

type (
	// Renderer renders print form HTML using embedded Go templates.
	Renderer = core.Renderer
)

// FormatRawUnits formats an asset's raw units with the asset's own scale.
// The conversion is exact: no floating point and no assumed scale. Trailing
// fractional zeros beyond two digits (or the asset scale, if smaller) are
// dropped because they carry no value.
// Example: FormatRawUnits(1500000, 6) → "1,50"; (1234567, 6) → "1,234567"
func FormatRawUnits(v types.RawAmount, decimalPlaces int) string {
	return core.FormatRawUnits(v, decimalPlaces)
}

// FormatMoney writes minor units with dp decimal places, Russian style:
// FormatMoney(123456, 2) is "1 234,56".
func FormatMoney(v types.MinorUnits, dp int) string { return core.FormatMoney(v, dp) }

// NewRenderer loads all embedded templates and returns a ready Renderer.
func NewRenderer() (*core.Renderer, error) { return core.NewRenderer() }

// MaxPagePictures bounds the bytes of all pictures of one form together.
const MaxPagePictures = core.MaxPagePictures

// ErrPicture marks a file that cannot be printed as a picture.
var ErrPicture = core.ErrPicture

// Photo prepares an attached photograph for a form: turned the way it was
// taken, no larger than maxSide pixels and maxBytes.
func Photo(content io.Reader, maxSide, maxBytes int) (printing.PrintPicture, error) {
	return core.Photo(content, maxSide, maxBytes)
}

// Labels writes labels as one self-contained page for processing.Result.Page.
func Labels(labels printing.Labels) (string, error) { return core.RenderLabels(labels) }

// RenderDOCX writes the printmodel.PrintTable data as a Word .docx file to w.
func RenderDOCX(w io.Writer, data *printing.PrintData) error { return core.RenderDOCX(w, data) }

// Pack renders several prepared print forms into one self-contained HTML page
// with print page breaks and the platform CSP (for printing document bundles).
func Pack(title string, items ...*printing.PrintData) (string, error) {
	r, err := core.NewRenderer()
	if err != nil {
		return "", err
	}
	return r.RenderPack(title, items...)
}
