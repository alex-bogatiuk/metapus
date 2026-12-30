// Package supplier_order_repo reads supplier orders as they are stored, in the
// transaction of the context.
package supplier_order_repo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Orders implements supplier_order.StoredOrders and goods_receipt.SupplierOrders.
type Orders struct{}

// Closed are those of the orders whose status is closed.
func (Orders) Closed(ctx context.Context, orders []id.ID) (map[id.ID]bool, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT id, status FROM doc_supplier_orders WHERE id = ANY($1)`, orders)
	if err != nil {
		return nil, fmt.Errorf("read stored supplier orders: %w", err)
	}
	closed := map[id.ID]bool{}
	var order id.ID
	var status supplier_order.Status
	if _, err := pgx.ForEachRow(rows, []any{&order, &status}, func() error {
		if status.Closed() {
			closed[order] = true
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read stored supplier orders: %w", err)
	}
	return closed, nil
}

// InTurn reads what a receipt takes from the orders, the oldest first.
func (Orders) InTurn(ctx context.Context, orders []id.ID) ([]*supplier_order.SupplierOrder, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT d.id, d.currency_id, d.vat_mode, l.code, l.item_id, l.characteristic_id, l.quantity, l.price, l.amount, l.vat_rate_id, l.customer_order_id
		FROM doc_supplier_orders d JOIN doc_supplier_orders__goods l ON l.document_id = d.id
		WHERE d.id = ANY($1) ORDER BY d.date, d.number, d.id, l.line_no`, orders)
	if err != nil {
		return nil, fmt.Errorf("read supplier orders in turn: %w", err)
	}
	defer rows.Close()
	var inTurn []*supplier_order.SupplierOrder
	for rows.Next() {
		var order supplier_order.SupplierOrder
		var line supplier_order.GoodsLine
		if err := rows.Scan(&order.ID, &order.CurrencyID, &order.VATMode, &line.Code, &line.ItemID, &line.CharacteristicID, &line.Quantity, &line.Price, &line.Amount, &line.VATRateID, &line.CustomerOrderID); err != nil {
			return nil, fmt.Errorf("read supplier orders in turn: %w", err)
		}
		if last := len(inTurn) - 1; last < 0 || inTurn[last].ID != order.ID {
			inTurn = append(inTurn, &order)
		}
		last := inTurn[len(inTurn)-1]
		last.Goods = append(last.Goods, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read supplier orders in turn: %w", err)
	}
	return inTurn, nil
}

var (
	_ supplier_order.StoredOrders  = Orders{}
	_ goods_receipt.SupplierOrders = Orders{}
)
