package price_list

import (
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// How much of a report the form shows.
const (
	MaxUnknownBrands = 500
	MaxDeviations    = 200
)

// Report is what a price list changes, or has changed after load.
type Report struct {
	Lines   int `json:"lines"`   // rows of the file
	Added   int `json:"added"`   // offers the supplier did not have
	Changed int `json:"changed"` // offers with new terms
	Same    int `json:"same"`
	Removed int `json:"removed"` // offers the price list no longer has
	// Held offers stay as they were: the new price moved too far or could not
	// be read.
	Held int `json:"held"`
	// Skipped lines have a problem; the run's errors name them.
	Skipped int `json:"skipped"`
	// Unbranded lines have a brand nobody has decided on.
	Unbranded int `json:"unbranded"`
	// Recurrency offers changed the currency, so their prices are not compared.
	Recurrency int `json:"recurrency"`

	Brands      []UnknownBrand `json:"brands"`
	BrandCount  int            `json:"brandCount"`
	Deviations  []Deviation    `json:"deviations"`
	DeviationNo int            `json:"deviationCount"`

	Currency string `json:"currency"`
	Places   int    `json:"decimalPlaces"`
	// Rate and the document are known after load.
	Rate           string `json:"rate,omitempty"`
	DocumentID     *id.ID `json:"documentId,omitempty"`
	DocumentNumber string `json:"documentNumber,omitempty"`
}

// UnknownBrand is a spelling that is neither a brand nor a synonym.
type UnknownBrand struct {
	Name    string `json:"name"`
	Lines   int    `json:"lines"`
	Example string `json:"example"` // name or article of its first part
}

// Deviation is a price that moved more than the threshold.
type Deviation struct {
	Line     int              `json:"line"`
	Article  string           `json:"article"`
	Brand    string           `json:"brand"`
	Name     string           `json:"name"`
	OldPrice types.MinorUnits `json:"oldPrice"`
	NewPrice types.MinorUnits `json:"newPrice"`
}

// Offers is how many offers the price list gives.
func (r Report) Offers() int { return r.Added + r.Changed + r.Same }

// Message sums the report up in a sentence.
func (r Report) Message() string {
	verb := "Проверено строк"
	if r.DocumentID != nil {
		verb = "Прайс загружен. Строк в файле"
	}
	parts := []string{fmt.Sprintf("%s: %d", verb, r.Lines)}
	for _, part := range []struct {
		label string
		count int
	}{
		{"новых предложений", r.Added}, {"изменённых", r.Changed}, {"без изменений", r.Same}, {"удаляемых", r.Removed},
		{"оставлено прежних", r.Held}, {"строк с неизвестным брендом", r.Unbranded}, {"строк с ошибками", r.Skipped},
	} {
		if part.count > 0 {
			label := part.label
			if r.DocumentID != nil && label == "удаляемых" {
				label = "удалено"
			}
			parts = append(parts, fmt.Sprintf("%s: %d", label, part.count))
		}
	}
	return strings.Join(parts, ", ") + "."
}
