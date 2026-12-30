package printing

import (
	"embed"
	"fmt"
	printmodel "github.com/alex-bogatiuk/metapus/internal/domain/printing"
	"html/template"
	"io"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

//go:embed templates
var templateFS embed.FS

// Renderer renders print form HTML using embedded Go templates, or a tenant's
// own template of a form (see custom.go).
type Renderer struct {
	templates *template.Template
	overrides printmodel.TemplateOverrides
	custom    customCache
}

// NewRenderer loads all embedded templates and returns a ready Renderer.
func NewRenderer() (*Renderer, error) {
	tmpl, err := template.ParseFS(templateFS, "templates/*.gohtml")
	if err != nil {
		return nil, fmt.Errorf("load print templates: %w", err)
	}
	return &Renderer{templates: tmpl}, nil
}

// Render executes the named template (e.g. printing.TableTemplate) into w.
func (r *Renderer) Render(w io.Writer, templateName string, data *printmodel.PrintData) error {
	return r.templates.ExecuteTemplate(w, templateName, data)
}

type packView struct {
	Title     string
	Landscape bool
	Items     []*printmodel.PrintData
}

// RenderPack renders multiple prepared print tables into one self-contained HTML
// document separated by print page breaks, preserving the platform CSP.
func (r *Renderer) RenderPack(title string, items ...*printmodel.PrintData) (string, error) {
	if len(items) == 0 {
		return "", fmt.Errorf("render print pack: empty items")
	}
	landscape := false
	for _, item := range items {
		if item != nil && item.Table != nil && item.Table.Landscape {
			landscape = true
			break
		}
	}
	var out strings.Builder
	if err := r.templates.ExecuteTemplate(&out, "pack.gohtml", packView{
		Title:     title,
		Landscape: landscape,
		Items:     items,
	}); err != nil {
		return "", fmt.Errorf("render print pack: %w", err)
	}
	return out.String(), nil
}

// FormatMoney formats MinorUnits to a Russian-locale decimal string.
// Example: FormatMoney(123456, 2) → "1 234,56"
func FormatMoney(v types.MinorUnits, dp int) string {
	exact, err := types.FormatMinorUnits(v.MinorUnitsValue(), dp)
	if err != nil {
		return "—"
	}
	return groupDecimal(exact)
}

// FormatRawUnits formats an asset's raw units with the asset's own scale.
// The conversion is exact: no floating point and no assumed scale. Trailing
// fractional zeros beyond two digits (or the asset scale, if smaller) are
// dropped because they carry no value.
// Example: FormatRawUnits(1500000, 6) → "1,50"; (1234567, 6) → "1,234567"
func FormatRawUnits(v types.RawAmount, decimalPlaces int) string {
	if decimalPlaces < 0 || decimalPlaces > _maxRawDecimals {
		return "—"
	}
	exact := v.ToDecimal(decimalPlaces).StringFixed(int32(decimalPlaces))
	if whole, fraction, ok := strings.Cut(exact, "."); ok {
		fraction = strings.TrimRight(fraction, "0")
		for len(fraction) < min(2, decimalPlaces) {
			fraction += "0"
		}
		exact = whole + "." + fraction
	}
	return groupDecimal(exact)
}

// _maxRawDecimals bounds asset scales accepted for display.
const _maxRawDecimals = 36

// groupDecimal renders a canonical "-1234.5600" string with non-breaking
// thousands separators and a decimal comma.
func groupDecimal(exact string) string {
	parts := strings.SplitN(exact, ".", 2)
	negative := strings.HasPrefix(parts[0], "-")
	digits := strings.TrimPrefix(parts[0], "-")
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "\u00a0" + digits[i:]
	}
	if negative {
		digits = "-" + digits
	}
	if len(parts) == 2 {
		digits += "," + parts[1]
	}
	return digits
}
