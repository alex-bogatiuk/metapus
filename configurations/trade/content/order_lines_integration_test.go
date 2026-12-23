//go:build integration

package content_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/order_state_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// twoLineOrder is a posted order of the same item in two lines at different
// prices: 2 at 1000 and 5 at 900, with enough free stock to ship them.
func (f *stockFixture) twoLineOrder(t *testing.T) *customer_order.CustomerOrder {
	t.Helper()
	require.NoError(t, f.post(f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(20)})))
	order := f.order(
		customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(2), Price: 100000, Amount: 200000},
		customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(5), Price: 90000, Amount: 450000},
	)
	require.NoError(t, f.post(order))
	return order
}

// left is what each line of the order still awaits, by its code.
func (f *stockFixture) left(t *testing.T, order id.ID) map[string]types.Quantity {
	t.Helper()
	balances, err := customer_orders.Register.Balances(f.ctx, accumulation.Filter{"customer_order_id": order})
	require.NoError(t, err)
	left := map[string]types.Quantity{}
	for _, b := range balances {
		if !b.Quantity.IsZero() {
			left[b.OrderLine] = b.Quantity
		}
	}
	return left
}

// An issue based on an order ships the lines that still await shipment, not
// the first lines of their items: their quantities, prices and codes.
func TestGoodsIssueShipsTheOrdersOpenLines(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)

	all := &goods_issue.GoodsIssue{}
	require.NoError(t, goods_issue.FromCustomerOrder(serverReaders{})(f.ctx, order, all))
	require.Len(t, all.Goods, 2)
	require.Equal(t, []int{1, 2}, []int{*all.Goods[0].OrderLine, *all.Goods[1].OrderLine})

	first := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(2), Price: 100000, Amount: 200000, OrderLine: new(1)})
	first.CustomerOrderID = &order.ID
	require.NoError(t, f.post(first))
	require.Equal(t, map[string]types.Quantity{"2": pieces(5)}, f.left(t, order.ID))

	rest := &goods_issue.GoodsIssue{}
	require.NoError(t, goods_issue.FromCustomerOrder(serverReaders{})(f.ctx, order, rest))
	require.Len(t, rest.Goods, 1)
	require.Equal(t, pieces(5), rest.Goods[0].Quantity)
	require.Equal(t, 2, *rest.Goods[0].OrderLine)
	require.Equal(t, types.MinorUnits(90000), rest.Goods[0].Price)
	require.Equal(t, types.MinorUnits(450000), rest.Goods[0].Amount)
}

// Three pieces for 100.00 shipped singly are charged 100.00: each issue is
// filled from the order, and the user leaves one piece of it at the price.
func TestPartialShipmentsAddUpToTheOrderLine(t *testing.T) {
	f := newStockFixture(t)
	require.NoError(t, f.post(f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(3)})))
	order := f.order(customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(3), Price: 3333, Amount: 10000})
	require.NoError(t, f.post(order))

	var charged types.MinorUnits
	for i, want := range []types.MinorUnits{10000, 6667, 3334} {
		draft := &goods_issue.GoodsIssue{}
		require.NoError(t, goods_issue.FromCustomerOrder(serverReaders{})(f.ctx, order, draft))
		require.Len(t, draft.Goods, 1)
		line := draft.Goods[0]
		require.Equal(t, pieces(int64(3-i)), line.Quantity)
		require.Equal(t, want, line.Amount)
		if line.Quantity > pieces(1) {
			line.Quantity, line.Reserve, line.Amount = pieces(1), min(line.Reserve, pieces(1)), line.Price
		}
		charged += line.Amount
		issue := f.issue(line)
		issue.CustomerOrderID = &order.ID
		require.NoError(t, f.post(issue))
	}
	require.Equal(t, order.Goods[0].Amount, charged)
}

