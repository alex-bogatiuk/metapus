//go:build integration

package content_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/tax_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/tax_invoice"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/edo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/retailcloud"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const _closingDesk = "/processings/closing_documents/commands/"

type closingFixture struct {
	*retailFixture
	accountant context.Context
	manager    context.Context
	customer   id.ID
	payer      id.ID
	orgB       id.ID
	service    id.ID
	work       id.ID
	vat22      id.ID
	vat10      id.ID
	vat0       id.ID
	vatExempt  id.ID
	edoAccount id.ID
	edoStand   string
}

func newClosingFixture(t *testing.T) *closingFixture {
	t.Helper()
	r := newRetailFixture(t)
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")

	makeUser := func(email, role string) context.Context {
		u := *appctx.GetUser(r.roleUser(t, role))
		u.SessionID = id.New().String()
		r.exec(t, `INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES($1,$2,'fixture',false,'Тест',$3)`, u.UserID, email, role)
		r.exec(t, `INSERT INTO auth_user_roles(user_id,role_id) SELECT $1,id FROM auth_roles WHERE code=$2`, u.UserID, role)
		return r.db.Context(u)
	}
	accountant := makeUser("acc.r04@example.test", registry.RoleAccountant)
	manager := makeUser("mgr.r04@example.test", registry.RoleManager)

	// Currency base + OKV 643
	r.exec(t, `UPDATE cat_currencies SET is_base = TRUE, iso_numeric_code = '643', name = 'Российский рубль' WHERE id = $1`, r.currency)

	// Complete requisites on primary organization
	r.exec(t, `UPDATE cat_organizations
		SET full_name = 'ООО «Метапус Торговля»', inn = '7701234567', kpp = '770101001', ogrn = '1157746000001',
		    legal_address = '125009, г. Москва, ул. Тверская, д. 10', director = 'Иванов И.И.', accountant = 'Петрова А.С.', vat_payer = TRUE
		WHERE id = $1`, r.organization)

	orgB := id.New()
	r.exec(t, `INSERT INTO cat_organizations(id, code, name, full_name, inn, kpp, legal_address, vat_payer)
		VALUES ($1, 'ORG-B', 'Организация Б', 'ООО «Организация Б»', '7709998877', '770901001', 'г. Казань, ул. Баумана, д. 1', TRUE)`, orgB)

	customer := id.New()
	r.exec(t, `INSERT INTO cat_counterparties(id, code, name, full_name, type, legal_form, inn, kpp, legal_address)
		VALUES ($1, 'CUST-1', 'ООО «Покупатель»', 'Общество с ограниченной ответственностью «Покупатель»', 'customer', 'company', '7801234568', '780101001', '191025, г. Санкт-Петербург, Невский пр., д. 55')`, customer)

	payer := id.New()
	r.exec(t, `INSERT INTO cat_counterparties(id, code, name, full_name, type, legal_form, inn, kpp, legal_address)
		VALUES ($1, 'PAY-1', 'ООО «Плательщик»', 'Общество с ограниченной ответственностью «Плательщик»', 'customer', 'company', '5001234569', '500101001', '141000, г. Мытищи, ул. Мира, д. 12')`, payer)

	serviceItem := id.New()
	r.exec(t, `INSERT INTO cat_items(id, code, name, kind, unit, okei_code) VALUES ($1, 'SRV-1', 'Диагностика подвески', 'service', 'усл.', '876')`, serviceItem)
	workItem := id.New()
	r.exec(t, `INSERT INTO cat_items(id, code, name, kind, unit, okei_code) VALUES ($1, 'WRK-1', 'Замена масла и фильтра', 'work', 'н/ч', '356')`, workItem)

	var vat22, vat10, vat0, vatExempt id.ID
	require.NoError(t, r.db.Pool.QueryRow(r.ctx, `SELECT id FROM cat_vat_rates WHERE percent = 220000 AND NOT exempt LIMIT 1`).Scan(&vat22))
	require.NoError(t, r.db.Pool.QueryRow(r.ctx, `SELECT id FROM cat_vat_rates WHERE percent = 100000 AND NOT exempt LIMIT 1`).Scan(&vat10))
	require.NoError(t, r.db.Pool.QueryRow(r.ctx, `SELECT id FROM cat_vat_rates WHERE percent = 0 AND NOT exempt LIMIT 1`).Scan(&vat0))
	require.NoError(t, r.db.Pool.QueryRow(r.ctx, `SELECT id FROM cat_vat_rates WHERE exempt LIMIT 1`).Scan(&vatExempt))

	stand := "r04-it-" + id.Compact(id.New())
	edo.DefaultEmulator(stand).Reset()

	acc := integrations.NewAccount("edo_emu", "Эмулятор ЭДО")
	acc.Provider = edo.ProviderEmulator
	acc.PendingCredentials = &integrations.Credentials{Keys: []integrations.NamedKey{
		{Name: "login", Value: stand},
		{Name: "secret", Value: "test-secret"},
	}}
	require.NoError(t, sdktest.NewAccountService(catalog_repo.NewIntegrationAccountRepo(), nil, retailcloud.Catalog()).Create(r.ctx, acc))

	r.exec(t, `INSERT INTO cat_organizations__trade(id, edo_account_id, edo_participant_id, default_closing_function, auto_issue_on_work_order_close)
		VALUES ($1, $2, '2BM-7701234567-770101001-0001', 'upd_1', FALSE)
		ON CONFLICT (id) DO UPDATE SET edo_account_id = EXCLUDED.edo_account_id, edo_participant_id = EXCLUDED.edo_participant_id`,
		r.organization, acc.ID)
	r.exec(t, `INSERT INTO cat_counterparties__trade(id, edo_participant_id) VALUES ($1, '2BM-7801234568-780101001-0001')
		ON CONFLICT (id) DO UPDATE SET edo_participant_id = EXCLUDED.edo_participant_id`, customer)
	r.exec(t, `INSERT INTO cat_counterparties__trade(id, edo_participant_id) VALUES ($1, '2BM-5001234569-500101001-0001')
		ON CONFLICT (id) DO UPDATE SET edo_participant_id = EXCLUDED.edo_participant_id`, payer)

	// Stock initial oil and pads so GoodsIssue / WorkOrder can ship freely.
	receipt := r.documentBody(goods_receipt.Definition, "ПН-R04-1")
	receipt["organizationId"], receipt["postImmediately"] = r.organization, true
	receipt["goods"] = []fields{
		{"itemId": r.oil, "quantity": 100, "price": "50000", "amount": "5000000"},
		{"itemId": r.pads, "quantity": 100, "price": "30000", "amount": "3000000"},
	}
	callDocument(t, r.router, r.ctx, http.MethodPost, documentPath(goods_receipt.Definition), receipt, http.StatusCreated)

	return &closingFixture{
		retailFixture: r,
		accountant:    accountant,
		manager:       manager,
		customer:      customer,
		payer:         payer,
		orgB:          orgB,
		service:       serviceItem,
		work:          workItem,
		vat22:         vat22,
		vat10:         vat10,
		vat0:          vat0,
		vatExempt:     vatExempt,
		edoAccount:    acc.ID,
		edoStand:      stand,
	}
}

