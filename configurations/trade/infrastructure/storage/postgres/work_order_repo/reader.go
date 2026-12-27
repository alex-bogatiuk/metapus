package work_order_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

type Reader struct{}

func (Reader) StatusOf(ctx context.Context, key id.ID) (state.Status, error) {
	var status state.Status
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT status FROM cat_work_order_states WHERE id=$1 AND NOT deletion_mark FOR SHARE`, key).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperror.NewValidation("Выберите действующее состояние заказ-наряда")
	}
	if err != nil {
		return "", fmt.Errorf("read work order state: %w", err)
	}
	return status, nil
}

func (Reader) CheckPeople(ctx context.Context, doc *work_order.WorkOrder) error {
	employees, crews := []id.ID{}, []id.ID{}
	if doc.ResponsibleID != nil {
		employees = append(employees, *doc.ResponsibleID)
	}
	for _, p := range doc.Performers {
		if p.EmployeeID != nil {
			employees = append(employees, *p.EmployeeID)
		}
		if p.CrewID != nil {
			crews = append(crews, *p.CrewID)
		}
	}
	if len(employees)+len(crews) == 0 {
		return nil
	}
	var missing bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT EXISTS(SELECT unnest($1::uuid[]) EXCEPT SELECT id FROM cat_employees WHERE NOT deletion_mark AND id=ANY($1))
 OR EXISTS(SELECT unnest($2::uuid[]) EXCEPT SELECT id FROM cat_crews WHERE NOT deletion_mark AND id=ANY($2))`, employees, crews).Scan(&missing)
	if err != nil {
		return fmt.Errorf("check work order performers: %w", err)
	}
	if missing {
		return apperror.NewValidation("Выберите действующих сотрудников и бригады")
	}
	return nil
}

func CanDisable(ctx context.Context) error {
	var active bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM doc_work_orders WHERE NOT deletion_mark AND status NOT IN ('closed','cancelled'))`).Scan(&active)
	if err != nil {
		return fmt.Errorf("check active work orders: %w", err)
	}
	if active {
		return apperror.NewBusinessRule("TRADE_ACTIVE_WORK_ORDERS", "Сначала закройте или отмените открытые заказ-наряды")
	}
	return nil
}

func StoredBins(ctx context.Context, doc id.ID) (map[id.ID]bool, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT bin_id FROM doc_work_orders__goods WHERE document_id=$1 AND bin_id IS NOT NULL
 UNION SELECT bin_id FROM doc_work_orders__materials WHERE document_id=$1 AND bin_id IS NOT NULL`, doc)
	if err != nil {
		return nil, fmt.Errorf("read order bins: %w", err)
	}
	defer rows.Close()
	found := map[id.ID]bool{}
	for rows.Next() {
		var key id.ID
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		found[key] = true
	}
	return found, rows.Err()
}

// LockPayments serializes closing a work order with posting or reversing
// payments against it, including a change of allocation on repost.
func LockPayments(ctx context.Context, recorder id.ID, orders []id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `SELECT id FROM doc_work_orders
 WHERE id IN (SELECT unnest($1::uuid[]) UNION SELECT settlement_document_id FROM reg_customer_settlements_movements
 WHERE recorder_id=$2 AND settlement_document_type='WorkOrder') ORDER BY id FOR UPDATE`, orders, recorder)
	return err
}
