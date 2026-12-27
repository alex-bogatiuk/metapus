package customer_order

import (
	"context"
	"net/http"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/contract_trade"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// PickRow is what the catalog in the order's form shows of an item.
type PickRow struct {
	// Free is the free stock of the order's organization in its warehouse:
	// what is reserved, for this order too, is not in it.
	Free *types.Quantity `json:"free,omitempty" meta:"label:Свободно"`
	// Price is what a line of one piece without a price gets when the order
	// is saved; nil when there is none.
	Price *types.MinorUnits `json:"price,omitempty" meta:"label:Цена"`
}

// PickAnswer is what PickItems tells of the items: their rows, the columns
// (json names) the user may not see and what to fill in to see the rest.
type PickAnswer struct {
	Rows          map[id.ID]PickRow
	Hidden, Notes []string
}

// PickAccess tells what of PickRow the user may see.
type PickAccess interface {
	MayReadStock(ctx context.Context, organization id.ID) bool
	MayReadPrices(ctx context.Context) bool
}

// PickSources are the readers PickItems takes the columns from: the ones the
// order's save uses. Pricer is asked at each call, since an add-on may replace
// it after the order is declared.
type PickSources struct {
	Access      PickAccess
	Items       item.Reader
	Settlements settlement_parties.Reader
	Contracts   contract_trade.Reader
	PriceTypes  price_type.Reader
	Taxes       vat.Reader
	Pricer      func() pricing.LinePricer
}

// PickItems fills the catalog's columns for an order as the form holds it;
// isNew tells one that was never saved. An order that lacks something, a warehouse say, shows the other column and a
// note on what to choose.
func PickItems(from PickSources) func(ctx context.Context, order *CustomerOrder, isNew bool, items []id.ID) (PickAnswer, error) {
	return func(ctx context.Context, order *CustomerOrder, isNew bool, items []id.ID) (PickAnswer, error) {
		answer := PickAnswer{Rows: make(map[id.ID]PickRow, len(items))}
		// note keeps a refusal meant for the user and passes on a failure.
		note := func(err error) error {
			refusal, ok := apperror.AsAppError(err)
			if !ok || refusal.HTTPStatus >= http.StatusInternalServerError {
				return err
			}
			for _, known := range answer.Notes {
				if known == refusal.Message {
					return nil
				}
			}
			answer.Notes = append(answer.Notes, refusal.Message)
			return nil
		}

		if order.OrganizationID == nil && isNew {
			organization, err := settlement_parties.DefaultOrganization(ctx, from.Settlements)
			if err != nil {
				if err := note(err); err != nil {
					return answer, err
				}
			}
			order.OrganizationID = organization
		}
		classes, err := from.Items.Items(ctx, items)
		if err != nil {
			return answer, err
		}
		goods := make([]id.ID, 0, len(items))
		for _, key := range items {
			if pricing.Stocked(classes[key].Kind) {
				goods = append(goods, key)
			}
		}
		free, err := pickStock(ctx, from.Access, order, goods, &answer)
		if err != nil {
			return answer, err
		}
		var prices map[id.ID]types.MinorUnits
		switch {
		case order.WorkOrderID != nil:
			answer.Notes = append(answer.Notes, "Цен нет: покупатель платит по заказ-наряду")
		case !from.Access.MayReadPrices(ctx):
			answer.Hidden = append(answer.Hidden, "price")
		case id.IsNil(order.CurrencyID):
			answer.Notes = append(answer.Notes, "Выберите валюту, чтобы увидеть цены")
		default:
			if prices, err = pickPrices(ctx, from, order, isNew, items, classes); err != nil {
				if err := note(err); err != nil {
					return answer, err
				}
			} else if len(prices) == 0 && order.PriceTypeID == nil {
				answer.Notes = append(answer.Notes, "Выберите вид цен, чтобы увидеть цены")
			}
		}
		for _, item := range items {
			var row PickRow
			if free != nil && pricing.Stocked(classes[item].Kind) {
				row.Free = new(free[item])
			}
			if price, ok := prices[item]; ok {
				row.Price = &price
			}
			answer.Rows[item] = row
		}
		return answer, nil
	}
}

// pickStock is the free stock of the items, nil when the order does not tell
// whose and where or the user may not see it.
func pickStock(ctx context.Context, access PickAccess, order *CustomerOrder, items []id.ID, answer *PickAnswer) (map[id.ID]types.Quantity, error) {
	if order.OrganizationID == nil {
		return nil, nil
	}
	if !access.MayReadStock(ctx, *order.OrganizationID) {
		answer.Hidden = append(answer.Hidden, "free")
		return nil, nil
	}
	if len(items) == 0 {
		return nil, nil
	}
	if id.IsNil(order.Warehouse()) {
		answer.Notes = append(answer.Notes, "Выберите склад, чтобы увидеть свободный остаток")
		return nil, nil
	}
	free := make(map[id.ID]types.Quantity, len(items))

	balances, err := stock.Register.Balances(ctx, accumulation.Filter{
		"organization_id": *order.OrganizationID, "warehouse_id": order.Warehouse(), "customer_order_id": stock.Free(), "item_id": items,
	})
	if err != nil {
		return nil, err
	}
	for _, b := range balances {
		free[b.ItemID] += b.Quantity
	}
	return free, nil
}

// pickPrices prices one piece of each item as saving the order would
// (BeforeSave): by its price type, the contract's or the main one, in the
// order's VAT mode. It leaves the price type it took on the order.
func pickPrices(ctx context.Context, from PickSources, order *CustomerOrder, isNew bool, items []id.ID, classes map[id.ID]item.Classification) (map[id.ID]types.MinorUnits, error) {
	if err := ApplyContractPriceType(ctx, from.Contracts, order, isNew); err != nil {
		return nil, err
	}
	// A stored order keeps a price type marked for deletion since.
	priceType, err := ApplyPriceType(ctx, from.PriceTypes, order, isNew, order.PriceTypeID)
	if err != nil {
		return nil, err
	}
	order.Goods = make([]GoodsLine, len(items))
	for i, item := range items {
		order.Goods[i] = GoodsLine{LineID: id.New(), LineNo: i + 1, ItemID: item, Quantity: types.Quantity(types.QuantityScale)}
		if c := classes[item]; c.Hourly {
			order.Goods[i].TimeNorm = c.TimeNorm
		}
	}
	terms := order.VATTerms()
	terms.PricesWithoutVAT = priceType.WithoutVAT
	rates, err := vat.Fill(ctx, from.Taxes, terms)
	if err != nil {
		return nil, err
	}
	if err := FillPrices(ctx, from.Pricer(), order, priceType, rates); err != nil {
		return nil, err
	}
	prices := make(map[id.ID]types.MinorUnits, len(items))
	for _, line := range order.Goods {
		if line.Price.IsPositive() {
			prices[line.ItemID] = line.Price
		}
	}
	return prices, nil
}
