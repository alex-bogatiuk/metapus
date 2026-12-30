package stock_surplus

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Complete gives the lines without a price what such goods cost, then every
// line its amount and the document its total.
func Complete(ctx context.Context, e *StockSurplus) error {
	if err := e.fillPrices(ctx); err != nil {
		return err
	}
	if err := pricing.FillAmounts(e.PricedLines()); err != nil {
		return err
	}
	e.TotalAmount = 0
	for _, line := range e.Goods {
		if e.TotalAmount += line.Amount; e.TotalAmount.IsNegative() {
			return apperror.NewValidation("Сумма документа превышает допустимое значение")
		}
	}
	return nil
}

// fillPrices prices the lines that have neither a price nor an amount: at the
// average cost of the stock at the document's date, of its warehouse or else
// of the organization, and goods no closed month has cost for at what they were
// bought for within a year. A line of goods never bought stays without a price.
func (e *StockSurplus) fillPrices(ctx context.Context) error {
	var items []id.ID
	for _, line := range e.Goods {
		if line.Price.IsZero() && line.Amount.IsZero() {
			items = append(items, line.ItemID)
		}
	}
	if len(items) == 0 {
		return nil
	}
	own := accumulation.Filter{"organization_id": *e.OrganizationID, "currency_id": e.CurrencyID, "item_id": items}
	here, everywhere, bought := averages{}, averages{}, averages{}
	costs, err := inventory_cost.Register.BalancesAt(ctx, e.Date, own)
	if err != nil {
		return err
	}
	for _, c := range costs {
		everywhere.add(costKey{c.ItemID, c.CharacteristicID}, c.Quantity, c.Amount)
		if c.WarehouseID == e.WarehouseID && !c.InWorkshop() {
			here.add(costKey{c.ItemID, c.CharacteristicID}, c.Quantity, c.Amount)
		}
	}
	purchased, err := purchases.Register.Turnovers(ctx, e.Date.AddDate(-1, 0, 0), e.Date, own)
	if err != nil {
		return err
	}
	for _, p := range purchased {
		bought.add(costKey{p.ItemID, p.CharacteristicID}, p.Quantity, p.Amount)
	}
	for i := range e.Goods {
		line := &e.Goods[i]
		if !line.Price.IsZero() || !line.Amount.IsZero() {
			continue
		}
		key := costKey{line.ItemID, analytics.RefOf(line.CharacteristicID)}
		for _, known := range []averages{here, everywhere, bought} {
			if line.Price, err = known.price(key); err != nil {
				return err
			}
			if !line.Price.IsZero() {
				break
			}
		}
	}
	return nil
}

type costKey struct{ item, char id.ID }

// averages are quantities of (item, characteristic) with what they cost.
type averages map[costKey]*average

type average struct {
	quantity types.Quantity
	amount   types.MinorUnits
}

func (a averages) add(key costKey, quantity types.Quantity, amount types.MinorUnits) {
	if a[key] == nil {
		a[key] = &average{}
	}
	a[key].quantity += quantity
	a[key].amount += amount
}

// price is what one unit costs, zero when it is not known.
func (a averages) price(key costKey) (types.MinorUnits, error) {
	known, ok := a[key]
	if !ok {
		return 0, nil
	}
	var price types.MinorUnits
	err := pricing.FillAmounts([]pricing.PricedLine{{Quantity: known.quantity, Price: &price, Amount: &known.amount}})
	return price, err
}

// FromStockCount fills a surplus with what the count has found and no surplus
// has taken yet, at the moment of the count, with the prices saving it would
// give.
func FromStockCount(access stock_count.Access, entered stock_count.Entered, currency func(context.Context) (id.ID, error)) func(context.Context, *stock_count.StockCount, *StockSurplus) error {
	return func(ctx context.Context, count *stock_count.StockCount, doc *StockSurplus) error {
		rest, err := count.Rest(ctx, access, entered, stock_count.Surplus)
		if err != nil {
			return err
		}
		if len(rest) == 0 {
			return apperror.NewValidation("По инвентаризации нечего приходовать: излишков нет или они уже есть в других оприходованиях")
		}
		doc.Date, doc.WarehouseID, doc.OrganizationID = count.Date, count.WarehouseID, new(*count.OrganizationID)
		if doc.CurrencyID, err = currency(ctx); err != nil {
			return err
		}
		doc.Goods = make([]GoodsLine, len(rest))
		for i, r := range rest {
			doc.Goods[i] = GoodsLine{
				LineID: id.New(), LineNo: i + 1,
				ItemID: r.ItemID, CharacteristicID: r.CharacteristicID, SeriesID: r.SeriesID,
				BinID: r.BinID, Quantity: r.Quantity,
			}
		}
		return Complete(ctx, doc)
	}
}
