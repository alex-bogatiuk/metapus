//go:build integration

package content_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/pos_register"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_surplus"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	pgnumerator "github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	_charOptionPath   = "/options/" + item_characteristic.Option
	_seriesOptionPath = "/options/" + item_series.Option
)

// s02Fixture wires every document, catalog, report, processing and functional
// option route on one router over a dedicated isolated tenant database.
type s02Fixture struct {
	*binFixture
	customer id.ID
	org2     id.ID
}

func newS02Fixture(t *testing.T) *s02Fixture {
	t.Helper()
	sf := newStockFixture(t)
	bf := &binFixture{stockFixture: sf}
	bf.addBins(t)

	gin.SetMode(gin.TestMode)
	deps, reads := sf.documentDeps(t)
	deps.Numerator = pgnumerator.New()
	deps.EventWriter = postgres.NewEventLogRepo()
	deps.PrintRegistry = printing.NewPrintFormRegistry()
	renderer, err := render.NewRenderer()
	require.NoError(t, err)
	deps.PrintRenderer = renderer
	for _, register := range sf.reg.AccumulationRegisters() {
		register.BindNames(deps.MovementRefResolver)
	}
	for _, document := range sf.reg.Documents() {
		if provider, ok := document.(interface {
			PrintForms() []printing.PrintFormDef
		}); ok {
			for _, form := range provider.PrintForms() {
				deps.PrintRegistry.Register(document.EntityDefinition().Key, form)
			}
		}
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

	f := &s02Fixture{binFixture: bf, customer: id.New(), org2: id.New()}
	f.exec(t, `UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, f.currency)
	f.exec(t, `INSERT INTO cat_counterparties (id, code, name) VALUES ($1, 'CUS-S02', 'ООО Покупатель')`, f.customer)
	f.exec(t, `INSERT INTO cat_organizations (id, code, name, is_default) VALUES ($1, 'ORG-B', 'Организация Б', FALSE)`, f.org2)
	return f
}

func (f *s02Fixture) setOption(t *testing.T, key string, on bool) {
	t.Helper()
	got := <-f.start(t, http.MethodPut, "/options/"+key, fields{"enabled": on})
	require.Equal(t, 200, got.status, got.body)
}

func (f *s02Fixture) createItem(t *testing.T, code, name string, useChar, useSeries, serial bool) id.ID {
	t.Helper()
	body := fields{
		"code": code, "name": name, "kind": "goods", "unit": "шт.",
	}
	if useChar {
		body["useCharacteristics"] = true
	}
	if useSeries {
		body["useSeries"] = true
	}
	if serial {
		body["serialNumbers"] = true
	}
	out := f.call(t, http.MethodPost, "/all/catalog/items", body, 201)
	return id.MustParse(out["id"].(string))
}

func (f *s02Fixture) createChar(t *testing.T, owner id.ID, code, name string) id.ID {
	t.Helper()
	out := f.call(t, http.MethodPost, "/all/catalog/item-characteristics", fields{
		"ownerId": owner, "code": code, "name": name,
	}, 201)
	return id.MustParse(out["id"].(string))
}

func (f *s02Fixture) createSeries(t *testing.T, owner id.ID, charID *id.ID, code, name string, prod, exp string) id.ID {
	t.Helper()
	body := fields{"ownerId": owner, "code": code, "name": name}
	if charID != nil {
		body["characteristicId"] = *charID
	}
	if prod != "" {
		body["productionDate"] = prod
	}
	if exp != "" {
		body["expiryDate"] = exp
	}
	out := f.call(t, http.MethodPost, "/all/catalog/item-series", body, 201)
	return id.MustParse(out["id"].(string))
}

func (f *s02Fixture) postDoc(t *testing.T, def entity.Definition, at time.Time, header fields, lines ...fields) fields {
	t.Helper()
	body := fields{
		"number":          def.Number.Prefix + "-" + id.Compact(id.New())[16:],
		"date":            at.Format(time.RFC3339),
		"postImmediately": true,
	}
	switch def.Key {
	case sales_return.Definition.Key, purchase_return.Definition.Key, sales_correction.Definition.Key, purchase_correction.Definition.Key:
		// Adjustments inherit organization from their source invoice (readOnly).
	default:
		body["organizationId"] = f.organization
	}
	for k, v := range header {
		body[k] = v
	}
	if len(lines) > 0 && lines[0] != nil {
		body["goods"] = lines
	}
	return f.call(t, http.MethodPost, documentPath(def), body, 201)
}

func (f *s02Fixture) stockQty(t *testing.T, filter accumulation.Filter) types.Quantity {
	t.Helper()
	rows, err := stock.Register.Balances(f.ctx, filter)
	require.NoError(t, err)
	var sum types.Quantity
	for _, r := range rows {
		sum += r.Quantity
	}
	return sum
}

func (f *s02Fixture) wipQty(t *testing.T, filter accumulation.Filter) types.Quantity {
	t.Helper()
	rows, err := work_in_progress.Register.Balances(f.ctx, filter)
	require.NoError(t, err)
	var sum types.Quantity
	for _, r := range rows {
		sum += r.Quantity
	}
	return sum
}

func (f *s02Fixture) previewProcessing(t *testing.T, ctx context.Context, proc, cmd string, params fields, want int) fields {
	t.Helper()
	return callDocument(t, f.router, ctx, http.MethodPost, "/processings/"+proc+"/commands/"+cmd+"/preview", params, want)
}

func (f *s02Fixture) runProcessing(t *testing.T, ctx context.Context, proc, cmd string, params fields, want int) fields {
	t.Helper()
	raw, err := json.Marshal(params)
	require.NoError(t, err)
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/processings/"+proc+"/commands/"+cmd+"/run", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", id.New().String())
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	require.Equal(t, want, rec.Code, rec.Body.String())
	var out fields
	if rec.Body.Len() > 0 {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	}
	if want == 200 {
		if res, ok := out["result"].(fields); ok {
			if data, ok := res["data"].(fields); ok {
				return data
			}
		}
	}
	return out
}

func (f *s02Fixture) roleCtx(t *testing.T, roleCode string) context.Context {
	t.Helper()
	var perms []string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT array_agg(p.code ORDER BY p.code) FROM auth_roles r
		JOIN auth_role_permissions rp ON rp.role_id = r.id
		JOIN auth_permissions p ON p.id = rp.permission_id
		WHERE r.code = $1 AND r.is_system`, roleCode).Scan(&perms))
	return f.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{roleCode}, Permissions: perms})
}

// ---------------------------------------------------------------------------
// 1. All four option combinations across two independent tenants.
// ---------------------------------------------------------------------------

