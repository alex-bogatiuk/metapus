//go:build integration

package content_test

import (
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

type plannedDay struct {
	*serviceDay
	skill, first, second id.ID
	one, two             string
}

func openPlanned(t *testing.T) *plannedDay {
	t.Helper()
	s := &plannedDay{serviceDay: openServiceDay(t), skill: id.New(), first: id.New(), second: id.New()}
	s.option("resource_scheduling", true)
	s.exec("INSERT INTO cat_employees(id,code,name) VALUES($1,'M1','Орлов'),($2,'M2','Петров')", s.first, s.second)
	s.exec("INSERT INTO cat_qualifications(id,code,name) VALUES($1,'Q','Подвеска')", s.skill)
	for i, r := range []struct {
		kind, name    string
		employee, bay *id.ID
		out           *string
	}{
		{"workplace", "Пост 1", nil, &s.bay1, &s.post1}, {"equipment", "Подъёмник", nil, nil, &s.lift},
		{"employee", "Орлов", &s.first, nil, &s.one}, {"employee", "Петров", &s.second, nil, &s.two},
	} {
		*r.out = s.resource(201, r.name, r.kind, fields{"departmentId": s.dept, "workshopId": s.shop, "serviceBayId": r.bay, "employeeId": r.employee})["id"].(string)
		s.exec("INSERT INTO reg_resource_qualifications VALUES($1,$2,20000,$3,'')", *r.out, s.skill, i*10000)
	}
	return s
}

func (s *plannedDay) query(day time.Time, h int) fields {
	return fields{"organizationId": s.organization, "departmentId": s.dept, "workshopId": s.shop, "startsAt": s.at(day, h, 0), "specializationId": s.skill, "mechanics": 2, "equipment": 1, "durationMinutes": 120, "timeZone": "Europe/Moscow"}
}

func (s *plannedDay) options(q fields) []any {
	s.t.Helper()
	return s.preview(content.ServiceAppointments, "suggest", q)["options"].([]any)
}

func (s *plannedDay) choose(q fields) fields {
	s.t.Helper()
	options := s.options(q)
	require.NotEmpty(s.t, options)
	q = maps.Clone(q)
	q["proposal"] = options[0].(fields)["key"]
	return q
}

func TestAppointmentSearch(t *testing.T) {
	s := openPlanned(t)
	q := s.query(s.day, 12)
	for _, role := range []string{registry.RoleAccountant, content.RoleMechanic} {
		user := s.as(role, nil)
		send(t, user, 403, "POST", _appointments+"suggest/preview", q)
		send(t, user, 403, "POST", _appointments+"monitor/preview", q)
		s.run(user, 403, "confirm", q)
	}
	masked := s.as(registry.RoleManager, map[string]*security.FieldPolicy{"resource:read": {AllowedFields: []string{"*", "-employee_id"}}})
	send(t, masked, 403, "POST", _appointments+"suggest/preview", q)
	first := func(q fields) fields {
		t.Helper()
		options := s.options(q)
		require.NotEmpty(t, options)
		return options[0].(fields)["intervals"].([]any)[0].(fields)
	}
	sameInstant(t, s.at(s.day, 14, 0), first(q)["startsAt"])
	require.Len(t, first(q)["team"], 4)
	weekend := s.day.AddDate(0, 0, 4)
	sameInstant(t, s.at(weekend.AddDate(0, 0, 2), 9, 0), first(s.query(weekend, 9))["startsAt"])
	s.exec("INSERT INTO reg_schedule_exceptions VALUES($1,$2,$3,'day_off','','','','','Ремонт')", s.date(s.day), id.Nil(), s.lift)
	sameInstant(t, s.at(s.day.AddDate(0, 0, 1), 9, 0), first(q)["startsAt"])
	s.exec("UPDATE reg_resource_qualifications SET valid_until=$1 WHERE resource_id=$2", s.date(s.day), s.one)
	require.Empty(t, s.options(q))
	q["mechanics"] = 1
	require.NotContains(t, fmt.Sprint(first(q)["team"]), s.one)
	other := id.New()
	s.exec("INSERT INTO cat_qualifications(id,code,name) VALUES($1,'Q2','Электрика')", other)
	s.exec("UPDATE reg_resource_qualifications SET qualification_id=$1 WHERE resource_id=$2", other, s.two)
	require.Empty(t, s.options(q), "механик другой специализации не подходит")
	s.exec("UPDATE reg_resource_qualifications SET qualification_id=$1 WHERE resource_id=$2", s.skill, s.two)
	q["equipmentSkillId"] = other
	require.Empty(t, s.options(q))
	s.exec("INSERT INTO reg_resource_qualifications VALUES($1,$2,10000,0,'')", s.lift, other)
	require.Len(t, first(q)["team"], 3)
	q["workshopId"] = id.New()
	require.Empty(t, s.options(q))
}

func TestAppointmentConfirmation(t *testing.T) {
	s := openPlanned(t)
	r := s.request(201, "ЗР-ПЛАН", fields{"lines": []fields{{"reasonCode": 1, "itemId": s.work, "quantity": 1, "price": "1000"}}})
	q := s.query(s.day, 17)
	q["repairRequestId"], q["split"], q["durationMinutes"] = r["id"], true, 0
	stale := s.choose(q)
	s.change(200, requests+"/"+r["id"].(string), func(r fields) { r["lines"].([]any)[0].(fields)["quantity"] = 1.5 })
	s.run(s.desk, 409, "confirm", stale)
	choice := s.choose(q)
	retry := serveTradeDocumentsAs(t, s.db, s.db.AdminContext(), id.New().String())
	b := s.run(retry, 200, "confirm", choice)
	require.Equal(t, b, s.run(retry, 200, "confirm", choice))
	next := s.day.AddDate(0, 0, 1)
	for _, day := range []time.Time{s.day, next} {
		visit := visitOf(s.view(s.desk, day), b["bookingId"])
		require.Equal(t, true, visit["planned"])
		require.Len(t, visit["lines"], 8)
		require.EqualValues(t, 180, visit["bookedMinutes"])
		require.Equal(t, false, visit["normDiffers"])
	}
	move := s.query(next, 11)
	move["bookingId"], move["version"] = b["bookingId"], b["version"]
	old := s.choose(move)
	held := s.run(s.desk, 200, "book", fields{"resources": []fields{{"resourceId": s.lift}}, "phone": "123", "model": "Kia", "startsAt": s.at(next, 11, 0), "endsAt": s.at(next, 12, 0)})
	s.run(s.desk, 409, "confirm", old)
	sameInstant(t, s.at(s.day, 17, 0), visitOf(s.view(s.desk, s.day), b["bookingId"])["startsAt"])
	require.EqualValues(t, 120, resourceOf(s.view(s.desk, next), s.one)["busyMinutes"])
	moved := s.run(s.desk, 200, "confirm", s.choose(move))
	sameInstant(t, s.at(next, 14, 0), moved["startsAt"])
	s.run(s.desk, 409, "confirm", old)
	require.Nil(t, visitOf(s.view(s.desk, s.day), b["bookingId"]))
	send(t, s.admin, 409, "POST", "/processings/resource_schedule/commands/reschedule/run", fields{
		"bookingId": b["bookingId"], "version": moved["version"], "resources": []fields{{"resourceId": s.lift}},
		"startsAt": s.at(next, 15, 0), "endsAt": s.at(next, 17, 0),
	})
	s.run(s.desk, 409, "fit_norm", fields{"bookingId": b["bookingId"], "version": moved["version"]})
	s.run(s.desk, 409, "reschedule", fields{"bookingId": b["bookingId"], "version": moved["version"], "startsAt": s.at(next, 15, 0), "endsAt": s.at(next, 17, 0)})
	for _, opt := range []string{"auto_service", "resource_scheduling"} {
		send(t, s.admin, 422, "PUT", "/options/"+opt, fields{"enabled": false})
	}
	for _, v := range []fields{moved, held} {
		s.run(s.desk, 200, "cancel", fields{"bookingId": v["bookingId"], "version": v["version"], "reason": "Передумал"})
	}
	for _, opt := range []string{"auto_service", "resource_scheduling"} {
		s.option(opt, false)
		send(t, s.desk, 422, "POST", _appointments+"suggest/preview", q)
		s.option(opt, true)
	}
	require.Equal(t, "cancelled", visitOf(s.view(s.desk, next), b["bookingId"])["status"])
	require.EqualValues(t, 0, resourceOf(s.view(s.desk, next), s.one)["busyMinutes"])
}

func TestAppointmentConcurrent(t *testing.T) {
	s := openPlanned(t)
	q := s.query(s.day, 10)
	q["phone"], q["model"] = "8900", "Kia"
	payload, err := json.Marshal(s.choose(q))
	require.NoError(t, err)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Go(func() { codes[i], _ = s.desk("POST", _appointments+"confirm/run", string(payload)) })
	}
	wg.Wait()
	require.ElementsMatch(t, []int{200, 409}, codes)
	view := s.view(s.desk, s.day)
	require.Len(t, view["visits"], 1)
	for _, key := range []string{s.post1, s.one, s.two, s.lift} {
		require.EqualValues(t, 120, resourceOf(view, key)["busyMinutes"])
	}
}

