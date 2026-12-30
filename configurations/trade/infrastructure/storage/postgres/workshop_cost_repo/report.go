// Package workshop_cost_repo builds the reports of what the goods in the
// workshop cost (незавершённое производство).
//
// The month closings write that cost (inventory_cost). It holds up to the start
// of the month the boundary of the organization's sequence lies in: everything
// before it is closed. What is later is estimated here, and the estimate is
// never stored. The rows a later closing wrote before an earlier month was
// reopened are out of date and are left out.
package workshop_cost_repo

import (
	"context"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/compiler"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Values of the status columns.
const (
	Final       = "final"
	Preliminary = "preliminary"
	Unknown     = "unknown"

	Matches   = "matches"
	Differs   = "differs"
	NotCosted = "not_costed"
)

// _sources are what both reports read. The currency of an organization is that
// of its cost, the accounting currency until a month is closed.
const _sources = `WITH work_orders AS (?), moved AS (?), costs AS (?),
	closed AS (SELECT * FROM unnest(?::uuid[], ?::timestamptz[]) AS c(organization_id, upto)),
	units AS (
		SELECT DISTINCT ON (organization_id) organization_id, currency_id, currency_code, currency_decimal_places
		FROM costs ORDER BY organization_id, period DESC
	), movements AS (
		SELECT m.*, c.upto IS NOT NULL AND m.period < c.upto AS final,
			CASE WHEN m.record_type = 'receipt' THEN 'issue' WHEN m.recorder_type = ? THEN 'return' ELSE 'consumption' END AS operation
		FROM moved m LEFT JOIN closed c ON c.organization_id = m.organization_id
	), costed AS (
		SELECT c.* FROM costs c JOIN closed ON closed.organization_id = c.organization_id AND c.period < closed.upto
	), `

// _valued gives every movement of the workshop its cost. One of a closed month
// has the closing's. A later issue costs what the goods of its warehouse do now:
// what the closed months left there and what was bought and found since; in a
// warehouse with none of these, what they do in the organization. What leaves a
// line takes the goods of the closed months first. A movement gets the
// difference of rounded running sums, so a line left empty costs nothing. A row
// without an operation is a new price of what was issued before: it is shown with
// the issues.
const _valued = `came AS (
		SELECT organization_id, warehouse_id, item_id, quantity_receipt - quantity_expense AS quantity, amount_receipt - amount_expense AS amount
		FROM costed WHERE work_order_id IS NULL
		UNION ALL
		SELECT n.organization_id, n.warehouse_id, n.item_id, n.quantity, n.amount FROM (?) n
		LEFT JOIN closed c ON c.organization_id = n.organization_id
		LEFT JOIN units u ON u.organization_id = n.organization_id
		WHERE (c.upto IS NULL OR n.period >= c.upto) AND n.currency_id = COALESCE(u.currency_id, ?::uuid)
	), prices AS (
		SELECT organization_id, warehouse_id, item_id, SUM(amount)::numeric / SUM(quantity) AS price
		FROM came GROUP BY GROUPING SETS ((organization_id, warehouse_id, item_id), (organization_id, item_id))
		HAVING SUM(quantity) > 0 AND SUM(amount) >= 0
	), openings AS (
		SELECT organization_id, work_order_id, line_code, item_id, warehouse_id,
			SUM(quantity_receipt - quantity_expense) AS quantity, SUM(amount_receipt - amount_expense) AS amount
		FROM costed WHERE work_order_id IS NOT NULL GROUP BY 1, 2, 3, 4, 5
	), later AS (
		SELECT m.organization_id, m.work_order_id, m.line_code, m.item_id, m.warehouse_id, m.period, m.operation, m.quantity,
			COALESCE(o.quantity, 0) AS had, COALESCE(o.amount, 0) AS had_cost, COALESCE(p.price, e.price) AS price,
			SUM(m.quantity_receipt) OVER line AS given, SUM(m.quantity_expense) OVER line AS gone
		FROM movements m
		LEFT JOIN openings o ON (o.organization_id, o.work_order_id, o.line_code, o.item_id, o.warehouse_id) = (m.organization_id, m.work_order_id, m.line_code, m.item_id, m.warehouse_id)
		LEFT JOIN prices p ON (p.organization_id, p.warehouse_id, p.item_id) = (m.organization_id, m.warehouse_id, m.item_id)
		LEFT JOIN prices e ON (e.organization_id, e.item_id) = (m.organization_id, m.item_id) AND e.warehouse_id IS NULL
		WHERE NOT m.final
		WINDOW line AS (PARTITION BY m.organization_id, m.work_order_id, m.line_code, m.item_id, m.warehouse_id
			ORDER BY m.period, m.record_type DESC, m.recorder_id, m.line_id ROWS UNBOUNDED PRECEDING)
	), valued AS (
		SELECT organization_id, work_order_id, line_code, item_id, warehouse_id, period, operation, quantity, 0::numeric AS amount,
			quantity_receipt - quantity_expense AS uncosted, FALSE AS preliminary, FALSE AS unknown
		FROM movements WHERE final
		UNION ALL
		SELECT organization_id, work_order_id, line_code, item_id, warehouse_id, period, CASE operation WHEN '' THEN 'issue' ELSE operation END, 0,
			CASE operation WHEN '' THEN amount_receipt - amount_expense ELSE amount END,
			quantity_expense - quantity_receipt, FALSE, FALSE
		FROM costed WHERE work_order_id IS NOT NULL
		UNION ALL
		SELECT l.organization_id, l.work_order_id, l.line_code, l.item_id, l.warehouse_id, l.period, l.operation, l.quantity, v.amount,
			0, TRUE, l.price IS NULL AND (l.operation = 'issue' OR l.gone > l.had)
		FROM later l CROSS JOIN LATERAL (
			SELECT CASE WHEN l.operation = 'issue' THEN ROUND(COALESCE(l.price, 0) * l.given) - ROUND(COALESCE(l.price, 0) * (l.given - l.quantity))
				ELSE SUM(CASE WHEN o.gone <= l.had AND l.had > 0 THEN ROUND(l.had_cost * o.gone / l.had)
					ELSE l.had_cost + ROUND(COALESCE(l.price, 0) * (o.gone - l.had)) END * o.sign) END AS amount
			FROM (VALUES (l.gone, 1), (l.gone - l.quantity, -1)) AS o(gone, sign)
		) v
	)`

// _valuedWithChar is _valued partitioned and priced by characteristic_id as
// well as item_id when item_characteristics is enabled and readable.
const _valuedWithChar = `came AS (
		SELECT organization_id, warehouse_id, item_id, characteristic_id, quantity_receipt - quantity_expense AS quantity, amount_receipt - amount_expense AS amount
		FROM costed WHERE work_order_id IS NULL
		UNION ALL
		SELECT n.organization_id, n.warehouse_id, n.item_id, n.characteristic_id, n.quantity, n.amount FROM (?) n
		LEFT JOIN closed c ON c.organization_id = n.organization_id
		LEFT JOIN units u ON u.organization_id = n.organization_id
		WHERE (c.upto IS NULL OR n.period >= c.upto) AND n.currency_id = COALESCE(u.currency_id, ?::uuid)
	), prices AS (
		SELECT organization_id, warehouse_id, item_id, characteristic_id, SUM(amount)::numeric / SUM(quantity) AS price
		FROM came GROUP BY GROUPING SETS ((organization_id, warehouse_id, item_id, characteristic_id), (organization_id, item_id, characteristic_id))
		HAVING SUM(quantity) > 0 AND SUM(amount) >= 0
	), openings AS (
		SELECT organization_id, work_order_id, line_code, item_id, characteristic_id, warehouse_id,
			SUM(quantity_receipt - quantity_expense) AS quantity, SUM(amount_receipt - amount_expense) AS amount
		FROM costed WHERE work_order_id IS NOT NULL GROUP BY 1, 2, 3, 4, 5, 6
	), later AS (
		SELECT m.organization_id, m.work_order_id, m.line_code, m.item_id, m.characteristic_id, m.warehouse_id, m.period, m.operation, m.quantity,
			COALESCE(o.quantity, 0) AS had, COALESCE(o.amount, 0) AS had_cost, COALESCE(p.price, e.price) AS price,
			SUM(m.quantity_receipt) OVER line AS given, SUM(m.quantity_expense) OVER line AS gone
		FROM movements m
		LEFT JOIN openings o ON (o.organization_id, o.work_order_id, o.line_code, o.item_id, o.warehouse_id) = (m.organization_id, m.work_order_id, m.line_code, m.item_id, m.warehouse_id)
			AND o.characteristic_id IS NOT DISTINCT FROM m.characteristic_id
		LEFT JOIN prices p ON (p.organization_id, p.warehouse_id, p.item_id) = (m.organization_id, m.warehouse_id, m.item_id)
			AND p.characteristic_id IS NOT DISTINCT FROM m.characteristic_id
		LEFT JOIN prices e ON (e.organization_id, e.item_id) = (m.organization_id, m.item_id)
			AND e.characteristic_id IS NOT DISTINCT FROM m.characteristic_id AND e.warehouse_id IS NULL
		WHERE NOT m.final
		WINDOW line AS (PARTITION BY m.organization_id, m.work_order_id, m.line_code, m.item_id, m.characteristic_id, m.warehouse_id
			ORDER BY m.period, m.record_type DESC, m.recorder_id, m.line_id ROWS UNBOUNDED PRECEDING)
	), valued AS (
		SELECT organization_id, work_order_id, line_code, item_id, characteristic_id, warehouse_id, period, operation, quantity, 0::numeric AS amount,
			quantity_receipt - quantity_expense AS uncosted, FALSE AS preliminary, FALSE AS unknown
		FROM movements WHERE final
		UNION ALL
		SELECT organization_id, work_order_id, line_code, item_id, characteristic_id, warehouse_id, period, CASE operation WHEN '' THEN 'issue' ELSE operation END, 0,
			CASE operation WHEN '' THEN amount_receipt - amount_expense ELSE amount END,
			quantity_expense - quantity_receipt, FALSE, FALSE
		FROM costed WHERE work_order_id IS NOT NULL
		UNION ALL
		SELECT l.organization_id, l.work_order_id, l.line_code, l.item_id, l.characteristic_id, l.warehouse_id, l.period, l.operation, l.quantity, v.amount,
			0, TRUE, l.price IS NULL AND (l.operation = 'issue' OR l.gone > l.had)
		FROM later l CROSS JOIN LATERAL (
			SELECT CASE WHEN l.operation = 'issue' THEN ROUND(COALESCE(l.price, 0) * l.given) - ROUND(COALESCE(l.price, 0) * (l.given - l.quantity))
				ELSE SUM(CASE WHEN o.gone <= l.had AND l.had > 0 THEN ROUND(l.had_cost * o.gone / l.had)
					ELSE l.had_cost + ROUND(COALESCE(l.price, 0) * (o.gone - l.had)) END * o.sign) END AS amount
			FROM (VALUES (l.gone, 1), (l.gone - l.quantity, -1)) AS o(gone, sign)
		) v
	)`

type reader struct {
	ctx    context.Context
	access readpolicy.ReadConstraints
	// The accounting currency, nil until one is chosen: then only the
	// quantities are known.
	currency *id.ID
	code     *string
	decimals *int
	prefix   []any
	err      error
}

// newReader reads the sources of both reports and how far each organization's
// months are closed.
func newReader(ctx context.Context, access readpolicy.ReadConstraints) (*reader, error) {
	r := &reader{ctx: ctx, access: access}
	currency, err := catalog_repo.AccountingCurrency(ctx)
	switch {
	case err == nil:
		r.currency, r.code, r.decimals = &currency.ID, &currency.Code, &currency.DecimalPlaces
	case !apperror.IsNotFound(err):
		return nil, err
	}
	boundaries, err := postgres.SequenceBoundaries(ctx, inventory_cost.Sequence)
	if err != nil {
		return nil, err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	organizations, closed := make([]id.ID, 0, len(boundaries)), make([]time.Time, 0, len(boundaries))
	for organization, boundary := range boundaries {
		organizations = append(organizations, organization)
		closed = append(closed, types.DateOf(boundary, loc).MonthStart().Start(loc))
	}
	workOrders, err := access.Source("work_order")
	if err != nil {
		return nil, err
	}
	r.prefix = []any{
		workOrders.Columns("d.id").Where("NOT d.deletion_mark"),
		r.movements(work_in_progress.Register.Key(), "quantity"),
		r.movements(inventory_cost.Register.Key(), "quantity", "amount"),
		organizations, closed, workshop_return.Definition.Name,
	}
	return r, r.err
}

// movements are the rows of a register the reader may see; those of an amount
// come with the units of its currency.
func (r *reader) movements(register string, resources ...string) squirrel.SelectBuilder {
	q, err := r.access.RegisterSource(r.ctx, register, readpolicy.RegisterQuery{Columns: resources})
	if err != nil {
		r.err = err
	}
	return q.Columns("*")
}

// Balances is the executor of the report of the workshop's goods and their cost
// by the lines of work orders: opening + issued - returned - consumed = closing
// in quantity and in cost, in every row and in any total of them.
type Balances struct{}

// BuildQuery implements readpolicy.DatasetExecutor.
func (Balances) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	fail := func(err error) (squirrel.SelectBuilder, error) { return squirrel.SelectBuilder{}, err }
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return fail(err)
	}
	from, to, err := compiler.Period(params, loc)
	if err != nil {
		return fail(err)
	}
	r, err := newReader(ctx, access)
	if err != nil {
		return fail(err)
	}
	// The goods that came after the closed months, bought or found.
	bought := r.movements(purchases.Register.Key(), "quantity", "amount")
	found := r.movements(stock_operations.Register.Key(), "quantity", "cost")
	if r.err != nil {
		return fail(r.err)
	}
	charAllowed := func(reg string) bool {
		p := security.GetFieldPolicy(ctx, reg, "read")
		return p == nil || p.IsFieldAllowed("characteristic_id")
	}
	withChar := charAllowed(work_in_progress.Register.Key()) &&
		charAllowed(inventory_cost.Register.Key()) &&
		charAllowed(purchases.Register.Key()) &&
		charAllowed(stock_operations.Register.Key())
	var came squirrel.SelectBuilder
	var rows squirrel.SelectBuilder
	valuedSQL := _valued
	if withChar {
		valuedSQL = _valuedWithChar
		came = squirrel.Select("organization_id", "warehouse_id", "item_id", "characteristic_id", "currency_id", "period", "quantity", "amount").FromSelect(bought, "b").
			SuffixExpr(squirrel.Expr("UNION ALL ?", squirrel.Select("organization_id", "warehouse_id", "item_id", "characteristic_id", "currency_id", "period", "quantity", "cost").
				FromSelect(found, "f").Where(squirrel.Eq{"kind": string(stock_operations.Surplus)})))
		rows = squirrel.Select("v.organization_id", "v.work_order_id", "v.line_code", "v.item_id", "v.characteristic_id", "v.warehouse_id").
			From("valued v").Join("work_orders w ON w.id = v.work_order_id").
			GroupBy("v.organization_id", "v.work_order_id", "v.line_code", "v.item_id", "v.characteristic_id", "v.warehouse_id")
	} else {
		came = squirrel.Select("organization_id", "warehouse_id", "item_id", "currency_id", "period", "quantity", "amount").FromSelect(bought, "b").
			SuffixExpr(squirrel.Expr("UNION ALL ?", squirrel.Select("organization_id", "warehouse_id", "item_id", "currency_id", "period", "quantity", "cost").
				FromSelect(found, "f").Where(squirrel.Eq{"kind": string(stock_operations.Surplus)})))
		rows = squirrel.Select("v.organization_id", "v.work_order_id", "v.line_code", "v.item_id", "NULL::uuid AS characteristic_id", "v.warehouse_id").
			From("valued v").Join("work_orders w ON w.id = v.work_order_id").
			GroupBy("v.organization_id", "v.work_order_id", "v.line_code", "v.item_id", "v.warehouse_id")
	}

	signed := func(column string) string {
		return "CASE WHEN v.operation = 'issue' THEN v." + column + " ELSE -v." + column + " END"
	}
	rows = rows.
		Columns("CASE WHEN bool_or(v.unknown) OR SUM(v.uncosted) <> 0 THEN '" + Unknown + "' WHEN bool_or(v.preliminary) THEN '" + Preliminary + "' ELSE '" + Final + "' END AS status")
	if !to.IsZero() {
		rows = rows.Where(squirrel.Lt{"v.period": to})
	}
	for _, sum := range []struct{ column, of string }{{"quantity", "quantity"}, {"cost", "amount"}} {
		rows = rows.Column(squirrel.Expr("COALESCE(SUM("+signed(sum.of)+") FILTER (WHERE v.period < ?), 0) AS opening_"+sum.column, from))
		for _, operation := range []string{"issue", "return", "consumption"} {
			rows = rows.Column(squirrel.Expr("COALESCE(SUM(v."+sum.of+") FILTER (WHERE v.operation = ? AND v.period >= ?), 0) AS "+operation+"_"+sum.column, operation, from))
		}
		rows = rows.Column("SUM(" + signed(sum.of) + ") AS closing_" + sum.column)
	}
	shown := squirrel.Select("r.*").FromSelect(rows, "r").
		Where("(opening_quantity, issue_quantity, return_quantity, consumption_quantity, opening_cost, closing_cost) <> (0, 0, 0, 0, 0, 0)")
	return r.base(shown, _sources+valuedSQL, came, r.currency), nil
}

