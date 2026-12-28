//go:build integration

package content_test

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// newPrepaying is a company with cash to pay its suppliers from.
func newPrepaying(t *testing.T) *moneyFixture {
	t.Helper()
	m := newMoney(t)
	m.postMoney(t, "cash-receipt", "other", 100_000)
	m.postMoney(t, "bank-receipt", "other", 100_000)
	return m
}

// at is a line of quantity pieces for 100 each; brought is one of them that
// comes by the supplier order.
func (m *moneyFixture) at(quantity int) map[string]any {
	return map[string]any{"itemId": m.oil, "quantity": quantity, "price": "100", "amount": strconv.Itoa(quantity * 100)}
}

func (m *moneyFixture) brought(quantity int, order *doc) map[string]any {
	line := m.at(quantity)
	line["supplierOrderId"] = order.id
	return line
}

func (m *moneyFixture) purchase(t *testing.T, number string, quantity int, changes map[string]any) *doc {
	t.Helper()
	body := map[string]any{"date": "2026-11-20T10:00:00Z", "organizationId": m.organization, "supplierId": m.supplier, "warehouseId": m.warehouse, "currencyId": m.currency,
		"goods": []map[string]any{m.at(quantity)}}
	maps.Copy(body, changes)
	return m.create(t, documentPath(supplier_order.Definition), number, body, true)
}

func (m *moneyFixture) arrival(t *testing.T, number string, changes map[string]any, lines ...map[string]any) *doc {
	t.Helper()
	body := map[string]any{"goods": lines}
	maps.Copy(body, changes)
	return m.invoice(t, goods_receipt.Definition, number, 0, body, true)
}

// prepay pays the supplier on the basis of the order.
func (m *moneyFixture) prepay(t *testing.T, number string, amount int, order *doc) *doc {
	t.Helper()
	return m.pay(t, "cash-payment", "supplier_payment", number, amount, map[string]any{"basis": ref(settlements.SupplierOrder, order)}, true)
}

// change saves the order with its lines, which keep their codes.
func (m *moneyFixture) change(t *testing.T, order *doc, changes map[string]any, status int) map[string]any {
	t.Helper()
	m.read(t, order)
	lines := []map[string]any{}
	for i := range order.out["goods"].([]any) {
		line := map[string]any{}
		for _, key := range []string{"lineId", "itemId", "quantity", "price", "amount", "vatRateId", "refused"} {
			if value, ok := order.line("goods", i)[key]; ok {
				line[key] = value
			}
		}
		lines = append(lines, line)
	}
	all := map[string]any{"goods": lines}
	maps.Copy(all, changes)
	return m.edit(t, order, "/repost", all, status)
}

func (m *moneyFixture) prepayment(t *testing.T, ctx context.Context, target string, order *doc, status int) map[string]any {
	t.Helper()
	return callDocument(t, m.router, ctx, http.MethodGet, "/document/"+target+"/based-on/supplier_order/"+order.id.String(), nil, status)
}

func TestSupplierPrepaymentBasis(t *testing.T) {
	m := newPrepaying(t)
	order := m.purchase(t, "ЗС-1", 10, nil)
	for _, target := range []string{"cash-payment", "bank-payment"} {
		draft := m.prepayment(t, m.ctx, target, order, 200)
		require.Equal(t, "1000", draft["amount"])
		require.Equal(t, "supplier_payment", draft["operation"])
		require.Equal(t, m.supplier.String(), draft["counterpartyId"])
		require.Equal(t, order.id.String(), draft["basis"].(map[string]any)["refId"])
	}
	m.prepay(t, "РКО-1", 100, order)
	require.Equal(t, "900", m.prepayment(t, m.ctx, "bank-payment", order, 200)["amount"])

	// 6 arrived at another price and not paid by the advance, 1 is refused: 3 are left.
	m.arrival(t, "ПН-1", map[string]any{"allocationMode": "manual"}, map[string]any{"itemId": m.oil, "quantity": 6, "price": "90", "amount": "540", "supplierOrderId": order.id})
	refused := m.at(10)
	refused["lineId"], refused["refused"] = order.line("goods", 0)["lineId"], 1
	m.change(t, order, map[string]any{"goods": []map[string]any{refused}}, 200)
	require.Equal(t, "200", m.prepayment(t, m.ctx, "cash-payment", order, 200)["amount"])
	m.prepay(t, "РКО-2", 200, order)
	require.Contains(t, m.prepayment(t, m.ctx, "cash-payment", order, 400)["message"], "уже оплачено авансом")
	m.arrival(t, "ПН-2", nil, m.brought(3, order))
	require.Contains(t, m.prepayment(t, m.ctx, "cash-payment", order, 400)["message"], "на основании приходной накладной")

	taxed := m.at(10)
	taxed["vatRateId"] = vat_rate.Standard
	onTop := m.purchase(t, "ЗС-2", 0, map[string]any{"vatMode": "on_top", "goods": []map[string]any{taxed}})
	m.arrival(t, "ПН-3", map[string]any{"vatMode": "on_top"}, m.brought(6, onTop))
	require.Equal(t, "488", m.prepayment(t, m.ctx, "cash-payment", onTop, 200)["amount"], "4 of 10 at 122")

	unpriced := m.purchase(t, "ЗС-3", 0, map[string]any{"goods": []map[string]any{{"itemId": m.oil, "quantity": 5}}})
	require.Contains(t, m.prepayment(t, m.ctx, "cash-payment", unpriced, 400)["message"], "нет цен")
	mixed := m.purchase(t, "ЗС-часть", 0, map[string]any{"goods": []map[string]any{{"itemId": m.oil, "quantity": 5}, {"itemId": m.oil, "quantity": 1, "price": "200"}}})
	require.Contains(t, m.prepayment(t, m.ctx, "cash-payment", mixed, 400)["message"], "нет цен")

	other := m.purchase(t, "ЗС-4", 5, nil)
	m.unpost(t, other)
	require.Contains(t, m.prepayment(t, m.ctx, "cash-payment", other, 400)["message"], "по проведённому заказу")
	m.change(t, other, map[string]any{"status": "cancelled"}, 200)
	require.Contains(t, m.prepayment(t, m.ctx, "cash-payment", other, 400)["message"], "ещё не закрыт")
}