func (f *closingFixture) cmd(t *testing.T, actor context.Context, cmd string, body fields, wantStatus int) fields {
	t.Helper()
	status, res := callRaw(t, f.router, actor, http.MethodPost, _closingDesk+cmd, body)
	require.Equal(t, wantStatus, status, "cmd=%s body=%v", cmd, res)
	return res
}

func (f *closingFixture) countRows(t *testing.T, table string) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM "+table).Scan(&n))
	return n
}

func (f *closingFixture) runEDOWorker(t *testing.T, command string) {
	t.Helper()
	deps, _ := f.documentDeps(t)
	worked, err := sdktest.RunProcessing(f.db.Context(appctx.UserContext{}), f.reg, deps.PolicyEngine, "processing.closing_documents."+command)
	require.NoError(t, err)
	require.True(t, worked)
}

func TestClosingDocuments_EndToEndReproducibilityRevisionsAndSupplierGuard(t *testing.T) {
	f := newClosingFixture(t)

	// Create mixed GoodsIssue (goods + service + work, fractional qty, multiple VAT rates, separate payer).
	giBody := f.documentBody(goods_issue.Definition, "РН-R04-001")
	giBody["organizationId"] = f.organization
	giBody["customerId"] = f.customer
	giBody["payerId"] = f.payer
	giBody["vatMode"] = "included"
	giBody["postImmediately"] = true
	giBody["goods"] = []fields{
		{"itemId": f.oil, "quantity": 1.5, "price": "244000", "amount": "366000", "vatRateId": f.vat22},
		{"itemId": f.service, "quantity": 2, "price": "110000", "amount": "220000", "vatRateId": f.vat10},
		{"itemId": f.work, "quantity": 1, "price": "100000", "amount": "100000", "vatRateId": f.vatExempt},
	}
	gi := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(goods_issue.Definition), giBody, http.StatusCreated)
	giID := gi["id"].(string)

	salesBefore := f.countRows(t, "reg_sales_movements")
	stockBefore := f.countRows(t, "reg_stock_movements")
	settBefore := f.countRows(t, "reg_customer_settlements_movements")

	// Missing requisites check: temporarily clear seller INN -> issue fails with CodeRequisitesMissing.
	f.exec(t, `UPDATE cat_organizations SET inn = NULL WHERE id = $1`, f.organization)
	errRes := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "GoodsIssue", "basisId": giID, "docFunction": "upd_1"}, http.StatusUnprocessableEntity)
	require.Equal(t, closing.CodeRequisitesMissing, errRes["code"])
	f.exec(t, `UPDATE cat_organizations SET inn = '7701234567' WHERE id = $1`, f.organization)

	// Issue UPD-1 with line 5b advance invoice reference.
	issued := f.cmd(t, f.manager, "issue/run", fields{
		"basisType":         "GoodsIssue",
		"basisId":           giID,
		"docFunction":       "upd_1",
		"advanceInvoiceRef": "№ АСФ-12 от 20.11.2026",
	}, http.StatusOK)
	data := issued["result"].(fields)["data"].(fields)
	invID := data["id"].(string)
	require.Equal(t, false, data["alreadyExisted"])

	// Zero duplicate accounting/stock/settlement movements!
	require.Equal(t, salesBefore, f.countRows(t, "reg_sales_movements"))
	require.Equal(t, stockBefore, f.countRows(t, "reg_stock_movements"))
	require.Equal(t, settBefore, f.countRows(t, "reg_customer_settlements_movements"))

	// Idempotent re-issue returns the same document without creating a second one.
	again := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "GoodsIssue", "basisId": giID}, http.StatusOK)
	againData := again["result"].(fields)["data"].(fields)
	require.Equal(t, invID, againData["id"])
	require.Equal(t, true, againData["alreadyExisted"])
	require.Equal(t, 1, f.countRows(t, "doc_tax_invoices"))

	// Reproducibility: mutate organization name, payer address and item name AFTER rev #0 issuance!
	f.exec(t, `UPDATE cat_organizations SET full_name = 'ООО «НОВОЕ НАЗВАНИЕ ПОСЛЕ ВЫПУСКА»' WHERE id = $1`, f.organization)
	f.exec(t, `UPDATE cat_counterparties SET legal_address = 'Новый адрес после выпуска' WHERE id = $1`, f.payer)
	f.exec(t, `UPDATE cat_items SET name = 'Новое название товара' WHERE id = $1`, f.oil)

	// Reprinting revision #0 preserves original snapshot verbatim!
	rev0Print := f.cmd(t, f.accountant, "print_revision/preview", fields{
		"docKind": "tax_invoice", "documentId": invID, "revisionNo": 0, "printVariant": "upd",
	}, http.StatusOK)
	page0 := rev0Print["page"].(string)
	require.Contains(t, page0, "ООО «Метапус Торговля»")
	require.Contains(t, page0, "№ АСФ-12 от 20.11.2026")
	require.NotContains(t, page0, "НОВОЕ НАЗВАНИЕ ПОСЛЕ ВЫПУСКА")

	// Formal correction (rev #1) captures updated requisites while rev #0 remains untouched.
	rev1Res := f.cmd(t, f.accountant, "revise/run", fields{
		"docKind":          "tax_invoice",
		"documentId":       invID,
		"correctionReason": "Обновление наименования продавца и адреса плательщика",
	}, http.StatusOK)
	require.Equal(t, float64(1), rev1Res["result"].(fields)["data"].(fields)["revisionNo"])
	require.Equal(t, 2, f.countRows(t, "sys_trade_tax_revisions"))

	rev1Print := f.cmd(t, f.accountant, "print_revision/preview", fields{
		"docKind": "tax_invoice", "documentId": invID, "revisionNo": 1, "printVariant": "upd",
	}, http.StatusOK)
	page1 := rev1Print["page"].(string)
	require.Contains(t, page1, "ООО «НОВОЕ НАЗВАНИЕ ПОСЛЕ ВЫПУСКА»")
	require.Contains(t, page1, "Исправление № 1")

	// Revision #0 STILL reprints the original snapshot!
	rev0Again := f.cmd(t, f.accountant, "print_revision/preview", fields{
		"docKind": "tax_invoice", "documentId": invID, "revisionNo": 0, "printVariant": "sf",
	}, http.StatusOK)
	require.Contains(t, rev0Again["page"].(string), "ООО «Метапус Торговля»")

	// Print pack bundles UPD + GoodsIssue.
	packRes := f.cmd(t, f.accountant, "print_revision/preview", fields{
		"docKind": "tax_invoice", "documentId": invID, "revisionNo": 1, "printVariant": "pack",
	}, http.StatusOK)
	require.Contains(t, packRes["page"].(string), "Расходная накладная")
	require.Contains(t, packRes["page"].(string), "Универсальный передаточный документ")

	// Download & XSD-validate XML for BOTH rev #0 and rev #1 via xmllint.
	for _, rn := range []int{0, 1} {
		xmlRes := f.cmd(t, f.accountant, "download_xml/preview", fields{
			"docKind": "tax_invoice", "documentId": invID, "revisionNo": rn,
		}, http.StatusOK)
		xmlData := xmlRes["data"].(fields)
		rawXML, err := base64.StdEncoding.DecodeString(xmlData["xmlBase64"].(string))
		require.NoError(t, err)
		require.NoError(t, edo.ValidateXML(f.ctx, closing.FormatUPD503, rawXML, true))
	}

	// Issued TaxInvoice cannot be unposted or marked for deletion directly.
	unpostStatus, _ := callRaw(t, f.router, f.accountant, http.MethodPost, documentPath(tax_invoice.Definition)+"/"+invID+"/unpost", nil)
	require.Equal(t, http.StatusUnprocessableEntity, unpostStatus)

	// Supplier-owned documents cannot produce outgoing tax invoices.
	var grID string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT id::text FROM doc_goods_receipts LIMIT 1`).Scan(&grID))
	supErr := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "GoodsReceipt", "basisId": grID}, http.StatusUnprocessableEntity)
	require.Equal(t, closing.CodeSupplierOwned, supErr["code"])
}

func TestClosingDocuments_WorkOrderRecloseAndConcurrentIssue(t *testing.T) {
	f := newClosingFixture(t)
	// Enable work_orders & auto_issue_on_work_order_close
	f.exec(t, `UPDATE cat_organizations__trade SET auto_issue_on_work_order_close = TRUE WHERE id = $1`, f.organization)
	optStatus, _ := callRaw(t, f.router, f.ctx, http.MethodPut, "/options/work_orders", fields{"enabled": true})
	require.Equal(t, http.StatusOK, optStatus)

	emp := id.New()
	f.exec(t, `INSERT INTO cat_employees(id, code, name) VALUES ($1, 'EMP-R04', 'Мастер Петров')`, emp)

	woBody := f.documentBody(work_order.Definition, "ЗН-R04-001")
	woBody["organizationId"] = f.organization
	woBody["customerId"] = f.customer
	woBody["payerId"] = f.payer
	woBody["vatMode"] = "included"
	woBody["stateId"] = workInProgress
	woBody["postImmediately"] = true
	woBody["works"] = []fields{{"itemId": f.work, "workCode": 1, "quantity": 1, "price": "366000", "vatRateId": f.vat22}}
	woBody["goods"] = []fields{{"itemId": f.pads, "quantity": 1, "price": "122000", "vatRateId": f.vat22}}
	woBody["materials"] = []fields{{"itemId": f.oil, "workCode": 1, "quantity": 2}} // included in work price!
	woBody["performers"] = []fields{{"employeeId": emp, "workCode": 1, "share": 100}}

	wo := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(work_order.Definition), woBody, http.StatusCreated)
	woID := wo["id"].(string)
	woURL := documentPath(work_order.Definition) + "/" + woID

	// Move to completed -> closed (auto-issues TaxInvoice!)
	delete(woBody, "postImmediately")
	woBody["works"].([]fields)[0]["lineId"] = wo["works"].([]any)[0].(fields)["lineId"]
	woBody["version"], woBody["stateId"] = wo["version"], workCompleted
	wo = callDocument(t, f.router, f.manager, http.MethodPut, woURL+"/repost", woBody, http.StatusOK)
	require.Equal(t, 0, f.countRows(t, "doc_tax_invoices"), "not issued before closing")

	woBody["version"], woBody["stateId"] = wo["version"], workClosed
	wo = callDocument(t, f.router, f.manager, http.MethodPut, woURL+"/repost", woBody, http.StatusOK)
	require.Equal(t, 1, f.countRows(t, "doc_tax_invoices"), "auto-issued once on work order close")

	// Check billed total matches Works (3660) + Goods (1220) = 4880, excluding included materials!
	stateRes := f.cmd(t, f.accountant, "state/preview", fields{"basisType": "WorkOrder", "basisId": woID}, http.StatusOK)["data"].(fields)
	ex := stateRes["existing"].(fields)
	require.Equal(t, "488000", ex["totalAmount"])
	require.Equal(t, false, stateRes["sourceChanged"])

	// Repeated re-posting / re-closing of unchanged work order creates NO second set!
	callDocument(t, f.router, f.ctx, http.MethodPost, woURL+"/post", nil, http.StatusOK)
	require.Equal(t, 1, f.countRows(t, "doc_tax_invoices"))

	// Reopen (admin) -> change work price -> complete -> re-close: still 1 TaxInvoice, sourceChanged=true!
	wo = callDocument(t, f.router, f.ctx, http.MethodGet, woURL, nil, http.StatusOK)
	woBody["version"], woBody["stateId"] = wo["version"], workInProgress
	wo = callDocument(t, f.router, f.ctx, http.MethodPut, woURL+"/repost", woBody, http.StatusOK)
	woBody["works"].([]fields)[0]["price"] = "488000"
	woBody["version"], woBody["stateId"] = wo["version"], workCompleted
	wo = callDocument(t, f.router, f.ctx, http.MethodPut, woURL+"/repost", woBody, http.StatusOK)
	woBody["version"], woBody["stateId"] = wo["version"], workClosed
	_ = callDocument(t, f.router, f.ctx, http.MethodPut, woURL+"/repost", woBody, http.StatusOK)
	require.Equal(t, 1, f.countRows(t, "doc_tax_invoices"), "re-closing modified work order must NOT create a duplicate set")

	stateAfter := f.cmd(t, f.accountant, "state/preview", fields{"basisType": "WorkOrder", "basisId": woID}, http.StatusOK)["data"].(fields)
	require.Equal(t, true, stateAfter["sourceChanged"])

	// Concurrent issuance by two users on a fresh GoodsIssue -> exactly 1 TaxInvoice created!
	giBody := f.documentBody(goods_issue.Definition, "РН-R04-RACE")
	giBody["organizationId"], giBody["customerId"], giBody["vatMode"], giBody["postImmediately"] = f.organization, f.customer, "included", true
	giBody["goods"] = []fields{{"itemId": f.oil, "quantity": 2, "price": "122000", "amount": "244000", "vatRateId": f.vat22}}
	gi := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(goods_issue.Definition), giBody, http.StatusCreated)
	raceGIID := gi["id"].(string)

	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]string, 2)
	actors := []context.Context{f.manager, f.accountant}
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			res := f.cmd(t, actors[idx], "issue/run", fields{"basisType": "GoodsIssue", "basisId": raceGIID, "docFunction": "upd_1"}, http.StatusOK)
			ids[idx] = res["result"].(fields)["data"].(fields)["id"].(string)
		}(i)
	}
	close(start)
	wg.Wait()
	require.Equal(t, ids[0], ids[1], "both concurrent callers must converge on the exact same TaxInvoice")
	var cnt int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM doc_tax_invoices WHERE basis_id = $1`, raceGIID).Scan(&cnt))
	require.Equal(t, 1, cnt)
}

