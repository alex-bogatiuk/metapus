// Package costing finds what goods moved between warehouses cost at the
// month's average (средняя за месяц). The average of a warehouse is the cost of
// all it had in the month over the quantity, and part of that came from other
// warehouses at their averages. When two warehouses send an item to each other
// neither average is known first, so the averages of an item are the solution
// of a system of linear equations.
package costing

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Stock is what the month knows of an item at a warehouse besides transfers.
type Stock struct {
	Warehouse id.ID
	// Quantity and Cost are what the warehouse had at the month's start and
	// what came to it from outside the warehouses.
	Quantity types.Quantity
	Cost     types.MinorUnits
	// Gone is the quantity that left the warehouses: sold, written off.
	Gone types.Quantity
}

// Transfer is what of the item one warehouse sent to another in the month.
type Transfer struct {
	From, To id.ID
	Quantity types.Quantity
	// Cost is the answer of CostTransfers.
	Cost types.MinorUnits
}

// ShortError tells that more of the item left a warehouse than the cost of
// the stock knows of.
type ShortError struct{ Warehouse id.ID }

func (e *ShortError) Error() string {
	return fmt.Sprintf("the cost of the stock of warehouse %s covers less than has left it", e.Warehouse)
}

const (
	// _precision keeps the averages far finer than a minor unit.
	_precision = 256
	// _rounding drops the noise of the last bits before an amount is rounded,
	// so an exact half stays a half.
	_rounding = 128
)

type node struct {
	Stock
	available types.Quantity // with what other warehouses sent
	left      types.Quantity // of available after the transfers; Gone is in it
	out, in   []int          // indices of transfers
}

// CostTransfers fills the cost of the transfers of one item: each at the
// average of the warehouse it left. Every warehouse of a transfer is among
// stocks. The amounts are whole minor units and add up: no warehouse gives
// more cost than it had, and one left without goods keeps no cost.
func CostTransfers(stocks []Stock, transfers []Transfer) error {
	slices.SortFunc(transfers, func(a, b Transfer) int {
		return cmp.Or(cmp.Compare(a.From.String(), b.From.String()), cmp.Compare(a.To.String(), b.To.String()))
	})
	nodes := make([]node, len(stocks))
	index := make(map[id.ID]int, len(stocks))
	for i, s := range stocks {
		nodes[i] = node{Stock: s, available: s.Quantity}
		index[s.Warehouse] = i
	}
	edges := make([][2]int, len(transfers))
	for i, t := range transfers {
		from, ok := index[t.From]
		to, known := index[t.To]
		if !ok || !known || from == to {
			return fmt.Errorf("transfer from %s to %s: unknown or the same warehouse", t.From, t.To)
		}
		edges[i] = [2]int{from, to}
		nodes[from].out = append(nodes[from].out, i)
		nodes[to].in = append(nodes[to].in, i)
		nodes[to].available += t.Quantity
	}
	for i := range nodes {
		n := &nodes[i]
		n.left = n.available
		for _, t := range n.out {
			n.left -= transfers[t].Quantity
		}
		if n.Gone > n.left {
			return &ShortError{Warehouse: n.Warehouse}
		}
	}
	if err := checkFed(nodes, edges); err != nil {
		return err
	}
	averages := solve(nodes, edges, transfers)
	for i := range transfers {
		amount, err := amountOf(averages[edges[i][0]], transfers[i].Quantity)
		if err != nil {
			return err
		}
		transfers[i].Cost = amount
	}
	settle(nodes, edges, transfers)
	return nil
}

// checkFed refuses goods that only went round: they moved, but came from
// nowhere the cost knows of, so the equations have no single answer.
func checkFed(nodes []node, edges [][2]int) error {
	fed := make([]bool, len(nodes))
	var queue []int
	for i := range nodes {
		if nodes[i].Quantity.IsPositive() {
			fed[i] = true
			queue = append(queue, i)
		}
	}
	for ; len(queue) > 0; queue = queue[1:] {
		for _, t := range nodes[queue[0]].out {
			if to := edges[t][1]; !fed[to] {
				fed[to] = true
				queue = append(queue, to)
			}
		}
	}
	for i := range nodes {
		if !fed[i] && nodes[i].available.IsPositive() {
			return &ShortError{Warehouse: nodes[i].Warehouse}
		}
	}
	return nil
}

