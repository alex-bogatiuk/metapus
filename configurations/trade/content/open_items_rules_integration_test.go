//go:build integration

package content_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// refuse checks that the request fails with code and changes nothing.
func (m *moneyFixture) refuse(t *testing.T, ctx context.Context, method, path string, body map[string]any, status int, code string) map[string]any {
	t.Helper()
	before := m.snapshot(t)
	out := callDocument(t, m.router, ctx, method, path, body, status)
	if code != "" {
		require.Equal(t, code, out["code"], out)
	}
	require.Equal(t, before, m.snapshot(t))
	return out
}

func (m *moneyFixture) unpost(t *testing.T, d *doc) {
	t.Helper()
	m.call(t, http.MethodPost, d.path+"/unpost", nil, 200)
}

func objects(out map[string]any) map[string]string {
	links := map[string]string{}
	details, _ := out["details"].(map[string]any)
	named, _ := details["objects"].([]any)
	for _, raw := range named {
		object := raw.(map[string]any)
		links[object["name"].(string)], _ = object["url"].(string)
	}
	return links
}

func TestSettlementControl(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	issue := m.sale(t, "РН-1", 1000, nil)
	cash := m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 400, nil, true)
	bank := m.pay(t, "bank-receipt", "customer_payment", "ПС-1", 600, nil, true)

	out := m.refuse(t, m.ctx, http.MethodPost, issue.path+"/unpost", nil, 422, settlements.CodeOverdrawn)
	message := out["message"].(string)
	for _, want := range []string{"РН-1", "ПКО-1", "ПС-1", "Сначала измените или отмените"} {
		require.Contains(t, message, want)
	}
	for _, sum := range []string{"400", "600", "1000", "10.00", "4.00", "6.00"} {
		require.NotContains(t, message, sum)
	}
	links := objects(out)
	require.Equal(t, strings.Replace(cash.path, "/document/", "/documents/", 1), links["ПКО-1"])
	require.Equal(t, strings.Replace(bank.path, "/document/", "/documents/", 1), links["ПС-1"])

	body := maps.Clone(issue.body)
	body["goods"], body["version"] = oneLine(m, 900), issue.out["version"]
	m.refuse(t, m.ctx, http.MethodPut, issue.path+"/repost", body, 422, settlements.CodeOverdrawn)
	m.refuse(t, m.ctx, http.MethodPost, issue.path+"/deletion-mark", map[string]any{"marked": true}, 422, settlements.CodeOverdrawn)

	// A reader of the bank's documents alone learns of the cash receipt only
	// that there is one.
	reader := m.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"document:goods_issue:read", "document:goods_issue:unpost", "document:bank_receipt:read",
	}})
	out = m.refuse(t, reader, http.MethodPost, issue.path+"/unpost", nil, 422, settlements.CodeOverdrawn)
	require.NotContains(t, out["message"], "ПКО-1")
	require.Contains(t, out["message"], "ПС-1")
	require.Contains(t, out["message"], "нет доступа")
	require.NotContains(t, objects(out), "ПКО-1")

	// Once the payments are unposted, the issue may go.
	m.unpost(t, cash)
	m.refuse(t, m.ctx, http.MethodPost, issue.path+"/unpost", nil, 422, settlements.CodeOverdrawn)
	m.unpost(t, bank)
	m.unpost(t, issue)
	m.customers(t, map[string]int{})

	// Two advances of 300, one spent: either payment may go, not both.
	first := m.pay(t, "cash-receipt", "customer_payment", "ПКО-2", 300, nil, true)
	second := m.pay(t, "cash-receipt", "customer_payment", "ПКО-3", 300, nil, true)
	spent := m.sale(t, "РН-2", 300, nil)
	m.customers(t, map[string]int{"advance:-": -300})
	m.unpost(t, first)
	out = m.refuse(t, m.ctx, http.MethodPost, second.path+"/unpost", nil, 422, settlements.CodeOverdrawn)
	require.Contains(t, out["message"], "РН-2")
	require.Contains(t, out["message"], "зачтено")
	m.unpost(t, spent)
	m.unpost(t, second)

	// A payment saved for a debt another payment has settled since.
	m.sale(t, "РН-3", 100, nil)
	late := m.pay(t, "cash-receipt", "customer_payment", "ПКО-4", 100, nil, false)
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-5", 100, nil, true)
	out = m.refuse(t, m.ctx, http.MethodPost, late.path+"/post", nil, 422, settlements.CodeOverdrawn)
	require.Contains(t, out["message"], "запишите этот документ ещё раз")
	m.edit(t, late, "/repost", nil, 200)
	m.customers(t, map[string]int{"advance:-": -100})
}