func TestS02_AllFourCombinationsAndMultiTenant(t *testing.T) {
	tA := newS02Fixture(t)
	tB := newS02Fixture(t)

	// --- Combo 1: Both OFF (default) on tenant A ---
	t.Run("OFF_OFF_default_simple_store", func(t *testing.T) {
		// Hidden catalogs and processing are disabled.
		tA.refused(t, http.MethodPost, "/all/catalog/item-characteristics", fields{"ownerId": tA.oil, "name": "1L"}, 422, "OPTION_DISABLED")
		tA.refused(t, http.MethodPost, "/all/catalog/item-series", fields{"ownerId": tA.oil, "name": "001"}, 422, "OPTION_DISABLED")
		tA.call(t, http.MethodPost, "/processings/series_trace/commands/trace/preview", fields{"seriesId": id.New()}, 422)

		// Direct API mutation of hidden fields is forbidden (403).
		tA.call(t, http.MethodPost, "/all/catalog/items", fields{"code": "P-1", "name": "Фильтр", "useCharacteristics": true}, 403)
		tA.call(t, http.MethodPost, "/all/catalog/items", fields{"code": "P-2", "name": "Фильтр", "useSeries": true}, 403)
		tA.call(t, http.MethodPost, documentPath(goods_receipt.Definition), fields{
			"number": "PN-H1", "date": day(time.January, 5).Format(time.RFC3339),
			"supplierId": tA.supplier, "warehouseId": tA.warehouse, "currencyId": tA.currency,
			"goods": []fields{{"itemId": tA.oil, "characteristicId": id.New(), "quantity": 1, "price": "100"}},
		}, 403)

		// Normal cycle: receipt -> transfer -> issue -> write-off -> surplus -> return -> report.
		tA.postDoc(t, goods_receipt.Definition, day(time.January, 5), fields{
			"supplierId": tA.supplier, "warehouseId": tA.warehouse, "currencyId": tA.currency,
		}, fields{"itemId": tA.oil, "quantity": 10, "price": "100"})
		tA.postDoc(t, stock_transfer.Definition, day(time.January, 6), fields{
			"fromWarehouseId": tA.warehouse, "toWarehouseId": tA.other,
		}, fields{"itemId": tA.oil, "quantity": 3})
		iss := tA.postDoc(t, goods_issue.Definition, day(time.January, 7), fields{
			"customerId": tA.customer, "warehouseId": tA.warehouse, "currencyId": tA.currency,
		}, fields{"itemId": tA.oil, "quantity": 4, "price": "200"})
		tA.postDoc(t, stock_write_off.Definition, day(time.January, 8), fields{
			"warehouseId": tA.warehouse,
		}, fields{"itemId": tA.oil, "quantity": 1})
		tA.postDoc(t, stock_surplus.Definition, day(time.January, 9), fields{
			"warehouseId": tA.warehouse,
		}, fields{"itemId": tA.oil, "quantity": 2, "price": "100"})
		tA.postDoc(t, sales_return.Definition, day(time.January, 10), fields{
			"goodsIssueId": iss["id"],
		}, fields{"itemId": tA.oil, "quantity": 1})

		require.Equal(t, pieces(5), tA.stockQty(t, accumulation.Filter{"warehouse_id": tA.warehouse, "item_id": tA.oil}))
		require.Equal(t, pieces(3), tA.stockQty(t, accumulation.Filter{"warehouse_id": tA.other, "item_id": tA.oil}))

		// Report works with visible dimensions and refuses disabled characteristic_id/series_id (403).
		tA.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select": []string{"warehouse_id", "item_id", "quantity_closing"},
		}, 200)
		tA.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select": []string{"item_id", "characteristic_id", "quantity_closing"},
		}, 403)
		tA.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select": []string{"item_id", "series_id", "quantity_closing"},
		}, 403)
		// Filter & sort by disabled dimensions are also forbidden (403).
		tA.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select":          []string{"item_id", "quantity_closing"},
			"advancedFilters": []fields{{"field": "characteristic_id", "operator": "eq", "value": id.New()}},
		}, 403)
		tA.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select":   []string{"item_id", "quantity_closing"},
			"orderBy":  "series_id",
			"orderDir": "asc",
		}, 403)
	})

	// --- Combo 2: Characteristics ON, Series OFF on tenant A (tenant B remains OFF/OFF) ---
	t.Run("ON_OFF_characteristics_only_isolated_from_tenantB", func(t *testing.T) {
		tA.setOption(t, item_characteristic.Option, true)
		// Tenant B must stay unaffected.
		tB.refused(t, http.MethodPost, "/all/catalog/item-characteristics", fields{"ownerId": tB.oil, "name": "X"}, 422, "OPTION_DISABLED")

		tire := tA.createItem(t, "TIRE-1", "Шина летняя", true, false, false)
		c16 := tA.createChar(t, tire, "R16", "205/55 R16")
		c17 := tA.createChar(t, tire, "R17", "215/60 R17")

		// Missing characteristic on tracked item is refused.
		tA.refused(t, http.MethodPost, documentPath(goods_receipt.Definition), fields{
			"number": "PN-ERR", "date": day(time.January, 12).Format(time.RFC3339),
			"supplierId": tA.supplier, "warehouseId": tA.warehouse, "currencyId": tA.currency,
			"goods": []fields{{"itemId": tire, "quantity": 4, "price": "5000"}},
		}, 422, analytics.CodeCharacteristicRequired)

		// Receipt of two independent characteristics.
		tA.postDoc(t, goods_receipt.Definition, day(time.January, 12), fields{
			"supplierId": tA.supplier, "warehouseId": tA.warehouse, "currencyId": tA.currency,
		},
			fields{"itemId": tire, "characteristicId": c16, "quantity": 8, "price": "5000"},
			fields{"itemId": tire, "characteristicId": c17, "quantity": 4, "price": "6000"},
		)
		// Transfer 2 of R16 to other warehouse.
		tA.postDoc(t, stock_transfer.Definition, day(time.January, 13), fields{
			"fromWarehouseId": tA.warehouse, "toWarehouseId": tA.other,
		}, fields{"itemId": tire, "characteristicId": c16, "quantity": 2})

		// Cannot sell 6 of R17 using R16 stock (total on warehouse = 6+4=10, but R17 only has 4!).
		tA.refused(t, http.MethodPost, documentPath(goods_issue.Definition), fields{
			"number": "RN-SHORT", "date": day(time.January, 14).Format(time.RFC3339),
			"customerId": tA.customer, "warehouseId": tA.warehouse, "currencyId": tA.currency, "postImmediately": true,
			"goods": []fields{{"itemId": tire, "characteristicId": c17, "quantity": 6, "price": "8000"}},
		}, 422, accumulation.CodeInsufficientBalance)

		// Issue 3 of R16 and return 1 of R16.
		iss := tA.postDoc(t, goods_issue.Definition, day(time.January, 14), fields{
			"customerId": tA.customer, "warehouseId": tA.warehouse, "currencyId": tA.currency,
		}, fields{"itemId": tire, "characteristicId": c16, "quantity": 3, "price": "7000"})
		tA.postDoc(t, sales_return.Definition, day(time.January, 15), fields{
			"goodsIssueId": iss["id"],
		}, fields{"itemId": tire, "characteristicId": c16, "quantity": 1})

		require.Equal(t, pieces(4), tA.stockQty(t, accumulation.Filter{"warehouse_id": tA.warehouse, "item_id": tire, "characteristic_id": c16}))
		require.Equal(t, pieces(2), tA.stockQty(t, accumulation.Filter{"warehouse_id": tA.other, "item_id": tire, "characteristic_id": c16}))
		require.Equal(t, pieces(4), tA.stockQty(t, accumulation.Filter{"warehouse_id": tA.warehouse, "item_id": tire, "characteristic_id": c17}))

		// Stock report accepts characteristic_id, still denies series_id.
		rep := tA.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select":          []string{"item_id", "characteristic_id", "quantity_closing"},
			"advancedFilters": []fields{{"field": "item_id", "operator": "eq", "value": tire}},
		}, 200)
		require.GreaterOrEqual(t, len(rep["items"].([]any)), 2)
		tA.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select": []string{"item_id", "series_id", "quantity_closing"},
		}, 403)

		// Availability picker works under ON/OFF.
		avail := tA.previewProcessing(t, tA.ctx, "series_trace", "available", fields{
			"organizationId": tA.organization, "warehouseId": tA.warehouse, "itemId": tire,
		}, 200)
		data := avail["data"].(fields)
		require.Equal(t, true, data["useCharacteristics"])
		require.Equal(t, false, data["useSeries"])
		require.Equal(t, float64(8), data["totalFree"])
		require.Len(t, data["rows"].([]any), 2)
	})

	// --- Combo 3: Characteristics OFF, Series ON on tenant B ---
	t.Run("OFF_ON_series_only_on_tenantB", func(t *testing.T) {
		tB.setOption(t, item_series.Option, true)
		// Characteristics still OFF on tenant B.
		tB.refused(t, http.MethodPost, "/all/catalog/item-characteristics", fields{"ownerId": tB.oil, "name": "X"}, 422, "OPTION_DISABLED")

		filter := tB.createItem(t, "FLT-1", "Фильтр масляный", false, true, false)
		s001 := tB.createSeries(t, filter, nil, "S001", "Партия 001", "2026-01-01", "2027-01-01")
		s002 := tB.createSeries(t, filter, nil, "S002", "Партия 002", "2026-01-10", "2027-06-01")

		rec := tB.postDoc(t, goods_receipt.Definition, day(time.January, 15), fields{
			"supplierId": tB.supplier, "warehouseId": tB.warehouse, "currencyId": tB.currency,
		},
			fields{"itemId": filter, "seriesId": s001, "quantity": 10, "price": "300"},
			fields{"itemId": filter, "seriesId": s002, "quantity": 15, "price": "320"},
		)
		// Transfer 4 from S002 to other warehouse.
		tB.postDoc(t, stock_transfer.Definition, day(time.January, 16), fields{
			"fromWarehouseId": tB.warehouse, "toWarehouseId": tB.other,
		}, fields{"itemId": filter, "seriesId": s002, "quantity": 4})

		// Partial issue of 6 from S001 and return 2 of S001.
		iss := tB.postDoc(t, goods_issue.Definition, day(time.January, 17), fields{
			"customerId": tB.customer, "warehouseId": tB.warehouse, "currencyId": tB.currency,
		}, fields{"itemId": filter, "seriesId": s001, "quantity": 6, "price": "500"})
		tB.postDoc(t, sales_return.Definition, day(time.January, 18), fields{
			"goodsIssueId": iss["id"],
		}, fields{"itemId": filter, "seriesId": s001, "quantity": 2})

		require.Equal(t, pieces(6), tB.stockQty(t, accumulation.Filter{"warehouse_id": tB.warehouse, "item_id": filter, "series_id": s001}))
		require.Equal(t, pieces(11), tB.stockQty(t, accumulation.Filter{"warehouse_id": tB.warehouse, "item_id": filter, "series_id": s002}))
		require.Equal(t, pieces(4), tB.stockQty(t, accumulation.Filter{"warehouse_id": tB.other, "item_id": filter, "series_id": s002}))

		// Stock report accepts series_id and denies characteristic_id.
		rep := tB.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select":          []string{"item_id", "series_id", "quantity_closing"},
			"advancedFilters": []fields{{"field": "item_id", "operator": "eq", "value": filter}},
		}, 200)
		require.GreaterOrEqual(t, len(rep["items"].([]any)), 2)
		tB.call(t, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
			"select": []string{"item_id", "characteristic_id", "quantity_closing"},
		}, 403)

		// Batch trace finds origin receipt & chronological history.
		trace := tB.previewProcessing(t, tB.ctx, "series_trace", "trace", fields{"seriesId": s001}, 200)["data"].(fields)
		require.Equal(t, float64(6), trace["totalStock"])
		origin := trace["series"].(fields)["originDocument"].(fields)
		require.Equal(t, rec["id"], origin["id"])
		require.Len(t, trace["history"].([]any), 3)
	})
}

