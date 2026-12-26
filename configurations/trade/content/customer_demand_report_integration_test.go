//go:build integration

package content_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const demandReport = "/reports/" + content.CustomerDemandReport

var demandRegisters = []string{customer_orders.Register.Key(), stock.Register.Key(), supplier_orders.Register.Key()}

// supplied is the report as package demand tells it.
type supplied map[demand.Key]demand.Supply

// demandShown is the report of all the fields; what it calls lacking is what
// package demand calls so.
func (f *purchasing) demandShown(t *testing.T, ctx context.Context) supplied {
	t.Helper()
	shown := supplied{}
	for _, row := range f.demandRows(t, ctx, fields{"select": []string{"organization_id", "customer_order_id", "item_id", "awaited", "reserved", "placed", "lacking"}}) {
		key := demand.Key{Order: id.MustParse(row["customer_order_id"].(string)), Item: id.MustParse(row["item_id"].(string))}
		require.NotContains(t, shown, key, "one row for an order's item")
		s := demand.Supply{Awaited: quantity(t, row["awaited"]), Reserved: quantity(t, row["reserved"]), Placed: quantity(t, row["placed"])}
		require.Equal(t, s.Lacking(), quantity(t, row["lacking"]), "%v", row)
		shown[key] = s
	}
	return shown
}

func (f *purchasing) demandRows(t *testing.T, ctx context.Context, query fields) []map[string]any {
	t.Helper()
	return reportItems(t, callReport(t, f.router, ctx, http.MethodPost, demandReport, query, 200))
}

func quantity(t *testing.T, value any) types.Quantity {
	t.Helper()
	var q types.Quantity
	require.NoError(t, json.Unmarshal([]byte(value.(string)), &q))
	return q
}

// stored is what package demand reads for the organizations.
func (f *purchasing) stored(t *testing.T, organizations ...id.ID) supplied {
	t.Helper()
	all := supplied{}
	for _, organization := range organizations {
		supply, err := demand_repo.Reader{}.Supply(f.ctx, organization)
		require.NoError(t, err)
		for key, s := range supply {
			all[key] = s
		}
	}
	return all
}

