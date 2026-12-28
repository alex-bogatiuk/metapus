//go:build integration

package content_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

// newSupplied is a plant whose router serves the processings too.
func newSupplied(t *testing.T) *workshop {
	t.Helper()
	f := newPlant(t)
	sdktest.RegisterProcessingRoutes(f.router.Group(""), f.reg, nil, nil)
	return f
}

func (r *repair) ask(t *testing.T, ctx context.Context, command string, more fields, want int) fields {
	t.Helper()
	body := fields{"workOrderId": r.current["id"]}
	for key, value := range more {
		body[key] = value
	}
	answer := callDocument(t, r.f.router, ctx, http.MethodPost, "/processings/"+content.SupplyStatus+"/commands/"+command+"/preview", body, want)
	if want != 200 {
		return answer
	}
	return answer["data"].(fields)
}

func (r *repair) status(t *testing.T, more ...any) fields {
	t.Helper()
	query := fields{}
	for i := 0; i < len(more); i += 2 {
		query[more[i].(string)] = more[i+1]
	}
	return r.ask(t, r.f.ctx, "status", query, 200)
}

// shown gives chosen columns of the lines.
func shown(status fields, columns ...string) [][]any {
	rows := [][]any{}
	for _, line := range status["lines"].([]any) {
		row := make([]any, len(columns))
		for i, column := range columns {
			row[i] = line.(fields)[column]
		}
		rows = append(rows, row)
	}
	return rows
}

func (r *repair) trace(t *testing.T, ctx context.Context, part string, at int) fields {
	t.Helper()
	return r.ask(t, ctx, "trace", fields{"code": r.line(part, at)["code"]}, 200)
}

// parts are the quantities of a source by a column of its documents or places.
func parts(trace fields, source, of, name string) map[any]any {
	got := map[any]any{}
	for _, one := range trace[source].(fields)[of].([]any) {
		got[one.(fields)[name]] = one.(fields)["quantity"]
	}
	return got
}

