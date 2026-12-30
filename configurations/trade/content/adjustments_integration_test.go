//go:build integration

package content_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// adjusted is a shop whose invoices are returned and corrected over HTTP.
type adjusted struct {
	*binFixture
	customer id.ID
}

func newAdjusted(t *testing.T) *adjusted {
	t.Helper()
	f := &adjusted{binFixture: newBins(t), customer: id.New()}
	f.exec(t, `UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, f.currency)
	f.exec(t, `INSERT INTO cat_counterparties (id, code, name) VALUES ($1, 'CUS-1', 'СТО «Колесо»')`, f.customer)
	return f
}

type entry struct {
	def entity.Definition
	id  string
}

func (d entry) path() string { return documentPath(d.def) + "/" + d.id }

// invoice posts an invoice of the day with the lines and other fields.
func (f *adjusted) invoice(t *testing.T, def entity.Definition, at time.Time, more map[string]any, lines ...binLine) entry {
	t.Helper()
	body := f.body(def, lines...)
	body["date"], body["postImmediately"] = at.Format(time.RFC3339), true
	if def.Key == goods_issue.Definition.Key {
		body["customerId"] = f.customer
	}
	for key, value := range more {
		body[key] = value
	}
	return entry{def, f.call(t, http.MethodPost, documentPath(def), body, 201)["id"].(string)}
}

func (f *adjusted) adjustmentBody(def entity.Definition, at time.Time, source entry, lines ...binLine) map[string]any {
	field := "goodsIssueId"
	if source.def.Key == goods_receipt.Definition.Key {
		field = "goodsReceiptId"
	}
	return map[string]any{"date": at.Format(time.RFC3339), "number": id.Compact(id.New())[16:], field: source.id, "goods": lines, "postImmediately": true}
}

func (f *adjusted) adjust(t *testing.T, def entity.Definition, at time.Time, source entry, lines ...binLine) (entry, map[string]any) {
	t.Helper()
	out := f.call(t, http.MethodPost, documentPath(def), f.adjustmentBody(def, at, source, lines...), 201)
	d := entry{def, out["id"].(string)}
	return d, f.call(t, http.MethodGet, d.path(), nil, 200)
}

func (f *adjusted) refusedAdjustment(t *testing.T, code string, def entity.Definition, at time.Time, source entry, lines ...binLine) map[string]any {
	t.Helper()
	out := f.call(t, http.MethodPost, documentPath(def), f.adjustmentBody(def, at, source, lines...), 422)
	require.Equal(t, code, out["code"], out)
	return out
}

func (f *adjusted) close(t *testing.T, at time.Time) entry {
	t.Helper()
	out := f.call(t, http.MethodPost, documentPath(month_closing.Definition), map[string]any{
		"date": at.Format(time.RFC3339), "number": id.Compact(id.New())[16:], "organizationId": f.organization, "postImmediately": true,
	}, 201)
	return entry{month_closing.Definition, out["id"].(string)}
}

func (f *adjusted) repost(t *testing.T, d entry) {
	t.Helper()
	f.call(t, http.MethodPost, d.path()+"/post", nil, 200)
}

func (f *adjusted) sum(t *testing.T, sql string, args ...any) int64 {
	t.Helper()
	var sum int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT COALESCE(SUM("+sql, args...).Scan(&sum), sql)
	return sum
}

// writable is a document or a draft as a form sends it back.
func writable(document map[string]any) map[string]any {
	drop := []string{"id", "posted", "postedVersion", "deletionMark"}
	maps.DeleteFunc(document, func(key string, value any) bool {
		display, ok := value.(map[string]any)
		return slices.Contains(drop, key) || ok && display["name"] != nil && display["id"] != nil && display["type"] == nil
	})
	if goods, ok := document["goods"].([]any); ok {
		for _, line := range goods {
			writable(line.(map[string]any))
		}
	}
	return document
}

func money(t *testing.T, row map[string]any, field string) int64 {
	t.Helper()
	value, ok := row[field].(string)
	require.True(t, ok, "%s: %v", field, row[field])
	n, err := strconv.ParseInt(value, 10, 64)
	require.NoError(t, err)
	return n
}

func firstLine(out map[string]any) map[string]any {
	return out["goods"].([]any)[0].(map[string]any)
}

func (f *adjusted) customerDebt(t *testing.T) types.MinorUnits {
	t.Helper()
	return f.buyerDebt(t, accumulation.Filter{"counterparty_id": f.customer})
}

// inventory is the cost of the item's stock at a warehouse.
func (f *adjusted) inventory(t *testing.T, warehouse, item id.ID) [2]int64 {
	t.Helper()
	return [2]int64{
		f.sum(t, `quantity),0)::bigint FROM reg_inventory_cost_balances WHERE warehouse_id = $1 AND item_id = $2`, warehouse, item) / types.QuantityScale,
		f.sum(t, `amount),0)::bigint FROM reg_inventory_cost_balances WHERE warehouse_id = $1 AND item_id = $2`, warehouse, item),
	}
}

func (f *adjusted) salesCost(t *testing.T, month time.Month) int64 {
	t.Helper()
	return f.sum(t, `cost),0)::bigint FROM reg_sales_movements WHERE date_trunc('month', period AT TIME ZONE 'UTC') = $1`, time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC))
}

func (f *adjusted) operationCost(t *testing.T, kind string) int64 {
	t.Helper()
	return f.sum(t, `cost),0)::bigint FROM reg_stock_operations_movements WHERE kind = $1`, kind)
}

func priced(f *adjusted, quantity int, price string, more ...any) binLine {
	return f.line(quantity, append([]any{"price", price}, more...)...)
}

// Whatever parts an invoice is returned in, the parts add up to it to the
// kopeck, the tax is the invoice's one, and nothing more comes back.
func TestCustomerReturnsAddUpToTheInvoice(t *testing.T) {
	f := newAdjusted(t)
	f.invoice(t, goods_receipt.Definition, day(10, 1), nil, priced(f, 10, "10000"))
	issue := f.invoice(t, goods_issue.Definition, day(10, 5), map[string]any{"vatMode": "included"}, priced(f, 3, "3333", "vatRateId", vat_rate.Standard))
	invoiced := firstLine(f.call(t, http.MethodGet, issue.path(), nil, 200))
	require.EqualValues(t, 9999, f.customerDebt(t))
	// The item's rate is another one now: the return keeps the invoice's.
	f.exec(t, `UPDATE cat_items SET vat_rate_id = NULL WHERE id = $1`, f.oil)

	var tax, total int64
	var last map[string]any
	var first entry
	for i := range 3 {
		def := sales_return.Definition
		var d entry
		d, last = f.adjust(t, def, day(10, 6+i), issue, f.line(1))
		if i == 0 {
			first = d
		}
		tax += money(t, firstLine(last), "vatAmount")
		total += money(t, last, "totalAmount")
		require.Equal(t, vat_rate.Standard.String(), firstLine(last)["vatRateId"])
		require.Zero(t, money(t, last, "refundAmount"))
	}
	require.Equal(t, money(t, invoiced, "vatAmount"), tax)
	require.EqualValues(t, 9999, total)
	require.Zero(t, f.customerDebt(t))
	require.Equal(t, pieces(10), f.stock(t, f.oil))
	require.Zero(t, f.sum(t, `revenue + vat_amount),0)::bigint FROM reg_sales_movements`))

	out := f.refusedAdjustment(t, adjustments.CodeExceeded, sales_return.Definition, day(10, 12), issue, f.line(1))
	require.Contains(t, out["message"], "ничего не осталось из 3")
	raw := out["message"].(string)
	require.Contains(t, raw, "Ранее оформлены: ")
	require.Len(t, out["details"].(map[string]any)["objects"], 3, "links to the earlier returns: %v", out)

	// The invoice stays as the returns found it, until they are taken back.
	refusal := f.call(t, http.MethodPost, issue.path()+"/unpost", nil, 422)
	require.Equal(t, adjustments.CodeInvoiceAdjusted, refusal["code"])
	stored := f.call(t, http.MethodGet, issue.path(), nil, 200)
	line := priced(f, 3, "3333", "vatRateId", vat_rate.Standard, "lineId", firstLine(stored)["lineId"])
	edited := f.body(goods_issue.Definition, line)
	for _, key := range []string{"number", "date", "customerId", "vatMode", "version", "organizationId"} {
		edited[key] = stored[key]
	}
	edited["description"] = "Комментарий менять можно"
	edited["version"] = f.call(t, http.MethodPut, issue.path()+"/repost", edited, 200)["version"]
	line["quantity"], line["amount"] = 5, "16665"
	require.Equal(t, adjustments.CodeInvoiceAdjusted, f.call(t, http.MethodPut, issue.path()+"/repost", edited, 422)["code"])

	f.call(t, http.MethodPost, first.path()+"/unpost", nil, 200)
	require.EqualValues(t, 3333, f.customerDebt(t))
	f.repost(t, first)
	require.Zero(t, f.customerDebt(t))
	f.call(t, http.MethodPost, first.path()+"/deletion-mark", map[string]any{"marked": true}, 200)
	require.EqualValues(t, 3333, f.customerDebt(t), "a marked return gives nothing back")
}

// What was paid already becomes an advance to pay back, and the payment entered
// on the basis of the return pays exactly it, once.
func TestReturnOfAPaidInvoiceIsRefunded(t *testing.T) {
	f := newAdjusted(t)
	desk := id.New()
	f.exec(t, `INSERT INTO cat_cash_desks (id, code, name, owner_id, currency_id) VALUES ($1, 'KD-1', 'Касса', $2, $3)`, desk, f.organization, f.currency)
	f.invoice(t, goods_receipt.Definition, day(10, 1), nil, priced(f, 10, "10000"))
	issue := f.invoice(t, goods_issue.Definition, day(10, 5), nil, priced(f, 4, "10000"))
	payment := writable(f.call(t, http.MethodGet, documentPath(cash_receipt.Definition)+"/based-on/goods_issue/"+issue.id, nil, 200))
	payment["cashDeskId"], payment["amount"], payment["postImmediately"], payment["number"] = desk, "30000", true, "ПКО-1"
	delete(payment, "version")
	payment["date"] = day(10, 6).Format(time.RFC3339)
	f.call(t, http.MethodPost, documentPath(cash_receipt.Definition), payment, 201)
	require.EqualValues(t, 10000, f.customerDebt(t))

	back, out := f.adjust(t, sales_return.Definition, day(10, 7), issue, f.line(3))
	require.EqualValues(t, 10000, money(t, out, "debtAmount"))
	require.EqualValues(t, 20000, money(t, out, "refundAmount"))
	require.EqualValues(t, -20000, f.customerDebt(t))

	basis := documentPath(cash_payment.Definition) + "/based-on/sales_return/" + back.id
	refund := writable(f.call(t, http.MethodGet, basis, nil, 200))
	require.EqualValues(t, 20000, money(t, refund, "amount"))
	refund["cashDeskId"], refund["postImmediately"], refund["number"] = desk, true, "РКО-1"
	delete(refund, "version")
	refund["date"] = day(10, 8).Format(time.RFC3339)
	f.call(t, http.MethodPost, documentPath(cash_payment.Definition), refund, 201)
	require.Zero(t, f.customerDebt(t))
	require.Contains(t, f.call(t, http.MethodGet, basis, nil, 400)["message"], "нечего возвращать")
}

// A correction restates price, quantity and tax of what the returns left, also
// of services, and the documents after it wait for it.
func TestSalesCorrection(t *testing.T) {
	f := newAdjusted(t)
	service := id.New()
	f.exec(t, `INSERT INTO cat_items (id, code, name, kind, unit) VALUES ($1, 'IT-9', 'Доставка', 'service', 'шт.')`, service)
	f.invoice(t, goods_receipt.Definition, day(10, 1), nil, priced(f, 10, "10000"))
	issue := f.invoice(t, goods_issue.Definition, day(10, 5), nil, priced(f, 5, "20000"), binLine{"itemId": service, "quantity": 1, "price": "5000"})
	require.EqualValues(t, 105000, f.customerDebt(t))
	early, _ := f.adjust(t, sales_return.Definition, day(10, 6), issue, f.line(1))

	draft := f.call(t, http.MethodGet, documentPath(sales_correction.Definition)+"/based-on/goods_issue/"+issue.id, nil, 200)
	require.Len(t, draft["goods"], 2)
	require.EqualValues(t, 4, draft["goods"].([]any)[0].(map[string]any)["quantity"], "what the return left")

	// Four at 200 become three at 180; the delivery is cancelled.
	correction, out := f.adjust(t, sales_correction.Definition, day(10, 10), issue,
		f.line(3, "price", "18000"), binLine{"itemId": service, "quantity": 0, "price": "5000"})
	require.EqualValues(t, 54000-85000, money(t, out, "totalAmount"))
	require.EqualValues(t, 54000, f.customerDebt(t))
	require.Equal(t, pieces(7), f.stock(t, f.oil))
	require.EqualValues(t, 54000, f.sum(t, `revenue),0)::bigint FROM reg_sales_movements`))

	require.Equal(t, adjustments.CodeOutOfOrder, f.call(t, http.MethodPost, early.path()+"/unpost", nil, 422)["code"])
	f.refusedAdjustment(t, adjustments.CodeOutOfOrder, sales_return.Definition, day(10, 8), issue, f.line(1))
	f.refusedAdjustment(t, adjustments.CodeExceeded, sales_correction.Definition, day(10, 12), issue, f.line(4, "price", "18000"))

	// A later return is at the corrected price.
	_, later := f.adjust(t, sales_return.Definition, day(10, 11), issue, f.line(1))
	require.EqualValues(t, 18000, money(t, later, "totalAmount"))
	require.Equal(t, adjustments.CodeOutOfOrder, f.call(t, http.MethodPost, correction.path()+"/unpost", nil, 422)["code"])

	// A higher price adds to the debt of the invoice.
	_, dearer := f.adjust(t, sales_correction.Definition, day(10, 13), issue, f.line(2, "price", "19000"))
	require.EqualValues(t, 2000, money(t, dearer, "totalAmount"))
	require.EqualValues(t, 38000, f.customerDebt(t))

	f.refusedAdjustment(t, adjustments.CodeSourceUnfit, sales_return.Definition, day(10, 14), f.draft(t), f.line(1))
}

func (f *adjusted) draft(t *testing.T) entry {
	t.Helper()
	body := f.body(goods_issue.Definition, priced(f, 1, "100"))
	return entry{goods_issue.Definition, f.call(t, http.MethodPost, documentPath(goods_issue.Definition), body, 201)["id"].(string)}
}

// The supplier gets back only free goods that are there, at the receipt's price
// and tax; what is reserved for a customer stays.
func TestSupplierReturn(t *testing.T) {
	f := newAdjusted(t)
	receipt := f.invoice(t, goods_receipt.Definition, day(10, 1), map[string]any{"vatMode": "on_top", "inputVat": "deduct"}, priced(f, 10, "10000", "vatRateId", vat_rate.Standard))
	require.EqualValues(t, 122000, f.supplierDebt(t, accumulation.Filter{"counterparty_id": f.supplier}))
	order := f.body(customer_order.Definition, f.line(4, "price", "20000", "reserve", 4))
	order["date"], order["postImmediately"] = day(10, 2).Format(time.RFC3339), true
	order["stateId"] = order_state.Working
	f.call(t, http.MethodPost, documentPath(customer_order.Definition), order, 201)

	out := f.refusedAdjustment(t, accumulation.CodeInsufficientBalance, purchase_return.Definition, day(10, 5), receipt, f.line(7))
	require.Contains(t, out["message"], "не хватает 1")
	_, back := f.adjust(t, purchase_return.Definition, day(10, 5), receipt, f.line(6))
	require.EqualValues(t, 73200, money(t, back, "totalAmount"))
	require.EqualValues(t, 48800, f.supplierDebt(t, accumulation.Filter{"counterparty_id": f.supplier}))
	require.EqualValues(t, 40000, f.sum(t, `amount),0)::bigint FROM reg_purchases_movements`))
	require.EqualValues(t, 8800, f.sum(t, `vat_amount),0)::bigint FROM reg_purchases_movements`))

	_, corrected := f.adjust(t, purchase_correction.Definition, day(10, 6), receipt, f.line(4, "price", "9000"))
	require.EqualValues(t, -4880, money(t, corrected, "totalAmount"))
	require.EqualValues(t, 36000, f.sum(t, `amount),0)::bigint FROM reg_purchases_movements`))
}

// Two returns of the same goods at once: the second waits for the first and is
// refused.
func TestConcurrentReturnsOfOneInvoice(t *testing.T) {
	f := newAdjusted(t)
	f.invoice(t, goods_receipt.Definition, day(10, 1), nil, priced(f, 10, "10000"))
	issue := f.invoice(t, goods_issue.Definition, day(10, 5), nil, priced(f, 3, "20000"))
	first := f.start(t, http.MethodPost, documentPath(sales_return.Definition), f.adjustmentBody(sales_return.Definition, day(10, 6), issue, f.line(2)))
	second := f.start(t, http.MethodPost, documentPath(sales_return.Definition), f.adjustmentBody(sales_return.Definition, day(10, 6), issue, f.line(2)))
	a, b := <-first, <-second
	require.ElementsMatch(t, []int{201, 422}, []int{a.status, b.status}, "%v %v", a.body, b.body)
	require.Contains(t, []any{a.body["code"], b.body["code"]}, adjustments.CodeExceeded)
	require.Equal(t, pieces(9), f.stock(t, f.oil))
}

// Returned to the other warehouse and into a bin; the reports and the printed
// forms show it.
func TestReturnsInBinsReportsAndPrint(t *testing.T) {
	f := newAdjusted(t)
	f.enable(t)
	receipt := f.invoice(t, goods_receipt.Definition, day(10, 1), nil, priced(f, 10, "10000", "binId", f.a))
	issue := f.invoice(t, goods_issue.Definition, day(10, 5), nil, priced(f, 3, "20000", "binId", f.a))
	draft := f.call(t, http.MethodGet, documentPath(sales_return.Definition)+"/based-on/goods_issue/"+issue.id, nil, 200)
	require.Equal(t, f.a.String(), firstLine(draft)["binId"])
	back, _ := f.adjust(t, sales_return.Definition, day(10, 6), issue, f.line(1, "binId", f.b))
	f.lies(t, f.b, 1)
	other := f.adjustmentBody(sales_return.Definition, day(10, 7), issue, f.line(1, "binId", f.foreign))
	other["warehouseId"] = f.other
	f.call(t, http.MethodPost, documentPath(sales_return.Definition), other, 201)
	supplier, _ := f.adjust(t, purchase_return.Definition, day(10, 7), receipt, f.line(2, "binId", f.a))
	correction, _ := f.adjust(t, sales_correction.Definition, day(10, 8), issue, f.line(1, "price", "19000", "binId", f.a))
	purchase, _ := f.adjust(t, purchase_correction.Definition, day(10, 8), receipt, f.line(8, "price", "11000", "binId", f.a))
	f.binsMatchStock(t, "returns")

	for _, report := range []string{content.SalesReport, content.PurchasesReport, content.StockOperationsReport} {
		out := f.call(t, http.MethodPost, "/reports/"+report, map[string]any{}, 200)
		require.NotEmpty(t, out["items"], report)
	}
	printer := f.printRouter(t)
	for _, d := range []entry{back, supplier, correction, purchase} {
		body := f.print(t, printer, d)
		require.Contains(t, body, "По накладной", d.def.Key)
	}
	require.Contains(t, f.print(t, printer, correction), "Стало")
}

func (f *adjusted) print(t *testing.T, router *gin.Engine, d entry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(f.ctx, http.MethodGet, d.path()+"/print?format=standard", nil))
	require.Equal(t, 200, rec.Code, rec.Body.String())
	return rec.Body.String()
}

// Each role does its part with nothing but the rights it is declared with.
func TestAdjustmentRoles(t *testing.T) {
	f := newAdjusted(t)
	f.invoice(t, goods_receipt.Definition, day(10, 1), nil, priced(f, 50, "10000"))
	issue := f.invoice(t, goods_issue.Definition, day(10, 5), nil, priced(f, 20, "20000"))
	for role, want := range map[string][2]int{
		registry.RoleManager:    {201, 201},
		registry.RoleAccountant: {201, 201},
		content.RoleStorekeeper: {201, 403},
		content.RoleCashier:     {403, 403},
	} {
		user := f.roleUser(t, role)
		out := callDocument(t, f.router, user, http.MethodPost, documentPath(sales_return.Definition), f.adjustmentBody(sales_return.Definition, day(10, 6), issue, f.line(1)), want[0])
		if want[0] == 201 {
			f.call(t, http.MethodPost, documentPath(sales_return.Definition)+"/"+out["id"].(string)+"/unpost", nil, 200)
		}
		left := f.line(20, "price", "19000")
		out = callDocument(t, f.router, user, http.MethodPost, documentPath(sales_correction.Definition), f.adjustmentBody(sales_correction.Definition, day(10, 7), issue, left), want[1])
		if want[1] == 201 {
			f.call(t, http.MethodPost, documentPath(sales_correction.Definition)+"/"+out["id"].(string)+"/unpost", nil, 200)
		}
		callDocument(t, f.router, user, http.MethodGet, documentPath(sales_correction.Definition), nil, 200)
	}
	// A return tells what its invoice held: without the right to see it, none.
	known := appctx.GetUser(f.roleUser(t, content.RoleStorekeeper))
	blind := f.db.Context(appctx.UserContext{UserID: known.UserID, Roles: known.Roles, Permissions: slices.DeleteFunc(slices.Clone(known.Permissions), func(p string) bool {
		return strings.HasPrefix(p, goods_issue.Definition.Permission()+":")
	})})
	callDocument(t, f.router, blind, http.MethodPost, documentPath(sales_return.Definition), f.adjustmentBody(sales_return.Definition, day(10, 6), issue, f.line(1)), 403)
}

// A return gives back the cost of its sale, in the same month, in a later one
// and to another warehouse, and in any parts exactly the whole of it.
func TestCustomerReturnsRestoreTheCostOfTheSale(t *testing.T) {
	f := newAdjusted(t)
	f.invoice(t, goods_receipt.Definition, day(8, 1), nil, f.line(3, "amount", "10000")) // 3 333.33 each
	issue := f.invoice(t, goods_issue.Definition, day(8, 5), nil, priced(f, 3, "20000"))
	august := f.close(t, day(8, 31))
	require.EqualValues(t, 10000, f.salesCost(t, 8))

	// September buys dearer: the returned one still comes at August's cost.
	f.invoice(t, goods_receipt.Definition, day(9, 1), nil, priced(f, 1, "50000"))
	f.adjust(t, sales_return.Definition, day(9, 10), issue, f.line(1))
	september := f.close(t, day(9, 30))
	require.EqualValues(t, -3333, f.salesCost(t, 9))
	require.EqualValues(t, 3333, f.operationCost(t, "sales_return"))
	require.Equal(t, [2]int64{2, 53333}, f.inventory(t, f.warehouse, f.oil))

	body := f.adjustmentBody(sales_return.Definition, day(10, 3), issue, f.line(1))
	body["warehouseId"] = f.other
	f.call(t, http.MethodPost, documentPath(sales_return.Definition), body, 201)
	f.adjust(t, sales_correction.Definition, day(10, 4), issue, f.line(0, "price", "20000"))
	october := f.close(t, day(10, 31))
	require.EqualValues(t, -6667, f.salesCost(t, 10))
	require.Zero(t, f.salesCost(t, 8)+f.salesCost(t, 9)+f.salesCost(t, 10), "all came back")
	require.Equal(t, [2]int64{3, 56666}, f.inventory(t, f.warehouse, f.oil))
	require.Equal(t, [2]int64{1, 3334}, f.inventory(t, f.other, f.oil))

	// A return posted into the closed August reopens the months from it on.
	f.invoice(t, goods_receipt.Definition, day(8, 2), nil, priced(f, 1, "20000"))
	require.Equal(t, posting.CodeSequenceNotRestored, f.call(t, http.MethodPost, october.path()+"/post", nil, 422)["code"])
	for _, closing := range []entry{august, september, october} {
		f.repost(t, closing)
	}
	require.EqualValues(t, 22500, f.salesCost(t, 8))
	require.Zero(t, f.salesCost(t, 8)+f.salesCost(t, 9)+f.salesCost(t, 10))
	f.costsReconcile(t)
}

func TestReturnInTheMonthOfTheSale(t *testing.T) {
	f := newAdjusted(t)
	f.invoice(t, goods_receipt.Definition, day(8, 1), nil, priced(f, 10, "10000"))
	issue := f.invoice(t, goods_issue.Definition, day(8, 5), nil, priced(f, 6, "20000"))
	f.adjust(t, sales_return.Definition, day(8, 6), issue, f.line(1))
	body := f.adjustmentBody(sales_return.Definition, day(8, 7), issue, f.line(2))
	body["warehouseId"] = f.other
	f.call(t, http.MethodPost, documentPath(sales_return.Definition), body, 201)
	f.close(t, day(8, 31))
	require.EqualValues(t, 30000, f.salesCost(t, 8))
	require.EqualValues(t, 30000, f.operationCost(t, "sales_return"))
	require.Equal(t, [2]int64{5, 50000}, f.inventory(t, f.warehouse, f.oil))
	require.Equal(t, [2]int64{2, 20000}, f.inventory(t, f.other, f.oil))
}

// A supplier's return leaves at the cost of its receipt, in its month and later,
// so what was bought is always what lies in the stock and what was sold.
func TestSupplierReturnCost(t *testing.T) {
	f := newAdjusted(t)
	receipt := f.invoice(t, goods_receipt.Definition, day(8, 1), nil, priced(f, 10, "10000"))
	f.invoice(t, goods_receipt.Definition, day(8, 2), nil, priced(f, 10, "20000"))
	f.adjust(t, purchase_return.Definition, day(8, 3), receipt, f.line(2))
	f.close(t, day(8, 31))
	require.Equal(t, [2]int64{18, 280000}, f.inventory(t, f.warehouse, f.oil))
	require.EqualValues(t, 20000, f.operationCost(t, "purchase_return"))

	f.adjust(t, purchase_return.Definition, day(9, 3), receipt, f.line(8))
	f.close(t, day(9, 30))
	require.Equal(t, [2]int64{10, 200000}, f.inventory(t, f.warehouse, f.oil))
	require.EqualValues(t, 100000, f.operationCost(t, "purchase_return"))
}

// Nothing of the receipt's goods is left: others go back instead, and the
// difference in their cost is the one of the goods sold.
func TestSupplierReturnOfReplacedGoods(t *testing.T) {
	f := newAdjusted(t)
	receipt := f.invoice(t, goods_receipt.Definition, day(8, 1), nil, priced(f, 10, "10000"))
	f.invoice(t, goods_issue.Definition, day(8, 5), nil, priced(f, 9, "20000"))
	f.close(t, day(8, 31))
	f.invoice(t, goods_receipt.Definition, day(9, 1), nil, priced(f, 10, "15000"))
	f.adjust(t, purchase_return.Definition, day(9, 3), receipt, f.line(3))
	f.close(t, day(9, 30))
	require.Equal(t, [2]int64{8, 120000}, f.inventory(t, f.warehouse, f.oil))
	require.EqualValues(t, 30000, f.operationCost(t, "purchase_return"))
	require.EqualValues(t, 10000, f.salesCost(t, 9), "two of 150 went back instead of two of 100")
	f.costsReconcile(t)
}

// costsReconcile checks that what was bought is in the stock, in the cost of the
// sales or among the write-offs.
func (f *adjusted) costsReconcile(t *testing.T) {
	t.Helper()
	bought := f.sum(t, `amount),0)::bigint FROM reg_purchases_movements`)
	require.Equal(t, bought, f.sum(t, `amount),0)::bigint FROM reg_inventory_cost_balances`)+f.sum(t, `cost),0)::bigint FROM reg_sales_movements`)+f.operationCost(t, "write_off"))
}

// A new price of an earlier receipt goes into the cost of what is left of it and
// of what was sold; nothing of it is lost.
func TestReceiptPriceCorrectionReachesTheCostOfSales(t *testing.T) {
	f := newAdjusted(t)
	receipt := f.invoice(t, goods_receipt.Definition, day(8, 1), nil, priced(f, 10, "10000"))
	f.invoice(t, goods_issue.Definition, day(8, 5), nil, priced(f, 6, "20000"))
	f.close(t, day(8, 31))
	require.EqualValues(t, 60000, f.salesCost(t, 8))

	correction, _ := f.adjust(t, purchase_correction.Definition, day(9, 3), receipt, f.line(10, "price", "12000"))
	september := f.close(t, day(9, 30))
	require.EqualValues(t, 12000, f.salesCost(t, 9), "six sold at 20 more each")
	require.Equal(t, [2]int64{4, 48000}, f.inventory(t, f.warehouse, f.oil))

	// Closed again, the month comes out the same.
	f.repost(t, september)
	require.EqualValues(t, 12000, f.salesCost(t, 9))
	require.Equal(t, [2]int64{4, 48000}, f.inventory(t, f.warehouse, f.oil))

	f.call(t, http.MethodPost, correction.path()+"/unpost", nil, 200)
	f.repost(t, september)
	require.Zero(t, f.salesCost(t, 9))
	require.Equal(t, [2]int64{4, 40000}, f.inventory(t, f.warehouse, f.oil))

	// A cheaper one, with the quantity short by two, in the month after.
	f.adjust(t, purchase_correction.Definition, day(10, 3), receipt, f.line(8, "price", "9000"))
	f.close(t, day(10, 31))
	// Two leave at 100 each; of the eight left two are here and six were sold.
	require.EqualValues(t, -6000, f.salesCost(t, 10))
	require.Equal(t, [2]int64{2, 18000}, f.inventory(t, f.warehouse, f.oil))
	f.costsReconcile(t)
}

// Nothing is left in the stock: the whole change is the cost of what was sold.
func TestReceiptPriceCorrectionAfterAllIsSold(t *testing.T) {
	f := newAdjusted(t)
	receipt := f.invoice(t, goods_receipt.Definition, day(8, 1), nil, priced(f, 3, "10000"))
	f.invoice(t, goods_issue.Definition, day(8, 5), nil, priced(f, 3, "20000"))
	f.close(t, day(8, 31))
	f.adjust(t, purchase_correction.Definition, day(9, 3), receipt, f.line(3, "price", "9000"))
	f.close(t, day(9, 30))
	require.EqualValues(t, -3000, f.salesCost(t, 9))
	f.costsReconcile(t)
}

func TestReturnNeedsTheClosedMonthOfTheSale(t *testing.T) {
	f := newAdjusted(t)
	f.invoice(t, goods_receipt.Definition, day(8, 1), nil, priced(f, 10, "10000"))
	issue := f.invoice(t, goods_issue.Definition, day(8, 5), nil, priced(f, 6, "20000"))
	f.adjust(t, sales_return.Definition, day(9, 3), issue, f.line(1))
	out := f.call(t, http.MethodPost, documentPath(month_closing.Definition), map[string]any{
		"date": day(9, 30).Format(time.RFC3339), "number": "ЗМ-9", "organizationId": f.organization, "postImmediately": true,
	}, 422)
	require.Contains(t, []any{month_closing.CodeOriginOpen, posting.CodeSequenceNotRestored}, out["code"], strings.TrimSpace(out["message"].(string)))
}

// The return keeps the invoice's currency and contract, and gives single pieces
// back of what came in packages.
func TestAdjustmentsKeepTheTermsOfTheInvoice(t *testing.T) {
	f := newAdjusted(t)
	dollars, box := f.addCurrency(t), id.New()
	contract := f.addContract(t, f.supplier, "supply", &dollars)
	f.exec(t, `INSERT INTO cat_item_packages (id, owner_id, name, ratio) VALUES ($1, $2, 'Короб', 60000)`, box, f.oil)
	receipt := f.invoice(t, goods_receipt.Definition, day(10, 1), map[string]any{"contractId": contract, "currencyId": dollars},
		binLine{"itemId": f.oil, "packageId": box, "packages": 2, "price": "500"})
	require.Equal(t, pieces(12), f.stock(t, f.oil))
	_, back := f.adjust(t, purchase_return.Definition, day(10, 2), receipt, f.line(5))
	require.Equal(t, dollars.String(), back["currencyId"])
	require.Equal(t, contract.String(), back["contractId"])
	require.EqualValues(t, 3500, f.supplierDebt(t, accumulation.Filter{"counterparty_id": f.supplier, "contract_id": contract, "currency_id": dollars}))
	require.Equal(t, pieces(7), f.stock(t, f.oil))
}

// Whatever is bought, sold, moved, given to the workshop, returned and corrected,
// every closed month costs exactly the goods there are, and what was paid for
// them is in the stock, in the sales or among the write-offs. Closing the months
// again changes nothing.
func TestAdjustmentsOfAnythingLoseNoCost(t *testing.T) {
	plant := newPlant(t)
	f := &adjusted{binFixture: plant.binFixture, customer: plant.supplier}
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 7))
	places := []id.ID{f.warehouse, f.other}
	var receipts, issues []entry
	send := func(def entity.Definition, body map[string]any) (entry, bool) {
		got := <-f.start(t, http.MethodPost, documentPath(def), withPosting(body))
		require.Contains(t, []int{201, 400, 422}, got.status, got.body)
		if got.status != 201 {
			require.NotEqual(t, "invalid request body", got.body["message"])
			return entry{}, false
		}
		return entry{def, got.body["id"].(string)}, true
	}
	buy := func(at time.Time, place id.ID, quantity int) {
		body := f.body(goods_receipt.Definition, priced(f, quantity, strconv.Itoa(80+random.IntN(150))))
		body["date"], body["warehouseId"] = at.Format(time.RFC3339), place
		d, ok := send(goods_receipt.Definition, body)
		require.True(t, ok)
		receipts = append(receipts, d)
	}
	for _, place := range places {
		buy(day(10, 1), place, 20)
	}
	done := map[string]int{}
	var closings []entry
	for month := time.Month(10); month <= 13; month++ {
		job := plant.repair(t, fmt.Sprintf("ЗН-%d", month), []fields{f.line(2, "price", "400")}, []fields{f.line(1, "workCode", 11)})
		for date := 2; date <= 25; date++ {
			at, place := day(month, date), places[random.IntN(2)]
			switch random.IntN(9) {
			case 0:
				buy(at, place, 1+random.IntN(8))
			case 1:
				if d, ok := send(stock_transfer.Definition, plant.draft(at, route(place, places[random.IntN(2)]), f.line(1+random.IntN(5)))); ok {
					done[d.def.Key]++
				}
			case 2:
				send(stock_write_off.Definition, plant.draft(at, fields{"warehouseId": place}, f.line(1)))
			case 3, 4:
				body := f.body(goods_issue.Definition, priced(f, 1+random.IntN(6), "300"))
				body["date"], body["warehouseId"], body["customerId"] = at.Format(time.RFC3339), place, f.customer
				if d, ok := send(goods_issue.Definition, body); ok {
					issues = append(issues, d)
				}
			default:
				def, from := sales_return.Definition, issues
				switch random.IntN(5) {
				case 0:
					def, from = purchase_return.Definition, receipts
				case 1, 2:
					def, from = purchase_correction.Definition, receipts
				case 3:
					def = sales_correction.Definition
				}
				if len(from) == 0 {
					continue
				}
				line := f.line(random.IntN(5))
				if def.Key == sales_correction.Definition.Key || def.Key == purchase_correction.Definition.Key {
					line["price"] = strconv.Itoa(60 + random.IntN(200))
				} else if line["quantity"] == 0 {
					line["quantity"] = 1
				}
				body := f.adjustmentBody(def, at, from[random.IntN(len(from))], line)
				if def.Key == sales_return.Definition.Key {
					body["warehouseId"] = place
				}
				if d, ok := send(def, body); ok {
					done[d.def.Key]++
				}
			}
		}
		// The order takes what it needs, partly through the workshop.
		buy(day(month, 26), f.warehouse, 3)
		job.moveAt(t, workshop_issue.Definition, day(month, 27), f.warehouse, job.part("goods", 0, 2))
		if month%2 == 0 {
			job.moveAt(t, workshop_issue.Definition, day(month, 27), f.warehouse, job.part("materials", 0, 1))
			job.closeAt(t, day(month, 28))
		}
		closings = append(closings, f.close(t, day(month, 30)))
	}
	t.Log(done)
	check := func() {
		plant.stocked(t, 10, 13)
		// A difference nobody has taken stays with the operations of the corrections.
		untaken := f.operationCost(t, "purchase_return") + f.operationCost(t, "purchase_correction") + f.sum(t, `amount),0)::bigint FROM reg_purchases_movements WHERE source_document_type <> '' AND quantity < 0`)
		bought := f.sum(t, `amount),0)::bigint FROM reg_purchases_movements`)
		require.Equal(t, bought, f.sum(t, `amount),0)::bigint FROM reg_inventory_cost_balances`)+f.sum(t, `cost),0)::bigint FROM reg_sales_movements`)+f.operationCost(t, "write_off")+untaken)
		t.Logf("bought %d, untaken %d", bought, untaken)
	}
	check()
	before := f.sum(t, `cost),0)::bigint FROM reg_sales_movements`)
	for _, closing := range closings {
		f.repost(t, closing)
	}
	check()
	require.Equal(t, before, f.sum(t, `cost),0)::bigint FROM reg_sales_movements`))
}

// stocked checks that at the end of every month the cost knows of exactly the
// goods the warehouses and the workshop have, at no less than nothing.
func (f *workshop) stocked(t *testing.T, first, last time.Month) {
	t.Helper()
	for month := first; month <= last; month++ {
		costs, err := inventory_cost.Register.BalancesAt(f.ctx, monthStart(month+1), nil)
		require.NoError(t, err)
		got, want := map[id.ID]types.Quantity{}, map[id.ID]types.Quantity{}
		for _, b := range costs {
			require.True(t, b.Quantity.IsPositive() && !b.Amount.IsNegative(), "%s: %+v", month, b)
			if b.InWorkshop() {
				got[id.Nil()] += b.Quantity
			} else {
				got[b.WarehouseID] += b.Quantity
			}
		}
		has, err := work_in_progress.Register.BalancesAt(f.ctx, monthStart(month+1), nil)
		require.NoError(t, err)
		for _, b := range has {
			want[id.Nil()] += b.Quantity
		}
		goods, err := stock.Register.BalancesAt(f.ctx, monthStart(month+1), nil)
		require.NoError(t, err)
		for _, b := range goods {
			want[b.WarehouseID] += b.Quantity
		}
		maps.DeleteFunc(want, func(_ id.ID, quantity types.Quantity) bool { return quantity.IsZero() })
		require.Equal(t, want, got, "%s", month)
	}
}