// A line of an issue that names no order line takes the only one that awaits
// its quantity; the issue ships no line more than it ordered, even when
// another line of the item awaits enough.
func TestGoodsIssuePicksOrderLines(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)
	under := func(lines ...goods_issue.GoodsLine) *goods_issue.GoodsIssue {
		issue := f.issue(lines...)
		issue.CustomerOrderID = &order.ID
		return issue
	}
	line := func(quantity int64, orderLine *int) goods_issue.GoodsLine {
		return goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(quantity), OrderLine: orderLine}
	}

	// 3 fit only the second line, and 2 of it are left for the named one.
	issue := under(line(3, nil), line(2, new(2)))
	require.NoError(t, f.post(issue))
	require.Equal(t, 2, *issue.Goods[0].OrderLine)
	require.Equal(t, map[string]types.Quantity{"1": pieces(2)}, f.left(t, order.ID))

	// Posted again without the code, it counts its own shipment as awaited.
	issue.Goods[0].OrderLine = nil
	require.NoError(t, f.post(issue))
	require.Equal(t, 2, *issue.Goods[0].OrderLine)

	// The line the issue has used up does not stand in the way of the other.
	rest := under(line(1, nil))
	require.NoError(t, f.post(rest))
	require.Equal(t, 1, *rest.Goods[0].OrderLine)
	for _, doc := range []*goods_issue.GoodsIssue{issue, rest} {
		require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error { return f.engine.Unpost(ctx, doc, noUpdate) }))
	}

	// A named line takes its quantity before the others pick theirs.
	after := under(line(2, nil), line(4, new(2)))
	require.NoError(t, f.post(after))
	require.Equal(t, 1, *after.Goods[0].OrderLine)
	require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error { return f.engine.Unpost(ctx, after, noUpdate) }))

	// The first 3 take the second line; then neither awaits 3 more.
	twice := under(line(3, nil), line(3, nil))
	require.ErrorContains(t, f.post(twice), "Строка 2: укажите строку заказа")
	require.Equal(t, 2, *twice.Goods[0].OrderLine)
	require.Nil(t, twice.Goods[1].OrderLine)

	// Both lines await 1 and none awaits 6: the user names the line.
	for _, quantity := range []int64{1, 6} {
		unclear := under(line(quantity, nil))
		require.ErrorContains(t, f.post(unclear), "укажите строку заказа")
		require.Nil(t, unclear.Goods[0].OrderLine)
	}
	// A named line is shipped no more than it awaits. A code that names no
	// line of the order is dropped, and the line is picked afresh.
	require.ErrorContains(t, f.post(under(line(3, new(1)))), "Строка заказа «1»")
	unknown := under(line(1, new(7)))
	require.ErrorContains(t, f.post(unknown), "укажите строку заказа")
	require.Nil(t, unknown.Goods[0].OrderLine)
	require.Equal(t, map[string]types.Quantity{"1": pieces(2), "2": pieces(5)}, f.left(t, order.ID))

	// Without an order a line names none.
	alone := f.issue(line(1, new(1)))
	require.NoError(t, f.post(alone))
	require.Nil(t, alone.Goods[0].OrderLine)
	negative := under(line(1, new(-1)))
	require.ErrorContains(t, f.post(negative), "укажите строку заказа")
	require.Nil(t, negative.Goods[0].OrderLine)
	other := under(line(1, new(1)))
	other.Basis = entity.TypedRef{Type: customer_order.Definition.Name, ID: id.New()}
	require.ErrorContains(t, f.post(other), "не совпадает с основанием")
}

// Two issues ship the same line at once: the register lets one through.
func TestGoodsIssuesOfOneLineAtOnce(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)
	results := make(chan error, 2)
	for range cap(results) {
		issue := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(4), OrderLine: new(2)})
		issue.CustomerOrderID = &order.ID
		go func() { results <- f.post(issue) }()
	}
	failed := 0
	for range cap(results) {
		if err := <-results; err != nil {
			require.ErrorContains(t, err, "Строка заказа «2»")
			failed++
		}
	}
	require.Equal(t, 1, failed)
	require.Equal(t, map[string]types.Quantity{"1": pieces(2), "2": pieces(1)}, f.left(t, order.ID))
}

