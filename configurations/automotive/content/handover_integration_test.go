//go:build integration

package content_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func testHandover(t *testing.T, db *sdktest.Tenant, key string, customer, currency id.ID, manager context.Context) {
	t.Helper()
	as := func(role string) func(string, string, string) (int, map[string]any) {
		var perms []string
		require.NoError(t, db.Pool.QueryRow(db.AdminContext(), `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, role).Scan(&perms))
		return serveTradeDocumentsAs(t, db, db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{role}, Permissions: perms}))
	}
	admin := serveTradeDocuments(t, db)
	desk := serveTradeDocumentsAs(t, db, manager)
	path := "/document/work-order/" + key
	status, doc := desk("GET", path, "")
	require.Equal(t, 200, status, doc)
	for _, form := range []string{"service_order", "service_compact", "service_act", "work_sheet"} {
		status, printed := desk("GET", path+"/print?format="+form, "")
		require.Equal(t, 200, status, printed)
		page := printed["raw"].(string)
		require.Contains(t, page, "Golf")
		require.Contains(t, page, "10000 км")
		require.Contains(t, page, "Мойка")
		if form == "work_sheet" {
			require.NotContains(t, page, "Иванов")
			require.NotContains(t, page, "Цена")
			require.NotContains(t, page, "10,00")
		} else {
			require.Contains(t, page, "10,00")
		}
	}
	restricted := serveTradeDocumentsAs(t, db, sdktest.WithFieldPolicies(manager, map[string]*security.FieldPolicy{"work_order:read": {AllowedFields: []string{"*", "-vehicle_id", "-mileage"}}}))
	status, hidden := restricted("GET", path+"/print?format=service_order", "")
	require.Equal(t, 200, status, hidden)
	require.NotContains(t, hidden["raw"], "Golf")
	require.NotContains(t, hidden["raw"], "10000")
	const preview = "/processings/work_sheet/commands/sheet/preview"
	const handover = "/processings/vehicle_handover/commands/"
	const deliver = handover + "deliver/run"
	params := fmt.Sprintf(`{"orderId":%q,"version":%v}`, key, doc["version"])
	mechanic := as(content.RoleMechanic)
	cashier := as(trade.RoleCashier)
	warehouse := as(trade.RoleStorekeeper)
	status, body := mechanic("POST", preview, `{"number":"Заезд"}`)
	require.Equal(t, 200, status, body)
	require.Contains(t, body["page"], "Рабочий лист")
	require.Contains(t, body["page"], "Мойка")
	require.NotContains(t, body["page"], "Иванов")
	require.NotContains(t, body["page"], "10,00")
	status, _ = mechanic("GET", path, "")
	require.Equal(t, 403, status)
	for _, user := range []func(string, string, string) (int, map[string]any){mechanic, warehouse, cashier} {
		status, body = user("POST", deliver, params)
		require.Equal(t, 403, status, body)
	}
	status, body = warehouse("POST", preview, `{"number":"Заезд"}`)
	require.Equal(t, 403, status, body)
	status, body = mechanic("POST", handover+"status/preview", params)
	require.Equal(t, 403, status, body)
	status, body = restricted("POST", deliver, params)
	require.Equal(t, 403, status, body)
	status, body = cashier("POST", handover+"status/preview", params)
	require.Equal(t, 200, status, body)
	require.Equal(t, "1000", body["data"].(map[string]any)["debt"])
	status, body = desk("POST", deliver, params)
	require.Equal(t, 422, status, body)
	require.Equal(t, "AUTO_OUTSTANDING_DEBT", body["code"])
	cash := id.New()
	_, err := db.Pool.Exec(db.AdminContext(), `INSERT INTO cat_cash_desks(id,owner_id,currency_id,code,name) VALUES($1,$2,$3,'C1','Касса')`, cash, doc["organizationId"], currency)
	require.NoError(t, err)
	status, body = cashier("POST", "/document/cash-receipt", fmt.Sprintf(`{"date":"2026-11-28T12:00:00Z","number":"ПКО-1","cashDeskId":%q,"organizationId":%q,"currencyId":%q,"amount":"1000","counterpartyId":%q,"operation":"customer_payment","basis":{"refType":"WorkOrder","refId":%q},"postImmediately":true}`, cash, doc["organizationId"], currency, customer, key))
	require.Equal(t, 201, status, body)
	status, body = desk("POST", deliver, fmt.Sprintf(`{"orderId":%q,"version":1}`, key))
	require.Equal(t, 409, status, body)
	var issued any
	for range 2 {
		status, body = desk("POST", deliver, params)
		require.Equal(t, 200, status, body)
		at := body["result"].(map[string]any)["data"].(map[string]any)["handedOverAt"]
		require.NotEmpty(t, at)
		if issued == nil {
			issued = at
		}
		require.Equal(t, issued, at)
	}
	var actor string
	require.NoError(t, db.Pool.QueryRow(db.AdminContext(), `SELECT handed_over_by::text FROM automotive_vehicle_handovers WHERE work_order_id=$1`, key).Scan(&actor))
	require.Equal(t, appctx.GetUserID(manager), actor)
	status, body = admin("PUT", path+"/repost", fmt.Sprintf(`{"number":"Заезд","date":"2026-11-28T10:00:00Z","organizationId":%q,"version":%v,"stateId":"01960000-0000-7000-8000-000000000102","customerId":%q,"currencyId":%q,"works":[{"lineId":%q,"itemId":%q,"quantity":1,"price":"1000"}]}`, doc["organizationId"], doc["version"], customer, currency, doc["works"].([]any)[0].(map[string]any)["lineId"], doc["works"].([]any)[0].(map[string]any)["itemId"]))
	require.Contains(t, []int{400, 422}, status, body)
}

// A fully prepaid visit has no payment against the closed order that would
// otherwise block reopening. Only the handover should prevent it.
func TestVehicleHandoverExpress(t *testing.T) {
	t.Run("straight from the warehouse", func(t *testing.T) { testHandoverExpress(t, false) })
	t.Run("through the workshop", func(t *testing.T) { testHandoverExpress(t, true) })
}

func testHandoverExpress(t *testing.T, workshop bool) {
	t.Helper()
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, warehouse, oil := seedCustomerOrderRefs(t, db)
	work, person, cash := id.New(), id.New(), id.New()
	var organization id.ID
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT id FROM cat_organizations WHERE is_default").Scan(&organization))
	_, err := db.Pool.Exec(ctx, `UPDATE cat_currencies SET is_base=TRUE WHERE id=$1`, currency)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'WO','Замена масла','service','усл.')`, work)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_employees(id,code,name) VALUES ($1,'EMP','Механик')`, person)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_cash_desks(id,owner_id,currency_id,code,name) VALUES($1,$2,$3,'C1','Касса')`, cash, organization, currency)
	require.NoError(t, err)
	call := serveTradeDocuments(t, db)
	type fields = map[string]any
	request := func(method, path string, input fields, want int) fields {
		t.Helper()
		payload, err := json.Marshal(input)
		require.NoError(t, err)
		status, out := call(method, path, string(payload))
		require.Equal(t, want, status, out)
		return out
	}
	for _, key := range []string{"work_orders", "auto_service"} {
		request("PUT", "/options/"+key, fields{"enabled": true}, 200)
	}
	if workshop {
		request("PUT", "/options/workshop_stock", fields{"enabled": true}, 200)
	}
	request("POST", "/document/goods-receipt", fields{
		"number": "ПН-1", "supplierId": customer, "organizationId": organization, "currencyId": currency, "warehouseId": warehouse,
		"date": "2026-11-25T10:00:00Z", "postImmediately": true, "goods": []fields{{"itemId": oil, "quantity": 2, "price": "80"}},
	}, 201)
	const working = "01960000-0000-7000-8000-000000000102"
	line := fields{"itemId": work, "workCode": 1, "quantity": 1, "price": "1000"}
	body := fields{
		"number": "Э-1", "customerId": customer, "organizationId": organization, "currencyId": currency, "warehouseId": warehouse,
		"date": "2026-11-28T10:00:00Z", "stateId": working, "postImmediately": true,
		"repairKindId": "01960000-0000-7000-8000-000000000201",
		"works":        []fields{line}, "performers": []fields{{"employeeId": person, "share": 100}},
		"goods":     []fields{{"itemId": oil, "quantity": 1, "price": "200"}},
		"materials": []fields{{"itemId": oil, "quantity": 1, "workCode": 1}},
	}
	order := request("POST", "/document/work-order", body, 201)
	path := "/document/work-order/" + order["id"].(string)
	status, out := call("GET", path+"/print?format=service_act", "")
	require.Equal(t, 400, status, out)
	request("POST", "/document/cash-receipt", fields{
		"number": "ПКО-2", "counterpartyId": customer, "organizationId": organization, "currencyId": currency, "cashDeskId": cash,
		"date": "2026-11-28T11:00:00Z", "amount": "1200", "operation": "customer_payment", "postImmediately": true,
		"basis": fields{"refType": "WorkOrder", "refId": order["id"]},
	}, 201)
	delete(body, "postImmediately")
	line["lineId"] = order["works"].([]any)[0].(fields)["lineId"]
	if workshop {
		var parts []fields
		for _, part := range []string{"goods", "materials"} {
			stored := order[part].([]any)[0].(fields)
			body[part].([]fields)[0]["lineId"] = stored["lineId"]
			parts = append(parts, fields{"itemId": oil, "quantity": 1, "workOrderLine": stored["code"]})
		}
		body["stateId"], body["version"] = "01960000-0000-7000-8000-000000000103", order["version"]
		require.Equal(t, "WORKSHOP_NOT_ISSUED", request("PUT", path+"/repost", body, 422)["code"])
		request("POST", "/document/workshop-issues", fields{
			"number": "ВЦ-1", "date": "2026-11-28T11:00:00Z", "workOrderId": order["id"], "warehouseId": warehouse, "goods": parts, "postImmediately": true,
		}, 201)
	}
	for _, stage := range []string{"01960000-0000-7000-8000-000000000103", "01960000-0000-7000-8000-000000000104"} {
		body["stateId"], body["version"] = stage, order["version"]
		order = request("PUT", path+"/repost", body, 200)
	}
	require.Equal(t, "1200", order["appliedAdvance"])
	var left int64
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT COALESCE((SELECT SUM(quantity) FROM reg_stock_balances),0) + COALESCE((SELECT SUM(quantity) FROM reg_work_in_progress_balances),0)`).Scan(&left))
	require.Zero(t, left, "both pieces are used, once")
	for _, name := range []string{"service_act", "service_compact"} {
		status, out = call("GET", path+"/print?format="+name, "")
		require.Equal(t, 200, status, out)
		page := out["raw"]
		for _, label := range []string{"Замена масла", "Масло 5W-30", "10,00", "2,00", "12,00"} {
			require.Contains(t, page, label)
		}
		if name == "service_act" {
			require.Contains(t, page, "Включено в работу 1")
		} else {
			require.NotContains(t, page, "Включено в работу")
		}
	}
	request("POST", "/processings/vehicle_handover/commands/deliver/run", fields{"orderId": order["id"], "version": order["version"]}, 200)
	body["stateId"], body["version"] = working, order["version"]
	out = request("PUT", path+"/repost", body, 422)
	require.Equal(t, "AUTO_ALREADY_DELIVERED", out["code"])
}
