//go:build integration

package content_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// «Каталог» of an order shows of each item the free stock of the order's
// warehouse and the price a saved line would get, and only what the user may
// see of them.
func TestOrderPickColumns(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	f.stockUp(t, f.organization)
	retail := f.createPriceType(t, router, "Розничная", f.currency, true)
	setting := f.priceSettingBody(retail)
	setting["number"], setting["date"], setting["postImmediately"] = "ЦЕНЫ", "2026-11-25T09:00:00Z", true
	setting["prices"] = []map[string]any{{"itemId": f.oil, "price": "12000"}}
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(price_setting.Definition), setting, http.StatusCreated)

	// 5 of the 50 are held for an order, so 45 are free.
	orders := documentPath(customer_order.Definition)
	body := f.documentBody(customer_order.Definition, "ЗК-060")
	body["organizationId"], body["stateId"], body["postImmediately"] = f.organization, order_state.Working, true
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 5, "reserve": 5}}
	saved := callDocument(t, router, f.ctx, http.MethodPost, orders, body, http.StatusCreated)

	path := orders + "/pick-columns/goods"
	header := func() map[string]any {
		return map[string]any{"date": "2026-11-25T10:00:00Z", "customerId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}
	}
	pickAs := func(ctx context.Context, isNew bool, document map[string]any, items ...id.ID) map[string]any {
		t.Helper()
		return callDocument(t, router, ctx, http.MethodPost, path, map[string]any{"new": isNew, "document": document, "itemIds": items}, http.StatusOK)
	}
	row := func(answer map[string]any, item id.ID) any { return answer["rows"].(map[string]any)[item.String()] }
	none := []any{}

	// A new order without an organization and a price type takes the defaults.
	answer := pickAs(f.ctx, true, header(), f.oil, f.pads)
	require.Equal(t, map[string]any{"free": 45.0, "price": "12000"}, row(answer, f.oil))
	require.Equal(t, map[string]any{"free": 50.0}, row(answer, f.pads))
	require.Equal(t, none, answer["notes"])
	require.Equal(t, none, answer["hidden"])
	require.Equal(t, "12000", saved["goods"].([]any)[0].(map[string]any)["price"], "the price a saved line gets")

	// Before the price was set there is none.
	early := header()
	early["date"] = "2026-11-25T08:00:00Z"
	require.Equal(t, map[string]any{"free": 45.0}, row(pickAs(f.ctx, true, early, f.oil), f.oil))

	// An empty form says what to choose; an unknown warehouse has nothing.
	answer = pickAs(f.ctx, true, map[string]any{}, f.oil)
	require.Equal(t, map[string]any{}, row(answer, f.oil))
	require.Equal(t, []any{"Выберите склад, чтобы увидеть свободный остаток", "Выберите валюту, чтобы увидеть цены"}, answer["notes"])
	elsewhere := header()
	elsewhere["warehouseId"] = id.New()
	require.Equal(t, 0.0, row(pickAs(f.ctx, true, elsewhere, f.oil), f.oil).(map[string]any)["free"])

	// A stored order without a price type gets none, as its save would.
	stored := header()
	stored["organizationId"] = f.organization
	answer = pickAs(f.ctx, false, stored, f.oil)
	require.Equal(t, map[string]any{"free": 45.0}, row(answer, f.oil))
	require.Equal(t, []any{"Выберите вид цен, чтобы увидеть цены"}, answer["notes"])

	// A price type of another currency is the user's to correct.
	foreign := header()
	foreign["priceTypeId"], foreign["currencyId"] = retail, f.addCurrency(t)
	answer = pickAs(f.ctx, true, foreign, f.oil)
	require.Equal(t, map[string]any{"free": 45.0}, row(answer, f.oil))
	require.Equal(t, []any{"Валюта вида цен не совпадает с валютой заказа"}, answer["notes"])

	// Rights: the stock takes the register's, the price the order's field.
	clerk := f.documentUser(customer_order.Definition)
	require.Equal(t, map[string]any{"free": 45.0, "price": "12000"}, row(pickAs(clerk, true, header(), f.oil), f.oil))
	permissions := func(drop func(string) bool) context.Context {
		var kept []string
		for _, p := range appctx.GetUser(clerk).Permissions {
			if !drop(p) {
				kept = append(kept, p)
			}
		}
		return f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: kept})
	}
	answer = pickAs(permissions(func(p string) bool { return p == "register:stock:read" }), true, header(), f.oil)
	require.Equal(t, map[string]any{"price": "12000"}, row(answer, f.oil))
	require.Equal(t, []any{"free"}, answer["hidden"])
	outside := withSecurityProfile(clerk, map[string][]string{"organization": {id.New().String()}}, nil)
	require.Equal(t, []any{"free"}, pickAs(outside, true, header(), f.oil)["hidden"])
	priceless := withSecurityProfile(clerk, nil, map[string]*security.FieldPolicy{"customer_order:read": {
		EntityName: "customer_order", Action: "read", AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*", "-price"}},
	}})
	answer = pickAs(priceless, true, header(), f.oil)
	require.Equal(t, map[string]any{"free": 45.0}, row(answer, f.oil))
	require.Equal(t, []any{"price"}, answer["hidden"])

	request := map[string]any{"new": true, "document": header(), "itemIds": []id.ID{f.oil}}
	reader := permissions(func(p string) bool { return strings.HasSuffix(p, ":create") || strings.HasSuffix(p, ":update") })
	callDocument(t, router, reader, http.MethodPost, path, request, http.StatusForbidden)
	noItems := permissions(func(p string) bool { return p == "catalog:item:read" })
	callDocument(t, router, noItems, http.MethodPost, path, request, http.StatusForbidden)
	request["itemIds"] = make([]id.ID, 201)
	callDocument(t, router, f.ctx, http.MethodPost, path, request, http.StatusBadRequest)
}
