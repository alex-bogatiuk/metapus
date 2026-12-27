//go:build integration

package content_test

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

func TestAutoServiceReception(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, _, _ := seedCustomerOrderRefs(t, db)
	work, advisor, dep, shop, bay, otherShop := id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'WO','Мойка','service','усл.')`, work)
	exec(`INSERT INTO cat_employees(id,code,name) VALUES ($1,'EMP','Мастер')`, advisor)
	exec(`INSERT INTO cat_departments(id,code,name) VALUES ($1,'DE','Сервис')`, dep)
	exec(`INSERT INTO cat_workshops(id,code,name,owner_id) VALUES ($1,'WS','Мойка',$3),($2,'WS2','Ремзона',$3)`, shop, otherShop, dep)
	exec(`INSERT INTO cat_service_bays(id,code,name,owner_id) VALUES ($1,'SB','Пост 1',$2)`, bay, shop)
	const orders = "/document/work-order"
	const kind = "01960000-0000-7000-8000-000000000201"
	const enabled = `{"enabled":true}`
	const disabled = `{"enabled":false}`
	const option = "/options/auto_service"
	call := serveTradeDocuments(t, db)
	catalogs := serveItems(t, db)
	status, body := call("PUT", option, enabled)
	require.Equal(t, 422, status, body)
	status, body = call("PUT", "/options/work_orders", enabled)
	require.Equal(t, 200, status, body)
	order := func(number string, party, stage string, extra string) string {
		return fmt.Sprintf(`{"number":%q,"date":"2026-11-28T10:00:00Z","customerId":%q,"currencyId":%q,"stateId":%q,"works":[{"itemId":%q,"quantity":1,"price":"1000"}]%s}`, number, party, currency, stage, work, extra)
	}
	const working = "01960000-0000-7000-8000-000000000102"
	const cancelled = "01960000-0000-7000-8000-000000000105"
	status, normal := call("POST", orders, order("Обычный", customer.String(), working, ""))
	require.Equal(t, 201, status, normal)
	require.Empty(t, normal["mileage"])
	require.Contains(t, normal, "repairRequest")
	require.Nil(t, normal["repairRequest"])
	quick := fmt.Sprintf(`,"repairKindId":%q`, kind)
	status, body = call("POST", orders, order("Экспресс", customer.String(), working, quick))
	require.Equal(t, 403, status, body)
	status, body = call("PUT", option, enabled)
	require.Equal(t, 200, status, body)
	status, body = call("PUT", "/options/work_orders", disabled)
	require.Equal(t, 422, status, body)
	status, repair := catalogs("PUT", "/catalog/repair-kinds/"+kind, fmt.Sprintf(`{"code":"RK-1","name":"Экспресс","version":1,"walkInCustomerId":%q}`, customer))
	require.Equal(t, 200, status, repair)
	require.Equal(t, customer.String(), repair["walkInCustomerId"])
	var permissions []string
	require.NoError(t, db.Pool.QueryRow(ctx, `
 SELECT array_agg(p.code ORDER BY p.code) FROM auth_roles r
 JOIN auth_role_permissions rp ON rp.role_id=r.id
 JOIN auth_permissions p ON p.id=rp.permission_id
 WHERE r.code=$1 AND r.is_system`, registry.RoleManager).Scan(&permissions))
	employee := db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: permissions})
	reception := serveTradeDocumentsAs(t, db, employee)
	status, express := reception("POST", orders, order("Экспресс", repair["walkInCustomerId"].(string), working, quick))
	require.Equal(t, 201, status, express)
	require.Empty(t, express["vehicleId"])
	status, body = call("PUT", option, disabled)
	require.Equal(t, 422, status, body)
	require.Equal(t, "AUTO_ACTIVE_VISITS", body["code"])
	status, car := catalogs("POST", "/catalog/vehicles", `{"code":"A","name":"Golf","mileage":10000}`)
	require.Equal(t, 201, status, car)
	visit := func(shop id.ID) string {
		return quick + fmt.Sprintf(`,"vehicleId":%q,"advisorId":%q,"departmentId":%q,"workshopId":%q,"serviceBayId":%q`, car["id"], advisor, dep, shop, bay)
	}
	status, body = call("POST", orders, order("Заезд", customer.String(), working, visit(otherShop)))
	require.Equal(t, 400, status, body)
	require.Contains(t, body["message"], "пост")
	restricted := serveTradeDocumentsAs(t, db, sdktest.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"vehicle:read": {AllowedFields: []string{"*", "-mileage"}}}))
	status, body = restricted("POST", orders, order("Заезд", customer.String(), working, visit(shop)))
	require.Equal(t, 403, status, body)
	status, doc := reception("POST", orders, order("Заезд", customer.String(), working, visit(shop)))
	require.Equal(t, 201, status, doc)
	require.EqualValues(t, 10000, doc["mileage"])
	require.Equal(t, bay.String(), doc["serviceBayId"])
	exec(`UPDATE cat_vehicles SET mileage=13500 WHERE id=$1`, car["id"])
	status, posted := reception("POST", orders+"/"+doc["id"].(string)+"/post", "")
	require.Equal(t, 200, status, posted)
	require.EqualValues(t, 10000, posted["mileage"])
	history := orders + "?filter=" + url.QueryEscape(fmt.Sprintf(`[{"field":"vehicle_id","operator":"eq","value":%q}]`, car["id"]))
	status, list := reception("GET", history, "")
	require.Equal(t, 200, status, list)
	require.Len(t, list["items"], 1)
	require.Equal(t, doc["id"], list["items"].([]any)[0].(map[string]any)["id"])
	scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{"work_order": {"organization": {id.New().String()}}}}, false)
	other := serveTradeDocumentsAs(t, db, security.WithDataScope(employee, scope.DataScope))
	status, list = other("GET", history, "")
	require.Equal(t, 200, status, list)
	require.Empty(t, list["items"])
	status, body = other("POST", "/processings/work_sheet/commands/sheet/preview", `{"number":"Заезд"}`)
	require.Equal(t, 404, status, body)
	require.Equal(t, "Заезд", body["details"].(map[string]any)["id"])
	status, body = reception("GET", orders+"/print-forms", "")
	require.Equal(t, 200, status, body)
	require.Contains(t, body["raw"], "service_order")
	masked := serveTradeDocumentsAs(t, db, sdktest.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"work_order:read": {AllowedFields: []string{"*", "-vehicle_id", "-mileage"}}}))
	status, body = masked("GET", orders+"/"+doc["id"].(string), "")
	require.Equal(t, 200, status, body)
	require.NotContains(t, body, "vehicleId")
	require.Empty(t, body["mileage"])
	// The same manager can finish the job in the base document. A later
	// vehicle reading must not replace the odometer snapshot on repost.
	status, body = reception("PUT", orders+"/"+express["id"].(string), order("Экспресс", customer.String(), cancelled, fmt.Sprintf(`,"version":%v,"organizationId":%q`, express["version"], express["organizationId"])))
	require.Equal(t, 200, status, body)
	jobPath := orders + "/" + doc["id"].(string)
	advance := func(stage string, version any) string {
		line := posted["works"].([]any)[0].(map[string]any)
		return fmt.Sprintf(`{"number":"Заезд","date":"2026-11-28T10:00:00Z","customerId":%q,"currencyId":%q,
			"organizationId":%q,"stateId":%q,"version":%v,
			"works":[{"lineId":%q,"itemId":%q,"quantity":1,"price":"1000"}],
			"performers":[{"employeeId":%q,"share":100}]}`,
			customer, currency, posted["organizationId"], stage, version, line["lineId"], work, advisor)
	}
	for _, stage := range []string{"01960000-0000-7000-8000-000000000103", "01960000-0000-7000-8000-000000000104"} {
		status, posted = reception("PUT", jobPath+"/repost", advance(stage, posted["version"]))
		require.Equal(t, 200, status, posted)
		require.EqualValues(t, 10000, posted["mileage"])
		require.Equal(t, car["id"], posted["vehicleId"])
	}
	require.Equal(t, "closed", posted["status"])
	status, body = reception("POST", jobPath+"/post", "")
	require.Equal(t, 200, status, body)
	var revenue int
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT sum(revenue+vat_amount) FROM reg_sales_movements WHERE work_order_id=$1`, doc["id"]).Scan(&revenue))
	require.Equal(t, 1000, revenue)
	testHandover(t, db, doc["id"].(string), customer, currency, employee)
	status, body = call("PUT", option, disabled)
	require.Equal(t, 200, status, body)
	status, body = call("GET", orders+"/"+doc["id"].(string), "")
	require.Equal(t, 200, status, body)
	require.NotContains(t, body, "vehicleId")
	status, body = call("GET", jobPath+"/print?format=work_sheet", "")
	require.Equal(t, 404, status, body)
	status, body = call("GET", orders+"/print-forms", "")
	require.Equal(t, 200, status, body)
	require.NotContains(t, body["raw"], "service_order")
	require.Contains(t, body["raw"], "standard")
	status, body = reception("POST", "/processings/work_sheet/commands/sheet/preview", `{"number":"Заезд"}`)
	require.Equal(t, 404, status, body)
	status, body = call("PUT", option, enabled)
	require.Equal(t, 200, status, body)
	status, body = call("GET", orders+"/"+doc["id"].(string), "")
	require.Equal(t, 200, status, body)
	require.Equal(t, car["id"], body["vehicleId"])
	require.EqualValues(t, 10000, body["mileage"])
}