// The report and the demand buyers fill their orders from never differ,
// whatever happens to the orders and the goods.
func TestCustomerDemandReportIsTheDemand(t *testing.T) {
	f := newPurchasing(t)
	reader := f.roleUser(t, registry.RoleManager)
	branch := f.addOrganization(t, "ORG-B")
	same := func(step string) supplied {
		t.Helper()
		want := f.stored(t, f.organization, branch)
		require.Equal(t, want, f.demandShown(t, reader), step)
		return want
	}
	require.Empty(t, same("nothing is ordered"))

	f.bought(t, day(11, 1), f.warehouse, 10, 100)
	require.Empty(t, same("the free stock is nobody's"))
	first := f.wanted(t, f.line(6, "reserve", 2), f.line(3), binLine{"itemId": f.pads, "quantity": 1})
	away := f.sale()
	away["warehouseId"] = f.other
	second := f.write(t, customer_order.Definition, day(11, 3), away, f.line(5))
	theirs := f.sale()
	theirs["organizationId"] = branch
	third := f.write(t, customer_order.Definition, day(11, 3), theirs, f.line(7))
	f.ordered(t, f.line(4)) // for the stock
	placed := f.ordered(t, f.line(3, "customerOrderId", first["id"]), f.line(5, "customerOrderId", second["id"]))
	oil := func(order fields) demand.Key { return demand.Key{Order: idOf(order), Item: f.oil} }
	got := same("placed")
	require.Len(t, got, 4)
	require.Equal(t, demand.Supply{Awaited: pieces(9), Reserved: pieces(2), Placed: pieces(3)}, got[oil(first)], "two lines of an item are one row")
	require.Equal(t, demand.Supply{Awaited: pieces(7)}, got[oil(third)])

	f.arrived(t, f.byOrder(1, placed, "customerOrderId", first["id"]))
	require.Equal(t, demand.Supply{Awaited: pieces(9), Reserved: pieces(3), Placed: pieces(2)}, same("a part has arrived")[oil(first)])

	// The customer needs less than is on the way: nothing is lacking, and the
	// surplus is no supply of another order.
	f.edit(t, customer_order.Definition, second, withLine(0, "quantity", 1))
	cut := same("an order is cut")[oil(second)]
	require.Equal(t, demand.Supply{Awaited: pieces(1), Placed: pieces(5)}, cut)
	byItem := f.demandRows(t, reader, fields{"select": []string{"item_id", "awaited", "reserved", "placed", "lacking"}})
	require.ElementsMatch(t, []map[string]any{
		{"item_id": f.oil.String(), "awaited": "17", "reserved": "3", "placed": "7", "lacking": "11"},
		{"item_id": f.pads.String(), "awaited": "1", "reserved": "0", "placed": "0", "lacking": "1"},
	}, byItem, "an item is one row with what each of its orders lacks")

	short := f.demandRows(t, reader, fields{"select": []string{"customer_order_id", "lacking"}})
	require.ElementsMatch(t, []map[string]any{{"customer_order_id": first["id"], "lacking": "5"}, {"customer_order_id": third["id"], "lacking": "7"}}, short,
		"a row whose sums are all zero is left out")
	require.Equal(t, short, f.demandRows(t, reader, fields{"select": []string{"customer_order_id", "lacking"}, "advancedFilters": []fields{{"field": "lacking", "operator": "gt", "value": "0"}}}))
	atWarehouse := f.demandRows(t, reader, fields{"select": []string{"customer_order_id.number", "placed"}, "advancedFilters": []fields{{"field": "customer_order_id.warehouse_id", "operator": "eq", "value": f.other}}})
	require.Equal(t, []map[string]any{{"customer_order_id__number": second["number"], "placed": "5"}}, atWarehouse, "an order is found by its warehouse")
	require.Len(t, f.demandRows(t, reader, fields{"filters": fields{"item_id": []id.ID{f.pads}}}), 1)

	f.edit(t, customer_order.Definition, first, func(body fields, _ []fields) { body["goods"] = []any{f.line(1)} })
	same("an order is cut below its reserve")

	workbook := workbookRows(t, callReport(t, f.router, reader, http.MethodPost, demandReport+"/export?format=xlsx",
		fields{"exportColumns": []string{"customer_order_id__number", "item_id__name", "lacking"}}, 200))
	require.Equal(t, []string{"Заказ покупателя", "Номенклатура", "Не хватает"}, workbook[slices.IndexFunc(workbook, func(row []string) bool { return len(row) == 3 })])
}

