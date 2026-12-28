// Package pricing defines how the base configuration prices document lines.
package pricing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/item_prices"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Query supplies the document header and all lines, including priced lines.
type Query struct {
	Workshop       bool // work order or its supply order
	Date           time.Time
	PriceTypeID    *id.ID // nil if the document has no price type
	CurrencyID     id.ID
	OrganizationID *id.ID
	WarehouseID    id.ID
	CustomerID     id.ID
	PayerID        *id.ID // nil when the customer pays
	ContractID     *id.ID
	Lines          []Line
}

// Line describes an item and its current price. LineID correlates the answer.
type Line struct {
	LineID   id.ID
	ItemID   id.ID
	Quantity types.Quantity
	Price    types.MinorUnits
}

// LinePrice is the calculated price in the document currency's minor units,
// with VAT or without it as the price type states (price_type.WithoutVAT);
// without a price type, as the document's own amounts are counted.
type LinePrice struct {
	Price types.MinorUnits
}

// LinePricer prices lines with a zero price. It answers by LineID for those
// lines only and omits any line it cannot price.
//
// Implementations read tenant data through the document's write transaction,
// independently of the user's readaccess permissions. They must stay read-only,
// without external calls, catalog locks or SELECT FOR SHARE / FOR UPDATE.
// Return a generic internal error with the cause wrapped using %w. Keep
// prices, markups and formulas out of the error text. The platform logs the
// cause. The query contains only base fields of the document and its lines.
type LinePricer interface {
	LinePrices(ctx context.Context, q Query) (map[id.ID]LinePrice, error)
}

// RegisterPrices looks up the selected price type on the order date in
// item_prices and uses prices in the order currency.
type RegisterPrices struct{ Types price_type.Lookup }

func (r RegisterPrices) LinePrices(ctx context.Context, q Query) (map[id.ID]LinePrice, error) {
	if q.PriceTypeID == nil {
		return nil, nil
	}
	items := make([]id.ID, 0, len(q.Lines))
	for _, line := range q.Lines {
		if line.Price.IsZero() {
			items = append(items, line.ItemID)
		}
	}
	if len(items) == 0 {
		return nil, nil
	}
	rule, err := price_type.RuleFor(ctx, r.Types, *q.PriceTypeID)
	if err != nil {
		return nil, apperror.NewInternal(fmt.Errorf("line_prices: resolve price type: %w", err))
	}
	prices, err := item_prices.Register.SliceLast(ctx, q.Date, information.Filter{
		"price_type_id": rule.Root,
		"item_id":       items,
	})
	if err != nil {
		return nil, apperror.NewInternal(fmt.Errorf("line_prices: read item price register: %w", err))
	}
	byItem := make(map[id.ID]LinePrice, len(prices))
	for _, price := range prices {
		if price.CurrencyID == q.CurrencyID {
			value, err := rule.Apply(price.Price)
			if err != nil {
				return nil, apperror.NewInternal(fmt.Errorf("line_prices: calculate item price: %w", err))
			}
			byItem[price.ItemID] = LinePrice{Price: value}
		}
	}
	result := make(map[id.ID]LinePrice, len(items))
	for _, line := range q.Lines {
		if price, ok := byItem[line.ItemID]; ok && line.Price.IsZero() {
			result[line.LineID] = price
		}
	}
	return result, nil
}

// PricedLine is the price and amount of a document's line.
type PricedLine struct {
	Quantity      types.Quantity
	Price, Amount *types.MinorUnits
}

// FillAmounts gives each line the one of its price and amount it came
// without: the amount is price × quantity, the price is amount / quantity.
// Given both, the line keeps them, even when they differ: 3 pieces for
// 1000.00 cost 333.33 each, and what is owed is the amount.
func FillAmounts(lines []PricedLine) error {
	for i, line := range lines {
		if !line.Quantity.IsPositive() {
			continue
		}
		var err error
		switch {
		case line.Price.IsPositive() && line.Amount.IsZero():
			*line.Amount, err = LineAmount(*line.Price, line.Quantity)
		case line.Price.IsZero() && line.Amount.IsPositive():
			*line.Price, err = linePrice(*line.Amount, line.Quantity)
		}
		if err != nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена или сумма превышает допустимое значение", i+1))
		}
	}
	return nil
}

// linePrice is amount / quantity rounded as LineAmount rounds.
func linePrice(amount types.MinorUnits, quantity types.Quantity) (types.MinorUnits, error) {
	return minorUnits(decimal.NewFromInt(int64(amount)).Mul(decimal.NewFromInt(types.QuantityScale)).
		DivRound(decimal.NewFromInt(quantity.Int64Scaled()), 0))
}

// RestAmount is what a line of amount for quantity at price charges for left
// of it, the rest having been shipped. The shipped part was charged at the
// price, so the rest takes what remains of the amount: of 3 pieces for 100.00
// shipped singly the last costs 33.34. An amount agreed apart from the price
// is divided by the quantity.
func RestAmount(price, amount types.MinorUnits, quantity, left types.Quantity) (types.MinorUnits, error) {
	if left == quantity {
		return amount, nil
	}
	perUnit, err := linePrice(amount, quantity)
	if err != nil {
		return 0, err
	}
	if perUnit != price {
		return proportion.Of(amount, left, quantity)
	}
	shipped, err := LineAmount(price, quantity-left)
	if err != nil {
		return 0, err
	}
	return max(amount-shipped, 0), nil
}

// LineAmount multiplies a price in minor units by a scaled quantity and
// rounds to the nearest minor unit, with halves rounded away from zero.
func LineAmount(price types.MinorUnits, quantity types.Quantity) (types.MinorUnits, error) {
	product := decimal.NewFromInt(int64(price)).Mul(decimal.NewFromInt(quantity.Int64Scaled()))
	return minorUnits(product.DivRound(decimal.NewFromInt(types.QuantityScale), 0))
}

func minorUnits(value decimal.Decimal) (types.MinorUnits, error) {
	result := value.BigInt()
	if !result.IsInt64() {
		return 0, errors.New("line amount outside int64 range")
	}
	return types.MinorUnits(result.Int64()), nil
}
