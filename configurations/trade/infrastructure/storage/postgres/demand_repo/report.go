package demand_repo

import (
	"context"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// Columns of the report of demand: the quantities of demand.Supply.
const (
	ColumnAwaited  = "awaited"
	ColumnReserved = "reserved"
	ColumnPlaced   = "placed"
	ColumnLacking  = "lacking"
)

// Report reads what Reader.Supply reads, for the report's reader: the
// registers come with the reader's organizations.
type Report struct{}

// BuildQuery implements readpolicy.DatasetExecutor. Its rows are an order's
// item (and characteristic when enabled), over all the warehouses, so that what
// one order lacks is never made up by the reserve of another.
func (Report) BuildQuery(ctx context.Context, _ map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	// Include characteristic_id when the reader may access it (option ON + FLS allowed);
	// otherwise omit so the report cleanly aggregates over item_id alone.
	charAllowed := func(reg string) bool {
		p := security.GetFieldPolicy(ctx, reg, "read")
		return p == nil || p.IsFieldAllowed("characteristic_id")
	}
	withChar := charAllowed(customer_orders.Register.Key()) && charAllowed(stock.Register.Key()) && charAllowed(supplier_orders.Register.Key())
	dims := []string{"organization_id", "customer_order_id", "item_id"}
	if withChar {
		dims = append(dims, "characteristic_id")
	}
	balances := func(register string, awaited, reserved, placed string) (squirrel.SelectBuilder, error) {
		cols := append(append([]string(nil), dims...), "quantity")
		q, err := access.RegisterSource(ctx, register, readpolicy.RegisterQuery{Columns: cols})
		if err != nil {
			return squirrel.SelectBuilder{}, err
		}
		sel := append(append([]string(nil), dims...), awaited+" AS "+ColumnAwaited, reserved+" AS "+ColumnReserved, placed+" AS "+ColumnPlaced)
		return q.Columns(sel...).
			// The free stock and what is bought for it are nobody's supply.
			Where("customer_order_id IS NOT NULL"), nil
	}
	awaited, err := balances(customer_orders.Register.Key(), "quantity", "0", "0")
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	// Work and services await fulfilment but never generate purchase demand.
	awaited = awaited.Where("item_id IN (SELECT id FROM cat_items WHERE kind = 'goods')")
	reserved, err := balances(stock.Register.Key(), "0", "quantity", "0")
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	placed, err := balances(supplier_orders.Register.Key(), "0", "0", "quantity")
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	supply := awaited.SuffixExpr(squirrel.Expr("UNION ALL ? UNION ALL ?", reserved, placed))
	outCols := append(append([]string(nil), dims...),
		"SUM(awaited) AS "+ColumnAwaited, "SUM(reserved) AS "+ColumnReserved, "SUM(placed) AS "+ColumnPlaced,
		// As demand.Supply.Lacking counts it.
		"GREATEST(0, SUM(awaited) - SUM(reserved) - SUM(placed)) AS "+ColumnLacking)
	return squirrel.Select().FromSelect(squirrel.Select(outCols...).
		FromSelect(supply, "supply").GroupBy(dims...), "base"), nil
}

var _ readpolicy.DatasetExecutor = Report{}