// One item is needed by two works. What there is of it is counted once, the
// warehouse decides what can be issued, and the rest of the shop stays in sight.
func TestSupplyStatus(t *testing.T) {
	f := newSupplied(t)
	f.bought(t, day(11, 1), f.warehouse, 3, 100)
	f.bought(t, day(11, 1), f.other, 2, 100)
	job := f.repair(t, "ЗН-1", []fields{}, []fields{f.line(4, "workCode", 11), f.line(4, "workCode", 12)})

	status := job.status(t)
	require.Equal(t, true, status["issuable"])
	require.Equal(t, f.warehouse.String(), status["warehouse"].(fields)["id"])
	require.Len(t, status["warehouses"], 2)
	require.Equal(t, [][]any{
		{11.0, 4.0, 4.0, 0.0, 3.0, "Можно выдать частично"},
		{12.0, 4.0, 1.0, 3.0, 0.0, "Не хватает"},
	}, shown(status, "work", "required", "free", "lacking", "available", "label"))
	status = job.status(t, "warehouseId", f.other)
	require.Equal(t, [][]any{{4.0, 0.0, 2.0}, {1.0, 3.0, 0.0}}, shown(status, "free", "lacking", "available"), "the other warehouse changes the issue, not the supply")
	job.ask(t, f.ctx, "status", fields{"warehouseId": f.addOrganization(t, "ORG-X")}, 400)

	// The draft takes the chosen warehouse and offers exactly what is told.
	drafts := documentPath(workshop_issue.Definition) + "/based-on/work_order/" + job.current["id"].(string)
	draft := f.call(t, http.MethodGet, drafts+"?warehouseId="+f.other.String(), nil, 200)
	require.Equal(t, f.other.String(), draft["warehouseId"])
	require.Equal(t, 2.0, goodsOf(draft)[0]["quantity"])
	require.Len(t, goodsOf(draft), 1)
	for _, query := range []string{"?warehouse=" + f.other.String(), "?workOrderId=" + f.other.String(), "?number=1", "?warehouseId=x", "?warehouseId="} {
		f.call(t, http.MethodGet, drafts+query, nil, 400)
	}

	// The order reserves all five and three more are bought for it.
	order := job.supply(t, func(_ fields, lines []fields) { lines[0]["reserve"] = 3 })
	placed := f.ordered(t, f.line(3, "customerOrderId", order["id"]))
	status = job.status(t)
	require.Equal(t, order["id"], status["order"].(fields)["id"])
	require.Equal(t, [][]any{
		{3.0, 1.0, 0.0, 0.0, 3.0, "partly"},
		{0.0, 2.0, 2.0, 0.0, 0.0, "elsewhere"},
	}, shown(status, "reserved", "coming", "free", "lacking", "available", "state"))
	require.Equal(t, [][]any{{0.0, 0.0}, {0.0, 2.0}}, shown(status, "unordered", "unplaced"), "two more are to be bought for the order")
	require.Equal(t, []map[string]any{{"reserved": "3", "placed": "1"}, {"reserved": "0", "placed": "2"}},
		f.supplyRows(t, f.ctx, fields{"select": []string{"reserved", "placed"}, "orderBy": "line_code", "orderDir": "asc"}), "the report tells the same")

	// A part is issued, returned and issued again.
	job.move(t, workshop_issue.Definition, job.part("materials", 0, 3))
	require.Equal(t, [][]any{{3.0, 0.0, 0.0}, {0.0, 0.0, 0.0}}, shown(job.status(t), "inWorkshop", "reserved", "available"))
	job.move(t, workshop_return.Definition, job.part("materials", 0, 2))
	require.Equal(t, [][]any{{1.0, 2.0, 2.0}, {0.0, 0.0, 0.0}}, shown(job.status(t), "inWorkshop", "reserved", "available"))
	trace := job.trace(t, f.ctx, "materials", 0)
	require.Equal(t, map[any]any{"Выдача в цех": 3.0, "Возврат из цеха": -2.0}, func() map[any]any {
		got := map[any]any{}
		for _, one := range trace["workshop"].(fields)["documents"].([]any) {
			name := []rune(one.(fields)["name"].(string))
			label := "Возврат из цеха"
			if one.(fields)["quantity"].(float64) > 0 {
				label = "Выдача в цех"
			}
			require.NotEmpty(t, name)
			require.NotEmpty(t, one.(fields)["url"])
			got[label] = one.(fields)["quantity"]
		}
		return got
	}())
	require.Equal(t, 1.0, trace["workshop"].(fields)["total"])
	require.Equal(t, 2.0, trace["reserved"].(fields)["total"])
	require.Equal(t, 3.0, trace["coming"].(fields)["total"], "the item, not the line")
	require.Equal(t, map[any]any{f.other.String(): 2.0}, parts(trace, "free", "places", "id"))
	var kept float64
	for _, one := range trace["reserved"].(fields)["documents"].([]any) {
		kept += one.(fields)["quantity"].(float64)
	}
	require.Equal(t, 2.0, kept, "the documents add up to the reserve")
	travelling := trace["coming"].(fields)["documents"].([]any)[0].(fields)
	require.Contains(t, travelling["name"], placed["number"])
	require.Contains(t, travelling["url"], placed["id"])
	job.move(t, workshop_issue.Definition, job.part("materials", 0, 2))
	require.Equal(t, []any{3.0, 0.0}, shown(job.status(t), "inWorkshop", "reserved")[0])

	// All arrives and is issued; nothing is left to say but that.
	f.arrived(t, f.byOrder(3, placed, "customerOrderId", order["id"]))
	job.move(t, workshop_issue.Definition, job.part("materials", 0, 1), job.part("materials", 1, 2))
	require.Equal(t, []any{4.0, "Выдано"}, shown(job.status(t), "inWorkshop", "label")[0])
	require.Equal(t, []any{2.0, "На другом складе"}, shown(job.status(t), "inWorkshop", "label")[1])
	job.ask(t, f.ctx, "trace", fields{"code": 999}, 400)
}

// What another order keeps is neither free nor lacking twice, and a reserve
// that lies elsewhere does not stop an issue from the free stock here.
func TestSupplyStatusOfOthersReserve(t *testing.T) {
	f := newSupplied(t)
	f.bought(t, day(11, 1), f.warehouse, 5, 100)
	other := f.repair(t, "ЗН-1", []fields{f.line(4, "price", "400")}, []fields{})
	other.supply(t, nil)
	job := f.repair(t, "ЗН-2", []fields{f.line(3, "price", "400")}, []fields{})
	require.Equal(t, [][]any{{0.0, 1.0, 2.0, 1.0}}, shown(job.status(t), "reserved", "free", "lacking", "available"))
	require.Equal(t, map[any]any{f.warehouse.String(): 1.0}, parts(job.trace(t, f.ctx, "goods", 0), "free", "places", "id"))
	job.notMoved(t, accumulation.CodeInsufficientBalance, workshop_issue.Definition, job.part("goods", 0, 2))

	// The reserve is in the warehouse of the order, the free stock in the other.
	f.bought(t, day(11, 2), f.other, 4, 100)
	require.Equal(t, [][]any{{4.0, "ready"}}, shown(other.status(t), "available", "state"))
	require.Equal(t, [][]any{{4.0, 4.0, "ready"}}, shown(other.status(t, "warehouseId", f.other), "reserved", "available", "state"))
	body := other.moving(workshop_issue.Definition, other.part("goods", 0, 4))
	body["warehouseId"] = f.other
	f.call(t, http.MethodPost, documentPath(workshop_issue.Definition), withPosting(body), 201)
	status := other.status(t)
	require.Equal(t, [][]any{{4.0, 0.0, "issued"}}, shown(status, "inWorkshop", "reserved", "state"))
	require.Len(t, status["surplus"], 1)
	require.Equal(t, 4.0, status["surplus"].([]any)[0].(fields)["reserved"], "the reserve nobody needs is told apart")
}

