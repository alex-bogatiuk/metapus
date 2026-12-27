//go:build integration

package content_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestServiceSales(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	service, work := id.New(), id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,kind,unit,time_norm,hourly) VALUES
 ($1,'SRV','Доставка','service','усл.',0,false), ($2,'WRK','Замена','work','операция',12500,true)`, service, work)
	setting := f.priceSettingBody(f.createPriceType(t, router, "Основная", f.currency, true))
	setting["number"], setting["date"], setting["postImmediately"] = "ТАРИФ", "2026-11-25T09:00:00Z", true
	setting["prices"] = []fields{{"itemId": work, "price": "12000"}, {"itemId": service, "price": "1000"}}
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(price_setting.Definition), setting, 201)
	orders, issues := documentPath(customer_order.Definition), documentPath(goods_issue.Definition)
	body := f.documentBody(customer_order.Definition, "УСЛ-1")
	delete(body, "warehouseId")
	delete(body, "goods")
	pick := callDocument(t, router, f.ctx, http.MethodPost, orders+"/pick-columns/goods", fields{"new": true, "document": body, "itemIds": []id.ID{work, service}}, 200)
	require.Empty(t, pick["notes"])
	require.Equal(t, fields{"price": "15000"}, pick["rows"].(fields)[work.String()])
	body["goods"] = []fields{{"itemId": work, "quantity": 2}, {"itemId": service, "quantity": 1}}
	body["stateId"], body["postImmediately"] = order_state.Working, true
	order := callDocument(t, router, f.ctx, http.MethodPost, orders, body, 201)
	line := goodsOf(order)[0]
	require.Equal(t, "work", line["itemKind"])
	require.Equal(t, "операция", line["unit"])
	require.Equal(t, 1.25, line["timeNorm"])
	require.Equal(t, "12000", line["tariff"])
	require.Equal(t, "15000", line["price"])
	require.Equal(t, "30000", line["amount"])
	key := id.MustParse(order["id"].(string))
	require.Equal(t, pieces(2), f.awaited(t, work, key))
	supply, err := demand_repo.Reader{}.Supply(f.ctx, f.organization, key)
	require.NoError(t, err)
	require.Empty(t, supply)
	f.exec(t, `UPDATE cat_items SET time_norm=20000 WHERE id=$1`, work)
	draft := callDocument(t, router, f.ctx, http.MethodGet, issues+"/based-on/customer_order/"+key.String(), nil, 200)
	issue := f.documentBody(goods_issue.Definition, "УСЛ-1")
	delete(issue, "warehouseId")
	issue["customerOrderId"], issue["postImmediately"] = key, true
	var lines []fields
	for _, row := range goodsOf(draft) {
		lines = append(lines, fields{"itemId": row["itemId"], "quantity": row["quantity"], "price": row["price"], "tariff": row["tariff"], "orderLine": row["orderLine"]})
	}
	issue["goods"] = lines
	sale := callDocument(t, router, f.ctx, http.MethodPost, issues, issue, 201)
	require.Equal(t, 1.25, goodsOf(sale)[0]["timeNorm"])
	require.Equal(t, "30000", goodsOf(sale)[0]["amount"])
	require.Equal(t, "1000", goodsOf(sale)[1]["amount"])
	require.Zero(t, f.awaited(t, work, key))
	var revenue int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT sum(revenue+vat_amount) FROM reg_sales_movements WHERE recorder_id=$1 AND warehouse_id=$2`, sale["id"], id.Nil()).Scan(&revenue))
	require.Equal(t, 31000, revenue)
	for _, table := range []string{"reg_stock_movements", "reg_bin_stock_movements"} {
		var count int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM "+table+" WHERE item_id IN ($1,$2)", service, work).Scan(&count))
		require.Zero(t, count)
	}
	direct := f.documentBody(goods_issue.Definition, "УСЛ-2")
	delete(direct, "warehouseId")
	direct["postImmediately"] = true
	direct["goods"] = []fields{{"itemId": work, "quantity": 1}, {"itemId": work, "quantity": 2, "tariff": "1250"}}
	sale = callDocument(t, router, f.ctx, http.MethodPost, issues, direct, 201)
	require.Equal(t, "24000", goodsOf(sale)[0]["amount"])
	require.Equal(t, "5000", goodsOf(sale)[1]["amount"])
	for _, bad := range []fields{{"itemId": f.oil, "quantity": 1}, {"itemId": service, "quantity": 1, "reserve": 1}, {"itemId": service, "quantity": 1, "tariff": "500"}} {
		body["number"], body["goods"] = "ОШИБКА", []fields{bad}
		callDocument(t, router, f.ctx, http.MethodPost, orders, body, 400)
	}
}

func TestMixedSaleCostsOnlyTheGoods(t *testing.T) {
	f := newCostFixture(t)
	f.bought(t, day(11, 10), 10, 10000)
	work := id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,kind,unit,time_norm) VALUES ($1,'FIXED','Демонтаж','work','операция',5000)`, work)
	router := f.priceTypeRouter(t)
	sale := f.documentBody(goods_issue.Definition, "СМЕШ-1")
	sale["postImmediately"] = true
	sale["goods"] = []fields{{"itemId": f.oil, "quantity": 2, "price": "2000"}, {"itemId": work, "quantity": 1, "price": "4000"}}
	posted := callDocument(t, router, f.ctx, http.MethodPost, documentPath(goods_issue.Definition), sale, 201)
	require.Equal(t, "4000", goodsOf(posted)[1]["amount"])
	require.Equal(t, pieces(8), f.stock(t, f.oil))
	require.Zero(t, f.stock(t, work))
	require.NoError(t, store(f, f.closings, f.closing(day(11, 30))))
	require.EqualValues(t, 2000, f.costOfSales(t, 11)[f.supplier])
	var count int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM reg_sales_movements WHERE item_id=$1 AND warehouse_id=$2 AND cost=0 AND revenue+vat_amount=4000`, work, id.Nil()).Scan(&count))
	require.Equal(t, 1, count)
}
