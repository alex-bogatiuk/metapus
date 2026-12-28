// Package work_sub_repo provides PostgreSQL queries for work-order part
// substitution impact calculation and atomic execution.
package work_sub_repo

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/work_substitution"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// IssueBalance describes one workshop issue document holding WIP for a work-order line.
type IssueBalance struct {
	DocumentID  id.ID
	Number      string
	WarehouseID id.ID
	Quantity    types.Quantity
}

// IssuedForLine returns the total WIP balance strictly for (workOrderID, lineCode)
// and the workshop_issue documents that issued those parts.
func IssuedForLine(ctx context.Context, workOrderID id.ID, lineCode int) (types.Quantity, []IssueBalance, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	codeStr := strconv.Itoa(lineCode)

	var total types.Quantity
	err := q.QueryRow(ctx, `
		SELECT COALESCE(SUM(quantity), 0)::bigint FROM (
			SELECT quantity FROM reg_work_in_progress_balances
			WHERE work_order_id = $1 AND line_code = $2
			UNION ALL
			SELECT quantity FROM reg_work_in_progress_movements
			WHERE work_order_id = $1 AND line_code = $2 AND recorder_id = $1
		) t`, workOrderID, codeStr).Scan(&total)
	if err != nil {
		return 0, nil, fmt.Errorf("read workshop balance for line %d: %w", lineCode, err)
	}
	if !total.IsPositive() {
		return 0, nil, nil
	}

	rows, err := q.Query(ctx, `
		SELECT m.recorder_id, COALESCE(d.number, ''), m.warehouse_id, SUM(m.quantity)::bigint
		FROM reg_work_in_progress_movements m
		LEFT JOIN doc_workshop_issues d ON d.id = m.recorder_id
		WHERE m.work_order_id = $1
		  AND m.line_code = $2
		  AND m.recorder_type = $3
		  AND m.record_type = 'receipt'
		GROUP BY m.recorder_id, d.number, m.warehouse_id
		ORDER BY MIN(m.period), m.recorder_id`,
		workOrderID, codeStr, workshop_issue.Definition.Name)
	if err != nil {
		return 0, nil, fmt.Errorf("read workshop issues for line %d: %w", lineCode, err)
	}
	issues, err := pgx.CollectRows(rows, pgx.RowToStructByPos[IssueBalance])
	if err != nil {
		return 0, nil, fmt.Errorf("scan workshop issues for line %d: %w", lineCode, err)
	}
	return total, issues, nil
}

