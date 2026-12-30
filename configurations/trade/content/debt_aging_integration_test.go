//go:build integration

package content_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/aging"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

func TestCustomerDebtAgingReconciliationAndIntervals(t *testing.T) {
	m := newMoney(t)
	m.exec(t, "UPDATE cat_currencies SET is_base = TRUE WHERE id = $1", m.currency)
	m.fundIssues(t)
	m.enableWorkOrders(t)

	c1 := m.addCounterparty(t, "Покупатель Альфа")
	c2 := m.addCounterparty(t, "Покупатель Бета")
	ct1 := m.addContract(t, c1, "sale", nil)
	ct2 := m.addContract(t, c2, "sale", nil)
	m.exec(t, "UPDATE cat_contracts SET payment_term_days = 14 WHERE id = $1", ct2)

	// Helper to create and post a GoodsIssue on a specific date with explicit dueDate.
	postIssue := func(num string, customer id.ID, contract *id.ID, date, due string, amount string) (string, string, map[string]any) {
		b := m.documentBody(goods_issue.Definition, num)
		b["date"] = date
		b["organizationId"] = m.organization
		b["customerId"] = customer
		b["contractId"] = contract
		b["dueDate"] = due
		b["goods"] = []map[string]any{{"itemId": m.oil, "quantity": 1, "amount": amount}}
		b["postImmediately"] = true
		out := m.call(t, http.MethodPost, "/document/goods-issue", b, 201)
		delete(b, "postImmediately")
		b["version"] = out["version"]
		return out["id"].(string), out["number"].(string), b
	}

	// Reference date for aging checks: 2026-12-15.
	// 1. Not due yet: due 2026-12-20 -> overdue 0 -> "1. В срок", debt 1000.
	idNotDue, numNotDue, _ := postIssue("GI-ND", c1, &ct1, "2026-12-10T10:00:00Z", "2026-12-20", "1000")
	// 2. Overdue 5 days: due 2026-12-10 -> "2. 1–7 дн.", debt 2000, partially paid 500 -> remaining 1500.
	id5d, num5d, body5d := postIssue("GI-5D", c1, &ct1, "2026-12-01T10:00:00Z", "2026-12-10", "2000")
	pay5d := m.body("cash-receipt", payments.CustomerPayment, 500)
	pay5d["date"] = "2026-12-12T10:00:00Z"
	pay5d["counterpartyId"] = c1
	pay5d["contractId"] = ct1
	pay5d["basis"] = map[string]any{"refType": "GoodsIssue", "refId": id5d}
	m.save(t, "cash-receipt", pay5d, true)

	// 3. Overdue 20 days: due 2026-11-25 -> "3. 8–30 дн.", debt 3000, sales return of 600 -> remaining 2400.
	id20d, _, _ := postIssue("GI-20D", c1, &ct1, "2026-11-15T10:00:00Z", "2026-11-25", "3000")
	retBody := map[string]any{
		"number":       "SR-1",
		"date":         "2026-12-05T10:00:00Z",
		"goodsIssueId": id20d,
		"warehouseId":  m.warehouse,
		"goods":        []map[string]any{{"itemId": m.oil, "quantity": "0.2"}},
	}
	m.save(t, sales_return.Definition.Route, retBody, true)

	// 4. Overdue 45 days: due 2026-10-31 -> "4. 31–60 дн.", debt 4000 (without contract).
	id45d, _, _ := postIssue("GI-45D", c2, nil, "2026-10-20T10:00:00Z", "2026-10-31", "4000")

	// 5. Overdue 100 days: due 2026-09-06 -> "6. Более 90 дн.", debt 5000.
	id100d, _, _ := postIssue("GI-100D", c2, &ct2, "2026-09-01T10:00:00Z", "2026-09-06", "5000")

	// 6. Closed WorkOrder on 2026-11-20 with ct2 (payment_term_days=14) -> due 2026-12-04 -> overdue 11d -> "3. 8–30 дн.", debt 1200.
	woID := m.postClosedWorkOrder(t, c2, &ct2, "2026-11-20T10:00:00Z", "1200")

	// 7. Customer advance (unallocated prepayment under c1 / ct1) = 700.
	adv := m.body("bank-receipt", payments.CustomerPayment, 700)
	adv["date"] = "2026-12-14T10:00:00Z"
	adv["counterpartyId"] = c1
	adv["contractId"] = ct1
	adv["allocationMode"] = "manual"
	adv["allocation"] = []map[string]any{{"kind": "advance", "amount": "700"}}
	m.save(t, "bank-receipt", adv, true)

	// 8. Future payment on 2026-12-22 paying 400 of id5d (must NOT affect as_of_date = 2026-12-15!).
	futurePay := m.body("cash-receipt", payments.CustomerPayment, 400)
	futurePay["date"] = "2026-12-22T10:00:00Z"
	futurePay["counterpartyId"] = c1
	futurePay["contractId"] = ct1
	futurePay["basis"] = map[string]any{"refType": "GoodsIssue", "refId": id5d}
	m.save(t, "cash-receipt", futurePay, true)

	reports := m.reportRouter(t)
	accountant := m.roleUser(t, registry.RoleAccountant)
	agingURL := "/reports/" + content.CustomerDebtAgingReport
	settleURL := "/reports/" + content.CustomerSettlementsReport

	// A. Run aging as of 2026-12-15 with default intervals (7, 30, 60, 90).
	rows := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"counterparty_id", "contract_id", "goods_issue_id", "work_order_id", "settlement_document_label", "document_date", "due_date", "overdue_days", "age_days", "aging_bucket", "debt", "not_due_debt", "overdue_debt", "advance", "balance", "currency_id", "currency", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200))
	require.Len(t, rows, 6, "6 open debt documents as of 2026-12-15 (advances excluded by default)")

	byDoc := map[string]map[string]any{}
	for _, r := range rows {
		if gid, ok := r["goods_issue_id"].(string); ok && gid != "" {
			byDoc[gid] = r
		} else if wid, ok := r["work_order_id"].(string); ok && wid != "" {
			byDoc[wid] = r
		}
	}
	require.Equal(t, "1. В срок", byDoc[idNotDue]["aging_bucket"])
	require.Equal(t, "1000", byDoc[idNotDue]["debt"])
	require.Equal(t, "1000", byDoc[idNotDue]["not_due_debt"])
	require.Equal(t, "0", byDoc[idNotDue]["overdue_debt"])
	require.Equal(t, "Расходная накладная № "+numNotDue, byDoc[idNotDue]["settlement_document_label"])

	require.Equal(t, "2. 1–7 дн.", byDoc[id5d]["aging_bucket"])
	require.Equal(t, "1500", byDoc[id5d]["debt"], "future payment on Dec 22 excluded as of Dec 15")
	require.Equal(t, "1500", byDoc[id5d]["overdue_debt"])
	require.EqualValues(t, 5, byDoc[id5d]["overdue_days"])
	require.Equal(t, "Расходная накладная № "+num5d, byDoc[id5d]["settlement_document_label"])

	require.Equal(t, "3. 8–30 дн.", byDoc[id20d]["aging_bucket"])
	require.Equal(t, "2400", byDoc[id20d]["debt"], "sales return of 600 deducted from 3000")
	require.EqualValues(t, 20, byDoc[id20d]["overdue_days"])

	require.Equal(t, "4. 31–60 дн.", byDoc[id45d]["aging_bucket"])
	require.Equal(t, "4000", byDoc[id45d]["debt"])
	require.EqualValues(t, 45, byDoc[id45d]["overdue_days"])

	require.Equal(t, "6. Более 90 дн.", byDoc[id100d]["aging_bucket"])
	require.Equal(t, "5000", byDoc[id100d]["debt"])
	require.EqualValues(t, 100, byDoc[id100d]["overdue_days"])

	require.Equal(t, "3. 8–30 дн.", byDoc[woID]["aging_bucket"])
	require.Equal(t, "1200", byDoc[woID]["debt"])
	require.EqualValues(t, 11, byDoc[woID]["overdue_days"], "2026-11-20 + 14d contract term = 2026-12-04 -> 11 days overdue on Dec 15")

	// B. Reconcile per-document AND per-contract against trade-customer-settlements (with include_advances=true)!
	withAdv := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"counterparty_id", "contract_id", "kind", "aging_bucket", "debt", "advance", "balance", "currency_id", "currency", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15", "include_advances": true},
	}, 200))
	require.Len(t, withAdv, 7)

	settleRows := reportItems(t, callReport(t, reports, accountant, http.MethodPost, settleURL, map[string]any{
		"dataset": content.CustomerSettlementsReport,
		"select":  []string{"counterparty_id", "contract_id", "amount", "currency_id", "currency_code", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200))

	sumByContract := func(items []map[string]any, field string) map[string]int64 {
		res := map[string]int64{}
		for _, r := range items {
			cp, _ := r["counterparty_id"].(string)
			ct, _ := r["contract_id"].(string)
			var v int64
			require.NoError(t, json.Unmarshal([]byte(r[field].(string)), &v))
			res[cp+"|"+ct] += v
		}
		return res
	}
	require.Equal(t, sumByContract(settleRows, "amount"), sumByContract(withAdv, "balance"), "aging balance with advances must exactly match customer_settlements per counterparty and contract")

	// Reconcile without as_of_date too (now includes the Dec 22 payment of 400 -> id5d becomes 1100).
	currentAging := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"counterparty_id", "contract_id", "balance", "currency_id", "currency", "currency_decimal_places"},
		"filters": map[string]any{"include_advances": true},
	}, 200))
	currentSettle := reportItems(t, callReport(t, reports, accountant, http.MethodPost, settleURL, map[string]any{
		"dataset": content.CustomerSettlementsReport,
		"select":  []string{"counterparty_id", "contract_id", "amount", "currency_id", "currency_code", "currency_decimal_places"},
	}, 200))
	require.Equal(t, sumByContract(currentSettle, "amount"), sumByContract(currentAging, "balance"))

	// C. Custom intervals via tenant setting ("10, 25, 50") apply automatically when filter is empty.
	m.exec(t, `INSERT INTO sys_configuration_settings (key, data, version) VALUES ('debt_aging', '{"intervals":"10, 25, 50"}', 1)`)
	rowsSetting := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"goods_issue_id", "aging_bucket"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200))
	bucketByGI := map[string]string{}
	for _, r := range rowsSetting {
		if gid, ok := r["goods_issue_id"].(string); ok && gid != "" {
			bucketByGI[gid] = r["aging_bucket"].(string)
		}
	}
	require.Equal(t, "2. 1–10 дн.", bucketByGI[id5d])
	require.Equal(t, "3. 11–25 дн.", bucketByGI[id20d])
	require.Equal(t, "4. 26–50 дн.", bucketByGI[id45d])
	require.Equal(t, "5. Более 50 дн.", bucketByGI[id100d])

	// D. Ad-hoc intervals filter overrides tenant setting ("3, 15").
	rowsCustom := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"goods_issue_id", "aging_bucket"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15", "intervals": "3, 15"},
	}, 200))
	for _, r := range rowsCustom {
		if r["goods_issue_id"] == id5d {
			require.Equal(t, "3. 4–15 дн.", r["aging_bucket"])
		}
		if r["goods_issue_id"] == id20d {
			require.Equal(t, "4. Более 15 дн.", r["aging_bucket"])
		}
	}

	// E. Malformed intervals return 400 validation error.
	for _, bad := range []string{"30, 10", "0, 30", "-5, 10", "abc"} {
		callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
			"dataset": content.CustomerDebtAgingReport,
			"filters": map[string]any{"intervals": bad},
		}, 400)
	}

	// F. by_document_date=true classifies by document age instead of overdue days.
	rowsByDoc := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"goods_issue_id", "age_days", "aging_bucket"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15", "intervals": "7, 30", "by_document_date": true},
	}, 200))
	for _, r := range rowsByDoc {
		if r["goods_issue_id"] == idNotDue {
			// Doc date 2026-12-10 -> age 5d -> "1. 0–7 дн."
			require.EqualValues(t, 5, r["age_days"])
			require.Equal(t, "1. 0–7 дн.", r["aging_bucket"])
		}
		if r["goods_issue_id"] == id5d {
			// Doc date 2026-12-01 -> age 14d -> "2. 8–30 дн."
			require.EqualValues(t, 14, r["age_days"])
			require.Equal(t, "2. 8–30 дн.", r["aging_bucket"])
		}
	}

	// G. Editing invoice due_date updates aging without touching payments.
	body5d["dueDate"] = "2026-12-25"
	m.call(t, http.MethodPut, "/document/goods-issue/"+id5d+"/repost", body5d, 200)
	rowsAfterDueEdit := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"goods_issue_id", "overdue_days", "aging_bucket"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15", "intervals": aging.DefaultIntervals},
	}, 200))
	for _, r := range rowsAfterDueEdit {
		if r["goods_issue_id"] == id5d {
			require.EqualValues(t, 0, r["overdue_days"])
			require.Equal(t, "1. В срок", r["aging_bucket"])
		}
	}

	// H. XLSX export succeeds and includes header + data rows.
	xlsx := callReport(t, reports, accountant, http.MethodPost, agingURL+"/export?format=xlsx", map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200)
	sheet := workbookRows(t, xlsx)
	require.GreaterOrEqual(t, len(sheet), 7)

	_ = customer_order.Definition
}