func TestSupplierOrderPrepayment(t *testing.T) {
	m := newPrepaying(t)
	order, other := m.purchase(t, "ЗС-1", 20, nil), m.purchase(t, "ЗС-2", 5, nil)
	payment := m.prepay(t, "РКО-1", 1000, order)
	require.Equal(t, "advance", payment.line("allocation", 0)["kind"])
	require.Equal(t, order.id.String(), payment.line("allocation", 0)["settlementDocument"].(map[string]any)["refId"])
	m.prepay(t, "РКО-2", 500, other)
	m.pay(t, "bank-payment", "supplier_payment", "СС-1", 50, nil, true)
	m.suppliers(t, map[string]int{"advance:ЗС-1": -1000, "advance:ЗС-2": -500, "advance:-": -50})

	// The order's own advance comes first, the free one waits.
	first := m.arrival(t, "ПН-1", nil, m.brought(6, order))
	require.Len(t, first.out["prepayment"], 1)
	require.Equal(t, order.id.String(), first.line("prepayment", 0)["supplierOrderId"])
	require.EqualValues(t, "600", first.line("prepayment", 0)["amount"])
	m.suppliers(t, map[string]int{"advance:ЗС-1": -400, "advance:ЗС-2": -500, "advance:-": -50})
	m.arrival(t, "ПН-2", nil, m.brought(7, order))
	m.suppliers(t, map[string]int{"debt:ПН-2": 250, "advance:ЗС-2": -500})
	// Another order's advance waits for its own goods.
	m.arrival(t, "ПН-3", nil, m.at(1))
	m.suppliers(t, map[string]int{"debt:ПН-2": 250, "debt:ПН-3": 100, "advance:ЗС-2": -500})
	// Once the order is closed, its advance is free.
	m.change(t, other, map[string]any{"status": "cancelled"}, 200)
	m.arrival(t, "ПН-4", nil, m.at(2))
	m.suppliers(t, map[string]int{"debt:ПН-2": 250, "debt:ПН-3": 100, "advance:ЗС-2": -300})
	// The money the supplier returns is that of the closed order.
	m.pay(t, "cash-receipt", "supplier_refund", "ПКО-1", 300, nil, true)
	m.suppliers(t, map[string]int{"debt:ПН-2": 250, "debt:ПН-3": 100})

	router := m.reportRouter(t)
	m.purchase(t, "ЗС-5", 5, nil)
	late := m.purchase(t, "ЗС-6", 5, nil)
	m.prepay(t, "РКО-3", 70, late)
	user := withSecurityProfile(m.reportReader("report:"+content.SupplierSettlementsReport+":read", "register:supplier_settlements:read", "document:supplier_order:read", "document:goods_receipt:read"),
		map[string][]string{"organization": {m.organization.String()}}, nil)
	rows := reportItems(t, callReport(t, router, user, http.MethodPost, "/reports/"+content.SupplierSettlementsReport,
		map[string]any{"select": []string{"kind", "settlement_document", "currency_id", "amount"}, "filters": map[string]any{schema.ParamAsOfDate: "2026-11-30"}}, 200))
	require.Len(t, rows, 3, "two debts and the advance under its order: %v", rows)
}

