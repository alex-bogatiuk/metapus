//go:build integration

package content_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/application/checkout"
	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_shift"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/retailcloud"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/retail_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _drive = "9999078900005430"

type retailStepUp struct{}

func (retailStepUp) HasFreshStepUp(_ context.Context, _, _ id.ID, _, code string, _ time.Time) (bool, error) {
	return code == "processing.retail_pos.outside", nil
}

// A journal independent of the worker and the tenant database. No network
// transport is delegated to, even for an unexpected URL.
type testTerminal struct {
	mu                                        sync.Mutex
	documents, held, debits, refunds, cancels int
	ticket, bank                              fields
	reject, loseCapture                       bool
	lose, wrongDevice, wrongDocument, noPaper bool
}

func (m *testTerminal) RoundTrip(req *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var b fields
	if req.Body != nil {
		defer req.Body.Close()
		if err := json.NewDecoder(req.Body).Decode(&b); err != nil {
			return nil, err
		}
	}
	var out fields
	login, _, ok := req.BasicAuth()
	if !ok || login == "" {
		return nil, fmt.Errorf("missing test credentials")
	}
	switch req.URL.Path {
	case "/v3/payments", "/v3/refunds":
		if req.Header.Get("Idempotence-Key") == "" {
			return nil, fmt.Errorf("missing request id")
		}
		m.bank = b
		if req.URL.Path == "/v3/payments" {
			m.held++
			b["id"] = "bank-" + strconv.Itoa(m.held)
			b["test"] = true
			b["status"] = "waiting_for_capture"
			b["payment_method"] = fields{"type": "bank_card"}
			b["paid"] = true
		} else {
			m.refunds++
			b["id"] = "refund-" + strconv.Itoa(m.refunds)
			b["status"] = "succeeded"
		}
		out = b
	case "/kkt/receipt":
		if req.Header.Get("X-Request-ID") != b["InvoiceId"] {
			return nil, fmt.Errorf("wrong receipt key")
		}
		if m.noPaper {
			return nil, io.ErrUnexpectedEOF
		}
		if m.reject {
			out = fields{"Success": true, "Model": fields{"Id": "cloud-rejected"}}
			break
		}
		m.documents++
		m.ticket = b
		if m.lose {
			return nil, io.ErrUnexpectedEOF
		}
		out = fields{"Success": true, "Model": fields{"Id": "cloud-" + strconv.Itoa(m.documents)}}
	case "/kkt/receipt/status/get":
		if m.reject {
			out = fields{"Success": true, "Model": "Error"}
			break
		}
		out = fields{"Success": true, "Model": "Processed"}
	case "/kkt/receipt/get":
		model := m.ticket["CustomerReceipt"].(fields)
		drive := _drive
		if m.wrongDevice {
			drive = "1111111111111111"
		}
		invoice := m.ticket["InvoiceId"]
		if m.wrongDocument {
			invoice = id.New().String()
		}
		sum := model["Amounts"].(fields)
		model["AdditionalData"] = fields{"Id": b["Id"], "InvoiceId": invoice, "Type": m.ticket["Type"], "OrganizationInn": m.ticket["Inn"], "DeviceNumber": "007", "FiscalNumber": drive, "DocumentNumber": strconv.Itoa(m.documents), "FiscalSign": "123456", "DateTime": "2026-01-15T12:31:23", "Amount": sum["Cash"].(float64) + sum["Electronic"].(float64)}
		out = fields{"Success": true, "Model": model}
	default:
		if !strings.HasPrefix(req.URL.Path, "/v3/payments/bank-") {
			return nil, fmt.Errorf("unexpected provider path")
		}
		if strings.HasSuffix(req.URL.Path, "/capture") {
			m.debits++
			m.bank["status"] = "succeeded"
			if m.loseCapture {
				return nil, io.ErrUnexpectedEOF
			}
		}
		if strings.HasSuffix(req.URL.Path, "/cancel") {
			m.cancels++
			m.bank["status"] = "canceled"
			m.bank["paid"] = false
		}
		out = m.bank
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw))), Header: make(http.Header)}, nil
}

type cloudFixture struct {
	*retailFixture
	terminal         *testTerminal
	cashier, manager context.Context
	shift            string
}

