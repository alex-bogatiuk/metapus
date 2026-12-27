//go:build integration

package content_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestWorkOrderLifecycle(t *testing.T) {
	f := newBins(t)
	path := documentPath(work_order.Definition)
	work, person, team := id.New(), id.New(), id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'WO','Мойка','work','шт.')`, work)
	f.exec(t, `INSERT INTO cat_crews(id,code,name) VALUES ($1,'C','Смена')`, team)
	f.exec(t, `INSERT INTO cat_employees(id,code,name) VALUES ($1,'E','Иванов')`, person)
	works := []fields{{"itemId": work, "workCode": 11, "quantity": 1, "price": "1000"}, {"itemId": work, "workCode": 12, "quantity": 1, "price": "2000"}}
	people := []fields{{"workCode": 11, "employeeId": person, "share": 60}, {"workCode": 11, "crewId": team, "share": 30}, {"workCode": 12, "employeeId": person, "share": 100}}
	body := fields{"number": "WO1", "date": "2026-11-25T10:00:00Z", "organizationId": f.organization, "customerId": f.supplier, "currencyId": f.currency, "works": works, "performers": people, "stateId": workInProgress, "postImmediately": true}
	f.call(t, http.MethodPost, path, body, 422)
	f.setWorkOrders(t, true)
	f.exec(t, `UPDATE cat_organizations SET vat_payer=TRUE WHERE id=$1`, f.organization)
	body["vatMode"] = "on_top"
	body["stateId"] = workClosed
	people[1]["share"] = 40
	f.call(t, http.MethodPost, path, body, 422)
	people[1]["share"] = 30
	body["stateId"] = workInProgress
	order := f.call(t, http.MethodPost, path, body, 201)
	off := <-f.start(t, http.MethodPut, "/options/work_orders", fields{"enabled": false})
	require.Equal(t, 422, off.status, off.body)
	require.Equal(t, "3660", order["totalAmount"])
	require.Equal(t, "220", order["works"].([]any)[0].(fields)["vatAmount"])
	require.NotEmpty(t, order["startedAt"])
	key := order["id"].(string)
	repost := path + "/" + key + "/repost"
	delete(body, "postImmediately")
	body["version"] = order["version"]
	for i, l := range works {
		l["lineId"] = order["works"].([]any)[i].(fields)["lineId"]
	}
	works[0], works[1] = works[1], works[0]
	body["stateId"] = workCompleted
	require.Contains(t, f.call(t, http.MethodPut, repost, body, 400)["message"], "100%")
	people[1]["share"] = 40
	order = f.call(t, http.MethodPut, repost, body, 200)
	require.NotEmpty(t, order["completedAt"])
	require.Equal(t, works[0]["lineId"], order["works"].([]any)[0].(fields)["lineId"])
	require.Equal(t, float64(11), order["performers"].([]any)[0].(fields)["workCode"])
	body["version"], body["stateId"] = order["version"], workClosed
	order = f.call(t, http.MethodPut, repost, body, 200)
	require.NotEmpty(t, order["closedAt"])
	body["version"], body["stateId"] = order["version"], workInProgress
	clerk := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"document:work_order:read", "document:work_order:update", "document:work_order:post", "document:work_order:unpost"}})
	callDocument(t, f.router, clerk, http.MethodPut, repost, body, 403)
	order = f.call(t, http.MethodPut, repost, body, 200)
	require.Empty(t, order["closedAt"])
	require.Empty(t, order["completedAt"])
	var stages []string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT array_agg(status ORDER BY period) FROM reg_work_order_history WHERE work_order_id=$1`, key).Scan(&stages))
	require.Equal(t, []string{"in_progress", "completed", "closed", "in_progress"}, stages)
	filter := url.QueryEscape(`[{"field":"work_order_id","operator":"eq","value":"` + key + `"}]`)
	history := f.call(t, http.MethodGet, "/all/registers/work_order_history/records?filter="+filter, nil, 200)
	rows := history["items"].([]any)
	require.Len(t, rows, 4)
	require.Equal(t, "В работе", rows[0].(fields)["state"].(fields)["name"])
	require.Equal(t, "Закрыт", rows[1].(fields)["state"].(fields)["name"])
}

func TestWorkOrderEstimate(t *testing.T) {
	f := newBins(t)
	path := documentPath(work_order.Definition)
	f.setWorkOrders(t, true)
	work := id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,kind,unit,time_norm,hourly) VALUES ($1,'WO','Мойка','work','шт.',5000,true)`, work)
	prices := f.priceTypeRouter(t)
	setting := f.priceSettingBody(f.createPriceType(t, prices, "Розничная", f.currency, true))
	setting["number"], setting["date"], setting["postImmediately"] = "ТАРИФ", "2026-11-25T09:00:00Z", true
	setting["prices"] = []fields{{"itemId": work, "price": "2000"}, {"itemId": f.oil, "price": "300"}}
	callDocument(t, prices, f.ctx, http.MethodPost, documentPath(price_setting.Definition), setting, 201)
	body := fields{"date": "2026-11-25T10:00:00Z", "customerId": f.supplier, "currencyId": f.currency, "warehouseId": f.warehouse, "organizationId": f.organization}
	for _, tt := range []struct {
		part string
		item id.ID
		want fields
	}{
		{"works", work, fields{"price": "1000"}},
		{"goods", f.oil, fields{"free": 0.0, "price": "300"}},
		{"materials", f.oil, fields{"free": 0.0}},
	} {
		answer := f.call(t, http.MethodPost, path+"/pick-columns/"+tt.part, fields{"new": true, "document": body, "itemIds": []id.ID{tt.item}}, 200)
		require.Equal(t, tt.want, answer["rows"].(fields)[tt.item.String()], tt.part)
	}
	works := []fields{{"itemId": work, "quantity": 1}}
	body["number"], body["works"], body["goods"], body["materials"] = "WO2", works, []fields{{"itemId": f.oil, "quantity": 1}}, []fields{{"itemId": f.oil, "quantity": 2}}
	order := f.call(t, http.MethodPost, path, body, 201)
	require.Equal(t, "draft", order["status"])
	require.Equal(t, "1300", order["totalAmount"])
	line := order["works"].([]any)[0].(fields)
	require.Equal(t, line["workCode"], order["materials"].([]any)[0].(fields)["workCode"])
	f.exec(t, `UPDATE cat_items SET time_norm=20000 WHERE id=$1`, work)
	updatePath := path + "/" + order["id"].(string)
	works[0]["lineId"], works[0]["tariff"] = line["lineId"], line["tariff"]
	body["version"], body["priceTypeId"] = order["version"], order["priceTypeId"]
	works[0]["workCode"] = 99
	f.call(t, http.MethodPut, updatePath, body, 400)
	works[0]["workCode"] = line["workCode"]
	body["stateId"] = "01960000-0000-7000-8000-000000000105"
	saved := f.call(t, http.MethodPut, updatePath, body, 200)
	require.Equal(t, "1300", saved["totalAmount"])
	require.Equal(t, 0.5, saved["works"].([]any)[0].(fields)["timeNorm"])
	f.setWorkOrders(t, false)
	f.setWorkOrders(t, true)
	require.Equal(t, "cancelled", f.call(t, http.MethodGet, updatePath, nil, 200)["status"])
}
