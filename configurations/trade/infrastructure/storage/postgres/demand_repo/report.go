package demand_repo

import (
	"context"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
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
// item, over all the warehouses, so that what one order lacks is never made up
// by the reserve of another.
func (Report) BuildQuery(ctx context.Context, _ map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	balances := func(register string, awaited, reserved, placed string) (squirrel.SelectBuilder, error) {
		q, err := access.RegisterSource(ctx, register, readpolicy.RegisterQuery{Columns: []string{"organization_id", "customer_order_id", "item_id", "quantity"}})
		return q.Columns("organization_id", "customer_order_id", "item_id", awaited+" AS "+ColumnAwaited, reserved+" AS "+ColumnReserved, placed+" AS "+ColumnPlaced).
			// The free stock and what is bought for it are nobody's supply.
			Where("customer_order_id IS NOT NULL"), err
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
	return squirrel.Select().FromSelect(squirrel.Select("organization_id", "customer_order_id", "item_id",
		"SUM(awaited) AS "+ColumnAwaited, "SUM(reserved) AS "+ColumnReserved, "SUM(placed) AS "+ColumnPlaced,
		// As demand.Supply.Lacking counts it.
		"GREATEST(0, SUM(awaited) - SUM(reserved) - SUM(placed)) AS "+ColumnLacking).
		FromSelect(supply, "supply").GroupBy("organization_id", "customer_order_id", "item_id"), "base"), nil
}

var _ readpolicy.DatasetExecutor = Report{}
