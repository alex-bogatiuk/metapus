package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/exchange_rate"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func registerSupplierPrices(reg *registry.Registry) {
	reg.RegisterInformation(purchaseList{supplier_prices.Register})
}

type purchaseList struct{ information.Declared }

func (p purchaseList) Edit(ctx context.Context, original, record information.Record) error {
	if record != nil {
		r := record.(*supplier_prices.Record)
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return apperror.NewForbidden("Нет доступа к закупочным ценам")
		}
		if err := reads.RequireFields(ctx, "item", "kind", "unit", "is_folder"); err != nil {
			return err
		}
		if _, err := reads.ReadOne(ctx, "item", r.ItemID); err != nil {
			return err
		}
		products, err := (item_repo.Reader{}).Items(ctx, []id.ID{r.ItemID})
		if err != nil {
			return err
		}
		product := products[r.ItemID]
		if product.Kind != item.Goods {
			return apperror.NewValidation("Выберите товар")
		}
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			return err
		}
		if err := r.Validate(product.Unit, loc); err != nil {
			return err
		}
	}
	return p.Declared.Edit(ctx, original, record)
}

func priceSupplierOrder(ctx context.Context, order, stored *supplier_order.SupplierOrder) error {
	return order.PriceGoods(ctx, stored, purchasePrices, exchange_rate.NewService(registers.NewExchangeRateRepo()), vat_repo.Reader{})
}

func purchasePrices(ctx context.Context, order *supplier_order.SupplierOrder, items []id.ID) (map[id.ID]supplier_prices.Record, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || reads.RequireFields(ctx, supplier_order.Definition.Key, "goods.price", "goods.amount", "goods.item_id", "supplier_id", "currency_id") != nil ||
		reads.RequireFields(ctx, "item", "unit") != nil || reads.RequireFields(ctx, supplier_prices.Register.Key(), "period", "supplier_id", "item_id", "unit", "currency_id", "valid_until", "price", "without_vat") != nil {
		for _, line := range order.Goods {
			if line.RefreshPrice {
				return nil, apperror.NewForbidden("Нет доступа к закупочным ценам")
			}
		}
		return nil, nil
	}
	if _, err := reads.ReadOne(ctx, "counterparty", order.SupplierID); err != nil {
		return nil, err
	}
	products, err := reads.ReadIDs(ctx, "item", items)
	if err != nil {
		return nil, err
	}
	units := make(map[id.ID]string, len(products))
	for _, product := range products {
		units[product.ID], _ = product.Fields["unit"].(string)
	}
	filter := information.Filter{"supplier_id": order.SupplierID, "item_id": items}
	if order.PriceCurrencyID != nil {
		filter["currency_id"] = *order.PriceCurrencyID
	}
	records, err := supplier_prices.Register.SliceLast(ctx, order.Date, filter)
	if err != nil {
		return nil, err
	}
	records, err = readaccess.ReadableRecords(ctx, reads, supplier_prices.Register.Key(), records, "supplier_id", "item_id", "unit", "currency_id", "valid_until", "price", "without_vat")
	if err != nil {
		return nil, err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	return supplier_prices.Select(records, order.SupplierID, units, types.DateOf(order.Date, loc), loc, order.CurrencyID, order.PriceCurrencyID)
}
