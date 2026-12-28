//go:build integration

package content_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

const (
	customerOrders   = "/document/customer-order"
	advice           = "/processings/car_recommendations/commands/"
	stateClosed      = "01960000-0000-7000-8000-000000000104"
	stateCancelled   = "01960000-0000-7000-8000-000000000105"
	carVIN           = "WVWZZZ1JZXW000001"
	quantityOne      = "1.0000"
	quantityTwo      = "2.0000"
	allStates        = "all"
	stateLabelActual = "Актуальна"
)

func TestAutomotiveMigrationsGoBothWays(t *testing.T) {
	cfg := content.Automotive()
	db := sdktest.NewTenant(t, cfg) // includes the schema checks of the registers
	ctx := db.AdminContext()
	sqlDB := stdlib.OpenDBFromPool(db.Pool)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	migrations, err := goose.NewProvider(goose.DialectPostgres, sqlDB, cfg.Migrations(),
		goose.WithTableName(migration.ConfigurationVersionTable(cfg.Name())), goose.WithDisableGlobalRegistry(true))
	require.NoError(t, err)
	assertSchema := func(want bool) {
		t.Helper()
		for table, own := range map[string]bool{
			"reg_car_recommendations": true, "automotive_recommendation_sources": true, "automotive_recommendation_events": true, "cat_refusal_reasons": true,
			"doc_work_orders__automotive": true, "doc_work_orders__automotive__recommendations": true, "cat_service_bays": true,
			"doc_customer_orders": false, "doc_work_orders": false,
		} {
			var exists bool
			require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists))
			require.Equal(t, want || !own, exists, table)
		}
	}
	assertSchema(true)
	down, err := migrations.DownTo(ctx, 0)
	require.NoError(t, err)
	require.NotEmpty(t, down)
	assertSchema(false)
	up, err := migrations.Up(ctx)
	require.NoError(t, err)
	require.Len(t, up, len(down))
	assertSchema(true)
	output, err := sdktest.Migrate(db.Pool.Config().ConnString(), configuration.MigrationOptions(cfg)...)
	require.NoError(t, err, output)
}

// advise posts a customer order that recommends work for the car.
func (w *workshop) advise(number string, extra fields, lines ...fields) fields {
	w.t.Helper()
	input := fields{"number": number, "date": "2026-12-01T10:00:00Z", "customerId": w.customer, "currencyId": w.currency, "stateId": order_state.Working,
		"vehicleId": w.car, "goods": []fields{{"itemId": w.service, "quantity": 1, "price": "100"}}, "recommendations": lines, "postImmediately": true}
	for k, v := range extra {
		input[k] = v
	}
	return send(w.t, w.admin, 201, "POST", customerOrders, input)
}

// request makes an estimate for the car.
func (w *workshop) request(want int, number string, extra fields) fields {
	w.t.Helper()
	input := fields{"number": number, "date": "2026-12-05T10:00:00Z", "clientName": "Иван", "phone": "9008120123", "model": "Golf", "vehicleId": w.car, "advisorId": w.advisor,
		"reasons": []fields{{"reasonCode": 1, "complaint": "По рекомендациям"}}}
	for k, v := range extra {
		input[k] = v
	}
	return w.call(want, "POST", requests, input)
}

// change edits a stored document the way its form does.
func (w *workshop) change(want int, path string, edit func(fields)) fields {
	w.t.Helper()
	stored := w.call(200, "GET", path, nil)
	doc := editable(stored)
	edit(doc)
	if stored["posted"] == true {
		path += "/repost"
	}
	return w.call(want, "PUT", path, doc)
}

func (w *workshop) advised(filter fields) []fields {
	w.t.Helper()
	if filter["vehicleId"] == nil && filter["requestId"] == nil {
		filter["vehicleId"] = w.car
	}
	var rows []fields
	for _, r := range part(w.preview("car_recommendations", "list", filter), "rows") {
		rows = append(rows, r.(fields))
	}
	return rows
}

// states are the states of all the recommendations by their text or item.
func (w *workshop) states() map[string]string {
	w.t.Helper()
	result := map[string]string{}
	for _, r := range w.advised(fields{"state": allStates}) {
		name, _ := r["item"].(string)
		if text, _ := r["description"].(string); text != "" {
			name = text
		}
		require.NotContains(w.t, result, name, "a duplicate")
		result[name] = r["state"].(string)
	}
	return result
}