// base puts the WITH clause before rows and gives them the currency.
func (r *reader) base(rows squirrel.SelectBuilder, with string, args ...any) squirrel.SelectBuilder {
	q := squirrel.Select("x.*").
		Column("COALESCE(u.currency_id, ?::uuid) AS currency_id", r.currency).
		Column("COALESCE(u.currency_code, ?::text) AS currency", r.code).
		Column("COALESCE(u.currency_decimal_places, ?::int) AS currency_decimal_places", r.decimals).
		FromSelect(rows, "x").LeftJoin("units u ON u.organization_id = x.organization_id").
		PrefixExpr(squirrel.Expr(with, append(r.prefix, args...)...))
	return squirrel.Select().FromSelect(q, "base")
}

// Reconciliation is the executor of the report that compares, by month and work
// order, what left the workshop with what the sales of the work order bear.
type Reconciliation struct{}

// _compared puts the registers side by side. The cost of a month that is not
// closed is not known: whatever an earlier closing left there is out of date.
const _compared = `sold_rows AS (?), used_rows AS (?), facts AS (
		SELECT organization_id, work_order_id, period, quantity AS consumed, 0::bigint AS costed, 0::bigint AS consumed_cost, 0::bigint AS written_off, 0::bigint AS sales_cost
		FROM movements WHERE operation = 'consumption'
		UNION ALL
		SELECT organization_id, work_order_id, period, 0, quantity, amount, 0, 0
		FROM costed WHERE operation = 'consumption'
		UNION ALL
		SELECT s.organization_id, s.work_order_id, s.period, 0, 0, 0, CASE WHEN s.warehouse_id IS NULL THEN 0 ELSE s.quantity END,
			CASE WHEN s.period < c.upto AND s.cost_kind <> 'revalued' THEN s.cost ELSE 0 END
		FROM sold_rows s LEFT JOIN closed c ON c.organization_id = s.organization_id
		UNION ALL
		SELECT organization_id, work_order_id, period, 0, 0, 0, quantity, 0
		FROM used_rows o WHERE o.kind = ?
	), months AS (
		SELECT f.organization_id, f.work_order_id, date_trunc('month', f.period AT TIME ZONE ?)::date AS month,
			SUM(consumed) AS consumed, SUM(costed) AS costed, SUM(consumed_cost) AS consumed_cost, SUM(written_off) AS written_off, SUM(sales_cost) AS sales_cost
		FROM facts f JOIN work_orders w ON w.id = f.work_order_id
		WHERE ? GROUP BY 1, 2, 3
	)`

