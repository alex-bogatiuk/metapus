//go:build integration

package content_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/makiuchi-d/gozxing"
	zqr "github.com/makiuchi-d/gozxing/qrcode"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/charmap"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/retailcloud"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const (
	_billURL    = "/document/payment-invoice"
	_desk       = "/processings/invoice_payments/commands/"
	_bankNumber = "40702810000000000001"
)

type billFixture struct {
	*retailFixture
	accountant context.Context
	account    id.ID
	uid        string
	gateway    *sbpTerminal
}

func newBills(t *testing.T) *billFixture {
	t.Helper()
	r := newRetailFixture(t)
	r.router.POST("/callback", retailcloud.Receive)
	u := *appctx.GetUser(r.roleUser(t, registry.RoleAccountant))
	u.SessionID = id.New().String()
	r.exec(t, `INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES($1,'bills@example.test','fixture',false,'Имя','Фамилия')`, u.UserID)
	r.exec(t, `INSERT INTO auth_user_roles(user_id,role_id) SELECT $1,id FROM auth_roles WHERE code=$2`, u.UserID, registry.RoleAccountant)
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	a := integrations.NewAccount("tbank_sbp", "СБП")
	a.Provider = retailcloud.SBPProvider
	a.PendingCredentials = &integrations.Credentials{Keys: []integrations.NamedKey{{Name: "login", Value: "123456DEMO"}, {Name: "secret", Value: "fixture"}}}
	require.NoError(t, sdktest.NewAccountService(catalog_repo.NewIntegrationAccountRepo(), nil, retailcloud.Catalog()).Create(r.ctx, a))
	r.exec(t, "UPDATE cat_organizations SET inn='7708806062' WHERE id=$1", r.organization)
	r.exec(t, "UPDATE cat_counterparties SET inn='7710140679' WHERE id=$1", r.supplier)
	out := callDocument(t, r.router, r.ctx, "POST", "/all/catalog/bank-accounts", fields{"code": "SBP1", "name": "Основной", "ownerId": r.organization, "currencyId": r.currency, "accountNumber": _bankNumber, "sbpAccountId": a.ID, "bic": "044525974", "bankName": "Банк"}, 201)
	terminal := &sbpTerminal{status: "NEW"}
	old := http.DefaultTransport
	http.DefaultTransport = terminal
	t.Cleanup(func() { http.DefaultTransport = old })
	return &billFixture{r, r.db.Context(u), id.MustParse(out["id"].(string)), "", terminal}
}
func (f *billFixture) issue(t *testing.T, source, key, amount string) {
	t.Helper()
	body := fields{"counterpartyId": f.supplier, "organizationId": f.organization, "currencyId": f.currency, "purpose": "Заказ деталей"}
	if source != "" {
		draft := callDocument(t, f.router, f.accountant, "GET", _billURL+"/based-on/"+source+"/"+key, nil, 200)
		for _, k := range []string{"counterpartyId", "organizationId", "contractId", "basis", "currencyId", "purpose"} {
			body[k] = draft[k]
		}
		require.Equal(t, amount, draft["amount"])
	}
	body["date"] = "2026-11-25T13:00:00Z"
	body["amount"], body["postImmediately"], body["bankAccountId"] = amount, true, f.account
	out := callDocument(t, f.router, f.accountant, "POST", _billURL, body, 201)
	f.uid = out["id"].(string)
	require.True(t, out["posted"].(bool))
}
func (f *billFixture) run(t *testing.T, cmd string, p fields, want int) fields {
	t.Helper()
	p["invoiceId"] = f.uid
	if cmd != "state/preview" && p["invoiceVersion"] == nil {
		p["invoiceVersion"] = f.state(t)["invoiceVersion"]
	}
	status, res := callRaw(t, f.router, f.accountant, "POST", _desk+cmd, p)
	require.Equal(t, want, status, res)
	return res
}
func (f *billFixture) state(t *testing.T) fields {
	t.Helper()
	return f.run(t, "state/preview", fields{}, 200)["data"].(fields)
}
func (f *billFixture) stepSBP(t *testing.T, expected string) {
	t.Helper()
	job := f.run(t, "sbp/run", fields{}, 202)["jobId"].(string)
	deps, _ := f.documentDeps(t)
	worked, err := sdktest.RunProcessing(f.db.Context(appctx.UserContext{}), f.reg, deps.PolicyEngine, "processing.invoice_payments.sbp")
	require.NoError(t, err)
	require.True(t, worked)
	out := callDocument(t, f.router, f.accountant, "GET", _desk+"sbp/jobs/"+job, nil, 200)
	require.Equal(t, expected, out["status"], out)
}
func statementFile(t *testing.T, num, amount, purpose string) string {
	t.Helper()
	text := `1CClientBankExchange
ВерсияФормата=1.03
Кодировка=Windows
СекцияДокумент=Платежное поручение
Номер=` + num + `
Дата=26.11.2026
ДатаПоступило=27.11.2026
ПлательщикСчет=40702810000000000002
ПлательщикИНН=7710140679
ПолучательИНН=7708806062
ПолучательСчет=` + _bankNumber + `
Сумма=` + amount + `
НазначениеПлатежа=` + purpose + `
КонецДокумента
КонецФайла`
	data, err := charmap.Windows1251.NewEncoder().String(text)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString([]byte(data))
}
func (f *billFixture) totals(t *testing.T, count, amount, balance, sales int) {
	t.Helper()
	for query, want := range map[string]int{
		"SELECT count(*) FROM doc_bank_receipts":                                                                          count,
		"SELECT count(*) FROM reg_funds_movements WHERE account_type='BankAccount'":                                       count,
		"SELECT count(*) FROM reg_customer_settlements_movements WHERE recorder_id IN (SELECT id FROM doc_bank_receipts)": count,
		"SELECT coalesce(sum(amount),0) FROM reg_funds_balances WHERE account_type='BankAccount'":                         amount,
		"SELECT coalesce(sum(amount),0) FROM reg_customer_settlements_balances":                                           balance,
		"SELECT coalesce(sum(revenue+vat_amount),0) FROM reg_sales_movements":                                             sales,
	} {
		var got int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, query).Scan(&got))
		require.Equal(t, want, got, query)
	}
}
func TestInvoiceStatement(t *testing.T) {
	f := newBills(t)
	f.issue(t, "", "", "120")
	f.totals(t, 0, 0, 0, 0)
	number := f.state(t)["number"].(string)
	params := func(n, amount, purpose string) fields {
		return fields{"statement": statementFile(t, n, amount, purpose), "row": 1}
	}
	wire := func(n string) fields { return params(n, "0.60", "INV:"+number) }
	f.run(t, "settle/preview", wire("1"), 200)
	f.run(t, "settle/run", wire("1"), 200)
	f.run(t, "settle/run", wire("1"), 200)
	f.totals(t, 1, 60, -60, 0)
	f.run(t, "settle/run", params("1", "0.50", "INV:"+number), 400)
	f.run(t, "settle/run", params("2", "0.61", "INV:"+number), 400)
	f.run(t, "settle/run", params("2", "0.60", "INV:other"), 400)
	manual := params("2", "0.60", "Оплата")
	f.run(t, "settle/run", manual, 400)
	manual["manual"] = true
	f.run(t, "settle/run", manual, 200)
	f.run(t, "settle/run", params("2", "0.60", "Оплата"), 200)
	preview := f.run(t, "settle/preview", params("2", "0.60", "Оплата"), 200)
	require.Equal(t, "done", preview["data"].(fields)["rows"].([]any)[0].(fields)["status"])
	f.totals(t, 2, 120, -120, 0)
	require.Equal(t, "paid", f.state(t)["state"])
	for _, role := range []string{content.RoleCashier, registry.RoleManager} {
		status, _ := callRaw(t, f.router, f.roleUser(t, role), "POST", _desk+"settle/run", wire("2"))
		require.Equal(t, 403, status)
	}
}