func (w *workshop) only(filter fields) fields {
	w.t.Helper()
	rows := w.advised(filter)
	require.Len(w.t, rows, 1)
	return rows[0]
}

func (w *workshop) recommended(key any, filter fields) fields {
	w.t.Helper()
	rows := w.advised(filter)
	i := slices.IndexFunc(rows, func(r fields) bool { return r["id"] == key })
	require.GreaterOrEqual(w.t, i, 0, rows)
	return rows[i]
}

func (w *workshop) history(key any) (states []string) {
	w.t.Helper()
	rows := part(w.preview("car_recommendations", "history", fields{"recommendationId": key}), "rows")
	for _, r := range slices.Backward(rows) {
		states = append(states, r.(fields)["state"].(string))
	}
	return states
}

func (w *workshop) line(recommendation any, more fields) fields {
	l := fields{"reasonCode": 1, "itemId": w.brakes, "quantity": 2, "price": "300000", "recommendationId": recommendation}
	for k, v := range more {
		l[k] = v
	}
	return l
}

func orderOf(accepted fields) string {
	return workOrders + "/" + accepted["result"].(fields)["data"].(fields)["orderId"].(string)
}

func (w *workshop) move(order, state string) {
	w.t.Helper()
	w.change(200, order, func(o fields) { o["stateId"] = state })
}

// reopen needs a right the manager does not have.
func (w *workshop) reopen(order string) {
	w.t.Helper()
	doc := editable(w.call(200, "GET", order, nil))
	doc["stateId"] = stateWorking
	send(w.t, w.admin, 200, "PUT", order+"/repost", doc)
}