// An issue of another organization does not ship the order.
func TestGoodsIssueShipsItsOrganizationsOrder(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)
	other := id.New()
	_, err := f.db.Pool.Exec(f.ctx, `INSERT INTO cat_organizations (id, code, name) VALUES ($1, 'ORG-B', 'Организация Б')`, other)
	require.NoError(t, err)
	named := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(1), OrderLine: new(1)})
	named.CustomerOrderID, named.OrganizationID = &order.ID, &other
	// The code names a line the order has only for its own organization: to
	// another one it names nothing, and it would tell what is not its own.
	require.ErrorContains(t, f.post(named), "укажите строку заказа")
	require.Nil(t, named.Goods[0].OrderLine)
	unnamed := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(3)})
	unnamed.CustomerOrderID, unnamed.OrganizationID = &order.ID, &other
	require.ErrorContains(t, f.post(unnamed), "укажите строку заказа")
}

// A closed order cancels what each of its lines did not ship, and gives no
// new issue even when one of its issues is unposted.
func TestClosedOrderCancelsByLine(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)
	issue := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(4), OrderLine: new(2)})
	issue.CustomerOrderID = &order.ID
	require.NoError(t, f.post(issue))

	order.StateID = new(order_state.Done)
	for range 2 { // saving a closed order again changes nothing
		require.NoError(t, customer_order.ApplyState(f.ctx, order_state_repo.New(), order))
		require.NoError(t, f.post(order))
		require.Equal(t, pieces(2), order.Goods[0].Cancelled)
		require.Equal(t, pieces(1), order.Goods[1].Cancelled)
		require.Empty(t, f.left(t, order.ID))
	}
	require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error { return f.engine.Unpost(ctx, issue, noUpdate) }))
	require.ErrorContains(t, goods_issue.FromCustomerOrder(serverReaders{})(f.ctx, order, &goods_issue.GoodsIssue{}), "nothing left to ship")
	// A reader who may not see the status sees it empty: that is no order in progress.
	hidden := *order
	hidden.Status = ""
	require.ErrorContains(t, goods_issue.FromCustomerOrder(serverReaders{})(f.ctx, &hidden, &goods_issue.GoodsIssue{}), "nothing left to ship")
}

