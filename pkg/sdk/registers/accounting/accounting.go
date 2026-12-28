// Package accounting supplies a recorded accounting currency and exact
// conversion of register resources in that currency.
package accounting

import (
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	core "github.com/alex-bogatiuk/metapus/internal/domain/registers/accounting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
)

// Unit is embedded once alongside resources tagged currency=accounting.
type Unit = core.Unit

// Convert rounds a direct conversion once, half away from zero.
// Pass a nil quote for amounts already in the accounting currency.
func Convert(amount types.MinorUnits, source, target exchange_rate.CurrencyRef, quote *exchange_rate.Quote) (types.MinorUnits, error) {
	return core.Convert(amount, source, target, quote)
}

// ConvertVia rounds only after conversion through the shared quote currency.
func ConvertVia(amount types.MinorUnits, source, target, common exchange_rate.CurrencyRef, from, to *exchange_rate.Quote) (types.MinorUnits, error) {
	return core.ConvertVia(amount, source, target, common, from, to)
}
