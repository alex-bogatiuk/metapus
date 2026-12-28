//go:build integration

package content_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestMechanicExecution(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, _, _ := seedCustomerOrderRefs(t, db)
	admin := serveTradeDocuments(t, db)
	var permissions []string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, content.RoleMechanic).Scan(&permissions))
	mechanic := serveTradeDocumentsAs(t, db, db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{content.RoleMechanic}, Permissions: permissions}))
	const root = "/processings/work_execution/commands/"
	const params = `{"number":"ТЕСТ"}`
	status, out := mechanic("POST", root+"tasks/preview", params)
	require.Equal(t, 422, status, out)
	for _, key := range []string{"work_orders", "auto_service", "resource_scheduling", "work_execution"} {
		status, out = admin("PUT", "/options/"+key, `{"enabled":true}`)
		require.Equal(t, 200, status, out)
	}
	work, crew := id.New(), id.New()
	_, err := db.Pool.Exec(ctx, `INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'WO','Мойка','service','усл.')`, work)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_crews(id,code,name) VALUES ($1,'BR','Бригада 1')`, crew)
	require.NoError(t, err)
	status, doc := admin("POST", "/document/work-order", fmt.Sprintf(`{"number":"ТЕСТ","date":"2026-11-28T10:00:00Z","customerId":%q,"currencyId":%q,"stateId":"01960000-0000-7000-8000-000000000102","works":[{"itemId":%q,"quantity":1,"price":"1000","workCode":11}],"performers":[{"crewId":%q,"share":100,"workCode":11}],"postImmediately":true}`, customer, currency, work, crew))
	require.Equal(t, 201, status, doc)
	status, out = mechanic("POST", root+"tasks/preview", params)
	require.Equal(t, 200, status, out)
	data, err := json.Marshal(out)
	require.NoError(t, err)
	require.Contains(t, string(data), "Бригада 1")
	for _, s := range []string{"Иванов", "currency", "settlement", "customer", "totalAmount", "price", "amount", "basis"} {
		require.NotContains(t, string(data), s)
	}
	status, _ = mechanic("GET", "/document/work-order/"+doc["id"].(string), "")
	require.Equal(t, 403, status)
	status, _ = mechanic("POST", root+"settlement/preview", params)
	require.Equal(t, 403, status)
	for i, a := range []string{"start", "idle", "resume", "finish"} {
		status, out = mechanic("POST", root+"clock/run", fmt.Sprintf(`{"number":"ТЕСТ","action":%q,"revision":%d,"version":%v,"crew":true,"performerId":%q,"workCode":11,"reason":"Нет детали"}`, a, i, doc["version"], crew))
		require.Equal(t, 200, status, out)
	}
	status, out = mechanic("POST", root+"tasks/preview", params)
	require.Equal(t, 200, status, out)
	require.Equal(t, "finished", out["data"].(map[string]any)["tasks"].([]any)[0].(map[string]any)["state"])
}

// A manually scheduled appointment can already be checked end to end.
// Automatic selection of employees and bays belongs to A13.
func TestExecutionServiceDay(t *testing.T) {
	s := openServiceDay(t)
	s.option("resource_scheduling", true)
	s.option("work_execution", true)
	first, second := id.New(), id.New()
	s.exec("INSERT INTO cat_employees(id,code,name) VALUES($1,'M1','Орлов'),($2,'M2','Петров')", first, second)
	bay := s.resource(201, "Пост", "workplace", fields{"departmentId": s.dept, "workshopId": s.shop, "serviceBayId": s.bay1})
	one := s.resource(201, "Орлов", "employee", fields{"employeeId": first})
	two := s.resource(201, "Петров", "employee", fields{"employeeId": second})
	order := s.call(201, "POST", workOrders, fields{
		"number": "ЗН-СМЕНА", "date": s.at(s.past, 9, 0), "stateId": stateWorking, "postImmediately": true,
		"organizationId": s.organization, "customerId": s.customer, "currencyId": s.currency,
		"vehicleId": s.car, "advisorId": s.advisor, "departmentId": s.dept, "workshopId": s.shop, "serviceBayId": s.bay1,
		"works":      []fields{{"workCode": 1, "itemId": s.work, "quantity": 1, "price": "1000"}},
		"performers": []fields{{"workCode": 1, "employeeId": first, "share": 50}, {"workCode": 1, "employeeId": second, "share": 50}},
	})
	slot := s.run(s.desk, 200, "book", fields{"workOrderId": order["id"], "startsAt": s.at(s.past, 16, 0), "endsAt": s.at(s.past, 18, 0),
		"resources": []fields{{"resourceId": bay["id"]}, {"resourceId": one["id"]}, {"resourceId": two["id"]}}})
	next := s.past.AddDate(0, 0, 1)
	move := fields{"bookingId": slot["bookingId"], "version": slot["version"], "startsAt": s.at(s.past, 17, 0), "endsAt": s.at(s.past, 19, 0)}
	s.run(s.desk, 422, "reschedule", move)
	move["startsAt"], move["endsAt"] = s.at(next, 9, 0), s.at(next, 11, 0)
	s.run(s.desk, 200, "reschedule", move)
	require.Nil(t, visitOf(s.view(s.desk, s.past), slot["bookingId"]))
	const root = "/processings/work_execution/commands/"
	mechanics := []id.ID{first, second}
	for _, employee := range mechanics {
		user := s.as(content.RoleMechanic, nil)
		for rev, action := range []string{"start", "idle", "resume", "finish"} {
			send(t, user, 200, "POST", root+"clock/run", fields{"number": order["number"], "version": order["version"], "performerId": employee, "workCode": 1, "revision": rev, "action": action, "reason": "Ожидание детали"})
		}
		for i, minute := range []int{0, 30, 60, 120} {
			send(t, s.desk, 200, "POST", root+"adjust/run", fields{"number": order["number"], "version": order["version"], "performerId": employee, "workCode": 1, "revision": 4 + i, "action": "correct", "target": i + 1, "reason": "По листу мастера", "at": s.at(next, 9+minute/60, minute%60)})
		}
	}
	for _, stage := range []string{"01960000-0000-7000-8000-000000000103", "01960000-0000-7000-8000-000000000104"} {
		s.change(200, workOrders+"/"+order["id"].(string), func(o fields) { o["stateId"] = stage })
	}
	out := send(t, s.as(registry.RoleAccountant, nil), 200, "POST", root+"settlement/preview", fields{"number": order["number"]})["data"].(fields)
	require.Len(t, out["plan"], 2)
	require.Len(t, out["tasks"], 2)
	for _, line := range out["tasks"].([]any) {
		row := line.(fields)
		require.Equal(t, "1.0000", row["norm"])
		require.EqualValues(t, 5400000, row["totals"].(fields)["workMs"])
		require.EqualValues(t, 1800000, row["totals"].(fields)["idleMs"])
		require.Equal(t, "5.00", row["settlement"].(fields)["basis"])
	}
	visit := visitOf(s.view(s.desk, next), slot["bookingId"])
	sameInstant(t, move["startsAt"], visit["startsAt"])
	sameInstant(t, move["endsAt"], visit["endsAt"])
}
