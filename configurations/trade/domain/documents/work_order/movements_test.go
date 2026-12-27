package work_order

import (
	"testing"

	"github.com/stretchr/testify/require"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestOnlyClosingConsumesMaterialsAndRecognizesRevenue(t *testing.T) {
	const one = types.Quantity(types.QuantityScale)
	material := id.New()
	order := &WorkOrder{
		Document: entity.NewDocument(), OrganizationID: new(id.New()), WarehouseID: new(id.New()),
		CurrencyID: id.New(), CustomerID: id.New(),
		Works:     []WorkLine{{WorkCode: 11, ItemID: id.New(), Quantity: one, Total: 1220, VATAmount: 220}},
		Goods:     []GoodsLine{{ItemID: material, Quantity: one, Total: 122, VATAmount: 22}},
		Materials: []MaterialLine{{WorkCode: 11, ItemID: material, Quantity: 2 * one}},
	}
	collect := func() *posting.MovementSet {
		t.Helper()
		set := &posting.MovementSet{}
		require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), order, set))
		return set
	}
	for _, phase := range []state.Status{state.Draft, state.Working, state.Completed, state.Cancelled} {
		order.Status = phase
		require.Empty(t, collect().Registers(), phase)
	}
	order.Status = state.Closed
	require.ErrorContains(t, (accumulation.Visitor{}).CollectMovements(t.Context(), order, &posting.MovementSet{}), "валюту учёта")
	order.CostCurrencyID = new(id.New())
	set := collect()
	require.Equal(t, set, collect())
	raw, ok := set.Movements(sales.Register.Key())
	require.True(t, ok)
	sold := raw.([]sales.Movement)
	require.Len(t, sold, 2)
	require.EqualValues(t, 1000, sold[0].Revenue)
	require.EqualValues(t, 100, sold[1].Revenue)
	require.EqualValues(t, 242, sold[0].VATAmount+sold[1].VATAmount)
	require.Equal(t, order.ID, sold[0].WorkOrderID)
	require.Equal(t, order.ID, sold[1].WorkOrderID)
	require.Equal(t, id.Nil(), sold[0].WarehouseID)
	require.Equal(t, order.Warehouse(), sold[1].WarehouseID)
	raw, ok = set.Movements(stock.Register.Key())
	require.True(t, ok)
	spent := raw.([]stock.Movement)
	require.Len(t, spent, 2)
	require.Equal(t, 3*one, spent[0].Quantity+spent[1].Quantity)
	for _, line := range spent {
		require.Equal(t, entity.RecordTypeExpense, line.RecordType)
		require.Equal(t, stock.Free(), line.CustomerOrderID)
	}
	raw, ok = set.Movements(stock_operations.Register.Key())
	require.True(t, ok)
	consumption := raw.([]stock_operations.Movement)
	require.Len(t, consumption, 1)
	require.Equal(t, stock_operations.Consumption, consumption[0].Kind)
	require.Equal(t, *order.CostCurrencyID, consumption[0].CurrencyID)
	require.Equal(t, sold[0].WorkCode, consumption[0].WorkCode)
	require.Equal(t, 2*one, consumption[0].Quantity)
}

// What a line took of its order leaves the order's reserve and its demand; the
// rest of the line leaves the free stock, and the whole leaves the bin.
func TestClosingConsumesTheSupplyingOrder(t *testing.T) {
	const one = types.Quantity(types.QuantityScale)
	part, supply := id.New(), id.New()
	order := &WorkOrder{
		Document: entity.NewDocument(), OrganizationID: new(id.New()), WarehouseID: new(id.New()), CurrencyID: id.New(), CustomerID: id.New(),
		CostCurrencyID: new(id.New()), Status: state.Closed, SupplyOrderID: &supply,
		Goods:     []GoodsLine{{Code: 5, ItemID: part, Quantity: 3 * one, OrderLine: new(7), Supplied: 2 * one, Reserve: one}},
		Materials: []MaterialLine{{Code: 6, WorkCode: 11, ItemID: part, Quantity: 2 * one, OrderLine: new(8), Supplied: 2 * one, Reserve: 2 * one}},
	}
	set := &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), order, set))
	raw, ok := set.Movements(customer_orders.Register.Key())
	require.True(t, ok)
	settled := map[string]types.Quantity{}
	for _, m := range raw.([]customer_orders.Movement) {
		require.Equal(t, entity.RecordTypeExpense, m.RecordType)
		require.Equal(t, supply, m.CustomerOrderID)
		settled[m.OrderLine] += m.Quantity
	}
	require.Equal(t, map[string]types.Quantity{customer_orders.Line(7): 2 * one, customer_orders.Line(8): 2 * one}, settled)
	raw, ok = set.Movements(stock.Register.Key())
	require.True(t, ok)
	spent := map[id.ID]types.Quantity{}
	for _, m := range raw.([]stock.Movement) {
		spent[m.CustomerOrderID] += m.Quantity
	}
	require.Equal(t, map[id.ID]types.Quantity{supply: 3 * one, stock.Free(): 2 * one}, spent)

	order.SupplyOrderID = nil
	require.Error(t, (accumulation.Visitor{}).CollectMovements(t.Context(), order, &posting.MovementSet{}))
}
