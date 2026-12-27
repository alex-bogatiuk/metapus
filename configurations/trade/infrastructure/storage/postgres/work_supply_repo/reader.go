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
		SELECT organization_id, customer_id, NOT deletion_mark AND status NOT IN ('closed', 'cancelled')
		FROM doc_work_orders WHERE id = $1`+lock, workOrder).Scan(&need.OrganizationID, &need.CustomerID, &need.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read work order: %w", err)
	}
	rows, err := q.Query(ctx, `
		SELECT code, item_id, quantity FROM (
			SELECT 1 AS part, line_no, code, item_id, quantity FROM doc_work_orders__goods WHERE document_id = $1
			UNION ALL
			SELECT 2, line_no, code, item_id, quantity FROM doc_work_orders__materials WHERE document_id = $1
		) need ORDER BY part, line_no, code`, workOrder)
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

func (Reader) order(ctx context.Context, workOrder id.ID, lock string) (*work_supply.Order, error) {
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
	rows, err := q.Query(ctx, `
		SELECT line_id, code, work_order_line, item_id, quantity, reserve FROM doc_customer_orders__goods WHERE document_id = $1 ORDER BY code`, order.ID)
	if err != nil {
		return nil, fmt.Errorf("read the lines that supply a work order: %w", err)
	}
	if order.Lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[work_supply.OrderLine]); err != nil {
		return nil, fmt.Errorf("read the lines that supply a work order: %w", err)
	}
	return &order, nil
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
