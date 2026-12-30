//go:build integration

package content_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// The trade documents print their own forms: names read as the reader may,
// exact money in the document's currency, the total and the signatures.
func TestTradeDocumentsPrint(t *testing.T) {
	f := newStockFixture(t)
	router := f.printRouter(t)
	body := f.documentBody(customer_order.Definition, "ЗК-777")
	body["organizationId"] = f.organization
	body["goods"] = []map[string]any{
		{"itemId": f.oil, "quantity": 2, "price": "100000", "amount": "200000"},
		{"itemId": f.oil, "quantity": 1.5, "price": "300000", "amount": "450000"},
	}
	order := callDocument(t, router, f.ctx, http.MethodPost, documentPath(customer_order.Definition), body, http.StatusCreated)

	forms := callList(t, router, f, documentPath(goods_issue.Definition)+"/print-forms")
	require.Contains(t, forms, `"label":"Расходная накладная"`)

	req := httptest.NewRequestWithContext(f.ctx, http.MethodGet, documentPath(customer_order.Definition)+"/"+order["id"].(string)+"/print", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	page := rec.Body.String()
	for _, want := range []string{
		"Заказ покупателя", "№ ЗК-777 от 25.11.2026", "Организация А", "Дистрибьютор", "Основной склад",
		"<td>Масло 5W-30</td>", "<td class=\"number\">1,5</td>", "подпись / ФИО", "1\u00a0000,00", "4\u00a0500,00", "6\u00a0500,00 RUB", "Менеджер", "Покупатель",
	} {
		require.Contains(t, page, want)
	}
	require.NotContains(t, page, "скрыто")

	// A reader without the warehouse and the line amounts sees them hidden,
	// and no total made of what they may not see.
	restricted := withSecurityProfile(f.documentUser(customer_order.Definition), nil, map[string]*security.FieldPolicy{"customer_order:read": {
		AllowedFields: []string{"*", "-warehouse_id"}, TableParts: map[string][]string{"goods": {"*", "-amount"}},
	}})
	req = httptest.NewRequestWithContext(restricted, http.MethodGet, documentPath(customer_order.Definition)+"/"+order["id"].(string)+"/print", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	page = rec.Body.String()
	require.NotContains(t, page, "Основной склад")
	require.NotContains(t, page, "4\u00a0500,00")
	require.NotContains(t, page, "6\u00a0500,00")
	require.Contains(t, page, "1\u00a0000,00", "the price stays")
	require.Equal(t, 4, strings.Count(page, "скрыто"), "the warehouse, two amounts and the total")
}

// printRouter serves the documents with their print forms.
func (f *stockFixture) printRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	deps, reads := f.documentDeps(t)
	deps.Numerator = numerator.New()
	deps.PrintRegistry = printing.NewPrintFormRegistry()
	renderer, err := render.NewRenderer()
	require.NoError(t, err)
	deps.PrintRenderer = renderer
	router := gin.New()
	router.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		c.Request = c.Request.WithContext(sdktest.WithReadService(ctx, reads))
		set := map[string]struct{}{}
		for _, permission := range appctx.GetUser(ctx).Permissions {
			set[permission] = struct{}{}
		}
		c.Set("permissions_set", set)
		c.Next()
	}, sdktest.ErrorHandler())
	for _, document := range f.reg.Documents() {
		if provider, ok := document.(interface {
			PrintForms() []printing.PrintFormDef
		}); ok {
			for _, form := range provider.PrintForms() {
				deps.PrintRegistry.Register(document.EntityDefinition().Key, form)
			}
		}
	}
	for _, document := range f.reg.Documents() {
		sdktest.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()), document.Build(deps),
			document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}
	return router
}

func callList(t *testing.T, router *gin.Engine, f *stockFixture, path string) string {
	t.Helper()
	req := httptest.NewRequestWithContext(f.ctx, http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return strings.TrimSpace(rec.Body.String())
}
