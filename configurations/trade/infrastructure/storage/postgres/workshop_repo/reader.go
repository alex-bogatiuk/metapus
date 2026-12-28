// Package workshop_repo reads and locks what package workshop needs of a work
// order, in the transaction of the context.
package workshop_repo

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader implements workshop.Reader.
type Reader struct{ work_supply_repo.Reader }

// LockFor implements workshop.Reader. A document that has moved goods under an
// order gives them back to it when it is posted again or cancelled, so that
// order is locked too.
func (Reader) LockFor(ctx context.Context, recorder id.ID, workOrder *id.ID) error {
	orders := []id.ID{}
	if workOrder != nil {
		orders = append(orders, *workOrder)
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := q.Exec(ctx, `
		SELECT id FROM doc_work_orders
		WHERE id = ANY($1) OR id IN (SELECT work_order_id FROM reg_work_in_progress_movements WHERE recorder_id = $2)
		ORDER BY id FOR NO KEY UPDATE`, orders, recorder); err != nil {
		return fmt.Errorf("lock work orders: %w", err)
	}
	if _, err := q.Exec(ctx, `
		SELECT id FROM doc_customer_orders
		WHERE work_order_id = ANY($1)
			OR id IN (SELECT customer_order_id FROM reg_work_in_progress_movements WHERE recorder_id = $2)
			OR work_order_id IN (SELECT work_order_id FROM reg_work_in_progress_movements WHERE recorder_id = $2)
		ORDER BY id FOR NO KEY UPDATE`, orders, recorder); err != nil {
		return fmt.Errorf("lock the orders that supply work orders: %w", err)
	}
	return nil
}

// Movers implements workshop.Reader.
func (Reader) Movers(ctx context.Context, workOrder id.ID, returns bool, lines []string) ([]entity.TypedRef, error) {
	kind := workshop_issue.Definition.Name
	if returns {
		kind = workshop_return.Definition.Name
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT recorder_id FROM reg_work_in_progress_movements
		WHERE work_order_id = $1 AND recorder_type = $2 AND line_code = ANY($3)
		GROUP BY recorder_id ORDER BY min(period), recorder_id`, workOrder, kind, lines)
	if err != nil {
		return nil, fmt.Errorf("read the documents of the workshop: %w", err)
	}
	documents, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("read the documents of the workshop: %w", err)
	}
	key := workshop_issue.Definition.Key
	if returns {
		key = workshop_return.Definition.Key
	}
	movers := make([]entity.TypedRef, len(documents))
	for i, document := range documents {
		movers[i] = entity.NewTypedRef(key, document)
	}
	return movers, nil
}

// EmployeeWorks implements workshop.Reader.
func (Reader) EmployeeWorks(ctx context.Context, employee id.ID) (bool, error) {
	var works bool
	if err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM cat_employees WHERE id = $1 AND NOT deletion_mark)`, employee).Scan(&works); err != nil {
		return false, fmt.Errorf("check the employee of a document of the workshop: %w", err)
	}
	return works, nil
}

// LastMoved implements workshop.Reader.
func (Reader) LastMoved(ctx context.Context, workOrder id.ID) (time.Time, error) {
	var last *time.Time
	if err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT max(period) FROM reg_work_in_progress_movements WHERE work_order_id = $1 AND recorder_id <> $1`, workOrder).Scan(&last); err != nil {
		return time.Time{}, fmt.Errorf("read the last document of the workshop: %w", err)
	}
	if last == nil {
		return time.Time{}, nil
	}
	return *last, nil
}

// Occupied implements workshop.Occupied.
func Occupied(ctx context.Context, limit int) ([]string, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT number FROM doc_work_orders
		WHERE id IN (SELECT work_order_id FROM reg_work_in_progress_balances WHERE quantity <> 0)
		ORDER BY number, id LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("read what the workshop has: %w", err)
	}
	numbers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read what the workshop has: %w", err)
	}
	return numbers, nil
}

var _ workshop.Reader = Reader{}
