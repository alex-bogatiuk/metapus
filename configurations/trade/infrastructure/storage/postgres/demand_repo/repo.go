// Package demand_repo reads how customer orders are supplied, in the
// transaction of the context.
package demand_repo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader implements demand.Reader.
type Reader struct{}

// Supply reads the three registers in one statement: a shipment committed
// between separate ones would be seen in one of them only.
func (Reader) Supply(ctx context.Context, organization id.ID, orders ...id.ID) (map[demand.Key]demand.Supply, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT customer_order_id, item_id, characteristic_id, sum(awaited)::bigint, sum(reserved)::bigint, sum(placed)::bigint FROM (
			SELECT organization_id, customer_order_id, item_id, characteristic_id, quantity AS awaited, 0 AS reserved, 0 AS placed FROM reg_customer_orders_balances
            WHERE item_id IN (SELECT id FROM cat_items WHERE kind = 'goods')
			UNION ALL
			SELECT organization_id, customer_order_id, item_id, characteristic_id, 0, quantity, 0 FROM reg_stock_balances
			UNION ALL
			SELECT organization_id, customer_order_id, item_id, characteristic_id, 0, 0, quantity FROM reg_supplier_orders_balances
		) supply
		WHERE organization_id = $1 AND customer_order_id <> $2 AND (awaited <> 0 OR reserved <> 0 OR placed <> 0)
			AND ($3::uuid[] IS NULL OR customer_order_id = ANY($3))
		GROUP BY 1, 2, 3`, organization, id.Nil(), orders)
	if err != nil {
		return nil, fmt.Errorf("read the supply of customer orders: %w", err)
	}
	defer rows.Close()
	supply := map[demand.Key]demand.Supply{}
	for rows.Next() {
		var key demand.Key
		var s demand.Supply
		if err := rows.Scan(&key.Order, &key.Item, &key.Characteristic, &s.Awaited, &s.Reserved, &s.Placed); err != nil {
			return nil, fmt.Errorf("read the supply of customer orders: %w", err)
		}
		supply[key] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the supply of customer orders: %w", err)
	}
	return supply, nil
}

// Lock locks the orders' rows in the order of their IDs, so two documents that
// supply the same orders never wait for each other in a circle.
func (Reader) Lock(ctx context.Context, orders []id.ID) error {
	if _, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `
		SELECT id FROM doc_customer_orders WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE`, orders); err != nil {
		return fmt.Errorf("lock customer orders: %w", err)
	}
	return nil
}

// InTurn implements demand.Reader.
func (Reader) InTurn(ctx context.Context, warehouse id.ID, orders []id.ID) ([]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id FROM doc_customer_orders WHERE warehouse_id = $1 AND id = ANY($2) ORDER BY date, number, id`, warehouse, orders)
	if err != nil {
		return nil, fmt.Errorf("read customer orders in turn: %w", err)
	}
	inTurn, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("read customer orders in turn: %w", err)
	}
	return inTurn, nil
}

var _ demand.Reader = Reader{}