type sbpTerminal struct {
	mu                    sync.Mutex
	status, order, amount string
	lost                  bool
	inits                 int
}

func (s *sbpTerminal) RoundTrip(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() { _ = req.Body.Close() }()
	var body fields
	if req.URL.Host != "securepay.tinkoff.ru" || req.Header.Get("Authorization") != "" || json.NewDecoder(req.Body).Decode(&body) != nil || body["TerminalKey"] != "123456DEMO" || len(fmt.Sprint(body["Token"])) != 64 {
		return nil, fmt.Errorf("unexpected request")
	}
	result := fields{"Success": true, "ErrorCode": "0", "TerminalKey": "123456DEMO", "PaymentId": 12345}
	switch req.URL.Path {
	case "/v2/Init":
		s.inits++
		if _, isString := body["Amount"].(string); isString {
			return nil, fmt.Errorf("expected integer kopecks")
		}
		s.order, s.amount = fmt.Sprint(body["OrderId"]), fmt.Sprint(body["Amount"])
		if s.lost {
			return nil, io.ErrUnexpectedEOF
		}
	case "/v2/CheckOrder":
		result["Payments"] = []fields{{"PaymentId": 12345}}
	case "/v2/GetState":
	case "/v2/GetQr":
		if body["PaymentMethod"] != "SBP" || body["DataType"] != "PAYLOAD" {
			return nil, fmt.Errorf("not SBP")
		}
		result["Data"] = "https://qr.nspk.ru/AS1TESTSESSION?type=02&bank=100000000004&sum=" + s.amount + "&cur=RUB&crc=ABCD"
	default:
		return nil, fmt.Errorf("unexpected path")
	}
	result["OrderId"], result["Status"], result["Amount"] = s.order, s.status, s.amount
	raw, err := json.Marshal(result)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw)), Header: make(http.Header)}, err
}
func (f *billFixture) notify(t *testing.T, valid bool) int {
	t.Helper()
	s := f.gateway
	sign := sha256.Sum256([]byte(s.amount + "0" + s.order + "fixture12345" + s.status + "true123456DEMO"))
	token := hex.EncodeToString(sign[:])
	if !valid {
		token = strings.Repeat("0", 64)
	}
	payload := fields{"TerminalKey": "123456DEMO", "OrderId": s.order, "PaymentId": 12345, "Amount": s.amount, "Status": s.status, "Success": true, "ErrorCode": "0", "Token": token}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	req := httptest.NewRequestWithContext(f.ctx, "POST", "/callback", bytes.NewReader(raw))
	req.Header.Set("Idempotency-Key", id.New().String())
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code == 200 {
		require.Equal(t, "OK", rec.Body.String())
	}
	return rec.Code
}
func (f *billFixture) verifyPrint(t *testing.T, link string) {
	t.Helper()
	rec := httptest.NewRecorder()
	f.printRouter(t).ServeHTTP(rec, httptest.NewRequestWithContext(f.ctx, "GET", _billURL+"/"+f.uid+"/print", nil))
	require.Equal(t, 200, rec.Code, rec.Body.String())
	encoded := regexp.MustCompile("data:image/png;base64,([A-Za-z0-9+/=]+)").FindStringSubmatch(html.UnescapeString(rec.Body.String()))
	require.Len(t, encoded, 2)
	raw, err := base64.StdEncoding.DecodeString(encoded[1])
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(raw))
	require.NoError(t, err)
	bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
	require.NoError(t, err)
	result, err := zqr.NewQRCodeReader().Decode(bitmap, nil)
	require.NoError(t, err)
	require.Equal(t, link, result.GetText())
}
func TestInvoiceSBP(t *testing.T) {
	for _, order := range []string{"notification", "statement", "parallel", "parallel_pending"} {
		t.Run(order, func(t *testing.T) {
			f := newBills(t)
			f.fundIssues(t)
			b := f.documentBody(goods_issue.Definition, "РН-331")
			b["goods"] = []fields{{"itemId": f.oil, "quantity": 1, "price": "1200", "amount": "1200"}}
			b["postImmediately"] = true
			sale := f.call(t, "POST", "/document/goods-issue", b, 201)
			f.issue(t, "goods_issue", sale["id"].(string), "1200")
			if order == "statement" {
				f.gateway.lost = true
				f.stepSBP(t, "failed")
				require.Equal(t, "unknown", f.state(t)["state"])
			}
			f.stepSBP(t, "completed")
			state := f.state(t)
			require.Equal(t, "pending", state["state"])
			require.Equal(t, 1, f.gateway.inits)
			f.verifyPrint(t, state["link"].(string))
			f.run(t, "settle/run", fields{}, 400)
			require.Equal(t, 403, f.notify(t, false))
			f.gateway.amount = "1201"
			require.Equal(t, 403, f.notify(t, true))
			f.gateway.amount = "1200"
			require.Equal(t, false, f.state(t)["notified"])
			f.totals(t, 0, 0, 1200, 1200)
			f.gateway.status = "CONFIRMED"
			wire := func() fields { return fields{"statement": statementFile(t, "12", "12.00", "SBP:12345"), "row": 1} }
			event := func() { require.Equal(t, 200, f.notify(t, true)); f.run(t, "settle/run", fields{}, 200) }
			statement := func() { f.run(t, "settle/run", wire(), 200) }
			switch order {
			case "notification":
				event()
				statement()
			case "statement":
				f.stepSBP(t, "completed")
				statement()
				event()
			case "parallel_pending":
				// No prior polling. A statement that wins the race must wait for
				// bank confirmation and can then be safely retried.
				p := wire()
				p["invoiceId"], p["invoiceVersion"] = f.uid, state["invoiceVersion"]
				start := make(chan struct{})
				var g sync.WaitGroup
				var callbackCode, statementCode int
				g.Go(func() { <-start; callbackCode = f.notify(t, true) })
				g.Go(func() { <-start; statementCode, _ = callRaw(t, f.router, f.accountant, "POST", _desk+"settle/run", p) })
				close(start)
				g.Wait()
				require.Equal(t, 200, callbackCode)
				require.Contains(t, []int{200, 400}, statementCode)
				statement()
			case "parallel":
				f.stepSBP(t, "completed")
				var g sync.WaitGroup
				g.Go(event)
				g.Go(statement)
				g.Wait()
			}
			event()
			statement()
			f.totals(t, 1, 1200, 0, 1200)
			result := f.state(t)
			require.Equal(t, "paid", result["state"])
			require.Equal(t, true, result["matches"].([]any)[0].(fields)["reconciled"])
			f.run(t, "settle/run", fields{"statement": statementFile(t, "13", "12.00", "SBP:12345"), "row": 1}, 400)
			f.run(t, "settle/run", fields{"statement": statementFile(t, "12", "12.00", "SBP:98765"), "row": 1}, 400)
			f.totals(t, 1, 1200, 0, 1200)
		})
	}
}
func TestInvoiceUnpaid(t *testing.T) {
	for i, status := range []string{"CANCELED", "DEADLINE_EXPIRED"} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			f := newBills(t)
			f.issue(t, "", "", "1200")
			f.stepSBP(t, "completed")
			f.gateway.status = status
			require.Equal(t, 200, f.notify(t, true))
			require.Empty(t, f.state(t)["link"])
			f.run(t, "settle/run", fields{}, 400)
			f.totals(t, 0, 0, 0, 0)
		})
	}
}

