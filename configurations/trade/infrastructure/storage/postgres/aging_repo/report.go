// Package aging_repo builds the customer and supplier debt aging reports
// (Возраст задолженности покупателей / поставщикам) over the authorized
// settlement registers and source documents with configurable day intervals.
package aging_repo

import (
	"context"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/aging"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/compiler"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Report executes either the customer or supplier debt aging report.
type Report struct {
	Suppliers bool
}

// BuildQuery implements readpolicy.DatasetExecutor.
func (r Report) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	fail := func(err error) (squirrel.SelectBuilder, error) { return squirrel.SelectBuilder{}, err }

	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return fail(err)
	}
	_, to, err := compiler.Period(params, loc)
	if err != nil {
		return fail(err)
	}
	refDay := referenceDay(params, loc)

	bounds, err := resolveIntervals(ctx, params)
	if err != nil {
		return fail(err)
	}
	byDocDate, _ := params["by_document_date"].(bool)
	includeAdvances, _ := params["include_advances"].(bool)

	regKey := customer_settlements.Register.Key()
	if r.Suppliers {
		regKey = supplier_settlements.Register.Key()
	}
	movQ, err := access.RegisterSource(ctx, regKey, readpolicy.RegisterQuery{
		To: to,
		Columns: []string{
			"organization_id", "counterparty_id", "contract_id", "currency_id",
			"kind", "settlement_document", "amount",
		},
	})
	if err != nil {
		return fail(err)
	}
	movQ = movQ.Columns(
		"organization_id", "counterparty_id", "contract_id", "currency_id",
		"currency_code", "currency_decimal_places",
		"kind", "settlement_document_type", "settlement_document_id",
		"period", "record_type", "amount_receipt", "amount_expense",
	)

	positions := squirrel.Select(
		"m.organization_id",
		"m.counterparty_id",
		"m.contract_id",
		"m.currency_id",
		"m.currency_code AS currency",
		"m.currency_decimal_places",
		"m.kind",
		"m.settlement_document_type",
		"m.settlement_document_id",
		"SUM(m.amount_receipt - m.amount_expense)::bigint AS raw_balance",
		"MIN(m.period) FILTER (WHERE m.record_type = 'receipt') AS first_receipt_period",
		"MIN(m.period) FILTER (WHERE m.record_type = 'expense') AS first_expense_period",
		"MIN(m.period) AS first_period",
	).FromSelect(movQ, "m").
		GroupBy(
			"m.organization_id", "m.counterparty_id", "m.contract_id", "m.currency_id",
			"m.currency_code", "m.currency_decimal_places",
			"m.kind", "m.settlement_document_type", "m.settlement_document_id",
		)
	if !includeAdvances {
		positions = positions.Where(squirrel.Eq{"m.kind": string(settlements.Debt)}).
			Having("SUM(m.amount_receipt - m.amount_expense) > 0")
	} else {
		positions = positions.Having("SUM(m.amount_receipt - m.amount_expense) <> 0")
	}

	enriched, err := r.enrich(positions, access, loc.String())
	if err != nil {
		return fail(err)
	}

	refDateStr := refDay.String()
	daysExpr := "CASE WHEN e.kind = 'debt' AND e.raw_balance > 0 AND e.due_date IS NOT NULL THEN GREATEST(0, (?::date - e.due_date))::int ELSE 0 END"
	if byDocDate {
		daysExpr = "GREATEST(0, (?::date - e.document_date))::int"
	}
	bucketSQL, bucketArgs := buildBucketCase(daysExpr, refDateStr, bounds, byDocDate)

	cols := []any{
		"e.organization_id",
		"e.counterparty_id",
		"e.contract_id",
		"e.settlement_document_label",
		"e.kind",
		"e.document_date",
		"e.due_date",
		squirrel.Expr("GREATEST(0, (?::date - e.document_date))::int AS age_days", refDateStr),
		squirrel.Expr("CASE WHEN e.kind = 'debt' AND e.raw_balance > 0 AND e.due_date IS NOT NULL THEN GREATEST(0, (?::date - e.due_date))::int ELSE 0 END AS overdue_days", refDateStr),
		squirrel.Expr(bucketSQL+" AS aging_bucket", bucketArgs...),
		"e.currency_id",
		"e.currency",
		"e.currency_decimal_places",
		"CASE WHEN e.kind = 'debt' AND e.raw_balance > 0 THEN e.raw_balance ELSE 0::bigint END AS debt",
		squirrel.Expr("CASE WHEN e.kind = 'debt' AND e.raw_balance > 0 AND e.due_date IS NOT NULL AND ?::date <= e.due_date THEN e.raw_balance ELSE 0::bigint END AS not_due_debt", refDateStr),
		squirrel.Expr("CASE WHEN e.kind = 'debt' AND e.raw_balance > 0 AND e.due_date IS NOT NULL AND ?::date > e.due_date THEN e.raw_balance ELSE 0::bigint END AS overdue_debt", refDateStr),
		"CASE WHEN e.kind = 'advance' AND e.raw_balance < 0 THEN -e.raw_balance ELSE 0::bigint END AS advance",
		"e.raw_balance AS balance",
	}
	if r.Suppliers {
		cols = append(cols, "e.goods_receipt_id", "e.supplier_order_id")
	} else {
		cols = append(cols, "e.goods_issue_id", "e.customer_order_id")
		if _, err := access.Source("work_order"); err == nil {
			cols = append(cols, "e.work_order_id")
		}
	}

	outer := squirrel.Select().FromSelect(enriched, "e")
	for _, col := range cols {
		outer = outer.Column(col)
	}
	return squirrel.Select().FromSelect(outer, "base"), nil
}

