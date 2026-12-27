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

// Stored reads the organization, whether the status is closed and whether the
// order supplies a work order.
func (Orders) Stored(ctx context.Context, orders []id.ID) (map[id.ID]customer_order.StoredOrder, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT id, organization_id, status, work_order_id IS NOT NULL FROM doc_customer_orders WHERE id = ANY($1)`, orders)
	if err != nil {
		return nil, fmt.Errorf("read stored customer orders: %w", err)
	}
	defer rows.Close()
	stored := map[id.ID]customer_order.StoredOrder{}
	for rows.Next() {
		var order, organization id.ID
		var status order_state.Status
		var supplies bool
		if err := rows.Scan(&order, &organization, &status, &supplies); err != nil {
			return nil, fmt.Errorf("read stored customer orders: %w", err)
		}
		stored[order] = customer_order.StoredOrder{OrganizationID: organization, Closed: status.Closed(), Supplies: supplies}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read stored customer orders: %w", err)
	}
	return stored, nil
}

var _ customer_order.StoredOrders = Orders{}
