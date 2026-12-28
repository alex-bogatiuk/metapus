//go:build integration

package content_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"maps"
	"regexp"
	"slices"
	"sync"
	"testing"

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

type fields = map[string]any

const (
	inspections  = "/document/vehicle-inspection"
	requests     = "/document/repair-request"
	workOrders   = "/document/work-order"
	stateWorking = "01960000-0000-7000-8000-000000000102"
)

// workshop is a service with a car, three works and its people.
type workshop struct {
	t                                          *testing.T
	db                                         *sdktest.Tenant
	customer, currency, organization           id.ID
	car, advisor, service, diagnostics, brakes id.ID
	admin, desk                                func(method, path, body string) (int, map[string]any)
}

func openWorkshop(t *testing.T) *workshop {
	t.Helper()
	w := &workshop{t: t, db: sdktest.NewTenant(t, content.Automotive()), car: id.New(), advisor: id.New(), service: id.New(), diagnostics: id.New(), brakes: id.New()}
	w.customer, w.currency, _, _ = seedCustomerOrderRefs(t, w.db)
	w.exec(`UPDATE cat_currencies SET is_base=TRUE WHERE id=$1`, w.currency)
	w.exec(`UPDATE cat_counterparties SET phone='+79008120123' WHERE id=$1`, w.customer)
	w.exec(`INSERT INTO cat_vehicles(id,code,name,proprietor_id,mileage,vin,plate) VALUES($1,'V','Golf',$2,1000,'WVWZZZ1JZXW000001','А001АА77')`, w.car, w.customer)
	w.exec(`INSERT INTO cat_items(id,code,name,kind,unit) VALUES($1,'W1','Плановое обслуживание','service','усл.'),($2,'W2','Диагностика подвески','service','усл.'),($3,'W3','Замена тормозных колодок','service','усл.')`, w.service, w.diagnostics, w.brakes)
	w.exec(`INSERT INTO cat_employees(id,code,name) VALUES($1,'A','Мастер Петров')`, w.advisor)
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT id FROM cat_organizations WHERE is_default`).Scan(&w.organization))
	w.admin = serveTradeDocuments(t, w.db)
	w.option("work_orders", true)
	w.option("auto_service", true)
	w.desk = w.as(registry.RoleManager, nil)
	return w
}

func (w *workshop) exec(query string, args ...any) {
	w.t.Helper()
	_, err := w.db.Pool.Exec(w.db.AdminContext(), query, args...)
	require.NoError(w.t, err)
}

func (w *workshop) option(key string, enabled bool) {
	w.t.Helper()
	status, body := w.admin("PUT", "/options/"+key, fmt.Sprintf(`{"enabled":%t}`, enabled))
	require.Equal(w.t, 200, status, body)
}

func (w *workshop) as(role string, policies map[string]*security.FieldPolicy) func(string, string, string) (int, map[string]any) {
	w.t.Helper()
	var permissions []string
	require.NoError(w.t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id
		JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, role).Scan(&permissions))
	ctx := w.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{role}, Permissions: permissions})
	if policies != nil {
		ctx = sdktest.WithFieldPolicies(ctx, policies)
	}
	return serveTradeDocumentsAs(w.t, w.db, ctx)
}

func (w *workshop) call(want int, method, path string, input any) fields {
	w.t.Helper()
	return send(w.t, w.desk, want, method, path, input)
}

func send(t *testing.T, user func(string, string, string) (int, map[string]any), want int, method, path string, input any) fields {
	t.Helper()
	payload := []byte{}
	if input != nil {
		var err error
		payload, err = json.Marshal(input)
		require.NoError(t, err)
	}
	status, body := user(method, path, string(payload))
	require.Equal(t, want, status, "%s %s: %v", method, path, body)
	return body
}

func (w *workshop) preview(processing, command string, params any) fields {
	w.t.Helper()
	data, _ := w.call(200, "POST", "/processings/"+processing+"/commands/"+command+"/preview", params)["data"].(fields)
	return data
}

func (w *workshop) accept(want int, r fields, extra fields) fields {
	w.t.Helper()
	params := fields{"requestId": r["id"], "version": r["version"]}
	for k, v := range extra {
		params[k] = v
	}
	return w.call(want, "POST", "/processings/repair_reception/commands/accept/run", params)
}

// finish completes the works of a posted order and returns what was sent.
func (w *workshop) finish(order string) fields {
	w.t.Helper()
	done := editable(w.call(200, "GET", order, nil))
	done["stateId"] = "01960000-0000-7000-8000-000000000103"
	performers := make([]fields, len(part(done, "works")))
	for i := range performers {
		performers[i] = fields{"workCode": row(done, "works", i)["workCode"], "employeeId": w.advisor, "share": 100}
	}
	done["performers"] = performers
	w.call(200, "PUT", order+"/repost", done)
	return done
}

// refusal is the reason «Дорого».
func (w *workshop) refusal() (reason string) {
	w.t.Helper()
	require.NoError(w.t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT id::text FROM cat_refusal_reasons WHERE name='Дорого'`).Scan(&reason))
	return reason
}

