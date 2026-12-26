//go:build integration

package content_test

import (
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// doc is a document saved over HTTP: what was sent and what came back.
type doc struct {
	path, number string
	id           id.ID
	body, out    map[string]any
}

func (d *doc) line(part string, i int) map[string]any {
	return d.out[part].([]any)[i].(map[string]any)
}

func (m *moneyFixture) create(t *testing.T, path, number string, body map[string]any, post bool) *doc {
	t.Helper()
	body["number"], body["postImmediately"] = number, post
	out := m.call(t, http.MethodPost, path, body, 201)
	require.Equal(t, post, out["posted"])
	delete(body, "postImmediately")
	d := &doc{path: path + "/" + out["id"].(string), number: number, id: id.MustParse(out["id"].(string)), body: body}
	m.read(t, d)
	return d
}

func (m *moneyFixture) read(t *testing.T, d *doc) {
	t.Helper()
	d.out = m.call(t, http.MethodGet, d.path, nil, 200)
	d.body["version"] = d.out["version"]
}

// edit saves the document as its form does: with everything it was read with.
func (m *moneyFixture) edit(t *testing.T, d *doc, suffix string, changes map[string]any, status int) map[string]any {
	t.Helper()
	m.read(t, d)
	body := maps.Clone(d.body)
	for _, key := range []string{"dueDate", "allocationMode", "basis"} {
		if value, ok := d.out[key]; ok {
			body[key] = value
		}
	}
	for _, part := range []string{"allocation", "prepayment"} {
		if _, ok := d.out[part]; ok {
			body[part] = sentLines(d.out, part)
		}
	}
	maps.Copy(body, changes)
	out := m.call(t, http.MethodPut, d.path+suffix, body, status)
	if status == 200 {
		d.body = body
		m.read(t, d)
	}
	return out
}

func sentLines(out map[string]any, part string) []map[string]any {
	lines := []map[string]any{}
	stored, _ := out[part].([]any)
	for _, raw := range stored {
		line := raw.(map[string]any)
		sent := map[string]any{"lineId": line["lineId"], "amount": line["amount"]}
		for _, key := range []string{"kind", "settlementDocument", "customerOrderId", "supplierOrderId"} {
			if value, ok := line[key]; ok {
				sent[key] = value
			}
		}
		lines = append(lines, sent)
	}
	return lines
}

func ref(name string, d *doc) map[string]any { return map[string]any{"refType": name, "refId": d.id} }

func oneLine(m *moneyFixture, amount int) []map[string]any {
	return []map[string]any{{"itemId": m.oil, "quantity": 1, "price": strconv.Itoa(amount), "amount": strconv.Itoa(amount)}}
}

func (m *moneyFixture) invoice(t *testing.T, def entity.Definition, number string, amount int, changes map[string]any, post bool) *doc {
	t.Helper()
	body := m.documentBody(def, number)
	body["organizationId"], body["goods"] = m.organization, oneLine(m, amount)
	maps.Copy(body, changes)
	return m.create(t, documentPath(def), number, body, post)
}

func (m *moneyFixture) sale(t *testing.T, number string, amount int, changes map[string]any) *doc {
	t.Helper()
	return m.invoice(t, goods_issue.Definition, number, amount, changes, true)
}

func (m *moneyFixture) pay(t *testing.T, kind, op, number string, amount int, changes map[string]any, post bool) *doc {
	t.Helper()
	body := m.body(kind, op, amount)
	maps.Copy(body, changes)
	return m.create(t, "/document/"+kind, number, body, post)
}

func (m *moneyFixture) customerOrder(t *testing.T, number string, amount int, changes map[string]any) *doc {
	t.Helper()
	body := m.documentBody(customer_order.Definition, number)
	body["organizationId"], body["stateId"], body["goods"] = m.organization, order_state.Working, oneLine(m, amount)
	maps.Copy(body, changes)
	return m.create(t, documentPath(customer_order.Definition), number, body, true)
}

// positions are the balances of a side by kind and document number, "-"
// being none. None may have the wrong sign, and they add up to what the
// movements are worth.
func (m *moneyFixture) positions(t *testing.T, side string) map[string]int {
	t.Helper()
	table := "reg_" + side + "_settlements_"
	rows, err := m.db.Pool.Query(m.ctx, `
		SELECT b.kind || ':' || COALESCE(i.number, r.number, o.number, s.number, '-'), b.amount FROM `+table+`balances b
		LEFT JOIN doc_goods_issues i ON i.id = b.settlement_document_id AND b.settlement_document_type = 'GoodsIssue'
		LEFT JOIN doc_goods_receipts r ON r.id = b.settlement_document_id AND b.settlement_document_type = 'GoodsReceipt'
		LEFT JOIN doc_customer_orders o ON o.id = b.settlement_document_id AND b.settlement_document_type = 'CustomerOrder'
		LEFT JOIN doc_supplier_orders s ON s.id = b.settlement_document_id AND b.settlement_document_type = 'SupplierOrder'`)
	require.NoError(t, err)
	defer rows.Close()
	got, sum := map[string]int{}, 0
	for rows.Next() {
		var key string
		var amount int
		require.NoError(t, rows.Scan(&key, &amount))
		require.NotZero(t, amount, "a settled position leaves the balances")
		require.Equal(t, key[:4] == "debt", amount > 0, "%s has the wrong sign: %d", key, amount)
		got[key] += amount
		sum += amount
	}
	require.NoError(t, rows.Err())
	var moved int
	require.NoError(t, m.db.Pool.QueryRow(m.ctx, `SELECT COALESCE(sum(CASE record_type WHEN 'receipt' THEN amount ELSE -amount END), 0) FROM `+table+`movements`).Scan(&moved))
	require.Equal(t, moved, sum)
	return got
}

// customers and suppliers check all positions of the side.
func (m *moneyFixture) customers(t *testing.T, want map[string]int) {
	t.Helper()
	require.Equal(t, want, m.positions(t, "customer"))
}

func (m *moneyFixture) suppliers(t *testing.T, want map[string]int) {
	t.Helper()
	require.Equal(t, want, m.positions(t, "supplier"))
}

func (m *moneyFixture) timezone(t *testing.T, zone string) {
	t.Helper()
	m.exec(t, `UPDATE sys_settings SET general = jsonb_build_object('timezone', $1::text)`, zone)
}

func TestPaymentSettlesInvoice(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	issue := m.sale(t, "РН-1", 1000, nil)
	m.customers(t, map[string]int{"debt:РН-1": 1000})
	receipt := m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 400, map[string]any{"basis": ref(settlements.GoodsIssue, issue)}, true)
	require.Equal(t, "auto", receipt.out["allocationMode"])
	require.Equal(t, "debt", receipt.line("allocation", 0)["kind"])
	require.Equal(t, issue.id.String(), receipt.line("allocation", 0)["settlementDocument"].(map[string]any)["refId"])
	m.customers(t, map[string]int{"debt:РН-1": 600})
	m.pay(t, "bank-receipt", "customer_payment", "ПС-1", 700, nil, true)
	m.customers(t, map[string]int{"advance:-": -100})

	m.invoice(t, goods_receipt.Definition, "ПН-1", 500, nil, true)
	m.suppliers(t, map[string]int{"debt:ПН-1": 500})
	m.pay(t, "cash-payment", "supplier_payment", "РКО-1", 300, nil, true)
	m.suppliers(t, map[string]int{"debt:ПН-1": 200})
	m.pay(t, "bank-payment", "supplier_payment", "СС-1", 700, nil, true)
	m.suppliers(t, map[string]int{"advance:-": -500})
	next := m.invoice(t, goods_receipt.Definition, "ПН-2", 800, nil, true)
	require.EqualValues(t, "500", next.line("prepayment", 0)["amount"])
	m.suppliers(t, map[string]int{"debt:ПН-2": 300})
}