// The way of a recommendation from an order of the client to a closed work
// order and back.
func TestRecommendationLifecycle(t *testing.T) {
	w := openWorkshop(t)
	first := w.advise("ЗП-1", nil, fields{"itemId": w.brakes, "quantity": 2}, fields{"description": "Проверить ремень", "urgent": true})
	const pads, belt = "Замена тормозных колодок", "Проверить ремень"
	require.Equal(t, map[string]string{pads: "actual", belt: "actual"}, w.states())

	// The next visit repeats the advice, in other letters too.
	w.advise("ЗП-2", nil, fields{"itemId": w.brakes, "quantity": 1}, fields{"description": "проверить  РЕМЕНЬ."})
	require.Equal(t, map[string]string{pads: "actual", belt: "actual"}, w.states())
	require.Equal(t, true, w.only(fields{"urgent": true})["urgent"])
	var brakes, check fields
	for _, r := range w.advised(fields{}) {
		if r["item"] == pads {
			brakes = r
		} else {
			check = r
		}
	}
	require.Equal(t, stateLabelActual, brakes["stateLabel"])
	require.Contains(t, brakes["source"].(fields)["label"], "Заказ клиента № ЗП-1 от 01.12.2026")
	require.Equal(t, "/documents/customer-order/"+first["id"].(string), brakes["source"].(fields)["url"])

	// Offered: with a line for the item, with a reason for the text.
	r := w.request(201, "ЗР-1", fields{
		"reasons": []fields{{"reasonCode": 1, "complaint": "По рекомендациям"}, {"reasonCode": 2, "complaint": belt, "recommendationId": check["id"]}},
		"lines":   []fields{w.line(brakes["id"], nil)},
	})
	request := requests + "/" + r["id"].(string)
	require.Equal(t, "recommendation", row(r, "reasons", 1)["source"])
	require.Equal(t, map[string]string{pads: "offered", belt: "offered"}, w.states())
	for _, row := range w.advised(fields{"requestId": r["id"]}) {
		require.Equal(t, true, row["taken"])
		require.Equal(t, false, row["offerable"])
	}
	// No other open request takes it, neither twice into one.
	w.request(409, "ЗР-2", fields{"lines": []fields{w.line(brakes["id"], nil)}})
	w.change(400, request, func(d fields) { d["lines"] = append(part(d, "lines"), w.line(brakes["id"], nil)) })
	w.change(400, request, func(d fields) { row(d, "lines", 0)["itemId"] = w.diagnostics })

	// The consent of the client is not the work.
	r = w.change(200, request, func(d fields) {
		row(d, "lines", 0)["decision"] = "agreed"
		d["lines"] = append(part(d, "lines"), fields{"reasonCode": 2, "itemId": w.diagnostics, "quantity": 1, "price": "1000", "decision": "agreed"})
	})
	require.Equal(t, map[string]string{pads: "agreed", belt: "agreed"}, w.states())
	order := orderOf(w.accept(200, r, fields{"customerId": w.customer, "vehicleId": w.car}))
	require.Equal(t, map[string]string{pads: "agreed", belt: "agreed"}, w.states())
	w.move(order, stateWorking)
	w.call(200, "POST", order+"/post", nil)
	w.finish(order)
	require.Equal(t, map[string]string{pads: "agreed", belt: "agreed"}, w.states(), "finished work is not accepted yet")
	w.move(order, stateClosed)
	require.Equal(t, map[string]string{pads: "done", belt: "done"}, w.states())
	require.Empty(t, w.advised(fields{}))
	done := w.advised(fields{"state": "done"})
	require.Len(t, done, 2)
	require.Contains(t, done[0]["document"].(fields)["label"], "Заказ-наряд")

	// Reopened, reposted and cancelled orders.
	w.reopen(order)
	require.Equal(t, map[string]string{pads: "agreed", belt: "agreed"}, w.states())
	w.finish(order)
	w.move(order, stateClosed)
	require.Equal(t, map[string]string{pads: "done", belt: "done"}, w.states())
	w.reopen(order)
	w.call(200, "POST", order+"/unpost", nil)
	require.Equal(t, map[string]string{pads: "agreed", belt: "agreed"}, w.states())
	w.move(order, stateCancelled)
	require.Equal(t, map[string]string{pads: "actual", belt: "actual"}, w.states())
	w.call(409, "PUT", request, func() fields { d := editable(w.call(200, "GET", request, nil)); d["description"] = "x"; return d }())

	// The next request takes the work again; the history has both.
	second := w.request(201, "ЗР-3", fields{"lines": []fields{w.line(brakes["id"], fields{"quantity": 1, "decision": "agreed"})}})
	require.Equal(t, "agreed", w.states()[pads])
	next := orderOf(w.accept(200, second, fields{"customerId": w.customer, "vehicleId": w.car}))
	w.move(next, stateWorking)
	w.call(200, "POST", next+"/post", nil)
	w.finish(next)
	w.move(next, stateClosed)
	half := w.recommended(brakes["id"], fields{"state": "actual", "source": "CustomerOrder", "from": "2026-12-01", "to": "2026-12-01", "requestId": second["id"], "urgent": false, "vehicleId": w.car})
	require.EqualValues(t, 1, half["done"])
	require.EqualValues(t, 2, half["quantity"])
	require.Equal(t, []string{"Актуальна", "Предложена", "Согласована", "Согласована", "Выполнена", "Согласована", "Выполнена", "Согласована", "Актуальна", "Согласована", "Согласована", "Актуальна"}, w.history(brakes["id"]))

	// The other half completes it, and the same advice later is a new one.
	third := w.request(201, "ЗР-4", fields{"lines": []fields{w.line(brakes["id"], fields{"quantity": 1, "decision": "agreed"})}})
	last := orderOf(w.accept(200, third, fields{"customerId": w.customer, "vehicleId": w.car}))
	w.move(last, stateWorking)
	w.call(200, "POST", last+"/post", nil)
	w.finish(last)
	w.move(last, stateClosed)
	require.Equal(t, "done", w.states()[pads])
	w.request(409, "ЗР-5", fields{"lines": []fields{w.line(brakes["id"], nil)}})
	w.advise("ЗП-3", nil, fields{"itemId": w.brakes, "quantity": 2})
	require.Len(t, w.advised(fields{"state": allStates}), 3)
	require.Len(t, w.advised(fields{"state": "done"}), 1)

	// A document that never becomes valid again takes its advice away.
	for _, number := range []string{"ЗП-1", "ЗП-2"} {
		var key string
		require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT id::text FROM doc_customer_orders WHERE number=$1`, number).Scan(&key))
		send(t, w.admin, 200, "POST", customerOrders+"/"+key+"/unpost", nil)
	}
	for _, r := range w.advised(fields{"state": allStates}) {
		require.NotEqual(t, belt, r["description"])
	}
	send(t, w.admin, 200, "POST", customerOrders+"/"+first["id"].(string)+"/post", nil)
	require.Equal(t, "actual", w.recommended(check["id"], fields{})["state"], "a repost finds the same one")
	require.Equal(t, []string{"Снята", "Актуальна"}, w.history(check["id"])[len(w.history(check["id"]))-2:])
}

// What the client puts off in an estimate becomes a recommendation, a refusal
// stays apart with its reason.
func TestDeferredAndDeclinedWork(t *testing.T) {
	w := openWorkshop(t)
	var plan string
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT id::text FROM cat_repair_reasons WHERE name='Плановое ТО'`).Scan(&plan))
	r := w.request(201, "ЗР-1", fields{"reasons": []fields{{"reasonCode": 1, "reasonId": plan}, {"reasonCode": 2, "complaint": "Стук"}}, "lines": []fields{
		{"reasonCode": 1, "itemId": w.service, "quantity": 1, "price": "500000", "decision": "agreed"},
		{"reasonCode": 1, "itemId": w.brakes, "quantity": 2, "price": "300000"},
		{"reasonCode": 2, "itemId": w.brakes, "quantity": 2, "price": "300000"},
		{"reasonCode": 2, "itemId": w.diagnostics, "quantity": 1, "price": "150000"},
	}})
	request := requests + "/" + r["id"].(string)
	require.Empty(t, w.states(), "an estimate is not advice yet")
	w.change(400, request, func(d fields) { row(d, "lines", 1)["decision"] = "declined" })
	r = w.change(200, request, func(d fields) {
		row(d, "lines", 1)["decision"] = "deferred"
		row(d, "lines", 3)["decision"], row(d, "lines", 3)["refusalReasonId"] = "declined", w.refusal()
	})
	require.Equal(t, "1100000", r["totalAmount"])
	const pads, check = "Замена тормозных колодок", "Диагностика подвески"
	require.Equal(t, map[string]string{pads: "actual", check: "declined"}, w.states())
	refused := w.only(fields{"state": "declined"})
	require.Equal(t, "Дорого", refused["refusalReason"])
	require.Contains(t, refused["document"].(fields)["label"], "Заявка на ремонт № ЗР-1")
	require.Contains(t, w.printed(request, "repair_offer"), "Отложено")

	// The same work under the other reason stays its own line and is deferred
	// on its own.
	w.change(200, request, func(d fields) { row(d, "lines", 2)["decision"] = "deferred" })
	rows := w.advised(fields{})
	require.Len(t, rows, 2)
	require.NotEqual(t, rows[0]["id"], rows[1]["id"])
	w.change(200, request, func(d fields) { d["lines"] = append(part(d, "lines")[:2:2], part(d, "lines")[3]) })
	require.Equal(t, map[string]string{pads: "actual", check: "declined"}, w.states(), "a removed line takes its own away")

	// The client changes the mind: the history of the line goes on.
	deferred := w.only(fields{})["id"]
	r = w.change(200, request, func(d fields) { row(d, "lines", 1)["decision"] = "pending" })
	require.Equal(t, "offered", w.states()[pads])
	r = w.change(200, request, func(d fields) { row(d, "lines", 1)["decision"] = "agreed" })
	require.Equal(t, "agreed", w.states()[pads])
	r = w.change(200, request, func(d fields) { row(d, "lines", 1)["decision"] = "deferred" })
	require.Equal(t, []string{"Актуальна", "Предложена", "Согласована", "Актуальна"}, w.history(deferred))

	// The visit is over, the deferred work waits for the next one.
	order := orderOf(w.accept(200, r, fields{"customerId": w.customer, "vehicleId": w.car}))
	w.reopen(order)
	w.call(200, "POST", order+"/post", nil)
	require.Equal(t, map[string]string{pads: "actual", check: "declined"}, w.states())

	// The master writes advice into the work order; a repeated diagnosis
	// makes the refused work actual again.
	w.change(200, order, func(o fields) {
		o["recommendations"] = []fields{{"description": "Заменить щётки", "quantity": 0}, {"itemId": w.diagnostics, "quantity": 1, "urgent": true}}
	})
	require.Equal(t, map[string]string{pads: "actual", check: "actual", "Заменить щётки": "actual"}, w.states())
	require.Equal(t, refused["id"], w.only(fields{"urgent": true})["id"])
	w.finish(order)
	w.move(order, stateClosed)
	require.Equal(t, map[string]string{pads: "actual", check: "actual", "Заменить щётки": "actual"}, w.states())
	w.reopen(order)

	// A refusal by phone and its return.
	run := func(want int, command string, key any, more fields) {
		t.Helper()
		params := fields{"recommendationId": key}
		for k, v := range more {
			params[k] = v
		}
		w.call(want, "POST", advice+command+"/run", params)
	}
	run(409, "restore", deferred, nil)
	run(400, "decline", deferred, nil)
	run(200, "decline", deferred, fields{"refusalReasonId": w.refusal(), "comment": "Продаёт машину"})
	run(409, "decline", deferred, fields{"refusalReasonId": w.refusal()})
	require.Equal(t, "Продаёт машину", w.only(fields{"state": "declined"})["comment"])
	w.change(200, order, func(o fields) { o["description"] = "и ещё раз" })
	require.Equal(t, "declined", w.states()[pads], "a repost keeps the decision")
	run(200, "restore", deferred, nil)
	require.Equal(t, "actual", w.states()[pads])
	log := part(w.preview("car_recommendations", "history", fields{"recommendationId": deferred}), "rows")
	require.Equal(t, true, log[0].(fields)["manual"])
	require.Equal(t, "Дорого", log[1].(fields)["refusalReason"])

	// A new visit of the same car offers it from the list.
	later := w.request(201, "ЗР-2", fields{"lines": []fields{w.line(deferred, nil)}})
	require.Equal(t, "offered", w.states()[pads])
	w.call(200, "POST", requests+"/"+later["id"].(string)+"/deletion-mark", fields{"marked": true})
	require.Equal(t, "actual", w.states()[pads])
	w.call(200, "POST", requests+"/"+later["id"].(string)+"/deletion-mark", fields{"marked": false})
	require.Equal(t, "offered", w.states()[pads])
	w.change(200, requests+"/"+later["id"].(string), func(d fields) { d["lines"] = []fields{} })
	require.Equal(t, "actual", w.states()[pads])

	// The paper has what the filter lets through.
	page := w.call(200, "POST", advice+"print/preview", fields{"vehicleId": w.car, "urgent": true})["page"]
	require.Contains(t, page, check)
	require.NotContains(t, page, pads)
	require.Contains(t, page, "только срочные")
	require.Contains(t, page, "Golf")
	w.call(400, "POST", advice+"print/preview", fields{"vehicleId": w.car, "state": "offered"})
}

