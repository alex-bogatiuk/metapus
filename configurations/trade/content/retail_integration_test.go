//go:build integration

package content_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/pos_register"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/pos_cash_operation"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_shift"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	pgnumerator "github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _retailOptionPath = "/options/" + pos_register.Option

type retailFixture struct {
	*binFixture
	cashDesk    id.ID
	posRegister id.ID
	customer    id.ID
	cashierEmp  id.ID
}

func newRetailFixture(t *testing.T) *retailFixture {
	t.Helper()
	sf := newStockFixture(t)
	bf := &binFixture{stockFixture: sf}
	bf.addBins(t)

	gin.SetMode(gin.TestMode)
	deps, reads := sf.documentDeps(t)
	deps.Numerator = pgnumerator.New()
	deps.EventWriter = postgres.NewEventLogRepo()
	for _, register := range sf.reg.AccumulationRegisters() {
		register.BindNames(deps.MovementRefResolver)
	}
	router := gin.New()
	router.Use(sdktest.ErrorHandler(), func(c *gin.Context) {
		ctx, err := sf.reg.FieldOptions().Bind(c.Request.Context())
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		ctx = sdktest.WithReadService(ctx, reads)
		c.Request = c.Request.WithContext(ctx)
		permissions := appctx.GetUser(ctx).Permissions
		set := make(map[string]struct{}, len(permissions))
		for _, permission := range permissions {
			set[permission] = struct{}{}
		}
		c.Set("permissions_set", set)
		c.Next()
	}, sdktest.ErrorHandler())
	meta := sdktest.BuildReadRegistry(sf.reg)
	sdktest.EntityRoutes(router.Group("/all"), sf.reg, meta, deps.PolicyEngine)
	sdktest.ReportRoutes(router.Group("/reports"), sf.reg, meta, deps.PolicyEngine)
	sdktest.RegisterProcessingRoutes(router.Group(""), sf.reg, retailStepUp{}, nil)
	for _, route := range sdktest.NewRouter(sf.reg).Routes() {
		if path := strings.TrimPrefix(route.Path, "/api/v1"); strings.HasPrefix(path, "/options") {
			router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	for _, document := range sf.reg.Documents() {
		sdktest.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()), document.Build(deps),
			document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}
	bf.router = router
	f := bf

	st, out := callRaw(t, f.router, f.ctx, http.MethodPut, _retailOptionPath, map[string]any{"enabled": true})
	require.Equal(t, 200, st, out)

	m := &moneyFixture{stockFixture: f.stockFixture, router: f.router}
	cashDesk := m.account(t, false, f.organization, f.currency)
	m.cash = cashDesk
	m.postMoney(t, "cash-receipt", "other", 1000000)

	customer := f.addCounterparty(t, "RETAIL-CUST")
	cashierEmp := id.New()
	f.exec(t, "INSERT INTO cat_employees(id,code,name) VALUES ($1,'C1','Кассир Иванова')", cashierEmp)

	posBody := fields{
		"code":             "KKM-001",
		"name":             "ККМ №1 Прилавок",
		"ownerId":          f.organization,
		"currencyId":       f.currency,
		"warehouseId":      f.warehouse,
		"cashDeskId":       cashDesk,
		"retailCustomerId": customer,
		"active":           true,
	}
	posRes := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/pos-registers", posBody, 201)
	posID, err := id.Parse(posRes["id"].(string))
	require.NoError(t, err)

	return &retailFixture{
		binFixture:  f,
		cashDesk:    cashDesk,
		posRegister: posID,
		customer:    customer,
		cashierEmp:  cashierEmp,
	}
}

func (f *retailFixture) setRetailOption(t *testing.T, enabled bool, want int) map[string]any {
	t.Helper()
	st, out := callRaw(t, f.router, f.ctx, http.MethodPut, _retailOptionPath, map[string]any{"enabled": enabled})
	require.Equal(t, want, st, out)
	return out
}

func (f *retailFixture) posPreview(t *testing.T, ctx context.Context, cmd string, body fields, want int) map[string]any {
	t.Helper()
	st, out := callRaw(t, f.router, ctx, http.MethodPost, "/processings/"+content.RetailPOS+"/commands/"+cmd+"/preview", body)
	require.Equal(t, want, st, out)
	return out
}

func (f *retailFixture) posRun(t *testing.T, ctx context.Context, cmd string, body fields, want int) map[string]any {
	t.Helper()
	st, out := callRaw(t, f.router, ctx, http.MethodPost, "/processings/"+content.RetailPOS+"/commands/"+cmd+"/run", body)
	require.Equal(t, want, st, out)
	if want == 200 {
		if res, ok := out["result"].(map[string]any); ok {
			if data, ok := res["data"].(map[string]any); ok {
				return data
			}
		}
	}
	return out
}

func (f *retailFixture) posFundsBalance(t *testing.T) int64 {
	t.Helper()
	var bal int64
	err := f.db.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(SUM(amount), 0)::bigint
		FROM reg_funds_balances
		WHERE organization_id = $1 AND account_type = $2 AND account_id = $3 AND currency_id = $4`,
		f.organization, payments.PosRegister, f.posRegister, f.currency).Scan(&bal)
	require.NoError(t, err)
	return bal
}

func (f *retailFixture) cashDeskBalance(t *testing.T) int64 {
	t.Helper()
	var bal int64
	err := f.db.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(SUM(amount), 0)::bigint
		FROM reg_funds_balances
		WHERE organization_id = $1 AND account_type = $2 AND account_id = $3 AND currency_id = $4`,
		f.organization, payments.CashDesk, f.cashDesk, f.currency).Scan(&bal)
	require.NoError(t, err)
	return bal
}