func TestAllocationOrder(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	contract := m.addContract(t, m.supplier, "sale", nil)
	own := func(date, due string) map[string]any {
		return map[string]any{"date": date, "dueDate": due, "contractId": contract}
	}
	m.sale(t, "РН-поздний срок", 100, own("2026-11-20T10:00:00Z", "2026-11-30"))
	m.sale(t, "РН-2", 100, own("2026-11-21T10:00:00Z", "2026-11-23"))
	m.sale(t, "РН-1", 100, own("2026-11-21T10:00:00Z", "2026-11-23"))
	m.sale(t, "РН-раньше", 100, own("2026-11-20T10:00:00Z", "2026-11-23"))
	m.sale(t, "РН-будущая", 100, own("2026-11-26T10:00:00Z", "2026-11-26"))
	m.sale(t, "РН-без договора", 100, map[string]any{"date": "2026-11-20T10:00:00Z"})
	m.postMoney(t, "cash-receipt", "other", 1000)
	m.pay(t, "cash-payment", "customer_refund", "РКО-1", 50, map[string]any{"contractId": contract}, true)
	want := map[string]int{
		"debt:РН-поздний срок": 100, "debt:РН-2": 100, "debt:РН-1": 100, "debt:РН-раньше": 100, "debt:РН-будущая": 100, "debt:РН-без договора": 100, "debt:-": 50,
	}
	m.customers(t, want)
	for i, settled := range []struct {
		key    string
		amount int
	}{{"debt:-", 50}, {"debt:РН-раньше", 100}, {"debt:РН-1", 100}, {"debt:РН-2", 100}, {"debt:РН-поздний срок", 100}} {
		m.pay(t, "cash-receipt", "customer_payment", fmt.Sprintf("ПКО-%d", i), settled.amount, map[string]any{"contractId": contract}, true)
		delete(want, settled.key)
		m.customers(t, want)
	}
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-лишнее", 70, map[string]any{"contractId": contract}, true)
	want["advance:-"] = -70
	m.customers(t, want)
}

