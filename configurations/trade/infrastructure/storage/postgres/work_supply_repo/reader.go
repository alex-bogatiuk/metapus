// Package work_supply_repo reads a work order and the customer order that
// supplies it, in the transaction of the context.
package work_supply_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader implements work_supply.Reader.
type Reader struct{}

// WorkOrder implements work_supply.Reader.
func (r Reader) WorkOrder(ctx context.Context, workOrder id.ID) (*work_supply.Need, error) {
	return r.workOrder(ctx, workOrder, "")
}

// LockWorkOrder implements work_supply.Reader. The lock lets others refer to
// the work order and waits for whoever changes it.
func (r Reader) LockWorkOrder(ctx context.Context, workOrder id.ID) (*work_supply.Need, error) {
	return r.workOrder(ctx, workOrder, " FOR NO KEY UPDATE")
}

func (Reader) workOrder(ctx context.Context, workOrder id.ID, lock string) (*work_supply.Need, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var need work_supply.Need
	err := q.QueryRow(ctx, `
		SELECT organization_id, customer_id, COALESCE(warehouse_id, '00000000-0000-0000-0000-000000000000'), status, deletion_mark, workshop_stock
		FROM doc_work_orders WHERE id = $1`+lock, workOrder).
		Scan(&need.OrganizationID, &need.CustomerID, &need.WarehouseID, &need.Status, &need.Marked, &need.Workshop)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read work order: %w", err)
	}
	rows, err := q.Query(ctx, `
		WITH issued AS (
			SELECT line_code, sum(quantity) AS quantity FROM (
				SELECT line_code, quantity FROM reg_work_in_progress_balances WHERE work_order_id = $1
				UNION ALL
				SELECT line_code, quantity FROM reg_work_in_progress_movements WHERE recorder_id = $1
			) given GROUP BY line_code
		)
		SELECT need.code, need.item_id, need.characteristic_id, need.quantity, need.bin_id, COALESCE(issued.quantity, 0)::bigint, need.work_code FROM (
			SELECT 1 AS part, line_no, code, item_id, characteristic_id, quantity, bin_id, NULL::int AS work_code FROM doc_work_orders__goods WHERE document_id = $1
			UNION ALL
			SELECT 2, line_no, code, item_id, characteristic_id, quantity, bin_id, work_code FROM doc_work_orders__materials WHERE document_id = $1
		) need LEFT JOIN issued ON issued.line_code = need.code::text ORDER BY need.part, need.line_no, need.code`, workOrder)
	if err != nil {
		return nil, fmt.Errorf("read what a work order needs: %w", err)
	}
	if need.Lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[work_supply.NeedLine]); err != nil {
		return nil, fmt.Errorf("read what a work order needs: %w", err)
	}
	return &need, nil
}

// Order implements work_supply.Reader.
func (r Reader) Order(ctx context.Context, workOrder id.ID) (*work_supply.Order, error) {
	return r.order(ctx, workOrder, "")
}

// LockOrder implements work_supply.Reader. The lock is the one the documents
// that supply customer orders take (demand_repo.Reader.Lock).
func (r Reader) LockOrder(ctx context.Context, workOrder id.ID) (*work_supply.Order, error) {
	return r.order(ctx, workOrder, " FOR NO KEY UPDATE")
}

func (r Reader) order(ctx context.Context, workOrder id.ID, lock string) (*work_supply.Order, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var order work_supply.Order
	err := q.QueryRow(ctx, `
		SELECT id, organization_id, customer_id, posted AND status = 'in_progress' AS moves FROM doc_customer_orders
		WHERE work_order_id = $1 AND `+_live+` ORDER BY moves DESC, id LIMIT 1`+lock, workOrder).
		Scan(&order.ID, &order.OrganizationID, &order.CustomerID, &order.Moves)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the order that supplies a work order: %w", err)
	}
	if order.Lines, err = r.OrderLines(ctx, order.ID); err != nil {
		return nil, err
	}
	return &order, nil
}

// OrderLines implements work_supply.Reader. What other documents have written
// off is what the lines are fulfilled by.
func (Reader) OrderLines(ctx context.Context, order id.ID) ([]work_supply.OrderLine, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT l.line_id, l.code, l.work_order_line, l.item_id, l.characteristic_id, l.quantity, l.reserve, COALESCE(done.quantity, 0)::bigint
		FROM doc_customer_orders__goods l
		LEFT JOIN (
			SELECT order_line, sum(CASE record_type WHEN 'expense' THEN quantity ELSE -quantity END) AS quantity
			FROM reg_customer_orders_movements WHERE customer_order_id = $1 AND recorder_id <> $1 GROUP BY order_line
		) done ON done.order_line = l.code::text
		WHERE l.document_id = $1 AND l.work_order_line IS NOT NULL ORDER BY l.code`, order)
	if err != nil {
		return nil, fmt.Errorf("read the lines that supply a work order: %w", err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[work_supply.OrderLine])
	if err != nil {
		return nil, fmt.Errorf("read the lines that supply a work order: %w", err)
	}
	return lines, nil
}

// Another implements work_supply.Reader.
func (Reader) Another(ctx context.Context, workOrder, order id.ID) (*id.ID, error) {
	var other id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT id FROM doc_customer_orders WHERE work_order_id = $1 AND id <> $2 AND `+_live+` ORDER BY id LIMIT 1`, workOrder, order).Scan(&other)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read another order that supplies a work order: %w", err)
	}
	return &other, nil
}

// _live is an order that supplies its work order or is about to.
const _live = `NOT deletion_mark AND status IN ('open', 'in_progress')`

var _ work_supply.Reader = Reader{}