// Whoever may not see one of the registers in full gets no number computed from
// a part of it.
func TestCustomerDemandReportRights(t *testing.T) {
	f := newPurchasing(t)
	branch := f.addOrganization(t, "ORG-B")
	f.bought(t, day(11, 1), f.warehouse, 5, 100)
	own := f.wanted(t, f.line(6, "reserve", 2))
	theirs := f.sale()
	theirs["organizationId"] = branch
	f.write(t, customer_order.Definition, day(11, 3), theirs, f.line(7))

	for role, sees := range map[string]int{registry.RoleManager: 200, registry.RoleAccountant: 200, content.RoleStorekeeper: 200, content.RoleCashier: 403} {
		user := f.roleUser(t, role)
		callReport(t, f.router, user, http.MethodPost, demandReport, fields{}, sees)
		callReport(t, f.router, user, http.MethodGet, demandReport+"/metadata", nil, sees)
	}
	permissions := []string{"report:" + content.CustomerDemandReport + ":read"}
	for _, key := range demandRegisters {
		permissions = append(permissions, "register:"+key+":read")
	}
	reader := f.reportReader(permissions...)
	require.Equal(t, f.stored(t, f.organization, branch), f.demandShown(t, reader))
	for i := range permissions {
		without := append(append([]string{}, permissions[:i]...), permissions[i+1:]...)
		callReport(t, f.router, f.reportReader(without...), http.MethodPost, demandReport, fields{}, 403)
		callReport(t, f.router, f.reportReader(without...), http.MethodGet, demandReport+"/metadata", nil, 403)
	}

	t.Run("organizations", func(t *testing.T) {
		mine := map[string][]string{"organization": {f.organization.String()}}
		require.Equal(t, f.stored(t, f.organization), f.demandShown(t, withSecurityProfile(reader, mine, nil)))
		for _, key := range demandRegisters {
			policies := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{key: mine}}, false)
			scoped := security.WithDataScope(reader, policies.DataScope)
			require.Equal(t, f.stored(t, f.organization), f.demandShown(t, scoped), "%s limits the other registers", key)
		}
	})
	t.Run("rules", func(t *testing.T) {
		for _, key := range demandRegisters {
			ruled := sdktest.WithPolicyRules(reader, []security.PolicyRule{&security_profile.PolicyRule{
				ID: id.New(), EntityName: key, Actions: []string{"read"}, Expression: "doc.itemId != '" + f.oil.String() + "'", Effect: "deny", Enabled: true}})
			var refusal struct {
				Code string `json:"code"`
			}
			require.NoError(t, json.Unmarshal(callReport(t, f.router, ruled, http.MethodPost, demandReport, fields{}, 403), &refusal))
			require.Equal(t, "REPORT_POLICY_UNSUPPORTED", refusal.Code)
		}
	})
	t.Run("fields", func(t *testing.T) {
		hiding := func(key, field string) context.Context {
			return withSecurityProfile(reader, nil, map[string]*security.FieldPolicy{key + ":read": {AllowedFields: []string{"*", "-" + field}}})
		}
		for register, sum := range map[string]string{demandRegisters[0]: "awaited", demandRegisters[1]: "reserved", demandRegisters[2]: "placed"} {
			limited := hiding(register, "quantity")
			for _, hidden := range []string{sum, "lacking"} {
				callReport(t, f.router, limited, http.MethodPost, demandReport, fields{"select": []string{"customer_order_id", hidden}}, 403)
				callReport(t, f.router, limited, http.MethodPost, demandReport, fields{"select": []string{"customer_order_id"}, "orderBy": hidden}, 403)
				callReport(t, f.router, limited, http.MethodPost, demandReport, fields{"select": []string{"customer_order_id"},
					"advancedFilters": []fields{{"field": hidden, "operator": "gt", "value": "0"}}}, 403)
			}
			for _, row := range f.demandRows(t, limited, fields{}) {
				require.NotContains(t, row, sum)
				require.NotContains(t, row, "lacking")
			}
			metadata := string(callReport(t, f.router, limited, http.MethodGet, demandReport+"/metadata", nil, 200))
			require.NotContains(t, metadata, `"`+sum+`"`)
			require.NotContains(t, metadata, `"lacking"`)

			callReport(t, f.router, hiding(register, "item_id"), http.MethodPost, demandReport, fields{"select": []string{"item_id"}}, 403)
			callReport(t, f.router, hiding(register, "item_id"), http.MethodPost, demandReport, fields{"select": []string{"customer_order_id", "lacking"}}, 403)
		}
		// Only the reserve is left to keep a row: the other order has none.
		reserves := withSecurityProfile(reader, nil, map[string]*security.FieldPolicy{
			demandRegisters[0] + ":read": {AllowedFields: []string{"*", "-quantity"}}, demandRegisters[2] + ":read": {AllowedFields: []string{"*", "-quantity"}}})
		require.Equal(t, []map[string]any{{"customer_order_id": own["id"]}}, f.demandRows(t, reserves, fields{"select": []string{"customer_order_id"}}))
	})
}