func (w *workshop) printed(path, format string) string {
	w.t.Helper()
	page, _ := w.call(200, "GET", path+"/print?format="+format, nil)["raw"].(string)
	return page
}

func (w *workshop) attach(object, name string, content []byte) string {
	w.t.Helper()
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	upload := w.call(201, "POST", object+"/files/uploads", fields{"fileName": name, "size": len(content), "sha256": digest})
	w.call(204, "PUT", fmt.Sprintf("%s/files/uploads/%v/chunks/0", object, upload["id"]), fields{"content": base64.StdEncoding.EncodeToString(content), "sha256": digest})
	return w.call(200, "POST", object+"/files", fields{"uploadId": upload["id"]})["id"].(string)
}

func photograph(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	img.Set(1, 1, color.White)
	var out bytes.Buffer
	require.NoError(t, jpeg.Encode(&out, img, nil))
	return out.Bytes()
}

// writable are the fields a form may send, by document and table part.
var writable = sync.OnceValue(func() map[string]map[string]map[string]bool {
	entities := sdktest.BuildReadRegistry(sdktest.Compose(content.Automotive()))
	all := map[string]map[string]map[string]bool{}
	for _, key := range []string{"work_order", "repair_request", "vehicle_inspection"} {
		def, _ := entities.Get(key)
		all[key] = map[string]map[string]bool{"": {"version": true}}
		for _, f := range def.Fields {
			all[key][""][f.Name] = !f.ReadOnly && !slices.Contains([]string{"id", "deletionMark", "posted", "postedVersion", "attributes", "createdAt", "createdBy", "updatedAt", "updatedBy"}, f.Name)
		}
		for _, p := range def.TableParts {
			all[key][p.Name] = map[string]bool{}
			for _, f := range p.Columns {
				all[key][p.Name][f.Name] = !f.ReadOnly && f.Name != "lineNo"
			}
			all[key][p.Name]["lineId"] = true
		}
	}
	return all
})

// editable is a document as its form sends it back.
func editable(doc fields) fields {
	key := "vehicle_inspection"
	if _, ok := doc["works"]; ok {
		key = "work_order"
	} else if _, ok := doc["phone"]; ok {
		key = "repair_request"
	}
	return keep(writable()[key], "", doc)
}

// fresh is a filled draft as a form creates it.
func fresh(draft fields) fields {
	out := editable(draft)
	delete(out, "version")
	return out
}

func keep(parts map[string]map[string]bool, name string, from fields) fields {
	out := fields{}
	for k, v := range from {
		if parts[name][k] {
			out[k] = v
			continue
		}
		rows, ok := v.([]any)
		if _, known := parts[k]; !ok || !known || name != "" {
			continue
		}
		lines := make([]any, len(rows))
		for i, r := range rows {
			lines[i] = keep(parts, k, r.(fields))
		}
		out[k] = lines
	}
	return out
}

func part(doc fields, name string) []any { rows, _ := doc[name].([]any); return rows }

func row(doc fields, name string, i int) fields { return part(doc, name)[i].(fields) }

var pictures = regexp.MustCompile(`data:image/(?:png|jpeg);base64,[A-Za-z0-9+/=]+`)