func (f *retailFixture) stockBalance(t *testing.T, itemID id.ID) int64 {
	t.Helper()
	var qty int64
	err := f.db.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(SUM(quantity), 0)::bigint
		FROM reg_stock_balances
		WHERE organization_id = $1 AND warehouse_id = $2 AND item_id = $3`,
		f.organization, f.warehouse, itemID).Scan(&qty)
	require.NoError(t, err)
	return qty
}

func TestRetailShiftSalesReturnsAndReconciliation(t *testing.T) {
	f := newRetailFixture(t)

	// Receive 10 units @ 1000 RUB into warehouse.
	receiptBody := f.documentBody(goods_receipt.Definition, "ПН-R01")
	receiptBody["goods"] = []fields{{"itemId": f.pads, "quantity": 10, "price": "1000"}}
	receiptBody["postImmediately"] = true
	f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), receiptBody, 201)
	require.Equal(t, int64(10*types.QuantityScale), f.stockBalance(t, f.pads))

	cashierCtx := f.roleUser(t, content.RoleCashier)

	// 1. Open shift as cashier via retail_pos.
	shiftData := f.posRun(t, cashierCtx, "open_shift", fields{
		"posRegisterId": f.posRegister,
		"cashierId":     f.cashierEmp,
	}, 200)
	shiftID := shiftData["id"].(string)
	require.Equal(t, string(retail.ShiftOpen), shiftData["status"])

	// 2. Opening a second shift on the same KKM is rejected.
	f.posRun(t, cashierCtx, "open_shift", fields{"posRegisterId": f.posRegister}, 422)

	// 3. Cash deposit of 1000 RUB from main cash desk to KKM.
	f.posRun(t, cashierCtx, "cash_op", fields{
		"shiftId":       shiftID,
		"cashOperation": string(retail.CashDeposit),
		"cashDeskId":    f.cashDesk,
		"amount":        "100000",
	}, 200)
	require.Equal(t, int64(100000), f.posFundsBalance(t))
	require.Equal(t, int64(900000), f.cashDeskBalance(t))

	// 4. Retail sale of 3 units @ 1500 RUB = 4500 RUB paid mixed: 1500 cash + 2000 card + 1000 SBP.
	saleOut := f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":    shiftID,
		"operation":  string(retail.OperationSale),
		"customerId": f.customer,
		"goods":      []fields{{"itemId": f.pads, "quantity": 3, "price": "150000"}},
		"payments": []fields{
			{"method": string(retail.PaymentCash), "amount": "150000"},
			{"method": string(retail.PaymentCard), "amount": "200000"},
			{"method": string(retail.PaymentSBP), "amount": "100000"},
		},
	}, 200)
	saleReceiptID := saleOut["id"].(string)
	require.Equal(t, int64(7*types.QuantityScale), f.stockBalance(t, f.pads))
	// KKM cash increased by cash portion ONLY (1000 + 1500 = 2500 RUB).
	require.Equal(t, int64(250000), f.posFundsBalance(t))

	// 5. Partial retail return of 1 unit @ 1500 RUB paid 500 cash + 1000 card.
	retOut := f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":           shiftID,
		"operation":         string(retail.OperationReturn),
		"customerId":        f.customer,
		"originalReceiptId": saleReceiptID,
		"goods":             []fields{{"itemId": f.pads, "quantity": 1, "price": "150000"}},
		"payments": []fields{
			{"method": string(retail.PaymentCash), "amount": "50000"},
			{"method": string(retail.PaymentCard), "amount": "100000"},
		},
	}, 200)
	require.NotEmpty(t, retOut["id"])
	require.Equal(t, int64(8*types.QuantityScale), f.stockBalance(t, f.pads))
	require.Equal(t, int64(200000), f.posFundsBalance(t)) // 2500 - 500 = 2000 RUB

	// 6. Over-return (> remaining 2 units) is rejected.
	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":           shiftID,
		"operation":         string(retail.OperationReturn),
		"customerId":        f.customer,
		"originalReceiptId": saleReceiptID,
		"goods":             []fields{{"itemId": f.pads, "quantity": 3, "price": "150000"}},
		"payments":          []fields{{"method": string(retail.PaymentCard), "amount": "450000"}},
	}, 422)

	// 7. Concurrent return race: two requests both try to return 2 units (only 2 left).
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			st, _ := callRaw(t, f.router, cashierCtx, http.MethodPost, "/processings/"+content.RetailPOS+"/commands/checkout/run", fields{
				"shiftId":           shiftID,
				"operation":         string(retail.OperationReturn),
				"customerId":        f.customer,
				"originalReceiptId": saleReceiptID,
				"goods":             []fields{{"itemId": f.pads, "quantity": 2, "price": "150000"}},
				"payments":          []fields{{"method": string(retail.PaymentCard), "amount": "300000"}},
			})
			codes[idx] = st
		}(i)
	}
	wg.Wait()
	okCount, rejectCount := 0, 0
	for _, c := range codes {
		switch c {
		case 200:
			okCount++
		case 422:
			rejectCount++
		}
	}
	require.Equal(t, 1, okCount, "exactly one concurrent return of remaining 2 units should succeed: %v", codes)
	require.Equal(t, 1, rejectCount, "second concurrent return should be rejected with 422: %v", codes)
	require.Equal(t, int64(10*types.QuantityScale), f.stockBalance(t, f.pads))

	// 8. Unposting original sale receipt while posted returns exist is rejected.
	callDocument(t, f.router, cashierCtx, http.MethodPost, documentPath(retail_receipt.Definition)+"/"+saleReceiptID+"/unpost", nil, 422)

	// 9. Cash withdrawal exceeding drawer balance (2000 RUB) is rejected by funds NonNegative guard.
	f.posRun(t, cashierCtx, "cash_op", fields{
		"shiftId":       shiftID,
		"cashOperation": string(retail.CashWithdrawal),
		"cashDeskId":    f.cashDesk,
		"amount":        "250000",
	}, 422)

	// Withdraw 1200 RUB to main cash desk -> 800 RUB left in KKM.
	f.posRun(t, cashierCtx, "cash_op", fields{
		"shiftId":       shiftID,
		"cashOperation": string(retail.CashWithdrawal),
		"cashDeskId":    f.cashDesk,
		"amount":        "120000",
	}, 200)
	require.Equal(t, int64(80000), f.posFundsBalance(t))

	// 10. Create an unposted draft receipt -> closing shift MUST refuse until draft is posted or deleted.
	draftRes := callDocument(t, f.router, cashierCtx, http.MethodPost, documentPath(retail_receipt.Definition), fields{
		"date":       time.Now().Format(time.RFC3339),
		"operation":  string(retail.OperationSale),
		"shiftId":    shiftID,
		"customerId": f.customer,
		"goods":      []fields{{"itemId": f.pads, "quantity": 1, "price": "150000"}},
		"payments":   []fields{{"method": string(retail.PaymentCash), "amount": "150000"}},
	}, 201)
	draftID := draftRes["id"].(string)
	f.posRun(t, cashierCtx, "close_shift", fields{"shiftId": shiftID}, 422)
	// Admin marks draft for deletion (cashier has _process without delete).
	f.call(t, http.MethodDelete, documentPath(retail_receipt.Definition)+"/"+draftID, nil, 204)

	// 11. Close shift and reconcile ALL payment methods!
	closed := f.posRun(t, cashierCtx, "close_shift", fields{"shiftId": shiftID}, 200)
	require.Equal(t, string(retail.ShiftClosed), closed["status"])
	require.Equal(t, float64(150000), closed["salesCash"])
	require.Equal(t, float64(200000), closed["salesCard"])
	require.Equal(t, float64(100000), closed["salesSbp"])
	require.Equal(t, float64(50000), closed["returnsCash"])
	require.Equal(t, float64(400000), closed["returnsCard"]) // 1000 + 3000 from two returns
	require.Equal(t, float64(0), closed["returnsSbp"])
	require.Equal(t, float64(100000), closed["totalCash"])  // 1500 - 500
	require.Equal(t, float64(-200000), closed["totalCard"]) // 2000 - 4000
	require.Equal(t, float64(100000), closed["totalSbp"])   // 1000 - 0
	require.Equal(t, float64(0), closed["totalAmount"])     // 1000 - 2000 + 1000 = 0
	require.Equal(t, float64(100000), closed["cashIn"])
	require.Equal(t, float64(120000), closed["cashOut"])
	require.Equal(t, float64(0), closed["openingCash"])
	require.Equal(t, float64(80000), closed["closingCash"])
	require.Equal(t, int64(80000), f.posFundsBalance(t))

	// 12. Posting a new receipt into a closed shift is rejected.
	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":    shiftID,
		"operation":  string(retail.OperationSale),
		"customerId": f.customer,
		"goods":      []fields{{"itemId": f.pads, "quantity": 1, "price": "150000"}},
		"payments":   []fields{{"method": string(retail.PaymentCash), "amount": "150000"}},
	}, 422)

	// 13. Check reports: trade-retail-sales and trade-funds.
	retailRows := reportItems(t, callReport(t, f.router, cashierCtx, http.MethodPost, "/reports/"+content.RetailSalesReport, fields{
		"select": []string{"shift_id", "status", "total_cash", "total_card", "total_sbp", "closing_cash"},
	}, 200))
	require.Len(t, retailRows, 1)
	require.Equal(t, "Закрыта", retailRows[0]["status"])

	fundsRows := reportItems(t, callReport(t, f.router, cashierCtx, http.MethodPost, "/reports/"+content.FundsReport, fields{
		"select": []string{"account", "amount_closing"},
	}, 200))
	require.GreaterOrEqual(t, len(fundsRows), 2, "trade-funds must show both CashDesk and PosRegister balances")

	// 14. Disabling option «retail» must fail while KKM has 800 RUB balance, then succeed after withdrawing it.
	f.setRetailOption(t, false, 422)
	s2Data := f.posRun(t, cashierCtx, "open_shift", fields{"posRegisterId": f.posRegister}, 200)
	s2ID := s2Data["id"].(string)
	require.Equal(t, float64(80000), s2Data["openingCash"])
	// Also fails while shift is open.
	f.setRetailOption(t, false, 422)
	f.posRun(t, cashierCtx, "cash_op", fields{
		"shiftId":       s2ID,
		"cashOperation": string(retail.CashWithdrawal),
		"cashDeskId":    f.cashDesk,
		"amount":        "80000",
	}, 200)
	f.posRun(t, cashierCtx, "close_shift", fields{"shiftId": s2ID}, 200)
	require.Equal(t, int64(0), f.posFundsBalance(t))
	f.setRetailOption(t, false, 200)

	// 15. Re-enable retail and check print forms for retail_receipt and retail_shift.
	f.setRetailOption(t, true, 200)
	pRouter := f.printRouter(t)
	rec := httptest.NewRecorder()
	pRouter.ServeHTTP(rec, httptest.NewRequestWithContext(f.ctx, http.MethodGet, documentPath(retail_receipt.Definition)+"/"+saleReceiptID+"/print?format=standard", nil))
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Кассовый чек")

	rec = httptest.NewRecorder()
	pRouter.ServeHTTP(rec, httptest.NewRequestWithContext(f.ctx, http.MethodGet, documentPath(retail_shift.Definition)+"/"+shiftID+"/print?format=standard", nil))
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Отчёт о закрытии смены")
}

func (f *retailFixture) closedRetailOrder(t *testing.T) string {
	t.Helper()
	workItem, emp := f.service(t)
	f.exec(t, "UPDATE cat_items SET time_norm=10000 WHERE id=$1", workItem)

	// Stock 5 goods for the work order.
	gr := f.documentBody(goods_receipt.Definition, "ПН-WO-R01")
	gr["goods"] = []fields{{"itemId": f.pads, "quantity": 5, "price": "500"}}
	gr["postImmediately"] = true
	f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), gr, 201)

	// Create in_progress, then transition to completed -> closed: work 6000 RUB + 2 goods @ 2000 = 4000 RUB => Total 10000 RUB.
	woBody := f.documentBody(work_order.Definition, "ЗН-R01")
	woBody["works"] = []fields{{"itemId": workItem, "workCode": 1, "quantity": 1, "price": "600000"}}
	woBody["goods"] = []fields{{"itemId": f.pads, "quantity": 2, "price": "200000"}}
	woBody["performers"] = []fields{{"employeeId": emp, "workCode": 1, "share": 100}}
	woBody["organizationId"], woBody["warehouseId"], woBody["stateId"], woBody["postImmediately"] = f.organization, f.warehouse, workInProgress, true
	woRes := f.call(t, http.MethodPost, documentPath(work_order.Definition), woBody, 201)
	woID := woRes["id"].(string)
	delete(woBody, "postImmediately")
	woBody["works"].([]fields)[0]["lineId"] = woRes["works"].([]any)[0].(fields)["lineId"]
	woBody["goods"].([]fields)[0]["lineId"] = woRes["goods"].([]any)[0].(fields)["lineId"]
	woBody["version"], woBody["stateId"] = woRes["version"], workCompleted
	woRes = f.call(t, http.MethodPut, documentPath(work_order.Definition)+"/"+woID+"/repost", woBody, 200)
	woBody["version"], woBody["stateId"] = woRes["version"], workClosed
	f.call(t, http.MethodPut, documentPath(work_order.Definition)+"/"+woID+"/repost", woBody, 200)

	return woID
}

func TestRetailWorkOrderPaymentNoDoubleRealization(t *testing.T) {
	f := newRetailFixture(t)
	woID := f.closedRetailOrder(t)
	// Snapshot sales & stock right after closing the work order.
	var salesCountBefore int
	var salesRevBefore int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT COUNT(*), COALESCE(SUM(revenue + vat_amount), 0)::bigint FROM reg_sales_movements`).Scan(&salesCountBefore, &salesRevBefore))
	require.Equal(t, int64(1000000), salesRevBefore)
	stockBefore := f.stockBalance(t, f.pads)
	require.Equal(t, int64(3*types.QuantityScale), stockBefore)

	cashierCtx := f.roleUser(t, content.RoleCashier)

	// Open retail shift.
	openOut := f.posRun(t, cashierCtx, "open_shift", fields{"posRegisterId": f.posRegister}, 200)
	shiftID := openOut["id"].(string)

	// Basis entry from work_order -> retail_receipt suggests full unpaid debt (10000 RUB) and empty goods.
	basisOut := callDocument(t, f.router, cashierCtx, http.MethodGet, documentPath(retail_receipt.Definition)+"/based-on/work_order/"+woID, nil, 200)
	require.Equal(t, string(retail.OperationWorkOrderPayment), basisOut["operation"])
	require.Equal(t, shiftID, basisOut["shiftId"])
	require.Equal(t, "1000000", basisOut["totalAmount"])

	// Trying to attach goods to work_order_payment is rejected.
	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":     shiftID,
		"operation":   string(retail.OperationWorkOrderPayment),
		"workOrderId": woID,
		"goods":       []fields{{"itemId": f.pads, "quantity": 1, "price": "100000"}},
		"payments":    []fields{{"method": string(retail.PaymentCash), "amount": "100000"}},
	}, 400)

	// Pay full 10000 RUB via mixed payment: 4000 cash + 3500 card + 2500 SBP.
	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":     shiftID,
		"operation":   string(retail.OperationWorkOrderPayment),
		"workOrderId": woID,
		"payments": []fields{
			{"method": string(retail.PaymentCash), "amount": "400000"},
			{"method": string(retail.PaymentCard), "amount": "350000"},
			{"method": string(retail.PaymentSBP), "amount": "250000"},
		},
	}, 200)

	// CRITICAL ACCEPTANCE CHECK: ZERO duplicate realization in sales or stock!
	var salesCountAfter int
	var salesRevAfter int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT COUNT(*), COALESCE(SUM(revenue + vat_amount), 0)::bigint FROM reg_sales_movements`).Scan(&salesCountAfter, &salesRevAfter))
	require.Equal(t, salesCountBefore, salesCountAfter, "paying a work order via KKM must not create sales movements")
	require.Equal(t, salesRevBefore, salesRevAfter, "paying a work order via KKM must not double revenue")
	require.Equal(t, stockBefore, f.stockBalance(t, f.pads), "paying a work order via KKM must not double stock deduction")

	// KKM cash drawer received 4000 RUB cash ONLY.
	require.Equal(t, int64(400000), f.posFundsBalance(t))

	// Work order debt is now 0!
	woRows := reportItems(t, callReport(t, f.router, f.ctx, http.MethodPost, "/reports/"+content.WorkOrdersReport, fields{
		"select": []string{"work_order_id.number", "paid", "debt"},
	}, 200))
	require.Len(t, woRows, 1)
	require.Equal(t, "1000000", woRows[0]["paid"])
	require.Equal(t, "0", woRows[0]["debt"])

	// Overpaying the already-paid work order is rejected!
	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":     shiftID,
		"operation":   string(retail.OperationWorkOrderPayment),
		"workOrderId": woID,
		"payments":    []fields{{"method": string(retail.PaymentCash), "amount": "100"}},
	}, 422)

	// Partial refund of 1000 RUB cash restores debt to 1000 RUB, still with ZERO sales/stock movements.
	f.posRun(t, cashierCtx, "checkout", fields{
		"shiftId":     shiftID,
		"operation":   string(retail.OperationWorkOrderRefund),
		"workOrderId": woID,
		"payments":    []fields{{"method": string(retail.PaymentCash), "amount": "100000"}},
	}, 200)
	require.Equal(t, int64(300000), f.posFundsBalance(t))
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM reg_sales_movements`).Scan(&salesCountAfter))
	require.Equal(t, salesCountBefore, salesCountAfter)

	// Close shift and verify work order payment totals by payment method.
	closed := f.posRun(t, cashierCtx, "close_shift", fields{"shiftId": shiftID}, 200)
	require.Equal(t, float64(400000), closed["workOrderCash"])
	require.Equal(t, float64(350000), closed["workOrderCard"])
	require.Equal(t, float64(250000), closed["workOrderSbp"])
	require.Equal(t, float64(100000), closed["workOrderRefundCash"])
	require.Equal(t, float64(300000), closed["totalCash"])
	require.Equal(t, float64(350000), closed["totalCard"])
	require.Equal(t, float64(250000), closed["totalSbp"])
	require.Equal(t, float64(900000), closed["totalAmount"])
	require.Equal(t, float64(300000), closed["closingCash"])
}