// The codes live through the API: a kept line keeps its code when lines
// move, a new one gets the next, a removed one's is not given again; an
// issue based on the order ships each line at its price, saved as it came,
// and the next one takes only what is left; an issue moved to another order
// names that order's lines afresh.
func TestOrderLineCodesThroughTheAPI(t *testing.T) {
	f := newStockFixture(t)
	require.NoError(t, f.post(f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(20)}, goods_receipt.GoodsLine{ItemID: f.pads, Quantity: pieces(5)})))
	router := f.settlementRouter(t)
	orders, issues := documentPath(customer_order.Definition), documentPath(goods_issue.Definition)
	column := func(doc map[string]any, field string) []string {
		var out []string
		for _, row := range doc["goods"].([]any) {
			out = append(out, fmt.Sprint(row.(map[string]any)[field]))
		}
		return out
	}
	line := func(item id.ID, quantity, reserve, price int, lineID any) map[string]any {
		out := map[string]any{"itemId": item, "quantity": quantity, "reserve": reserve, "price": fmt.Sprint(price), "amount": fmt.Sprint(price * quantity)}
		if lineID != nil {
			out["lineId"] = lineID
		}
		return out
	}
	newOrder := func(number string, lines ...map[string]any) map[string]any {
		body := f.documentBody(customer_order.Definition, number)
		body["organizationId"], body["stateId"], body["goods"] = f.organization, order_state.Working, lines
		return callDocument(t, router, f.ctx, http.MethodPost, orders, body, http.StatusCreated)
	}
	update := func(order map[string]any, lines ...map[string]any) map[string]any {
		body := f.documentBody(customer_order.Definition, order["number"].(string))
		body["organizationId"], body["stateId"], body["version"], body["goods"] = f.organization, order_state.Working, order["version"], lines
		return callDocument(t, router, f.ctx, http.MethodPut, orders+"/"+order["id"].(string), body, http.StatusOK)
	}

	order := newOrder("ЗК-031", line(f.oil, 2, 2, 1000, nil), line(f.oil, 5, 1, 900, nil))
	require.Equal(t, []string{"1", "2"}, column(order, "code"))
	kept := column(order, "lineId")
	// The second line goes first, a new one comes between them; then the
	// new one, the last given, is removed and another is added.
	order = update(order, line(f.oil, 5, 1, 900, kept[1]), line(f.pads, 1, 0, 800, nil), line(f.oil, 2, 2, 1000, kept[0]))
	require.Equal(t, []string{"2", "3", "1"}, column(order, "code"))
	order = update(order, line(f.oil, 5, 1, 900, kept[1]), line(f.oil, 2, 2, 1000, kept[0]))
	order = update(order, line(f.oil, 5, 1, 900, kept[1]), line(f.oil, 2, 2, 1000, kept[0]), line(f.pads, 1, 0, 800, nil))
	require.Equal(t, []string{"2", "1", "4"}, column(order, "code"))
	orderPath := orders + "/" + order["id"].(string)
	callDocument(t, router, f.ctx, http.MethodPost, orderPath+"/post", nil, http.StatusOK)

	basedOn := issues + "/based-on/customer_order/" + order["id"].(string)
	draft := callDocument(t, router, f.ctx, http.MethodGet, basedOn, nil, http.StatusOK)
	require.Equal(t, []string{"2", "1", "4"}, column(draft, "orderLine"))
	require.Equal(t, []string{"900", "1000", "800"}, column(draft, "price"))
	require.Equal(t, []string{"3", "0", "0"}, column(draft, "reserve"), "the order's reserve of the item goes to its lines in their order")
	// The draft is saved as it came, but ships only 3 of the second line.
	body := map[string]any{}
	for _, key := range []string{"date", "organizationId", "customerId", "warehouseId", "currencyId", "customerOrderId", "basis"} {
		body[key] = draft[key]
	}
	goods := requestLines(draft)
	goods[0]["quantity"], goods[0]["amount"] = 3, "2700"
	body["number"] = "РН-031"
	body["goods"], body["postImmediately"] = goods, true
	issue := callDocument(t, router, f.ctx, http.MethodPost, issues, body, http.StatusCreated)
	issuePath := issues + "/" + issue["id"].(string)
	issue = callDocument(t, router, f.ctx, http.MethodGet, issuePath, nil, http.StatusOK)
	require.Equal(t, []string{"2", "1", "4"}, column(issue, "orderLine"))
	left := map[string]types.Quantity{"2": pieces(2)}
	orderID := id.MustParse(order["id"].(string))
	require.Equal(t, left, f.left(t, orderID))

	// Reposted as it was read, it ships the same lines.
	body["version"], body["goods"] = issue["version"], requestLines(issue)
	delete(body, "postImmediately")
	callDocument(t, router, f.ctx, http.MethodPut, issuePath+"/repost", body, http.StatusOK)
	require.Equal(t, left, f.left(t, orderID))

	rest := callDocument(t, router, f.ctx, http.MethodGet, basedOn, nil, http.StatusOK)
	require.Equal(t, []string{"2"}, column(rest, "orderLine"))
	require.Equal(t, []string{"2"}, column(rest, "quantity"))
	require.Equal(t, []string{"900"}, column(rest, "price"))
	require.Equal(t, []string{"1800"}, column(rest, "amount"))

	// Codes are the tenant's: the next order's lines go on from the first's.
	other := newOrder("ЗК-032", line(f.oil, 1, 0, 700, nil), line(f.oil, 1, 0, 600, nil))
	require.Equal(t, []string{"5", "6"}, column(other, "code"))
	callDocument(t, router, f.ctx, http.MethodPost, orders+"/"+other["id"].(string)+"/post", nil, http.StatusOK)
	otherID := id.MustParse(other["id"].(string))

	header := map[string]any{}
	for _, key := range []string{"date", "organizationId", "customerId", "warehouseId", "currencyId"} {
		header[key] = draft[key]
	}
	issueBody := func(number string, order any, lines ...map[string]any) map[string]any {
		body := maps.Clone(header)
		body["number"], body["customerOrderId"], body["goods"] = number, order, lines
		return body
	}
	oil := func(price, code int) map[string]any {
		out := map[string]any{"itemId": f.oil, "quantity": 1, "price": fmt.Sprint(price), "amount": fmt.Sprint(price)}
		if code != 0 {
			out["orderLine"] = code
		}
		return out
	}
	// A draft of the first order moved to the other one loses its code the
	// same way; named, the other's line stays.
	body = issueBody("РН-033", order["id"], oil(900, 2))
	moved := callDocument(t, router, f.ctx, http.MethodPost, issues, body, http.StatusCreated)
	require.Equal(t, []string{"2"}, column(moved, "orderLine"))
	movedPath := issues + "/" + moved["id"].(string)
	body["customerOrderId"], body["version"] = other["id"], moved["version"]
	moved = callDocument(t, router, f.ctx, http.MethodPut, movedPath, body, http.StatusOK)
	require.Equal(t, []string{"<nil>"}, column(moved, "orderLine"))
	body["version"], body["goods"] = moved["version"], []map[string]any{oil(600, 6)}
	moved = callDocument(t, router, f.ctx, http.MethodPut, movedPath, body, http.StatusOK)
	require.Equal(t, []string{"6"}, column(moved, "orderLine"))
	callDocument(t, router, f.ctx, http.MethodPost, movedPath+"/post", nil, http.StatusOK)
	require.Equal(t, map[string]types.Quantity{"5": pieces(1)}, f.left(t, otherID))

	// Posted, it moves to a third order by a repost that names the second
	// of two lines that both await 1: the choice stands, and the other
	// order's line awaits again.
	third := newOrder("ЗК-033", line(f.oil, 1, 0, 500, nil), line(f.oil, 1, 0, 400, nil))
	require.Equal(t, []string{"7", "8"}, column(third, "code"))
	callDocument(t, router, f.ctx, http.MethodPost, orders+"/"+third["id"].(string)+"/post", nil, http.StatusOK)
	thirdID := id.MustParse(third["id"].(string))
	moved = callDocument(t, router, f.ctx, http.MethodGet, movedPath, nil, http.StatusOK)
	body["customerOrderId"], body["version"], body["goods"] = third["id"], moved["version"], []map[string]any{oil(400, 8)}
	moved = callDocument(t, router, f.ctx, http.MethodPut, movedPath+"/repost", body, http.StatusOK)
	require.Equal(t, []string{"8"}, column(moved, "orderLine"))
	require.Equal(t, map[string]types.Quantity{"7": pieces(1)}, f.left(t, thirdID))
	require.Equal(t, map[string]types.Quantity{"5": pieces(1), "6": pieces(1)}, f.left(t, otherID))

	// The line a draft named is removed from its order and another of the
	// item, at another price, is added: the draft loses the code and is not
	// given the new line, and it does not post until the user names one.
	fourth := newOrder("ЗК-034", line(f.oil, 1, 0, 500, nil))
	fourthPath := orders + "/" + fourth["id"].(string)
	callDocument(t, router, f.ctx, http.MethodPost, fourthPath+"/post", nil, http.StatusOK)
	old := callDocument(t, router, f.ctx, http.MethodPost, issues, issueBody("РН-034", fourth["id"], oil(500, 0)), http.StatusCreated)
	require.Equal(t, []string{"9"}, column(old, "orderLine"))
	fourth = callDocument(t, router, f.ctx, http.MethodGet, fourthPath, nil, http.StatusOK)
	change := f.documentBody(customer_order.Definition, fourth["number"].(string))
	change["organizationId"], change["stateId"], change["version"] = f.organization, order_state.Working, fourth["version"]
	change["goods"] = []map[string]any{line(f.oil, 1, 0, 400, nil)}
	fourth = callDocument(t, router, f.ctx, http.MethodPut, fourthPath+"/repost", change, http.StatusOK)
	require.Equal(t, []string{"10"}, column(fourth, "code"))
	oldPath := issues + "/" + old["id"].(string)
	body = issueBody("РН-034", fourth["id"], requestLines(old)...)
	body["version"] = old["version"]
	old = callDocument(t, router, f.ctx, http.MethodPut, oldPath, body, http.StatusOK)
	require.Equal(t, []string{"<nil>"}, column(old, "orderLine"))
	refused := callDocument(t, router, f.ctx, http.MethodPost, oldPath+"/post", nil, http.StatusBadRequest)
	require.Contains(t, refused["message"], "укажите строку заказа")
	// Saved again as it was read, as the form's «Провести» sends it, the
	// line is not picked: the issue already had it.
	body["version"], body["goods"] = old["version"], requestLines(old)
	refused = callDocument(t, router, f.ctx, http.MethodPut, oldPath+"/repost", body, http.StatusBadRequest)
	require.Contains(t, refused["message"], "укажите строку заказа")
	require.Equal(t, map[string]types.Quantity{"10": pieces(1)}, f.left(t, id.MustParse(fourth["id"].(string))))

	// The order is taken off the draft: its codes go with it, and it saves.
	body = issueBody("РН-034", nil, oil(500, 10))
	body["version"] = old["version"]
	old = callDocument(t, router, f.ctx, http.MethodPut, oldPath, body, http.StatusOK)
	require.Nil(t, old["customerOrderId"])
	require.Equal(t, []string{"<nil>"}, column(old, "orderLine"))

	// A code of another order names none of this one's lines: a new issue
	// under an order whose only line awaits the quantity, sent with the code
	// a form kept from the order it showed before, gets the line empty, not
	// the one picked in its place; sent empty, it gets that line.
	fifth := newOrder("ЗК-035", line(f.oil, 3, 0, 1000, nil))
	require.Equal(t, []string{"11"}, column(fifth, "code"))
	callDocument(t, router, f.ctx, http.MethodPost, orders+"/"+fifth["id"].(string)+"/post", nil, http.StatusOK)
	stale := callDocument(t, router, f.ctx, http.MethodPost, issues, issueBody("РН-035", fifth["id"], oil(1000, 1)), http.StatusCreated)
	require.Equal(t, []string{"<nil>"}, column(stale, "orderLine"))
	body = issueBody("РН-036", fifth["id"], oil(1000, 0))
	picked := callDocument(t, router, f.ctx, http.MethodPost, issues, body, http.StatusCreated)
	require.Equal(t, []string{"11"}, column(picked, "orderLine"))

	// A line added to the saved issue, which comes without its line ID, is
	// saved for the first time and is picked, by a save and by a repost.
	pickedPath := issues + "/" + picked["id"].(string)
	body["version"], body["goods"] = picked["version"], append(requestLines(picked), oil(1000, 0))
	picked = callDocument(t, router, f.ctx, http.MethodPut, pickedPath, body, http.StatusOK)
	require.Equal(t, []string{"11", "11"}, column(picked, "orderLine"))
	body["version"], body["goods"] = picked["version"], append(requestLines(picked), oil(1000, 0))
	picked = callDocument(t, router, f.ctx, http.MethodPut, pickedPath+"/repost", body, http.StatusOK)
	require.Equal(t, []string{"11", "11", "11"}, column(picked, "orderLine"))
	require.Empty(t, f.left(t, id.MustParse(fifth["id"].(string))))
}