// A car is known by its card or by its whole VIN, not by its owner or plate.
func TestRecommendationsFollowTheCar(t *testing.T) {
	w := openWorkshop(t)
	w.exec(`UPDATE cat_vehicles SET vin='' WHERE id=$1`, w.car)
	w.advise("ЗП-1", nil, fields{"description": "Без VIN"})
	w.advise("ЗП-2", fields{"vehicleId": nil, "vin": carVIN}, fields{"description": "По VIN"})
	require.Equal(t, map[string]string{"Без VIN": "actual"}, w.states())
	byVIN := w.request(201, "ЗР-1", fields{"vehicleId": nil, "vin": carVIN})
	require.Len(t, w.advised(fields{"requestId": byVIN["id"]}), 1)
	part := w.request(201, "ЗР-2", fields{"vehicleId": nil, "vin": carVIN[:8]})
	require.Equal(t, false, w.preview("car_recommendations", "list", fields{"requestId": part["id"]})["carKnown"])
	advised := w.advised(fields{"requestId": byVIN["id"]})[0]["id"]
	w.request(400, "ЗР-3", fields{"vehicleId": nil, "reasons": []fields{{"complaint": "По VIN", "recommendationId": advised}}})

	// The card gets the VIN: the car is one now, and the advice is not doubled.
	w.exec(`UPDATE cat_vehicles SET vin=$2, plate='В777ВВ77', proprietor_id=NULL WHERE id=$1`, w.car, carVIN)
	require.Equal(t, map[string]string{"Без VIN": "actual", "По VIN": "actual"}, w.states())
	w.advise("ЗП-3", nil, fields{"description": "По VIN"}, fields{"description": "Без VIN"})
	require.Equal(t, map[string]string{"Без VIN": "actual", "По VIN": "actual"}, w.states())

	// Another car has none of it, and its request cannot take it.
	other := id.New()
	w.exec(`INSERT INTO cat_vehicles(id,code,name) VALUES($1,'V2','Polo')`, other)
	require.Empty(t, w.advised(fields{"vehicleId": other}))
	w.request(400, "ЗР-4", fields{"vehicleId": other, "reasons": []fields{{"complaint": "По VIN", "recommendationId": advised}}})
	taken := w.request(201, "ЗР-5", fields{"reasons": []fields{{"complaint": "По VIN", "recommendationId": advised}}})
	w.change(400, requests+"/"+taken["id"].(string), func(d fields) { d["vehicleId"] = other })
	w.accept(409, w.change(200, requests+"/"+taken["id"].(string), func(d fields) {
		d["lines"] = []fields{{"reasonCode": 1, "itemId": w.diagnostics, "quantity": 1, "price": "100", "decision": "agreed"}}
	}), fields{"customerId": w.customer, "vehicleId": other})
}

