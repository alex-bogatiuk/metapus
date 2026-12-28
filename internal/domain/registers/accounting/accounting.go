// Package accounting fixes the unit of register amounts at posting time.
package accounting

import (
	"github.com/shopspring/decimal"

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
	if err := validateQuote(source, target, quote); err != nil {
		return 0, err
	}
	if quote == nil {
		return amount, nil
	}
	exact := exchange_rate.ConvertExact(amount.ToDecimal(source.DecimalPlaces), quote.Rate, quote.Multiplier)
	return exchange_rate.RoundMinorUnits(exact, target.DecimalPlaces)
}

// ConvertVia uses the two original observations, never a rounded cross rate.
// A nil observation is valid only on the common currency's own side.
func ConvertVia(amount types.MinorUnits, source, target, common exchange_rate.CurrencyRef, from, to *exchange_rate.Quote) (types.MinorUnits, error) {
	if source.ID == target.ID {
		if from != nil || to != nil {
			return 0, apperror.NewValidation("Для одинаковых валют курс не нужен")
		}
		return Convert(amount, source, target, nil)
	}
	// Validate both legs with the direct conversion's unit and precision rules.
	if err := validateQuote(source, common, from); err != nil {
		return 0, err
	}
	if err := validateQuote(target, common, to); err != nil {
		return 0, err
	}
	if to == nil {
		return Convert(amount, source, target, from)
	}
	exact := amount.ToDecimal(source.DecimalPlaces).Rat()
	if from != nil {
		if from.Source.ID != to.Source.ID {
			return 0, apperror.NewValidation("Котировки должны быть из одного источника")
		}
		exact = exchange_rate.ConvertExact(amount.ToDecimal(source.DecimalPlaces), from.Rate, from.Multiplier)
	}
	inverse := exchange_rate.ConvertExact(decimal.NewFromInt(1), to.Rate, to.Multiplier)
	return exchange_rate.RoundMinorUnits(exact.Quo(exact, inverse), target.DecimalPlaces)
}

func validateQuote(source, target exchange_rate.CurrencyRef, quote *exchange_rate.Quote) error {
	if id.IsNil(source.ID) || id.IsNil(target.ID) || source.DecimalPlaces < 0 || source.DecimalPlaces > 18 || target.DecimalPlaces < 0 || target.DecimalPlaces > 18 {
		return apperror.NewValidation("Проверьте валюты и их точность")
	}
	if source.ID == target.ID {
		if source.DecimalPlaces != target.DecimalPlaces || quote != nil {
			return apperror.NewValidation("Для одной валюты нужна одинаковая точность и пересчёт без курса")
		}
		return nil
	}
	if quote == nil || quote.Currency.ID != source.ID || quote.BaseCurrency.ID != target.ID {
		return apperror.NewValidation("Нужен прямой курс из валюты операции в валюту учёта")
	}
	if quote.Currency.DecimalPlaces != source.DecimalPlaces || quote.BaseCurrency.DecimalPlaces != target.DecimalPlaces {
		return apperror.NewValidation("Точность валют в курсе и документе различается")
	}
	return exchange_rate.ValidatePrice(quote.Rate, quote.Multiplier)
}