// The pick shows what an order awaits by line, so it picks only for a reader
// who may see that: the register's lines, items and quantities, the order
// under its record policies and the codes and items of its lines, without record policies of
// the register, whose balances they cannot filter. For anyone else a code is
// kept as it came, so the answer does not tell whether it is the order's,
// and the issue based on the order is refused.
func TestOrderLinesPickedOnlyForTheirReaders(t *testing.T) {
	f := newStockFixture(t)
	require.NoError(t, f.post(f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(20)})))
	router := f.settlementRouter(t)
	// The order is stored through its routes: the issue refers to it.
	body := f.documentBody(customer_order.Definition, "ЗК-033")
	body["organizationId"], body["stateId"] = f.organization, order_state.Working
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 2, "price": "1000", "amount": "2000"}}
	order := callDocument(t, router, f.ctx, http.MethodPost, documentPath(customer_order.Definition), body, http.StatusCreated)
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(customer_order.Definition)+"/"+order["id"].(string)+"/post", nil, http.StatusOK)
	orderCode := order["goods"].([]any)[0].(map[string]any)["code"]
	issues := documentPath(goods_issue.Definition)
	writer := f.documentUser(goods_issue.Definition)
	written := 0
	write := func(t *testing.T, ctx context.Context, code any, want int) string {
		t.Helper()
		written++
		body := f.documentBody(goods_issue.Definition, fmt.Sprintf("РН-%03d", written))
		body["organizationId"], body["customerOrderId"] = f.organization, order["id"]
		line := map[string]any{"itemId": f.oil, "quantity": 1, "price": "1000", "amount": "1000"}
		if code != nil {
			line["orderLine"] = code
		}
		body["goods"] = []map[string]any{line}
		issue := callDocument(t, router, ctx, http.MethodPost, issues, body, want)
		if want != http.StatusCreated {
			return issue["code"].(string)
		}
		return fmt.Sprint(issue["goods"].([]any)[0].(map[string]any)["orderLine"])
	}
	permissions := func(drop string) context.Context {
		user := appctx.GetUser(writer)
		var kept []string
		for _, permission := range append(slices.Clone(user.Permissions), "document:customer_order:read") {
			if permission != drop {
				kept = append(kept, permission)
			}
		}
		return f.db.Context(appctx.UserContext{UserID: user.UserID, Permissions: kept})
	}
	code := fmt.Sprint(orderCode)
	reader := permissions("")
	require.Equal(t, code, write(t, reader, nil, http.StatusCreated))
	require.Equal(t, "<nil>", write(t, reader, 999, http.StatusCreated))
	basedOn := issues + "/based-on/customer_order/" + order["id"].(string)
	callDocument(t, router, reader, http.MethodGet, basedOn, nil, http.StatusOK)
	deny := func(entity string) security.PolicyRule {
		return &security_profile.PolicyRule{ID: id.New(), EntityName: entity, Expression: "true", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	}
	for name, ctx := range map[string]context.Context{
		"no right to the register": permissions("register:customer_orders:read"),
		"the code hidden": withSecurityProfile(reader, nil, map[string]*security.FieldPolicy{
			"customer_order:read": {AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*", "-code"}}},
		}),
		"the quantity hidden": withSecurityProfile(reader, nil, map[string]*security.FieldPolicy{
			"customer_orders:read": {AllowedFields: []string{"*", "-quantity"}},
		}),
		"the register's item hidden": withSecurityProfile(reader, nil, map[string]*security.FieldPolicy{
			"customer_orders:read": {AllowedFields: []string{"*", "-item_id"}},
		}),
		"the order's item hidden": withSecurityProfile(reader, nil, map[string]*security.FieldPolicy{
			"customer_order:read": {AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*", "-item_id"}}},
		}),
		"no right to the order": permissions("document:customer_order:read"),
		"the order denied":      sdktest.WithPolicyRules(reader, []security.PolicyRule{deny("customer_order")}),
		"the register of another organization": withEntityScope(reader, customer_orders.Register.Key(), map[string][]string{
			settlement_parties.OrganizationDimension: {id.New().String()},
		}),
		"the register denied": sdktest.WithPolicyRules(reader, []security.PolicyRule{deny(customer_orders.Register.Key())}),
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, "<nil>", write(t, ctx, nil, http.StatusCreated))
			require.Equal(t, code, write(t, ctx, orderCode, http.StatusCreated))
			require.Equal(t, "999", write(t, ctx, 999, http.StatusCreated), "a code is not checked against the order it would show")
			callDocument(t, router, ctx, http.MethodGet, basedOn, nil, http.StatusForbidden)
		})
	}
}