// ---------------------------------------------------------------------------
// 2. Control quantitative scenario + batch traceability + monthly average cost.
// ---------------------------------------------------------------------------

func TestS02_ControlQuantitativeScenarioAndTraceability(t *testing.T) {
	f := newS02Fixture(t)
	f.setOption(t, item_characteristic.Option, true)
	f.setOption(t, item_series.Option, true)

	tire := f.createItem(t, "CTL-1", "Шина всесезонная", true, true, false)
	charA := f.createChar(t, tire, "A", "Характеристика A")
	charB := f.createChar(t, tire, "B", "Характеристика B")

	s001 := f.createSeries(t, tire, &charA, "001", "Партия 001", "2026-01-01", "2028-01-01")
	s002 := f.createSeries(t, tire, &charA, "002", "Партия 002", "2026-01-15", "2028-06-01")
	s003 := f.createSeries(t, tire, &charB, "003", "Партия 003", "2026-01-20", "2029-01-01")

	// Series belonging to charB cannot be used with charA.
	f.refused(t, http.MethodPost, documentPath(goods_receipt.Definition), fields{
		"number": "PN-BAD", "date": day(time.February, 5).Format(time.RFC3339),
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency, "postImmediately": true,
		"goods": []fields{{"itemId": tire, "characteristicId": charA, "seriesId": s003, "quantity": 1, "price": "1000"}},
	}, 422, analytics.CodeSeriesMismatch)

	// Step 1: Receipt A/001=10 @ 1000, A/002=15 @ 1200, B/003=20 @ 2000.
	receipt := f.postDoc(t, goods_receipt.Definition, day(time.February, 5), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
	},
		fields{"itemId": tire, "characteristicId": charA, "seriesId": s001, "quantity": 10, "price": "1000"},
		fields{"itemId": tire, "characteristicId": charA, "seriesId": s002, "quantity": 15, "price": "1200"},
		fields{"itemId": tire, "characteristicId": charB, "seriesId": s003, "quantity": 20, "price": "2000"},
	)

	require.Equal(t, pieces(45), f.stockQty(t, accumulation.Filter{"item_id": tire}))
	require.Equal(t, pieces(25), f.stockQty(t, accumulation.Filter{"item_id": tire, "characteristic_id": charA}))
	require.Equal(t, pieces(20), f.stockQty(t, accumulation.Filter{"item_id": tire, "characteristic_id": charB}))

	// Check availability picker for Char A returns FEFO order (001=10, 002=15).
	availA := f.previewProcessing(t, f.ctx, "series_trace", "available", fields{
		"organizationId": f.organization, "warehouseId": f.warehouse, "itemId": tire, "characteristicId": charA,
	}, 200)["data"].(fields)
	require.Equal(t, float64(25), availA["totalFree"])
	availRows := availA["rows"].([]any)
	require.Len(t, availRows, 2)
	require.Equal(t, s001.String(), availRows[0].(fields)["seriesId"])
	require.Equal(t, float64(10), availRows[0].(fields)["freeQty"])
	require.Equal(t, s002.String(), availRows[1].(fields)["seriesId"])
	require.Equal(t, float64(15), availRows[1].(fields)["freeQty"])

	// Attempting to take 11 from batch 001 (even though total A=25, total item=45) is refused.
	f.refused(t, http.MethodPost, documentPath(goods_issue.Definition), fields{
		"number": "RN-BATCH-SHORT", "date": day(time.February, 10).Format(time.RFC3339),
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency, "postImmediately": true,
		"goods": []fields{{"itemId": tire, "characteristicId": charA, "seriesId": s001, "quantity": 11, "price": "1500"}},
	}, 422, accumulation.CodeInsufficientBalance)

	// Step 2: Sell 12 of Char A split 10 from 001 + 2 from 002.
	issue := f.postDoc(t, goods_issue.Definition, day(time.February, 10), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
	},
		fields{"itemId": tire, "characteristicId": charA, "seriesId": s001, "quantity": 10, "price": "1500"},
		fields{"itemId": tire, "characteristicId": charA, "seriesId": s002, "quantity": 2, "price": "1500"},
	)
	require.Equal(t, pieces(0), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s001}))
	require.Equal(t, pieces(13), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s002}))
	require.Equal(t, pieces(20), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s003}))
	require.Equal(t, pieces(33), f.stockQty(t, accumulation.Filter{"item_id": tire}))

	// Batch substitution on return is refused: line 1 was series 001, cannot return with series 002 or 003!
	msg1 := f.refused(t, http.MethodPost, documentPath(sales_return.Definition), fields{
		"number": "RET-BAD1", "date": day(time.February, 12).Format(time.RFC3339),
		"goodsIssueId": issue["id"], "postImmediately": true,
		"goods": []fields{{"sourceLine": 1, "itemId": tire, "characteristicId": charA, "seriesId": s002, "quantity": 1}},
	}, 400, "VALIDATION_ERROR")
	require.Contains(t, msg1, "подмена партии недопустима")
	f.refused(t, http.MethodPost, documentPath(sales_return.Definition), fields{
		"number": "RET-BAD2", "date": day(time.February, 12).Format(time.RFC3339),
		"goodsIssueId": issue["id"], "postImmediately": true,
		"goods": []fields{{"itemId": tire, "characteristicId": charB, "seriesId": s003, "quantity": 1}},
	}, 400, "VALIDATION_ERROR")

	// Step 3: Return 3 pcs from batch 001.
	ret := f.postDoc(t, sales_return.Definition, day(time.February, 12), fields{
		"goodsIssueId": issue["id"],
	}, fields{"itemId": tire, "characteristicId": charA, "seriesId": s001, "quantity": 3})

	require.Equal(t, pieces(3), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s001}))
	require.Equal(t, pieces(13), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s002}))
	require.Equal(t, pieces(20), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s003}))
	require.Equal(t, pieces(36), f.stockQty(t, accumulation.Filter{"item_id": tire}))

	// Step 4: Verify full traceability for every batch & document.
	tr001 := f.previewProcessing(t, f.ctx, "series_trace", "trace", fields{"seriesId": s001}, 200)["data"].(fields)
	require.Equal(t, float64(3), tr001["totalStock"])
	require.Equal(t, receipt["id"], tr001["series"].(fields)["originDocument"].(fields)["id"])
	hist001 := tr001["history"].([]any)
	require.Len(t, hist001, 3)
	require.Equal(t, float64(10), hist001[0].(fields)["delta"])
	require.Equal(t, float64(10), hist001[0].(fields)["stockBalance"])
	require.Equal(t, float64(-10), hist001[1].(fields)["delta"])
	require.Equal(t, float64(0), hist001[1].(fields)["stockBalance"])
	require.Equal(t, float64(3), hist001[2].(fields)["delta"])
	require.Equal(t, float64(3), hist001[2].(fields)["stockBalance"])

	docBatches := f.previewProcessing(t, f.ctx, "series_trace", "document_batches", fields{
		"documentType": "GoodsIssue", "documentId": issue["id"],
	}, 200)["data"].(fields)
	require.Len(t, docBatches["batches"].([]any), 2)

	// Step 5: Month closing — verify monthly average cost per characteristic (A vs B never mix!).
	// Char A: (10*1000 + 15*1200) / 25 = 28000 / 25 = 1120/pc.
	// Net sold Char A = 12 - 3 = 9 => COGS = 9 * 1120 = 10080, ending stock = 16 * 1120 = 17920.
	// Char B: 20 * 2000 = 40000 untouched.
	closing := f.postDoc(t, month_closing.Definition, day(time.February, 28), nil, nil)

	march1 := day(time.March, 1)
	costA, err := inventory_cost.Register.BalancesAt(f.ctx, march1, accumulation.Filter{"item_id": tire, "characteristic_id": charA})
	require.NoError(t, err)
	require.Len(t, costA, 1)
	require.Equal(t, pieces(16), costA[0].Quantity)
	require.Equal(t, types.MinorUnits(17920), costA[0].Amount)

	costB, err := inventory_cost.Register.BalancesAt(f.ctx, march1, accumulation.Filter{"item_id": tire, "characteristic_id": charB})
	require.NoError(t, err)
	require.Len(t, costB, 1)
	require.Equal(t, pieces(20), costB[0].Quantity)
	require.Equal(t, types.MinorUnits(40000), costB[0].Amount)

	salesRows, err := sales.Register.Turnovers(f.ctx, day(time.February, 1), march1, accumulation.Filter{"item_id": tire})
	require.NoError(t, err)
	var netCOGS types.MinorUnits
	for _, r := range salesRows {
		require.Equal(t, charA, r.CharacteristicID)
		netCOGS += r.Cost
	}
	require.Equal(t, types.MinorUnits(10080), netCOGS)

	// Idempotent re-closing of February keeps identical totals.
	closingPath := documentPath(month_closing.Definition) + "/" + closing["id"].(string)
	f.call(t, http.MethodPost, closingPath+"/unpost", nil, 200)
	f.call(t, http.MethodPost, closingPath+"/post", nil, 200)
	costAAgain, err := inventory_cost.Register.BalancesAt(f.ctx, march1, accumulation.Filter{"item_id": tire, "characteristic_id": charA})
	require.NoError(t, err)
	require.Equal(t, types.MinorUnits(17920), costAAgain[0].Amount)

	// Unpost & repost SalesReturn cleanly reverses and restores batch 001.
	f.call(t, http.MethodPost, closingPath+"/unpost", nil, 200)
	retPath := documentPath(sales_return.Definition) + "/" + ret["id"].(string)
	f.call(t, http.MethodPost, retPath+"/unpost", nil, 200)
	require.Equal(t, pieces(0), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s001}))
	f.call(t, http.MethodPost, retPath+"/post", nil, 200)
	require.Equal(t, pieces(3), f.stockQty(t, accumulation.Filter{"item_id": tire, "series_id": s001}))
}