// The client asked for the service and the diagnostics, the inspection found a
// third work. Two are agreed, one is declined.
func TestInspectionFindsWork(t *testing.T) {
	w := openWorkshop(t)
	var plan, check string
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT (SELECT id::text FROM cat_repair_reasons WHERE name='Плановое ТО'),(SELECT id::text FROM cat_repair_reasons WHERE name='Диагностика')`).Scan(&plan, &check))
	r := w.call(201, "POST", requests, fields{
		"number": "ЗР-1", "date": "2026-12-01T10:00:00Z", "clientName": "Иван", "phone": "9008120123", "model": "Golf", "vin": "WVWZZZ1JZXW000001", "advisorId": w.advisor,
		"reasons": []fields{{"reasonCode": 1, "reasonId": plan}, {"reasonCode": 2, "reasonId": check}},
		"lines": []fields{
			{"reasonCode": 1, "itemId": w.service, "quantity": 1, "price": "500000"},
			{"reasonCode": 2, "itemId": w.diagnostics, "quantity": 1, "price": "150000"},
		},
	})
	require.EqualValues(t, 1, r["estimateVersion"])
	require.Equal(t, "client", row(r, "reasons", 0)["source"])
	require.Equal(t, "pending", row(r, "lines", 0)["decision"])
	request := requests + "/" + r["id"].(string)

	// The act on the basis of the request.
	draft := w.call(200, "GET", inspections+"/based-on/repair_request/"+r["id"].(string), nil)
	require.Equal(t, w.car.String(), draft["vehicleId"])
	require.Equal(t, w.customer.String(), draft["customerId"])
	require.Equal(t, "Иван", draft["clientName"])
	require.Len(t, part(draft, "equipment"), 12)
	draft = fresh(draft)
	draft["number"], draft["date"] = "АО-1", "2026-12-02T09:00:00Z"
	draft["damages"] = []fields{{"zone": "front_left_door", "kind": "dent", "description": "под ручкой"}, {"zone": "windshield", "kind": "crack"}}
	draft["findings"] = []fields{{"description": "Изношены передние тормозные колодки"}}
	act := w.call(201, "POST", inspections, draft)
	object := inspections + "/" + act["id"].(string)
	first := w.attach(object, "вмятина.jpg", photograph(t, 90))
	require.Contains(t, w.printed(object, "vehicle_inspection"), "Черновик, не подписан")

	// Nobody signs an act without the mileage and the fuel.
	w.call(400, "POST", object+"/post", nil)
	edit := editable(act)
	edit["mileage"], edit["fuelLevel"] = 45210, "half"
	act = w.call(200, "PUT", object, edit)
	w.call(200, "POST", object+"/post", nil)
	act = w.call(200, "GET", object, nil)
	require.EqualValues(t, 1, act["revision"])
	w.call(200, "POST", object+"/post", nil)
	require.EqualValues(t, 1, w.call(200, "GET", object, nil)["revision"], "a repeated posting signs nothing new")

	// What is signed stays.
	refused := w.call(422, "DELETE", object+"/files/"+first, nil)
	require.Equal(t, "ATTACHMENT_PROTECTED", refused["code"])
	require.NotEmpty(t, row(w.call(200, "GET", object+"/files", nil), "items", 0)["protected"])
	edit = editable(w.call(200, "GET", object, nil))
	edit["mileage"] = 1
	w.call(409, "PUT", object, edit)
	signed := w.printed(object, "vehicle_inspection")
	for _, text := range []string{"Редакция 1", "Golf", "А001АА77", "WVWZZZ1JZXW000001", "45210 км", "1/2 (50 %)", "Мастер Петров", "Левая передняя дверь", "Вмятина", "под ручкой", "Лобовое стекло", "Огнетушитель", "Изношены передние", "вмятина.jpg"} {
		require.Contains(t, signed, text)
	}
	require.Len(t, pictures.FindAllString(signed, -1), 2, "the scheme and the photograph")

	// The findings of the act become a reason of the estimate.
	state := w.preview("repair_reception", "status", fields{"requestId": r["id"]})
	require.Len(t, state["findings"], 1)
	finding := row(state, "findings", 0)
	w.call(409, "GET", requests+"/based-on/vehicle_inspection/"+act["id"].(string), nil)
	edit = editable(r)
	edit["reasons"] = append(part(edit, "reasons"), fields{"complaint": finding["complaint"], "source": "inspection", "recommendationId": finding["recommendationId"]})
	edit["lines"] = append(part(edit, "lines"), fields{"reasonCode": 3, "itemId": w.brakes, "quantity": 1, "price": "300000"})
	r = w.call(200, "PUT", request, edit)
	require.EqualValues(t, 2, r["estimateVersion"])
	require.Equal(t, "inspection", row(r, "reasons", 2)["source"])
	require.Equal(t, "950000", r["totalAmount"])
	foreign := editable(r)
	foreign["reasons"] = append(part(foreign, "reasons"), fields{"complaint": "Чужая", "recommendationId": id.New()})
	w.call(409, "PUT", request, foreign)

	// Two reasons are agreed, one is declined.
	edit = editable(r)
	for i, decision := range []string{"agreed", "agreed", "declined"} {
		row(edit, "lines", i)["decision"] = decision
	}
	w.call(400, "PUT", request, edit) // a refusal has a reason
	row(edit, "lines", 2)["refusalReasonId"] = w.refusal()
	r = w.call(200, "PUT", request, edit)
	require.EqualValues(t, 2, r["estimateVersion"], "an answer does not change the offer")
	require.Equal(t, "650000", r["totalAmount"])
	require.Equal(t, "650000", r["agreedAmount"])
	require.NotEmpty(t, row(r, "lines", 2)["decidedAt"])
	offer := w.printed(request, "repair_offer")
	for _, text := range []string{"версия 2", "Отказ", "Согласовано", "источник: осмотр", "6 500,00"} {
		require.Contains(t, regexp.MustCompile(`[\x{00a0}\x{202f}]`).ReplaceAllString(offer, " "), text)
	}

	// The reception: only what is agreed, with the mileage the client signed.
	other := id.New()
	w.exec(`INSERT INTO cat_vehicles(id,code,name) VALUES($1,'V2','Polo')`, other)
	w.accept(409, r, fields{"customerId": w.customer, "vehicleId": other})
	accepted := w.accept(200, r, fields{"customerId": w.customer, "vehicleId": w.car})
	order := workOrders + "/" + accepted["result"].(fields)["data"].(fields)["orderId"].(string)
	o := w.call(200, "GET", order, nil)
	require.Len(t, part(o, "works"), 2)
	require.Equal(t, "650000", o["totalAmount"])
	require.EqualValues(t, 45210, o["mileage"])

	// The order cannot go beyond what the client agreed to.
	more := editable(o)
	more["works"] = append(part(more, "works"), fields{"itemId": w.brakes, "quantity": 1, "price": "300000"})
	require.Equal(t, "AUTO_NOT_AGREED", w.call(422, "PUT", order, more)["code"])
	dearer := editable(w.call(200, "GET", order, nil))
	row(dearer, "works", 0)["price"], row(dearer, "works", 0)["amount"] = "500001", "500001"
	require.Equal(t, "AUTO_NOT_AGREED", w.call(422, "PUT", order, dearer)["code"])
	started := editable(w.call(200, "GET", order, nil))
	started["stateId"] = stateWorking
	w.call(200, "PUT", order, started)
	w.call(200, "POST", order+"/post", nil)
	// The final act is printed when the work is finished; more work is agreed
	// only while the order is open.
	finish := w.finish(order)
	for _, form := range []string{"work_sheet", "service_order", "service_act"} {
		page := w.printed(order, form)
		require.Contains(t, page, "Плановое обслуживание", form)
		require.Contains(t, page, "Диагностика подвески", form)
		require.NotContains(t, page, "тормозных колодок", form)
		if form != "work_sheet" {
			require.Contains(t, regexp.MustCompile(`[\x{00a0}\x{202f}]`).ReplaceAllString(page, " "), "6 500,00", form)
		}
	}
	late := editable(r)
	late["description"] = "после работ"
	w.call(409, "PUT", request, late)
	finish["version"], finish["stateId"] = w.call(200, "GET", order, nil)["version"], stateWorking
	w.call(200, "PUT", order+"/repost", finish)

	// The client reconsiders: a new price needs a new answer, and the work
	// goes to the same order once.
	edit = editable(r)
	row(edit, "lines", 2)["price"], row(edit, "lines", 2)["decision"] = "250000", "agreed"
	w.call(400, "PUT", request, edit)
	row(edit, "lines", 2)["decision"] = "pending"
	r = w.call(200, "PUT", request, edit)
	require.EqualValues(t, 3, r["estimateVersion"])
	require.Equal(t, "900000", r["totalAmount"])
	require.Equal(t, "650000", r["agreedAmount"])
	moved := editable(r)
	row(moved, "lines", 0)["quantity"], row(moved, "lines", 0)["decision"] = 2, "pending"
	w.call(409, "PUT", request, moved)
	edit = editable(w.call(200, "GET", request, nil))
	row(edit, "lines", 2)["decision"] = "agreed"
	r = w.call(200, "PUT", request, edit)
	require.EqualValues(t, 1, w.preview("repair_reception", "status", fields{"requestId": r["id"]})["waiting"])
	replies := make(chan int, 2)
	for range 2 {
		go func() {
			status, _ := w.desk("POST", "/processings/repair_reception/commands/accept/run", fmt.Sprintf(`{"requestId":%q,"version":%v}`, r["id"], r["version"]))
			replies <- status
		}()
	}
	require.Equal(t, []int{200, 200}, []int{<-replies, <-replies})
	o = w.call(200, "GET", order, nil)
	require.Len(t, part(o, "works"), 3)
	require.Equal(t, "900000", o["totalAmount"])
	require.Equal(t, true, o["posted"])
	require.Contains(t, w.printed(order, "work_sheet"), "Замена тормозных колодок")

	versions := part(w.preview("estimate_versions", "list", fields{"requestId": r["id"]}), "versions")
	require.Len(t, versions, 3)
	second := versions[1].(fields)
	require.Equal(t, "650000", second["agreed"])
	require.Equal(t, "declined", row(second, "lines", 2)["decision"])
	require.Equal(t, "300000", row(second, "lines", 2)["price"])
	require.Equal(t, "agreed", row(versions[0].(fields), "lines", 2)["decision"])

	// Signing again makes another revision; the first prints as it was, after
	// the names, the lines and the files have changed.
	w.exec(`UPDATE cat_vehicle_equipment SET name='Огнетушитель ОП-2' WHERE name='Огнетушитель'`)
	require.Equal(t, signed, w.printed(object, "vehicle_inspection"))
	w.call(200, "POST", object+"/unpost", nil)
	require.Equal(t, "ATTACHMENT_PROTECTED", w.call(422, "DELETE", object+"/files/"+first, nil)["code"])
	loose := w.attach(object, "лишнее.jpg", photograph(t, 200))
	w.call(200, "DELETE", object+"/files/"+loose, nil)
	w.attach(object, "скол.jpg", photograph(t, 140))
	edit = editable(w.call(200, "GET", object, nil))
	edit["fuelLevel"] = "full"
	w.call(200, "PUT", object, edit)
	w.call(200, "POST", object+"/post", nil)
	now := w.printed(object, "vehicle_inspection")
	require.Contains(t, now, "Редакция 2")
	require.Contains(t, now, "Огнетушитель ОП-2")
	require.Len(t, pictures.FindAllString(now, -1), 3)
	revisions := part(w.preview("inspection_revisions", "list", fields{"inspectionId": act["id"]}), "rows")
	require.Len(t, revisions, 2)
	old := w.call(200, "POST", "/processings/inspection_revisions/commands/print/preview", fields{"inspectionId": act["id"], "revision": 1})
	require.Equal(t, pictures.FindAllString(signed, -1), pictures.FindAllString(old["page"].(string), -1))
	for _, text := range []string{"Редакция 1", "1/2 (50 %)", revisions[1].(fields)["code"].(string)} {
		require.Contains(t, old["page"], text)
		require.Contains(t, signed, text)
	}
	require.NotContains(t, old["page"], "ОП-2")
	w.call(200, "POST", object+"/unpost", nil)
	w.call(409, "DELETE", object, nil)
}

// A car taken without a request: the order comes first, the act and the
// estimate of further work after it.
func TestWalkInInspection(t *testing.T) {
	w := openWorkshop(t)
	o := w.call(201, "POST", workOrders, fields{
		"number": "ЗН-1", "date": "2026-12-01T10:00:00Z", "customerId": w.customer, "organizationId": w.organization, "currencyId": w.currency, "stateId": stateWorking,
		"vehicleId": w.car, "advisorId": w.advisor, "mileage": 2000, "works": []fields{{"itemId": w.service, "quantity": 1, "price": "500000"}}, "postImmediately": true,
	})
	order := workOrders + "/" + o["id"].(string)
	draft := fresh(w.call(200, "GET", inspections+"/based-on/work_order/"+o["id"].(string), nil))
	require.EqualValues(t, 2000, draft["mileage"])
	require.Equal(t, "Иванов", draft["clientName"])
	wrong := id.New()
	w.exec(`INSERT INTO cat_vehicles(id,code,name) VALUES($1,'V2','Polo')`, wrong)
	draft["number"], draft["fuelLevel"], draft["postImmediately"] = "АО-1", "full", true
	draft["findings"] = []fields{{"description": "Течёт амортизатор"}, {"description": "Изношены колодки"}}
	draft["vehicleId"] = wrong
	w.call(400, "POST", inspections, draft)
	draft["vehicleId"] = w.car
	act := w.call(201, "POST", inspections, draft)
	require.EqualValues(t, 1, w.call(200, "GET", inspections+"/"+act["id"].(string), nil)["revision"])

	offer := fresh(w.call(200, "GET", requests+"/based-on/vehicle_inspection/"+act["id"].(string), nil))
	require.Equal(t, "Golf", offer["model"])
	require.Equal(t, "+79008120123", offer["phone"])
	require.Equal(t, w.currency.String(), offer["currencyId"])
	require.Len(t, part(offer, "reasons"), 2)
	offer["number"] = "ЗР-1"
	offer["lines"] = []fields{{"reasonCode": 1, "itemId": w.diagnostics, "quantity": 1, "price": "100000", "decision": "agreed"}, {"reasonCode": 2, "itemId": w.brakes, "quantity": 1, "price": "300000", "decision": "declined", "refusalReasonId": w.refusal()}}
	r := w.call(201, "POST", requests, offer)
	rival := fresh(w.call(200, "GET", requests+"/based-on/work_order/"+o["id"].(string), nil))
	rival["number"], rival["reasons"] = "ЗР-2", []fields{{"reasonCode": 1, "complaint": "Стук"}}
	rival["lines"] = []fields{{"reasonCode": 1, "itemId": w.brakes, "quantity": 1, "price": "1", "decision": "agreed"}}
	second := w.call(201, "POST", requests, rival)
	state := w.preview("repair_reception", "status", fields{"requestId": r["id"]})
	require.Equal(t, o["id"], state["orderId"])
	require.Equal(t, false, state["linked"])

	// Two estimates race for one order: one wins.
	replies := make(chan int, 2)
	for _, estimate := range []fields{r, second} {
		go func() {
			status, _ := w.desk("POST", "/processings/repair_reception/commands/accept/run", fmt.Sprintf(`{"requestId":%q,"version":%v}`, estimate["id"], estimate["version"]))
			replies <- status
		}()
	}
	got := []int{<-replies, <-replies}
	slices.Sort(got)
	require.Equal(t, []int{200, 409}, got)
	o = w.call(200, "GET", order, nil)
	require.Len(t, part(o, "works"), 2)
	require.NotEmpty(t, o["repairRequest"])
	w.call(409, "GET", requests+"/based-on/work_order/"+o["id"].(string), nil)
	loser := second
	if w.preview("repair_reception", "status", fields{"requestId": second["id"]})["linked"] == true {
		loser = r
	}
	w.accept(409, loser, nil)

	// The work entered before the estimate keeps its own terms.
	edit := editable(o)
	row(edit, "works", 0)["price"], row(edit, "works", 0)["amount"] = "500001", "500001"
	require.Equal(t, "AUTO_NOT_AGREED", w.call(422, "PUT", order, edit)["code"])
	edit = editable(w.call(200, "GET", order, nil))
	row(edit, "works", 0)["price"], row(edit, "works", 0)["amount"] = "400000", "400000"
	w.call(200, "PUT", order+"/repost", edit)

	// A finished order takes no more work.
	w.finish(order)
	for _, estimate := range []fields{r, second} {
		if w.preview("repair_reception", "status", fields{"requestId": estimate["id"]})["linked"] == true {
			current := editable(w.call(200, "GET", requests+"/"+estimate["id"].(string), nil))
			current["description"] = "после работ"
			w.call(409, "PUT", requests+"/"+estimate["id"].(string), current)
		}
	}
}

// The rights, the options and the copy of an act.
func TestInspectionAccess(t *testing.T) {
	w := openWorkshop(t)
	input := fields{"number": "АО-1", "date": "2026-12-02T09:00:00Z", "vehicleId": w.car, "customerId": w.customer, "clientName": "Иван", "advisorId": w.advisor, "mileage": 45210, "fuelLevel": "half",
		"damages": []fields{{"zone": "roof", "kind": "scratch"}}, "findings": []fields{{"description": "Люфт"}}}
	for field, value := range (fields{"fuelLevel": "lots", "mileage": -1, "damages": []fields{{"zone": "moon", "kind": "dent"}}, "findings": []fields{{"description": " "}}}) {
		bad := maps.Clone(input)
		bad[field] = value
		w.call(400, "POST", inspections, bad)
	}
	act := w.call(201, "POST", inspections, input)
	object := inspections + "/" + act["id"].(string)
	file := w.attach(object, "крыша.jpg", photograph(t, 60))
	w.call(200, "POST", object+"/post", nil)

	list := "/processings/inspection_revisions/commands/list/preview"
	params := fields{"inspectionId": act["id"]}
	mechanic := w.as(content.RoleMechanic, nil)
	for _, path := range []string{object, object + "/files", object + "/files/" + file + "/content", object + "/print?format=vehicle_inspection"} {
		send(t, mechanic, 403, "GET", path, nil)
	}
	send(t, mechanic, 403, "POST", list, params)
	accountant := w.as(registry.RoleAccountant, nil)
	send(t, accountant, 200, "GET", object+"/print?format=vehicle_inspection", nil)
	send(t, accountant, 403, "POST", object+"/unpost", nil)

	// A hidden field closes the whole paper, a hidden record only its name.
	masked := w.as(registry.RoleManager, map[string]*security.FieldPolicy{"vehicle_inspection:read": {AllowedFields: []string{"*", "-mileage"}}})
	send(t, masked, 403, "GET", object+"/print?format=vehicle_inspection", nil)
	send(t, masked, 403, "POST", "/processings/inspection_revisions/commands/print/preview", fields{"inspectionId": act["id"], "revision": 1})
	anonymous := w.as(registry.RoleManager, map[string]*security.FieldPolicy{"counterparty:read": {AllowedFields: []string{"*", "-name"}}, "vehicle:read": {AllowedFields: []string{"*", "-vin"}}})
	page := send(t, anonymous, 200, "GET", object+"/print?format=vehicle_inspection", nil)["raw"]
	require.Contains(t, page, "скрыто")
	require.NotContains(t, page, "Иванов")
	require.NotContains(t, page, "WVWZZZ1JZXW000001")

	manager := w.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: []string{"document:vehicle_inspection:read", "document:vehicle_inspection:update", "document:vehicle_inspection:unpost", "processing:inspection_revisions:run"}})
	scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{"vehicle_inspection": {"organization": {id.New().String()}}}}, false)
	stranger := serveTradeDocumentsAs(t, w.db, security.WithDataScope(manager, scope.DataScope))
	for _, path := range []string{object, object + "/files", object + "/print?format=vehicle_inspection"} {
		send(t, stranger, 403, "GET", path, nil)
	}
	send(t, stranger, 403, "POST", list, params)
	send(t, stranger, 403, "POST", object+"/unpost", nil)

	// The option off: old acts are read and printed, new ones are not made.
	signed := w.printed(object, "vehicle_inspection")
	w.option("auto_service", false)
	input["number"] = "АО-2"
	w.call(422, "POST", inspections, input)
	require.Equal(t, signed, w.printed(object, "vehicle_inspection"))
	w.call(422, "DELETE", object+"/files/"+file, nil)
	w.option("auto_service", true)
	w.call(201, "POST", inspections, input)
	require.Equal(t, signed, w.printed(object, "vehicle_inspection"))

	// A removal and the signature at one time: a signed act keeps its files.
	draft := w.call(201, "POST", inspections, fields{"number": "АО-3", "date": "2026-12-02T09:00:00Z", "vehicleId": w.car, "clientName": "Иван", "advisorId": w.advisor, "mileage": 5, "fuelLevel": "half"})
	racing := inspections + "/" + draft["id"].(string)
	photo := w.attach(racing, "салон.jpg", photograph(t, 30))
	done := make(chan int, 2)
	go func() { status, _ := w.desk("POST", racing+"/post", ""); done <- status }()
	go func() { status, _ := w.desk("DELETE", racing+"/files/"+photo, ""); done <- status }()
	<-done
	<-done
	var kept, recorded int
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT cardinality(files) FROM automotive_inspection_revisions WHERE inspection_id=$1`, draft["id"]).Scan(&recorded))
	kept = len(part(w.call(200, "GET", racing+"/files", nil), "items"))
	require.Equal(t, recorded, kept)
	w.printed(racing, "vehicle_inspection")
}