func TestAllocationLinesMatch(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	other, org, usd := m.addCounterparty(t, "P"), m.addOrganization(t, "ORG-B"), m.addCurrency(t)
	m.stockUp(t, org)
	contract := m.addContract(t, m.supplier, "sale", nil)
	own := m.sale(t, "РН-1", 100, nil)
	order := m.customerOrder(t, "ЗК-1", 100, nil)
	receipt := m.invoice(t, goods_receipt.Definition, "ПН-1", 100, nil, true)
	foreign := map[string]*doc{
		"плательщик": m.sale(t, "РН-2", 100, map[string]any{"payerId": other}), "договор": m.sale(t, "РН-3", 100, map[string]any{"contractId": contract}),
		"организация": m.sale(t, "РН-4", 100, map[string]any{"organizationId": org}), "валюта": m.sale(t, "РН-5", 100, map[string]any{"currencyId": usd}),
	}
	payment := func(kind string, document map[string]any) map[string]any {
		body := m.body("cash-receipt", "customer_payment", 100)
		body["allocation"] = []any{map[string]any{"kind": kind, "settlementDocument": document, "amount": "100"}}
		return body
	}
	for name, document := range foreign {
		out := m.refuse(t, m.ctx, http.MethodPost, "/document/cash-receipt", payment("debt", ref(settlements.GoodsIssue, document)), 422, settlements.CodeDocumentMismatch)
		require.Equal(t, "allocation[0]", out["details"].(map[string]any)["field"], name)
	}
	for _, line := range []struct {
		kind     string
		document map[string]any
	}{{"debt", ref(settlements.CustomerOrder, order)}, {"advance", ref(settlements.GoodsIssue, own)}, {"debt", ref(settlements.GoodsReceipt, receipt)}} {
		m.refuse(t, m.ctx, http.MethodPost, "/document/cash-receipt", payment(line.kind, line.document), 400, "VALIDATION_ERROR")
	}

	// The invoice changes hands after the payment is saved.
	draft := m.create(t, "/document/cash-receipt", "ПКО-1", payment("debt", ref(settlements.GoodsIssue, own)), false)
	m.edit(t, own, "/repost", map[string]any{"payerId": other}, 200)
	m.refuse(t, m.ctx, http.MethodPost, draft.path+"/post", nil, 422, settlements.CodeDocumentMismatch)

	// The same for the advances of an issue.
	prepaid := m.documentBody(goods_issue.Definition, "РН-6")
	prepaid["organizationId"], prepaid["payerId"], prepaid["goods"] = m.organization, other, oneLine(m, 100)
	prepaid["prepayment"] = []any{map[string]any{"customerOrderId": order.id, "amount": "10"}}
	out := m.refuse(t, m.ctx, http.MethodPost, "/document/goods-issue", prepaid, 422, settlements.CodeDocumentMismatch)
	require.Equal(t, "prepayment[0]", out["details"].(map[string]any)["field"])
	m.postMoney(t, "cash-receipt", "other", 100)
}

