//go:build integration

package content_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_surplus"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const itemCatalogPath = "/all/catalog/items"

func TestStockOnlyDocumentsRejectServicesAndWork(t *testing.T) {
	f := newWarehouses(t)
	f.enable(t)
	service := f.call(t, http.MethodPost, itemCatalogPath, fields{"code": "DELIVERY", "name": "Доставка", "kind": "service"}, 201)
	work := f.call(t, http.MethodPost, itemCatalogPath, fields{"code": "WASH", "name": "Мойка", "kind": "work", "unit": "операция", "timeNorm": 0.5, "hourly": true}, 201)
	workID := id.MustParse(work["id"].(string))
	class, err := item.Read(f.ctx, item_repo.Reader{ReadOnly: true}, []id.ID{workID, f.oil})
	require.NoError(t, err)
	require.Equal(t, item.Classification{Kind: item.Work, Unit: "операция", TimeNorm: types.Quantity(types.QuantityScale / 2), Hourly: true}, class[workID])
	require.Equal(t, item.Goods, class[f.oil].Kind)

	when := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	purchase := fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}
	for _, tt := range []struct {
		def    entity.Definition
		header fields
		line   binLine
	}{
		{goods_receipt.Definition, purchase, f.line(1, "price", "100")},
		{supplier_order.Definition, purchase, f.line(1, "price", "100")},
		{stock_transfer.Definition, route(f.warehouse, f.other), f.line(1)},
		{stock_write_off.Definition, at(f.warehouse), f.line(1)},
		{stock_surplus.Definition, at(f.warehouse), f.line(1, "price", "100")},
		{stock_count.Definition, at(f.warehouse), binLine{"actual": 1}},
		{bin_transfer.Definition, at(f.warehouse), f.line(1, "toBinId", f.a)},
	} {
		t.Run(tt.def.Key, func(t *testing.T) {
			for _, row := range []fields{service, work} {
				tt.line["itemId"] = row["id"]
				message := f.refuse(t, item.CodeGoodsOnly, tt.def, when, tt.header, tt.line)
				require.Contains(t, message, "Строка 1")
			}
		})
	}
	f.holds(t, f.warehouse, 0)
}

func TestDraftKeepsTheKindOfItsItems(t *testing.T) {
	f := newWarehouses(t)
	path := itemCatalogPath + "/" + f.oil.String()
	body := fields{"name": "Масло", "kind": "service", "version": 1}
	updated := f.call(t, http.MethodPut, path, body, 200)
	body["kind"], body["version"] = "goods", updated["version"]
	updated = f.call(t, http.MethodPut, path, body, 200)
	receipt := f.body(goods_receipt.Definition, f.line(1, "price", "120"))
	stored := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), receipt, 201)

	body["kind"], body["version"] = "service", updated["version"]
	f.refused(t, http.MethodPut, path, body, 422, item.CodeClassificationLocked)
	require.Equal(t, "goods", f.call(t, http.MethodGet, path, nil, 200)["kind"])

	service := f.call(t, http.MethodPost, itemCatalogPath, fields{"code": "DELIVERY", "name": "Доставка", "kind": "service"}, 201)
	receipt["version"] = stored["version"]
	receipt["goods"] = []binLine{f.line(1, "itemId", service["id"], "price", "120")}
	f.refused(t, http.MethodPut, pathOf(goods_receipt.Definition, stored), receipt, 422, item.CodeGoodsOnly)
}

func TestPriceSettingKeepsThePricingMethodOfWork(t *testing.T) {
	f := newWarehouses(t)
	work := fields{"code": "WASH", "name": "Мойка", "kind": "work", "timeNorm": 0.5, "hourly": true}
	created := f.call(t, http.MethodPost, itemCatalogPath, work, 201)
	path := itemCatalogPath + "/" + created["id"].(string)
	retail := f.createPriceType(t, f.priceTypeRouter(t), "Розница", f.currency, true)
	prices := f.priceSettingBody(retail)
	prices["prices"] = []fields{{"itemId": created["id"], "price": "120"}}
	f.call(t, http.MethodPost, documentPath(price_setting.Definition), withPosting(prices), 201)

	work["version"], work["hourly"] = created["version"], false
	f.refused(t, http.MethodPut, path, work, 422, item.CodeClassificationLocked)
	work["hourly"], work["timeNorm"] = true, 0.75
	f.call(t, http.MethodPut, path, work, 200)
}