func TestRetailMonthClosingCostingSameAndCrossMonthReturns(t *testing.T) {
	f := newRetailFixture(t)
	f.exec(t, `UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, f.currency)

	jan10 := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	jan15 := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	jan20 := time.Date(2026, 1, 20, 12, 0, 0, 0, time.UTC)
	jan31 := time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC)
	feb10 := time.Date(2026, 2, 10, 12, 0, 0, 0, time.UTC)
	feb28 := time.Date(2026, 2, 28, 23, 0, 0, 0, time.UTC)
	mar10 := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	mar31 := time.Date(2026, 3, 31, 23, 0, 0, 0, time.UTC)

	// Jan 10: buy 3 units @ 100 RUB (10000 minor units).
	gr := f.documentBody(goods_receipt.Definition, "ПН-MC-1")
	gr["date"] = jan10.Format(time.RFC3339)
	gr["goods"] = []fields{{"itemId": f.pads, "quantity": 3, "price": "10000"}}
	gr["postImmediately"] = true
	f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), gr, 201)

	// Open Jan shift.
	sh1 := f.call(t, http.MethodPost, documentPath(retail_shift.Definition), fields{
		"date": jan15.Format(time.RFC3339), "posRegisterId": f.posRegister, "postImmediately": true,
	}, 201)
	sh1ID := sh1["id"].(string)

	// Jan 15: retail sale 3 @ 150 RUB = 450 RUB (card).
	sale1 := f.call(t, http.MethodPost, documentPath(retail_receipt.Definition), fields{
		"date": jan15.Format(time.RFC3339), "operation": string(retail.OperationSale),
		"shiftId": sh1ID, "customerId": f.customer, "postImmediately": true,
		"goods":    []fields{{"itemId": f.pads, "quantity": 3, "price": "15000"}},
		"payments": []fields{{"method": string(retail.PaymentCard), "amount": "45000"}},
	}, 201)
	sale1ID := sale1["id"].(string)

	// Jan 20: same-month return of 1 @ 150 RUB (card). Net Jan sales = 2 pcs.
	f.call(t, http.MethodPost, documentPath(retail_receipt.Definition), fields{
		"date": jan20.Format(time.RFC3339), "operation": string(retail.OperationReturn),
		"shiftId": sh1ID, "customerId": f.customer, "originalReceiptId": sale1ID, "postImmediately": true,
		"goods":    []fields{{"itemId": f.pads, "quantity": 1, "price": "15000"}},
		"payments": []fields{{"method": string(retail.PaymentCard), "amount": "15000"}},
	}, 201)

	// Close January month closing.
	f.call(t, http.MethodPost, documentPath(month_closing.Definition), fields{
		"date": jan31.Format(time.RFC3339), "organizationId": f.organization, "postImmediately": true,
	}, 201)
	var janQty, janAmt int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(SUM(quantity),0)::bigint, COALESCE(SUM(amount),0)::bigint
		FROM reg_inventory_cost_balances WHERE organization_id=$1 AND warehouse_id=$2 AND item_id=$3`,
		f.organization, f.warehouse, f.pads).Scan(&janQty, &janAmt))
	require.Equal(t, int64(1*types.QuantityScale), janQty)
	require.Equal(t, int64(10000), janAmt)

	// Feb 10: cross-month return of 1 more unit from Jan sale!
	f.call(t, http.MethodPost, documentPath(retail_receipt.Definition), fields{
		"date": feb10.Format(time.RFC3339), "operation": string(retail.OperationReturn),
		"shiftId": sh1ID, "customerId": f.customer, "originalReceiptId": sale1ID, "postImmediately": true,
		"goods":    []fields{{"itemId": f.pads, "quantity": 1, "price": "15000"}},
		"payments": []fields{{"method": string(retail.PaymentCard), "amount": "15000"}},
	}, 201)

	// Close February month closing -> inventory_cost must restore 1 unit @ 100 RUB (closing = 2 units @ 200 RUB)!
	f.call(t, http.MethodPost, documentPath(month_closing.Definition), fields{
		"date": feb28.Format(time.RFC3339), "organizationId": f.organization, "postImmediately": true,
	}, 201)
	var febQty, febAmt int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(SUM(quantity),0)::bigint, COALESCE(SUM(amount),0)::bigint
		FROM reg_inventory_cost_balances WHERE organization_id=$1 AND warehouse_id=$2 AND item_id=$3`,
		f.organization, f.warehouse, f.pads).Scan(&febQty, &febAmt))
	require.Equal(t, int64(2*types.QuantityScale), febQty)
	require.Equal(t, int64(20000), febAmt)

	// Mar 10: sell remaining 2 units -> close March -> inventory_cost closes to (0, 0) without MONTH_CLOSING_STOCK_SHORT!
	f.call(t, http.MethodPost, documentPath(retail_receipt.Definition), fields{
		"date": mar10.Format(time.RFC3339), "operation": string(retail.OperationSale),
		"shiftId": sh1ID, "customerId": f.customer, "postImmediately": true,
		"goods":    []fields{{"itemId": f.pads, "quantity": 2, "price": "15000"}},
		"payments": []fields{{"method": string(retail.PaymentCard), "amount": "30000"}},
	}, 201)
	f.call(t, http.MethodPost, documentPath(month_closing.Definition), fields{
		"date": mar31.Format(time.RFC3339), "organizationId": f.organization, "postImmediately": true,
	}, 201)
	var marQty, marAmt int64
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(SUM(quantity),0)::bigint, COALESCE(SUM(amount),0)::bigint
		FROM reg_inventory_cost_balances WHERE organization_id=$1 AND warehouse_id=$2 AND item_id=$3`,
		f.organization, f.warehouse, f.pads).Scan(&marQty, &marAmt))
	require.Equal(t, int64(0), marQty)
	require.Equal(t, int64(0), marAmt)
}