func TestReceiptOffsetsSeveralOrders(t *testing.T) {
	m := newPrepaying(t)
	first := m.purchase(t, "ЗС-1", 10, nil)
	second := m.purchase(t, "ЗС-2", 10, map[string]any{"date": "2026-11-21T10:00:00Z"})
	m.prepay(t, "РКО-1", 1000, first)
	m.prepay(t, "РКО-2", 500, second)
	m.pay(t, "cash-payment", "supplier_payment", "РКО-3", 50, nil, true)

	// 300 by the first, 700 by the second and 100 by none: neither order pays
	// for the other's goods or for the surplus.
	receipt := m.arrival(t, "ПН-1", nil, m.brought(7, second), m.brought(3, first), m.at(1))
	got := map[string]any{}
	for i := range receipt.out["prepayment"].([]any) {
		line := receipt.line("prepayment", i)
		order, _ := line["supplierOrderId"].(string)
		got[order] = line["amount"]
	}
	require.Equal(t, map[string]any{first.id.String(): "300", second.id.String(): "500", "": "50"}, got)
	m.suppliers(t, map[string]int{"debt:ПН-1": 250, "advance:ЗС-1": -700})
	// The rest of the first order is still paid for.
	m.arrival(t, "ПН-2", nil, m.brought(7, first))
	m.suppliers(t, map[string]int{"debt:ПН-1": 250})
}

func TestReceiptOffsetFollowsItsOrders(t *testing.T) {
	m := newPrepaying(t)
	first, second := m.purchase(t, "ЗС-1", 10, nil), m.purchase(t, "ЗС-2", 10, nil)
	receipt := m.arrival(t, "ПН-1", nil, m.brought(4, first))
	m.prepay(t, "РКО-1", 400, first)
	m.prepay(t, "РКО-2", 300, second)
	unsettled := map[string]int{"debt:ПН-1": 400, "advance:ЗС-1": -400, "advance:ЗС-2": -300}
	// Nothing the offset depends on has changed.
	m.edit(t, receipt, "/repost", map[string]any{"description": "комментарий"}, 200)
	m.suppliers(t, unsettled)
	// The same sum by another order is.
	m.edit(t, receipt, "/repost", map[string]any{"goods": []map[string]any{m.brought(4, second)}}, 200)
	m.suppliers(t, map[string]int{"debt:ПН-1": 100, "advance:ЗС-1": -400})
	// By hand the advance of any order of the supplier pays.
	m.edit(t, receipt, "/repost", map[string]any{"prepayment": []any{map[string]any{"supplierOrderId": first.id, "amount": "150"}}}, 200)
	require.Equal(t, "manual", receipt.out["allocationMode"])
	m.edit(t, receipt, "/repost", map[string]any{"description": "ещё один"}, 200)
	m.suppliers(t, map[string]int{"debt:ПН-1": 250, "advance:ЗС-1": -250, "advance:ЗС-2": -300})
	require.Equal(t, "prepayment", m.edit(t, receipt, "/repost", map[string]any{"prepayment": []any{map[string]any{"amount": "401"}}}, 400)["details"].(map[string]any)["field"])
}

func TestSupplierOrderWithAdvance(t *testing.T) {
	m := newPrepaying(t)
	other, org, usd := m.addCounterparty(t, "P"), m.addOrganization(t, "ORG-B"), m.addCurrency(t)
	contract := m.addContract(t, m.supplier, "supply", nil)
	order := m.purchase(t, "ЗС-1", 5, nil)
	payment := m.prepay(t, "РКО-1", 300, order)
	for field, value := range map[string]any{"supplierId": other, "organizationId": org, "contractId": contract, "currencyId": usd} {
		out := m.change(t, order, map[string]any{field: value}, 422)
		require.Equal(t, settlements.CodeOrderHasAdvance, out["code"], field)
	}
	m.change(t, order, map[string]any{"description": "тот же поставщик"}, 200)

	receipt := m.arrival(t, "ПН-1", nil, m.brought(2, order))
	out := m.refuse(t, m.ctx, http.MethodPost, payment.path+"/unpost", nil, 422, settlements.CodeOverdrawn)
	require.Contains(t, out["message"], "ЗС-1")
	require.Contains(t, objects(out), "ПН-1")
	m.unpost(t, receipt)
	m.unpost(t, payment)
	m.suppliers(t, map[string]int{})
	m.change(t, order, map[string]any{"supplierId": other}, 200)
}

