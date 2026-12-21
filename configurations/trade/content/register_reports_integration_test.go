//go:build integration

package content_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// reportRouter serves the trade reports through the server's report
// handlers over the read registry the server builds.
func (f *stockFixture) reportRouter(t *testing.T) *gin.Engine {
	t.Helper()
	capture := &contractRouteCapture{}
	sdktest.NewRouter(f.reg, capture)
	require.NotNil(t, capture.routes.Metadata)
	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	reads := postgres.NewAuthorizedReadService(capture.routes.Metadata, policies)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		c.Request = c.Request.WithContext(readaccess.WithService(ctx, reads))
		set := map[string]struct{}{}
		for _, permission := range appctx.GetUser(ctx).Permissions {
			set[permission] = struct{}{}
		}
		c.Set("permissions_set", set)
		c.Next()
	}, middleware.ErrorHandler())
	sdktest.ReportRoutes(router.Group("/reports"), f.reg, capture.routes.Metadata, policies)
	return router
}

func callReport(t *testing.T, router *gin.Engine, ctx context.Context, method, path string, body any, want int) []byte {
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
	require.Equal(t, want, rec.Code, "%.400s", rec.Body.String())
	return rec.Body.Bytes()
}

func reportItems(t *testing.T, data []byte) []map[string]any {
	t.Helper()
	var response struct {
		Items []map[string]any `json:"items"`
	}
	require.NoError(t, json.Unmarshal(data, &response))
	return response.Items
}

func workbookRows(t *testing.T, data []byte) [][]string {
	t.Helper()
	book, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer func() { require.NoError(t, book.Close()) }()
	rows, err := book.GetRows(book.GetSheetName(0), excelize.Options{RawCellValue: true})
	require.NoError(t, err)
	return rows
}

// reportReader may read what the trade reports refer to, and permissions.
func (f *stockFixture) reportReader(permissions ...string) context.Context {
	base := []string{"catalog:item:read", "catalog:warehouse:read", "catalog:counterparty:read", "catalog:organization:read",
		"catalog:contract:read", "catalog:currency:read", "document:customer_order:read"}
	return f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: append(base, permissions...)})
}