func newCloud(t *testing.T) *cloudFixture {
	t.Helper()
	f := newRetailFixture(t)
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("TRADE_YOOKASSA_RETURN_URL", "https://example.test/return")
	t.Setenv("TRADE_CLOUDKASSIR_TEST_ID", "test_cloudkassir")
	m := &testTerminal{}
	old := http.DefaultTransport
	http.DefaultTransport = m
	t.Cleanup(func() { http.DefaultTransport = old })
	account := func(provider integrations.Provider) id.ID {
		a := integrations.NewAccount(string(provider), string(provider))
		a.Provider = provider
		a.PendingCredentials = &integrations.Credentials{Keys: []integrations.NamedKey{{Name: "login", Value: "test_" + string(provider)}, {Name: "secret", Value: "test_secret_" + string(provider)}}}
		require.NoError(t, sdktest.NewAccountService(catalog_repo.NewIntegrationAccountRepo(), nil, retailcloud.Catalog()).Create(f.ctx, a))
		return a.ID
	}
	fiscalAccount, bank := account("cloudkassir"), account("yookassa")
	f.exec(t, "UPDATE cat_organizations SET inn='7708806062' WHERE id=$1", f.organization)
	body := fields{"code": "KKM-CLOUD", "name": "Облачная касса", "ownerId": f.organization, "currencyId": f.currency, "warehouseId": f.warehouse, "cashDeskId": f.cashDesk, "retailCustomerId": f.customer, "active": true, "fiscalAccountId": fiscalAccount, "acquiringAccountId": bank, "fiscalInn": "7708806062", "taxSystem": "1", "fiscalDrive": _drive}
	pos := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/pos-registers", body, 201)
	uid, err := id.Parse(pos["id"].(string))
	require.NoError(t, err)
	f.posRegister = uid
	f.exec(t, "UPDATE cat_items SET unmarked_retail=true WHERE id=$1", f.pads)
	user := func(role string) context.Context {
		u := *appctx.GetUser(f.roleUser(t, role))
		u.SessionID = id.New().String()
		f.exec(t, `INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES($1,$2,'fixture',false,'Имя','Фамилия')`, u.UserID, role+"@example.test")
		f.exec(t, `INSERT INTO auth_user_roles(user_id,role_id) SELECT $1,id FROM auth_roles WHERE code=$2`, u.UserID, role)
		return f.db.Context(u)
	}
	cashier, manager := user(content.RoleCashier), user(registry.RoleManager)
	shift := f.posRun(t, cashier, "open_shift", fields{"posRegisterId": f.posRegister, "cashierId": f.cashierEmp}, 200)["id"].(string)
	return &cloudFixture{f, m, cashier, manager, shift}
}
func (f *cloudFixture) stockGoods(t *testing.T) {
	b := f.documentBody(goods_receipt.Definition, "ПН-R02")
	b["goods"] = []fields{{"itemId": f.pads, "quantity": 5, "price": "500"}}
	b["postImmediately"] = true
	f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), b, 201)
}
func (f *cloudFixture) sale() fields {
	return fields{"shiftId": f.shift, "posRegisterId": f.posRegister, "intentId": id.New(), "operation": "sale", "customerId": f.customer, "goods": []fields{{"itemId": f.pads, "quantity": 1, "price": "20000"}}, "payments": []fields{{"method": "cash", "amount": "5000"}, {"method": "card", "amount": "15000"}}}
}
func (f *cloudFixture) step(t *testing.T, uid string, revision int, step string, ref string) {
	t.Helper()
	user := f.cashier
	params := fields{"receiptId": uid, "revision": revision, "step": step}
	if ref != "" {
		user = f.manager
		params["reference"] = ref
		params["reason"] = "provider"
	}
	job := f.posRun(t, user, "dispatch", params, 202)["jobId"].(string)
	deps, _ := f.documentDeps(t)
	worked, err := sdktest.RunProcessing(f.db.Context(appctx.UserContext{}), f.reg, deps.PolicyEngine, "processing.retail_pos.dispatch")
	require.NoError(t, err)
	require.True(t, worked)
	out := callDocument(t, f.router, user, "GET", "/processings/retail_pos/commands/dispatch/jobs/"+job, nil, 200)
	require.Equal(t, "completed", out["status"], out)
}
func TestRetailCloudLostResponse(t *testing.T) {
	f := newCloud(t)
	f.stockGoods(t)
	p := f.sale()
	uid := f.posRun(t, f.cashier, "checkout", p, 200)["id"].(string)
	require.Equal(t, uid, f.posRun(t, f.manager, "checkout", p, 200)["id"])
	p["description"] = "Другая корзина"
	f.posRun(t, f.manager, "checkout", p, 422)
	direct := documentPath(retail_receipt.Definition) + "/" + uid
	callDocument(t, f.router, f.manager, http.MethodPost, direct+"/post", nil, 422)
	f.posRun(t, f.cashier, "dispatch", fields{"receiptId": uid, "revision": 1, "step": "check_payment", "reference": "bank-1", "reason": "provider"}, 403)
	f.posRun(t, f.cashier, "checkout", f.sale(), 422)
	f.step(t, uid, 1, "pay", "")
	f.step(t, uid, 3, "capture", "")
	f.terminal.lose = true
	f.step(t, uid, 5, "register", "")
	require.Equal(t, 1, f.terminal.documents)
	require.Equal(t, 1, f.terminal.debits)
	require.Zero(t, f.posFundsBalance(t))
	f.posRun(t, f.cashier, "finish", fields{"receiptId": uid, "revision": 7, "step": "apply"}, 422)
	f.posRun(t, f.cashier, "close_shift", fields{"shiftId": f.shift}, 422)
	f.posPreview(t, f.cashier, "reconcile", fields{"receiptId": uid}, 403)
	f.posPreview(t, f.manager, "reconcile", fields{"receiptId": uid}, 200)
	for _, dim := range []string{"organization", "pos_register"} {
		denied := security.WithDataScope(f.manager, &security.DataScope{Dimensions: map[string][]string{dim: {id.New().String()}}})
		f.posPreview(t, denied, "reconcile", fields{"receiptId": uid}, 404)
	}
	shiftPath := documentPath(retail_shift.Definition) + "/" + f.shift
	replacement := id.New()
	f.exec(t, "INSERT INTO cat_employees(id,code,name) VALUES ($1,'C2','Кассир Смирнова')", replacement)
	change := callDocument(t, f.router, f.manager, http.MethodGet, shiftPath, nil, 200)
	edit := fields{"version": change["version"], "date": change["date"], "number": change["number"], "posRegisterId": f.posRegister, "cashierId": replacement, "status": "open"}
	callDocument(t, f.router, f.manager, http.MethodPut, shiftPath+"/repost", edit, 422)
	f.terminal.wrongDevice = true
	f.step(t, uid, 7, "check_receipt", "cloud-1")
	f.terminal.wrongDevice = false
	f.terminal.wrongDocument = true
	f.step(t, uid, 9, "check_receipt", "cloud-1")
	f.terminal.wrongDocument = false
	f.step(t, uid, 11, "check_receipt", "cloud-1")
	require.Zero(t, f.posFundsBalance(t))
	for range 2 {
		f.posRun(t, f.manager, "finish", fields{"receiptId": uid, "revision": 13, "step": "apply"}, 200)
	}
	require.EqualValues(t, 5000, f.posFundsBalance(t))
	require.EqualValues(t, 4*types.QuantityScale, f.stockBalance(t, f.pads))
	require.Equal(t, 1, f.terminal.documents)
	callDocument(t, f.router, f.manager, http.MethodPut, shiftPath+"/repost", edit, 200)
	f.posPreview(t, f.cashier, "state", fields{"posRegisterId": f.posRegister, "originalReceiptId": uid}, 200)
	path := documentPath(retail_receipt.Definition) + "/" + uid
	for _, op := range []string{"/post", "/unpost"} {
		st, _ := callRaw(t, f.router, f.manager, "POST", path+op, nil)
		require.NotEqual(t, 200, st)
	}
	p = f.sale()
	p["operation"] = "return"
	p["originalReceiptId"] = uid
	rid := f.posRun(t, f.cashier, "checkout", p, 200)["id"].(string)
	f.terminal.lose = false
	f.step(t, rid, 1, "pay", "")
	f.step(t, rid, 3, "register", "")
	f.step(t, rid, 5, "check_receipt", "")
	f.posRun(t, f.cashier, "finish", fields{"receiptId": rid, "revision": 7, "step": "apply"}, 200)
	p["intentId"] = id.New()
	f.posRun(t, f.cashier, "checkout", p, 422)
	require.Zero(t, f.posFundsBalance(t))
	require.EqualValues(t, 5*types.QuantityScale, f.stockBalance(t, f.pads))
	require.Equal(t, 2, f.terminal.documents)
	require.Equal(t, 1, f.terminal.refunds)
	f.posRun(t, f.cashier, "close_shift", fields{"shiftId": f.shift}, 200)
}