func TestSupplierAdvanceLinesMatch(t *testing.T) {
	m := newPrepaying(t)
	other := m.addCounterparty(t, "P")
	foreign := m.purchase(t, "ЗС-1", 5, map[string]any{"supplierId": other})
	body := m.body("cash-payment", "supplier_payment", 100)
	body["allocation"] = []any{map[string]any{"kind": "advance", "settlementDocument": ref(settlements.SupplierOrder, foreign), "amount": "100"}}
	out := m.refuse(t, m.ctx, http.MethodPost, "/document/cash-payment", body, 422, settlements.CodeDocumentMismatch)
	require.Equal(t, "allocation[0]", out["details"].(map[string]any)["field"])

	receipt := m.documentBody(goods_receipt.Definition, "ПН-1")
	receipt["organizationId"], receipt["prepayment"] = m.organization, []any{map[string]any{"supplierOrderId": foreign.id, "amount": "10"}}
	out = m.refuse(t, m.ctx, http.MethodPost, documentPath(goods_receipt.Definition), receipt, 422, settlements.CodeDocumentMismatch)
	require.Equal(t, "prepayment[0]", out["details"].(map[string]any)["field"])

	// A payment to the supplier on the basis of the same party's own order as
	// a customer is an advance without an order.
	sold := m.customerOrder(t, "ЗК-1", 500, nil)
	m.pay(t, "cash-payment", "supplier_payment", "РКО-1", 100, map[string]any{"basis": ref(settlements.CustomerOrder, sold)}, true)
	m.suppliers(t, map[string]int{"advance:-": -100})
	m.customers(t, map[string]int{})
}

func TestSupplierPrepaymentAccess(t *testing.T) {
	m := newPrepaying(t)
	order := m.purchase(t, "ЗС-1", 5, nil)
	for role, want := range map[string]int{content.RoleCashier: 200, content.RoleStorekeeper: 403} {
		m.prepayment(t, m.roleUser(t, role), "cash-payment", order, want)
	}
	cashier := m.roleUser(t, content.RoleCashier)
	callDocument(t, m.router, cashier, http.MethodPost, order.path+"/unpost", nil, 403)
	for _, field := range []string{"supplier_id", "contract_id", "status", "goods.amount", "goods.price"} {
		m.prepayment(t, m.hiding(cashier, "supplier_order", field), "cash-payment", order, 403)
	}
	m.prepayment(t, m.hiding(cashier, "supplier_settlements", "amount"), "cash-payment", order, 403)
	m.prepayment(t, m.hiding(cashier, "supplier_orders", "quantity"), "cash-payment", order, 403)

	m.prepay(t, "РКО-1", 500, order)
	receipt := m.arrival(t, "ПН-1", map[string]any{"allocationMode": "auto"}, m.brought(5, order))
	movements := receipt.path + "/movements"
	reader := m.roleUser(t, content.RoleCashier)
	require.Contains(t, raw(t, m, reader, movements), order.id.String())
	hidden := m.hiding(reader, "goods_receipt", "prepayment.supplier_order_id", "goods.supplier_order_id")
	require.NotContains(t, raw(t, m, hidden, movements), order.id.String())
}

// Two receipts spend one advance, then a receipt meets the unposting of the
// payment it relies on: one of each pair succeeds.
func TestSupplierAdvanceRace(t *testing.T) {
	m := newPrepaying(t)
	locked := posting.NewLockingEngine(postgres.NewDocLocker())
	m.movements = installTradePosting(t, m.ctx, m.reg, locked)
	m.engine = locked
	m.router = m.settlementRouter(t)
	race := func(paths ...string) int {
		results := make([]*httptest.ResponseRecorder, len(paths))
		start := make(chan struct{})
		var group sync.WaitGroup
		for i, path := range paths {
			group.Go(func() {
				payload, _ := json.Marshal(nil)
				request := httptest.NewRequestWithContext(m.ctx, http.MethodPost, path, bytes.NewReader(payload))
				request.Header.Set("Content-Type", "application/json")
				results[i] = httptest.NewRecorder()
				<-start
				m.router.ServeHTTP(results[i], request)
			})
		}
		close(start)
		group.Wait()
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
		number := func(name string) string { return name + "/" + strconv.Itoa(i) }
		order := m.purchase(t, number("ЗС"), 6, nil)
		payment := m.prepay(t, number("РКО"), 300, order)
		spend := func(name string) *doc {
			return m.invoice(t, goods_receipt.Definition, number(name), 0, map[string]any{"goods": []map[string]any{m.brought(3, order)}}, false)
		}
		a, b := spend("А"), spend("Б")
		require.Equal(t, 1, race(a.path+"/post", b.path+"/post"))
		for _, d := range []*doc{a, b} {
			if m.read(t, d); d.out["posted"] == true {
				m.unpost(t, d)
			}
		}
		require.Equal(t, 1, race(a.path+"/post", payment.path+"/unpost"))
	}
	m.positions(t, "supplier")
}