func TestOrderWithAdvance(t *testing.T) {
	m := newMoney(t)
	other, org, usd := m.addCounterparty(t, "P"), m.addOrganization(t, "ORG-B"), m.addCurrency(t)
	contract := m.addContract(t, m.supplier, "sale", nil)
	order := m.customerOrder(t, "ЗК-1", 500, nil)
	basis := map[string]any{"basis": ref(settlements.CustomerOrder, order)}
	payment := m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 300, basis, true)
	for field, value := range map[string]any{"payerId": other, "customerId": other, "organizationId": org, "contractId": contract, "currencyId": usd} {
		out := m.edit(t, order, "/repost", map[string]any{field: value}, 422)
		require.Equal(t, settlements.CodeOrderHasAdvance, out["code"], field)
	}
	m.edit(t, order, "/repost", map[string]any{"description": "тот же покупатель"}, 200)
	m.unpost(t, order)
	m.edit(t, order, "/repost", map[string]any{"stateId": order_state.Rejected}, 200)
	// Money for a closed order is still its money.
	m.edit(t, payment, "/repost", map[string]any{"amount": "250"}, 200)
	refund := m.pay(t, "cash-payment", "customer_refund", "РКО-1", 250, basis, true)
	m.customers(t, map[string]int{})
	m.unpost(t, refund)
	m.customers(t, map[string]int{"advance:ЗК-1": -250})
	m.call(t, http.MethodPost, order.path+"/deletion-mark", map[string]any{"marked": true}, 200)
	m.customers(t, map[string]int{"advance:ЗК-1": -250})
	m.call(t, http.MethodPost, refund.path+"/post", nil, 200)
	m.call(t, http.MethodPost, order.path+"/deletion-mark", map[string]any{"marked": false}, 200)
	m.edit(t, order, "", map[string]any{"payerId": other}, 200)
}

func TestPaymentBasis(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	draft := func(target, source string, d *doc, status int) map[string]any {
		t.Helper()
		return m.call(t, http.MethodGet, "/document/"+target+"/based-on/"+source+"/"+d.id.String(), nil, status)
	}
	order := m.customerOrder(t, "ЗК-1", 0, map[string]any{"goods": []map[string]any{{"itemId": m.oil, "quantity": 10, "price": "100", "amount": "1000"}}})
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 100, map[string]any{"basis": ref(settlements.CustomerOrder, order)}, true)
	require.Equal(t, "900", draft("bank-receipt", "customer_order", order, 200)["amount"])
	issue := m.sale(t, "РН-1", 0, map[string]any{"customerOrderId": order.id, "allocationMode": "manual", "goods": []map[string]any{{"itemId": m.oil, "quantity": 6, "price": "90", "amount": "540"}}})
	prepayment := draft("cash-receipt", "customer_order", order, 200)
	require.Equal(t, "300", prepayment["amount"], "4 of 10 at 100 are not shipped, 100 are paid")
	require.Equal(t, "customer_payment", prepayment["operation"])
	require.Equal(t, "auto", prepayment["allocationMode"])
	require.Equal(t, "100", draft("cash-payment", "customer_order", order, 200)["amount"])

	// Half of the draft's sum is saved without touching the lines.
	debt := draft("cash-receipt", "goods_issue", issue, 200)
	require.Equal(t, "540", debt["amount"])
	body := m.body("cash-receipt", "customer_payment", 270)
	body["basis"] = ref(settlements.GoodsIssue, issue)
	m.create(t, "/document/cash-receipt", "ПКО-2", body, true)
	require.Equal(t, "270", draft("bank-receipt", "goods_issue", issue, 200)["amount"])
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-3", 270, map[string]any{"basis": ref(settlements.GoodsIssue, issue)}, true)
	require.Contains(t, draft("cash-receipt", "goods_issue", issue, 400)["message"], "нечего оплачивать")

	m.pay(t, "cash-receipt", "customer_payment", "ПКО-4", 300, map[string]any{"basis": ref(settlements.CustomerOrder, order)}, true)
	require.Contains(t, draft("cash-receipt", "customer_order", order, 400)["message"], "уже оплачена авансом")

	open := m.customerOrder(t, "ЗК-2", 700, map[string]any{"stateId": nil})
	require.Equal(t, "700", draft("cash-receipt", "customer_order", open, 200)["amount"])
	require.Contains(t, draft("cash-payment", "customer_order", open, 400)["message"], "нет аванса")
	m.unpost(t, open)
	draft("cash-receipt", "customer_order", open, 400)
	m.edit(t, open, "/repost", map[string]any{"stateId": order_state.Rejected}, 200)
	draft("cash-receipt", "customer_order", open, 400)

	shipped := m.customerOrder(t, "ЗК-3", 50, nil)
	m.sale(t, "РН-2", 50, map[string]any{"customerOrderId": shipped.id})
	require.Contains(t, draft("cash-receipt", "customer_order", shipped, 400)["message"], "уже отгружен")

	// VAT on top of the prices is paid in advance too.
	taxed := m.customerOrder(t, "ЗК-4", 0, map[string]any{"vatMode": "on_top", "goods": []map[string]any{
		{"itemId": m.oil, "quantity": 10, "price": "100", "amount": "1000", "vatRateId": vat_rate.Standard},
	}})
	m.sale(t, "РН-3", 0, map[string]any{"customerOrderId": taxed.id, "goods": []map[string]any{{"itemId": m.oil, "quantity": 6, "price": "100", "amount": "600"}}})
	require.Equal(t, "488", draft("cash-receipt", "customer_order", taxed, 200)["amount"], "4 of 10 at 122")

	receipt := m.invoice(t, goods_receipt.Definition, "ПН-1", 400, nil, true)
	purchase := draft("bank-payment", "goods_receipt", receipt, 200)
	require.Equal(t, "400", purchase["amount"])
	require.Equal(t, "supplier_payment", purchase["operation"])
}