// A work order says why nothing can be issued; one begun before the workshop
// keeps account, or in a shop without it, still sees its supply.
func TestSupplyStatusOutsideTheWorkshop(t *testing.T) {
	f := newWorkshop(t)
	sdktest.RegisterProcessingRoutes(f.router.Group(""), f.reg, nil, nil)
	f.bought(t, day(11, 1), f.warehouse, 5, 100)
	old := f.repair(t, "ЗН-1", []fields{f.line(2, "price", "400")}, []fields{})
	for _, on := range []bool{false, true} {
		f.setWorkshop(t, on)
		status := old.status(t)
		require.Equal(t, []any{true, false, false}, []any{status["active"], status["workshop"], status["issuable"]})
		require.Equal(t, [][]any{{2.0, "Есть на складе"}}, shown(status, "available", "label"))
		if on {
			require.Contains(t, status["reason"], "без цехового учёта")
		} else {
			require.NotContains(t, status, "reason")
		}
	}
	job := f.repair(t, "ЗН-2", []fields{f.line(1, "price", "400")}, []fields{})
	job.move(t, workshop_issue.Definition, job.part("goods", 0, 1))
	job.close(t)
	status := job.status(t)
	require.Equal(t, []any{false, false}, []any{status["active"], status["issuable"]})
	require.NotEmpty(t, status["reason"])
	require.Empty(t, status["lines"])
	old.close(t)
	f.setWorkshop(t, false)
	f.setWorkOrders(t, false)
	job.ask(t, f.ctx, "status", fields{}, 422)
	job.ask(t, f.ctx, "trace", fields{"code": 1}, 422)
}

// A source out of sight refuses the whole answer, as a zero would lie. A
// document or a warehouse out of sight is counted without a name.
func TestSupplyStatusRights(t *testing.T) {
	f := newSupplied(t)
	f.bought(t, day(11, 1), f.warehouse, 1, 100)
	f.bought(t, day(11, 1), f.other, 2, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(9, "price", "400")}, []fields{})
	order := job.supply(t, func(_ fields, lines []fields) { lines[0]["reserve"] = 1 })
	placed := f.ordered(t, f.line(3, "customerOrderId", order["id"]))
	job.move(t, workshop_issue.Definition, job.part("goods", 0, 1))
	receipt := f.arrived(t, f.byOrder(1, placed, "customerOrderId", order["id"]))

	keeper := f.roleUser(t, content.RoleStorekeeper)
	for role, want := range map[string]int{registry.RoleManager: 200, registry.RoleAccountant: 200, content.RoleStorekeeper: 200, content.RoleCashier: 403} {
		answer := job.ask(t, f.roleUser(t, role), "status", fields{}, want)
		raw, err := json.Marshal(answer)
		require.NoError(t, err)
		for _, money := range []string{"cost", "price", "amount"} {
			require.NotContains(t, string(raw), money, role)
		}
	}
	hiding := func(key, field string) context.Context {
		return withSecurityProfile(keeper, nil, map[string]*security.FieldPolicy{key + ":read": {AllowedFields: []string{"*", "-" + field}}})
	}
	for _, key := range []string{stock.Register.Key(), customer_orders.Register.Key(), supplier_orders.Register.Key(), work_in_progress.Register.Key()} {
		for _, command := range []string{"status", "trace"} {
			job.ask(t, hiding(key, "quantity"), command, fields{"code": job.line("goods", 0)["code"]}, 403)
		}
	}
	job.ask(t, hiding(work_order.Definition.Key, "customer_id"), "status", fields{}, 403)
	job.ask(t, withSecurityProfile(keeper, map[string][]string{"organization": {f.addOrganization(t, "ORG-B").String()}}, nil), "status", fields{}, 403)

	// Only one warehouse is in the reader's sight.
	limited := sdktest.WithPolicyRules(f.roleUser(t, registry.RoleManager), []security.PolicyRule{&security_profile.PolicyRule{
		ID: id.New(), EntityName: warehouse.Definition.Key, Expression: "doc.id == '" + f.other.String() + "'", Effect: "deny", Actions: []string{"read"}, Enabled: true,
	}})
	status := job.ask(t, limited, "status", fields{}, 200)
	require.Len(t, status["warehouses"], 1)
	require.Equal(t, [][]any{{9.0, 1.0, 1.0, 2.0, 2.0, 3.0}}, shown(status, "required", "inWorkshop", "reserved", "coming", "free", "lacking"), "the whole is told, the hidden warehouse is not")
	job.ask(t, limited, "status", fields{"warehouseId": f.other}, 400)
	raw, err := json.Marshal(job.trace(t, limited, "goods", 0))
	require.NoError(t, err)
	require.NotContains(t, string(raw), f.other.String())
	require.Equal(t, map[any]any{"": 2.0}, parts(job.trace(t, limited, "goods", 0), "free", "places", "name"))

	// Without the right to a kind of documents their numbers are not told.
	blind := withoutPermissions(t, f, keeper, "document:"+goods_receipt.Definition.Key+":read", "document:"+supplier_order.Definition.Key+":read")
	trace := job.trace(t, blind, "goods", 0)
	raw, err = json.Marshal(trace)
	require.NoError(t, err)
	for _, secret := range []any{receipt["number"], receipt["id"], placed["number"], placed["id"]} {
		require.NotContains(t, string(raw), secret)
	}
	require.Equal(t, 1.0, trace["reserved"].(fields)["total"])
	require.Equal(t, 2.0, trace["coming"].(fields)["total"])
	require.Equal(t, map[any]any{"": 2.0}, parts(trace, "coming", "documents", "name"))
}

