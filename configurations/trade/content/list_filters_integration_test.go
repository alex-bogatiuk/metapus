//go:build integration

package content_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

func TestEveryOfferedFilterApplies(t *testing.T) {
	sdktest.CheckFilters(t, content.Trade())
}

// Documents are found by the items of their lines and by their customer,
// under the rules of table parts and of headers.
func TestOrdersFilteredThroughReferences(t *testing.T) {
	f := newStockFixture(t)
	alpha, beta, filterItem, belt := id.New(), id.New(), id.New(), id.New()
	f.exec(t, `INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'C-A','Альфа'),($2,'C-B','Бета')`, alpha, beta)
	f.exec(t, `INSERT INTO cat_items(id,code,name) VALUES ($1,'I-F','Фильтр'),($2,'I-B','Ремень')`, filterItem, belt)
	for number, order := range map[string]struct {
		customer id.ID
		items    []id.ID
	}{"MIXED": {alpha, []id.ID{filterItem, belt}}, "BELT": {beta, []id.ID{belt}}, "NONE": {beta, nil}} {
		orderID := id.New()
		f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,customer_id,payer_id,organization_id,warehouse_id,currency_id,status)
			VALUES ($1,$2,$3,$4,$4,$5,$6,$7,'open')`, orderID, time.Now(), number, order.customer, f.organization, f.warehouse, f.currency)
		for i, item := range order.items {
			f.exec(t, `INSERT INTO doc_customer_orders__goods(line_id,document_id,line_no,code,item_id,quantity,price,amount)
				VALUES ($1,$2,$3,$3,$4,10000,100,100)`, id.New(), orderID, i+1, item)
		}
	}
	meta := sdktest.BuildReadRegistry(f.reg)
	ctx := sdktest.WithReadService(f.ctx, sdktest.NewAuthorizedReadService(meta, nil))
	router := gin.New()
	router.Use(sdktest.ErrorHandler())
	sdktest.EntityRoutes(router.Group(""), f.reg, meta, nil)
	for _, tt := range []struct {
		field, operator string
		value           any
		want            []string
	}{
		{"customer_id.name", "eq", "Альфа", []string{"MIXED"}},
		{"customer_id.name", "neq", "Альфа", []string{"BELT", "NONE"}},
		{"goods.item_id.name", "eq", "Фильтр", []string{"MIXED"}},
		{"goods.item_id.name", "contains", "рем", []string{"MIXED", "BELT"}},
		{"goods.item_id.name", "neq", "Фильтр", []string{"BELT", "NONE"}},
		{"goods.item_id.article", "null", nil, []string{}},
	} {
		raw, err := json.Marshal([]map[string]any{{"field": tt.field, "operator": tt.operator, "value": tt.value}})
		require.NoError(t, err)
		page := callDocument(t, router, ctx, http.MethodGet, "/document/customer-order?filter="+url.QueryEscape(string(raw)), nil, 200)
		numbers := []string{}
		for _, item := range page["items"].([]any) {
			numbers = append(numbers, item.(map[string]any)["number"].(string))
		}
		require.ElementsMatch(t, tt.want, numbers, "%s %s", tt.field, tt.operator)
	}
}

// referredOrders are three orders told apart by what they refer to: DEALER of a
// customer in the group dealers, with its contract and an item in the group
// tires; PLAIN and BARE, the latter without a contract, of a customer and an
// item in no group.
type referredOrders struct{ dealers, alpha, tires id.ID }

func (f *stockFixture) addReferredOrders(t *testing.T) referredOrders {
	t.Helper()
	dealers, alpha, retail, tires := id.New(), id.New(), id.New(), id.New()
	f.exec(t, `INSERT INTO cat_counterparties(id,code,name,is_folder) VALUES ($1,'G-D','Дилеры',TRUE)`, dealers)
	f.exec(t, `INSERT INTO cat_counterparties(id,code,name,parent_id) VALUES ($1,'C-A','Альфа',$2)`, alpha, dealers)
	f.exec(t, `INSERT INTO cat_price_types(id,code,name,currency_id) VALUES ($1,'P-R','Розница',$2)`, retail, f.currency)
	f.exec(t, `INSERT INTO cat_items(id,code,name,is_folder) VALUES ($1,'G-T','Шины',TRUE)`, tires)
	f.exec(t, `UPDATE cat_items SET parent_id=$1 WHERE id=$2`, tires, f.pads)
	dealer, plain := f.addContract(t, alpha, "sale", nil), f.addContract(t, f.supplier, "sale", nil)
	f.exec(t, `INSERT INTO cat_contracts__trade(id,price_type_id) VALUES ($1,$2)`, dealer, retail)
	for number, order := range map[string]struct {
		customer id.ID
		contract *id.ID
		item     id.ID
	}{"DEALER": {alpha, &dealer, f.pads}, "PLAIN": {f.supplier, &plain, f.oil}, "BARE": {f.supplier, nil, f.oil}} {
		doc := f.order(customer_order.GoodsLine{ItemID: order.item, Quantity: pieces(1), Price: 100, Amount: 100})
		doc.Number, doc.CustomerID, doc.ContractID = number, order.customer, order.contract
		orderID := doc.ID
		f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,customer_id,payer_id,organization_id,warehouse_id,currency_id,contract_id,total_amount,status)
			VALUES ($1,$2,$3,$4,$4,$5,$6,$7,$8,100,'open')`, orderID, doc.Date, number, order.customer, f.organization, f.warehouse, f.currency, order.contract)
		f.exec(t, `INSERT INTO doc_customer_orders__goods(line_id,document_id,line_no,code,item_id,quantity,price,amount)
			VALUES ($1,$2,1,1,$3,10000,100,100)`, id.New(), orderID, order.item)
		require.NoError(t, f.post(doc))
	}
	return referredOrders{dealers: dealers, alpha: alpha, tires: tires}
}

