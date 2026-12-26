package costing

import (
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func pieces(n int64) types.Quantity { return types.NewQuantityFromInt64Scaled(n * types.QuantityScale) }

func warehouses(n int) []id.ID {
	ids := make([]id.ID, n)
	for i := range ids {
		ids[i] = id.New()
	}
	return ids
}

func costs(transfers []Transfer) map[[2]id.ID]types.MinorUnits {
	out := map[[2]id.ID]types.MinorUnits{}
	for _, t := range transfers {
		out[[2]id.ID{t.From, t.To}] = t.Cost
	}
	return out
}

func TestAverageOfAChain(t *testing.T) {
	t.Parallel()
	w := warehouses(3)
	// 10 for 1000 in A; 5 go to B, which had 5 for 1500; 4 of B go on to C.
	transfers := []Transfer{{From: w[1], To: w[2], Quantity: pieces(4)}, {From: w[0], To: w[1], Quantity: pieces(5)}}
	require.NoError(t, CostTransfers([]Stock{
		{Warehouse: w[0], Quantity: pieces(10), Cost: 1000},
		{Warehouse: w[1], Quantity: pieces(5), Cost: 1500, Gone: pieces(6)},
		{Warehouse: w[2]},
	}, transfers))
	require.Equal(t, map[[2]id.ID]types.MinorUnits{{w[0], w[1]}: 500, {w[1], w[2]}: 800}, costs(transfers))
}

// A and B send to each other: 10a = 1000 + 2b, 15b = 3000 + 5a.
func TestAverageOfTransfersBothWays(t *testing.T) {
	t.Parallel()
	w := warehouses(2)
	transfers := []Transfer{{From: w[0], To: w[1], Quantity: pieces(5)}, {From: w[1], To: w[0], Quantity: pieces(2)}}
	require.NoError(t, CostTransfers([]Stock{
		{Warehouse: w[0], Quantity: pieces(8), Cost: 1000},
		{Warehouse: w[1], Quantity: pieces(10), Cost: 3000},
	}, transfers))
	// b = 3500/14 = 250, a = 150.
	require.Equal(t, map[[2]id.ID]types.MinorUnits{{w[0], w[1]}: 750, {w[1], w[0]}: 500}, costs(transfers))
}

// A warehouse sent everything away in thirds: the kopeck left over goes with
// one of them.
func TestAverageLeavesNoCostWithoutGoods(t *testing.T) {
	t.Parallel()
	w := warehouses(4)
	transfers := []Transfer{{From: w[0], To: w[1], Quantity: pieces(1)}, {From: w[0], To: w[2], Quantity: pieces(1)}, {From: w[0], To: w[3], Quantity: pieces(1)}}
	require.NoError(t, CostTransfers([]Stock{{Warehouse: w[0], Quantity: pieces(3), Cost: 100}, {Warehouse: w[1]}, {Warehouse: w[2]}, {Warehouse: w[3]}}, transfers))
	var sum types.MinorUnits
	for _, transfer := range transfers {
		require.Contains(t, []types.MinorUnits{33, 34}, transfer.Cost)
		sum += transfer.Cost
	}
	require.Equal(t, types.MinorUnits(100), sum)
}

func TestAverageRefusesGoodsTheCostDoesNotKnow(t *testing.T) {
	t.Parallel()
	w := warehouses(2)
	short := func(stocks []Stock, transfers []Transfer) id.ID {
		t.Helper()
		var err *ShortError
		require.True(t, errors.As(CostTransfers(stocks, transfers), &err))
		return err.Warehouse
	}
	require.Equal(t, w[0], short([]Stock{{Warehouse: w[0], Quantity: pieces(4), Cost: 400}, {Warehouse: w[1]}},
		[]Transfer{{From: w[0], To: w[1], Quantity: pieces(5)}}), "more is sent than there was")
	require.Equal(t, w[1], short([]Stock{{Warehouse: w[0], Quantity: pieces(4), Cost: 400}, {Warehouse: w[1], Gone: pieces(3)}},
		[]Transfer{{From: w[0], To: w[1], Quantity: pieces(2)}}), "more is sold than was sent")
	require.Contains(t, w, short([]Stock{{Warehouse: w[0]}, {Warehouse: w[1]}},
		[]Transfer{{From: w[0], To: w[1], Quantity: pieces(5)}, {From: w[1], To: w[0], Quantity: pieces(5)}}), "the goods only went round")
}

// Whatever the transfers of a month, the cost is kept to the minor unit, stays
// where the goods are and follows the equations.
func TestAverageKeepsTheCost(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(49, 1))
	solved := 0
	for range 3000 {
		n := 2 + random.IntN(6)
		w := warehouses(n)
		stocks := make([]Stock, n)
		left := make([]int64, n)
		for i := range stocks {
			stocks[i].Warehouse = w[i]
			if random.IntN(3) > 0 {
				left[i] = 1 + random.Int64N(20)
				stocks[i].Quantity, stocks[i].Cost = pieces(left[i]), types.MinorUnits(random.Int64N(5000))
			}
		}
		// Goods move as they would day by day, often to the last piece.
		sent := map[[2]int]int64{}
		for range 3 * n {
			from, to := random.IntN(n), random.IntN(n)
			if from == to || left[from] == 0 {
				continue
			}
			moved := left[from]
			if random.IntN(2) == 0 {
				moved = 1 + random.Int64N(moved)
			}
			left[from], left[to], sent[[2]int{from, to}] = left[from]-moved, left[to]+moved, sent[[2]int{from, to}]+moved
		}
		var transfers []Transfer
		for pair, quantity := range sent {
			transfers = append(transfers, Transfer{From: w[pair[0]], To: w[pair[1]], Quantity: pieces(quantity)})
		}
		if len(transfers) == 0 {
			continue
		}
		require.NoError(t, CostTransfers(stocks, transfers))
		solved++

		value, available := map[id.ID]types.MinorUnits{}, map[id.ID]types.Quantity{}
		in, out := map[id.ID]types.MinorUnits{}, map[id.ID]types.MinorUnits{}
		for _, s := range stocks {
			value[s.Warehouse], available[s.Warehouse] = s.Cost, s.Quantity
		}
		for _, transfer := range transfers {
			require.False(t, transfer.Cost.IsNegative())
			in[transfer.To] += transfer.Cost
			out[transfer.From] += transfer.Cost
			available[transfer.To] += transfer.Quantity
		}
		for i := range stocks {
			rest := value[w[i]] + in[w[i]] - out[w[i]]
			require.False(t, rest.IsNegative())
			if left[i] == 0 {
				require.Zero(t, rest, "no goods, no cost")
			}
		}
		for _, transfer := range transfers {
			all := float64(value[transfer.From] + in[transfer.From])
			average := all / float64(available[transfer.From].Int64Scaled())
			require.InDelta(t, average*float64(transfer.Quantity.Int64Scaled()), float64(transfer.Cost), float64(3*n), "at the average of its warehouse")
		}
	}
	require.Greater(t, solved, 2000)
}
