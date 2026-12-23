// Package vat is VAT (НДС) in the trade documents: what a line's amount
// means, the rate, the tax and the total of each line, and whether the tax
// of a purchase is deducted. The documents keep all of it, so a later change
// of the organization's policy, of an item's rate or of the law leaves the
// posted ones as they are.
package vat

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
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
	// SupplierTax keeps the tax a line comes with, when it is about the
	// calculated one: the supplier's document rounds it its own way. A line
	// without a tax gets the calculated one.
	SupplierTax bool
	// Stored are the lines as the document was saved last. A line that comes
	// with its old tax for a new amount, rate or mode is calculated again.
	Stored map[id.ID]StoredLine
}

// StoredLine is what the tax of a saved line stands for.
type StoredLine struct {
	Mode              Mode
	RateID            *id.ID
	Amount, VATAmount types.MinorUnits
}

// Line is a line's part of Terms. Total is what the parties owe for it.
type Line struct {
	LineID           id.ID          // with Terms.Stored
	Quantity         types.Quantity // with Terms.SupplierTax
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
// total of the document. With Terms.SupplierTax a line may keep the tax it
// comes with.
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
		given := *line.VATAmount
		*line.VATAmount, *line.Total = 0, line.Amount
		if *terms.Mode == None {
			if terms.SupplierTax && given != 0 && !terms.follows(line, given, 0) {
				return apperror.NewValidation(fmt.Sprintf("Строка %d: документ без НДС, очистите сумму НДС", i+1))
			}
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
		tax, err := proportion.Of(line.Amount, percent, whole)
		if err == nil && *terms.Mode == OnTop {
			*line.Total, err = proportion.Of(line.Amount, vat_rate.Hundred+percent, vat_rate.Hundred)
		}
		if err != nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: сумма с НДС превышает допустимое значение", i+1))
		}
		if terms.SupplierTax && given != 0 && given != tax && !terms.follows(line, given, tax) {
			if !isSupplierTax(*terms.Mode, line, given, tax) {
				return apperror.NewValidation(fmt.Sprintf("Строка %d: НДС не соответствует сумме и ставке. Исправьте его или очистите, тогда он посчитается сам", i+1))
			}
			tax = given
			if *terms.Mode == OnTop {
				total, err := types.CheckedAddInt64(int64(line.Amount), int64(tax))
				if err != nil {
					return apperror.NewValidation(fmt.Sprintf("Строка %d: сумма с НДС превышает допустимое значение", i+1))
				}
				*line.Total = types.MinorUnits(total)
			}
		}
		*line.VATAmount = tax
	}
	return nil
}

// follows tells whether the given tax is only the one the line was saved
// with and what it stood for has changed: nobody entered it for the line as
// it is now.
func (t Terms) follows(line Line, given, tax types.MinorUnits) bool {
	stored, ok := t.Stored[line.LineID]
	if !ok || stored.VATAmount != given {
		return false
	}
	sameRate := (stored.RateID == nil) == (*line.RateID == nil) && (stored.RateID == nil || *stored.RateID == **line.RateID)
	return stored.Mode != *t.Mode || stored.Amount != line.Amount || !sameRate || !isSupplierTax(*t.Mode, line, given, tax)
}

// isSupplierTax tells whether the given tax can be the calculated one rounded
// another way: a supplier that rounds the price or the tax of one piece is
// off by up to a minor unit per piece.
func isSupplierTax(mode Mode, line Line, given, tax types.MinorUnits) bool {
	if given.IsNegative() || tax.IsZero() || mode == Included && given > line.Amount {
		return false
	}
	pieces := line.Quantity.Int64Scaled() / types.QuantityScale
	if line.Quantity.Int64Scaled()%types.QuantityScale > 0 {
		pieces++
	}
	return max(given-tax, tax-given) <= types.MinorUnits(max(pieces, 1))
}

// ConvertPrice restates a price for a document of the mode: a list's price
// with or without the tax becomes the one the document's amounts are counted
// in. A document without the tax takes the price as it is.
func ConvertPrice(price types.MinorUnits, withoutVAT bool, mode Mode, percent types.Quantity) (types.MinorUnits, error) {
	switch {
	case withoutVAT && mode == Included:
		return proportion.Of(price, vat_rate.Hundred+percent, vat_rate.Hundred)
	case !withoutVAT && mode == OnTop:
		return proportion.Of(price, vat_rate.Hundred, vat_rate.Hundred+percent)
	default:
		return price, nil
	}
}
