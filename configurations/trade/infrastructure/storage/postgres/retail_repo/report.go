package retail_repo

import (
	"context"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

// SalesReport executes the «Отчёт о розничных продажах» dataset: shift-level
// retail sales, returns, work-order payments and KKM cash movements broken
// down by payment method (cash, card, SBP). For open shifts, live posted
// receipts and cash operations are aggregated on the fly; for closed shifts,
// the reconciled shift snapshot is reported directly.
type SalesReport struct {
	Enabled func(context.Context) (bool, error)
}

func (r SalesReport) BuildQuery(ctx context.Context, _ map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	if r.Enabled != nil {
		tx, err := tenant.GetTxManager(ctx)
		if err != nil {
			return squirrel.Select(), err
		}
		var on bool
		if err := tx.RunInTransaction(ctx, func(ctx context.Context) error {
			var e error
			on, e = r.Enabled(ctx)
			return e
		}); err != nil {
			return squirrel.Select(), err
		}
		if !on {
			return squirrel.Select(), apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Включите опцию «Розничные продажи» в настройках")
		}
	}

	q, err := access.Source("retail_shift")
	if err != nil {
		return q, err
	}
	q = q.Where("NOT d.deletion_mark").
		JoinClause(`LEFT JOIN (
			SELECT shift_id,
				COALESCE(SUM(CASE WHEN operation = 'sale' THEN cash_amount ELSE 0 END), 0)::bigint AS sales_cash,
				COALESCE(SUM(CASE WHEN operation = 'sale' THEN card_amount ELSE 0 END), 0)::bigint AS sales_card,
				COALESCE(SUM(CASE WHEN operation = 'sale' THEN sbp_amount ELSE 0 END), 0)::bigint AS sales_sbp,
				COALESCE(SUM(CASE WHEN operation = 'return' THEN cash_amount ELSE 0 END), 0)::bigint AS returns_cash,
				COALESCE(SUM(CASE WHEN operation = 'return' THEN card_amount ELSE 0 END), 0)::bigint AS returns_card,
				COALESCE(SUM(CASE WHEN operation = 'return' THEN sbp_amount ELSE 0 END), 0)::bigint AS returns_sbp,
				COALESCE(SUM(CASE WHEN operation = 'work_order_payment' THEN cash_amount ELSE 0 END), 0)::bigint AS work_order_cash,
				COALESCE(SUM(CASE WHEN operation = 'work_order_payment' THEN card_amount ELSE 0 END), 0)::bigint AS work_order_card,
				COALESCE(SUM(CASE WHEN operation = 'work_order_payment' THEN sbp_amount ELSE 0 END), 0)::bigint AS work_order_sbp,
				COALESCE(SUM(CASE WHEN operation = 'work_order_refund' THEN cash_amount ELSE 0 END), 0)::bigint AS work_order_refund_cash,
				COALESCE(SUM(CASE WHEN operation = 'work_order_refund' THEN card_amount ELSE 0 END), 0)::bigint AS work_order_refund_card,
				COALESCE(SUM(CASE WHEN operation = 'work_order_refund' THEN sbp_amount ELSE 0 END), 0)::bigint AS work_order_refund_sbp,
				COUNT(*)::int AS receipt_count
			FROM doc_retail_receipts
			WHERE posted AND NOT deletion_mark
			GROUP BY shift_id
		) rc ON rc.shift_id = d.id`).
		JoinClause(`LEFT JOIN (
			SELECT shift_id,
				COALESCE(SUM(CASE WHEN operation = 'deposit' THEN amount ELSE 0 END), 0)::bigint AS cash_in,
				COALESCE(SUM(CASE WHEN operation = 'withdrawal' THEN amount ELSE 0 END), 0)::bigint AS cash_out
			FROM doc_pos_cash_operations
			WHERE posted AND NOT deletion_mark
			GROUP BY shift_id
		) co ON co.shift_id = d.id`).
		JoinClause(`LEFT JOIN (
 SELECT x.shift_id, COUNT(i.document_number)::int AS fiscal_count,
 COUNT(*) FILTER(WHERE NOT i.finished)::int AS pending_count,
 SUM(CASE WHEN x.operation IN ('return','work_order_refund') THEN -x.card_amount ELSE x.card_amount END)
 FILTER(WHERE i.result->>'payment'='confirmed' AND i.bank_ref IS NOT NULL)::bigint AS confirmed_card
 FROM sys_retail_intents i JOIN doc_retail_receipts x ON x.id=i.receipt_id GROUP BY x.shift_id
 ) fi ON fi.shift_id=d.id`).
		Columns(
			"COALESCE(fi.fiscal_count,0) AS fiscal_count", "COALESCE(fi.pending_count,0) AS pending_count", "COALESCE(fi.confirmed_card,0) AS confirmed_card",
			"d.id AS shift_id",
			"d.date",
			"d.opened_at",
			"d.closed_at",
			"CASE d.status WHEN 'open' THEN 'Открыта' ELSE 'Закрыта' END AS status",
			"d.organization_id",
			"d.pos_register_id",
			"d.cashier_id",
			"d.currency_id",
			"cur.iso_code AS currency",
			"cur.decimal_places AS currency_decimal_places",
			"CASE WHEN d.status = 'closed' THEN d.receipt_count ELSE COALESCE(rc.receipt_count, 0) END AS receipt_count",
			"CASE WHEN d.status = 'closed' THEN d.sales_cash ELSE COALESCE(rc.sales_cash, 0) END AS sales_cash",
			"CASE WHEN d.status = 'closed' THEN d.sales_card ELSE COALESCE(rc.sales_card, 0) END AS sales_card",
			"CASE WHEN d.status = 'closed' THEN d.sales_sbp ELSE COALESCE(rc.sales_sbp, 0) END AS sales_sbp",
			"CASE WHEN d.status = 'closed' THEN d.returns_cash ELSE COALESCE(rc.returns_cash, 0) END AS returns_cash",
			"CASE WHEN d.status = 'closed' THEN d.returns_card ELSE COALESCE(rc.returns_card, 0) END AS returns_card",
			"CASE WHEN d.status = 'closed' THEN d.returns_sbp ELSE COALESCE(rc.returns_sbp, 0) END AS returns_sbp",
			"CASE WHEN d.status = 'closed' THEN d.work_order_cash ELSE COALESCE(rc.work_order_cash, 0) END AS work_order_cash",
			"CASE WHEN d.status = 'closed' THEN d.work_order_card ELSE COALESCE(rc.work_order_card, 0) END AS work_order_card",
			"CASE WHEN d.status = 'closed' THEN d.work_order_sbp ELSE COALESCE(rc.work_order_sbp, 0) END AS work_order_sbp",
			"CASE WHEN d.status = 'closed' THEN d.work_order_refund_cash ELSE COALESCE(rc.work_order_refund_cash, 0) END AS work_order_refund_cash",
			"CASE WHEN d.status = 'closed' THEN d.work_order_refund_card ELSE COALESCE(rc.work_order_refund_card, 0) END AS work_order_refund_card",
			"CASE WHEN d.status = 'closed' THEN d.work_order_refund_sbp ELSE COALESCE(rc.work_order_refund_sbp, 0) END AS work_order_refund_sbp",
			"CASE WHEN d.status = 'closed' THEN d.cash_in ELSE COALESCE(co.cash_in, 0) END AS cash_in",
			"CASE WHEN d.status = 'closed' THEN d.cash_out ELSE COALESCE(co.cash_out, 0) END AS cash_out",
			"CASE WHEN d.status = 'closed' THEN d.total_cash ELSE (COALESCE(rc.sales_cash, 0) + COALESCE(rc.work_order_cash, 0) - COALESCE(rc.returns_cash, 0) - COALESCE(rc.work_order_refund_cash, 0)) END AS total_cash",
			"CASE WHEN d.status = 'closed' THEN d.total_card ELSE (COALESCE(rc.sales_card, 0) + COALESCE(rc.work_order_card, 0) - COALESCE(rc.returns_card, 0) - COALESCE(rc.work_order_refund_card, 0)) END AS total_card",
			"CASE WHEN d.status = 'closed' THEN d.total_sbp ELSE (COALESCE(rc.sales_sbp, 0) + COALESCE(rc.work_order_sbp, 0) - COALESCE(rc.returns_sbp, 0) - COALESCE(rc.work_order_refund_sbp, 0)) END AS total_sbp",
			"CASE WHEN d.status = 'closed' THEN d.total_amount ELSE ((COALESCE(rc.sales_cash, 0) + COALESCE(rc.work_order_cash, 0) - COALESCE(rc.returns_cash, 0) - COALESCE(rc.work_order_refund_cash, 0)) + (COALESCE(rc.sales_card, 0) + COALESCE(rc.work_order_card, 0) - COALESCE(rc.returns_card, 0) - COALESCE(rc.work_order_refund_card, 0)) + (COALESCE(rc.sales_sbp, 0) + COALESCE(rc.work_order_sbp, 0) - COALESCE(rc.returns_sbp, 0) - COALESCE(rc.work_order_refund_sbp, 0))) END AS total_amount",
			"d.opening_cash",
			"CASE WHEN d.status = 'closed' THEN d.closing_cash ELSE (d.opening_cash + COALESCE(rc.sales_cash, 0) + COALESCE(rc.work_order_cash, 0) - COALESCE(rc.returns_cash, 0) - COALESCE(rc.work_order_refund_cash, 0) + COALESCE(co.cash_in, 0) - COALESCE(co.cash_out, 0)) END AS closing_cash",
		)
	return squirrel.Select().FromSelect(q, "base"), nil
}
