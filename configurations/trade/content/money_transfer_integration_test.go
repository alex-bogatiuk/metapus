//go:build integration

package content_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/money_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func transferRef(bank bool, account id.ID) map[string]any {
	kind := payments.CashDesk
	if bank {
		kind = payments.BankAccount
	}
	return map[string]any{"refType": kind, "refId": account.String()}
}

func (m *moneyFixture) transferBody(fromBank bool, fromID id.ID, toBank bool, toID id.ID, amount int) map[string]any {
	return map[string]any{
		"number":      id.Compact(id.New())[16:],
		"date":        "2026-11-26T10:00:00Z",
		"fromAccount": transferRef(fromBank, fromID),
		"toAccount":   transferRef(toBank, toID),
		"currencyId":  m.currency,
		"amount":      strconv.Itoa(amount),
	}
}

func TestMoneyTransferCashBankAndFundsReport(t *testing.T) {
	m := newMoney(t)
	cash2 := m.account(t, false, m.organization, m.currency)
	bank2 := m.account(t, true, m.organization, m.currency)

	// Seed cash desk with 10000 via cash_receipt ("other").
	m.postMoney(t, "cash-receipt", payments.Other, 10000)
	m.funds(t, false, m.cash, m.organization, m.currency, 10000)
	m.funds(t, true, m.bank, m.organization, m.currency, 0)

	// 1. Cash -> Bank (сдача выручки на счёт), organization omitted and auto-resolved.
	b1 := m.transferBody(false, m.cash, true, m.bank, 6000)
	path1 := m.save(t, "money-transfer", b1, true)
	got1 := m.call(t, http.MethodGet, path1, nil, 200)
	require.Equal(t, m.organization.String(), got1["organizationId"])
	m.funds(t, false, m.cash, m.organization, m.currency, 4000)
	m.funds(t, true, m.bank, m.organization, m.currency, 6000)

	// 2. Bank -> Cash (снятие наличных в другую кассу).
	b2 := m.transferBody(true, m.bank, false, cash2, 2500)
	m.save(t, "money-transfer", b2, true)
	m.funds(t, true, m.bank, m.organization, m.currency, 3500)
	m.funds(t, false, cash2, m.organization, m.currency, 2500)

	// 3. Cash -> Cash.
	b3 := m.transferBody(false, cash2, false, m.cash, 500)
	m.save(t, "money-transfer", b3, true)
	m.funds(t, false, cash2, m.organization, m.currency, 2000)
	m.funds(t, false, m.cash, m.organization, m.currency, 4500)

	// 4. Bank -> Bank.
	b4 := m.transferBody(true, m.bank, true, bank2, 1500)
	path4 := m.save(t, "money-transfer", b4, true)
	m.funds(t, true, m.bank, m.organization, m.currency, 2000)
	m.funds(t, true, bank2, m.organization, m.currency, 1500)

	// 5. Repost transfer 4 with changed amount (1500 -> 1000).
	b4["amount"] = "1000"
	b4["organizationId"] = m.organization
	updated := m.call(t, http.MethodPut, path4+"/repost", b4, 200)
	b4["version"] = updated["version"]
	m.funds(t, true, m.bank, m.organization, m.currency, 2500)
	m.funds(t, true, bank2, m.organization, m.currency, 1000)

	// 6. Spend from bank2 so unposting transfer 4 would drive bank2 negative -> rejected.
	pay := m.body("bank-payment", payments.Other, 800)
	pay["bankAccountId"] = bank2
	payPath := m.save(t, "bank-payment", pay, true)
	m.call(t, http.MethodPost, path4+"/unpost", nil, 422)

	// Unpost bank payment first -> now unposting transfer 4 succeeds.
	m.call(t, http.MethodPost, payPath+"/unpost", nil, 200)
	m.call(t, http.MethodPost, path4+"/unpost", nil, 200)
	m.funds(t, true, m.bank, m.organization, m.currency, 3500)
	m.funds(t, true, bank2, m.organization, m.currency, 0)

	// 7. Verify trade-funds report reflects all balances and turnovers accurately.
	reports := m.reportRouter(t)
	reader := m.reportReader("report:"+content.FundsReport+":read", "register:funds:read", "catalog:cash_desk:read", "catalog:bank_account:read")
	rows := reportItems(t, callReport(t, reports, reader, http.MethodPost, "/reports/"+content.FundsReport, map[string]any{
		"dataset": content.FundsReport,
		"filters": map[string]any{"from_date": "2026-11-01", "to_date": "2026-11-30"},
	}, 200))
	closingByID := map[string]string{}
	for _, row := range rows {
		acc, ok := row["account"].(map[string]any)
		require.True(t, ok)
		closingByID[acc["refId"].(string)] = row["amount_closing"].(string)
	}
	require.Equal(t, "4500", closingByID[m.cash.String()])
	require.Equal(t, "2000", closingByID[cash2.String()])
	require.Equal(t, "3500", closingByID[m.bank.String()])
	_, hasZeroBank2 := closingByID[bank2.String()]
	require.False(t, hasZeroBank2)

	// 8. Verify document movements endpoint returns both expense and receipt in funds.
	movs := m.call(t, http.MethodGet, path1+"/movements", nil, 200)
	require.Len(t, movs["movements"].([]any), 2)
}