func TestRecommendationRaces(t *testing.T) {
	w := openWorkshop(t)
	w.advise("ЗП-1", nil, fields{"itemId": w.brakes, "quantity": 2})
	key := w.only(fields{})["id"]
	race := func(calls ...func() int) []int {
		replies := make(chan int, len(calls))
		for _, call := range calls {
			go func() { replies <- call() }()
		}
		got := make([]int, len(calls))
		for i := range got {
			got[i] = <-replies
		}
		slices.Sort(got)
		return got
	}
	offer := func(number string) func() int {
		return func() int {
			status, _ := w.desk("POST", requests, fmt.Sprintf(`{"number":%q,"date":"2026-12-05T10:00:00Z","clientName":"Иван","phone":"9008120123","model":"Golf","vehicleId":%q,
				"reasons":[{"reasonCode":1,"complaint":"Колодки"}],"lines":[{"reasonCode":1,"itemId":%q,"quantity":2,"price":"1","recommendationId":%q}]}`, number, w.car, w.brakes, key))
			return status
		}
	}
	require.Equal(t, []int{201, 409, 409}, race(offer("ЗР-1"), offer("ЗР-2"), offer("ЗР-3")))
	advise := func(number string) func() int {
		return func() int {
			status, _ := w.admin("POST", customerOrders, fmt.Sprintf(`{"number":%q,"date":"2026-12-05T10:00:00Z","customerId":%q,"currencyId":%q,"stateId":%q,"vehicleId":%q,
				"goods":[{"itemId":%q,"quantity":1,"price":"1"}],"recommendations":[{"description":"Развал-схождение"}],"postImmediately":true}`, number, w.customer, w.currency, order_state.Working, w.car, w.service))
			return status
		}
	}
	require.Equal(t, []int{201, 201, 201}, race(advise("ЗП-2"), advise("ЗП-3"), advise("ЗП-4")))
	require.Equal(t, map[string]string{"Замена тормозных колодок": "offered", "Развал-схождение": "actual"}, w.states())
}