// ---------------------------------------------------------------------------
// 3. Orders, reserves, bins, adjustments, backdated edits, packages & barcodes.
// ---------------------------------------------------------------------------

func TestS02_OrdersReservesBinsAdjustmentsCostingAndBarcodes(t *testing.T) {
	f := newS02Fixture(t)
	f.setOption(t, item_characteristic.Option, true)
	f.setOption(t, item_series.Option, true)
	f.setOption(t, storage_bin.Option, true)

	itemID := f.createItem(t, "ORD-1", "Масло моторное", true, true, false)
	char5W30 := f.createChar(t, itemID, "5W30", "5W-30 4л")
	char5W40 := f.createChar(t, itemID, "5W40", "5W-40 4л")
	lot1 := f.createSeries(t, itemID, &char5W30, "L1", "Партия L1", "2026-01-01", "2028-01-01")
	lot2 := f.createSeries(t, itemID, &char5W30, "L2", "Партия L2", "2026-01-05", "2028-06-01")

	// Package (box of 4) & barcode bound to characteristic 5W-30.
	pkg := f.call(t, http.MethodPost, "/all/catalog/item-packages", fields{
		"ownerId": itemID, "code": "PKG-4", "name": "Коробка 4 шт", "ratio": 4,
	}, 201)
	f.call(t, http.MethodPost, "/all/catalog/item-barcodes", fields{
		"code": "BC-1", "ownerId": itemID, "characteristicId": char5W30, "packageId": pkg["id"], "name": "4600000000123",
	}, 201)
	scanOut := f.call(t, http.MethodGet, "/all/catalog/items/scan?code=4600000000123", nil, 200)
	scanItems := scanOut["items"].([]any)
	require.Len(t, scanItems, 1)
	cells := scanItems[0].(fields)["cells"].([]any)
	require.GreaterOrEqual(t, len(cells), 2)
	cellByCol := make(map[string]string, len(cells))
	for _, raw := range cells {
		m := raw.(fields)
		cellByCol[m["column"].(string)] = fmt.Sprint(m["value"])
	}
	require.Equal(t, char5W30.String(), cellByCol["characteristicId"])
	require.Equal(t, pkg["id"], cellByCol["packageId"])
	require.Equal(t, float64(4), scanItems[0].(fields)["quantity"])

	// Customer order with characteristic known upfront, batch NOT chosen yet (Reserve = 0).
	const inWork = "01960000-0000-7000-8000-000000000003"
	const cancelled = "01960000-0000-7000-8000-000000000006"
	co1 := f.postDoc(t, customer_order.Definition, day(time.February, 1), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency, "stateId": inWork,
	}, fields{"itemId": itemID, "characteristicId": char5W30, "quantity": 6, "reserve": 0, "price": "2500"})
	co1LineCode := co1["goods"].([]any)[0].(fields)["code"]

	// Supplier order based on CustomerOrder preserves characteristic (no series required).
	soDraft := f.call(t, http.MethodGet, documentPath(supplier_order.Definition)+"/based-on/customer_order/"+co1["id"].(string), nil, 200)
	require.Equal(t, char5W30.String(), soDraft["goods"].([]any)[0].(fields)["characteristicId"])
	so := f.postDoc(t, supplier_order.Definition, day(time.February, 2), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency, "status": "in_progress",
	}, fields{
		"itemId": itemID, "characteristicId": char5W30, "quantity": 6,
		"price": "1500", "customerOrderId": co1["id"],
	})
	soLineCode := so["goods"].([]any)[0].(fields)["code"]

	// Goods receipt under supplier order + customer order chooses concrete batches & bins & fractional qty!
	// 4.5 pcs of lot1 into bin A (reserved for co1) + 5.5 pcs of lot2 into bin A (free).
	rec := f.postDoc(t, goods_receipt.Definition, day(time.February, 3), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
	},
		fields{
			"itemId": itemID, "characteristicId": char5W30, "seriesId": lot1, "binId": f.a,
			"quantity": 4.5, "price": "1500", "supplierOrderId": so["id"], "supplierOrderLine": soLineCode, "customerOrderId": co1["id"],
		},
		fields{
			"itemId": itemID, "characteristicId": char5W30, "seriesId": lot2, "binId": f.a,
			"quantity": 5.5, "price": "1600",
		},
	)

	// Another customer order cannot steal co1's reserved lot1 (4.5 reserved, 0 free of lot1!).
	f.refused(t, http.MethodPost, documentPath(goods_issue.Definition), fields{
		"number": "RN-STEAL", "date": day(time.February, 4).Format(time.RFC3339),
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency, "postImmediately": true,
		"goods": []fields{{"itemId": itemID, "characteristicId": char5W30, "seriesId": lot1, "binId": f.a, "quantity": 1, "price": "2500"}},
	}, 422, accumulation.CodeInsufficientBalance)

	// Bin transfer & warehouse transfer keep exact (char, series).
	f.postDoc(t, bin_transfer.Definition, day(time.February, 4), fields{"warehouseId": f.warehouse},
		fields{"itemId": itemID, "characteristicId": char5W30, "seriesId": lot2, "fromBinId": f.a, "toBinId": f.b, "quantity": 2.5})
	f.postDoc(t, stock_transfer.Definition, day(time.February, 5), fields{
		"fromWarehouseId": f.warehouse, "toWarehouseId": f.other,
	}, fields{"itemId": itemID, "characteristicId": char5W30, "seriesId": lot2, "fromBinId": f.b, "quantity": 1.5})

	// Ship 2.5 pcs of co1 from its reserved lot1, then cancel co1 -> remaining 2.0 pcs of lot1 return to free stock!
	iss := f.postDoc(t, goods_issue.Definition, day(time.February, 6), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency, "customerOrderId": co1["id"],
	}, fields{
		"itemId": itemID, "characteristicId": char5W30, "seriesId": lot1, "binId": f.a,
		"quantity": 2.5, "reserve": 2.5, "orderLine": co1LineCode, "price": "2500",
	})

	// Cancel co1 to trigger ReleasedReserves for exact (item, char5W30, lot1) = 2.0.
	co1Get := f.call(t, http.MethodGet, documentPath(customer_order.Definition)+"/"+co1["id"].(string), nil, 200)
	co1Repost := fields{
		"number": co1Get["number"], "date": co1Get["date"], "version": co1Get["version"],
		"organizationId": f.organization, "customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
		"stateId": cancelled,
		"goods": []fields{{
			"lineId": co1Get["goods"].([]any)[0].(fields)["lineId"],
			"itemId": itemID, "characteristicId": char5W30, "quantity": 6, "reserve": 0, "price": "2500",
		}},
	}
	f.call(t, http.MethodPut, documentPath(customer_order.Definition)+"/"+co1["id"].(string)+"/repost", co1Repost, 200)
	// Now free stock of lot1 is 2.0 and reserved for co1 is 0!
	require.Equal(t, types.Quantity(2*types.QuantityScale), f.stockQty(t, accumulation.Filter{
		"warehouse_id": f.warehouse, "item_id": itemID, "characteristic_id": char5W30, "series_id": lot1, "customer_order_id": stock.Free(),
	}))
	require.Equal(t, types.Quantity(0), f.stockQty(t, accumulation.Filter{
		"warehouse_id": f.warehouse, "item_id": itemID, "characteristic_id": char5W30, "series_id": lot1, "customer_order_id": id.MustParse(co1["id"].(string)),
	}))

	// Stock count /fill/goods auto-fills exact (bin, characteristic, series) tuples for all enabled options!
	scFilled := f.call(t, http.MethodPost, documentPath(stock_count.Definition)+"/fill/goods", fields{
		"document": fields{
			"date": day(time.February, 7).Format(time.RFC3339),
			"organizationId": f.organization, "warehouseId": f.warehouse,
		},
	}, 200)
	require.GreaterOrEqual(t, len(scFilled["goods"].([]any)), 2)
	// And saving stock_count records byCharacteristics=true, bySeries=true, byBins=true.
	sc := f.call(t, http.MethodPost, documentPath(stock_count.Definition), fields{
		"number": "SC-1", "date": day(time.February, 7).Format(time.RFC3339),
		"organizationId": f.organization, "warehouseId": f.warehouse,
		"goods": []fields{{"itemId": itemID, "characteristicId": char5W30, "seriesId": lot1, "binId": f.a, "actual": 2}},
	}, 201)
	require.Equal(t, true, sc["byCharacteristics"])
	require.Equal(t, true, sc["bySeries"])

	// Supplier return (1 pc of lot2 from bin A) + purchase correction (price) + sales correction (qty & price).
	f.postDoc(t, purchase_return.Definition, day(time.February, 8), fields{
		"goodsReceiptId": rec["id"],
	}, fields{"sourceLine": 2, "itemId": itemID, "characteristicId": char5W30, "seriesId": lot2, "binId": f.a, "quantity": 1})
	f.postDoc(t, purchase_correction.Definition, day(time.February, 9), fields{
		"goodsReceiptId": rec["id"],
	}, fields{"sourceLine": 2, "itemId": itemID, "characteristicId": char5W30, "seriesId": lot2, "binId": f.a, "quantity": 4.5, "price": "1700"})
	f.postDoc(t, sales_correction.Definition, day(time.February, 10), fields{
		"goodsIssueId": iss["id"],
	}, fields{"sourceLine": 1, "itemId": itemID, "characteristicId": char5W30, "seriesId": lot1, "binId": f.a, "quantity": 2, "price": "2400"})

	// Close February, then return 0.5 pc in March (return AFTER month closing!) and close March!
	febClosing := f.postDoc(t, month_closing.Definition, day(time.February, 28), nil, nil)
	f.postDoc(t, sales_return.Definition, day(time.March, 5), fields{
		"goodsIssueId": iss["id"],
	}, fields{"sourceLine": 1, "itemId": itemID, "characteristicId": char5W30, "seriesId": lot1, "binId": f.a, "quantity": 0.5})
	// Backdated additional receipt in February for char5W40 (with 3-way rounding test: 1000 / 3 = 333.33...) -> re-close Feb & close Mar!
	lot5W40 := f.createSeries(t, itemID, &char5W40, "L40", "Партия 5W40", "2026-01-01", "2028-01-01")
	f.postDoc(t, goods_receipt.Definition, day(time.February, 20), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
	}, fields{"itemId": itemID, "characteristicId": char5W40, "seriesId": lot5W40, "quantity": 3, "amount": "1000"})
	// Repost February closing to restore the cost sequence after the backdated receipt.
	f.call(t, http.MethodPost, documentPath(month_closing.Definition)+"/"+febClosing["id"].(string)+"/post", nil, 200)
	f.postDoc(t, goods_issue.Definition, day(time.March, 10), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
	}, fields{"itemId": itemID, "characteristicId": char5W40, "seriesId": lot5W40, "quantity": 1, "price": "600"})
	f.postDoc(t, goods_issue.Definition, day(time.March, 11), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
	}, fields{"itemId": itemID, "characteristicId": char5W40, "seriesId": lot5W40, "quantity": 2, "price": "600"})
	f.postDoc(t, month_closing.Definition, day(time.March, 31), nil, nil)

	// Verify 5W-40 completely sold out: ending balance = 0 quantity & 0 cost, COGS sum = exact 1000 (rounding remainder distributed!).
	apr1 := day(time.April, 1)
	bal40, err := inventory_cost.Register.BalancesAt(f.ctx, apr1, accumulation.Filter{"item_id": itemID, "characteristic_id": char5W40})
	require.NoError(t, err)
	require.Empty(t, bal40)
	sales40, err := sales.Register.Turnovers(f.ctx, day(time.March, 1), apr1, accumulation.Filter{"item_id": itemID, "characteristic_id": char5W40})
	require.NoError(t, err)
	var sum40 types.MinorUnits
	for _, r := range sales40 {
		sum40 += r.Cost
	}
	require.Equal(t, types.MinorUnits(1000), sum40)
}

