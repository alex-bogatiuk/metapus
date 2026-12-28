//go:build integration

package content_test

import (
	"bytes"
	"context"
	"maps"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

const _executionPath = "/processings/work_execution/commands/"

func TestExecutionDesk(t *testing.T) {
	scheduler := newSchedulingFixture(t)
	f := &binFixture{stockFixture: scheduler.stockFixture, router: scheduler.router}
	policies, err := sdktest.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	sdktest.ReportRoutes(f.router.Group("/reports"), f.reg, sdktest.BuildReadRegistry(f.reg), policies)
	work, person := f.service(t)
	second := id.New()
	f.exec(t, "INSERT INTO cat_employees(id,code,name) VALUES ($1,'E2','Петров')", second)
	f.exec(t, "UPDATE cat_items SET time_norm=20000 WHERE id=$1", work)
	const number = "ЗН-011"
	body := f.documentBody(work_order.Definition, number)
	delete(body, "goods")
	body["works"] = []fields{{"itemId": work, "workCode": 1, "quantity": 1, "price": "1000"}}
	body["performers"] = []fields{{"employeeId": person, "workCode": 1, "share": 60}, {"employeeId": second, "workCode": 1, "share": 40}}
	body["organizationId"], body["postImmediately"], body["stateId"] = f.organization, true, workInProgress
	path := documentPath(work_order.Definition)
	order := f.call(t, "POST", path, body, 201)
	url := path + "/" + order["id"].(string)
	delete(body, "postImmediately")
	body["works"].([]fields)[0]["lineId"] = order["works"].([]any)[0].(fields)["lineId"]
	change := func(state string, status int) {
		t.Helper()
		body["version"], body["stateId"] = order["version"], state
		out := f.call(t, "PUT", url+"/repost", body, status)
		if status == 200 {
			order = out
		}
	}
	performer := f.roleUser(t, content.RolePerformer)
	manager := f.roleUser(t, registry.RoleManager)
	accountant := f.roleUser(t, registry.RoleAccountant)
	preview := func(ctx context.Context, key string, want int) fields {
		t.Helper()
		return callDocument(t, f.router, ctx, "POST", _executionPath+key+"/preview", fields{"number": number}, want)
	}
	preview(performer, "tasks", 422)
	option := func(on bool, want int) {
		t.Helper()
		got, out := callRaw(t, f.router, f.ctx, "PUT", "/options/work_execution", fields{"enabled": on})
		require.Equal(t, want, got, out)
	}
	option(true, 200)
	preview(performer, "settlement", 403)
	callDocument(t, f.router, performer, "GET", url, nil, 403)
	preview(withSecurityProfile(performer, map[string][]string{"organization": {id.New().String()}}, nil), "tasks", 404)
	m := &moneyFixture{stockFixture: f.stockFixture, router: f.router}
	preview(m.hiding(performer, "work_order", "performers.share"), "tasks", 403)
	preview(m.hiding(accountant, "work_order", "works.total"), "settlement", 403)
	view := func() fields { t.Helper(); return preview(performer, "tasks", 200)["data"].(fields) }
	require.Empty(t, view()["plan"])
	schedule := scheduler.setupStandardSchedule(t)
	f.exec(t, "UPDATE cat_resources SET employee_id=$2 WHERE id=$1", schedule.res1, person)
	r2 := callDocument(t, f.router, f.ctx, "POST", "/all/catalog/resources", fields{"code": "EMP-2", "name": "Петров", "organizationId": f.organization, "kind": "employee", "employeeId": second, "scheduleId": schedule.scheduleID, "capacity": 1, "active": true}, 201)
	people := []fields{{"resourceId": schedule.res1}, {"resourceId": r2["id"]}}
	booking := scheduler.book(t, manager, fields{"organizationId": f.organization, "resources": people, "workOrderId": order["id"], "startsAt": msk(2026, 6, 1, 16, 0), "endsAt": msk(2026, 6, 1, 18, 0)}, 200)["result"].(fields)["data"].(fields)
	move := fields{"resources": people, "bookingId": booking["bookingId"], "version": booking["version"], "startsAt": msk(2026, 6, 1, 17, 0), "endsAt": msk(2026, 6, 1, 19, 0)}
	scheduler.reschedule(t, manager, move, 422)
	move["startsAt"], move["endsAt"] = msk(2026, 6, 2, 9, 0), msk(2026, 6, 2, 11, 0)
	scheduler.reschedule(t, manager, move, 200)
	plan := view()["plan"].([]any)
	require.Len(t, plan, 2)
	for _, r := range plan {
		require.EqualValues(t, 7200000, r.(fields)["durationMs"])
	}
	require.Empty(t, preview(m.hiding(performer, "resource_booking", "allocations.starts_at"), "tasks", 200)["data"].(fields)["plan"])
	checkCalendar := func() {
		t.Helper()
		calendar := scheduler.preview(t, manager, fields{"resources": people, "from": msk(2026, 6, 1, 9, 0), "to": msk(2026, 6, 2, 18, 0), "timeZone": "Europe/Moscow"}, 200)["data"].(fields)
		require.Len(t, calendar["resources"], 2)
		for _, row := range calendar["resources"].([]any) {
			slots := row.(fields)["bookings"].([]any)
			require.Len(t, slots, 1)
			for _, field := range []string{"startsAt", "endsAt"} {
				instant, err := time.Parse(time.RFC3339, slots[0].(fields)[field].(string))
				require.NoError(t, err)
				require.Equal(t, move[field], instant.UTC().Format(time.RFC3339))
			}
		}
	}
	checkCalendar()
	tasks := view()["tasks"].([]any)
	require.Len(t, tasks, 2)
	require.Equal(t, "1.2000", tasks[0].(fields)["norm"])
	base := fields{"number": number, "version": order["version"], "workCode": 1, "performerId": person, "action": "start"}
	run := func(ctx context.Context, key, action string, rev int, extra fields, want int) {
		t.Helper()
		p := maps.Clone(base)
		p["version"], p["revision"], p["action"] = order["version"], rev, action
		maps.Copy(p, extra)
		status, out := callRaw(t, f.router, ctx, "POST", _executionPath+key+"/run", p)
		require.Equal(t, want, status, out)
	}
	run(performer, "adjust", "void", 0, nil, 403)
	run(performer, "clock", "pause", 0, nil, 400)
	raw, err := json.Marshal(base)
	require.NoError(t, err)
	send := func(key string) int {
		r := httptest.NewRequestWithContext(performer, "POST", _executionPath+"clock/run", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		return w.Code
	}
	keys := []string{id.New().String(), id.New().String()}
	codes := make(chan int, 2)
	for _, key := range keys {
		go func() { codes <- send(key) }()
	}
	result := []int{<-codes, <-codes}
	slices.Sort(result)
	require.Equal(t, []int{200, 409}, result)
	require.Contains(t, []int{send(keys[0]), send(keys[1])}, 200)
	option(false, 422)
	change(workCompleted, 422)
	change("01960000-0000-7000-8000-000000000105", 422)
	f.call(t, "POST", url+"/unpost", nil, 422)
	run(performer, "clock", "idle", 1, nil, 400)
	run(performer, "clock", "idle", 1, fields{"reason": "Нет детали"}, 200)
	run(performer, "clock", "resume", 2, nil, 200)
	run(performer, "clock", "pause", 3, nil, 200)
	run(performer, "clock", "resume", 4, nil, 200)
	run(performer, "clock", "finish", 5, nil, 200)
	run(performer, "clock", "start", 0, fields{"performerId": second}, 200)
	run(performer, "clock", "finish", 1, fields{"performerId": second}, 200)
	run(manager, "adjust", "correct", 6, fields{"target": 1, "at": msk(2026, 6, 2, 9, 0)}, 400)
	correct := func(rev, target, hour, minute int) {
		t.Helper()
		run(manager, "adjust", "correct", rev, fields{"target": target, "at": msk(2026, 6, 2, hour, minute), "reason": "Сверено с мастером"}, 200)
	}
	correct(6, 1, 9, 0)
	correct(7, 2, 9, 10)
	correct(8, 3, 9, 30)
	correct(9, 4, 9, 40)
	correct(10, 5, 9, 50)
	correct(11, 6, 10, 0)
	row := view()["tasks"].([]any)[0].(fields)
	require.Equal(t, fields{"workMs": float64(1800000), "idleMs": float64(1200000), "pauseMs": float64(600000)}, row["totals"])
	change(workCompleted, 200)
	change(workClosed, 200)
	params := fields{"percentBp": 2500, "targetMinutes": 60, "reason": "Условия договора"}
	run(accountant, "agree", "agree", 12, params, 200)
	report := func() []fields {
		t.Helper()
		return reportItems(t, callReport(t, f.router, accountant, "POST", "/reports/"+content.PieceworkReport, fields{"select": []string{"employee_id.name", "hours", "output", "actual_hours", "idle_hours", "pause_hours", "accrued"}}, 200))
	}
	accrued := func(want string) {
		t.Helper()
		rows := report()
		require.Len(t, rows, 2)
		for _, r := range rows {
			if r["employee_id__name"] == "Иванов" {
				require.Equal(t, "600", r["output"])
				require.Equal(t, want, r["accrued"])
				return
			}
		}
		t.Fatal(rows)
	}
	accrued("75")
	checkCalendar()
	reportPath := "/reports/" + content.PieceworkReport
	selection := fields{"select": []string{"employee_id.name", "actual_hours", "accrued"}}
	otherOrg := withSecurityProfile(accountant, map[string][]string{"organization": {id.New().String()}}, nil)
	require.Empty(t, reportItems(t, callReport(t, f.router, otherOrg, "POST", reportPath, selection, 200)))
	export := reportPath + "/export?format=xlsx"
	callReport(t, f.router, performer, "POST", export, selection, 403)
	callReport(t, f.router, m.hiding(accountant, "work_order", "works.total"), "POST", export, selection, 403)
	require.GreaterOrEqual(t, len(workbookRows(t, callReport(t, f.router, accountant, "POST", export, selection, 200))), 3)
	callReport(t, f.router, performer, "POST", "/reports/"+content.PieceworkReport, fields{"select": []string{"accrued"}}, 403)
	callReport(t, f.router, m.hiding(accountant, "work_order", "works.total"), "POST", "/reports/"+content.PieceworkReport, fields{"select": []string{"accrued"}}, 403)
	correct(13, 6, 10, 15)
	accrued("113")
	data := preview(accountant, "settlement", 200)["data"].(fields)
	require.Equal(t, "1.13", data["tasks"].([]any)[0].(fields)["settlement"].(fields)["amount"])
	hidden, err := json.Marshal(view())
	require.NoError(t, err)
	for _, key := range []string{"settlement", "percentBp", "Условия договора", "customerId", "totalAmount", "currency", "price"} {
		require.NotContains(t, string(hidden), key)
	}
	change(workInProgress, 200)
	require.Empty(t, report())
	change("01960000-0000-7000-8000-000000000105", 200)
	require.Empty(t, report())
	run(performer, "clock", "start", 14, nil, 400)
	change(workInProgress, 200)
	change(workCompleted, 200)
	change(workClosed, 200)
	accrued("113")
	option(false, 200)
	preview(performer, "tasks", 422)
	callReport(t, f.router, accountant, "POST", reportPath, selection, 422)
	require.Len(t, reportItems(t, callReport(t, f.router, accountant, "POST", "/reports/"+content.WorkOutputReport, fields{"select": []string{"employee_id.name", "output"}}, 200)), 2)
	option(true, 200)
	accrued("113")
	// A fractional share moves exactly one minor unit. The old approval
	// remains in history, but cannot be used against a different output.
	change(workInProgress, 200)
	lines := body["performers"].([]fields)
	lines[0]["share"], lines[1]["share"] = 60.05, 39.95
	change(workCompleted, 200)
	change(workClosed, 200)
	change(workClosed, 400)
	rows := report()
	require.Len(t, rows, 2)
	amounts := []any{rows[0]["output"], rows[1]["output"]}
	require.ElementsMatch(t, []any{"601", "399"}, amounts)
	data = preview(accountant, "settlement", 200)["data"].(fields)
	require.Zero(t, data["tasks"].([]any)[0].(fields)["settlement"].(fields)["percentBp"])
	run(accountant, "agree", "agree", 14, params, 200)
	require.Len(t, report(), 2)
	run(manager, "adjust", "void", 15, fields{"reason": "Ошибочное задание"}, 200)
	require.Len(t, report(), 1)
	require.Equal(t, "ready", view()["tasks"].([]any)[0].(fields)["state"])
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE sys_work_execution SET amount=1 WHERE document_id=$1", order["id"])
	require.ErrorContains(t, err, "append-only")
}

func TestExecutionBoundaries(t *testing.T) {
	f := newBins(t)
	sdktest.RegisterProcessingRoutes(f.router.Group(""), f.reg, nil, nil)
	work, person := f.service(t)
	status, out := callRaw(t, f.router, f.ctx, "PUT", "/options/work_execution", fields{"enabled": true})
	require.Equal(t, 200, status, out)
	create := func(number string) fields {
		body := f.documentBody(work_order.Definition, number)
		delete(body, "goods")
		body["works"] = []fields{{"itemId": work, "workCode": 1, "quantity": 1, "price": "1"}}
		body["performers"] = []fields{{"employeeId": person, "workCode": 1, "share": 100}}
		body["organizationId"], body["postImmediately"], body["stateId"] = f.organization, true, workInProgress
		return f.call(t, "POST", documentPath(work_order.Definition), body, 201)
	}
	first, second := create("ЗН-012"), create("ЗН-013")
	run := func(order fields, action string, rev, target int, at string, want int) {
		t.Helper()
		p := fields{"number": order["number"], "version": order["version"], "workCode": 1, "performerId": person, "action": action, "revision": rev}
		cmd := "clock"
		if at != "" {
			p["target"], p["at"], p["reason"] = target, at, "Исправление"
			cmd = "adjust"
		}
		status, out := callRaw(t, f.router, f.ctx, "POST", _executionPath+cmd+"/run", p)
		require.Equal(t, want, status, out)
	}
	// The two orders have different row locks. Only the performer lock
	// can prevent both sessions from being opened concurrently.
	start := func(order fields) int {
		code, _ := callRaw(t, f.router, f.ctx, "POST", _executionPath+"clock/run", fields{"number": order["number"], "version": order["version"], "workCode": 1, "performerId": person, "action": "start"})
		return code
	}
	orders := []fields{first, second}
	done := make(chan [2]int, 2)
	for i, order := range orders {
		go func() { done <- [2]int{i, start(order)} }()
	}
	winner, loser := <-done, <-done
	if winner[1] != 200 {
		winner, loser = loser, winner
	}
	require.Equal(t, 200, winner[1])
	require.Equal(t, 400, loser[1])
	first, second = orders[winner[0]], orders[loser[0]]
	run(second, "start", 0, 0, "", 400)
	run(first, "finish", 1, 0, "", 200)
	run(first, "correct", 2, 1, "2026-03-28T23:00:00+01:00", 200)
	run(first, "correct", 3, 2, "2026-03-29T03:30:00+02:00", 200)
	run(second, "start", 0, 0, "", 200)
	run(second, "finish", 1, 0, "", 200)
	run(second, "correct", 2, 1, "2026-03-29T01:29:59.999Z", 400)
	run(second, "correct", 2, 1, "2026-03-29T01:30:00Z", 200)
	run(first, "correct", 4, 2, "2026-03-29T01:30:00.001Z", 400)
	run(first, "correct", 4, 1, "2026-03-30T01:30:00Z", 400)
	var ms int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT work_ms FROM trade_execution_current WHERE document_id=$1", first["id"]).Scan(&ms))
	require.EqualValues(t, 12600000, ms)

	// If disabling commits first the clock must not start. If starting
	// commits first the option must remain enabled.
	third := create("ЗН-014")
	codes := make(chan int, 1)
	go func() { codes <- start(third) }()
	disabled, _ := callRaw(t, f.router, f.ctx, "PUT", "/options/work_execution", fields{"enabled": false})
	started := <-codes
	require.ElementsMatch(t, []int{200, 422}, []int{started, disabled})
	var active bool
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT EXISTS (SELECT FROM trade_execution_current WHERE state='working')`).Scan(&active))
	require.Equal(t, started == 200, active)
}