func TestMoneyTransferValidationAndDraftPostGuard(t *testing.T) {
	m := newMoney(t)
	otherOrg := m.addOrganization(t, "Other")
	usd := m.addCurrency(t)
	otherOrgBank := m.account(t, true, otherOrg, m.currency)
	usdBank := m.account(t, true, m.organization, usd)

	m.postMoney(t, "cash-receipt", payments.Other, 500)

	// Overdraft rejected.
	overdraft := m.transferBody(false, m.cash, true, m.bank, 501)
	overdraft["postImmediately"] = true
	m.call(t, http.MethodPost, "/document/money-transfer", overdraft, 422)
	m.funds(t, false, m.cash, m.organization, m.currency, 500)

	// Same account rejected.
	m.call(t, http.MethodPost, "/document/money-transfer", m.transferBody(false, m.cash, false, m.cash, 100), 400)
	// Zero amount rejected.
	m.call(t, http.MethodPost, "/document/money-transfer", m.transferBody(false, m.cash, true, m.bank, 0), 400)
	// Cross-organization accounts rejected.
	m.call(t, http.MethodPost, "/document/money-transfer", m.transferBody(false, m.cash, true, otherOrgBank, 100), 422)
	// Cross-currency accounts rejected.
	m.call(t, http.MethodPost, "/document/money-transfer", m.transferBody(false, m.cash, true, usdBank, 100), 422)
	// Invalid account refType (PosRegister) rejected.
	badType := m.transferBody(false, m.cash, true, m.bank, 100)
	badType["fromAccount"] = map[string]any{"refType": payments.PosRegister, "refId": id.New().String()}
	m.call(t, http.MethodPost, "/document/money-transfer", badType, 400)

	// Draft saved while accounts are active, then destination bank account is marked for deletion -> post rejected.
	draftBody := m.transferBody(false, m.cash, true, m.bank, 200)
	draftPath := m.save(t, "money-transfer", draftBody, false)
	m.exec(t, "UPDATE cat_bank_accounts SET deletion_mark = TRUE WHERE id = $1", m.bank)
	m.call(t, http.MethodPost, draftPath+"/post", nil, 422)
	m.funds(t, false, m.cash, m.organization, m.currency, 500)
	m.funds(t, true, m.bank, m.organization, m.currency, 0)
}

func TestMoneyTransferConcurrencyAndDeadlockFree(t *testing.T) {
	m := newMoney(t)
	m.postMoney(t, "cash-receipt", payments.Other, 1000)
	m.postMoney(t, "bank-receipt", payments.Other, 1000)

	// 1. Two concurrent overdrafting transfers from cash -> only one can succeed.
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			b := m.transferBody(false, m.cash, true, m.bank, 700)
			b["postImmediately"] = true
			codes[idx] = callStatus(t, m.router, m.ctx, http.MethodPost, "/document/money-transfer", b)
		}(i)
	}
	wg.Wait()
	okCount, failCount := 0, 0
	for _, c := range codes {
		if c == 201 {
			okCount++
		} else if c == 422 {
			failCount++
		}
	}
	require.Equal(t, 1, okCount, "codes=%v", codes)
	require.Equal(t, 1, failCount, "codes=%v", codes)
	m.funds(t, false, m.cash, m.organization, m.currency, 300)
	m.funds(t, true, m.bank, m.organization, m.currency, 1700)

	// 2. Concurrent opposite-direction transfers (Cash->Bank and Bank->Cash) must never deadlock.
	oppCodes := make([]int, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		b := m.transferBody(false, m.cash, true, m.bank, 100)
		b["postImmediately"] = true
		oppCodes[0] = callStatus(t, m.router, m.ctx, http.MethodPost, "/document/money-transfer", b)
	}()
	go func() {
		defer wg.Done()
		b := m.transferBody(true, m.bank, false, m.cash, 250)
		b["postImmediately"] = true
		oppCodes[1] = callStatus(t, m.router, m.ctx, http.MethodPost, "/document/money-transfer", b)
	}()
	wg.Wait()
	require.Equal(t, []int{201, 201}, oppCodes)
	m.funds(t, false, m.cash, m.organization, m.currency, 450)
	m.funds(t, true, m.bank, m.organization, m.currency, 1550)

	// 3. Optimistic lock conflict on stale version returns 409.
	draft := m.transferBody(false, m.cash, true, m.bank, 50)
	path := m.save(t, "money-transfer", draft, false)
	staleVersion := draft["version"]
	draft["amount"] = "60"
	draft["organizationId"] = m.organization
	m.call(t, http.MethodPut, path, draft, 200)
	draft["version"] = staleVersion
	draft["amount"] = "70"
	m.call(t, http.MethodPut, path, draft, 409)
}

