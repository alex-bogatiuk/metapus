// Package customer_order_repo reads the customer orders that the domain of
// the order needs as they are stored.
package customer_order_repo

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Orders reads in the transaction of the context.
type Orders struct{}

// Closed tells which of the orders have a closed status.
func (Orders) Closed(ctx context.Context, orders []id.ID) (map[id.ID]bool, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT id, status FROM doc_customer_orders WHERE id = ANY($1)`, orders)
	if err != nil {
		return nil, fmt.Errorf("read customer order statuses: %w", err)
	}
	defer rows.Close()
	closed := map[id.ID]bool{}
	for rows.Next() {
		var order id.ID
		var status order_state.Status
		if err := rows.Scan(&order, &status); err != nil {
			return nil, fmt.Errorf("read customer order statuses: %w", err)
		}
		closed[order] = status.Closed()
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read customer order statuses: %w", err)
	}
	return closed, nil
}

var _ customer_order.ClosedOrders = Orders{}
