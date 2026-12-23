//go:build integration

package content_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// The trade opens an item's group, manufacturer and VAT rate, and a contract's
// price type, for bulk change. The preview shows them as the forms would.
func TestMassEditPreviewsTradeFields(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	sdktest.RegisterProcessingRoutes(router.Group(""), f.reg, nil, nil)
	retail := f.createPriceType(t, router, "Розничная", f.currency, true)
	folder, rate, agreement := id.New(), id.New(), id.New()
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO cat_items (id, code, name, is_folder) VALUES ($1, 'IT-G', 'Масла', TRUE)`, []any{folder}},
		{`INSERT INTO cat_vat_rates (id, code, name, percent) VALUES ($1, 'T-22', 'НДС 22%', 220000)`, []any{rate}},
		{`INSERT INTO cat_contracts (id, code, name, counterparty_id, type) VALUES ($1, 'CT-1', 'Оптовый', $2, 'sale')`, []any{agreement, f.supplier}},
	} {
		_, err := f.db.Pool.Exec(f.ctx, statement.sql, statement.args...)
		require.NoError(t, err, statement.sql)
	}
	preview := func(ctx context.Context, catalog string, status int, items []id.ID, fields map[string]any) map[string]any {
		t.Helper()
		selection := make([]map[string]any, len(items))
		for i, item := range items {
			selection[i] = map[string]any{"id": item}
		}
		var values []map[string]any
		for field, value := range fields {
			values = append(values, map[string]any{"field": field, "value": value})
		}
		return callDocument(t, router, ctx, http.MethodPost, "/processings/change_catalog/commands/run/preview",
			map[string]any{"catalog": catalog, "items": selection, "fields": values}, status)
	}
	manager := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"processing:change_catalog:run", "catalog:item:read", "catalog:item:update", "catalog:vat_rate:read",
		"catalog:contract:read", "catalog:contract:update", "catalog:price_type:read",
	}})

	for field, tt := range map[string]struct {
		value any
		shown any
	}{
		"parentId":     {folder, "Масла"},
		"vatRateId":    {rate, "НДС 22%"},
		"manufacturer": {"Shell", nil},
	} {
		out := preview(manager, "item", http.StatusOK, []id.ID{f.oil, f.pads}, map[string]any{field: tt.value})
		require.Equal(t, "Будет изменено объектов: 2 из 2", out["message"], field)
		require.Equal(t, tt.shown, out["data"].(map[string]any)["fields"].([]any)[0].(map[string]any)["display"], field)
	}
	out := preview(manager, "contract", http.StatusOK, []id.ID{agreement}, map[string]any{"priceTypeId": retail})
	field := out["data"].(map[string]any)["fields"].([]any)[0].(map[string]any)
	require.Equal(t, "Розничная", field["display"])

	preview(manager, "item", http.StatusBadRequest, []id.ID{f.oil}, map[string]any{"article": "1"})
	preview(manager, "warehouse", http.StatusBadRequest, []id.ID{f.warehouse}, map[string]any{"name": "1"})
}
