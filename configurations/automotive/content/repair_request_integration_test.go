//go:build integration

package content_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

func TestRepairRequest(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, warehouse, oil := seedCustomerOrderRefs(t, db)
	work, advisor, car := id.New(), id.New(), id.New()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`UPDATE cat_currencies SET is_base=true WHERE id=$1`, currency)
	exec(`UPDATE cat_counterparties SET phone='+7 (900) 812-01-23' WHERE id=$1`, customer)
	exec(`INSERT INTO cat_vehicles(id,code,name,proprietor_id,mileage,vin) VALUES($1,'V','Golf',$2,12345,'WVWZZZ1JZXW000001')`, car, customer)
	exec(`INSERT INTO cat_items(id,code,name,kind,unit) VALUES($1,'W','Замена масла','service','усл.')`, work)
	exec(`INSERT INTO cat_employees(id,code,name) VALUES($1,'A','Мастер')`, advisor)
	var reason id.ID
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT id FROM cat_repair_reasons WHERE name='Плановое ТО'`).Scan(&reason))
	var perms []string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, registry.RoleManager).Scan(&perms))
	manager := db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: perms})
	admin := serveTradeDocuments(t, db)
	desk := serveTradeDocumentsAs(t, db, manager)
	const path = "/document/repair-request"
	const minimal = `{"number":"ЗР-0","date":"2026-12-01T10:00:00Z","clientName":"Иван","phone":"9008120123","model":"Golf"}`
	status, body := desk("POST", path, minimal)
	require.Equal(t, 422, status, body)
	for _, key := range []string{"work_orders", "auto_service"} {
		status, body = admin("PUT", "/options/"+key, `{"enabled":true}`)
		require.Equal(t, 200, status, body)
	}
	status, body = desk("POST", path, minimal)
	require.Equal(t, 201, status, body)
	require.Equal(t, currency.String(), body["currencyId"])
	require.Empty(t, body["vin"])
	minimalURL := path + "/" + body["id"].(string)
	for _, cmd := range []string{"post", "post", "unpost"} {
		status, body = desk("POST", minimalURL+"/"+cmd, "")
		require.Equal(t, 200, status, body)
	}
	// Add an estimate to a saved phone enquiry, still without a VIN.
	exec(`UPDATE cat_organizations SET vat_payer=TRUE WHERE is_default`)
	status, body = desk("GET", minimalURL, "")
	require.Equal(t, 200, status, body)
	estimate := func(version any, reasonID, lineID, price string) string {
		return minimal[:len(minimal)-1] + fmt.Sprintf(`,"version":%v,"vatMode":"on_top","reasons":[{%s"complaint":"Свист"}],"lines":[{%s"itemId":%q,"quantity":1,"price":%q,"decision":"agreed"}]}`, version, reasonID, lineID, work, price)
	}
	status, body = desk("PUT", minimalURL, estimate(body["version"], "", "", "10000"))
	require.Equal(t, 200, status, body)
	require.Equal(t, "12200", body["agreedAmount"])
	firstLine := body["lines"].([]any)[0].(map[string]any)
	require.EqualValues(t, 1, firstLine["reasonCode"])
	reasonKey := body["reasons"].([]any)[0].(map[string]any)["lineId"]
	status, body = desk("PUT", minimalURL, estimate(body["version"], fmt.Sprintf(`"lineId":%q,`, reasonKey), fmt.Sprintf(`"lineId":%q,`, firstLine["lineId"]), "12000"))
	require.Equal(t, 400, status, body)
	require.Contains(t, body["message"], "прежнее решение клиента не действует")
	exec(`UPDATE cat_organizations SET vat_payer=FALSE WHERE is_default`)
	details := fmt.Sprintf(`{"number":"ЗР-1","date":"2026-12-01T10:00:00Z","clientName":"Иван","phone":"9008120123","model":"Golf","vin":"w 000001","plannedAt":"2026-12-02T10:00:00Z","dueAt":"2026-12-02T16:00:00Z","advisorId":%q,"warehouseId":%q,
 "reasons":[{"reasonCode":10,"reasonId":%q},{"reasonCode":20,"complaint":"Стук слева"}],
 "lines":[{"reasonCode":10,"itemId":%q,"decision":"agreed","quantity":1,"price":"150000"},{"reasonCode":10,"itemId":%q,"quantity":1.5,"price":"10001","decision":"agreed"},{"reasonCode":20,"itemId":%q,"quantity":1,"price":"70000"}]}`, advisor, warehouse, reason, work, oil, work)
	status, r := desk("POST", path, details)
	require.Equal(t, 201, status, r)
	require.Equal(t, "W000001", r["vin"])
	require.Equal(t, "165002", r["agreedAmount"])
	require.Equal(t, "235002", r["totalAmount"])
	key := r["id"].(string)
	url := path + "/" + key
	status, body = desk("GET", url+"/print?format=repair_offer", "")
	require.Equal(t, 200, status, body)
	for _, title := range []string{"Плановое ТО", "Стук слева", "Замена масла", "Масло 5W-30", "Иван", "Golf", "500,00"} {
		require.Contains(t, body["raw"], title)
	}
	catalogs := serveItems(t, db)
	for _, entity := range []string{"counterparties", "vehicles"} {
		status, body = catalogs("GET", "/catalog/"+entity+"/lookup?search=9008120123", "")
		require.Equal(t, 200, status, body)
		require.Len(t, body["items"], 1, entity)
	}
	noPhone := serveCatalogsAs(t, sdktest.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"counterparty:read": {AllowedFields: []string{"*", "-phone"}}}))
	status, body = noPhone("GET", "/catalog/counterparties/lookup?search=9008120123", "")
	require.Equal(t, 200, status, body)
	require.Empty(t, body["items"])
	const command = "/processings/repair_reception/commands/"
	const accept = command + "accept/run"
	params := func(version any) string {
		return fmt.Sprintf(`{"requestId":%q,"version":%v,"customerId":%q,"vehicleId":%q}`, key, version, customer, car)
	}
	input := params(r["version"])
	preview := fmt.Sprintf(`{"requestId":%q}`, key)
	status, body = desk("POST", command+"status/preview", preview)
	require.Equal(t, 200, status, body)
	require.NotContains(t, body["data"], "orderId")
	require.EqualValues(t, 2, body["data"].(map[string]any)["waiting"])
	require.Equal(t, "165002", body["data"].(map[string]any)["waitingAmount"])
	limited := db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: slices.DeleteFunc(slices.Clone(perms), func(p string) bool { return p == "document:work_order:create" })})
	status, body = serveTradeDocumentsAs(t, db, limited)("POST", accept, input)
	require.Equal(t, 403, status, body)
	protected := serveTradeDocumentsAs(t, db, sdktest.WithFieldPolicies(manager, map[string]*security.FieldPolicy{"work_order:write": {AllowedFields: []string{"*", "-vehicle_id"}}}))
	status, body = protected("POST", accept, input)
	require.Equal(t, 403, status, body)
	status, body = desk("POST", accept, strings.Replace(input, car.String(), id.New().String(), 1))
	require.Equal(t, 400, status, body)
	status, body = desk("POST", accept, params(99))
	require.Equal(t, 409, status, body)
	masked := serveTradeDocumentsAs(t, db, sdktest.WithFieldPolicies(manager, map[string]*security.FieldPolicy{"repair_request:read": {AllowedFields: []string{"*", "-lines.price"}}}))
	status, body = masked("POST", accept, input)
	require.Equal(t, 403, status, body)
	status, body = masked("GET", url+"/print?format=repair_offer", "")
	require.Equal(t, 403, status, body)
	scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{"repair_request": {"organization": {id.New().String()}}}}, false)
	other := serveTradeDocumentsAs(t, db, security.WithDataScope(manager, scope.DataScope))
	status, body = other("POST", accept, input)
	require.Equal(t, 403, status, body)
	type result struct {
		status int
		body   map[string]any
	}
	replies := make(chan result, 2)
	for range 2 {
		go func() { code, data := desk("POST", accept, input); replies <- result{code, data} }()
	}
	var order string
	for range 2 {
		answer := <-replies
		require.Equal(t, 200, answer.status, answer.body)
		got := answer.body["result"].(map[string]any)["data"].(map[string]any)["orderId"].(string)
		if order == "" {
			order = got
		}
		require.Equal(t, order, got)
	}
	status, body = desk("POST", command+"status/preview", preview)
	require.Equal(t, 200, status, body)
	require.Equal(t, order, body["data"].(map[string]any)["orderId"])
	require.Len(t, body["data"].(map[string]any)["lines"], 2)
	status, o := desk("GET", "/document/work-order/"+order, "")
	require.Equal(t, 200, status, o)
	require.Equal(t, customer.String(), o["customerId"])
	require.Equal(t, car.String(), o["vehicleId"])
	require.Equal(t, advisor.String(), o["advisorId"])
	require.EqualValues(t, 12345, o["mileage"])
	due, err := time.Parse(time.RFC3339, o["promisedAt"].(string))
	require.NoError(t, err)
	require.Equal(t, r["dueAt"], due.UTC().Format(time.RFC3339))
	require.Equal(t, r["agreedAmount"], o["totalAmount"])
	require.Equal(t, key, o["repairRequest"].(map[string]any)["refId"])
	require.Len(t, o["works"], 1)
	require.Len(t, o["goods"], 1)
	var count int
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT count(*) FROM doc_work_orders`).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT count(*) FROM automotive_reception_lines m JOIN doc_repair_requests__lines l ON l.line_id=m.source_line_id JOIN (SELECT document_id,line_id,item_id FROM doc_work_orders__works UNION ALL SELECT document_id,line_id,item_id FROM doc_work_orders__goods) t ON t.line_id=m.target_line_id AND t.item_id=l.item_id WHERE m.request_id=$1 AND t.document_id=$2 AND l.decision='agreed'`, key, order).Scan(&count))
	require.Equal(t, 2, count)
	transferred := editable(r)
	row(transferred, "lines", 0)["quantity"], row(transferred, "lines", 0)["decision"] = 7, "pending"
	send(t, desk, 409, "PUT", url, transferred)

	status, body = desk("POST", url+"/deletion-mark", `{"marked":true}`)
	require.Equal(t, 409, status, body)
	line := o["works"].([]any)[0].(map[string]any)
	edit := fmt.Sprintf(`{"number":%q,"date":%q,"version":%v,"organizationId":%q,"customerId":%q,"currencyId":%q,"warehouseId":%q,"works":[{"lineId":%q,"itemId":%q,"quantity":1,"price":"150000"}],"goods":[]}`, o["number"], o["date"], o["version"], o["organizationId"], customer, currency, warehouse, line["lineId"], work)
	status, body = desk("PUT", "/document/work-order/"+order, edit)
	require.Equal(t, 200, status, body)
	require.Equal(t, key, body["repairRequest"].(map[string]any)["refId"])
	status, body = desk("POST", command+"status/preview", preview)
	require.Equal(t, 200, status, body)
	trace := body["data"].(map[string]any)["lines"].([]any)
	require.Len(t, trace, 2)
	require.EqualValues(t, 1, trace[0].(map[string]any)["target"])
	require.EqualValues(t, 0, trace[1].(map[string]any)["target"])
	status, body = desk("POST", accept, input)
	require.Equal(t, 200, status, body)
	require.Equal(t, order, body["result"].(map[string]any)["data"].(map[string]any)["orderId"])
}
