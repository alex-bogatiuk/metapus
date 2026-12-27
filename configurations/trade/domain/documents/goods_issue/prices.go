package goods_issue

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/contract_trade"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
)

// FillServicePrices uses the same price selection and VAT conversion as an
// order, without changing explicitly agreed prices or pricing stock items.
func (e *GoodsIssue) FillServicePrices(ctx context.Context, contracts contract_trade.Reader, prices price_type.Reader, taxes vat.Reader, pricer pricing.LinePricer) error {
	order := &customer_order.CustomerOrder{
		Document: e.Document, OrganizationID: e.OrganizationID, CustomerID: e.CustomerID,
		PayerID: e.PayerID, ContractID: e.ContractID, WarehouseID: e.WarehouseID,
		CurrencyID: e.CurrencyID, VATMode: e.VATMode,
	}
	var indices []int
	for i, line := range e.Goods {
		if pricing.Stocked(line.ItemKind) || !line.Price.IsZero() || !line.Amount.IsZero() {
			continue
		}
		indices = append(indices, i)
		order.Goods = append(order.Goods, customer_order.GoodsLine{
			LineID: line.LineID, LineNo: line.LineNo, ItemID: line.ItemID,
			Quantity: line.Quantity, TimeNorm: line.TimeNorm, VATRateID: line.VATRateID,
		})
	}
	if len(indices) == 0 {
		return nil
	}
	if err := customer_order.ApplyContractPriceType(ctx, contracts, order, true); err != nil {
		return err
	}
	priceType, err := customer_order.ApplyPriceType(ctx, prices, order, true, nil)
	if err != nil {
		return err
	}
	terms := order.VATTerms()
	terms.PricesWithoutVAT = priceType.WithoutVAT
	rates, err := vat.Fill(ctx, taxes, terms)
	if err != nil {
		return err
	}
	if err := customer_order.FillPrices(ctx, pricer, order, priceType, rates); err != nil {
		return err
	}
	e.VATMode = order.VATMode
	for i, idx := range indices {
		line := &e.Goods[idx]
		priced := order.Goods[i]
		line.Price, line.Tariff, line.Amount, line.VATRateID = priced.Price, priced.Tariff, priced.Amount, priced.VATRateID
	}
	return nil
}