// BuildQuery implements readpolicy.DatasetExecutor. A period takes the whole
// months it touches: a month's cost is charged at its end.
func (Reconciliation) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	fail := func(err error) (squirrel.SelectBuilder, error) { return squirrel.SelectBuilder{}, err }
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return fail(err)
	}
	from, to, err := compiler.Period(params, loc)
	if err != nil {
		return fail(err)
	}
	r, err := newReader(ctx, access)
	if err != nil {
		return fail(err)
	}
	sold := r.movements(sales.Register.Key(), "quantity", "cost")
	used := r.movements(stock_operations.Register.Key(), "quantity")
	if r.err != nil {
		return fail(r.err)
	}
	period := reconciliationPeriod(from, to, loc)
	rows := squirrel.Select("m.organization_id", "m.work_order_id", "m.month",
		"m.written_off", "m.consumed", "m.written_off - m.consumed AS direct",
		"m.sales_cost", "m.consumed_cost",
		// Goods taken straight from the warehouse are costed with all it sold in
		// the month: their cost is what the workshop does not explain.
		"CASE WHEN m.written_off > m.consumed THEN m.sales_cost - m.consumed_cost ELSE 0 END AS direct_cost",
		"CASE WHEN m.written_off > m.consumed THEN 0 ELSE m.sales_cost - m.consumed_cost END AS difference").
		Column(squirrel.Expr(`CASE WHEN c.upto IS NULL OR m.month >= (c.upto AT TIME ZONE ?)::date THEN '`+NotCosted+`'
			WHEN m.consumed <> m.costed OR m.written_off < m.consumed OR m.sales_cost < m.consumed_cost OR m.written_off = m.consumed AND m.sales_cost <> m.consumed_cost THEN '`+Differs+`'
			ELSE '`+Matches+`' END AS status`, loc.String())).
		From("months m").LeftJoin("closed c ON c.organization_id = m.organization_id").
		Where("(m.consumed, m.costed, m.written_off, m.sales_cost) <> (0, 0, 0, 0)")
	return r.base(rows, _sources+_compared, sold, used, string(stock_operations.Consumption), loc.String(), period), nil
}