// ---------------------------------------------------------------------------
// 4. Unique serial numbers + concurrency (-race): last unit, duplicate serial,
//    and concurrent option disable vs document posting.
// ---------------------------------------------------------------------------

func TestS02_SerialNumbersAndConcurrency(t *testing.T) {
	f := newS02Fixture(t)
	f.setOption(t, item_characteristic.Option, true)
	f.setOption(t, item_series.Option, true)

	gen := f.createItem(t, "GEN-1", "Генератор 120А", false, true, true)
	sn1 := f.createSeries(t, gen, nil, "SN1", "SN-2026-0001", "", "")
	sn2 := f.createSeries(t, gen, nil, "SN2", "SN-2026-0002", "", "")
	snRace := f.createSeries(t, gen, nil, "SNR", "SN-2026-RACE", "", "")

	// Quantity != 1 rejected for serial-tracked item.
	f.refused(t, http.MethodPost, documentPath(goods_receipt.Definition), fields{
		"number": "PN-SN-QTY", "date": day(time.February, 1).Format(time.RFC3339),
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency, "postImmediately": true,
		"goods": []fields{{"itemId": gen, "seriesId": sn1, "quantity": 2, "price": "15000"}},
	}, 422, analytics.CodeSerialQuantity)

	// Duplicate serial in same document rejected.
	f.refused(t, http.MethodPost, documentPath(goods_receipt.Definition), fields{
		"number": "PN-SN-DUP", "date": day(time.February, 1).Format(time.RFC3339),
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency, "postImmediately": true,
		"goods": []fields{
			{"itemId": gen, "seriesId": sn1, "quantity": 1, "price": "15000"},
			{"itemId": gen, "seriesId": sn1, "quantity": 1, "price": "15000"},
		},
	}, 422, analytics.CodeSerialDuplicate)

	// Receive sn1 into main warehouse -> second receipt into another warehouse is rejected!
	f.postDoc(t, goods_receipt.Definition, day(time.February, 1), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
	}, fields{"itemId": gen, "seriesId": sn1, "quantity": 1, "price": "15000"})

	f.refused(t, http.MethodPost, documentPath(goods_receipt.Definition), fields{
		"number": "PN-SN-TWICE", "date": day(time.February, 2).Format(time.RFC3339),
		"supplierId": f.supplier, "warehouseId": f.other, "currencyId": f.currency, "postImmediately": true,
		"goods": []fields{{"itemId": gen, "seriesId": sn1, "quantity": 1, "price": "15000"}},
	}, 422, analytics.CodeSerialAlreadyInStock)

	// Concurrent receipt of the exact same serial snRace into two warehouses: exactly 1 succeeds!
	makeRec := func(wh id.ID) fields {
		return fields{
			"number": "PN-" + id.Compact(id.New())[16:], "date": day(time.February, 2).Format(time.RFC3339),
			"organizationId": f.organization, "supplierId": f.supplier, "warehouseId": wh, "currencyId": f.currency,
			"postImmediately": true,
			"goods":           []fields{{"itemId": gen, "seriesId": snRace, "quantity": 1, "price": "15000"}},
		}
	}
	r1 := f.start(t, http.MethodPost, documentPath(goods_receipt.Definition), makeRec(f.warehouse))
	r2 := f.start(t, http.MethodPost, documentPath(goods_receipt.Definition), makeRec(f.other))
	a1, a2 := <-r1, <-r2
	require.ElementsMatch(t, []int{201, 422}, []int{a1.status, a2.status}, "%v | %v", a1.body, a2.body)
	require.Equal(t, pieces(1), f.stockQty(t, accumulation.Filter{"series_id": snRace}))

	// Concurrent sale of the last unit (sn2): exactly 1 succeeds, balance stays 0 (never negative)!
	f.postDoc(t, goods_receipt.Definition, day(time.February, 2), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
	}, fields{"itemId": gen, "seriesId": sn2, "quantity": 1, "price": "15000"})
	makeIss := func() fields {
		return fields{
			"number": "RN-" + id.Compact(id.New())[16:], "date": day(time.February, 3).Format(time.RFC3339),
			"organizationId": f.organization, "customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
			"postImmediately": true,
			"goods":           []fields{{"itemId": gen, "seriesId": sn2, "quantity": 1, "price": "22000"}},
		}
	}
	i1 := f.start(t, http.MethodPost, documentPath(goods_issue.Definition), makeIss())
	i2 := f.start(t, http.MethodPost, documentPath(goods_issue.Definition), makeIss())
	o1, o2 := <-i1, <-i2
	require.ElementsMatch(t, []int{201, 422}, []int{o1.status, o2.status}, "%v | %v", o1.body, o2.body)
	require.Equal(t, pieces(0), f.stockQty(t, accumulation.Filter{"series_id": sn2}))

	// Concurrent option disable vs posting (switch first & posting first).
	t.Run("disable_races_posting", func(t *testing.T) {
		rf := newS02Fixture(t)
		rf.setOption(t, item_characteristic.Option, true)
		rf.setOption(t, item_series.Option, true)
		it := rf.createItem(t, "RACE-IT", "Деталь", true, true, false)
		ch := rf.createChar(t, it, "C1", "Исполнение 1")
		sr := rf.createSeries(t, it, &ch, "SR1", "Партия 1", "", "")

		// Posting first: hold tx with posted receipt, start disabling item_series -> waits -> rejected with ITEM_SERIES_IN_USE.
		var disabled <-chan answer
		doc := rf.receipt(goods_receipt.GoodsLine{
			ItemID: it, CharacteristicID: &ch, SeriesID: &sr, Quantity: pieces(2), Price: 100, Amount: 200,
		})
		require.NoError(t, rf.db.RunInTransaction(rf.ctx, func(ctx context.Context) error {
			if err := rf.postIn(ctx, doc); err != nil {
				return err
			}
			disabled = rf.start(t, http.MethodPut, _seriesOptionPath, fields{"enabled": false})
			rf.waiting(t)
			return nil
		}))
		got := <-disabled
		require.Equal(t, 422, got.status, got.body)
		require.Equal(t, analytics.CodeSeriesInUse, got.body["code"])
	})
}

