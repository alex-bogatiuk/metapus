//go:build integration

package content_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/order_state_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// A closed order awaits nothing and holds no reserve, so its shipments stay
// as they were: an issue under it is not unposted, marked for deletion or
// reposted with less, and no receipt reserves for it. An issue reposted as
// it was passes, and once the order is open again it may change.
func TestClosedOrderKeepsItsShipments(t *testing.T) {
	f := newStockFixture(t)
	require.NoError(t, f.post(f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(20)})))
	router := f.settlementRouter(t)
	orders, issues := documentPath(customer_order.Definition), documentPath(goods_issue.Definition)
	orderBody := func(state id.ID, doc map[string]any) map[string]any {
		body := f.documentBody(customer_order.Definition, "ЗК-041")
		body["organizationId"], body["stateId"] = f.organization, state
		if doc == nil {
			body["goods"] = []map[string]any{
				{"itemId": f.oil, "quantity": 2, "reserve": 2, "price": "1000", "amount": "2000"},
				{"itemId": f.oil, "quantity": 5, "reserve": 1, "price": "900", "amount": "4500"},
			}
			return body
		}
		body["version"], body["goods"] = doc["version"], requestLines(doc)
		return body
	}
	order := callDocument(t, router, f.ctx, http.MethodPost, orders, orderBody(order_state.Working, nil), http.StatusCreated)
	orderPath := orders + "/" + order["id"].(string)
	orderID := id.MustParse(order["id"].(string))
	callDocument(t, router, f.ctx, http.MethodPost, orderPath+"/post", nil, http.StatusOK)

	// The issue ships one of the first line, from its reserve, and all of
	// the second.
	draft := callDocument(t, router, f.ctx, http.MethodGet, issues+"/based-on/customer_order/"+order["id"].(string), nil, http.StatusOK)
	body := map[string]any{"number": "РН-041", "postImmediately": true}
	for _, key := range []string{"date", "organizationId", "customerId", "warehouseId", "currencyId", "customerOrderId", "basis"} {
		body[key] = draft[key]
	}
	goods := requestLines(draft)
	goods[0]["quantity"], goods[0]["reserve"], goods[0]["amount"] = 1, 1, "1000"
	body["goods"] = goods
	issue := callDocument(t, router, f.ctx, http.MethodPost, issues, body, http.StatusCreated)
	issuePath := issues + "/" + issue["id"].(string)
	issue = callDocument(t, router, f.ctx, http.MethodGet, issuePath, nil, http.StatusOK)
	delete(body, "postImmediately")
	repost := func(lines []map[string]any, want int) map[string]any {
		current := callDocument(t, router, f.ctx, http.MethodGet, issuePath, nil, http.StatusOK)
		body["version"], body["goods"] = current["version"], lines
		return callDocument(t, router, f.ctx, http.MethodPut, issuePath+"/repost", body, want)
	}

	// Closed, the order cancels the line's other one and releases its
	// reserve.
	order = callDocument(t, router, f.ctx, http.MethodGet, orderPath, nil, http.StatusOK)
	callDocument(t, router, f.ctx, http.MethodPut, orderPath+"/repost", orderBody(order_state.Done, order), http.StatusOK)
	require.Empty(t, f.left(t, orderID))
	require.Zero(t, f.reserved(t, f.oil, orderID))

	refused := func(t *testing.T, response map[string]any) {
		t.Helper()
		require.Equal(t, customer_order.CodeClosed, response["code"], response)
		require.Empty(t, f.left(t, orderID))
		require.Zero(t, f.reserved(t, f.oil, orderID))
	}
	refused(t, callDocument(t, router, f.ctx, http.MethodPost, issuePath+"/unpost", nil, http.StatusUnprocessableEntity))
	refused(t, callDocument(t, router, f.ctx, http.MethodPost, issuePath+"/deletion-mark", map[string]any{"marked": true}, http.StatusUnprocessableEntity))
	less := requestLines(issue)
	less[1]["quantity"], less[1]["amount"] = 4, "3600"
	refused(t, repost(less, http.StatusUnprocessableEntity))
	reserve := f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(1), CustomerOrderID: &orderID})
	err := f.post(reserve)
	require.Error(t, err)
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, customer_order.CodeClosed, appErr.Code)
	repost(requestLines(issue), http.StatusOK)
	require.Empty(t, f.left(t, orderID))

	// Open again, the order awaits the one it cancelled, and the issue may
	// go: then the order awaits all of it and holds the reserve the issue
	// took from it.
	order = callDocument(t, router, f.ctx, http.MethodGet, orderPath, nil, http.StatusOK)
	callDocument(t, router, f.ctx, http.MethodPut, orderPath+"/repost", orderBody(order_state.Working, order), http.StatusOK)
	require.Equal(t, map[string]types.Quantity{"1": pieces(1)}, f.left(t, orderID))
	callDocument(t, router, f.ctx, http.MethodPost, issuePath+"/unpost", nil, http.StatusOK)
	require.Equal(t, map[string]types.Quantity{"1": pieces(2), "2": pieces(5)}, f.left(t, orderID))
	require.Equal(t, pieces(3), f.reserved(t, f.oil, orderID))
}

// An order closing works out what it cancels before it takes the locks of
// its posting. An issue unposted in between, while the order is still in
// progress, is not refused; the order's own posting, once it has the locks,
// finds that it would await the shipment again and refuses, and closing it
// again counts it.
func TestClosingAnOrderMeetsAShipmentChange(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)
	issue := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(4), OrderLine: new(order.Goods[1].Code)})
	issue.CustomerOrderID = &order.ID
	require.NoError(t, f.post(issue))

	order.StateID = new(order_state.Done)
	require.NoError(t, customer_order.ApplyState(f.ctx, order_state_repo.New(), order))
	require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error { return f.engine.Unpost(ctx, issue, noUpdate) }))
	err := f.post(order)
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, customer_order.CodeClosed, appErr.Code)
	require.Contains(t, appErr.Message, "Пока заказ закрывался")

	require.NoError(t, customer_order.ApplyState(f.ctx, order_state_repo.New(), order))
	require.NoError(t, f.post(order))
	require.Empty(t, f.left(t, order.ID))
}
