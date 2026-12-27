//go:build integration

package content_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func TestWorkOrderSettlements(t *testing.T) {
	f := newBins(t)
	work, person := f.service(t)
	second := id.New()
	f.exec(t, "INSERT INTO cat_employees(id,code,name) VALUES ($1,'E2','Петров')", second)
	f.exec(t, "UPDATE cat_items SET time_norm=20000 WHERE id=$1", work)
	payer := f.addCounterparty(t, "PAYER")
	contract := f.addContract(t, payer, settlement_parties.Sale, &f.currency)
	body := f.documentBody(work_order.Definition, "ЗН-010")
	delete(body, "goods")
	body["works"] = []fields{{"itemId": work, "workCode": 1, "quantity": 1, "price": "1000"}}
	body["performers"] = []fields{{"employeeId": person, "workCode": 1, "share": 60}, {"employeeId": second, "workCode": 1, "share": 40}}
	body["organizationId"], body["postImmediately"], body["stateId"] = f.organization, true, workInProgress
	body["payerId"], body["contractId"] = payer, contract
	path := documentPath(work_order.Definition)
	order := f.call(t, http.MethodPost, path, body, 201)
	key := order["id"].(string)
	url := path + "/" + key
	delete(body, "postImmediately")
	body["works"].([]fields)[0]["lineId"] = order["works"].([]any)[0].(fields)["lineId"]
	change := func(state string, status int) {
		t.Helper()
		body["version"], body["stateId"] = order["version"], state
		out := f.call(t, http.MethodPut, url+"/repost", body, status)
		if status == 200 {
			order = out
		}
	}
	m := &moneyFixture{stockFixture: f.stockFixture, router: f.router}
	m.cash = m.account(t, false, f.organization, f.currency)
	m.bank = m.account(t, true, f.organization, f.currency)
	// Keep enough cash for both refunds. Only the order balance may reject one.
	m.postMoney(t, "cash-receipt", "other", 2000)
	payment := func(kind, operation string, amount, status int) fields {
		t.Helper()
		b := m.body(kind, operation, amount)
		b["organizationId"], b["counterpartyId"], b["contractId"] = f.organization, payer, contract
		b["basis"], b["postImmediately"] = fields{"refType": "WorkOrder", "refId": key}, true
		return m.call(t, http.MethodPost, "/document/"+kind, b, status)
	}
	cashier := f.roleUser(t, content.RoleCashier)
	suggest := func(kind, amount string) {
		t.Helper()
		out := callDocument(t, f.router, cashier, http.MethodGet, "/document/"+kind+"/based-on/work_order/"+key, nil, 200)
		require.Equal(t, amount, out["amount"])
		require.Equal(t, payer.String(), out["counterpartyId"])
		require.Equal(t, contract.String(), out["contractId"])
	}
	router := f.printRouter(t)
	printForm := func(form string, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(f.ctx, http.MethodGet, url+"/print?format="+form, nil))
		require.Equal(t, status, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	require.Contains(t, printForm("standard", 200), "Мойка")
	printForm("act", 400)
	report := func(key string, cols ...string) []fields {
		t.Helper()
		return reportItems(t, callReport(t, f.router, f.ctx, http.MethodPost, "/reports/"+key, fields{"select": cols}, 200))
	}
	journal := func(stage, advance, paid, debt string) {
		t.Helper()
		rows := report(content.WorkOrdersReport, "work_order_id.number", "status", "advance", "paid", "debt")
		require.Len(t, rows, 1)
		row := rows[0]
		require.Equal(t, []any{"ЗН-010", stage, advance, paid, debt}, []any{row["work_order_id__number"], row["status"], row["advance"], row["paid"], row["debt"]})
	}
	suggest("cash-receipt", "1000")
	payment("cash-receipt", "customer_payment", 400, 201)
	suggest("cash-payment", "400")
	payment("cash-payment", "customer_refund", 100, 201)
	require.Equal(t, settlements.CodeOverdrawn, payment("cash-receipt", "customer_payment", 701, 422)["code"])
	change("01960000-0000-7000-8000-000000000105", 422)
	body["works"].([]fields)[0]["price"] = "200"
	change(workCompleted, 422)
	body["works"].([]fields)[0]["price"] = "1000"
	draft := m.body("cash-receipt", "customer_payment", 100)
	draft["organizationId"], draft["counterpartyId"], draft["contractId"] = f.organization, payer, contract
	draft["basis"] = fields{"refType": "WorkOrder", "refId": key}
	stale := m.save(t, "cash-receipt", draft, false)
	f.exec(t, "UPDATE cat_items SET time_norm=50000 WHERE id=$1", work)
	change(workCompleted, 200)
	journal("Выполнен", "300", "300", "0")
	require.Empty(t, report(content.WorkOutputReport, "hours", "output"))
	require.Contains(t, printForm("act", 200), "Акт выполненных работ")
	suggest("cash-receipt", "700")
	change(workClosed, 200)
	require.Equal(t, "300", order["appliedAdvance"])
	f.call(t, http.MethodPost, stale+"/post", nil, 400)
	journal("Закрыт", "0", "300", "700")
	rows := report(content.WorkOutputReport, "employee_id.name", "hours", "output")
	require.Len(t, rows, 2)
	amounts := map[string][]any{}
	for _, row := range rows {
		amounts[row["employee_id__name"].(string)] = []any{row["hours"], row["output"]}
	}
	require.Equal(t, map[string][]any{"Иванов": {"1.2", "600"}, "Петров": {"0.8", "400"}}, amounts)
	suggest("cash-receipt", "700")
	change(workInProgress, 200)
	journal("В работе", "300", "300", "0")
	require.Empty(t, report(content.WorkOutputReport, "hours", "output"))
	change(workCompleted, 200)
	change(workClosed, 200)
	journal("Закрыт", "0", "300", "700")
	payment("bank-receipt", "customer_payment", 400, 201)
	suggest("cash-receipt", "300")
	change(workInProgress, 400)
	payment("cash-receipt", "customer_payment", 300, 201)
	require.Equal(t, settlements.CodeOverdrawn, payment("cash-payment", "customer_refund", 1001, 422)["code"])
	payment("bank-payment", "customer_refund", 50, 201)
	suggest("cash-receipt", "50")
	payment("cash-receipt", "customer_payment", 50, 201)
	suggest("cash-payment", "1000")
	journal("Закрыт", "0", "1000", "0")
	registryPath := "/reports/" + content.WorkOrdersReport
	query := fields{"select": []string{"work_order_id.number", "debt"}}
	callReport(t, f.router, cashier, http.MethodPost, registryPath, query, 200)
	for _, key := range []string{content.WorkOrdersReport, content.WorkOutputReport} {
		manager := f.roleUser(t, registry.RoleManager)
		callReport(t, f.router, manager, http.MethodGet, "/reports/"+key+"/metadata", nil, 200)
		callReport(t, f.router, manager, http.MethodPost, "/reports/"+key, fields{}, 200)
	}
	callReport(t, f.router, m.hiding(cashier, "customer_settlements", "amount"), http.MethodPost, registryPath, query, 403)
	other := withSecurityProfile(cashier, map[string][]string{"organization": {id.New().String()}}, nil)
	require.Empty(t, reportItems(t, callReport(t, f.router, other, http.MethodPost, registryPath, query, 200)))
	callReport(t, f.router, cashier, http.MethodPost, "/reports/"+content.WorkOutputReport, fields{"select": []string{"hours"}}, 403)
	callReport(t, f.router, m.hiding(f.roleUser(t, registry.RoleManager), "work_order", "works.time_norm"), http.MethodPost, "/reports/"+content.WorkOutputReport, fields{"select": []string{"hours"}}, 403)
	// Only one of two simultaneous refunds can take the last 700.
	startRefund := func() <-chan answer {
		b := m.body("cash-payment", "customer_refund", 700)
		b["organizationId"], b["counterpartyId"], b["contractId"] = f.organization, payer, contract
		b["basis"], b["postImmediately"] = fields{"refType": "WorkOrder", "refId": key}, true
		return f.start(t, http.MethodPost, "/document/cash-payment", b)
	}
	a, b := startRefund(), startRefund()
	first, secondRefund := <-a, <-b
	require.ElementsMatch(t, []int{201, 422}, []int{first.status, secondRefund.status}, "%v %v", first.body, secondRefund.body)
	if first.status == 201 {
		first = secondRefund
	}
	require.Equal(t, settlements.CodeOverdrawn, first.body["code"])
	journal("Закрыт", "0", "300", "700")
	payment("bank-receipt", "customer_payment", 700, 201)
	journal("Закрыт", "0", "1000", "0")
}
