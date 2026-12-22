// Package vat is VAT (НДС) in the trade documents: what a line's amount
// means, the rate, the tax and the total of each line, and whether the tax
// of a purchase is deducted. The documents keep all of it, so a later change
// of the organization's policy, of an item's rate or of the law leaves the
// posted ones as they are.
package vat

import (
	"context"
	"errors"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Mode says how the prices and amounts of a document's lines stand to VAT.
type Mode string

const (
	// Included (В сумме): the amounts include the tax.
	Included Mode = "included"
	// OnTop (Сверху): the tax is added to the amounts.
	OnTop Mode = "on_top"
	// None (Без НДС): the document has no tax.
	None Mode = "none"
)

// Input says what becomes of the tax of a purchase.
type Input string

const (
	// Deduct (К вычету): the tax is deducted and is no part of the cost.
	Deduct Input = "deduct"
	// Cost (В стоимость): the tax is not recovered and is part of the cost.
	Cost Input = "cost"
)

// CodeNoRate: a line has no rate to calculate the tax by.
const CodeNoRate = "TRADE_VAT_RATE_REQUIRED"

// Terms are the fields of a document the tax is calculated from and written
// to. An empty Mode, Input or line rate takes its default when the document
// is saved.
type Terms struct {
	Organization *id.ID
	Mode         *Mode
	Input        *Input // nil for a sale
	Lines        []Line
	// DocumentTotal is what the parties owe for the whole document: the sum of
	// the lines' totals.
	DocumentTotal *types.MinorUnits
	// PricesWithoutVAT makes OnTop the default mode of a VAT payer: the
	// document's prices come from a list of prices without the tax.
	PricesWithoutVAT bool
}

// Line is a line's part of Terms. Total is what the parties owe for it.
type Line struct {
	ItemID           id.ID
	Amount           types.MinorUnits
	RateID           **id.ID
	VATAmount, Total *types.MinorUnits
}

// Reader reads what the defaults and the calculation need in the document's
// transaction; the configuration's storage implements it
// (infrastructure/storage/postgres/vat_repo).
type Reader interface {
	// Payer tells whether the organization pays VAT.
	Payer(ctx context.Context, organization id.ID) (bool, error)
	// ItemRates gives the rate of each item: its own or the main one. An
	// item with neither is left out.
	ItemRates(ctx context.Context, items []id.ID) (map[id.ID]id.ID, error)
	// Percents gives the percent of each rate; 0 for an exempt one.
	Percents(ctx context.Context, rates []id.ID) (map[id.ID]types.Quantity, error)
}

// Rates are the percents of the rates of a document's lines.
type Rates map[id.ID]types.Quantity

// Apply fills the defaults of terms and calculates their lines.
func Apply(ctx context.Context, reader Reader, terms Terms) error {
	rates, err := Fill(ctx, reader, terms)
	if err != nil {
		return err
	}
	return Calculate(terms, rates)
}

// Fill gives terms their defaults: a VAT payer's amounts include the tax
// (or have it on top, when the prices are without it) and the tax of its
// purchases is deducted; anyone else's documents have no tax, and what a
// supplier charged is part of the cost. A line takes its item's rate, and
// a document without the tax has no rates.
func Fill(ctx context.Context, reader Reader, terms Terms) (Rates, error) {
	if *terms.Mode == "" || terms.Input != nil && *terms.Input == "" {
		if terms.Organization == nil {
			return nil, apperror.NewValidation("Укажите организацию").WithDetail("field", "organization_id")
		}
		payer, err := reader.Payer(ctx, *terms.Organization)
		if err != nil {
			return nil, err
		}
		if *terms.Mode == "" {
			switch {
			case !payer:
				*terms.Mode = None
			case terms.PricesWithoutVAT:
				*terms.Mode = OnTop
			default:
				*terms.Mode = Included
			}
		}
		if terms.Input != nil && *terms.Input == "" {
			*terms.Input = Cost
			if payer {
				*terms.Input = Deduct
			}
		}
	}
	switch *terms.Mode {
	case Included, OnTop:
	case None:
		for _, line := range terms.Lines {
			*line.RateID = nil
		}
		return Rates{}, nil
	default:
		return nil, apperror.NewValidation("Выберите, как учитывать НДС").WithDetail("field", "vat_mode")
	}
	if terms.Input != nil && *terms.Input != Deduct && *terms.Input != Cost {
		return nil, apperror.NewValidation("Выберите, что делать с входящим НДС").WithDetail("field", "input_vat")
	}
	return fillRates(ctx, reader, terms.Lines)
}

func fillRates(ctx context.Context, reader Reader, lines []Line) (Rates, error) {
	var items []id.ID
	for _, line := range lines {
		if *line.RateID == nil {
			items = append(items, line.ItemID)
		}
	}
	if len(items) > 0 {
		defaults, err := reader.ItemRates(ctx, items)
		if err != nil {
			return nil, err
		}
		for i, line := range lines {
			if *line.RateID != nil {
				continue
			}
			rate, ok := defaults[line.ItemID]
			if !ok {
				return nil, apperror.NewBusinessRule(CodeNoRate, fmt.Sprintf("Строка %d: укажите ставку НДС или назначьте основную ставку", i+1))
			}
			*line.RateID = &rate
		}
	}
	used := make([]id.ID, 0, len(lines))
	for _, line := range lines {
		used = append(used, **line.RateID)
	}
	if len(used) == 0 {
		return Rates{}, nil
	}
	return reader.Percents(ctx, used)
}

// Calculate writes the tax and the total of each line by its amount, and the
// total of the document.
func Calculate(terms Terms, rates Rates) error {
	if err := calculateLines(terms, rates); err != nil {
		return err
	}
	var total int64
	for _, line := range terms.Lines {
		var err error
		if total, err = types.CheckedAddInt64(total, int64(*line.Total)); err != nil {
			return apperror.NewValidation("Сумма документа превышает допустимое значение")
		}
	}
	*terms.DocumentTotal = types.MinorUnits(total)
	return nil
}

func calculateLines(terms Terms, rates Rates) error {
	for i, line := range terms.Lines {
		*line.VATAmount, *line.Total = 0, line.Amount
		if *terms.Mode == None {
			continue
		}
		percent, ok := rates[**line.RateID]
		if !ok {
			return apperror.NewBusinessRule(CodeNoRate, fmt.Sprintf("Строка %d: ставка НДС не найдена", i+1))
		}
		whole := vat_rate.Hundred
		if *terms.Mode == Included {
			whole += percent
		}
		tax, err := scale(line.Amount, percent, whole)
		if err == nil && *terms.Mode == OnTop {
			*line.Total, err = scale(line.Amount, vat_rate.Hundred+percent, vat_rate.Hundred)
		}
		if err != nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: сумма с НДС превышает допустимое значение", i+1))
		}
		*line.VATAmount = tax
	}
	return nil
}

// ConvertPrice restates a price for a document of the mode: a list's price
// with or without the tax becomes the one the document's amounts are counted
// in. A document without the tax takes the price as it is.
func ConvertPrice(price types.MinorUnits, withoutVAT bool, mode Mode, percent types.Quantity) (types.MinorUnits, error) {
	switch {
	case withoutVAT && mode == Included:
		return scale(price, vat_rate.Hundred+percent, vat_rate.Hundred)
	case !withoutVAT && mode == OnTop:
		return scale(price, vat_rate.Hundred, vat_rate.Hundred+percent)
	default:
		return price, nil
	}
}

// scale is amount × part / whole, rounded half away from zero.
func scale(amount types.MinorUnits, part, whole types.Quantity) (types.MinorUnits, error) {
	product := decimal.NewFromInt(int64(amount)).Mul(decimal.NewFromInt(part.Int64Scaled()))
	result := product.DivRound(decimal.NewFromInt(whole.Int64Scaled()), 0).BigInt()
	if !result.IsInt64() {
		return 0, errors.New("amount outside int64 range")
	}
	return types.MinorUnits(result.Int64()), nil
}