func TestRetailRoleAccessControl(t *testing.T) {
	f := newRetailFixture(t)
	storekeeper := f.roleUser(t, content.RoleStorekeeper)
	cashier := f.roleUser(t, content.RoleCashier)

	// Storekeeper cannot access POS processing or retail shifts.
	f.posPreview(t, storekeeper, "state", fields{}, 403)
	callDocument(t, f.router, storekeeper, http.MethodGet, documentPath(retail_shift.Definition), nil, 403)

	// Cashier can query POS state and open a shift.
	stateOut := f.posPreview(t, cashier, "state", fields{}, 200)
	data := stateOut["data"].(map[string]any)
	require.Len(t, data["registers"].([]any), 1)
	require.Equal(t, "pos_cash_operation", pos_cash_operation.Definition.Key)
}

func TestRetailPOSWithStorageBinsByCashier(t *testing.T) {
	f := newRetailFixture(t)
	f.enable(t) // enable storage_bins
	// Receive 3 units directly into bin A.
	f.posted(t, goods_receipt.Definition, f.line(3, "binId", f.a))
	f.lies(t, f.a, 3)

	cashier := f.roleUser(t, content.RoleCashier)

	// Cashier can read storage bins to pick them in POS/receipts,
	// while still forbidden from mutating bins, bin_transfer, or bin stock report.
	callDocument(t, f.router, cashier, http.MethodGet, "/all/catalog/storage-bins", nil, 200)
	callDocument(t, f.router, cashier, http.MethodPost, "/all/catalog/storage-bins", fields{"ownerId": f.warehouse, "code": "X", "name": "X"}, 403)
	callDocument(t, f.router, cashier, http.MethodGet, documentPath(bin_transfer.Definition), nil, 403)
	callDocument(t, f.router, cashier, http.MethodPost, "/reports/"+content.BinStockReport, fields{}, 403)

	openRes := f.posRun(t, cashier, "open_shift", fields{"posRegisterId": f.posRegister}, 200)
	shiftID := openRes["id"].(string)

	// Sale from bin A succeeds and reduces bin A stock from 3 to 1.
	saleRes := f.posRun(t, cashier, "checkout", fields{
		"shiftId":    shiftID,
		"operation":  string(retail.OperationSale),
		"customerId": f.customer,
		"goods":      []fields{{"itemId": f.oil, "quantity": 2, "price": "50000", "binId": f.a}},
		"payments":   []fields{{"method": string(retail.PaymentCash), "amount": "100000"}},
	}, 200)
	saleID := saleRes["id"].(string)
	f.lies(t, f.a, 1)

	// Returnable lines include the original sale bin so POS can pre-fill it.
	stateOut := f.posPreview(t, cashier, "state", fields{"posRegisterId": f.posRegister, "originalReceiptId": saleID}, 200)
	retLines := stateOut["data"].(map[string]any)["returnableLines"].([]any)
	require.Len(t, retLines, 1)
	retLine := retLines[0].(map[string]any)
	require.Equal(t, f.a.String(), retLine["binId"])
	require.NotEmpty(t, retLine["binName"])

	// Return 1 unit back to bin A succeeds and restores bin A stock to 2.
	f.posRun(t, cashier, "checkout", fields{
		"shiftId":           shiftID,
		"operation":         string(retail.OperationReturn),
		"customerId":        f.customer,
		"originalReceiptId": saleID,
		"goods":             []fields{{"itemId": f.oil, "quantity": 1, "price": "50000", "binId": f.a}},
		"payments":          []fields{{"method": string(retail.PaymentCash), "amount": "50000"}},
	}, 200)
	f.lies(t, f.a, 2)
}