func TestAppointmentWorkshopCycle(t *testing.T) {
	s := openPlanned(t)
	s.option("workshop_stock", true)
	var wh, partID id.ID
	require.NoError(t, s.db.Pool.QueryRow(s.db.AdminContext(), "SELECT id FROM cat_warehouses WHERE code='WH-1'").Scan(&wh))
	require.NoError(t, s.db.Pool.QueryRow(s.db.AdminContext(), "SELECT id FROM cat_items WHERE code='IT-1'").Scan(&partID))
	order := s.call(201, "POST", workOrders, fields{
		"number": "ЗН-ЦЕХ", "date": s.at(s.past, 9, 0), "stateId": stateWorking, "postImmediately": true,
		"organizationId": s.organization, "customerId": s.customer, "currencyId": s.currency, "warehouseId": wh,
		"vehicleId": s.car, "advisorId": s.advisor, "departmentId": s.dept, "workshopId": s.shop, "serviceBayId": s.bay1,
		"works":      []fields{{"workCode": 1, "itemId": s.work, "quantity": 1, "price": "1000"}},
		"performers": []fields{{"workCode": 1, "employeeId": s.first, "share": 50}, {"workCode": 1, "employeeId": s.second, "share": 50}},
		"materials":  []fields{{"workCode": 1, "itemId": partID, "quantity": 1}},
	})
	code := order["materials"].([]any)[0].(fields)["code"]
	q := s.query(s.past, 15)
	q["workOrderId"] = order["id"]
	booking := s.run(s.desk, 200, "confirm", s.choose(q))
	move := s.query(s.past, 17)
	move["bookingId"], move["version"], move["split"] = booking["bookingId"], booking["version"], true
	moved := s.run(s.desk, 200, "confirm", s.choose(move))
	next := s.past.AddDate(0, 0, 1)
	sameInstant(t, s.at(s.past, 17, 0), moved["startsAt"])
	sameInstant(t, s.at(next, 10, 0), moved["endsAt"])
	for _, day := range []time.Time{s.past, next} {
		view := s.view(s.desk, day)
		for _, key := range []string{s.one, s.two, s.lift, s.post1} {
			require.EqualValues(t, 60, resourceOf(view, key)["busyMinutes"])
		}
	}
	visit := s.run(s.desk, 200, "receive", fields{"bookingId": moved["bookingId"], "version": moved["version"]})
	params := fields{"bookingId": visit["bookingId"], "version": visit["version"]}
	monitor := func() fields { t.Helper(); return s.preview(content.ServiceAppointments, "monitor", params) }
	check := func(free, reserved, issued, lacking int) {
		t.Helper()
		card := monitor()
		for _, key := range []string{"phone", "customerId", "price", "amount", "actor", "settlement", "basis", "supplier"} {
			require.NotContains(t, fmt.Sprint(card), key)
		}
		status := card["supply"].(fields)
		lines := status["lines"].([]any)
		require.Len(t, lines, 1)
		line := lines[0].(fields)
		expected := s.preview("work_order_supply", "status", fields{"workOrderId": order["id"]})
		require.Equal(t, expected["lines"], lines)
		for field, want := range map[string]int{"free": free, "reserved": reserved, "inWorkshop": issued, "lacking": lacking, "work": 1} {
			require.EqualValues(t, want, line[field], field)
		}
	}
	require.Equal(t, false, monitor()["tracking"])
	masked := s.as(registry.RoleManager, map[string]*security.FieldPolicy{"work_order:read": {AllowedFields: []string{"*", "-works.quantity", "-materials.quantity"}}})
	hidden := send(t, masked, 200, "POST", _appointments+"monitor/preview", params)["data"].(fields)
	require.Empty(t, hidden["works"])
	require.Empty(t, hidden["supply"])
	blocked := s.as(registry.RoleManager, map[string]*security.FieldPolicy{"resource_booking:read": {AllowedFields: []string{"*", "-work_order_id"}}})
	send(t, blocked, 403, "POST", _appointments+"monitor/preview", params)
	require.NotContains(t, fmt.Sprint(s.view(blocked, next)), order["id"])
	var permissions []string
	require.NoError(t, s.db.Pool.QueryRow(s.db.AdminContext(), `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, registry.RoleManager).Scan(&permissions))
	scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{"work_order": {"organization": {id.New().String()}}}}, false)
	manager := s.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: permissions})
	stranger := serveTradeDocumentsAs(t, s.db, security.WithDataScope(manager, scope.DataScope))
	restricted := s.view(stranger, next)
	require.NotContains(t, fmt.Sprint(restricted), order["id"])
	require.NotContains(t, fmt.Sprint(restricted), "Заказ-наряд № "+order["number"].(string))
	status, _ := stranger("POST", _appointments+"monitor/preview", fmt.Sprintf(`{"bookingId":%q,"version":%v}`, visit["bookingId"], visit["version"]))
	require.Contains(t, []int{403, 404}, status)
	s.option("work_execution", true)
	require.Equal(t, true, monitor()["tracking"])
	user := s.as(content.RoleMechanic, nil)
	send(t, user, 403, "POST", _appointments+"monitor/preview", params)
	send(t, user, 403, "GET", workOrders+"/"+order["id"].(string), nil)
	const root = "/processings/work_execution/commands/"
	clock := func(action string, rev int) {
		t.Helper()
		current := s.call(200, "GET", workOrders+"/"+order["id"].(string), nil)
		for _, who := range []id.ID{s.first, s.second} {
			send(t, user, 200, "POST", root+"clock/run", fields{"number": order["number"], "version": current["version"], "performerId": who, "workCode": 1, "revision": rev, "action": action, "reason": "Нет масла"})
		}
	}
	clock("start", 0)
	check(0, 0, 0, 1)
	clock("idle", 1)
	for _, raw := range monitor()["works"].([]any) {
		row := raw.(fields)
		require.Equal(t, "idle", row["state"])
		require.Equal(t, "Нет масла", row["reason"])
	}
	send(t, s.admin, 422, "PUT", "/options/work_execution", fields{"enabled": false})
	keeper := s.as("storekeeper", nil)
	send(t, keeper, 201, "POST", "/document/goods-receipt", fields{"date": s.at(s.past, 17, 30), "warehouseId": wh, "supplierId": s.customer, "currencyId": s.currency, "postImmediately": true, "goods": []fields{{"itemId": partID, "quantity": 1, "price": "8700"}}})
	check(1, 0, 0, 0)
	s.call(201, "POST", "/document/customer-order", fields{"date": s.at(s.past, 17, 35), "warehouseId": wh, "customerId": s.customer, "currencyId": s.currency, "stateId": "01960000-0000-7000-8000-000000000003", "workOrderId": order["id"], "postImmediately": true, "goods": []fields{{"itemId": partID, "quantity": 1, "reserve": 1, "workOrderLine": code}}})
	check(0, 1, 0, 0)
	for i, path := range []string{issues, returns, issues} {
		send(t, keeper, 201, "POST", path, fields{"date": s.at(s.past, 17, 40+i), "warehouseId": wh, "workOrderId": order["id"], "postImmediately": true, "goods": []fields{{"itemId": partID, "quantity": 1, "workOrderLine": code}}})
		if path == returns {
			check(0, 1, 0, 0)
		} else {
			check(0, 0, 1, 0)
		}
	}
	clock("resume", 2)
	require.Equal(t, "working", monitor()["works"].([]any)[0].(fields)["state"])
	clock("finish", 3)
	current := s.call(200, "GET", workOrders+"/"+order["id"].(string), nil)
	for _, who := range []id.ID{s.first, s.second} {
		for i, at := range []string{s.at(s.past, 17, 0), s.at(s.past, 17, 15), s.at(s.past, 17, 45), s.at(s.past, 18, 0)} {
			send(t, s.desk, 200, "POST", root+"adjust/run", fields{"number": order["number"], "version": current["version"], "performerId": who, "workCode": 1, "revision": 4 + i, "action": "correct", "target": i + 1, "reason": "По листу мастера", "at": at})
		}
	}
	card := monitor()
	require.Len(t, card["works"], 2)
	desk := send(t, user, 200, "POST", root+"tasks/preview", fields{"number": order["number"]})["data"].(fields)
	require.Len(t, desk["plan"], 2)
	for i, raw := range card["works"].([]any) {
		row := raw.(fields)
		require.Equal(t, "finished", row["state"])
		require.Equal(t, desk["tasks"].([]any)[i].(fields)["totals"], row["totals"])
		require.EqualValues(t, 1800000, row["totals"].(fields)["idleMs"])
		require.EqualValues(t, 1800000, row["totals"].(fields)["workMs"])
		plan := desk["plan"].([]any)[i].(fields)
		require.Len(t, plan["windows"], 2)
		require.EqualValues(t, 7200000, plan["durationMs"])
	}
	for _, stage := range []string{"01960000-0000-7000-8000-000000000103", "01960000-0000-7000-8000-000000000104"} {
		s.change(200, workOrders+"/"+order["id"].(string), func(o fields) { o["stateId"] = stage })
	}
	out := send(t, s.as(registry.RoleAccountant, nil), 200, "POST", root+"settlement/preview", fields{"number": order["number"]})["data"].(fields)
	require.Len(t, out["tasks"], 2)
	for _, raw := range out["tasks"].([]any) {
		task := raw.(fields)
		require.Equal(t, "1.0000", task["norm"])
		require.Equal(t, "5.00", task["settlement"].(fields)["basis"])
	}
	s.option("work_execution", false)
	require.False(t, monitor()["tracking"].(bool))
	s.option("work_execution", true)
	require.Equal(t, card["works"], monitor()["works"])
}

func TestAppointmentNight(t *testing.T) {
	s := openPlanned(t)
	s.exec("UPDATE reg_schedule_shifts SET start_time='22:00',end_time='06:00',break_start='01:00',break_end='02:00'")
	q := s.query(s.day, 23)
	q["timeZone"] = "America/New_York"
	q["days"] = 1
	q["phone"], q["model"] = "8900", "Kia"
	next := s.day.AddDate(0, 0, 1)
	// The local date of the resource governs the last minute of the grant.
	s.exec("UPDATE reg_resource_qualifications SET valid_until=$1 WHERE resource_id=$2", s.date(s.day), s.one)
	require.Empty(t, s.options(q))
	q["durationMinutes"] = 60
	require.NotEmpty(t, s.options(q))
	q["durationMinutes"] = 120
	s.exec("UPDATE reg_resource_qualifications SET valid_until=$1 WHERE resource_id=$2", s.date(next), s.one)
	s.exec("INSERT INTO reg_schedule_exceptions VALUES($1,$2,$3,'day_off','','','','','Выходной')", s.date(next), id.Nil(), s.lift)
	require.Empty(t, s.options(q))
	s.exec("UPDATE reg_schedule_exceptions SET kind='extra_break',start_time='00:15',end_time='00:30'")
	pick := s.choose(q)
	b := s.run(s.desk, 200, "confirm", pick)
	sameInstant(t, s.at(next, 2, 0), b["startsAt"])
	sameInstant(t, s.at(next, 4, 0), b["endsAt"])
	require.EqualValues(t, 120, resourceOf(s.view(s.desk, next), s.one)["busyMinutes"])
}

func TestAppointmentCopy(t *testing.T) {
	stack, err := sdktest.Assemble(content.Automotive())
	require.NoError(t, err)
	reg := sdktest.BuildReadRegistry(sdktest.Compose(stack))
	def, ok := reg.Get("resource_booking")
	require.True(t, ok)
	for _, name := range []string{"specializationId", "repairRequest"} {
		found := false
		for _, f := range def.Fields {
			found = found || f.Name == name && f.NoCopy
		}
		require.True(t, found, name)
	}
}