func TestSettlementAccess(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	order := m.customerOrder(t, "ЗК-1", 500, nil)
	issue := m.sale(t, "РН-1", 300, nil)
	cashier := m.roleUser(t, content.RoleCashier)
	fromIssue, fromOrder := "/document/cash-receipt/based-on/goods_issue/"+issue.id.String(), "/document/cash-receipt/based-on/customer_order/"+order.id.String()
	for path, amount := range map[string]string{fromIssue: "300", fromOrder: "500"} {
		require.Equal(t, amount, callDocument(t, m.router, cashier, http.MethodGet, path, nil, 200)["amount"])
	}
	for _, d := range []*doc{order, issue} {
		callDocument(t, m.router, cashier, http.MethodGet, d.path, nil, 200)
		callDocument(t, m.router, cashier, http.MethodPut, d.path, d.body, 403)
		callDocument(t, m.router, cashier, http.MethodPost, d.path+"/unpost", nil, 403)
	}
	body := m.body("cash-receipt", "customer_payment", 300)
	body["basis"], body["postImmediately"] = ref(settlements.GoodsIssue, issue), true
	paid := callDocument(t, m.router, cashier, http.MethodPost, "/document/cash-receipt", body, 201)
	m.customers(t, map[string]int{})

	hide := func(entity string, fields ...string) context.Context { return m.hiding(cashier, entity, fields...) }
	for _, field := range []string{"payer_id", "contract_id"} {
		callDocument(t, m.router, hide("goods_issue", field), http.MethodGet, fromIssue, nil, 403)
	}
	for _, field := range []string{"payer_id", "contract_id", "status", "total_amount", "goods.item_id", "goods.amount"} {
		callDocument(t, m.router, hide("customer_order", field), http.MethodGet, fromOrder, nil, 403)
	}
	callDocument(t, m.router, hide("customer_settlements", "amount"), http.MethodGet, fromIssue, nil, 403)
	otherOrganization := withSecurityProfile(cashier, map[string][]string{"organization": {id.New().String()}}, nil)
	require.NotEqual(t, 200, status(m, otherOrganization, fromIssue))

	movements := "/document/cash-receipt/" + paid["id"].(string) + "/movements"
	require.Contains(t, raw(t, m, cashier, movements), `"300"`)
	require.Contains(t, raw(t, m, cashier, movements), issue.id.String())
	for _, field := range []string{"amount", "allocation.amount"} {
		require.NotContains(t, raw(t, m, hide("cash_receipt", field), movements), `"300"`, field)
	}
	require.NotContains(t, raw(t, m, hide("cash_receipt", "allocation.settlement_document"), movements), issue.id.String())
}

// hiding is user who may not read the fields, "part.column" being a table
// part's, of the entity.
func (m *moneyFixture) hiding(user context.Context, entity string, fields ...string) context.Context {
	policy := &security.FieldPolicy{AllowedFields: []string{"*"}, TableParts: map[string][]string{}}
	for _, field := range fields {
		if part, column, ok := strings.Cut(field, "."); ok {
			policy.TableParts[part] = append(policy.TableParts[part], "-"+column)
		} else {
			policy.AllowedFields = append(policy.AllowedFields, "-"+field)
		}
	}
	for part, columns := range policy.TableParts {
		policy.TableParts[part] = append([]string{"*"}, columns...)
	}
	return withSecurityProfile(user, map[string][]string{"organization": {m.organization.String()}}, map[string]*security.FieldPolicy{entity + ":read": policy})
}

