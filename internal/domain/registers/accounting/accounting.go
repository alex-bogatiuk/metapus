// Package accounting fixes the unit of register amounts at posting time.
package accounting

import (
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
)

// Unit is embedded once in a movement or record with currency=accounting
// resources. All these amounts share the recorded currency, even after a
// change of base currency. The unit is part of an accumulation balance key.
type Unit struct {
	AccountingCurrencyID id.ID `db:"accounting_currency_id" json:"accountingCurrencyId" meta:"label:Валюта учёта,ref:currency"`
}

// Convert values one amount in the target unit using the document's chosen
// direct quote. The caller chooses its date and source. No live lookup occurs
// during posting. An identity conversion needs no quote.
func Convert(amount types.MinorUnits, source, target exchange_rate.CurrencyRef, quote *exchange_rate.Quote) (types.MinorUnits, error) {
	if id.IsNil(source.ID) || id.IsNil(target.ID) || source.DecimalPlaces < 0 || source.DecimalPlaces > 18 || target.DecimalPlaces < 0 || target.DecimalPlaces > 18 {
		return 0, apperror.NewValidation("Проверьте валюты и их точность")
	}
	if source.ID == target.ID {
		if source.DecimalPlaces != target.DecimalPlaces || quote != nil {
			return 0, apperror.NewValidation("Для одной валюты нужна одинаковая точность и пересчёт без курса")
		}
		return amount, nil
	}
	if quote == nil || quote.Currency.ID != source.ID || quote.BaseCurrency.ID != target.ID {
		return 0, apperror.NewValidation("Нужен прямой курс из валюты операции в валюту учёта")
	}
	if quote.Currency.DecimalPlaces != source.DecimalPlaces || quote.BaseCurrency.DecimalPlaces != target.DecimalPlaces {
		return 0, apperror.NewValidation("Точность валют в курсе и документе различается")
	}
	if err := exchange_rate.ValidatePrice(quote.Rate, quote.Multiplier); err != nil {
		return 0, err
	}
	exact := exchange_rate.ConvertExact(amount.ToDecimal(source.DecimalPlaces), quote.Rate, quote.Multiplier)
	return exchange_rate.RoundMinorUnits(exact, target.DecimalPlaces)
}
