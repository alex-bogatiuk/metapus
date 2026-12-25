//go:build integration

package content_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
)

// The order and what was entered on its basis make one tree, whichever of
// them is open. An issue that only names the order is among the other
// references, and a document the user may not read is left out.
func TestRelatedDocumentsOfAnOrder(t *testing.T) {
	f := newStockFixture(t)
	require.NoError(t, f.post(f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(20)})))
	router := f.settlementRouter(t)
	orders, issues, receipts := documentPath(customer_order.Definition), documentPath(goods_issue.Definition), documentPath(goods_receipt.Definition)

	body := f.documentBody(customer_order.Definition, "ЗК-051")
	body["organizationId"], body["stateId"] = f.organization, order_state.Working
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 5, "reserve": 0, "price": "1000", "amount": "5000"}}
	order := callDocument(t, router, f.ctx, http.MethodPost, orders, body, http.StatusCreated)["id"].(string)
	callDocument(t, router, f.ctx, http.MethodPost, orders+"/"+order+"/post", nil, http.StatusOK)

	issueBody := func(number string, keys ...string) map[string]any {
		draft := callDocument(t, router, f.ctx, http.MethodGet, issues+"/based-on/customer_order/"+order, nil, http.StatusOK)
		body := map[string]any{"number": number, "goods": requestLines(draft)}
		for _, key := range append(keys, "date", "organizationId", "customerId", "warehouseId", "currencyId", "customerOrderId") {
			body[key] = draft[key]
		}
		return body
	}
	based := callDocument(t, router, f.ctx, http.MethodPost, issues, issueBody("РН-051", "basis"), http.StatusCreated)["id"].(string)
	receiptDraft := callDocument(t, router, f.ctx, http.MethodGet, receipts+"/based-on/customer_order/"+order, nil, http.StatusOK)
	receiptBody := map[string]any{"number": "ПН-051", "supplierId": f.supplier, "goods": requestLines(receiptDraft)}
	for _, key := range []string{"date", "organizationId", "warehouseId", "currencyId", "basis"} {
		receiptBody[key] = receiptDraft[key]
	}
	receipt := callDocument(t, router, f.ctx, http.MethodPost, receipts, receiptBody, http.StatusCreated)["id"].(string)
	named := callDocument(t, router, f.ctx, http.MethodPost, issues, issueBody("РН-052"), http.StatusCreated)["id"].(string)

	related := func(path string) map[string]any {
		return callDocument(t, router, f.ctx, http.MethodGet, path+"/related-documents", nil, http.StatusOK)
	}
	fromOrder := related(orders + "/" + order)
	tree := fromOrder["tree"].(map[string]any)
	require.Equal(t, order, tree["id"])
	require.Equal(t, true, tree["isCurrent"])
	children := map[string]map[string]any{}
	for _, node := range tree["children"].([]any) {
		child := node.(map[string]any)
		children[child["id"].(string)] = child
	}
	require.Len(t, children, 2)
	require.Equal(t, "ПН-051", children[receipt]["number"])
	require.Equal(t, []any{"РН-051", "5000", false}, []any{children[based]["number"], children[based]["amount"], children[based]["isCurrent"]})
	groups := fromOrder["flatGroups"].([]any)
	require.Len(t, groups, 1)
	items := groups[0].(map[string]any)["items"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, named, items[0].(map[string]any)["id"])

	// From the issue, the tree still starts at the order.
	tree = related(issues + "/" + based)["tree"].(map[string]any)
	require.Equal(t, order, tree["id"])
	require.Equal(t, false, tree["isCurrent"])
	for _, node := range tree["children"].([]any) {
		child := node.(map[string]any)
		require.Equal(t, child["id"] == based, child["isCurrent"])
	}

	reader := f.documentUser(customer_order.Definition)
	seen := callDocument(t, router, reader, http.MethodGet, orders+"/"+order+"/related-documents", nil, http.StatusOK)
	require.NotContains(t, seen["tree"], "children")
	require.NotContains(t, seen, "flatGroups")
	callDocument(t, router, reader, http.MethodGet, issues+"/"+based+"/related-documents", nil, http.StatusForbidden)
}