func TestRetailCloudOutsideAndCancellation(t *testing.T) {
	f := newCloud(t)
	f.stockGoods(t)
	p := f.sale()
	p["payments"] = []fields{{"method": "cash", "amount": "20000"}}
	p["drive"], p["device"], p["fd"], p["sign"], p["fiscalDate"], p["reason"] = _drive, "007", "9", "98765", time.Now().UTC().Format(time.RFC3339), "outside"
	f.posRun(t, f.cashier, "outside", p, 403)
	uid := f.posRun(t, f.manager, "outside", p, 200)["id"]
	require.NotEmpty(t, uid)
	p["intentId"] = id.New()
	f.posRun(t, f.manager, "outside", p, 422)
	require.EqualValues(t, 20000, f.posFundsBalance(t))
	require.Zero(t, f.terminal.documents)
	uid = f.posRun(t, f.cashier, "checkout", f.sale(), 200)["id"]
	f.step(t, uid.(string), 1, "pay", "")
	f.step(t, uid.(string), 3, "cancel", "")
	f.posRun(t, f.cashier, "finish", fields{"receiptId": uid, "revision": 5, "step": "void"}, 200)
	require.Equal(t, 1, f.terminal.cancels)
	require.Zero(t, f.terminal.debits)
	require.Zero(t, f.terminal.documents)
	f.posRun(t, f.cashier, "close_shift", fields{"shiftId": f.shift}, 200)
}
func TestRetailCloudWorkOrder(t *testing.T) {
	f := newCloud(t)
	wo := f.closedRetailOrder(t)
	p := fields{"operation": "work_order_payment", "workOrderId": wo, "intentId": id.New(), "shiftId": f.shift, "posRegisterId": f.posRegister, "payments": []fields{{"method": "card", "amount": "600000"}, {"method": "cash", "amount": "400000"}}}
	check := func(debt string, cash int) {
		t.Helper()
		rows := reportItems(t, callReport(t, f.router, f.ctx, http.MethodPost, "/reports/"+content.WorkOrdersReport, fields{"select": []string{"work_order_id.number", "paid", "debt"}}, 200))
		require.Len(t, rows, 1)
		require.Equal(t, debt, rows[0]["debt"])
		require.EqualValues(t, cash, f.posFundsBalance(t))
		require.EqualValues(t, 3*types.QuantityScale, f.stockBalance(t, f.pads))
		var total int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT SUM(revenue + vat_amount) FROM reg_sales_movements").Scan(&total))
		require.Equal(t, 1000000, total)
	}
	uid := f.posRun(t, f.cashier, "checkout", p, 200)["id"].(string)
	f.step(t, uid, 1, "pay", "")
	f.step(t, uid, 3, "capture", "")
	f.step(t, uid, 5, "register", "")
	f.step(t, uid, 7, "check_receipt", "")
	check("1000000", 0)
	f.call(t, http.MethodPost, documentPath(work_order.Definition)+"/"+wo+"/unpost", nil, 400)
	m := &moneyFixture{stockFixture: f.stockFixture, router: f.router, cash: f.cashDesk}
	m.bank = m.account(t, true, f.organization, f.currency)
	for _, kind := range []string{"cash-receipt", "bank-receipt"} {
		b := m.body(kind, "customer_payment", 10000)
		b["organizationId"] = f.organization
		b["basis"], b["postImmediately"] = fields{"refType": "WorkOrder", "refId": wo}, true
		refused := m.call(t, http.MethodPost, "/document/"+kind, b, 422)
		require.Equal(t, "TRADE_RETAIL_RECONCILE", refused["code"])
	}
	check("1000000", 0)
	f.posRun(t, f.cashier, "finish", fields{"receiptId": uid, "revision": 9, "step": "apply"}, 200)
	check("0", 400000)
	p["intentId"] = id.New()
	f.posRun(t, f.cashier, "checkout", p, 422)
	p["operation"] = "work_order_refund"
	p["originalReceiptId"] = uid
	p["payments"] = []fields{{"method": "card", "amount": "600001"}}
	f.posRun(t, f.cashier, "checkout", p, 400)
	p["payments"] = []fields{{"method": "card", "amount": "600000"}, {"method": "cash", "amount": "400000"}}
	rid := f.posRun(t, f.cashier, "checkout", p, 200)["id"].(string)
	f.step(t, rid, 1, "pay", "")
	f.step(t, rid, 3, "register", "")
	f.step(t, rid, 5, "check_receipt", "")
	f.posRun(t, f.cashier, "finish", fields{"receiptId": rid, "revision": 7, "step": "apply"}, 200)
	check("1000000", 0)
	require.Equal(t, 2, f.terminal.documents)
	require.Equal(t, 1, f.terminal.debits)
	require.Equal(t, 1, f.terminal.refunds)
	f.posRun(t, f.cashier, "close_shift", fields{"shiftId": f.shift}, 200)
}

