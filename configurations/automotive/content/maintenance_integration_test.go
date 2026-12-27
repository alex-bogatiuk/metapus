//go:build integration

package content_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func TestMaintenanceEstimate(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, warehouse, oil := seedCustomerOrderRefs(t, db)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	var org, reason, kind id.ID
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT o.id,r.id,k.id FROM cat_organizations o,cat_repair_reasons r,cat_repair_kinds k WHERE o.is_default AND r.code='RR-1' AND k.code='RK-2'`).Scan(&org, &reason, &kind))
	var perms []string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, registry.RoleManager).Scan(&perms))
	manager := db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: perms})
	admin := serveTradeDocuments(t, db)
	for _, key := range []string{"work_orders", "auto_service"} {
		status, body := admin("PUT", "/options/"+key, `{"enabled":true}`)
		require.Equal(t, 200, status, body)
	}
	desk := serveTradeDocumentsAs(t, db, manager)
	makeID, model, diesel, petrol, car := id.New(), id.New(), id.New(), id.New(), id.New()
	dept, shop, pt := id.New(), id.New(), id.New()
	exec(`INSERT INTO cat_vehicle_makes(id,code,name) VALUES($1,'VW','Volkswagen')`, makeID)
	exec(`INSERT INTO cat_vehicle_models(id,code,name,owner_id) VALUES($1,'G','Golf',$2)`, model, makeID)
	exec(`INSERT INTO cat_vehicle_trims(id,code,name,owner_id) VALUES($1,'D','TDI',$3),($2,'P','TSI',$3)`, diesel, petrol, model)
	exec(`INSERT INTO cat_vehicles(id,code,name,proprietor_id,make_id,model_id,trim_id) VALUES($1,'V','Golf',$2,$3,$4,$5)`, car, customer, makeID, model, diesel)
	exec(`INSERT INTO cat_departments(id,code,name) VALUES($1,'D','Сервис')`, dept)
	exec(`INSERT INTO cat_workshops(id,code,name,owner_id) VALUES($1,'W','Ремзона',$2)`, shop, dept)
	exec(`INSERT INTO cat_price_types(id,code,name,currency_id) VALUES($1,'PT','Розница',$2)`, pt, currency)
	catalog := serveItems(t, db)
	create := func(route, params string) string {
		t.Helper()
		status, body := catalog("POST", "/catalog/"+route, params)
		require.Equal(t, 201, status, body)
		return body["id"].(string)
	}
	class := create("work-classes", `{"name":"Слесарные"}`)
	pkg := create("work-packages", fmt.Sprintf(`{"name":"ТО-1","reasonId":%q}`, reason))
	work := create("items", fmt.Sprintf(`{"name":"Замена масла","kind":"work","hourly":true,"unit":"оп.","timeNorm":2,"workClassId":%q}`, class))
	filterD := create("items", `{"name":"Фильтр TDI","unit":"шт."}`)
	filterP := create("items", `{"name":"Фильтр TSI","unit":"шт."}`)
	gasket := create("items", `{"name":"Прокладка","unit":"шт."}`)
	add := func(key, record string) {
		t.Helper()
		status, b := desk("POST", "/registers/"+key+"/records/changes", `{"record":`+record+`}`)
		require.Equal(t, 204, status, b)
	}
	component := func(source, key, target string, quantity int, extra string) {
		t.Helper()
		add("maintenance_components", fmt.Sprintf(`{"source":{"refType":%q,"refId":%q},"itemId":%q,"quantity":%d%s}`, source, key, target, quantity, extra))
	}
	for key, record := range map[string]string{
		"work_norms":             fmt.Sprintf(`{"itemId":%q,"modelId":%q,"hours":1}`, oil, model),
		"maintenance_components": fmt.Sprintf(`{"source":{"refType":"Item","refId":%q},"itemId":%q,"quantity":1}`, work, work),
		"work_tariffs":           fmt.Sprintf(`{"period":"2026-11-01","organizationId":%q,"workClassId":%q,"currencyId":%q,"rate":"-100"}`, org, class, currency),
	} {
		status, b := desk("POST", "/registers/"+key+"/records/changes", `{"record":`+record+`}`)
		require.Equal(t, 400, status, b)
	}
	component("WorkPackage", pkg, work, 2, "")
	component("RepairReason", reason.String(), oil.String(), 4, "")
	component("Item", work, gasket, 1, "")
	for trim, part := range map[id.ID]string{diesel: filterD, petrol: filterP} {
		component("WorkPackage", pkg, part, 1, fmt.Sprintf(`,"modelId":%q,"trimId":%q`, model, trim))
	}
	add("work_norms", fmt.Sprintf(`{"itemId":%q,"modelId":%q,"hours":1.5}`, work, model))
	add("work_norms", fmt.Sprintf(`{"itemId":%q,"modelId":%q,"trimId":%q,"hours":1.25}`, work, model, diesel))
	rate := func(date, amount, extra string) {
		t.Helper()
		add("work_tariffs", fmt.Sprintf(`{"period":%q,"organizationId":%q,"workClassId":%q,"currencyId":%q,"rate":%q%s}`, date, org, class, currency, amount, extra))
	}
	rate("2026-11-01", "8000", "")
	byKind := fmt.Sprintf(`,"repairKindId":%q,"priceTypeId":%q`, kind, pt)
	rate("2026-12-01", "10001", byKind)
	rate("2026-12-02", "99999", byKind)
	exec(`INSERT INTO reg_item_prices(period,recorder_id,recorder_type,price_type_id,item_id,price,currency_id) VALUES ('2026-11-01',$1,'PriceSetting',$2,$3,1200,$4),('2026-12-02',$1,'PriceSetting',$2,$3,8900,$4)`, id.New(), pt, oil, currency)
	const path = "/document/repair-request"
	const preview = "/processings/estimate_pick/commands/composition/preview"
	header := func(n int, vehicle string) string {
		return fmt.Sprintf(`{"number":"ЗР-%d","date":"2026-12-01T10:00:00Z","clientName":"Иван","phone":"8123","model":"Golf","departmentId":%q,"workshopId":%q,"repairKindId":%q,"priceTypeId":%q,"currencyId":%q,"warehouseId":%q%s,"reasons":[{"reasonCode":1,"reasonId":%q}]`, n, dept, shop, kind, pt, currency, warehouse, vehicle, reason)
	}
	var saved map[string]any
	var input, basis, first string
	for i, tt := range []struct {
		vehicle, part, source string
		hours                 float64
	}{
		{fmt.Sprintf(`,"vehicleModelId":%q,"trimId":%q`, model, diesel), filterD, "Комплектация", 1.25},
		{fmt.Sprintf(`,"vehicleModelId":%q,"trimId":%q`, model, petrol), filterP, "Модель", 1.5},
		{"", "", "Карточка работы", 2},
	} {
		h := header(i, tt.vehicle)
		status, req := desk("POST", path, h+"}")
		require.Equal(t, 201, status, req)
		params := fmt.Sprintf(`{"requestId":%q,"version":1,"reasonCode":1}`, req["id"])
		status, body := desk("POST", preview, params)
		require.Equal(t, 200, status, body)
		rows := map[string]map[string]any{}
		for _, v := range body["data"].(map[string]any)["rows"].([]any) {
			row := v.(map[string]any)
			rows[row["itemId"].(string)] = row
		}
		require.Equal(t, tt.source, rows[work]["normSource"], body)
		require.EqualValues(t, tt.hours, rows[work]["timeNorm"])
		require.Equal(t, pkg, rows[work]["packageId"])
		require.EqualValues(t, 2, rows[gasket]["quantity"])
		require.Equal(t, "1200", rows[oil.String()]["price"])
		for _, key := range []string{filterD, filterP} {
			require.Equal(t, key == tt.part, rows[key] != nil)
		}
		if i == 0 {
			saved, input, first = req, params, h
			basis = rows[work]["rates"].([]any)[0].(map[string]any)["basis"].(string)
			require.Equal(t, "12501", rows[work]["price"])
		}
	}
	exec(`INSERT INTO reg_item_prices(period,recorder_id,recorder_type,price_type_id,item_id,price,currency_id) VALUES ('2026-11-01',$1,'PriceSetting',$2,$3,2000,$4)`, id.New(), pt, work, currency)
	exec(`UPDATE cat_items__automotive SET work_class_id=NULL WHERE id=$1`, work)
	statusList, list := desk("POST", preview, input)
	require.Equal(t, 200, statusList, list)
	require.Contains(t, fmt.Sprint(list), "Прайс номенклатуры")
	statusList, list = desk("POST", path, header(4, fmt.Sprintf(`,"vehicleModelId":%q,"trimId":%q`, model, diesel))+fmt.Sprintf(`,"lines":[{"itemId":%q,"quantity":1,"tariffChoice":"Прайс номенклатуры","coefficient":1.5,"price":"3750"}]}`, work))
	require.Equal(t, 201, statusList, list)
	require.Equal(t, "2000", list["lines"].([]any)[0].(map[string]any)["tariff"])
	exec(`UPDATE cat_vehicle_trims SET work_class_id=$1 WHERE id=$2`, class, diesel)
	for field, key := range map[string]string{"itemId": work, "packageId": pkg} {
		status, b := desk("POST", preview, strings.TrimSuffix(input, "}")+fmt.Sprintf(`,%q:%q}`, field, key))
		require.Equal(t, 200, status, b)
		require.Contains(t, fmt.Sprint(b), "12501")
		require.Contains(t, fmt.Sprint(b), gasket)
		require.NotContains(t, fmt.Sprint(b), oil.String())
	}
	exec(`UPDATE cat_items__automotive SET work_class_id=$1 WHERE id=$2`, class, work)
	blocked := serveTradeDocumentsAs(t, db, sdktest.WithFieldPolicies(manager, map[string]*security.FieldPolicy{"work_tariffs:read": {AllowedFields: []string{"*", "-rate"}}}))
	status, b := blocked("POST", preview, input)
	require.Equal(t, 403, status, b)
	rate("2026-11-01", "9000", fmt.Sprintf(`,"workshopId":%q,"priceTypeId":%q`, shop, pt))
	status, b = desk("POST", preview, input)
	require.Equal(t, 200, status, b)
	require.Contains(t, fmt.Sprint(b), "9000")
	require.Contains(t, fmt.Sprint(b), "10001")
	url := path + "/" + saved["id"].(string)
	reasonLine := saved["reasons"].([]any)[0].(map[string]any)["lineId"]
	first = strings.Replace(first, `"reasonCode":1`, fmt.Sprintf(`"reasonCode":1,"lineId":%q`, reasonLine), 1)
	write := func(choice string) string {
		return first + fmt.Sprintf(`,"version":1,"lines":[{"itemId":%q,"quantity":1.5,"packageId":%q,"coefficient":1.2,"tariffChoice":%q,"decision":"agreed"},{"itemId":%q,"quantity":3,"decision":"agreed"}]}`, work, pkg, choice, oil)
	}
	for _, choice := range []string{"", "Неизвестный"} {
		status, b = desk("PUT", url, write(choice))
		require.Equal(t, 400, status, b)
	}
	status, b = desk("PUT", url, write(basis))
	require.Equal(t, 200, status, b)
	line := b["lines"].([]any)[0].(map[string]any)
	require.Equal(t, "15002", line["price"])
	require.Equal(t, "26103", b["agreedAmount"])
	exec(`UPDATE cat_items SET time_norm=30000 WHERE id=$1`, work)
	exec(`UPDATE reg_work_norms SET hours=40000`)
	exec(`UPDATE reg_work_tariffs SET rate=70000`)
	revisit := first + fmt.Sprintf(`,"version":2,"lines":[{"lineId":%q,"itemId":%q,"quantity":1.5,"packageId":%q,"coefficient":1.2,"tariffChoice":%q,"price":"15002","decision":"agreed"},{"lineId":%q,"itemId":%q,"quantity":3,"price":"1200","decision":"agreed"}]}`, line["lineId"], work, pkg, basis, b["lines"].([]any)[1].(map[string]any)["lineId"], oil)
	status, b = desk("POST", preview, input)
	require.Equal(t, 409, status, b)
	status, b = desk("PUT", url, strings.Replace(revisit, `"coefficient":1.2`, `"coefficient":1.4`, 1))
	require.Equal(t, 400, status, b)
	status, b = desk("PUT", url, revisit)
	require.Equal(t, 200, status, b)
	require.Equal(t, "26103", b["agreedAmount"])
	status, b = desk("POST", "/processings/repair_reception/commands/accept/run", fmt.Sprintf(`{"requestId":%q,"version":3,"vehicleId":%q,"customerId":%q}`, saved["id"], car, customer))
	require.Equal(t, 200, status, b)
	order := "/document/work-order/" + b["result"].(map[string]any)["data"].(map[string]any)["orderId"].(string)
	status, b = desk("GET", order, "")
	require.Equal(t, 200, status, b)
	require.Equal(t, shop.String(), b["workshopId"])
	require.Equal(t, kind.String(), b["repairKindId"])
	require.Equal(t, "26103", b["totalAmount"])
	require.Equal(t, "1200", b["goods"].([]any)[0].(map[string]any)["price"])
	actual := b["works"].([]any)[0].(map[string]any)
	for _, key := range []string{"timeNorm", "tariff", "coefficient", "quantity", "price", "amount", "unit"} {
		require.Equal(t, line[key], actual[key], key)
	}
	require.Equal(t, "10001", actual["tariff"])
	edit := fmt.Sprintf(`{"number":%q,"date":%q,"version":%v,"organizationId":%q,"customerId":%q,"currencyId":%q,"warehouseId":%q,"priceTypeId":%q,"works":[{"lineId":%q,"itemId":%q,"quantity":1.5,"price":"15002"}],"goods":[{"lineId":%q,"itemId":%q,"quantity":3,"price":"1200"}]}`, b["number"], b["date"], b["version"], org, customer, currency, warehouse, pt, actual["lineId"], work, b["goods"].([]any)[0].(map[string]any)["lineId"], oil)
	status, b = desk("PUT", order, edit)
	require.Equal(t, 200, status, b)
	require.Equal(t, "26103", b["totalAmount"])
	for _, key := range []string{"timeNorm", "tariff", "coefficient", "price"} {
		require.Equal(t, actual[key], b["works"].([]any)[0].(map[string]any)[key], key)
	}
}