func TestDueDate(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	m.timezone(t, "Europe/Moscow")
	fortnight, month := m.addContract(t, m.supplier, "sale", nil), m.addContract(t, m.supplier, "sale", nil)
	m.exec(t, "UPDATE cat_contracts SET payment_term_days = 14 WHERE id = $1", fortnight)
	m.exec(t, "UPDATE cat_contracts SET payment_term_days = 30 WHERE id = $1", month)
	due := func(d *doc, want string) {
		t.Helper()
		require.Equal(t, want, d.out["dueDate"])
	}
	draft := func(number string, changes map[string]any) *doc {
		t.Helper()
		return m.invoice(t, goods_issue.Definition, number, 100, changes, false)
	}
	due(draft("РН-0", nil), "2026-11-25")
	issue := draft("РН-1", map[string]any{"contractId": fortnight})
	due(issue, "2026-12-09")
	m.edit(t, issue, "", map[string]any{"description": "без изменений срока"}, 200)
	due(issue, "2026-12-09")
	m.edit(t, issue, "", map[string]any{"contractId": month}, 200)
	due(issue, "2026-12-25")
	m.edit(t, issue, "", map[string]any{"dueDate": "2026-12-01"}, 200)
	due(issue, "2026-12-01")
	m.edit(t, issue, "", map[string]any{"contractId": fortnight}, 200)
	due(issue, "2026-12-01")
	m.edit(t, issue, "", map[string]any{"dueDate": nil}, 200)
	due(issue, "2026-12-09")
	require.Equal(t, "dueDate", m.edit(t, issue, "", map[string]any{"dueDate": "2026-11-24"}, 400)["details"].(map[string]any)["field"])
	// 23:30 UTC is already the next day, and month, in Moscow.
	due(draft("РН-2", map[string]any{"date": "2026-11-30T23:30:00Z"}), "2026-12-01")
	due(m.invoice(t, goods_receipt.Definition, "ПН-1", 100, map[string]any{"date": "2026-11-30T23:30:00Z"}, false), "2026-12-01")
}

func TestOrderPrepayment(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	order := m.customerOrder(t, "ЗК-1", 200, map[string]any{"goods": []map[string]any{{"itemId": m.oil, "quantity": 20, "price": "100", "amount": "2000"}}})
	other := m.customerOrder(t, "ЗК-2", 500, nil)
	ship := func(number string, quantity int) *doc {
		t.Helper()
		return m.sale(t, number, 0, map[string]any{"customerOrderId": order.id, "goods": []map[string]any{
			{"itemId": m.oil, "quantity": quantity, "price": "100", "amount": strconv.Itoa(quantity * 100)},
		}})
	}
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 1000, map[string]any{"basis": ref(settlements.CustomerOrder, order)}, true)
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-2", 500, map[string]any{"basis": ref(settlements.CustomerOrder, other)}, true)
	m.customers(t, map[string]int{"advance:ЗК-1": -1000, "advance:ЗК-2": -500})
	issue := ship("РН-1", 6)
	require.EqualValues(t, "600", issue.line("prepayment", 0)["amount"])
	m.customers(t, map[string]int{"advance:ЗК-1": -400, "advance:ЗК-2": -500})
	ship("РН-2", 7)
	m.customers(t, map[string]int{"debt:РН-2": 300, "advance:ЗК-2": -500})
	// Another order's advance waits for its own goods.
	m.sale(t, "РН-3", 50, nil)
	m.customers(t, map[string]int{"debt:РН-2": 300, "debt:РН-3": 50, "advance:ЗК-2": -500})
	// Once the order is closed, its advance is free.
	m.edit(t, other, "/repost", map[string]any{"stateId": order_state.Rejected}, 200)
	m.sale(t, "РН-4", 80, nil)
	m.customers(t, map[string]int{"debt:РН-2": 300, "debt:РН-3": 50, "advance:ЗК-2": -420})
}

