//go:build integration

package content_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

type jsonFields = map[string]any

// garage is a car service of two departments with a repair in one of its bays.
type garage struct {
	t  *testing.T
	db *sdktest.Tenant
	garageRefs
	call  func(method, path, body string) (int, map[string]any)
	order jsonFields
	body  jsonFields
}

type garageRefs struct {
	customer, currency, warehouse, oil, person        id.ID
	department, otherDepartment                       id.ID
	shop, otherShop, strangeShop, bay, otherBay, spot id.ID
}

func newGarage(t *testing.T, autoService, workshopStock bool) *garage {
	t.Helper()
	db := sdktest.NewTenant(t, content.Automotive())
	g := &garage{t: t, db: db}
	g.customer, g.currency, g.warehouse, g.oil = seedCustomerOrderRefs(t, db)
	for _, key := range []*id.ID{&g.person, &g.department, &g.otherDepartment, &g.shop, &g.otherShop, &g.strangeShop, &g.bay, &g.otherBay, &g.spot} {
		*key = id.New()
	}
	work := id.New()
	g.exec(`UPDATE cat_currencies SET is_base=TRUE WHERE id=$1`, g.currency)
	g.exec(`INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'WO','Замена масла','service','усл.')`, work)
	g.exec(`INSERT INTO cat_employees(id,code,name) VALUES ($1,'EMP','Петров')`, g.person)
	g.exec(`INSERT INTO cat_departments(id,code,name) VALUES ($1,'D1','Сервис Север'),($2,'D2','Сервис Юг')`, g.department, g.otherDepartment)
	g.exec(`INSERT INTO cat_workshops(id,code,name,owner_id) VALUES ($1,'W1','Ремзона',$4),($2,'W2','Кузовной цех',$4),($3,'W3','Мойка Юг',$5)`, g.shop, g.otherShop, g.strangeShop, g.department, g.otherDepartment)
	g.exec(`INSERT INTO cat_service_bays(id,code,name,owner_id) VALUES ($1,'B1','Пост 1',$4),($3,'B3','Пост 3',$4),($2,'B2','Пост 2',$5)`, g.bay, g.otherBay, g.spot, g.shop, g.otherShop)
	g.call = serveTradeDocuments(t, db)
	g.option("work_orders", true)
	g.option("auto_service", autoService)
	g.option("workshop_stock", workshopStock)
	g.request("POST", "/document/goods-receipt", jsonFields{
		"number": "ПН-1", "supplierId": g.customer, "currencyId": g.currency, "warehouseId": g.warehouse,
		"date": "2026-11-25T10:00:00Z", "postImmediately": true, "goods": []jsonFields{{"itemId": g.oil, "quantity": 9, "price": "80"}},
	}, 201)
	g.body = jsonFields{
		"number": "ЗН-1", "customerId": g.customer, "currencyId": g.currency, "warehouseId": g.warehouse,
		"date": "2026-11-28T10:00:00Z", "stateId": "01960000-0000-7000-8000-000000000102", "postImmediately": true,
		"works": []jsonFields{{"itemId": work, "workCode": 1, "quantity": 1, "price": "1000"}}, "performers": []jsonFields{{"employeeId": g.person, "share": 100}},
		"goods": []jsonFields{{"itemId": g.oil, "quantity": 5, "price": "200"}},
	}
	if autoService {
		g.at(g.body, g.department, g.shop, g.bay)
	}
	g.keep(g.request("POST", "/document/work-order", g.body, 201))
	return g
}

func (g *garage) exec(sql string, args ...any) {
	g.t.Helper()
	_, err := g.db.Pool.Exec(g.db.AdminContext(), sql, args...)
	require.NoError(g.t, err)
}

func (g *garage) option(key string, on bool) {
	g.t.Helper()
	g.request("PUT", "/options/"+key, jsonFields{"enabled": on}, 200)
}

func (g *garage) request(method, path string, input jsonFields, want int) jsonFields {
	g.t.Helper()
	return g.requestAs(g.call, method, path, input, want)
}

func (g *garage) requestAs(call func(string, string, string) (int, map[string]any), method, path string, input jsonFields, want int) jsonFields {
	g.t.Helper()
	payload := []byte{}
	if input != nil {
		var err error
		payload, err = json.Marshal(input)
		require.NoError(g.t, err)
	}
	status, out := call(method, path, string(payload))
	require.Equal(g.t, want, status, out)
	return out
}