// filterQuery is a request for the orders selected by one condition.
func filterQuery(t *testing.T, path, field, operator string, value any) string {
	t.Helper()
	raw, err := json.Marshal([]map[string]any{{"field": field, "operator": operator, "value": value}})
	require.NoError(t, err)
	return path + "?filter=" + url.QueryEscape(string(raw))
}

// A filter passes several references: a contract, its customer and the group of
// the customer. Every object on the way must be readable; one closed by a rule
// reads as an empty reference. A report filters by the same path.
func TestFiltersPassSeveralReferences(t *testing.T) {
	f := newStockFixture(t)
	alpha := f.addReferredOrders(t).alpha
	router := f.reportRouter(t)
	sdktest.EntityRoutes(router.Group(""), f.reg, sdktest.BuildReadRegistry(f.reg), nil)
	reader := f.reportReader("report:"+content.CustomerOrdersReport+":read", "register:customer_orders:read", "catalog:price_type:read")
	query := func(field, operator string, value any) string {
		return filterQuery(t, "/document/customer-order", field, operator, value)
	}
	orders := func(ctx context.Context, field, operator string, value any) []string {
		t.Helper()
		numbers := []string{}
		for _, item := range callDocument(t, router, ctx, http.MethodGet, query(field, operator, value), nil, 200)["items"].([]any) {
			numbers = append(numbers, item.(map[string]any)["number"].(string))
		}
		return numbers
	}
	for _, tt := range []struct {
		field, operator string
		value           any
		want            []string
	}{
		{"contract_id.counterparty_id.name", "eq", "Альфа", []string{"DEALER"}},
		{"contract_id.counterparty_id.name", "neq", "Альфа", []string{"PLAIN", "BARE"}},
		{"contract_id.counterparty_id.name", "null", nil, []string{"BARE"}},
		{"contract_id.counterparty_id", "eq", alpha, []string{"DEALER"}},
		{"contract_id.counterparty_id.parent_id.name", "contains", "дил", []string{"DEALER"}},
		{"contract_id.counterparty_id.parent_id.name", "null", nil, []string{"PLAIN", "BARE"}},
		{"contract_id.counterparty_id.parent_id.name", "not_null", nil, []string{"DEALER"}},
		{"contract_id.price_type_id.currency_id.iso_code", "eq", "RUB", []string{"DEALER"}},
		{"goods.item_id.parent_id.name", "eq", "Шины", []string{"DEALER"}},
		{"goods.item_id.parent_id.name", "neq", "Шины", []string{"PLAIN", "BARE"}},
		{"goods.item_id.parent_id.name", "null", nil, []string{"PLAIN", "BARE"}},
	} {
		require.ElementsMatch(t, tt.want, orders(reader, tt.field, tt.operator, tt.value), "%s %s", tt.field, tt.operator)
	}
	callDocument(t, router, reader, http.MethodGet, query("contract_id.counterparty_id.parent_id.parent_id.name", "eq", "x"), nil, 400)

	report := func(ctx context.Context, want int, field string, value any) []map[string]any {
		t.Helper()
		data := callReport(t, router, ctx, http.MethodPost, "/reports/"+content.CustomerOrdersReport, map[string]any{
			"filters": map[string]any{"from_date": "2026-11-01", "to_date": "2026-12-01"}, "select": []string{"customer_order_id.number"},
			"advancedFilters": []map[string]any{{"field": field, "operator": "eq", "value": value}},
		}, want)
		if want != http.StatusOK {
			return nil
		}
		return reportItems(t, data)
	}
	for field, value := range map[string]any{
		"customer_order_id.contractId.counterpartyId.name": "Альфа",
		"customer_order_id.contractId.priceTypeId.name":    "Розница",
	} {
		rows := report(reader, 200, field, value)
		require.Len(t, rows, 1, field)
		require.Equal(t, "DEALER", rows[0]["customer_order_id__number"])
	}
	require.Len(t, report(reader, 200, "customer_order_id.totalAmount", "100"), 3, "an amount needs no currency to be compared")
	report(reader, 400, "customer_order_id.contractId.counterpartyId.parentId.name", "x")

	// offered are the fields the panel shows behind path and those the report shows.
	offered := func(ctx context.Context, path string) string {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/meta/customer_order/filters?path="+path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code)
		return rec.Body.String()
	}
	reportFields := func(ctx context.Context) string {
		return string(callReport(t, router, ctx, http.MethodGet, "/reports/"+content.CustomerOrdersReport+"/metadata", nil, 200))
	}
	const reportName = `"customer_order_id.contractId.counterpartyId.name"`
	require.Contains(t, offered(reader, "contractId.counterpartyId"), `"parentId"`)
	require.Contains(t, reportFields(reader), reportName)

	stranger := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: slices.DeleteFunc(slices.Clone(appctx.GetUser(reader).Permissions), func(p string) bool { return p == "catalog:counterparty:read" })})
	hidden := sdktest.WithFieldPolicies(reader, map[string]*security.FieldPolicy{"counterparty:read": {AllowedFields: []string{"*", "-name"}}})
	blocked := sdktest.WithFieldPolicies(reader, map[string]*security.FieldPolicy{"contract:read": {AllowedFields: []string{"*", "-counterparty_id"}}})
	for name, ctx := range map[string]context.Context{"no right to the customer": stranger, "its name is hidden": hidden, "the contract hides its customer": blocked} {
		callDocument(t, router, ctx, http.MethodGet, query("contract_id.counterparty_id.name", "eq", "Альфа"), nil, 403)
		require.NotContains(t, offered(ctx, "contractId.counterpartyId"), `"name"`, name)
		require.NotContains(t, reportFields(ctx), reportName, name)
		report(ctx, 403, "customer_order_id.contractId.counterpartyId.name", "Альфа")
	}
	rule := &security_profile.PolicyRule{ID: id.New(), EntityName: "counterparty", Expression: "doc.code == 'C-A'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	ruled := sdktest.WithPolicyRules(reader, []security.PolicyRule{rule})
	require.Empty(t, orders(ruled, "contract_id.counterparty_id.parent_id.name", "eq", "Дилеры"))
	require.ElementsMatch(t, []string{"DEALER", "BARE"}, orders(ruled, "contract_id.counterparty_id.name", "null", nil), "a closed customer reads as empty")
	require.Empty(t, report(ruled, 200, "customer_order_id.contractId.counterpartyId.name", "Альфа"))
}

