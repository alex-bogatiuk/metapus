package work_order_repo

import (
	"context"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
)

type Journal struct{}
type Output struct{}

func orders(access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	q, err := access.Source("work_order")
	if err != nil {
		return q, err
	}
	return q.Columns("d.id AS work_order_id", "d.date", "d.organization_id", "d.currency_id", "cur.iso_code AS currency", "cur.decimal_places AS currency_decimal_places").Where("NOT d.deletion_mark"), nil
}

// BuildQuery keeps orders without money movements in the journal. Both
// sources are authorized before aggregation. Paid includes applied advances.
func (Journal) BuildQuery(ctx context.Context, _ map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	q, err := orders(access)
	if err != nil {
		return q, err
	}
	b, err := access.RegisterSource(ctx, "customer_settlements", readpolicy.RegisterQuery{Columns: []string{"organization_id", "currency_id", "settlement_document", "kind", "amount"}})
	if err != nil {
		return q, err
	}
	b = b.Columns("settlement_document_id", "organization_id", "currency_id",
		"SUM(CASE WHEN kind='debt' THEN amount ELSE 0 END) AS debt",
		"SUM(CASE WHEN kind='advance' THEN -amount ELSE 0 END) AS advance").
		Where("settlement_document_type='WorkOrder'").GroupBy("settlement_document_id", "organization_id", "currency_id")
	q = q.JoinClause(squirrel.Expr(`LEFT JOIN (?) AS balances ON balances.settlement_document_id=d.id
 AND balances.organization_id=d.organization_id AND balances.currency_id=d.currency_id`, b)).
		Columns("d.customer_id", "COALESCE(d.payer_id,d.customer_id) AS payer_id", "d.contract_id", "d.posted", "d.total_amount", "d.applied_advance",
			`CASE d.status WHEN 'draft' THEN 'Заявка' WHEN 'in_progress' THEN 'В работе' WHEN 'completed' THEN 'Выполнен' WHEN 'closed' THEN 'Закрыт' WHEN 'cancelled' THEN 'Отменён' END AS status`,
			"COALESCE(balances.debt,0) AS debt", "COALESCE(balances.advance,0) AS advance",
			"CASE WHEN d.status='closed' THEN d.total_amount-COALESCE(balances.debt,0) ELSE COALESCE(balances.advance,0) END AS paid")
	return squirrel.Select().FromSelect(q, "base"), nil
}

// BuildQuery uses the norm and price captured at closing. Differences of
// rounded cumulative shares assign the last fraction exactly once, including
// when several people share a single minor unit.
func (Output) BuildQuery(_ context.Context, _ map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	q, err := orders(access)
	if err != nil {
		return q, err
	}
	q = q.Join("doc_work_orders__works w ON w.document_id=d.id").
		Join("doc_work_orders__performers p ON p.document_id=d.id AND p.work_code=w.work_code").
		Where("d.posted AND d.status='closed'").
		Columns("d.closed_at", "w.work_code", "w.item_id", "p.employee_id", "p.crew_id", "p.share", "w.total", "w.time_norm::numeric*w.quantity/10000 AS norm",
			"SUM(p.share) OVER(PARTITION BY d.id,w.work_code ORDER BY p.line_no,p.line_id) AS cumulative")
	split := func(column string) string {
		return "ROUND(" + column + "::numeric*cumulative/1000000)-ROUND(" + column + "::numeric*(cumulative-share)/1000000)"
	}
	rows := squirrel.Select("parts.*", split("norm")+" AS hours", split("total")+" AS output").FromSelect(q, "parts")
	return squirrel.Select().FromSelect(rows, "base"), nil
}