// An employee takes the goods and brings them back; the only performer of the
// work order is offered, and one who has left is not.
func TestWorkshopPeople(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(11, 1), f.warehouse, 5, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "400")}, []fields{})
	require.Equal(t, f.person.String(), f.draftOf(t, workshop_issue.Definition, work_order.Definition, job.current)["recipientId"])
	body := job.moving(workshop_issue.Definition, job.part("goods", 0, 2))
	body["recipientId"] = f.person
	path := documentPath(workshop_issue.Definition)
	issue := f.call(t, http.MethodPost, path, withPosting(body), 201)
	require.Equal(t, f.person.String(), issue["recipientId"])
	require.Equal(t, f.person.String(), f.draftOf(t, workshop_return.Definition, work_order.Definition, job.current)["returnedById"])

	second := id.New()
	f.exec(t, `INSERT INTO cat_employees(id,code,name) VALUES ($1,'E2','Петров')`, second)
	job.body["performers"].([]fields)[1]["employeeId"] = second
	job.turn(t, workInProgress)
	require.Empty(t, f.draftOf(t, workshop_issue.Definition, work_order.Definition, job.current)["recipientId"], "of two the user chooses")

	f.exec(t, `UPDATE cat_employees SET deletion_mark = TRUE WHERE id = $1`, f.person)
	delete(body, "postImmediately")
	body["goods"] = []fields{job.part("goods", 0, 1)}
	body["number"] = "ВЦ-НОВЫЙ"
	require.Contains(t, f.call(t, http.MethodPost, path, body, 400)["message"], "Получил")
	body["number"], body["version"], body["organizationId"] = issue["number"], issue["version"], issue["organizationId"]
	f.call(t, http.MethodPut, pathOf(workshop_issue.Definition, issue)+"/repost", body, 200)
	back := job.moving(workshop_return.Definition, job.part("goods", 0, 1))
	back["returnedById"] = f.person
	require.Contains(t, f.call(t, http.MethodPost, documentPath(workshop_return.Definition), back, 400)["message"], "Сдал")
	back["returnedById"] = second
	f.call(t, http.MethodPost, documentPath(workshop_return.Definition), withPosting(back), 201)
}

// Both work orders are told that the last pieces can be issued; only one gets
// them, and the other is told the truth afterwards.
func TestSupplyStatusOfTheLastPieces(t *testing.T) {
	f := newSupplied(t)
	f.bought(t, day(11, 1), f.warehouse, 4, 100)
	var jobs []*repair
	for _, number := range []string{"ЗН-1", "ЗН-2"} {
		job := f.repair(t, number, []fields{f.line(3, "price", "400")}, []fields{})
		require.Equal(t, [][]any{{3.0, "ready"}}, shown(job.status(t), "available", "state"))
		jobs = append(jobs, job)
	}
	var racing []<-chan answer
	for _, job := range jobs {
		racing = append(racing, f.start(t, http.MethodPost, documentPath(workshop_issue.Definition), withPosting(job.moving(workshop_issue.Definition, job.part("goods", 0, 3)))))
	}
	won := 0
	for i, race := range racing {
		got := <-race
		if got.status == 201 {
			won++
			require.Equal(t, [][]any{{"issued"}}, shown(jobs[i].status(t), "state"))
			continue
		}
		require.Contains(t, []int{409, 422}, got.status, got.body)
	}
	require.Equal(t, 1, won)
	f.holds(t, f.warehouse, 1)
	for _, job := range jobs {
		if state := shown(job.status(t), "state")[0][0]; state != "issued" {
			require.Equal(t, [][]any{{1.0, 2.0, "partly"}}, shown(job.status(t), "available", "lacking", "state"))
		}
	}
}