func TestSupplierDebtAgingReconciliationAndIntervals(t *testing.T) {
	m := newMoney(t)
	sup1 := m.addCounterparty(t, "Поставщик Один")
	ct := m.addContract(t, sup1, "supply", nil)

	postReceipt := func(num, date, due, amount string) string {
		b := m.documentBody(goods_receipt.Definition, num)
		b["date"] = date
		b["organizationId"] = m.organization
		b["supplierId"] = sup1
		b["contractId"] = ct
		b["dueDate"] = due
		b["goods"] = []map[string]any{{"itemId": m.oil, "quantity": 1, "amount": amount}}
		b["postImmediately"] = true
		out := m.call(t, http.MethodPost, "/document/goods-receipt", b, 201)
		return out["id"].(string)
	}

	// 1. Not due as of 2026-12-15 (due 2026-12-20): 3000.
	gr1 := postReceipt("GR-1", "2026-12-10T10:00:00Z", "2026-12-20", "3000")
	// 2. Overdue 12 days (due 2026-12-03): 5000, paid 1200 -> 3800.
	gr2 := postReceipt("GR-2", "2026-11-20T10:00:00Z", "2026-12-03", "5000")
	m.postMoney(t, "bank-receipt", payments.Other, 10000)
	pay := m.body("bank-payment", payments.SupplierPayment, 1200)
	pay["date"] = "2026-12-05T10:00:00Z"
	pay["counterpartyId"] = sup1
	pay["contractId"] = ct
	pay["basis"] = map[string]any{"refType": "GoodsReceipt", "refId": gr2}
	m.save(t, "bank-payment", pay, true)

	// 3. Supplier prepayment (advance) of 900 under a supplier order.
	soBody := map[string]any{
		"number":          "SO-1",
		"date":            "2026-12-01T10:00:00Z",
		"organizationId":  m.organization,
		"supplierId":      sup1,
		"contractId":      ct,
		"warehouseId":     m.warehouse,
		"currencyId":      m.currency,
		"goods":           []map[string]any{{"itemId": m.oil, "quantity": 1, "price": "900", "amount": "900"}},
		"postImmediately": true,
	}
	so := m.call(t, http.MethodPost, documentPath(supplier_order.Definition), soBody, 201)
	prep := m.body("bank-payment", payments.SupplierPayment, 900)
	prep["date"] = "2026-12-02T10:00:00Z"
	prep["counterpartyId"] = sup1
	prep["contractId"] = ct
	prep["basis"] = map[string]any{"refType": "SupplierOrder", "refId": so["id"].(string)}
	m.save(t, "bank-payment", prep, true)

	reports := m.reportRouter(t)
	accountant := m.roleUser(t, registry.RoleAccountant)
	agingURL := "/reports/" + content.SupplierDebtAgingReport
	settleURL := "/reports/" + content.SupplierSettlementsReport

	rows := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.SupplierDebtAgingReport,
		"select":  []string{"goods_receipt_id", "overdue_days", "aging_bucket", "debt", "not_due_debt", "overdue_debt", "currency_id", "currency", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200))
	require.Len(t, rows, 2)
	byGR := map[string]map[string]any{}
	for _, r := range rows {
		byGR[r["goods_receipt_id"].(string)] = r
	}
	require.Equal(t, "1. В срок", byGR[gr1]["aging_bucket"])
	require.Equal(t, "3000", byGR[gr1]["debt"])
	require.Equal(t, "3. 8–30 дн.", byGR[gr2]["aging_bucket"])
	require.Equal(t, "3800", byGR[gr2]["debt"])
	require.EqualValues(t, 12, byGR[gr2]["overdue_days"])

	// Reconcile net balance with include_advances=true against supplier_settlements.
	withAdv := reportItems(t, callReport(t, reports, accountant, http.MethodPost, agingURL, map[string]any{
		"dataset": content.SupplierDebtAgingReport,
		"select":  []string{"counterparty_id", "contract_id", "balance", "currency_id", "currency", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15", "include_advances": true},
	}, 200))
	settleRows := reportItems(t, callReport(t, reports, accountant, http.MethodPost, settleURL, map[string]any{
		"dataset": content.SupplierSettlementsReport,
		"select":  []string{"counterparty_id", "contract_id", "amount", "currency_id", "currency_code", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200))
	var agingTotal, settleTotal int64
	for _, r := range withAdv {
		var v int64
		require.NoError(t, json.Unmarshal([]byte(r["balance"].(string)), &v))
		agingTotal += v
	}
	for _, r := range settleRows {
		var v int64
		require.NoError(t, json.Unmarshal([]byte(r["amount"].(string)), &v))
		settleTotal += v
	}
	require.Equal(t, int64(5900), agingTotal, "3000 + 3800 - 900 advance = 5900")
	require.Equal(t, settleTotal, agingTotal)
}

func TestDebtAgingOptionsRolesAndRLS(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	otherOrg := m.addOrganization(t, "OrgB")
	m.stockUp(t, otherOrg)

	// Standalone trade WITHOUT work_orders enabled: metadata omits work_order_id and report runs cleanly.
	b := m.documentBody(goods_issue.Definition, "GI-SHOP")
	b["date"] = "2026-11-10T10:00:00Z"
	b["dueDate"] = "2026-11-20"
	b["organizationId"] = m.organization
	b["goods"] = []map[string]any{{"itemId": m.oil, "quantity": 1, "amount": "1500"}}
	b["postImmediately"] = true
	m.call(t, http.MethodPost, "/document/goods-issue", b, 201)

	bOther := m.documentBody(goods_issue.Definition, "GI-ORGB")
	bOther["date"] = "2026-11-10T10:00:00Z"
	bOther["dueDate"] = "2026-11-20"
	bOther["organizationId"] = otherOrg
	bOther["goods"] = []map[string]any{{"itemId": m.oil, "quantity": 1, "amount": "2500"}}
	bOther["postImmediately"] = true
	m.call(t, http.MethodPost, "/document/goods-issue", bOther, 201)

	reports := m.reportRouter(t)
	custURL := "/reports/" + content.CustomerDebtAgingReport
	supURL := "/reports/" + content.SupplierDebtAgingReport

	// Standalone trade WITHOUT work_orders enabled: metadata loads and report runs cleanly,
	// with work_order_id hidden by default and closed work orders still readable after disabling option.
	var meta struct {
		Columns []struct {
			Key           string `json:"key"`
			DefaultHidden bool   `json:"defaultHidden"`
		} `json:"columns"`
	}
	accountant := m.roleUser(t, registry.RoleAccountant)
	require.NoError(t, json.Unmarshal(callReport(t, reports, accountant, http.MethodGet, custURL+"/metadata", nil, 200), &meta))
	for _, c := range meta.Columns {
		if c.Key == "work_order_id__number" {
			require.True(t, c.DefaultHidden, "work_order_id must be hidden by default")
		}
	}

	// Roles: Accountant, Manager, Cashier succeed; Storekeeper, Purchaser, User get 403.
	for _, role := range []string{registry.RoleAccountant, registry.RoleManager, content.RoleCashier} {
		ctx := m.roleUser(t, role)
		rows := reportItems(t, callReport(t, reports, ctx, http.MethodPost, custURL, map[string]any{
			"dataset": content.CustomerDebtAgingReport,
			"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
		}, 200))
		require.Len(t, rows, 2)
		callReport(t, reports, ctx, http.MethodPost, supURL, map[string]any{
			"dataset": content.SupplierDebtAgingReport,
			"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
		}, 200)
	}
	for _, role := range []string{content.RoleStorekeeper, content.RolePurchaser, registry.RoleUser} {
		ctx := m.roleUser(t, role)
		callReport(t, reports, ctx, http.MethodGet, custURL+"/metadata", nil, 403)
		callReport(t, reports, ctx, http.MethodPost, custURL, map[string]any{"dataset": content.CustomerDebtAgingReport}, 403)
		callReport(t, reports, ctx, http.MethodPost, supURL, map[string]any{"dataset": content.SupplierDebtAgingReport}, 403)
	}

	// RLS on organization restricts aging rows to allowed organization.
	orgOnly := security.WithDataScope(accountant, &security.DataScope{
		Dimensions: map[string][]string{"organization": {m.organization.String()}},
	})
	scopedRows := reportItems(t, callReport(t, reports, orgOnly, http.MethodPost, custURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"organization_id", "debt", "currency_id", "currency", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200))
	require.Len(t, scopedRows, 1)
	require.Equal(t, m.organization.String(), scopedRows[0]["organization_id"])
	require.Equal(t, "1500", scopedRows[0]["debt"])

	// CEL rule hiding GI-SHOP on goods_issue must not leak its number while preserving settlement balance.
	celCtx := sdktest.WithPolicyRules(orgOnly, []security.PolicyRule{&security_profile.PolicyRule{
		ID:         id.New(),
		EntityName: goods_issue.Definition.Key,
		Actions:    []string{"read"},
		Effect:     "deny",
		Expression: `doc.number == "GI-SHOP"`,
		Enabled:    true,
	}})
	celRows := reportItems(t, callReport(t, reports, celCtx, http.MethodPost, custURL, map[string]any{
		"dataset": content.CustomerDebtAgingReport,
		"select":  []string{"settlement_document_label", "debt", "currency_id", "currency", "currency_decimal_places"},
		"filters": map[string]any{schema.ParamAsOfDate: "2026-12-15"},
	}, 200))
	require.Len(t, celRows, 1)
	require.Equal(t, "Документ скрыт или удалён", celRows[0]["settlement_document_label"])
	require.Equal(t, "1500", celRows[0]["debt"])

	_ = sales_return.Definition
}

func (m *moneyFixture) enableWorkOrders(t *testing.T) {
	t.Helper()
	m.exec(t, `INSERT INTO sys_functional_options (key, enabled) VALUES ('work_orders', TRUE) ON CONFLICT (key) DO UPDATE SET enabled = TRUE`)
}

func (m *moneyFixture) postClosedWorkOrder(t *testing.T, customer id.ID, contract *id.ID, date, amount string) string {
	t.Helper()
	workItem := id.New()
	m.exec(t, `INSERT INTO cat_items (id, code, name, kind, unit, time_norm) VALUES ($1, $2, 'Диагностика', 'work', 'ч', 10000)`, workItem, id.Compact(workItem)[:10])
	emp := id.New()
	m.exec(t, `INSERT INTO cat_employees (id, code, name) VALUES ($1, $2, 'Мастер Иванов')`, emp, id.Compact(emp)[:10])

	body := map[string]any{
		"number":         "WO-" + id.Compact(id.New())[20:],
		"date":           date,
		"organizationId": m.organization,
		"customerId":     customer,
		"contractId":     contract,
		"currencyId":     m.currency,
		"works": []map[string]any{{
			"workCode": 1,
			"itemId":   workItem,
			"quantity": 1,
			"price":    amount,
			"amount":   amount,
		}},
		"performers": []map[string]any{{
			"workCode":   1,
			"employeeId": emp,
			"share":      "100",
		}},
	}
	created := m.call(t, http.MethodPost, "/document/work-order", body, 201)
	woID := created["id"].(string)
	woPath := "/document/work-order/" + woID
	ver := created["version"]
	if works, ok := created["works"].([]any); ok && len(works) > 0 {
		body["works"].([]map[string]any)[0]["lineId"] = works[0].(map[string]any)["lineId"]
	}

	for _, status := range []string{"in_progress", "completed", "closed"} {
		var stateID id.ID
		require.NoError(t, m.db.Pool.QueryRow(m.ctx, `SELECT id FROM cat_work_order_states WHERE status = $1 LIMIT 1`, status).Scan(&stateID))
		body["version"] = ver
		body["stateId"] = stateID
		target := woPath
		if status == "closed" {
			target = woPath + "/repost"
		}
		updated := m.call(t, http.MethodPut, target, body, 200)
		ver = updated["version"]
	}
	_ = work_order.Definition
	_ = time.UTC
	return woID
}