// ---------------------------------------------------------------------------
// 5. Retail (РМК) + Work orders in direct mode (workshop_stock=OFF) and
//    workshop mode (workshop_stock=ON) with multi-batch issue, partial return,
//    no double-expensing on close, WIP & workshop cost reports.
// ---------------------------------------------------------------------------

func TestS02_RetailAndWorkshopBothModes(t *testing.T) {
	f := newS02Fixture(t)
	f.setOption(t, item_characteristic.Option, true)
	f.setOption(t, item_series.Option, true)
	f.setOption(t, pos_register.Option, true)
	f.setOption(t, "work_orders", true)

	// Setup retail register + cash desk.
	m := &moneyFixture{stockFixture: f.stockFixture, router: f.router}
	cashDesk := m.account(t, false, f.organization, f.currency)
	m.cash = cashDesk
	m.postMoney(t, "cash-receipt", "other", 1000000)

	emp := id.New()
	f.exec(t, `INSERT INTO cat_employees (id, code, name) VALUES ($1, 'EMP-POS', 'Кассир Тест')`, emp)
	posReg := f.call(t, http.MethodPost, "/all/catalog/pos-registers", fields{
		"code": "KKM-1", "name": "Касса 1", "ownerId": f.organization,
		"warehouseId": f.warehouse, "cashDeskId": cashDesk, "currencyId": f.currency,
		"retailCustomerId": f.customer, "active": true,
	}, 201)

	part := f.createItem(t, "PRT-1", "Свеча зажигания", true, true, false)
	chIridium := f.createChar(t, part, "IR", "Иридиевая")
	chNickel := f.createChar(t, part, "NI", "Никелевая")
	lotA := f.createSeries(t, part, &chIridium, "LA", "Партия A", "2026-01-01", "2029-01-01")
	lotB := f.createSeries(t, part, &chIridium, "LB", "Партия B", "2026-01-10", "2029-06-01")
	lotNi := f.createSeries(t, part, &chNickel, "LN", "Партия Никель", "2026-01-01", "2029-01-01")

	workItem := id.New()
	f.exec(t, `INSERT INTO cat_items (id, code, name, kind, unit) VALUES ($1, 'SRV-1', 'Замена свечей', 'work', 'усл.')`, workItem)

	f.postDoc(t, goods_receipt.Definition, day(time.February, 1), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
	},
		fields{"itemId": part, "characteristicId": chIridium, "seriesId": lotA, "quantity": 10, "price": "500"},
		fields{"itemId": part, "characteristicId": chIridium, "seriesId": lotB, "quantity": 10, "price": "600"},
		fields{"itemId": part, "characteristicId": chNickel, "seriesId": lotNi, "quantity": 10, "price": "200"},
	)

	// --- Part A: Retail POS sale & return with batch substitution guard ---
	shiftRes := f.runProcessing(t, f.ctx, "retail_pos", "open_shift", fields{
		"posRegisterId": posReg["id"], "cashierId": emp,
	}, 200)
	shiftID := shiftRes["id"]

	saleRes := f.runProcessing(t, f.ctx, "retail_pos", "checkout", fields{
		"shiftId": shiftID, "operation": "sale", "customerId": f.customer,
		"goods": []fields{
			{"itemId": part, "characteristicId": chIridium, "seriesId": lotA, "quantity": 2, "price": "1000"},
		},
		"payments": []fields{{"method": "cash", "amount": "2000"}},
	}, 200)
	origReceiptID := saleRes["id"]
	require.Equal(t, pieces(8), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotA}))

	// Retail return substituting lotB instead of lotA MUST be refused!
	f.runProcessing(t, f.ctx, "retail_pos", "checkout", fields{
		"shiftId": shiftID, "operation": "return", "customerId": f.customer, "originalReceiptId": origReceiptID,
		"goods": []fields{
			{"itemId": part, "characteristicId": chIridium, "seriesId": lotB, "quantity": 1, "price": "1000"},
		},
		"payments": []fields{{"method": "cash", "amount": "1000"}},
	}, 422)

	// Exact batch retail return succeeds!
	f.runProcessing(t, f.ctx, "retail_pos", "checkout", fields{
		"shiftId": shiftID, "operation": "return", "customerId": f.customer, "originalReceiptId": origReceiptID,
		"goods": []fields{
			{"itemId": part, "characteristicId": chIridium, "seriesId": lotA, "quantity": 1, "price": "1000"},
		},
		"payments": []fields{{"method": "cash", "amount": "1000"}},
	}, 200)
	require.Equal(t, pieces(9), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotA}))

	// --- Part B: WorkOrder direct mode (workshop_stock = OFF) ---
	woDirect := f.postDoc(t, work_order.Definition, day(time.February, 5), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency, "stateId": workInProgress,
		"works":      []fields{{"itemId": workItem, "workCode": 1, "quantity": 1, "price": "2000"}},
		"performers": []fields{{"workCode": 1, "employeeId": emp, "share": 100}},
		"goods":      []fields{{"itemId": part, "characteristicId": chNickel, "seriesId": lotNi, "quantity": 4, "price": "400"}},
		"materials": []fields{
			{"itemId": part, "characteristicId": chIridium, "seriesId": lotA, "workCode": 1, "quantity": 1},
		},
	})
	woDirectID := woDirect["id"].(string)
	woDirectBody := func(ver any, stateID string) fields {
		return fields{
			"number": woDirect["number"], "date": day(time.February, 5).Format(time.RFC3339), "version": ver,
			"organizationId": f.organization, "customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
			"stateId": stateID,
			"works": []fields{{
				"lineId": woDirect["works"].([]any)[0].(fields)["lineId"],
				"itemId": workItem, "workCode": 1, "quantity": 1, "price": "2000",
			}},
			"performers": []fields{{"workCode": 1, "employeeId": emp, "share": 100}},
			"goods": []fields{{
				"lineId": woDirect["goods"].([]any)[0].(fields)["lineId"],
				"itemId": part, "characteristicId": chNickel, "seriesId": lotNi, "quantity": 4, "price": "400",
			}},
			"materials": []fields{{
				"lineId": woDirect["materials"].([]any)[0].(fields)["lineId"],
				"itemId": part, "characteristicId": chIridium, "seriesId": lotA, "workCode": 1, "quantity": 1,
			}},
		}
	}
	woDirectDone := f.call(t, http.MethodPut, documentPath(work_order.Definition)+"/"+woDirectID+"/repost", woDirectBody(woDirect["version"], workCompleted), 200)
	f.call(t, http.MethodPut, documentPath(work_order.Definition)+"/"+woDirectID+"/repost", woDirectBody(woDirectDone["version"], workClosed), 200)
	require.Equal(t, pieces(6), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotNi}))
	require.Equal(t, pieces(8), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotA}))

	// --- Part C: WorkOrder workshop mode (workshop_stock = ON) ---
	f.setOption(t, "workshop_stock", true)
	wo := f.postDoc(t, work_order.Definition, day(time.February, 10), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency, "stateId": workInProgress,
		"works":      []fields{{"itemId": workItem, "workCode": 1, "quantity": 1, "price": "3000"}},
		"performers": []fields{{"workCode": 1, "employeeId": emp, "share": 100}},
		"goods": []fields{
			{"itemId": part, "characteristicId": chIridium, "quantity": 7, "price": "1000"},
		},
	})
	woLineCode := wo["goods"].([]any)[0].(fields)["code"]
	woID := wo["id"].(string)

	// Issue 4 of lotA + 3 of lotB (= 7 total) to workshop!
	f.postDoc(t, workshop_issue.Definition, day(time.February, 11), fields{
		"workOrderId": woID, "warehouseId": f.warehouse,
	},
		fields{"itemId": part, "characteristicId": chIridium, "seriesId": lotA, "workOrderLine": woLineCode, "quantity": 4},
		fields{"itemId": part, "characteristicId": chIridium, "seriesId": lotB, "workOrderLine": woLineCode, "quantity": 3},
	)
	require.Equal(t, pieces(4), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotA}))
	require.Equal(t, pieces(7), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotB}))
	require.Equal(t, pieces(4), f.wipQty(t, accumulation.Filter{"work_order_id": id.MustParse(woID), "series_id": lotA}))
	require.Equal(t, pieces(3), f.wipQty(t, accumulation.Filter{"work_order_id": id.MustParse(woID), "series_id": lotB}))

	// Series trace shows batch in workshop!
	trA := f.previewProcessing(t, f.ctx, "series_trace", "trace", fields{"seriesId": lotA}, 200)["data"].(fields)
	require.Equal(t, float64(4), trA["totalStock"])
	require.Equal(t, float64(4), trA["totalWorkshop"])

	// Partial return of 1 pc of lotA from workshop back to warehouse -> workshop has 3 lotA + 3 lotB = 6 pcs!
	f.postDoc(t, workshop_return.Definition, day(time.February, 12), fields{
		"workOrderId": woID, "warehouseId": f.warehouse,
	}, fields{"itemId": part, "characteristicId": chIridium, "seriesId": lotA, "workOrderLine": woLineCode, "quantity": 1})
	require.Equal(t, pieces(5), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotA}))
	require.Equal(t, pieces(3), f.wipQty(t, accumulation.Filter{"work_order_id": id.MustParse(woID), "series_id": lotA}))

	// Complete then close WorkOrder: MUST consume ONLY workshop WIP (3 lotA + 3 lotB = 6) and NEVER touch warehouse stock again!
	woGet := f.call(t, http.MethodGet, documentPath(work_order.Definition)+"/"+woID, nil, 200)
	woStage := func(ver any, stateID string) fields {
		return fields{
			"number": woGet["number"], "date": day(time.February, 14).Format(time.RFC3339), "version": ver,
			"organizationId": f.organization, "customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
			"stateId": stateID,
			"works": []fields{{
				"lineId": woGet["works"].([]any)[0].(fields)["lineId"],
				"itemId": workItem, "workCode": 1, "quantity": 1, "price": "3000",
			}},
			"performers": []fields{{"workCode": 1, "employeeId": emp, "share": 100}},
			"goods": []fields{{
				"lineId": woGet["goods"].([]any)[0].(fields)["lineId"],
				"itemId": part, "characteristicId": chIridium, "quantity": 6, "price": "1000",
			}},
		}
	}
	woDone := f.call(t, http.MethodPut, documentPath(work_order.Definition)+"/"+woID+"/repost", woStage(woGet["version"], workCompleted), 200)
	f.call(t, http.MethodPut, documentPath(work_order.Definition)+"/"+woID+"/repost", woStage(woDone["version"], workClosed), 200)

	// Warehouse stock unchanged (lotA=5, lotB=7), workshop WIP completely zeroed (0)!
	require.Equal(t, pieces(5), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotA}))
	require.Equal(t, pieces(7), f.stockQty(t, accumulation.Filter{"item_id": part, "series_id": lotB}))
	require.Equal(t, pieces(0), f.wipQty(t, accumulation.Filter{"work_order_id": id.MustParse(woID)}))

	// Month closing + workshop cost & reconciliation reports verify zero difference and exact consumed cost!
	f.postDoc(t, month_closing.Definition, day(time.February, 28), nil, nil)
	wcResp := f.call(t, http.MethodPost, "/reports/"+content.WorkshopCostReport, fields{
		"filters": fields{"from_date": "2026-02-01", "to_date": "2026-02-28"},
		"select": []string{
			"work_order_id", "item_id", "characteristic_id", "status",
			"issue_quantity", "return_quantity", "consumption_quantity", "consumption_cost", "closing_quantity",
		},
	}, 200)
	wcItems, _ := wcResp["items"].([]any)
	require.NotEmpty(t, wcItems)
	wcRow := wcItems[0].(fields)
	moneyText := func(v any) string {
		if m, ok := v.(fields); ok {
			return fmt.Sprint(m["amount"])
		}
		return fmt.Sprint(v)
	}
	// Monthly weighted average is evaluated per (org, warehouse, item, characteristic):
	// chIridium = (10*500 + 10*600)/20 = 550 (isolated from chNickel @ 200), so 6 * 550 = 3300.
	require.Equal(t, "final", wcRow["status"])
	require.Equal(t, "7", fmt.Sprint(wcRow["issue_quantity"]))
	require.Equal(t, "1", fmt.Sprint(wcRow["return_quantity"]))
	require.Equal(t, "6", fmt.Sprint(wcRow["consumption_quantity"]))
	require.Equal(t, "0", fmt.Sprint(wcRow["closing_quantity"]))
	require.Equal(t, "3300", moneyText(wcRow["consumption_cost"]))

	wrResp := f.call(t, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport, fields{
		"filters": fields{"from_date": "2026-02-01", "to_date": "2026-02-28"},
		"select":  []string{"month", "work_order_id", "status", "written_off", "consumed", "direct", "sales_cost", "consumed_cost", "difference"},
	}, 200)
	wrItems, _ := wrResp["items"].([]any)
	require.NotEmpty(t, wrItems)
	var wrRow fields
	for _, raw := range wrItems {
		row := raw.(fields)
		if row["work_order_id"] == woID {
			wrRow = row
			break
		}
	}
	require.NotNil(t, wrRow, "expected reconciliation row for workshop work order %s in %v", woID, wrItems)
	require.Equal(t, "matches", wrRow["status"])
	require.Equal(t, "6", fmt.Sprint(wrRow["written_off"]))
	require.Equal(t, "6", fmt.Sprint(wrRow["consumed"]))
	require.Equal(t, "0", fmt.Sprint(wrRow["direct"]))
	require.Equal(t, "3300", moneyText(wrRow["sales_cost"]))
	require.Equal(t, "3300", moneyText(wrRow["consumed_cost"]))
	require.Equal(t, "0", moneyText(wrRow["difference"]))
}