func reconciliationPeriod(from, to time.Time, loc *time.Location) squirrel.And {
	period := squirrel.And{squirrel.Expr("TRUE")}
	if !from.IsZero() {
		period = append(period, squirrel.GtOrEq{"f.period": types.DateOf(from, loc).MonthStart().Start(loc)})
	}
	if !to.IsZero() {
		period = append(period, squirrel.Lt{"f.period": types.DateOf(to.Add(-time.Microsecond), loc).NextMonthStart().Start(loc)})
	}
	return period
}

// DrillDownSpec implements compiler.DrillDownExecutor.
func (Reconciliation) DrillDownSpec() compiler.DrillDownSpec {
	wipKey := work_in_progress.Register.Key()
	costKey := inventory_cost.Register.Key()
	salesKey := sales.Register.Key()
	opsKey := stock_operations.Register.Key()
	allRegPeriod := []schema.FieldAccess{
		{Entity: wipKey, Fields: []string{"period"}},
		{Entity: costKey, Fields: []string{"period"}},
		{Entity: salesKey, Fields: []string{"period"}},
		{Entity: opsKey, Fields: []string{"period"}},
	}
	allRegRecorder := []schema.FieldAccess{
		{Entity: wipKey, Fields: []string{"recorder"}},
		{Entity: costKey, Fields: []string{"recorder"}},
		{Entity: salesKey, Fields: []string{"recorder"}},
		{Entity: opsKey, Fields: []string{"recorder"}},
	}
	allRegItem := []schema.FieldAccess{
		{Entity: wipKey, Fields: []string{"item_id"}},
		{Entity: costKey, Fields: []string{"item_id"}},
		{Entity: salesKey, Fields: []string{"item_id"}},
		{Entity: opsKey, Fields: []string{"item_id"}},
	}
	allRegOrg := []schema.FieldAccess{
		{Entity: wipKey, Fields: []string{"organization_id"}},
		{Entity: costKey, Fields: []string{"organization_id"}},
		{Entity: salesKey, Fields: []string{"organization_id"}},
		{Entity: opsKey, Fields: []string{"organization_id"}},
	}
	allRegOrder := []schema.FieldAccess{
		{Entity: "work_order", Fields: []string{"id", "number"}},
		{Entity: wipKey, Fields: []string{"work_order_id"}},
		{Entity: costKey, Fields: []string{"work_order_id"}},
		{Entity: salesKey, Fields: []string{"work_order_id"}},
		{Entity: opsKey, Fields: []string{"work_order_id"}},
	}
	costAccess := []schema.FieldAccess{
		{Entity: costKey, Fields: []string{"amount", "currency_id"}},
		{Entity: salesKey, Fields: []string{"cost", "currency_id"}},
	}
	currencyAccess := []schema.FieldAccess{{Entity: costKey, Fields: []string{"currency_id"}}}
	return compiler.DrillDownSpec{
		Columns:    []string{"written_off", "consumed", "direct", "sales_cost", "consumed_cost", "direct_cost", "difference"},
		Dimensions: []string{"month", "work_order_id", "organization_id", "currency_id"},
		Movements: &schema.Dataset{
			Key: "trade-workshop-reconciliation-movements",
			Fields: []schema.Field{
				{Name: schema.ColumnPeriod, Label: "Дата", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Access: allRegPeriod},
				{Name: "month", Label: "Месяц", Kind: schema.FieldDimension, Type: schema.TypeDate, Hidden: true, Access: allRegPeriod},
				{
					Name: "source", Label: "Источник", Kind: schema.FieldDimension, Type: schema.TypeEnum, Access: allRegPeriod,
					EnumValues: []schema.EnumValue{
						{Value: "sales", Label: "Продажи"},
						{Value: "stock_operations", Label: "Списание со склада"},
						{Value: "work_in_progress", Label: "Израсходовано в цехе"},
						{Value: "inventory_cost", Label: "Себестоимость цеха"},
					},
				},
				{Name: schema.ColumnRecorder, Label: "Регистратор", Kind: schema.FieldDimension, Type: schema.TypeTypedRef, Access: allRegRecorder},
				{Name: "work_order_id", Label: "Заказ-наряд", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Access: allRegOrder},
				{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Access: allRegOrg},
				{Name: "item_id", Label: "Номенклатура", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "item", Access: allRegItem},
				{Name: "quantity", Label: "Количество", Kind: schema.FieldMeasure, Type: schema.TypeQuantity, Access: []schema.FieldAccess{
					{Entity: wipKey, Fields: []string{"quantity"}},
					{Entity: salesKey, Fields: []string{"quantity"}},
					{Entity: opsKey, Fields: []string{"quantity"}},
				}},
				{
					Name: "amount", Label: "Сумма", Kind: schema.FieldMeasure, Type: schema.TypeMoney, Access: costAccess,
					Money: &contract.MoneySources{CurrencyID: "currency_id", CurrencyCode: "currency", DecimalPlaces: "currency_decimal_places"},
				},
				{Name: "currency_id", Label: "Валюта учёта", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "currency", Hidden: true, Access: currencyAccess},
				{Name: "currency", Label: "Валюта", Kind: schema.FieldAttribute, Type: schema.TypeString, Hidden: true, Access: currencyAccess},
				{Name: "currency_decimal_places", Label: "Точность валюты", Kind: schema.FieldDimension, Type: schema.TypeInteger, Hidden: true, Access: currencyAccess},
			},
		},
	}
}