func TestInvoiceOrderAndRights(t *testing.T) {
	f := newBills(t)
	body := f.documentBody(customer_order.Definition, "ЗП-INV")
	body["postImmediately"] = true
	order := f.call(t, "POST", "/document/customer-order", body, 201)
	f.issue(t, "customer_order", order["id"].(string), "120")
	path := _billURL + "/" + f.uid
	f.call(t, "POST", path+"/unpost", nil, 200)
	f.call(t, "POST", path+"/post", nil, 200)
	for _, ctx := range []context.Context{
		withSecurityProfile(f.accountant, map[string][]string{"organization": {id.New().String()}}, nil),
		withSecurityProfile(f.accountant, nil, map[string]*security.FieldPolicy{"payment_invoice:read": {AllowedFields: []string{"*", "-amount"}}}),
		withSecurityProfile(f.accountant, nil, map[string]*security.FieldPolicy{"customer_order:read": {AllowedFields: []string{"*", "-payer_id"}}}),
		withSecurityProfile(f.accountant, nil, map[string]*security.FieldPolicy{"bank_account:read": {AllowedFields: []string{"*", "-account_number"}}}),
	} {
		status, _ := callRaw(t, f.router, ctx, "POST", _desk+"state/preview", fields{"invoiceId": f.uid})
		require.Equal(t, 403, status)
	}
	p := fields{"statement": statementFile(t, "1", "1.20", "INV:"+f.state(t)["number"].(string)), "row": 1}
	f.run(t, "settle/run", p, 200)
	f.totals(t, 1, 120, -120, 0)
	var advance int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT amount FROM reg_customer_settlements_balances WHERE kind='advance' AND settlement_document_id=$1", order["id"]).Scan(&advance))
	require.Equal(t, -120, advance)
	receipt := f.state(t)["matches"].([]any)[0].(fields)["receiptId"].(string)
	f.call(t, "POST", path+"/unpost", nil, 400)
	f.call(t, "POST", "/document/bank-receipt/"+receipt+"/unpost", nil, 400)
	f.totals(t, 1, 120, -120, 0)
}