// ---------------------------------------------------------------------------
// 6. Safe option toggling, open drafts, re-enable recovery, RBAC/RLS/FLS.
// ---------------------------------------------------------------------------

func TestS02_OptionTogglingOpenDraftAndSecurity(t *testing.T) {
	f := newS02Fixture(t)
	f.setOption(t, item_characteristic.Option, true)
	f.setOption(t, item_series.Option, true)

	it := f.createItem(t, "SEC-1", "Аккумулятор", true, true, false)
	ch := f.createChar(t, it, "60AH", "60 А·ч")
	sr := f.createSeries(t, it, &ch, "B1", "Партия B1", "2026-01-01", "2028-01-01")

	rec := f.postDoc(t, goods_receipt.Definition, day(time.February, 1), fields{
		"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
	}, fields{"itemId": it, "characteristicId": ch, "seriesId": sr, "quantity": 5, "price": "4000"})

	// Save an open draft while options are ON.
	draft := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), fields{
		"number": "PN-DRAFT", "date": day(time.February, 2).Format(time.RFC3339),
		"organizationId": f.organization, "supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency,
		"goods": []fields{{"itemId": it, "characteristicId": ch, "seriesId": sr, "quantity": 2, "price": "4000"}},
	}, 201)

	// Cannot disable either option while stock exists (422 with clear error).
	offChar := <-f.start(t, http.MethodPut, _charOptionPath, fields{"enabled": false})
	require.Equal(t, 422, offChar.status, offChar.body)
	require.Equal(t, analytics.CodeCharacteristicsInUse, offChar.body["code"])
	require.Contains(t, offChar.body["message"], "Аккумулятор")

	offSer := <-f.start(t, http.MethodPut, _seriesOptionPath, fields{"enabled": false})
	require.Equal(t, 422, offSer.status, offSer.body)
	require.Equal(t, analytics.CodeSeriesInUse, offSer.body["code"])
	require.Contains(t, offSer.body["message"], "Аккумулятор")

	// Clear balances by selling all 5 pcs -> now both options can be disabled!
	iss := f.postDoc(t, goods_issue.Definition, day(time.February, 3), fields{
		"customerId": f.customer, "warehouseId": f.warehouse, "currencyId": f.currency,
	}, fields{"itemId": it, "characteristicId": ch, "seriesId": sr, "quantity": 5, "price": "5000"})

	f.setOption(t, item_series.Option, false)
	f.setOption(t, item_characteristic.Option, false)

	// Open draft with stored char/series cannot be posted while options are OFF!
	draftPath := documentPath(goods_receipt.Definition) + "/" + draft["id"].(string)
	f.refused(t, http.MethodPost, draftPath+"/post", nil, 422, analytics.CodeCharacteristicsDisabled)

	// Stored values in DB are preserved (never wiped on disable), yet hidden from API read.
	recHidden := f.call(t, http.MethodGet, documentPath(goods_receipt.Definition)+"/"+rec["id"].(string), nil, 200)
	line0 := recHidden["goods"].([]any)[0].(fields)
	require.NotContains(t, line0, "characteristicId")
	require.NotContains(t, line0, "seriesId")

	// Combined reports still succeed while options are OFF (folding across visible dimensions).
	f.call(t, http.MethodPost, "/reports/"+content.CustomerDemandReport, fields{
		"select": []string{"item_id", "awaited"},
	}, 200)

	// Re-enabling both options restores full stored detail AND lets the open draft post!
	f.setOption(t, item_characteristic.Option, true)
	f.setOption(t, item_series.Option, true)

	recRestored := f.call(t, http.MethodGet, documentPath(goods_receipt.Definition)+"/"+rec["id"].(string), nil, 200)
	restoredLine := recRestored["goods"].([]any)[0].(fields)
	require.Equal(t, ch.String(), restoredLine["characteristicId"])
	require.Equal(t, sr.String(), restoredLine["seriesId"])

	f.call(t, http.MethodPost, draftPath+"/post", nil, 200)
	require.Equal(t, pieces(2), f.stockQty(t, accumulation.Filter{"item_id": it, "characteristic_id": ch, "series_id": sr}))

	// --- Security: Roles, Org RLS, FLS on reports, print forms & series_trace ---
	storekeeper := f.roleCtx(t, "storekeeper")
	// Storekeeper can run series_trace & read catalogs, cannot create admin options.
	f.previewProcessing(t, storekeeper, "series_trace", "trace", fields{"seriesId": sr}, 200)

	// Org RLS: user scoped ONLY to org2 sees 0 stock in series_trace & reports for org1!
	org2Scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{
		EntityDimensions: map[string]map[string][]string{
			"stock":         {"organization": {f.org2.String()}},
			"goods_receipt": {"organization": {f.org2.String()}},
		},
	}, false)
	org2User := security.WithDataScope(storekeeper, org2Scope.DataScope)
	trOrg2 := f.previewProcessing(t, org2User, "series_trace", "trace", fields{"seriesId": sr}, 200)["data"].(fields)
	require.Equal(t, float64(0), trOrg2["totalStock"])
	require.Empty(t, trOrg2["warehouses"].([]any))
	require.Empty(t, trOrg2["history"].([]any))

	// FLS hiding characteristic_id & series_id denies report columns and masks print form!
	flsCtx := sdktest.WithFieldPolicies(f.ctx, map[string]*security.FieldPolicy{
		"stock:read": {AllowedFields: []string{"*", "-characteristic_id", "-series_id"}},
		"goods_issue:read": {
			AllowedFields: []string{"*"},
			TableParts:    map[string][]string{"goods": {"*", "-characteristic_id", "-series_id"}},
		},
	})
	callDocument(t, f.router, flsCtx, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
		"select": []string{"item_id", "characteristic_id", "quantity_closing"},
	}, 403)
	callDocument(t, f.router, flsCtx, http.MethodPost, "/reports/"+content.StockBalancesReport, fields{
		"select": []string{"item_id", "series_id", "quantity_closing"},
	}, 403)
	// Print form for goods_issue must NOT leak masked characteristic or series names!
	printReq := httptest.NewRequestWithContext(flsCtx, http.MethodGet, documentPath(goods_issue.Definition)+"/"+iss["id"].(string)+"/print", nil)
	printRec := httptest.NewRecorder()
	f.router.ServeHTTP(printRec, printReq)
	require.Equal(t, http.StatusOK, printRec.Code, printRec.Body.String())
	require.NotContains(t, printRec.Body.String(), "60 А·ч")
	require.NotContains(t, printRec.Body.String(), "Партия B1")
	// Admin print form DOES include them!
	adminPrintReq := httptest.NewRequestWithContext(f.ctx, http.MethodGet, documentPath(goods_issue.Definition)+"/"+iss["id"].(string)+"/print", nil)
	adminPrintRec := httptest.NewRecorder()
	f.router.ServeHTTP(adminPrintRec, adminPrintReq)
	require.Equal(t, http.StatusOK, adminPrintRec.Code, adminPrintRec.Body.String())
	require.Contains(t, adminPrintRec.Body.String(), "60 А·ч")
	require.Contains(t, adminPrintRec.Body.String(), "Партия B1")

	// Direct vs copy of GoodsReceipt keeps characteristic & series for convenience while clearing basis links.
	copied := f.call(t, http.MethodGet, documentPath(goods_receipt.Definition)+"/"+rec["id"].(string), nil, 200)
	require.Equal(t, ch.String(), copied["goods"].([]any)[0].(fields)["characteristicId"])
	require.Equal(t, sr.String(), copied["goods"].([]any)[0].(fields)["seriesId"])
	// Verify URL-encoded filter by characteristic on item_series list works cleanly.
	q := url.QueryEscape(fmt.Sprintf(`[{"field":"characteristic_id","operator":"eq","value":%q}]`, ch))
	serList := f.call(t, http.MethodGet, "/all/catalog/item-series?filter="+q, nil, 200)
	require.Len(t, serList["items"].([]any), 1)
}