func TestRetailCloudParallelAndPaper(t *testing.T) {
	f := newCloud(t)
	f.stockGoods(t)
	p := f.sale()
	p["payments"] = []fields{{"method": "cash", "amount": "20000"}}
	p["goods"] = []fields{{"itemId": f.oil, "quantity": 1, "price": "20000"}}
	f.posRun(t, f.cashier, "checkout", p, 400)
	p["goods"] = f.sale()["goods"]
	results := make(chan string, 2)
	for _, user := range []context.Context{f.cashier, f.manager} {
		go func() {
			defer func() {
				if recover() != nil {
					results <- ""
				}
			}()
			st, out := callRaw(t, f.router, user, "POST", "/processings/retail_pos/commands/checkout/run", p)
			if st != 200 {
				results <- ""
				return
			}
			results <- out["result"].(fields)["data"].(fields)["id"].(string)
		}()
	}
	uid := <-results
	require.Equal(t, uid, <-results)
	require.NotEmpty(t, uid)
	f.terminal.noPaper = true
	f.step(t, uid, 1, "register", "")
	f.posRun(t, f.cashier, "finish", fields{"receiptId": uid, "revision": 3, "step": "void"}, 422)
	f.posRun(t, f.cashier, "close_shift", fields{"shiftId": f.shift}, 422)
	f.setRetailOption(t, false, 422)
	require.Zero(t, f.posFundsBalance(t))
	require.Zero(t, f.terminal.documents)
}

