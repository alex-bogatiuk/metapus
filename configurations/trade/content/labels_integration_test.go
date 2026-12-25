//go:build integration

package content_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// Price tags and labels print what their reader may see: items and prices of
// the chosen type through the platform's processing and printing, without
// any add-on.
func TestPrintLabels(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	sdktest.RegisterProcessingRoutes(router.Group(""), f.reg, nil, nil)
	retail := f.createPriceType(t, router, "Розничная", f.currency, true)
	now := time.Now().UTC()
	require.NoError(t, f.post(f.priceSetting(retail, now.Add(-48*time.Hour), 100000)))
	require.NoError(t, f.post(f.priceSetting(retail, now.Add(-time.Hour), 123450)))
	require.NoError(t, f.post(f.priceSetting(retail, now.Add(24*time.Hour), 999900)))
	folder := id.New()
	_, err := f.db.Pool.Exec(f.ctx, `INSERT INTO cat_items (id, code, name, is_folder) VALUES ($1, 'IT-G', 'Масла', TRUE)`, folder)
	require.NoError(t, err)

	const path = "/processings/print_labels"
	const run = "processing:print_labels:run"
	reader := func(permissions ...string) context.Context {
		return f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: permissions})
	}
	clerk := reader(run, "catalog:item:read", "catalog:price_type:read", "register:item_prices:read")
	line := func(item id.ID, quantity int) map[string]any {
		return map[string]any{"itemId": item, "quantity": quantity}
	}
	show := func(ctx context.Context, status int, template string, priceType *id.ID, lines ...map[string]any) map[string]any {
		t.Helper()
		return callDocument(t, router, ctx, http.MethodPost, path+"/commands/layout/preview",
			map[string]any{"template": template, "priceTypeId": priceType, "items": lines}, status)
	}

	meta := callDocument(t, router, clerk, http.MethodGet, path, nil, http.StatusOK)
	command := meta["commands"].([]any)[0].(map[string]any)
	require.Equal(t, "view", command["mode"], "printing changes nothing and stores nothing")

	tags := show(clerk, http.StatusOK, "price_tag", &retail, line(f.oil, 3), line(f.pads, 1))
	page := tags["page"].(string)
	require.Equal(t, 3, strings.Count(page, `class="label"`))
	for _, want := range []string{"Масло 5W-30", "Арт. 152648", "Код IT-1", "1\u00a0234,50 RUB", "за шт. · ", "size: 210mm 297mm"} {
		require.Contains(t, page, want)
	}
	require.NotContains(t, page, "Колодки")
	require.Equal(t, "Ценники: 3. Нет цены, ценники не напечатаются: Колодки", tags["message"])

	labels := show(clerk, http.StatusOK, "item_label", nil, line(f.oil, 1), line(f.pads, 2))
	page = labels["page"].(string)
	require.Equal(t, 3, strings.Count(page, `class="page"`))
	require.Contains(t, page, "Колодки")
	require.NotContains(t, page, "RUB")
	require.Equal(t, "Этикетки: 3.", labels["message"])
	labels = show(clerk, http.StatusOK, "item_label", &retail, line(f.oil, 1), line(f.pads, 1))
	require.Contains(t, labels["page"], "1\u00a0234,50 RUB")
	require.Equal(t, "Этикетки: 2. Без цены: Колодки", labels["message"])

	// What cannot be printed is named.
	unknown := id.New()
	for name, tt := range map[string]struct {
		answer map[string]any
		want   string
	}{
		"no_price_type":  {show(clerk, 400, "price_tag", nil, line(f.oil, 1)), "Укажите вид цен"},
		"lost_type":      {show(clerk, 400, "price_tag", &unknown, line(f.oil, 1)), "Вид цен не найден"},
		"nothing_priced": {show(clerk, 400, "price_tag", &retail, line(f.pads, 1)), "нет цены этого вида. Колодки"},
		"folder":         {show(clerk, 400, "item_label", nil, line(f.oil, 1), line(folder, 1)), "Строка 2: выберите товар"},
		"unknown_item":   {show(clerk, 400, "item_label", nil, line(unknown, 1)), "Строка 1: выберите товар"},
		"too_many":       {show(clerk, 400, "item_label", nil, line(f.oil, 1000), line(f.pads, 1)), "не больше 1000"},
		"no_copies":      {show(clerk, 400, "item_label", nil, line(f.oil, 0)), "Экземпляров"},
		"no_items":       {show(clerk, 400, "item_label", nil), "Товары"},
		"template":       {show(clerk, 400, "poster", nil, line(f.oil, 1)), "Шаблон"},
	} {
		t.Run(name, func(t *testing.T) { require.Contains(t, tt.answer["message"], tt.want) })
	}

	// The manager and the storekeeper print tags with what their roles give.
	for role, status := range map[string]int{
		registry.RoleManager: http.StatusOK, content.RoleStorekeeper: http.StatusOK,
		registry.RoleAccountant: http.StatusForbidden, content.RoleCashier: http.StatusForbidden, registry.RoleUser: http.StatusForbidden,
	} {
		show(f.roleUser(t, role), status, "price_tag", &retail, line(f.oil, 1))
	}

	// The right to print opens neither the items nor the prices.
	show(reader("catalog:item:read", "catalog:price_type:read"), 403, "item_label", nil, line(f.oil, 1))
	show(reader(run, "catalog:price_type:read"), 403, "item_label", nil, line(f.oil, 1))
	show(reader(run, "catalog:item:read"), 403, "price_tag", &retail, line(f.oil, 1))
	unpriced := reader(run, "catalog:item:read", "catalog:price_type:read")
	require.Equal(t, "Нет доступа к ценам номенклатуры", show(unpriced, 403, "price_tag", &retail, line(f.oil, 1))["message"])
	show(unpriced, http.StatusOK, "item_label", nil, line(f.oil, 1))
	hidden := withSecurityProfile(clerk, nil, map[string]*security.FieldPolicy{"item_prices:read": {AllowedFields: []string{"*", "-price"}}})
	show(hidden, 403, "price_tag", &retail, line(f.oil, 1))
	hidden = withSecurityProfile(clerk, nil, map[string]*security.FieldPolicy{"item:read": {AllowedFields: []string{"*", "-article"}}})
	require.NotContains(t, show(hidden, http.StatusOK, "item_label", nil, line(f.oil, 1))["page"], "152648")
}
