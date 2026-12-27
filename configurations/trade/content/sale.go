package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/contract_trade_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/goods_issue_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
)

// prepareIssue keeps the terms of the source order. A direct sale of services
// or work can also take a missing price from the contract or main price list.
func prepareIssue(priceTypes price_type.Reader, pricer pricing.LinePricer) func(context.Context, *goods_issue.GoodsIssue, *goods_issue.GoodsIssue) error {
	return func(ctx context.Context, doc, stored *goods_issue.GoodsIssue) error {
		terms, err := issueOrderTerms(ctx, doc.CustomerOrderID)
		if err != nil {
			return err
		}
		if err := pricing.PrepareSale(ctx, item_repo.Reader{}, doc.SaleLines(), stored.SaleLines(), terms); err != nil {
			return err
		}
		if err := pricing.FillAmounts(doc.PricedLines()); err != nil {
			return err
		}
		if doc.CustomerOrderID != nil {
			return nil
		}
		return doc.FillServicePrices(ctx, contract_trade_repo.Reader{}, priceTypes, vat_repo.Reader{}, pricer)
	}
}

// A user allowed to enter an order code may still lack access to its terms.
func issueOrderTerms(ctx context.Context, order *id.ID) (map[int]pricing.SaleTerms, error) {
	if order == nil {
		return nil, nil
	}
	if _, ok := readaccess.FromContext(ctx); ok {
		keys, err := readableWith(ctx, customer_order.Definition.Key, []id.ID{*order}, "goods.code", "goods.item_id", "goods.unit", "goods.time_norm")
		if apperror.IsForbidden(err) {
			return nil, nil
		}
		if err != nil || len(keys) == 0 {
			return nil, err
		}
	}
	return goods_issue_repo.StoredLines{}.OrderTerms(ctx, *order)
}