func TestManualMode(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	m.pay(t, "cash-receipt", "customer_payment", "ПКО-0", 300, nil, true)
	manual := map[string]any{"allocationMode": "manual"}
	m.sale(t, "РН-1", 100, manual)
	m.customers(t, map[string]int{"debt:РН-1": 100, "advance:-": -300})
	draft := m.invoice(t, goods_issue.Definition, "РН-2", 200, nil, false)
	require.Len(t, draft.out["prepayment"], 1)
	m.edit(t, draft, "/repost", map[string]any{"allocationMode": "manual", "prepayment": []any{}}, 200)
	require.Empty(t, draft.out["prepayment"])
	m.customers(t, map[string]int{"debt:РН-1": 100, "debt:РН-2": 200, "advance:-": -300})
	// Editing the lines is what turns the mode.
	m.edit(t, draft, "/repost", map[string]any{"allocationMode": "auto", "prepayment": []any{map[string]any{"amount": "50"}}}, 200)
	require.Equal(t, "manual", draft.out["allocationMode"])
	m.customers(t, map[string]int{"debt:РН-1": 100, "debt:РН-2": 150, "advance:-": -250})
	require.Equal(t, "prepayment", m.edit(t, draft, "/repost", map[string]any{"prepayment": []any{map[string]any{"amount": "201"}}}, 400)["details"].(map[string]any)["field"])
	// Back to automatic, it is settled as if it were new.
	m.edit(t, draft, "/repost", map[string]any{"allocationMode": "auto"}, 200)
	m.customers(t, map[string]int{"debt:РН-1": 100, "advance:-": -100})

	payment := m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 60, nil, true)
	m.edit(t, payment, "/repost", map[string]any{"allocation": []any{map[string]any{"kind": "advance", "amount": "60"}}}, 200)
	require.Equal(t, "manual", payment.out["allocationMode"])
	m.customers(t, map[string]int{"debt:РН-1": 100, "advance:-": -160})
	require.Equal(t, "allocation", m.edit(t, payment, "/repost", map[string]any{"amount": "70"}, 400)["details"].(map[string]any)["field"])
	m.edit(t, payment, "/repost", map[string]any{"operation": "other", "counterpartyId": nil}, 200)
	require.Empty(t, payment.out["allocation"])
	m.customers(t, map[string]int{"debt:РН-1": 100, "advance:-": -100})
}

func TestRepostKeepsAllocation(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	issue := m.sale(t, "РН-1", 1000, nil)
	payment := m.pay(t, "cash-receipt", "customer_payment", "ПКО-1", 1100, nil, true)
	settled := map[string]int{"advance:-": -100}
	m.customers(t, settled)
	m.edit(t, issue, "/repost", map[string]any{"description": "комментарий"}, 200)
	m.edit(t, payment, "/repost", map[string]any{"description": "комментарий"}, 200)
	m.customers(t, settled)
	require.Empty(t, issue.out["prepayment"])
	m.edit(t, issue, "/repost", map[string]any{"goods": oneLine(m, 1050)}, 200)
	require.EqualValues(t, "50", issue.line("prepayment", 0)["amount"])
	m.customers(t, map[string]int{"advance:-": -50})
	m.edit(t, issue, "/repost", map[string]any{"goods": oneLine(m, 1000)}, 200)
	require.Empty(t, issue.out["prepayment"])
	m.edit(t, payment, "/repost", map[string]any{"amount": "1000"}, 200)
	require.Len(t, payment.out["allocation"], 1)
	require.Equal(t, issue.id.String(), payment.line("allocation", 0)["settlementDocument"].(map[string]any)["refId"])
	m.customers(t, map[string]int{})
}

func TestRefunds(t *testing.T) {
	m := newMoney(t)
	m.postMoney(t, "cash-receipt", "other", 5000)
	for _, side := range []struct {
		name                 string
		in, inOp, out, outOp string
		check                func(*testing.T, map[string]int)
	}{
		{"customers", "cash-receipt", "customer_payment", "cash-payment", "customer_refund", m.customers},
		{"suppliers", "cash-payment", "supplier_payment", "cash-receipt", "supplier_refund", m.suppliers},
	} {
		t.Run(side.name, func(t *testing.T) {
			m.pay(t, side.in, side.inOp, side.name+"-1", 300, nil, true)
			side.check(t, map[string]int{"advance:-": -300})
			m.pay(t, side.out, side.outOp, side.name+"-2", 500, nil, true)
			side.check(t, map[string]int{"debt:-": 200})
			m.pay(t, side.in, side.inOp, side.name+"-3", 250, nil, true)
			side.check(t, map[string]int{"advance:-": -50})
		})
	}
}