func TestInvoiceWorkOrderAndPOS(t *testing.T) {
	for _, first := range []string{"bank", "pos"} {
		t.Run(first, func(t *testing.T) {
			f := newBills(t)
			order := f.closedRetailOrder(t)
			f.issue(t, "work_order", order, "1000000")
			p := fields{"statement": statementFile(t, "19", "10000.00", "INV:"+f.state(t)["number"].(string)), "row": 1}
			cashier := f.roleUser(t, content.RoleCashier)
			shift := f.posRun(t, cashier, "open_shift", fields{"posRegisterId": f.posRegister}, 200)
			checkout := fields{"shiftId": shift["id"], "operation": "work_order_payment", "workOrderId": order, "payments": []fields{{"method": "sbp", "amount": "1000000"}}}
			if first == "bank" {
				f.run(t, "settle/run", p, 200)
				status, _ := callRaw(t, f.router, cashier, "POST", "/processings/retail_pos/commands/checkout/run", checkout)
				require.Contains(t, []int{400, 422}, status)
				f.totals(t, 1, 1000000, 0, 1000000)
			} else {
				f.posRun(t, cashier, "checkout", checkout, 200)
				f.run(t, "settle/run", p, 400)
				f.totals(t, 0, 0, 0, 1000000)
			}
		})
	}
}