// solve returns the averages: for every warehouse
//
//	average × available − Σ average of the sender × sent = cost from outside
//
// Column by column the diagonal is at least the sum of the rest, and every
// chain of transfers ends where goods stay, so the elimination needs no
// pivoting and never divides by zero.
func solve(nodes []node, edges [][2]int, transfers []Transfer) []*big.Float {
	number := func(v int64) *big.Float { return new(big.Float).SetPrec(_precision).SetInt64(v) }
	size := len(nodes)
	rows := make([][]*big.Float, size)
	for i := range nodes {
		rows[i] = make([]*big.Float, size+1)
		for j := range rows[i] {
			rows[i][j] = number(0)
		}
		rows[i][size] = number(int64(nodes[i].Cost))
		if rows[i][i] = number(nodes[i].available.Int64Scaled()); nodes[i].available.IsZero() {
			rows[i][i] = number(1) // nothing was there: the average is zero
		}
		for _, t := range nodes[i].in {
			from := edges[t][0]
			rows[i][from].Sub(rows[i][from], number(transfers[t].Quantity.Int64Scaled()))
		}
	}
	product := number(0)
	for k := range size {
		for i := k + 1; i < size; i++ {
			if rows[i][k].Sign() == 0 {
				continue
			}
			factor := number(0).Quo(rows[i][k], rows[k][k])
			for j := k; j <= size; j++ {
				if rows[k][j].Sign() != 0 {
					rows[i][j].Sub(rows[i][j], product.Mul(factor, rows[k][j]))
				}
			}
		}
	}
	averages := make([]*big.Float, size)
	for i := size - 1; i >= 0; i-- {
		value := rows[i][size]
		for j := i + 1; j < size; j++ {
			value.Sub(value, product.Mul(rows[i][j], averages[j]))
		}
		averages[i] = number(0).Quo(value, rows[i][i])
	}
	return averages
}

// amountOf is what quantity costs at the average, half a minor unit up.
func amountOf(average *big.Float, quantity types.Quantity) (types.MinorUnits, error) {
	exact := new(big.Float).SetPrec(_precision).SetInt64(quantity.Int64Scaled())
	exact.Mul(exact, average).SetPrec(_rounding)
	whole, _ := exact.Add(exact, big.NewFloat(0.5)).Int(nil)
	if !whole.IsInt64() {
		return 0, fmt.Errorf("cost of a transfer outside int64 range")
	}
	return types.MinorUnits(whole.Int64()), nil
}

// settle moves the minor units the rounding left over along the shortest way
// to a warehouse where goods stayed: one that gives more than it had gives
// less, then one without goods passes on what it still has. The first step
// only lowers the amounts and the second goes one way, so both end.
func settle(nodes []node, edges [][2]int, transfers []Transfer) {
	rest := make([]types.MinorUnits, len(nodes))
	for i := range nodes {
		rest[i] = nodes[i].Cost
	}
	for i, e := range edges {
		rest[e[0]] -= transfers[i].Cost
		rest[e[1]] += transfers[i].Cost
	}
	onward, emptied := ways(nodes, edges)
	for again := true; again; {
		again = false
		for i := range nodes {
			for rest[i].IsNegative() {
				lowered := onward[i]
				if lowered < 0 || transfers[lowered].Cost.IsZero() {
					lowered = slices.MaxFunc(nodes[i].out, func(a, b int) int { return cmp.Compare(transfers[a].Cost, transfers[b].Cost) })
				}
				less := min(-rest[i], transfers[lowered].Cost)
				transfers[lowered].Cost -= less
				rest[i] += less
				rest[edges[lowered][1]] -= less
				again = true
			}
		}
	}
	for _, i := range slices.Backward(emptied) {
		transfers[onward[i]].Cost += rest[i]
		rest[edges[onward[i]][1]] += rest[i]
		rest[i] = 0
	}
}

// ways finds for each warehouse left without goods the transfer that leads the
// shortest way to one where goods stayed, -1 for the others, and the emptied
// warehouses from the nearest to the farthest.
func ways(nodes []node, edges [][2]int) (onward, emptied []int) {
	onward = make([]int, len(nodes))
	var reached []int
	for i := range nodes {
		onward[i] = -1
		if nodes[i].left.IsPositive() {
			reached = append(reached, i)
		}
	}
	kept := len(reached)
	for next := 0; next < len(reached); next++ {
		for _, t := range nodes[reached[next]].in {
			if from := edges[t][0]; onward[from] < 0 && !nodes[from].left.IsPositive() {
				onward[from] = t
				reached = append(reached, from)
			}
		}
	}
	return onward, reached[kept:]
}
