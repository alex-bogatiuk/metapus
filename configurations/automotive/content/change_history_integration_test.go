//go:build integration

package content_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// The fields an add-on puts in a document of its base are in the document's
// history like its own.
func TestDocumentHistoryHasTheFieldsOfTheAddOn(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, warehouse, oil := seedCustomerOrderRefs(t, db)
	call := serveTradeDocuments(t, db)
	order := func(line, extra string) string {
		return fmt.Sprintf(`{"number":"ЗП-1","date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"goods":[{"itemId":%q,"quantity":1,"price":"0","amount":"0"%s}]%s}`,
			customer, warehouse, currency, oil, line, extra)
	}
	status, created := call("POST", "/document/customer-order", order(`,"requestedArticle":"OC-90"`, `,"vin":"WVWZZZ1JZXW000001","mileage":100`))
	require.Equal(t, 201, status, created)
	lineID := created["goods"].([]any)[0].(map[string]any)["lineId"]
	status, saved := call("PUT", "/document/customer-order/"+created["id"].(string), order(
		fmt.Sprintf(`,"lineId":%q,"requestedArticle":"OC-91"`, lineID),
		fmt.Sprintf(`,"vin":"XTA210740Y1234567","recommendations":[{"description":"Заменить колодки","quantity":1}],"version":%v,"organizationId":%q`, created["version"], created["organizationId"])))
	require.Equal(t, 200, status, saved)

	var changes map[string]any
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT changes FROM sys_event_log WHERE entity_id = $1 AND event_type = 'document.update'`, created["id"]).Scan(&changes))
	change := func(old, new string) map[string]any { return map[string]any{"old": old, "new": new} }
	require.Equal(t, map[string]any{"vin": change("WVWZZZ1JZXW000001", "XTA210740Y1234567")}, changes["fields"])
	parts := changes["parts"].(map[string]any)
	require.Equal(t, map[string]any{"changed": []any{map[string]any{"lineId": lineID, "lineNo": float64(1),
		"key": map[string]any{"item_id": oil.String()}, "fields": map[string]any{"requested_article": change("OC-90", "OC-91")}}}}, parts["goods"])
	added := parts["recommendations"].(map[string]any)["added"].([]any)[0].(map[string]any)
	require.Equal(t, map[string]any{"description": "Заменить колодки", "quantity": float64(1)}, added["values"])
}