// The stored lines are read only for a line that comes empty: an issue whose
// lines all name theirs needs none of them.
func TestOrderLinesReadStoredLinesForEmptyOnes(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)
	issue := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(1), OrderLine: new(order.Goods[0].Code)})
	issue.CustomerOrderID = &order.ID
	pick := goods_issue.PickOrderLines(serverReaders{}, unreadLines{})
	require.NoError(t, pick(f.ctx, issue))
	issue.Goods = append(issue.Goods, goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(1)})
	require.ErrorIs(t, pick(f.ctx, issue), errLinesRead)
}

var errLinesRead = errors.New("the stored lines are read")

// unreadLines fails the pick that reads them.
type unreadLines struct{}

func (unreadLines) LineIDs(context.Context, id.ID) (map[id.ID]bool, error) { return nil, errLinesRead }

// withEntityScope limits what the reader of ctx sees of one entity to the
// dimension values, leaving the rest as it was.
func withEntityScope(ctx context.Context, entity string, dimensions map[string][]string) context.Context {
	profile := &security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{entity: dimensions}}
	return security.WithDataScope(ctx, sdktest.BuildSecurityContext(profile, false).DataScope)
}

// requestLines are the written fields of a document's goods lines, as a form
// sends them back.
func requestLines(doc map[string]any) []map[string]any {
	var lines []map[string]any
	for _, row := range doc["goods"].([]any) {
		in := row.(map[string]any)
		line := map[string]any{}
		for _, key := range []string{"lineId", "itemId", "quantity", "reserve", "price", "amount", "orderLine"} {
			if value, ok := in[key]; ok && value != nil && (key != "lineId" || value != "") {
				line[key] = value
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// The fulfilment report shows each line's ordered, shipped and awaited
// quantity, opens the issues behind a shipment, and keeps to the reader's
// permission and organizations.
func TestCustomerOrdersReport(t *testing.T) {
	f := newStockFixture(t)
	order := f.twoLineOrder(t)
	issue := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(4), OrderLine: new(2)})
	issue.CustomerOrderID = &order.ID
	require.NoError(t, f.post(issue))

	router := f.reportRouter(t)
	path := "/reports/" + content.CustomerOrdersReport
	reader := f.reportReader("report:"+content.CustomerOrdersReport+":read", "register:customer_orders:read")
	period := map[string]any{"from_date": "2026-11-01", "to_date": "2026-11-30"}
	query := map[string]any{"select": []string{"customer_order_id", "customer_order_id.number", "order_line", "item_id", "item_id.name", "quantity_receipt", "quantity_expense", "quantity_closing"}, "filters": period}
	rows := reportItems(t, callReport(t, router, reader, http.MethodPost, path, query, 200))
	require.Len(t, rows, 2)
	byLine := map[string][3]string{}
	for _, row := range rows {
		byLine[row["order_line"].(string)] = [3]string{fmt.Sprint(row["quantity_receipt"]), fmt.Sprint(row["quantity_expense"]), fmt.Sprint(row["quantity_closing"])}
	}
	require.Equal(t, map[string][3]string{"1": {"2", "0", "2"}, "2": {"5", "4", "1"}}, byLine)

	var opened struct {
		Items []map[string]any `json:"items"`
	}
	shipped := rows[slices.IndexFunc(rows, func(row map[string]any) bool { return row["order_line"] == "2" })]
	require.NoError(t, json.Unmarshal(callReport(t, router, reader, http.MethodPost, path+"/drilldown", map[string]any{"query": query, "column": "quantity_expense", "row": shipped}, 200), &opened))
	require.Len(t, opened.Items, 1)
	require.Contains(t, fmt.Sprint(opened.Items[0]["recorder"]), issue.ID.String())

	var meta struct {
		Columns []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		} `json:"columns"`
	}
	require.NoError(t, json.Unmarshal(callReport(t, router, reader, http.MethodGet, path+"/metadata", nil, 200), &meta))
	labels := map[string]string{}
	for _, column := range meta.Columns {
		labels[column.Key] = column.Label
	}
	require.Equal(t, "Отгружено", labels["quantity_expense"])
	require.Equal(t, "Осталось отгрузить", labels["quantity_closing"])

	callReport(t, router, f.reportReader("report:"+content.CustomerOrdersReport+":read"), http.MethodPost, path, query, 403)
	scoped := func(organization id.ID) []map[string]any {
		ctx := withSecurityProfile(reader, map[string][]string{"organization": {organization.String()}}, nil)
		return reportItems(t, callReport(t, router, ctx, http.MethodPost, path, query, 200))
	}
	require.Len(t, scoped(f.organization), 2)
	require.Empty(t, scoped(id.New()))
}