func raw(t *testing.T, m *moneyFixture, ctx context.Context, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
	require.Equal(t, 200, rec.Code, rec.Body.String())
	return rec.Body.String()
}

func status(m *moneyFixture, ctx context.Context, path string) int {
	rec := httptest.NewRecorder()
	m.router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
	return rec.Code
}

func TestAllocationOverHTTP(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	issue, other := m.sale(t, "РН-1", 100, nil), m.sale(t, "РН-2", 100, nil)
	first := m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 100, map[string]any{"basis": ref(settlements.GoodsIssue, issue)}, true)
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-2", 100, map[string]any{"basis": ref(settlements.GoodsIssue, other)}, true)
	list := func(ctx context.Context, field string, value any, status int) map[string]any {
		t.Helper()
		filter, err := json.Marshal([]map[string]any{{"field": field, "operator": "eq", "value": value}})
		require.NoError(t, err)
		return callDocument(t, m.router, ctx, http.MethodGet, "/document/cash-receipt?filter="+url.QueryEscape(string(filter)), nil, status)
	}
	items := list(m.ctx, "allocation.settlement_document", ref(settlements.GoodsIssue, issue), 200)["items"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, first.id.String(), items[0].(map[string]any)["id"])
	hidden := m.hiding(m.roleUser(t, content.RoleCashier), "cash_receipt", "allocation.settlement_document")
	list(hidden, "allocation.settlement_document", ref(settlements.GoodsIssue, issue), 403)
}

func TestSettlementReports(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	m.sale(t, "РН-1", 1000, nil)
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 1100, nil, true)
	m.sale(t, "РН-2", 300, map[string]any{"allocationMode": "manual"})
	m.invoice(t, goods_receipt.Definition, "ПН-1", 500, nil, true)
	router := m.reportRouter(t)
	run := func(report, register string, selected ...string) []map[string]any {
		t.Helper()
		user := withSecurityProfile(m.reportReader("report:"+report+":read", "register:"+register+":read", "document:goods_issue:read", "document:goods_receipt:read"),
			map[string][]string{"organization": {m.organization.String()}}, nil)
		return reportItems(t, callReport(t, router, user, http.MethodPost, "/reports/"+report,
			map[string]any{"select": selected, "filters": map[string]any{schema.ParamAsOfDate: "2026-11-30"}}, 200))
	}
	total := run(content.CustomerSettlementsReport, "customer_settlements", "counterparty_id", "currency_id", "amount")
	require.Len(t, total, 1)
	require.Equal(t, "200", total[0]["amount"])
	require.Len(t, run(content.CustomerSettlementsReport, "customer_settlements", "counterparty_id", "kind", "settlement_document", "currency_id", "amount"), 2)
	require.Len(t, run(content.SupplierSettlementsReport, "supplier_settlements", "counterparty_id", "kind", "settlement_document", "currency_id", "amount"), 1)
}

// A document that is only a line of another keeps from being deleted, as one
// in its header does.
func TestSettlementMarkedDeletion(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	meta := sdktest.BuildReadRegistry(m.reg)
	ctx := sdktest.WithReadService(m.ctx, sdktest.NewAuthorizedReadService(meta, nil))
	repo := sdktest.NewMarkedObjectsRepo(meta, postgres.NewEventLogRepo())
	reason := func(name string, d *doc) string {
		t.Helper()
		plan, err := repo.PlanDeletion(ctx, []domain.MarkedObjectRef{{EntityName: name, EntityID: d.id}})
		require.NoError(t, err)
		for _, item := range plan.Items {
			if item.EntityID == d.id {
				return string(item.Reason)
			}
		}
		t.Fatalf("%s is not in the plan", d.number)
		return ""
	}
	mark := func(d *doc) {
		t.Helper()
		m.call(t, http.MethodPost, d.path+"/deletion-mark", map[string]any{"marked": true}, 200)
	}
	issue := m.invoice(t, goods_issue.Definition, "РН-1", 100, nil, false)
	payment := m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 100, map[string]any{"allocation": []any{
		map[string]any{"kind": "debt", "settlementDocument": ref(settlements.GoodsIssue, issue), "amount": "100"},
	}}, false)
	mark(issue)
	require.Equal(t, "liveReference", reason(settlements.GoodsIssue, issue))
	m.edit(t, payment, "", map[string]any{"allocation": []any{map[string]any{"kind": "advance", "amount": "100"}}}, 200)
	require.Empty(t, reason(settlements.GoodsIssue, issue))

	order := m.customerOrder(t, "ЗК-1", 100, nil)
	prepaid := m.invoice(t, goods_issue.Definition, "РН-2", 100, map[string]any{"prepayment": []any{map[string]any{"customerOrderId": order.id, "amount": "10"}}}, false)
	mark(order)
	require.Equal(t, "liveReference", reason(settlements.CustomerOrder, order))
	m.edit(t, prepaid, "", map[string]any{"prepayment": []any{}, "allocationMode": "manual"}, 200)
	require.Empty(t, reason(settlements.CustomerOrder, order))
}