func (r Report) enrich(positions squirrel.SelectBuilder, access readpolicy.ReadConstraints, tz string) (squirrel.SelectBuilder, error) {
	q := squirrel.Select(
		"p.organization_id",
		"p.counterparty_id",
		"p.contract_id",
		"p.currency_id",
		"p.currency",
		"p.currency_decimal_places",
		"p.kind",
		"p.raw_balance",
	).FromSelect(positions, "p")

	if r.Suppliers {
		grQ, err := access.Source("goods_receipt")
		if err != nil {
			return squirrel.SelectBuilder{}, err
		}
		soQ, err := access.Source("supplier_order")
		if err != nil {
			return squirrel.SelectBuilder{}, err
		}
		grQ = grQ.Columns("gr.id", "gr.number", "gr.date", "gr.due_date")
		soQ = soQ.Columns("so.id", "so.number", "so.date")

		q = q.JoinClause(squirrel.Expr("LEFT JOIN (?) AS gr ON p.settlement_document_type = ? AND gr.id = p.settlement_document_id", grQ, settlements.GoodsReceipt)).
			JoinClause(squirrel.Expr("LEFT JOIN (?) AS so ON p.settlement_document_type = ? AND so.id = p.settlement_document_id", soQ, settlements.SupplierOrder)).
			Column("CASE WHEN p.settlement_document_type = ? THEN gr.id END AS goods_receipt_id", settlements.GoodsReceipt).
			Column("CASE WHEN p.settlement_document_type = ? THEN so.id END AS supplier_order_id", settlements.SupplierOrder).
			Column(`CASE
				WHEN p.settlement_document_id IS NULL THEN 'Без документа'
				WHEN gr.id IS NOT NULL THEN 'Приходная накладная № ' || gr.number
				WHEN so.id IS NOT NULL THEN 'Заказ поставщику № ' || so.number
				ELSE 'Документ скрыт или удалён'
			END AS settlement_document_label`).
			Column(squirrel.Expr(`CASE
				WHEN gr.id IS NOT NULL THEN (gr.date AT TIME ZONE ?)::date
				WHEN so.id IS NOT NULL THEN (so.date AT TIME ZONE ?)::date
				WHEN p.kind = 'advance' THEN (COALESCE(p.first_expense_period, p.first_period) AT TIME ZONE ?)::date
				ELSE (COALESCE(p.first_receipt_period, p.first_period) AT TIME ZONE ?)::date
			END AS document_date`, tz, tz, tz, tz)).
			Column(squirrel.Expr(`CASE
				WHEN p.kind = 'advance' THEN NULL::date
				WHEN gr.id IS NOT NULL THEN gr.due_date
				ELSE (COALESCE(p.first_receipt_period, p.first_period) AT TIME ZONE ?)::date
			END AS due_date`, tz))
		return q, nil
	}

	giQ, err := access.Source("goods_issue")
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	coQ, err := access.Source("customer_order")
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	giQ = giQ.Columns("gi.id", "gi.number", "gi.date", "gi.due_date")
	coQ = coQ.Columns("co.id", "co.number", "co.date")

	q = q.JoinClause(squirrel.Expr("LEFT JOIN (?) AS gi ON p.settlement_document_type = ? AND gi.id = p.settlement_document_id", giQ, settlements.GoodsIssue)).
		JoinClause(squirrel.Expr("LEFT JOIN (?) AS co ON p.settlement_document_type = ? AND co.id = p.settlement_document_id", coQ, settlements.CustomerOrder)).
		Column("CASE WHEN p.settlement_document_type = ? THEN gi.id END AS goods_issue_id", settlements.GoodsIssue).
		Column("CASE WHEN p.settlement_document_type = ? THEN co.id END AS customer_order_id", settlements.CustomerOrder)

	woQ, woErr := access.Source("work_order")
	if woErr == nil {
		woQ = woQ.Columns("wo.id", "wo.number", "wo.date", "COALESCE(wo_ct.payment_term_days, 0) AS payment_term_days")
		q = q.JoinClause(squirrel.Expr("LEFT JOIN (?) AS wo ON p.settlement_document_type = ? AND wo.id = p.settlement_document_id", woQ, settlements.WorkOrder)).
			Column("CASE WHEN p.settlement_document_type = ? THEN wo.id END AS work_order_id", settlements.WorkOrder).
			Column(`CASE
				WHEN p.settlement_document_id IS NULL THEN 'Без документа'
				WHEN gi.id IS NOT NULL THEN 'Расходная накладная № ' || gi.number
				WHEN wo.id IS NOT NULL THEN 'Заказ-наряд № ' || wo.number
				WHEN co.id IS NOT NULL THEN 'Заказ покупателя № ' || co.number
				ELSE 'Документ скрыт или удалён'
			END AS settlement_document_label`).
			Column(squirrel.Expr(`CASE
				WHEN gi.id IS NOT NULL THEN (gi.date AT TIME ZONE ?)::date
				WHEN wo.id IS NOT NULL THEN (wo.date AT TIME ZONE ?)::date
				WHEN co.id IS NOT NULL THEN (co.date AT TIME ZONE ?)::date
				WHEN p.kind = 'advance' THEN (COALESCE(p.first_expense_period, p.first_period) AT TIME ZONE ?)::date
				ELSE (COALESCE(p.first_receipt_period, p.first_period) AT TIME ZONE ?)::date
			END AS document_date`, tz, tz, tz, tz, tz)).
			Column(squirrel.Expr(`CASE
				WHEN p.kind = 'advance' THEN NULL::date
				WHEN gi.id IS NOT NULL THEN gi.due_date
				WHEN wo.id IS NOT NULL THEN (wo.date AT TIME ZONE ?)::date + wo.payment_term_days
				ELSE (COALESCE(p.first_receipt_period, p.first_period) AT TIME ZONE ?)::date
			END AS due_date`, tz, tz))
		return q, nil
	}

	q = q.Column(`CASE
			WHEN p.settlement_document_id IS NULL THEN 'Без документа'
			WHEN gi.id IS NOT NULL THEN 'Расходная накладная № ' || gi.number
			WHEN co.id IS NOT NULL THEN 'Заказ покупателя № ' || co.number
			ELSE 'Документ скрыт или удалён'
		END AS settlement_document_label`).
		Column(squirrel.Expr(`CASE
			WHEN gi.id IS NOT NULL THEN (gi.date AT TIME ZONE ?)::date
			WHEN co.id IS NOT NULL THEN (co.date AT TIME ZONE ?)::date
			WHEN p.kind = 'advance' THEN (COALESCE(p.first_expense_period, p.first_period) AT TIME ZONE ?)::date
			ELSE (COALESCE(p.first_receipt_period, p.first_period) AT TIME ZONE ?)::date
		END AS document_date`, tz, tz, tz, tz)).
		Column(squirrel.Expr(`CASE
			WHEN p.kind = 'advance' THEN NULL::date
			WHEN gi.id IS NOT NULL THEN gi.due_date
			ELSE (COALESCE(p.first_receipt_period, p.first_period) AT TIME ZONE ?)::date
		END AS due_date`, tz))
	return q, nil
}