func (g *garage) as(role string, wrap func(context.Context) context.Context) func(string, string, string) (int, map[string]any) {
	g.t.Helper()
	var permissions []string
	require.NoError(g.t, g.db.Pool.QueryRow(g.db.AdminContext(), `SELECT array_agg(p.code) FROM auth_roles r
 JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, role).Scan(&permissions))
	user := g.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{role}, Permissions: permissions})
	if wrap != nil {
		user = wrap(user)
	}
	return serveTradeDocumentsAs(g.t, g.db, user)
}

func (g *garage) keep(stored jsonFields) {
	g.order = stored
	delete(g.body, "postImmediately")
	g.body["version"], g.body["organizationId"] = stored["version"], stored["organizationId"]
	for _, part := range []string{"works", "goods"} {
		g.body[part].([]jsonFields)[0]["lineId"] = stored[part].([]any)[0].(jsonFields)["lineId"]
	}
}

func (g *garage) at(body jsonFields, department, shop, bay any) jsonFields {
	body["departmentId"], body["workshopId"], body["serviceBayId"] = department, shop, bay
	return body
}

func (g *garage) moving(quantity int) jsonFields {
	return jsonFields{
		"number": "ВЦ-" + id.New().String()[24:], "date": "2026-11-28T11:00:00Z", "workOrderId": g.order["id"], "warehouseId": g.warehouse, "postImmediately": true,
		"goods": []jsonFields{{"itemId": g.oil, "quantity": quantity, "workOrderLine": g.order["goods"].([]any)[0].(jsonFields)["code"]}},
	}
}

func (g *garage) draft(target string) jsonFields {
	g.t.Helper()
	return g.request("GET", target+"/based-on/work_order/"+g.order["id"].(string), nil, 200)
}

func (g *garage) placed(doc jsonFields, place ...any) {
	g.t.Helper()
	want := make([]any, len(place))
	for i, key := range place {
		if key != nil {
			want[i] = key.(id.ID).String()
		}
	}
	require.Equal(g.t, want, []any{doc["departmentId"], doc["workshopId"], doc["serviceBayId"]})
}

const issues, returns = "/document/workshop-issues", "/document/workshop-returns"

// The goods go to the place of the work order. The place stays with the
// document when the work order moves, and it is always one that exists.
func TestWorkshopPlaces(t *testing.T) {
	g := newGarage(t, true, true)
	draft := g.draft(issues)
	g.placed(draft, g.department, g.shop, g.bay)
	require.Equal(t, g.person.String(), draft["recipientId"])

	for name, tt := range map[string]struct {
		place [3]any
		says  string
	}{
		"a bay of another workshop":        {[3]any{g.department, g.shop, g.otherBay}, "пост указанного цеха"},
		"a workshop of another department": {[3]any{g.department, g.strangeShop, nil}, "цех указанного подразделения"},
		"a workshop of no department":      {[3]any{nil, g.shop, nil}, "укажите подразделение"},
		"a bay of no workshop":             {[3]any{g.department, nil, g.bay}, "укажите цех"},
		"a bay that does not exist":        {[3]any{g.department, g.shop, id.New()}, "пост указанного цеха"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, target := range []string{issues, returns} {
				body := g.at(g.moving(1), tt.place[0], tt.place[1], tt.place[2])
				delete(body, "postImmediately")
				require.Contains(t, g.request("POST", target, body, 400)["message"], tt.says)
			}
		})
	}

	// The storekeeper issues to the place of the work order or to a chosen one.
	keeper := g.as(trade.RoleStorekeeper, nil)
	first := g.moving(2)
	first["recipientId"] = g.person
	issue := g.requestAs(keeper, "POST", issues, first, 201)
	g.placed(issue, g.department, g.shop, g.bay)
	g.placed(g.requestAs(keeper, "POST", issues, g.at(g.moving(1), g.department, g.shop, g.spot), 201), g.department, g.shop, g.spot)

	// The work order moves on with goods in the workshop.
	g.at(g.body, g.department, g.otherShop, g.otherBay)
	g.keep(g.request("PUT", "/document/work-order/"+g.order["id"].(string)+"/repost", g.body, 200))
	g.placed(g.order, g.department, g.otherShop, g.otherBay)
	path := issues + "/" + issue["id"].(string)
	g.placed(g.request("GET", path, nil, 200), g.department, g.shop, g.bay)
	g.placed(g.draft(returns), g.department, g.otherShop, g.otherBay)
	back := g.requestAs(keeper, "POST", returns, g.moving(1), 201)
	g.placed(back, g.department, g.otherShop, g.otherBay)
	g.placed(g.request("POST", issues, g.moving(1), 201), g.department, g.otherShop, g.otherBay)

	// The bay is closed for good: the old document is still corrected, a new one
	// does not go there.
	g.exec(`UPDATE cat_service_bays SET deletion_mark=TRUE WHERE id=$1`, g.bay)
	edit := func(more jsonFields) jsonFields {
		delete(first, "postImmediately")
		stored := g.request("GET", path, nil, 200)
		first["version"], first["organizationId"], first["number"] = stored["version"], stored["organizationId"], stored["number"]
		for key, value := range more {
			first[key] = value
		}
		return g.request("PUT", path+"/repost", first, 200)
	}
	g.placed(edit(nil), g.department, g.shop, g.bay)
	g.request("POST", issues, g.at(g.moving(1), g.department, g.shop, g.bay), 400)
	g.placed(edit(g.at(jsonFields{}, nil, nil, nil)), nil, nil, nil)
	g.placed(edit(g.at(jsonFields{}, g.department, g.shop, g.spot)), g.department, g.shop, g.spot)

	print := func(call func(string, string, string) (int, map[string]any), path, form string) string {
		t.Helper()
		status, out := call("GET", path+"/print?format="+form, "")
		require.Equal(t, 200, status, out)
		return out["raw"].(string)
	}
	page := print(keeper, path, "workshop_issue_place")
	for _, want := range []string{"Подразделение", "Сервис Север", "Ремзона", "Пост 3", "Петров", "ЗН-1", "Масло 5W-30"} {
		require.Contains(t, page, want)
	}
	for _, cost := range []string{"80", "0,80", "Себестоимость", "Сумма"} {
		require.NotContains(t, page, ">"+cost+"<")
	}
	require.Contains(t, print(keeper, returns+"/"+back["id"].(string), "workshop_return_place"), "Кузовной цех")
	blind := g.as(trade.RoleStorekeeper, func(user context.Context) context.Context {
		return sdktest.WithFieldPolicies(user, map[string]*security.FieldPolicy{
			"workshop_issue:read": {AllowedFields: []string{"*", "-workshop_id"}}, "work_order:read": {AllowedFields: []string{"*", "-workshop_id"}},
		})
	})
	require.NotContains(t, print(blind, path, "workshop_issue_place"), "Ремзона")
	hidden := g.requestAs(blind, "POST", issues, g.moving(1), 201)
	g.placed(g.request("GET", issues+"/"+hidden["id"].(string), nil, 200), nil, nil, nil)

	// The mechanic sees the place on the work sheet, not the documents.
	mechanic := g.as(content.RoleMechanic, nil)
	g.requestAs(mechanic, "GET", path, nil, 403)
	g.requestAs(mechanic, "POST", issues, g.moving(1), 403)
	g.requestAs(mechanic, "POST", "/processings/work_order_supply/commands/status/preview", jsonFields{"workOrderId": g.order["id"]}, 403)
	g.requestAs(g.as(registry.RoleManager, nil), "POST", "/processings/work_order_supply/commands/status/preview", jsonFields{"workOrderId": g.order["id"]}, 200)
}

// The two options are independent: goods are issued without a place, and a
// place needs no account of the workshop.
func TestWorkshopPlacesByOptions(t *testing.T) {
	for _, tt := range []struct{ service, stock bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("service %t, stock %t", tt.service, tt.stock), func(t *testing.T) {
			g := newGarage(t, tt.service, tt.stock)
			status := g.request("POST", "/processings/work_order_supply/commands/status/preview", jsonFields{"workOrderId": g.order["id"]}, 200)["data"].(jsonFields)
			require.Equal(t, []any{tt.stock, tt.stock}, []any{status["workshop"], status["issuable"]})
			require.Equal(t, 5.0, status["lines"].([]any)[0].(jsonFields)["available"])
			if !tt.stock {
				require.Equal(t, "OPTION_DISABLED", g.request("POST", issues, g.moving(1), 422)["code"])
				return
			}
			if !tt.service {
				g.request("POST", issues, g.at(g.moving(1), g.department, g.shop, g.bay), 403)
				draft := g.draft(issues)
				require.NotContains(t, draft, "workshopId")
				require.Equal(t, g.person.String(), draft["recipientId"])
				issue := g.request("POST", issues, g.moving(5), 201)
				require.NotContains(t, issue, "workshopId")
				g.option("auto_service", true)
				g.placed(g.request("GET", issues+"/"+issue["id"].(string), nil, 200), nil, nil, nil)
				return
			}
			// Without the option the place is kept out of sight.
			issue := g.request("POST", issues, g.moving(5), 201)
			for _, stage := range []string{"01960000-0000-7000-8000-000000000103", "01960000-0000-7000-8000-000000000104"} {
				g.body["stateId"] = stage
				g.keep(g.request("PUT", "/document/work-order/"+g.order["id"].(string)+"/repost", g.body, 200))
			}
			g.option("auto_service", false)
			path := issues + "/" + issue["id"].(string)
			require.NotContains(t, g.request("GET", path, nil, 200), "workshopId")
			_, forms := g.call("GET", issues+"/print-forms", "")
			require.NotContains(t, fmt.Sprint(forms), "workshop_issue_place")
			g.option("auto_service", true)
			g.placed(g.request("GET", path, nil, 200), g.department, g.shop, g.bay)
		})
	}
}

// A copy goes to a place of its own work order.
func TestWorkshopPlacesAreNotCopied(t *testing.T) {
	stack, err := sdktest.Assemble(content.Automotive())
	require.NoError(t, err)
	entities := sdktest.BuildReadRegistry(sdktest.Compose(stack))
	for _, key := range []string{workshop_issue.Definition.Key, workshop_return.Definition.Key} {
		def, ok := entities.Get(key)
		require.True(t, ok)
		left := map[string]bool{}
		for _, field := range def.Fields {
			left[field.Name] = field.NoCopy
		}
		for _, name := range []string{"departmentId", "workshopId", "serviceBayId"} {
			require.True(t, left[name], key+"."+name)
		}
	}
}