func TestMoneyTransferRolesRLSAndFLS(t *testing.T) {
	m := newMoney(t)
	otherOrg := m.addOrganization(t, "OtherOrg")
	otherCash := m.account(t, false, otherOrg, m.currency)
	otherBank := m.account(t, true, otherOrg, m.currency)

	m.postMoney(t, "cash-receipt", payments.Other, 5000)

	// Cashier: can create, post, unpost (cash -> bank), cannot delete.
	cashier := m.roleUser(t, content.RoleCashier)
	b := m.transferBody(false, m.cash, true, m.bank, 1000)
	b["postImmediately"] = true
	created := callDocument(t, m.router, cashier, http.MethodPost, "/document/money-transfer", b, 201)
	trPath := "/document/money-transfer/" + created["id"].(string)
	callDocument(t, m.router, cashier, http.MethodPost, trPath+"/unpost", nil, 200)
	callDocument(t, m.router, cashier, http.MethodPost, trPath+"/deletion-mark", map[string]any{"marked": true}, 403)

	// Accountant: full lifecycle including deletion mark.
	accountant := m.roleUser(t, registry.RoleAccountant)
	callDocument(t, m.router, accountant, http.MethodPost, trPath+"/post", nil, 200)
	callDocument(t, m.router, accountant, http.MethodPost, trPath+"/unpost", nil, 200)

	// Manager: read-only.
	manager := m.roleUser(t, registry.RoleManager)
	callDocument(t, m.router, manager, http.MethodGet, "/document/money-transfer", nil, 200)
	callDocument(t, m.router, manager, http.MethodPost, "/document/money-transfer", m.transferBody(false, m.cash, true, m.bank, 100), 403)

	// Storekeeper, Purchaser, User: forbidden.
	for _, role := range []string{content.RoleStorekeeper, content.RolePurchaser, registry.RoleUser} {
		callDocument(t, m.router, m.roleUser(t, role), http.MethodGet, "/document/money-transfer", nil, 403)
	}

	// RLS on organization isolates transfers of otherOrg.
	otherTransfer := m.transferBody(false, otherCash, true, otherBank, 300)
	otherPath := m.save(t, "money-transfer", otherTransfer, false)
	restricted := security.WithDataScope(m.roleUser(t, registry.RoleAccountant), &security.DataScope{
		Dimensions: map[string][]string{"organization": {m.organization.String()}},
	})
	callDocument(t, m.router, restricted, http.MethodGet, otherPath, nil, 403)
	callDocument(t, m.router, restricted, http.MethodPost, "/document/money-transfer", m.transferBody(false, otherCash, true, otherBank, 100), 403)

	// FLS hiding amount on money_transfer hides amount in movements and masks it on read.
	callDocument(t, m.router, accountant, http.MethodPost, trPath+"/post", nil, 200)
	flsCtx := withSecurityProfile(m.roleUser(t, registry.RoleAccountant), nil, map[string]*security.FieldPolicy{
		money_transfer.Definition.Key + ":read": {AllowedFields: []string{"*", "-amount"}},
	})
	movResp := callDocument(t, m.router, flsCtx, http.MethodGet, trPath+"/movements", nil, 200)
	for _, raw := range movResp["movements"].([]any) {
		mv := raw.(map[string]any)
		require.NotContains(t, mv["data"].(map[string]any), "amount")
		for _, col := range mv["columns"].([]any) {
			require.NotEqual(t, "amount", col.(map[string]any)["key"])
		}
	}
	readDoc := callDocument(t, m.router, flsCtx, http.MethodGet, trPath, nil, 200)
	require.Equal(t, "0", readDoc["amount"])
	callDocument(t, m.router, accountant, http.MethodPost, trPath+"/unpost", nil, 200)
	callDocument(t, m.router, accountant, http.MethodPost, trPath+"/deletion-mark", map[string]any{"marked": true}, 200)
	_ = entity.RecordTypeExpense
}