func TestClosingDocuments_S01ReturnsAndSequentialCorrections(t *testing.T) {
	f := newClosingFixture(t)
	day1 := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	// Original GoodsIssue with 5 units of oil @ 1220 (22% VAT)
	giBody := f.documentBody(goods_issue.Definition, "РН-R04-S01")
	giBody["date"] = day1.Format(time.RFC3339)
	giBody["organizationId"], giBody["customerId"], giBody["vatMode"], giBody["postImmediately"] = f.organization, f.customer, "included", true
	giBody["goods"] = []fields{{"itemId": f.oil, "quantity": 5, "price": "122000", "amount": "610000", "vatRateId": f.vat22}}
	gi := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(goods_issue.Definition), giBody, http.StatusCreated)
	giID := gi["id"].(string)

	// Issue primary UPD-1
	primary := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "GoodsIssue", "basisId": giID, "docFunction": "upd_1"}, http.StatusOK)
	primaryID := primary["result"].(fields)["data"].(fields)["id"].(string)

	// 1) Partial SalesReturn of 2 units (5 -> 3)
	srBody := fields{
		"date": day1.Add(24 * time.Hour).Format(time.RFC3339), "number": "ВП-R04-1", "goodsIssueId": giID, "postImmediately": true,
		"goods": []fields{{"sourceLine": 1, "itemId": f.oil, "quantity": 2}},
	}
	sr := callDocument(t, f.router, f.accountant, http.MethodPost, documentPath(sales_return.Definition), srBody, http.StatusCreated)
	srID := sr["id"].(string)

	salesBefore := f.countRows(t, "reg_sales_movements")
	ukd1 := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "SalesReturn", "basisId": srID, "docFunction": "ukd_1"}, http.StatusOK)
	ukd1ID := ukd1["result"].(fields)["data"].(fields)["id"].(string)
	require.Equal(t, salesBefore, f.countRows(t, "reg_sales_movements"), "UKD must not duplicate sales movements")

	// Validate generated XML 5.02 against XSD via xmllint
	xml1 := f.cmd(t, f.accountant, "download_xml/preview", fields{"docKind": "tax_correction", "documentId": ukd1ID}, http.StatusOK)["data"].(fields)
	raw1, err := base64.StdEncoding.DecodeString(xml1["xmlBase64"].(string))
	require.NoError(t, err)
	require.NoError(t, edo.ValidateXML(f.ctx, closing.FormatUKD502, raw1, true))

	// 2) Sequential SalesCorrection changing price (1220 -> 1500) and VAT rate (22% -> 10%) on remaining 3 units!
	scBody := fields{
		"date": day1.Add(48 * time.Hour).Format(time.RFC3339), "number": "КР-R04-1", "goodsIssueId": giID, "postImmediately": true,
		"goods": []fields{{"sourceLine": 1, "itemId": f.oil, "quantity": 3, "price": "165000", "amount": "495000", "vatRateId": f.vat10}},
	}
	sc := callDocument(t, f.router, f.accountant, http.MethodPost, documentPath(sales_correction.Definition), scBody, http.StatusCreated)
	scID := sc["id"].(string)

	ukd2 := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "SalesCorrection", "basisId": scID, "docFunction": "ukd_1"}, http.StatusOK)
	ukd2ID := ukd2["result"].(fields)["data"].(fields)["id"].(string)

	// Verify sequential link previous_correction_id -> ukd1ID and original tax_invoice_id -> primaryID!
	var gotTaxInv, gotPrev string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT tax_invoice_id::text, previous_correction_id::text FROM doc_tax_corrections WHERE id = $1`, ukd2ID).Scan(&gotTaxInv, &gotPrev))
	require.Equal(t, primaryID, gotTaxInv)
	require.Equal(t, ukd1ID, gotPrev)

	xml2 := f.cmd(t, f.accountant, "download_xml/preview", fields{"docKind": "tax_correction", "documentId": ukd2ID}, http.StatusOK)["data"].(fields)
	raw2, err := base64.StdEncoding.DecodeString(xml2["xmlBase64"].(string))
	require.NoError(t, err)
	require.NoError(t, edo.ValidateXML(f.ctx, closing.FormatUKD502, raw2, true))

	// Verify UKD print form shows before/after values
	print2 := f.cmd(t, f.accountant, "print_revision/preview", fields{"docKind": "tax_correction", "documentId": ukd2ID, "printVariant": "ukd"}, http.StatusOK)
	require.Contains(t, print2["page"].(string), "А (до изменения)")
	require.Contains(t, print2["page"].(string), "Б (после изменения)")
	require.Contains(t, print2["page"].(string), "22%")
	require.Contains(t, print2["page"].(string), "10%")
}

func TestClosingDocuments_EDOTimeoutReconcileAndDuplicateEvent(t *testing.T) {
	f := newClosingFixture(t)
	giBody := f.documentBody(goods_issue.Definition, "РН-R04-EDO")
	giBody["organizationId"], giBody["customerId"], giBody["vatMode"], giBody["postImmediately"] = f.organization, f.customer, "included", true
	giBody["goods"] = []fields{{"itemId": f.oil, "quantity": 1, "price": "122000", "amount": "122000", "vatRateId": f.vat22}}
	gi := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(goods_issue.Definition), giBody, http.StatusCreated)
	invID := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "GoodsIssue", "basisId": gi["id"]}, http.StatusOK)["result"].(fields)["data"].(fields)["id"].(string)

	f.checkEDOLostReply(t, invID)
}

func (f *closingFixture) checkEDOLostReply(t *testing.T, invID string) {
	t.Helper()
	// 1. Sign in staging test mode
	f.cmd(t, f.accountant, "edo_sign/run", fields{
		"docKind": "tax_invoice", "documentId": invID, "signingMode": "staging_test_signature",
	}, http.StatusOK)

	// 2. Inject FaultTimeoutLost: operator registers doc, response drops -> state becomes "unknown"
	em := edo.DefaultEmulator(f.edoStand)
	em.SetFault(edo.FaultTimeoutLost)
	f.cmd(t, f.accountant, "edo_send/run", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusAccepted)
	f.runEDOWorker(t, "edo_send")

	st := f.cmd(t, f.accountant, "state/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusOK)["data"].(fields)
	tr := st["transmission"].(fields)
	require.Equal(t, "unknown", tr["state"])
	clientMsgID := id.MustParse(tr["clientMessageId"].(string))
	require.Equal(t, 1, em.SendCount(clientMsgID))

	// 3. Re-sending while unknown is strictly blocked (no duplicate dispatch)!
	em.SetFault(edo.FaultNone)
	f.cmd(t, f.accountant, "edo_send/run", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusAccepted)
	f.runEDOWorker(t, "edo_send")
	require.Equal(t, 1, em.SendCount(clientMsgID), "unknown state must block second operator Send")

	// 4. Reconcile via edo_sync recovers operatorMessageId and transitions to sent WITHOUT re-sending!
	f.cmd(t, f.accountant, "edo_sync/run", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusAccepted)
	f.runEDOWorker(t, "edo_sync")
	st = f.cmd(t, f.accountant, "state/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusOK)["data"].(fields)
	tr = st["transmission"].(fields)
	require.Equal(t, "sent", tr["state"])
	require.NotEmpty(t, tr["operatorMessageId"])
	require.Equal(t, 1, em.SendCount(clientMsgID))

	// 5. Idempotent event delivery: sending the same accepted callback twice inserts only 1 event!
	for range 2 {
		f.cmd(t, f.accountant, "edo_event/run", fields{
			"docKind": "tax_invoice", "documentId": invID,
			"externalEventId": "ext-accept-001", "eventState": "accepted", "eventMessage": "Покупатель подписал УПД",
		}, http.StatusOK)
	}
	st = f.cmd(t, f.accountant, "state/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusOK)["data"].(fields)
	tr = st["transmission"].(fields)
	require.Equal(t, "accepted", tr["state"])
	var evCnt int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM sys_trade_edo_events WHERE external_event_id = 'ext-accept-001'`).Scan(&evCnt))
	require.Equal(t, 1, evCnt)
}