// The list shows what the documents of the user say.
func TestRecommendationAccess(t *testing.T) {
	w := openWorkshop(t)
	w.advise("ЗП-1", nil, fields{"itemId": w.brakes, "quantity": 2, "description": "Износ 80 %"})
	key := w.only(fields{})["id"]
	list, decline := advice+"list/preview", advice+"decline/run"
	params := fields{"vehicleId": w.car}
	refusal := fields{"recommendationId": key, "refusalReasonId": w.refusal()}
	send(t, w.as(content.RoleMechanic, nil), 403, "POST", list, params)
	accountant := w.as(registry.RoleAccountant, nil)
	require.Len(t, part(send(t, accountant, 200, "POST", list, params)["data"].(fields), "rows"), 1)
	send(t, accountant, 403, "POST", decline, refusal)

	masked := w.as(registry.RoleManager, map[string]*security.FieldPolicy{"customer_order:read": {AllowedFields: []string{"*", "-recommendations.description"}}})
	require.Empty(t, part(send(t, masked, 200, "POST", list, params)["data"].(fields), "rows"))
	send(t, masked, 404, "POST", advice+"history/preview", fields{"recommendationId": key})
	send(t, masked, 404, "POST", decline, refusal)
	var permissions []string
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id
		JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, registry.RoleManager).Scan(&permissions))
	scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{"customer_order": {"organization": {id.New().String()}}}}, false)
	manager := w.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: permissions})
	stranger := serveTradeDocumentsAs(t, w.db, security.WithDataScope(manager, scope.DataScope))
	require.Empty(t, part(send(t, stranger, 200, "POST", list, params)["data"].(fields), "rows"))

	// Without the car service the advice of orders is still kept.
	w.option("auto_service", false)
	w.option("work_orders", false)
	require.Equal(t, key, w.only(fields{})["id"])
	w.advise("ЗП-2", nil, fields{"description": "Проверить ремень"})
	require.Len(t, w.advised(fields{}), 2)
	w.call(200, "POST", decline, refusal)
	require.Equal(t, "declined", w.only(fields{"state": "declined"})["state"])
	w.option("work_orders", true)
	w.option("auto_service", true)
	require.Len(t, w.advised(fields{"state": allStates}), 2)
}