// BuildDrillDownQuery implements compiler.DrillDownExecutor.
func (Reconciliation) BuildDrillDownQuery(ctx context.Context, req compiler.DrillDownQuery, access readpolicy.ReadConstraints) (compiler.DrillDownPlan, error) {
	fail := func(err error) (compiler.DrillDownPlan, error) { return compiler.DrillDownPlan{}, err }
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return fail(err)
	}
	from, to, err := compiler.Period(req.Filters, loc)
	if err != nil {
		return fail(err)
	}
	r, err := newReader(ctx, access)
	if err != nil {
		return fail(err)
	}
	sold := r.movements(sales.Register.Key(), "quantity", "cost")
	used := r.movements(stock_operations.Register.Key(), "quantity")
	if r.err != nil {
		return fail(r.err)
	}
	period := reconciliationPeriod(from, to, loc)

	// Build exact movement slice for the requested measure so SUM(m.*) == cell.
	const (
		writtenOffSQL = `SELECT s.line_id, s.period, 'sales'::text AS source, s.recorder_type, s.recorder_id, s.organization_id, s.work_order_id, s.item_id, s.quantity, 0::bigint AS amount
			FROM sold_rows s WHERE s.warehouse_id IS NOT NULL AND s.quantity <> 0
			UNION ALL
			SELECT o.line_id, o.period, 'stock_operations'::text AS source, o.recorder_type, o.recorder_id, o.organization_id, o.work_order_id, o.item_id, o.quantity, 0::bigint AS amount
			FROM used_rows o WHERE o.kind = '` + string(stock_operations.Consumption) + `' AND o.quantity <> 0`
		consumedSQL = `SELECT m.line_id, m.period, 'work_in_progress'::text AS source, m.recorder_type, m.recorder_id, m.organization_id, m.work_order_id, m.item_id, m.quantity, 0::bigint AS amount
			FROM movements m WHERE m.operation = 'consumption' AND m.quantity <> 0`
		consumedNegSQL = `SELECT m.line_id, m.period, 'work_in_progress'::text AS source, m.recorder_type, m.recorder_id, m.organization_id, m.work_order_id, m.item_id, -m.quantity AS quantity, 0::bigint AS amount
			FROM movements m WHERE m.operation = 'consumption' AND m.quantity <> 0`
		salesCostSQL = `SELECT s.line_id, s.period, 'sales'::text AS source, s.recorder_type, s.recorder_id, s.organization_id, s.work_order_id, s.item_id, 0::bigint AS quantity, s.cost AS amount
			FROM sold_rows s JOIN closed c ON c.organization_id = s.organization_id WHERE s.period < c.upto AND s.cost_kind <> 'revalued' AND s.cost <> 0`
		consumedCostSQL = `SELECT c.line_id, c.period, 'inventory_cost'::text AS source, c.recorder_type, c.recorder_id, c.organization_id, c.work_order_id, c.item_id, 0::bigint AS quantity, c.amount
			FROM costed c WHERE c.operation = 'consumption' AND c.amount <> 0`
		consumedCostNegSQL = `SELECT c.line_id, c.period, 'inventory_cost'::text AS source, c.recorder_type, c.recorder_id, c.organization_id, c.work_order_id, c.item_id, 0::bigint AS quantity, -c.amount AS amount
			FROM costed c WHERE c.operation = 'consumption' AND c.amount <> 0`
	)

	var (
		rawSQL       string
		monthCond    string
		totalExpr    string
		totalIsMoney bool
		valueCol     string
	)
	switch req.Column {
	case "written_off":
		rawSQL, totalExpr, valueCol = writtenOffSQL, "SUM(m.quantity)", "quantity"
	case "consumed":
		rawSQL, totalExpr, valueCol = consumedSQL, "SUM(m.quantity)", "quantity"
	case "direct":
		rawSQL, totalExpr, valueCol = writtenOffSQL+" UNION ALL "+consumedNegSQL, "SUM(m.quantity)", "quantity"
	case "sales_cost":
		rawSQL, totalExpr, totalIsMoney, valueCol = salesCostSQL, "SUM(m.amount)", true, "amount"
	case "consumed_cost":
		rawSQL, totalExpr, totalIsMoney, valueCol = consumedCostSQL, "SUM(m.amount)", true, "amount"
	case "direct_cost":
		rawSQL, monthCond, totalExpr, totalIsMoney, valueCol = salesCostSQL+" UNION ALL "+consumedCostNegSQL, "mo.written_off > mo.consumed", "SUM(m.amount)", true, "amount"
	case "difference":
		rawSQL, monthCond, totalExpr, totalIsMoney, valueCol = salesCostSQL+" UNION ALL "+consumedCostNegSQL, "mo.written_off <= mo.consumed", "SUM(m.amount)", true, "amount"
	default:
		return fail(apperror.NewValidation("В отчёте нет такой суммы").WithDetail("field", req.Column))
	}

	details := squirrel.Select(
		"f.line_id",
		"f.period",
		"f.source",
		"f.recorder_type",
		"f.recorder_id",
		"f.organization_id",
		"f.work_order_id",
		"f.item_id",
		"f.quantity",
		"f.amount",
	).
		Column(squirrel.Expr("date_trunc('month', f.period AT TIME ZONE ?)::date AS month", loc.String())).
		From("(" + rawSQL + ") AS f").
		Join("work_orders w ON w.id = f.work_order_id").
		Where(period)

	if monthCond != "" {
		details = details.
			JoinClause(squirrel.Expr(
				"JOIN months mo ON mo.organization_id = f.organization_id AND mo.work_order_id = f.work_order_id AND mo.month = date_trunc('month', f.period AT TIME ZONE ?)::date",
				loc.String(),
			)).
			Where("(mo.consumed, mo.costed, mo.written_off, mo.sales_cost) <> (0, 0, 0, 0)").
			Where(monthCond)
	}

	fields := []string{schema.ColumnPeriod, "source", schema.ColumnRecorder}
	if _, pinned := req.Row["work_order_id"]; !pinned {
		fields = append(fields, "work_order_id")
	}
	if _, pinned := req.Row["organization_id"]; !pinned {
		fields = append(fields, "organization_id")
	}
	fields = append(fields, "item_id", valueCol)

	return compiler.DrillDownPlan{
		Base:         r.base(details, _sources+_compared, sold, used, string(stock_operations.Consumption), loc.String(), period),
		Select:       fields,
		TotalExpr:    totalExpr,
		TotalIsMoney: totalIsMoney,
	}, nil
}

var (
	_ readpolicy.DatasetExecutor = Balances{}
	_ readpolicy.DatasetExecutor = Reconciliation{}
	_ compiler.DrillDownExecutor = Reconciliation{}
)