func TestRetailCloudRefusalAndBankRecovery(t *testing.T) {
	f := newCloud(t)
	f.stockGoods(t)
	p := f.sale()
	p["payments"] = []fields{{"method": "card", "amount": "20000"}}
	uid := f.posRun(t, f.cashier, "checkout", p, 200)["id"].(string)
	f.step(t, uid, 1, "pay", "")
	f.terminal.loseCapture = true
	f.step(t, uid, 3, "capture", "")
	f.posRun(t, f.manager, "finish", fields{"receiptId": uid, "revision": 5, "step": "void"}, 422)
	f.step(t, uid, 5, "check_payment", "")
	f.terminal.reject = true
	f.step(t, uid, 7, "register", "")
	f.step(t, uid, 9, "check_receipt", "")
	again := fields{"receiptId": uid, "step": "retry_receipt", "revision": 11}
	f.posRun(t, f.cashier, "finish", again, 403)
	f.posRun(t, f.manager, "finish", again, 200)
	f.terminal.reject = false
	f.step(t, uid, 12, "register", "")
	f.step(t, uid, 14, "check_receipt", "")
	require.Equal(t, uid+"-1", f.terminal.ticket["InvoiceId"])
	state := f.posPreview(t, f.cashier, "state", fields{"posRegisterId": f.posRegister}, 200)
	require.Contains(t, fmt.Sprint(state), "settlements")
	f.posRun(t, f.cashier, "finish", fields{"receiptId": uid, "step": "apply", "revision": 16}, 200)
	require.Equal(t, 1, f.terminal.debits)
	require.Equal(t, 1, f.terminal.documents)
	require.Zero(t, f.posFundsBalance(t))
	f.posRun(t, f.cashier, "close_shift", fields{"shiftId": f.shift}, 200)
	rows := reportItems(t, callReport(t, f.router, f.manager, http.MethodPost, "/reports/"+content.RetailSalesReport, fields{"select": []string{"fiscal_count", "pending_count", "confirmed_card"}}, 200))
	require.Len(t, rows, 1)
	require.Equal(t, "20000", rows[0]["confirmed_card"])
	require.Equal(t, "1", fmt.Sprint(rows[0]["fiscal_count"]))
	require.Equal(t, "0", fmt.Sprint(rows[0]["pending_count"]))
}