func referenceDay(params map[string]any, loc *time.Location) types.Date {
	if text, ok := params[schema.ParamAsOfDate].(string); ok && strings.TrimSpace(text) != "" {
		if day, err := time.ParseInLocation(time.DateOnly, text, loc); err == nil {
			return types.DateOf(day, loc)
		}
		if moment, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return types.DateOf(moment, loc)
		}
	}
	return types.DateOf(time.Now(), loc)
}

func resolveIntervals(ctx context.Context, params map[string]any) ([]int, error) {
	if raw, ok := params["intervals"].(string); ok && strings.TrimSpace(raw) != "" {
		return aging.ParseIntervals(raw)
	}
	cfg, err := aging.Settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	return aging.ParseIntervals(cfg.Intervals)
}

func buildBucketCase(daysExpr, refDateStr string, bounds []int, byDocDate bool) (string, []any) {
	buckets := aging.Buckets(bounds, byDocDate)
	var b strings.Builder
	args := make([]any, 0, 2*len(buckets)+2)
	b.WriteString("CASE WHEN e.kind = 'advance' OR e.raw_balance < 0 THEN ?")
	args = append(args, aging.AdvanceLabel(bounds, byDocDate))
	for _, bucket := range buckets {
		if bucket.MaxDays == nil {
			b.WriteString(" ELSE ?")
			args = append(args, bucket.Label)
			continue
		}
		b.WriteString(" WHEN (")
		b.WriteString(daysExpr)
		b.WriteString(") <= ? THEN ?")
		args = append(args, refDateStr, *bucket.MaxDays, bucket.Label)
	}
	b.WriteString(" END")
	return b.String(), args
}

var _ readpolicy.DatasetExecutor = Report{}