func TestClosingDocuments_SecurityRBACRLSFlsAndTenantIsolation(t *testing.T) {
	f := newClosingFixture(t)
	giBody := f.documentBody(goods_issue.Definition, "РН-R04-SEC")
	giBody["organizationId"], giBody["customerId"], giBody["vatMode"], giBody["postImmediately"] = f.organization, f.customer, "included", true
	giBody["goods"] = []fields{{"itemId": f.oil, "quantity": 1, "price": "122000", "amount": "122000", "vatRateId": f.vat22}}
	gi := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(goods_issue.Definition), giBody, http.StatusCreated)
	invID := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "GoodsIssue", "basisId": gi["id"]}, http.StatusOK)["result"].(fields)["data"].(fields)["id"].(string)

	// RBAC: cashier and plain user cannot access closing_documents or tax_invoice.
	cashier := f.roleUser(t, content.RoleCashier)
	plainUser := f.roleUser(t, registry.RoleUser)
	for _, actor := range []context.Context{cashier, plainUser} {
		f.cmd(t, actor, "state/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusForbidden)
		status, _ := callRaw(t, f.router, actor, http.MethodGet, documentPath(tax_invoice.Definition)+"/"+invID, nil)
		require.Equal(t, http.StatusForbidden, status)
	}
	// Manager cannot sign/send EDO or revise without accountant rights.
	f.cmd(t, f.manager, "edo_sign/run", fields{"docKind": "tax_invoice", "documentId": invID, "signingMode": "staging_test_signature"}, http.StatusForbidden)
	f.cmd(t, f.manager, "revise/run", fields{"docKind": "tax_invoice", "documentId": invID, "correctionReason": "x"}, http.StatusForbidden)

	// Storekeeper can read tax_invoice, cannot create or call closing_documents.
	storekeeper := f.roleUser(t, content.RoleStorekeeper)
	getSt, _ := callRaw(t, f.router, storekeeper, http.MethodGet, documentPath(tax_invoice.Definition)+"/"+invID, nil)
	require.Equal(t, http.StatusOK, getSt)
	f.cmd(t, storekeeper, "issue/run", fields{"basisType": "GoodsIssue", "basisId": gi["id"]}, http.StatusForbidden)

	// RLS: accountant scoped ONLY to Org B cannot read, print or download XML of Org A's closing document!
	accOrgB := withSecurityProfile(f.accountant, map[string][]string{"organization": {f.orgB.String()}}, nil)
	f.cmd(t, accOrgB, "state/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusForbidden)
	f.cmd(t, accOrgB, "download_xml/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusForbidden)
	f.cmd(t, accOrgB, "print_revision/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusForbidden)

	// FLS: hiding financial totals masks printed output and blocks XML download (preventing FLS bypass via XML)!
	flsHidden := withSecurityProfile(f.accountant, nil, map[string]*security.FieldPolicy{
		tax_invoice.Definition.Key + ":read": {
			AllowedFields: []string{"*", "-total_amount", "-vat_amount"},
			TableParts:    map[string][]string{"lines": {"*", "-total", "-vat_amount"}},
		},
	})
	printMasked := f.cmd(t, flsHidden, "print_revision/preview", fields{"docKind": "tax_invoice", "documentId": invID, "printVariant": "upd"}, http.StatusOK)
	require.Contains(t, printMasked["page"].(string), "скрыто")
	f.cmd(t, flsHidden, "download_xml/preview", fields{"docKind": "tax_invoice", "documentId": invID}, http.StatusForbidden)

	// Tenant isolation: second tenant DB has zero tax invoices and cannot see invID.
	tenant2 := sdktest.NewTenant(t, content.Trade())
	var otherCount int
	require.NoError(t, tenant2.Pool.QueryRow(tenant2.AdminContext(), `SELECT count(*) FROM doc_tax_invoices`).Scan(&otherCount))
	require.Equal(t, 0, otherCount)

	// Direct print routes on tax_invoice and tax_correction serve standard forms and HTML printouts.
	pRouter := f.printRouter(t)
	req := httptest.NewRequestWithContext(f.accountant, http.MethodGet, documentPath(tax_correction.Definition)+"/print-forms", nil)
	rec := httptest.NewRecorder()
	pRouter.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"ukd"`)
	require.Contains(t, rec.Body.String(), `"ksf"`)

	reqInv := httptest.NewRequestWithContext(f.accountant, http.MethodGet, documentPath(tax_invoice.Definition)+"/"+invID+"/print?format=upd", nil)
	recInv := httptest.NewRecorder()
	pRouter.ServeHTTP(recInv, reqInv)
	require.Equal(t, http.StatusOK, recInv.Code, recInv.Body.String())
	require.Contains(t, recInv.Body.String(), "Универсальный передаточный документ")
}

// Regression test for BUG-017 (GET /based-on/work_order and draft print fail
// with 500 "holding functional options requires a transaction") and BUG-018
// (private individual counterparties with legal_form="individual" misclassified
// as companies because stringField ignored named string types).
func TestClosingDocuments_BasedOnWorkOrderAndIndividualBuyer(t *testing.T) {
	f := newClosingFixture(t)
	optStatus, _ := callRaw(t, f.router, f.ctx, http.MethodPut, "/options/work_orders", fields{"enabled": true})
	require.Equal(t, http.StatusOK, optStatus)

	individual := id.New()
	f.exec(t, `INSERT INTO cat_counterparties(id, code, name, type, legal_form)
		VALUES ($1, 'IND-R04', 'Сидоров Алексей Петрович', 'customer', 'individual')`, individual)
	emp := id.New()
	f.exec(t, `INSERT INTO cat_employees(id, code, name) VALUES ($1, 'EMP-IND', 'Механик Сидоров')`, emp)

	woBody := f.documentBody(work_order.Definition, "ЗН-R04-IND")
	woBody["organizationId"] = f.organization
	woBody["customerId"] = individual
	woBody["vatMode"] = "included"
	woBody["stateId"] = workInProgress
	woBody["postImmediately"] = true
	woBody["works"] = []fields{{"itemId": f.work, "workCode": 1, "quantity": 1, "price": "220000", "vatRateId": f.vat22}}
	woBody["goods"] = []fields{{"itemId": f.pads, "quantity": 1, "price": "55000", "vatRateId": f.vat22}}
	woBody["materials"] = []fields{{"itemId": f.oil, "workCode": 1, "quantity": 1}}
	woBody["performers"] = []fields{{"employeeId": emp, "workCode": 1, "share": 100}}

	wo := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(work_order.Definition), woBody, http.StatusCreated)
	woID := wo["id"].(string)
	woURL := documentPath(work_order.Definition) + "/" + woID

	delete(woBody, "postImmediately")
	woBody["works"].([]fields)[0]["lineId"] = wo["works"].([]any)[0].(fields)["lineId"]
	woBody["version"], woBody["stateId"] = wo["version"], workCompleted
	wo = callDocument(t, f.router, f.manager, http.MethodPut, woURL+"/repost", woBody, http.StatusOK)
	woBody["version"], woBody["stateId"] = wo["version"], workClosed
	_ = callDocument(t, f.router, f.manager, http.MethodPut, woURL+"/repost", woBody, http.StatusOK)

	// BUG-018: individual buyer requires neither 10-digit INN/KPP nor address in state preview.
	st := f.cmd(t, f.accountant, "state/preview", fields{"basisType": "WorkOrder", "basisId": woID}, http.StatusOK)["data"].(fields)
	require.Equal(t, true, st["requisitesValid"], "individual buyer must pass requisites check: %v", st["issues"])
	require.Empty(t, st["issues"])

	// BUG-017: GET /document/tax-invoices/based-on/work_order/:id must succeed (200, not 500).
	draft := callDocument(t, f.router, f.accountant, http.MethodGet, documentPath(tax_invoice.Definition)+"/based-on/work_order/"+woID, nil, http.StatusOK)
	require.Equal(t, "275000", draft["totalAmount"])
	require.Len(t, draft["lines"], 2, "only works + goods; included materials must not be billed")

	// Save as draft (not posted) and print draft UPD (BUG-017 adjacent path).
	createBody := fields{
		"date":            draft["date"],
		"basis":           draft["basis"],
		"docFunction":     draft["docFunction"],
		"postImmediately": false,
	}
	saved := callDocument(t, f.router, f.accountant, http.MethodPost, documentPath(tax_invoice.Definition), createBody, http.StatusCreated)
	invID := saved["id"].(string)

	pRouter := f.printRouter(t)
	req := httptest.NewRequestWithContext(f.accountant, http.MethodGet, documentPath(tax_invoice.Definition)+"/"+invID+"/print?format=upd", nil)
	rec := httptest.NewRecorder()
	pRouter.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// Post the saved draft for the individual buyer -> succeeds and validates FNS 5.03 XML (<ИдСв><СвФЛ>).
	posted := callDocument(t, f.router, f.accountant, http.MethodPost, documentPath(tax_invoice.Definition)+"/"+invID+"/post", nil, http.StatusOK)
	require.Equal(t, true, posted["posted"])
}
