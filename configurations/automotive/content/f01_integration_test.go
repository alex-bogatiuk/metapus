//go:build integration

package content_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// TestAutomotiveInheritsMoneyTransferAndDebtAging verifies F01 (money transfer
// between cash desk and bank account, plus customer and supplier debt aging
// reports) works cleanly with the automotive add-on mounted over trade both
// with auto_service off (shop-only) and on (STO).
func TestAutomotiveInheritsMoneyTransferAndDebtAging(t *testing.T) {
	w := openWorkshop(t)
	wh, itemID, sup, cash, bank := id.New(), id.New(), id.New(), id.New(), id.New()
	w.exec(`INSERT INTO cat_warehouses (id, code, name) VALUES ($1, 'WH-F01', 'Склад')`, wh)
	w.exec(`INSERT INTO cat_items (id, code, name, kind, unit) VALUES ($1, 'OIL-F01', 'Масло', 'goods', 'шт')`, itemID)
	w.exec(`INSERT INTO cat_counterparties (id, code, name, type) VALUES ($1, 'SUP-F01', 'Поставщик', 'supplier')`, sup)
	w.exec(`INSERT INTO cat_cash_desks (id, owner_id, currency_id, code, name) VALUES ($1, $2, $3, 'K1', 'Основная касса')`, cash, w.organization, w.currency)
	w.exec(`INSERT INTO cat_bank_accounts (id, owner_id, currency_id, code, name, account_number) VALUES ($1, $2, $3, 'B1', 'Расчётный счёт', '40702810000000000001')`, bank, w.organization, w.currency)

	// Stock receipt (supplier debt due 2026-11-25) and goods issue (customer debt due 2026-12-01).
	w.call(201, http.MethodPost, "/document/goods-receipt", fields{
		"number": "GR-A1", "date": "2026-11-15T10:00:00Z", "dueDate": "2026-11-25",
		"organizationId": w.organization, "supplierId": sup, "warehouseId": wh, "currencyId": w.currency,
		"goods": []fields{{"itemId": itemID, "quantity": 5, "amount": "5000"}}, "postImmediately": true,
	})
	w.call(201, http.MethodPost, "/document/goods-issue", fields{
		"number": "GI-A1", "date": "2026-11-20T10:00:00Z", "dueDate": "2026-12-01",
		"organizationId": w.organization, "customerId": w.customer, "warehouseId": wh, "currencyId": w.currency,
		"goods": []fields{{"itemId": itemID, "quantity": 2, "amount": "3200"}}, "postImmediately": true,
	})

	// Cash receipt + money transfer from cash desk to bank account (executed as accountant).
	accountant := w.as(registry.RoleAccountant, nil)
	callAs := func(fn func(method, path, body string) (int, map[string]any), want int, method, path string, payload any) {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		code, resp := fn(method, path, string(raw))
		require.Equal(t, want, code, "%s %s: %v", method, path, resp)
	}
	callAs(accountant, 201, http.MethodPost, "/document/cash-receipt", fields{
		"number": "CR-A1", "date": "2026-12-05T10:00:00Z", "operation": payments.CustomerPayment,
		"cashDeskId": cash, "currencyId": w.currency, "counterpartyId": w.customer, "amount": "1200", "postImmediately": true,
	})
	callAs(accountant, 201, http.MethodPost, "/document/money-transfer", fields{
		"number": "MT-A1", "date": "2026-12-06T10:00:00Z",
		"fromAccount": fields{"refType": payments.CashDesk, "refId": cash.String()},
		"toAccount":   fields{"refType": payments.BankAccount, "refId": bank.String()},
		"currencyId": w.currency, "amount": "1000", "postImmediately": true,
	})

	var cashBal, bankBal int64
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT COALESCE(SUM(amount),0) FROM reg_funds_balances WHERE account_type='CashDesk' AND account_id=$1`, cash).Scan(&cashBal))
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT COALESCE(SUM(amount),0) FROM reg_funds_balances WHERE account_type='BankAccount' AND account_id=$1`, bank).Scan(&bankBal))
	require.Equal(t, int64(200), cashBal)
	require.Equal(t, int64(1000), bankBal)

	// Mount report routes over automotive stack.
	reg := sdktest.Compose(content.Automotive())
	meta := sdktest.BuildReadRegistry(reg)
	policies, err := sdktest.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	reads := sdktest.NewAuthorizedReadService(meta, policies)
	gin.SetMode(gin.TestMode)
	reports := gin.New()
	reports.Use(func(c *gin.Context) {
		ctx := sdktest.WithReadService(c.Request.Context(), reads)
		c.Request = c.Request.WithContext(ctx)
		c.Set("permissions_set", map[string]struct{}{})
		c.Next()
	}, sdktest.ErrorHandler())
	sdktest.ReportRoutes(reports.Group("/reports"), reg, meta, policies)

	runReport := func(key string, payload any) []map[string]any {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		ctx := w.db.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/reports/"+key, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		reports.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code, "%.400s", rec.Body.String())
		var out struct {
			Items []map[string]any `json:"items"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return out.Items
	}

	// Verify both aging reports with auto_service OFF (shop-only) and ON (STO).
	for _, serviceOn := range []bool{false, true} {
		if serviceOn {
			w.option("work_orders", true)
			w.option("auto_service", true)
		} else {
			w.option("auto_service", false)
			w.option("work_orders", false)
		}

		custItems := runReport(trade.CustomerDebtAgingReport, fields{
			"dataset": trade.CustomerDebtAgingReport,
			"filters": fields{schema.ParamAsOfDate: "2026-12-15", "intervals": "7, 30"},
		})
		require.Len(t, custItems, 1)
		require.Equal(t, "2000", custItems[0]["debt"])
		require.Equal(t, "3. 8–30 дн.", custItems[0]["aging_bucket"])

		supItems := runReport(trade.SupplierDebtAgingReport, fields{
			"dataset": trade.SupplierDebtAgingReport,
			"filters": fields{schema.ParamAsOfDate: "2026-12-15", "intervals": "7, 30"},
		})
		require.Len(t, supItems, 1)
		require.Equal(t, "5000", supItems[0]["debt"])
		require.Equal(t, "3. 8–30 дн.", supItems[0]["aging_bucket"])
	}
}