func TestRetailCloudTenantAndPreflight(t *testing.T) {
	first := newCloud(t)
	first.stockGoods(t)
	p := first.sale()
	uid := first.posRun(t, first.cashier, "checkout", p, 200)["id"].(string)
	t.Setenv("TRADE_YOOKASSA_RETURN_URL", "")
	first.posRun(t, first.cashier, "dispatch", fields{"receiptId": uid, "revision": 1, "step": "pay"}, 202)
	deps, _ := first.documentDeps(t)
	worked, err := sdktest.RunProcessing(first.db.Context(appctx.UserContext{}), first.reg, deps.PolicyEngine, "processing.retail_pos.dispatch")
	require.NoError(t, err)
	require.True(t, worked)
	require.Zero(t, first.terminal.held)
	first.posRun(t, first.cashier, "finish", fields{"receiptId": uid, "revision": 1, "step": "void"}, 200)
	second := newCloud(t)
	second.stockGoods(t)
	second.posPreview(t, second.manager, "reconcile", fields{"receiptId": uid}, 404)
	other := second.sale()
	other["intentId"] = p["intentId"]
	require.NotEqual(t, uid, second.posRun(t, second.cashier, "checkout", other, 200)["id"])
}

// Simulate the worker losing its database session after the provider committed.
// The failure rolls back only the second transaction.
type brokenSession struct{ retail_repo.Reader }

var errSessionLost = errors.New("test session interrupted")

func (s brokenSession) Save(ctx context.Context, i fiscal.Intent, action, hash string) error {
	if err := s.Reader.Save(ctx, i, action, hash); err != nil {
		return err
	}
	if action == "result_register" {
		return errSessionLost
	}
	return nil
}

func TestRetailCloudTwoWorkersAndInterruptedCommit(t *testing.T) {
	f := newCloud(t)
	f.stockGoods(t)
	p := f.sale()
	p["payments"] = []fields{{"method": "cash", "amount": "20000"}}
	uid := f.posRun(t, f.cashier, "checkout", p, 200)["id"].(string)
	receipt, err := id.Parse(uid)
	require.NoError(t, err)
	launch := make(chan struct{})
	result := make(chan error, 2)
	for range 2 {
		go func() {
			service := checkout.Service{Store: brokenSession{}, Authorize: func(_ context.Context, i fiscal.Intent) error {
				if i.Receipt != receipt || i.Register != f.posRegister {
					return fiscal.Blocked()
				}
				return nil
			}, Connect: retailcloud.Connect}
			<-launch
			result <- service.Run(f.cashier, receipt, 1, fiscal.Register, "")
		}()
	}
	close(launch)
	a, b := <-result, <-result
	require.Error(t, a)
	require.Error(t, b)
	require.NotEqual(t, errors.Is(a, errSessionLost), errors.Is(b, errSessionLost))
	require.Equal(t, 1, f.terminal.documents)
	require.Zero(t, f.posFundsBalance(t))
	f.posRun(t, f.manager, "finish", fields{"receiptId": uid, "revision": 2, "step": "retry_receipt"}, 422)
	f.step(t, uid, 2, "check_receipt", "cloud-1")
	f.posRun(t, f.cashier, "finish", fields{"receiptId": uid, "revision": 4, "step": "apply"}, 200)
	require.EqualValues(t, 20000, f.posFundsBalance(t))
	require.Equal(t, 1, f.terminal.documents)
}