func TestInvoiceRollbackAndMismatches(t *testing.T) {
	f := newBills(t)
	f.issue(t, "", "", "120")
	file := statementFile(t, "1", "1.20", "INV:"+f.state(t)["number"].(string))
	raw, err := base64.StdEncoding.DecodeString(file)
	require.NoError(t, err)
	for _, v := range []string{_bankNumber, "7708806062", "7710140679"} {
		bad := strings.Replace(string(raw), v, strings.Repeat("3", len(v)), 1)
		f.run(t, "settle/run", fields{"statement": base64.StdEncoding.EncodeToString([]byte(bad)), "row": 1, "manual": true}, 400)
	}
	p := fields{"statement": file, "row": 1}
	f.exec(t, "CREATE FUNCTION fail_binding() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture failure'; END; $$")
	f.exec(t, "CREATE TRIGGER fail_binding BEFORE INSERT ON sys_trade_invoice_matches FOR EACH ROW EXECUTE FUNCTION fail_binding()")
	f.run(t, "settle/run", p, 400)
	f.totals(t, 0, 0, 0, 0)
	f.exec(t, "DROP TRIGGER fail_binding ON sys_trade_invoice_matches")
	f.run(t, "settle/run", p, 200)
	f.totals(t, 1, 120, -120, 0)
}

func TestInvoiceWorkerAuthorization(t *testing.T) {
	for _, scenario := range []string{"revoked", "version", "minimum"} {
		t.Run(scenario, func(t *testing.T) {
			f := newBills(t)
			amount := "1200"
			if scenario == "minimum" {
				amount = "999"
			}
			f.issue(t, "", "", amount)
			status, _ := callRaw(t, f.router, f.roleUser(t, registry.RoleManager), "POST", _desk+"state/preview", fields{"invoiceId": f.uid})
			require.Equal(t, 200, status)
			f.run(t, "sbp/run", fields{}, 202)
			switch scenario {
			case "revoked":
				f.exec(t, "DELETE FROM auth_user_roles WHERE user_id=$1", appctx.GetUserID(f.accountant))
			case "version":
				f.call(t, "POST", _billURL+"/"+f.uid+"/unpost", nil, 200)
				f.call(t, "POST", _billURL+"/"+f.uid+"/post", nil, 200)
			}
			deps, _ := f.documentDeps(t)
			worked, err := sdktest.RunProcessing(f.db.Context(appctx.UserContext{}), f.reg, deps.PolicyEngine, "processing.invoice_payments.sbp")
			require.NoError(t, err)
			require.True(t, worked)
			require.Zero(t, f.gateway.inits)
			var n int
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM sys_trade_sbp").Scan(&n))
			require.Zero(t, n)
			f.totals(t, 0, 0, 0, 0)
		})
	}
}