func callStatus(t *testing.T, router http.Handler, ctx context.Context, method, path string, body map[string]any) int {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec.Code
}

// TestF01QueueVerificationFlow verifies the end-to-end store+STO checkout queue:
// open shift, retail sale, closed work order paid in cash+card without duplicate
// sales, customer & supplier returns, KKM cash withdrawal -> cash desk -> bank
// account via money_transfer, then full reconciliation of shift, trade-funds,
// debt aging vs settlements, and month closing cost.
func TestF01QueueVerificationFlow(t *testing.T) {
	f := newRetailFixture(t)
	f.exec(t, `UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, f.currency)
	bank := id.New()
	f.exec(t, `INSERT INTO cat_bank_accounts (id, owner_id, currency_id, code, name, account_number) VALUES ($1, $2, $3, 'B-Q1', 'Расчётный счёт', '40702810000000000099')`,
		bank, f.organization, f.currency)

	// 1. Goods receipt (10 pcs @ 50000 = 500000) + return 2 pcs to supplier -> 8 pcs, 400000 supplier debt.
	grBody := f.documentBody(goods_receipt.Definition, "ПН-Q01")
	grBody["date"] = "2026-11-10T10:00:00Z"
	grBody["dueDate"] = "2026-11-20"
	grBody["goods"] = []fields{{"itemId": f.pads, "quantity": 10, "price": "50000"}}
	grBody["postImmediately"] = true
	gr := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), grBody, 201)
	grID := gr["id"].(string)

	prBody := fields{
		"number":          "ВП-Q01",
		"date":            "2026-11-12T10:00:00Z",
		"goodsReceiptId":  grID,
		"warehouseId":     f.warehouse,
		"goods":           []fields{{"itemId": f.pads, "quantity": 2}},
		"postImmediately": true,
	}
	f.call(t, http.MethodPost, documentPath(purchase_return.Definition), prBody, 201)

	// 2. Closed work order (600000 work + 2*200000 goods = 1000000) + goods issue (2*100000 = 200000) with 1-pc return -> 100000 debt.
	woID := f.closedRetailOrder(t)
	giBody := f.documentBody(goods_issue.Definition, "РН-Q01")
	giBody["date"] = "2026-11-15T10:00:00Z"
	giBody["dueDate"] = "2026-11-25"
	giBody["goods"] = []fields{{"itemId": f.pads, "quantity": 2, "price": "100000"}}
	giBody["postImmediately"] = true
	gi := f.call(t, http.MethodPost, documentPath(goods_issue.Definition), giBody, 201)
	giID := gi["id"].(string)

	srBody := fields{
		"number":          "ВТ-Q01",
		"date":            "2026-11-16T10:00:00Z",
		"goodsIssueId":    giID,
		"warehouseId":     f.warehouse,
		"goods":           []fields{{"itemId": f.pads, "quantity": 1}},
		"postImmediately": true,
	}
	f.call(t, http.MethodPost, documentPath(sales_return.Definition), srBody, 201)

	// 3. Open retail shift, sell 1 unit in retail (cash 150000), pay work order partially (cash 300000 + card 400000 = 700000, leaving 300000 debt).
	cashierCtx := f.roleUser(t, content.RoleCashier)
	shiftID := f.posRun(t, cashierCtx, "open_shift", fields{
		"posRegisterId": f.posRegister,
		"cashierId":     f.cashierEmp,
	}, 200)["id"].(string)

	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":    shiftID,
		"operation":  string(retail.OperationSale),
		"customerId": f.customer,
		"goods":      []fields{{"itemId": f.pads, "quantity": 1, "price": "150000"}},
		"payments":   []fields{{"method": string(retail.PaymentCash), "amount": "150000"}},
	}, 200)

	var salesRevBeforeWO float64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT COALESCE(SUM(revenue + vat_amount), 0)::float8 FROM reg_sales_movements`).Scan(&salesRevBeforeWO))

	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":     shiftID,
		"operation":   string(retail.OperationWorkOrderPayment),
		"customerId":  f.customer,
		"workOrderId": woID,
		"payments": []fields{
			{"method": string(retail.PaymentCash), "amount": "300000"},
			{"method": string(retail.PaymentCard), "amount": "400000"},
		},
	}, 200)

	var salesRevAfterWO float64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT COALESCE(SUM(revenue + vat_amount), 0)::float8 FROM reg_sales_movements`).Scan(&salesRevAfterWO))
	require.Equal(t, salesRevBeforeWO, salesRevAfterWO, "work order payment in retail must not duplicate sales")

	// 4. Withdraw all 450000 cash from KKM to cash desk, close shift, then transfer 450000 cash desk -> bank account.
	f.posRun(t, cashierCtx, "cash_op", fields{
		"shiftId":       shiftID,
		"cashOperation": string(retail.CashWithdrawal),
		"cashDeskId":    f.cashDesk,
		"amount":        "450000",
	}, 200)
	closed := f.posRun(t, cashierCtx, "close_shift", fields{"shiftId": shiftID}, 200)
	require.Equal(t, float64(0), closed["closingCash"])
	require.Equal(t, float64(450000), closed["totalCash"])
	require.Equal(t, float64(400000), closed["totalCard"])

	callDocument(t, f.router, cashierCtx, http.MethodPost, documentPath(money_transfer.Definition), fields{
		"number":          "ПД-Q01",
		"date":            "2026-11-30T15:00:00Z",
		"fromAccount":     transferRef(false, f.cashDesk),
		"toAccount":       transferRef(true, bank),
		"currencyId":      f.currency,
		"amount":          "450000",
		"postImmediately": true,
	}, 201)

	// 5. Reconcile money balances (pos=0, cash=initial 1000000, bank=450000) via DB and trade-funds.
	require.Equal(t, int64(0), f.posFundsBalance(t))
	require.Equal(t, int64(1000000), f.cashDeskBalance(t))
	var bankBal int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT COALESCE(SUM(amount), 0)::bigint FROM reg_funds_balances WHERE account_type='BankAccount' AND account_id=$1`, bank).Scan(&bankBal))
	require.Equal(t, int64(450000), bankBal)

	accountantCtx := f.roleUser(t, registry.RoleAccountant)
	fundsRows := reportItems(t, callReport(t, f.router, accountantCtx, http.MethodPost, "/reports/"+content.FundsReport, fields{
		"select": []string{"account", "amount_closing"},
	}, 200))
	require.NotEmpty(t, fundsRows)

	// 6. Reconcile customer & supplier debt aging against settlements.
	reconcile := func(agingKey, settleKey string) int64 {
		agingRows := reportItems(t, callReport(t, f.router, accountantCtx, http.MethodPost, "/reports/"+agingKey, fields{
			"select":  []string{"balance", "currency_id", "currency", "currency_decimal_places"},
			"filters": fields{schema.ParamAsOfDate: "2026-12-31", "include_advances": true},
		}, 200))
		settleRows := reportItems(t, callReport(t, f.router, accountantCtx, http.MethodPost, "/reports/"+settleKey, fields{
			"select":  []string{"amount", "currency_id", "currency_code", "currency_decimal_places"},
			"filters": fields{schema.ParamAsOfDate: "2026-12-31"},
		}, 200))
		var agingSum, settleSum int64
		for _, r := range agingRows {
			var v int64
			require.NoError(t, json.Unmarshal([]byte(r["balance"].(string)), &v))
			agingSum += v
		}
		for _, r := range settleRows {
			var v int64
			require.NoError(t, json.Unmarshal([]byte(r["amount"].(string)), &v))
			settleSum += v
		}
		require.Equal(t, settleSum, agingSum, "%s must reconcile with %s", agingKey, settleKey)
		return agingSum
	}
	require.Equal(t, int64(400000), reconcile(content.CustomerDebtAgingReport, content.CustomerSettlementsReport), "300000 WO + 100000 GI")
	require.Equal(t, int64(402500), reconcile(content.SupplierDebtAgingReport, content.SupplierSettlementsReport), "400000 GR-Q01 + 2500 GR-WO")

	// 7. Close November and December months and confirm cost calculation succeeds with returns + retail + work order.
	for _, end := range []string{"2026-11-30T23:59:59Z", "2026-12-31T23:59:59Z"} {
		f.call(t, http.MethodPost, documentPath(month_closing.Definition), fields{
			"date":            end,
			"organizationId":  f.organization,
			"postImmediately": true,
		}, 201)
	}
	var closingQty, closingCost int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(SUM(quantity), 0)::bigint, COALESCE(SUM(amount), 0)::bigint
		FROM reg_inventory_cost_balances WHERE organization_id = $1 AND warehouse_id = $2 AND item_id = $3`,
		f.organization, f.warehouse, f.pads).Scan(&closingQty, &closingCost))
	require.Equal(t, f.stockBalance(t, f.pads), closingQty, "inventory cost qty must match stock qty")
	require.Greater(t, closingCost, int64(0))
}