// Each pair starts together on an engine with the server's document locks.
func TestSettlementConcurrency(t *testing.T) {
	m := newMoney(t)
	locked := posting.NewLockingEngine(postgres.NewDocLocker())
	m.movements = installTradePosting(t, m.ctx, m.reg, locked)
	m.engine = locked
	m.router = m.settlementRouter(t)
	for range 8 {
		m.fundIssues(t)
	}
	type request struct {
		method, path string
		body         map[string]any
	}
	race := func(pair ...request) []*httptest.ResponseRecorder {
		results, start, done := make([]*httptest.ResponseRecorder, len(pair)), make(chan struct{}), make(chan struct{})
		for i, r := range pair {
			payload, err := json.Marshal(r.body)
			require.NoError(t, err)
			go func() {
				req := httptest.NewRequestWithContext(m.ctx, r.method, r.path, bytes.NewReader(payload))
				req.Header.Set("Content-Type", "application/json")
				results[i] = httptest.NewRecorder()
				<-start
				m.router.ServeHTTP(results[i], req)
				done <- struct{}{}
			}()
		}
		close(start)
		for range pair {
			<-done
		}
		return results
	}
	// outcome counts what succeeded; the others must be refused by the control.
	outcome := func(t *testing.T, results []*httptest.ResponseRecorder) int {
		t.Helper()
		succeeded := 0
		for _, r := range results {
			if r.Code < 300 {
				succeeded++
				continue
			}
			require.Equal(t, 422, r.Code, r.Body.String())
			require.Contains(t, r.Body.String(), settlements.CodeOverdrawn)
		}
		return succeeded
	}
	for i := range 5 {
		party := m.addCounterparty(t, fmt.Sprintf("RACE-%d", i))
		of := func(changes map[string]any) map[string]any {
			own := map[string]any{"counterpartyId": party}
			maps.Copy(own, changes)
			return own
		}
		balance := func(t *testing.T) map[string]int {
			t.Helper()
			own := map[string]int{}
			for key, amount := range m.positions(t, "customer") {
				if strings.HasSuffix(key, fmt.Sprintf("/%d", i)) {
					own[key] += amount
				}
			}
			return own
		}
		number := func(name string) string { return fmt.Sprintf("%s/%d", name, i) }
		sale := func(name string, amount int, changes map[string]any) *doc {
			return m.sale(t, number(name), amount, map[string]any{"payerId": party, "allocationMode": changes["mode"]})
		}

		t.Run(fmt.Sprintf("stored payments %d", i), func(t *testing.T) {
			issue := sale("А", 1000, nil)
			line := func(name string) *doc {
				return m.pay(t, "cash-receipt", "customer_payment", number(name), 700, of(map[string]any{"basis": ref(settlements.GoodsIssue, issue)}), false)
			}
			a, b := line("a1"), line("a2")
			require.Equal(t, 1, outcome(t, race(request{http.MethodPost, a.path + "/post", nil}, request{http.MethodPost, b.path + "/post", nil})))
			require.Equal(t, 300, balance(t)[number("debt:А")])
		})
		t.Run(fmt.Sprintf("payment against unposting %d", i), func(t *testing.T) {
			issue := sale("Б", 500, nil)
			payment := m.pay(t, "cash-receipt", "customer_payment", number("b1"), 500, of(map[string]any{"allocation": []any{
				map[string]any{"kind": "debt", "settlementDocument": ref(settlements.GoodsIssue, issue), "amount": "500"},
			}}), false)
			require.Equal(t, 1, outcome(t, race(request{http.MethodPost, payment.path + "/post", nil}, request{http.MethodPost, issue.path + "/unpost", nil})))
			require.Zero(t, balance(t)[number("debt:Б")])
		})
		t.Run(fmt.Sprintf("issues spending one advance %d", i), func(t *testing.T) {
			order := m.customerOrder(t, number("ЗК"), 1000, map[string]any{"payerId": party})
			m.pay(t, "cash-receipt", "customer_payment", number("c1"), 300, of(map[string]any{"basis": ref(settlements.CustomerOrder, order)}), true)
			spend := func(name string) *doc {
				return m.invoice(t, goods_issue.Definition, number(name), 300, map[string]any{"payerId": party, "allocationMode": "manual",
					"prepayment": []any{map[string]any{"customerOrderId": order.id, "amount": "300"}}}, false)
			}
			a, b := spend("В1"), spend("В2")
			require.Equal(t, 1, outcome(t, race(request{http.MethodPost, a.path + "/post", nil}, request{http.MethodPost, b.path + "/post", nil})))
			require.Zero(t, balance(t)[number("advance:ЗК")])
			// Money for the order while it is unposted: both are allowed.
			more := m.body("cash-receipt", "customer_payment", 50)
			more["counterpartyId"], more["basis"], more["postImmediately"] = party, ref(settlements.CustomerOrder, order), true
			require.Equal(t, 2, outcome(t, race(request{http.MethodPost, "/document/cash-receipt", more}, request{http.MethodPost, order.path + "/unpost", nil})))
			require.Equal(t, -50, balance(t)[number("advance:ЗК")])
		})
		t.Run(fmt.Sprintf("payment against another payer of the order %d", i), func(t *testing.T) {
			payer, next := m.addCounterparty(t, fmt.Sprintf("PAYER-%d", i)), m.addCounterparty(t, fmt.Sprintf("NEXT-%d", i))
			order := m.customerOrder(t, number("ЗП"), 1000, map[string]any{"payerId": payer})
			prepaid := m.body("cash-receipt", "customer_payment", 200)
			prepaid["counterpartyId"], prepaid["basis"], prepaid["postImmediately"] = payer, ref(settlements.CustomerOrder, order), true
			changed := maps.Clone(order.body)
			changed["payerId"], changed["version"] = next, order.out["version"]
			results := race(request{http.MethodPost, "/document/cash-receipt", prepaid}, request{http.MethodPut, order.path + "/repost", changed})
			for i, code := range []string{settlements.CodeDocumentMismatch, settlements.CodeOrderHasAdvance} {
				if results[i].Code >= 300 {
					require.Equal(t, 422, results[i].Code, results[i].Body.String())
					require.Contains(t, results[i].Body.String(), code)
				}
			}
			paid := 0
			if results[0].Code < 300 {
				paid = 200
			}
			// Whoever comes first, the money stays with the one who paid.
			require.EqualValues(t, -paid, m.buyerDebt(t, settlementKey(m.organization, payer, id.Nil(), m.currency)))
			require.Zero(t, m.buyerDebt(t, settlementKey(m.organization, next, id.Nil(), m.currency)))
		})
		t.Run(fmt.Sprintf("payments spread at once %d", i), func(t *testing.T) {
			lone := m.addCounterparty(t, fmt.Sprintf("LONE-%d", i))
			m.sale(t, number("Г"), 1000, map[string]any{"payerId": lone})
			pay := func() request {
				body := m.body("cash-receipt", "customer_payment", 700)
				body["counterpartyId"], body["postImmediately"] = lone, true
				return request{http.MethodPost, "/document/cash-receipt", body}
			}
			succeeded := outcome(t, race(pay(), pay()))
			require.GreaterOrEqual(t, succeeded, 1)
			require.EqualValues(t, 1000-700*succeeded, m.buyerDebt(t, settlementKey(m.organization, lone, id.Nil(), m.currency)))
			m.positions(t, "customer")
		})
	}
}