func TestInvoiceManualPairingAndTenant(t *testing.T) {
	f := newBills(t)
	f.issue(t, "", "", "2400")
	n := f.state(t)["number"].(string)
	p := fields{"statement": statementFile(t, "100", "12.00", "INV:"+n), "row": 1}
	f.run(t, "settle/run", p, 200)
	f.stepSBP(t, "completed")
	require.Equal(t, "1200", f.gateway.amount)
	c := withSecurityProfile(f.accountant, nil, map[string]*security.FieldPolicy{"bank_account:read": {AllowedFields: []string{"*", "-sbp_account_id"}}})
	status, _ := callRaw(t, f.router, c, "POST", _desk+"state/preview", fields{"invoiceId": f.uid})
	require.Equal(t, 403, status)
	f.gateway.status = "CONFIRMED"
	require.Equal(t, 200, f.notify(t, true))
	f.run(t, "settle/run", fields{}, 200)
	second := fields{"statement": statementFile(t, "101", "12.00", "INV:"+n), "row": 1}
	preview := f.run(t, "settle/preview", second, 200)
	require.Equal(t, "manual", preview["data"].(fields)["rows"].([]any)[0].(fields)["status"])
	f.run(t, "settle/run", second, 400)
	second["manual"] = true
	f.run(t, "settle/run", second, 200)
	f.run(t, "settle/run", second, 200)
	f.totals(t, 2, 2400, -2400, 0)
	other := newBills(t)
	status, _ = callRaw(t, other.router, other.accountant, "POST", _desk+"state/preview", fields{"invoiceId": f.uid})
	require.Equal(t, 404, status)
	other.gateway = f.gateway
	require.Equal(t, 403, other.notify(t, true))
	other.totals(t, 0, 0, 0, 0)
}

func TestInvoiceConflictingKeysAcrossInvoices(t *testing.T) {
	f := newBills(t)
	f.issue(t, "", "", "1200")
	file := statementFile(t, "11", "12.00", "Оплата")
	settle := func(want int) { f.run(t, "settle/run", fields{"statement": file, "row": 1, "manual": true}, want) }
	settle(200)
	f.issue(t, "", "", "1200")
	settle(400)
	f.stepSBP(t, "completed")
	f.gateway.status = "CONFIRMED"
	require.Equal(t, 200, f.notify(t, true))
	f.run(t, "settle/run", fields{}, 200)
	f.issue(t, "", "", "1200")
	f.gateway.status = "NEW"
	// The emulator deliberately reuses PaymentId 12345 for a new OrderId.
	f.stepSBP(t, "failed")
	require.Equal(t, "unknown", f.state(t)["state"])
	require.Equal(t, 403, f.notify(t, true))
	f.run(t, "settle/run", fields{}, 400)
	f.totals(t, 2, 2400, -2400, 0)
}

func TestInvoicePrintAndBackdatedRepost(t *testing.T) {
	f := newBills(t)
	f.issue(t, "", "", "1200")
	path := _billURL + "/" + f.uid
	prints := f.printRouter(t)
	printInvoice := func(ctx context.Context, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		prints.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", path+"/print", nil))
		require.Equal(t, want, w.Code)
		return w.Body.String()
	}
	printed := printInvoice(f.roleUser(t, registry.RoleManager), 200)
	require.Contains(t, printed, "INV:"+f.state(t)["number"].(string))
	require.NotContains(t, printed, "qr.nspk.ru")
	for _, principal := range []context.Context{
		f.roleUser(t, content.RoleCashier),
		withSecurityProfile(f.accountant, nil, map[string]*security.FieldPolicy{"payment_invoice:read": {AllowedFields: []string{"*", "-amount"}}}),
		withSecurityProfile(f.accountant, map[string][]string{"organization": {id.New().String()}}, nil),
	} {
		require.NotContains(t, printInvoice(principal, 403), _bankNumber)
	}
	f.run(t, "settle/run", fields{"statement": statementFile(t, "43", "12.00", "INV:"+f.state(t)["number"].(string)), "row": 1}, 200)
	uid := f.state(t)["matches"].([]any)[0].(fields)["receiptId"].(string)
	receiptPath := "/document/bank-receipt/" + uid
	doc := f.call(t, "GET", receiptPath, nil, 200)
	edited := fields{"date": "2026-11-24T11:00:00Z", "amount": "1199"}
	for _, key := range []string{"number", "version", "bankAccountId", "currencyId", "counterpartyId", "organizationId", "operation"} {
		edited[key] = doc[key]
	}
	denied := f.call(t, "PUT", receiptPath+"/repost", edited, 400)
	require.Contains(t, denied["message"], "сверк")
	f.totals(t, 1, 1200, -1200, 0)
}