// Records are selected by the group a reference is in, whatever leads to the
// reference: a group holds its subgroups and their items. An empty reference
// and an object closed to the reader are in no group.
func TestFiltersByGroup(t *testing.T) {
	f := newStockFixture(t)
	refs, south, beta := f.addReferredOrders(t), id.New(), id.New()
	f.exec(t, `INSERT INTO cat_counterparties(id,code,name,is_folder,parent_id) VALUES ($1,'G-S','Юг',TRUE,$2)`, south, refs.dealers)
	f.exec(t, `INSERT INTO cat_counterparties(id,code,name,parent_id) VALUES ($1,'C-B','Бета',$2)`, beta, refs.dealers)
	f.exec(t, `UPDATE cat_counterparties SET parent_id=$1 WHERE id=$2`, south, refs.alpha)
	router := f.reportRouter(t)
	policies, err := sdktest.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	sdktest.EntityRoutes(router.Group(""), f.reg, sdktest.BuildReadRegistry(f.reg), policies)
	reader := f.reportReader("report:"+content.CustomerOrdersReport+":read", "register:customer_orders:read")

	// found are the values of the column of the rows of path a condition selects.
	found := func(ctx context.Context, path, column, field, operator string, value any) []string {
		t.Helper()
		got := []string{}
		for _, item := range callDocument(t, router, ctx, http.MethodGet, filterQuery(t, path, field, operator, value), nil, 200)["items"].([]any) {
			got = append(got, item.(map[string]any)[column].(string))
		}
		return got
	}
	const orders, partners, register = "/document/customer-order", "/catalog/counterparties", "/registers/customer_orders/records"
	for _, tt := range []struct {
		field string
		group id.ID
		in    bool // the group holds what DEALER refers to
	}{
		{"customer_id", refs.dealers, true},
		{"customer_id", south, true},
		{"customer_id", refs.alpha, true},
		{"customer_id", beta, false},
		{"customer_id.parent_id", refs.dealers, true},
		{"customer_id.parent_id", refs.alpha, false},
		{"contract_id.counterparty_id", refs.dealers, true},
		{"contract_id.counterparty_id.parent_id.parent_id", refs.dealers, true},
		{"contract_id.counterparty_id.parent_id.parent_id", south, false},
		{"goods.item_id", refs.tires, true},
		{"goods.item_id.parent_id", refs.tires, true},
	} {
		in, out := []string{}, []string{"DEALER", "PLAIN", "BARE"}
		if tt.in {
			in, out = out[:1], out[1:]
		}
		require.ElementsMatch(t, in, found(reader, orders, "number", tt.field, "in_hierarchy", tt.group), "%s in", tt.field)
		require.ElementsMatch(t, out, found(reader, orders, "number", tt.field, "nin_hierarchy", tt.group), "%s not in", tt.field)
	}
	// Of the catalog itself: what a group holds, without the group, and every
	// object but a branch.
	require.ElementsMatch(t, []string{"G-S", "C-B", "C-A"}, found(reader, partners, "code", "parent_id", "in_hierarchy", refs.dealers))
	require.ElementsMatch(t, []string{"C-A"}, found(reader, partners, "code", "parent_id", "in_hierarchy", south))
	rest := found(reader, partners, "code", "id", "nin_hierarchy", south)
	require.Subset(t, rest, []string{"G-D", "C-B"})
	require.NotContains(t, rest, "C-A")
	require.NotContains(t, rest, "G-S")
	// A register.
	require.Len(t, found(reader, register, "itemId", "item_id", "in_hierarchy", refs.tires), 1)
	require.Len(t, found(reader, register, "itemId", "item_id", "nin_hierarchy", refs.tires), 2)
	require.Len(t, found(reader, register, "itemId", "customer_order_id.customer_id", "in_hierarchy", refs.dealers), 1)

	refused := map[string]any{"currency_id": refs.dealers, "number": refs.dealers, "goods.item_id.name": refs.tires, "customer_id": "x", "contract_id.counterparty_id": nil,
		"contract_id.counterparty_id.parent_id.parent_id.parent_id": refs.dealers}
	for field, value := range refused {
		callDocument(t, router, reader, http.MethodGet, filterQuery(t, orders, field, "in_hierarchy", value), nil, 400)
	}

	report := func(ctx context.Context, want int, field, operator string, value any) []string {
		t.Helper()
		data := callReport(t, router, ctx, http.MethodPost, "/reports/"+content.CustomerOrdersReport, map[string]any{
			"filters": map[string]any{"from_date": "2026-11-01", "to_date": "2026-12-01"}, "select": []string{"customer_order_id.number"},
			"advancedFilters": []map[string]any{{"field": field, "operator": operator, "value": value}},
		}, want)
		numbers := []string{}
		if want == http.StatusOK {
			for _, row := range reportItems(t, data) {
				numbers = append(numbers, row["customer_order_id__number"].(string))
			}
		}
		return numbers
	}
	for field, group := range map[string]id.ID{
		"item_id": refs.tires, "item_id.parentId": refs.tires, "customer_order_id.customerId": refs.dealers,
		"customer_order_id.contractId.counterpartyId": south, "customer_order_id.contractId.counterpartyId.parentId": refs.dealers,
	} {
		require.Equal(t, []string{"DEALER"}, report(reader, 200, field, "in_hierarchy", group), field)
		require.ElementsMatch(t, []string{"PLAIN", "BARE"}, report(reader, 200, field, "nin_hierarchy", group), field)
	}
	report(reader, 400, "customer_order_id.currencyId", "in_hierarchy", refs.dealers)
	report(reader, 400, "item_id", "in_hierarchy", "x")

	// offered is what the panel is told of the customer of an order and of the
	// customer of its contract in the report.
	offered := func(ctx context.Context) string {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/meta/customer_order/filters?path=contractId", nil))
		require.Equal(t, 200, rec.Code)
		return rec.Body.String()
	}
	const grouped = `"refHierarchy":{"type":"groups_and_items","folderParentOnly":true}`
	require.Contains(t, offered(reader), grouped)
	stranger := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: slices.DeleteFunc(slices.Clone(appctx.GetUser(reader).Permissions), func(p string) bool { return p == "catalog:counterparty:read" })})
	hidden := sdktest.WithFieldPolicies(reader, map[string]*security.FieldPolicy{"counterparty:read": {AllowedFields: []string{"*", "-parent_id"}}})
	for name, ctx := range map[string]context.Context{"no right to customers": stranger, "their groups are hidden": hidden} {
		require.NotContains(t, offered(ctx), grouped, name)
		for _, field := range []string{"customer_id", "contract_id.counterparty_id"} {
			callDocument(t, router, ctx, http.MethodGet, filterQuery(t, orders, field, "in_hierarchy", refs.dealers), nil, 403)
		}
		report(ctx, 403, "customer_order_id.customerId", "in_hierarchy", refs.dealers)
	}
	callDocument(t, router, hidden, http.MethodGet, filterQuery(t, partners, "id", "nin_hierarchy", south), nil, 403)

	rule := &security_profile.PolicyRule{ID: id.New(), EntityName: "counterparty", Expression: "doc.code == 'G-S'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	ruled := sdktest.WithPolicyRules(reader, []security.PolicyRule{rule})
	require.Equal(t, []string{"C-B"}, found(ruled, partners, "code", "parent_id", "in_hierarchy", refs.dealers), "a closed group holds nothing")
	require.Empty(t, found(ruled, orders, "number", "customer_id", "in_hierarchy", refs.dealers))
	require.Empty(t, report(ruled, 200, "customer_order_id.customerId", "in_hierarchy", refs.dealers))
	require.Len(t, found(ruled, orders, "number", "customer_id", "nin_hierarchy", refs.dealers), 3)
}