// ActiveSupplyOrder loads the active customer order supplying workOrderID,
// together with its line balances and total stock reserve held for oldItemID.
func ActiveSupplyOrder(ctx context.Context, workOrderID, oldItemID id.ID) (*work_substitution.SupplyOrder, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var (
		so    work_substitution.SupplyOrder
		orgID id.ID
		whID  id.ID
	)
	err := q.QueryRow(ctx, `
		SELECT id, number, version, posted,
		       COALESCE(organization_id, '00000000-0000-0000-0000-000000000000'::uuid),
		       COALESCE(warehouse_id, '00000000-0000-0000-0000-000000000000'::uuid)
		FROM doc_customer_orders
		WHERE work_order_id = $1
		  AND NOT deletion_mark
		  AND status IN ('open', 'in_progress')
		ORDER BY (posted AND status = 'in_progress') DESC, id
		LIMIT 1`, workOrderID).Scan(&so.ID, &so.Number, &so.Version, &so.Posted, &orgID, &whID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read active supply order: %w", err)
	}

	rows, err := q.Query(ctx, `
		SELECT l.line_id, l.code, l.work_order_line, l.item_id, l.quantity, l.reserve,
		       COALESCE(done.quantity, 0)::bigint AS fulfilled,
		       COALESCE(bal.quantity, 0)::bigint AS awaited
		FROM doc_customer_orders__goods l
		LEFT JOIN (
			SELECT order_line, SUM(CASE record_type WHEN 'expense' THEN quantity ELSE -quantity END) AS quantity
			FROM reg_customer_orders_movements
			WHERE customer_order_id = $1 AND recorder_id <> $1
			GROUP BY order_line
		) done ON done.order_line = l.code::text
		LEFT JOIN (
			SELECT order_line, item_id, SUM(quantity) AS quantity
			FROM reg_customer_orders_balances
			WHERE customer_order_id = $1
			GROUP BY order_line, item_id
		) bal ON bal.order_line = l.code::text AND bal.item_id = l.item_id
		WHERE l.document_id = $1 AND l.work_order_line IS NOT NULL
		ORDER BY l.line_no, l.code`, so.ID)
	if err != nil {
		return nil, fmt.Errorf("read supply order lines: %w", err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[work_substitution.SupplyOrderLine])
	if err != nil {
		return nil, fmt.Errorf("scan supply order lines: %w", err)
	}
	if !so.Posted {
		for i := range lines {
			lines[i].Awaited = max(types.Quantity(0), lines[i].Quantity-lines[i].Fulfilled)
		}
	}
	so.Lines = lines

	if !id.IsNil(orgID) && !id.IsNil(whID) && !id.IsNil(oldItemID) {
		if err := q.QueryRow(ctx, `
			SELECT COALESCE(SUM(quantity), 0)::bigint
			FROM reg_stock_balances
			WHERE organization_id = $1 AND warehouse_id = $2
			  AND customer_order_id = $3 AND item_id = $4`,
			orgID, whID, so.ID, oldItemID).Scan(&so.ReservedForItem); err != nil {
			return nil, fmt.Errorf("read supply order reserve: %w", err)
		}
	}
	return &so, nil
}

// OpenSupplierLines returns open supplier order lines supplying (customerOrderID, itemID),
// ordered newest first so refusal starts with the latest unreceived placements.
func OpenSupplierLines(ctx context.Context, customerOrderID, itemID id.ID) ([]work_substitution.SupplierOrderLine, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT so.id, so.number, so.version, l.line_id, l.code, so.supplier_id,
		       l.quantity, l.refused, l.cancelled,
		       COALESCE(rec.received, 0)::bigint,
		       COALESCE(la.external_number, ''),
		       COALESCE(to_char(COALESCE(la.expected_date, so.expected_date), 'YYYY-MM-DD'), '')
		FROM doc_supplier_orders so
		JOIN doc_supplier_orders__goods l ON l.document_id = so.id
		LEFT JOIN doc_supplier_orders__goods__automotive la ON la.line_id = l.line_id
		LEFT JOIN (
			SELECT supplier_order_id, supplier_order_line, SUM(quantity) AS received
			FROM doc_goods_receipts__goods grl
			JOIN doc_goods_receipts gr ON gr.id = grl.document_id
			WHERE gr.posted = TRUE AND gr.deletion_mark = FALSE AND grl.supplier_order_id IS NOT NULL
			GROUP BY supplier_order_id, supplier_order_line
		) rec ON rec.supplier_order_id = so.id AND rec.supplier_order_line = l.code
		WHERE so.deletion_mark = FALSE
		  AND so.status IN ('open', 'in_progress')
		  AND l.customer_order_id = $1
		  AND l.item_id = $2
		ORDER BY so.date DESC, so.id DESC, l.code DESC`, customerOrderID, itemID)
	if err != nil {
		return nil, fmt.Errorf("read open supplier lines: %w", err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[work_substitution.SupplierOrderLine])
	if err != nil {
		return nil, fmt.Errorf("scan open supplier lines: %w", err)
	}
	return lines, nil
}

// OriginReasonCode returns the repair_request reason_code for a work-order line
// transferred from that request, or 0 if not mapped.
func OriginReasonCode(ctx context.Context, requestID, workOrderLineID id.ID) (int, error) {
	var code int
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT l.reason_code
		FROM automotive_reception_lines m
		JOIN doc_repair_requests__lines l ON l.line_id = m.source_line_id
		WHERE m.request_id = $1 AND m.target_line_id = $2
		LIMIT 1`, requestID, workOrderLineID).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read origin reason code: %w", err)
	}
	return code, nil
}

// LinkedRepairRequest returns the repair request linked to workOrderID, or nil if none.
func LinkedRepairRequest(ctx context.Context, workOrderID id.ID) (*work_substitution.RepairRequestRef, error) {
	var ref work_substitution.RepairRequestRef
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT r.id, r.number, r.version
		FROM automotive_receptions link
		JOIN doc_repair_requests r ON r.id = link.request_id
		WHERE link.work_order_id = $1 AND NOT r.deletion_mark`, workOrderID).Scan(&ref.ID, &ref.Number, &ref.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read linked repair request: %w", err)
	}
	return &ref, nil
}