// TestTradeRegisterReports: the trade reports through the server's report
// handlers: metadata, the default report of each, grouping and the workbook,
// a fractional quantity, the order shown by its number, opening and closing
// stock, a debt at a date and the organization's RLS.
func TestTradeRegisterReports(t *testing.T) {
	f := newStockFixture(t)
	october := f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(10), Price: 90000, Amount: 900000})
	october.Date = time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)
	require.NoError(t, f.post(october))
	require.NoError(t, f.post(f.receipt(goods_receipt.GoodsLine{ItemID: f.pads, Quantity: pieces(5), Price: 200000, Amount: 1000000})))
	// The order is written and posted through its own routes, so that the
	// report shows its stored number.
	documents := f.settlementRouter(t)
	body := f.documentBody(customer_order.Definition, "ЗК-030")
	body["date"] = "2026-11-21T12:00:00Z"
	body["organizationId"] = f.organization
	body["stateId"] = order_state.Working // in progress: the order reserves
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": "1.25", "reserve": "1.25", "price": "1200", "amount": "1500"}}
	order := callDocument(t, documents, f.ctx, http.MethodPost, documentPath(customer_order.Definition), body, 201)
	callDocument(t, documents, f.ctx, http.MethodPost, documentPath(customer_order.Definition)+"/"+order["id"].(string)+"/post", nil, 200)
	require.NoError(t, f.post(f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(4), Price: 120000, Amount: 480000})))

	router := f.reportRouter(t)
	reader := f.reportReader

	stock := reader("report:"+content.StockBalancesReport+":read", "register:stock:read")
	sales := reader("report:"+content.SalesReport+":read", "register:sales:read")
	debts := reader("report:"+content.CustomerSettlementsReport+":read", "register:customer_settlements:read")
	november := map[string]any{schema.ParamFromDate: "2026-11-01", schema.ParamToDate: "2026-11-30"}
	stockPath := "/reports/" + content.StockBalancesReport

	var meta struct {
		Columns []struct {
			Key         string `json:"key"`
			RefIDKey    string `json:"refIdKey"`
			RefRoute    string `json:"refRoute"`
			RefCategory string `json:"refCategory"`
		} `json:"columns"`
		Filters []struct {
			Key string `json:"key"`
		} `json:"filters"`
	}
	require.NoError(t, json.Unmarshal(callReport(t, router, stock, http.MethodGet, stockPath+"/metadata", nil, 200), &meta))
	columns := map[string]string{}
	for _, c := range meta.Columns {
		columns[c.Key] = c.RefCategory + ":" + c.RefIDKey
	}
	require.Equal(t, "document:customer_order_id", columns["customer_order_id__number"], "the order is shown by its number")
	require.Equal(t, "catalog:item_id", columns["item_id__name"])
	require.Contains(t, columns, "quantity_opening")
	require.Equal(t, []string{schema.ParamFromDate, schema.ParamToDate}, []string{meta.Filters[0].Key, meta.Filters[1].Key})
	callReport(t, router, reader(), http.MethodGet, stockPath+"/metadata", nil, 403)
	callReport(t, router, reader("report:"+content.StockBalancesReport+":read"), http.MethodGet, stockPath+"/metadata", nil, 403)
	callReport(t, router, reader("report:"+content.StockBalancesReport+":read"), http.MethodPost, stockPath, map[string]any{"filters": november}, 403)

	// The default report: every field, references by their presentation.
	rows := reportItems(t, callReport(t, router, stock, http.MethodPost, stockPath, map[string]any{"filters": november}, 200))
	byLine := map[string]map[string]any{}
	for _, row := range rows {
		number, _ := row["customer_order_id__number"].(string)
		byLine[fmt.Sprint(row["item_id__name"])+"|"+number] = row
	}
	free := byLine["Масло 5W-30|"]
	require.Equal(t, []any{"10", "0", "5.25", "4.75"}, []any{free["quantity_opening"], free["quantity_receipt"], free["quantity_expense"], free["quantity_closing"]},
		"October's stock opens November; the reserve and the sale leave the free stock")
	reserved := byLine["Масло 5W-30|ЗК-030"]
	require.NotNil(t, reserved, "the order is shown by its number: %v", rows)
	require.Equal(t, []any{"0", "1.25", "0", "1.25"}, []any{reserved["quantity_opening"], reserved["quantity_receipt"], reserved["quantity_expense"], reserved["quantity_closing"]})
	opened := reportItems(t, callReport(t, router, stock, http.MethodPost, stockPath, map[string]any{
		"select": []string{"customer_order_id", "customer_order_id.number", "quantity_closing"}, "filters": november,
		"advancedFilters": []map[string]any{{"field": "customer_order_id", "operator": "eq", "value": order["id"]}}}, 200))
	require.Equal(t, []map[string]any{{"customer_order_id": order["id"], "customer_order_id__number": "ЗК-030", "quantity_closing": "1.25"}}, opened,
		"the order's row opens the order")
	require.Equal(t, "5", byLine["Колодки|"]["quantity_closing"])

	var grouped struct {
		Rows []struct {
			Kind   string         `json:"kind"`
			Label  string         `json:"label"`
			Count  int            `json:"count"`
			Totals map[string]any `json:"totals"`
			Item   map[string]any `json:"item"`
		} `json:"rows"`
	}
	require.NoError(t, json.Unmarshal(callReport(t, router, stock, http.MethodPost, stockPath+"/grouped?groupBy=item_id__name",
		map[string]any{"select": []string{"item_id.name", "customer_order_id.number", "quantity_closing"}, "filters": november}, 200), &grouped))
	var oil []string
	for i, row := range grouped.Rows {
		if row.Kind == "group" && row.Label == "Масло 5W-30" {
			require.Equal(t, 2, row.Count, "the free and the reserved stock")
			require.EqualValues(t, 6, row.Totals["quantity_closing"], "4.75 + 1.25")
			for _, line := range grouped.Rows[i+1 : i+1+row.Count] {
				oil = append(oil, fmt.Sprint(line.Item["quantity_closing"]))
			}
		}
	}
	require.ElementsMatch(t, []string{"4.75", "1.25"}, oil, "%+v", grouped.Rows)

	workbook := workbookRows(t, callReport(t, router, stock, http.MethodPost, stockPath+"/export?format=xlsx",
		map[string]any{"select": []string{"item_id.name", "customer_order_id.number", "quantity_closing"}, "filters": november}, 200))
	require.True(t, slices.ContainsFunc(workbook, func(row []string) bool {
		return slices.Contains(row, "ЗК-030") && slices.Contains(row, "1.25")
	}), "the workbook holds 1.25 for the order: %v", workbook)

	salesPath := "/reports/" + content.SalesReport
	for _, path := range []string{salesPath, "/reports/" + content.CustomerSettlementsReport} {
		ctx := sales
		if strings.Contains(path, "settlements") {
			ctx = debts
		}
		require.NotEmpty(t, reportItems(t, callReport(t, router, ctx, http.MethodPost, path, map[string]any{}, 200)), path)
	}
	sold := reportItems(t, callReport(t, router, sales, http.MethodPost, salesPath, map[string]any{"select": []string{"item_id.name", "quantity_turnover", "revenue_turnover"}, "filters": november}, 200))
	require.Len(t, sold, 1)
	require.Equal(t, "4", sold[0]["quantity_turnover"])
	require.Equal(t, "480000", sold[0]["revenue_turnover"])
	require.Equal(t, "RUB", sold[0]["currency_code"])

	// A hidden field stays out of the workbook and of the group totals.
	noCost := withSecurityProfile(sales, nil, map[string]*security.FieldPolicy{"sales:read": {AllowedFields: []string{"*", "-cost"}}})
	header := workbookRows(t, callReport(t, router, noCost, http.MethodPost, salesPath+"/export?format=xlsx",
		map[string]any{"select": []string{"item_id.name", "quantity_turnover"}, "filters": november}, 200))
	require.False(t, slices.ContainsFunc(header, func(row []string) bool {
		return slices.ContainsFunc(row, func(cell string) bool { return strings.Contains(cell, "Себестоимость") })
	}), "%v", header)
	totals := callReport(t, router, noCost, http.MethodPost, salesPath+"/grouped?groupBy=item_id__name",
		map[string]any{"select": []string{"item_id.name", "quantity_turnover"}, "filters": november}, 200)
	require.NotContains(t, string(totals), "cost_turnover")
	callReport(t, router, noCost, http.MethodPost, salesPath, map[string]any{"select": []string{"cost_turnover"}, "filters": november}, 403)

	debtsPath := "/reports/" + content.CustomerSettlementsReport
	query := map[string]any{"select": []string{"counterparty_id.name", "amount"}}
	owed := reportItems(t, callReport(t, router, debts, http.MethodPost, debtsPath, query, 200))
	require.Len(t, owed, 1)
	require.Equal(t, "480000", owed[0]["amount"], "the sale is owed")
	at := func(day string) []map[string]any {
		return reportItems(t, callReport(t, router, debts, http.MethodPost, debtsPath, map[string]any{"select": []string{"counterparty_id.name", "amount"}, "filters": map[string]any{schema.ParamAsOfDate: day}}, 200))
	}
	require.Empty(t, at("2026-11-21"), "nothing is owed before the sale of November 22")
	require.Equal(t, "480000", at("2026-11-22")[0]["amount"], "the day of the sale counts")
	orgB := f.addOrganization(t, "ORG-B")
	require.Empty(t, reportItems(t, callReport(t, router, withSecurityProfile(debts, map[string][]string{"organization": {orgB.String()}}, nil), http.MethodPost, debtsPath, query, 200)),
		"another organization's debts are hidden")
	require.Len(t, reportItems(t, callReport(t, router, withSecurityProfile(debts, map[string][]string{"organization": {f.organization.String()}}, nil), http.MethodPost, debtsPath, query, 200)), 1)
}
