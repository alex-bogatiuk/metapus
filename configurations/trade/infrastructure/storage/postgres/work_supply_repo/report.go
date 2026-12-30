package work_supply_repo

import (
	"context"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// Columns of the report of supply.
const (
	ColumnRequired    = "required"
	ColumnInWorkshop  = "in_workshop"
	ColumnOrdered     = "ordered"
	ColumnNotOrdered  = "not_ordered"
	ColumnReserved    = "reserved"
	ColumnInWarehouse = "in_warehouse"
	ColumnPlaced      = "placed"
	ColumnLacking     = "lacking"
)

// Report shows how each line of a work order's goods and materials is
// supplied. What an order has of an item is spread over the lines that await
// it by their codes, as closing the work order takes it (work_supply): the
// reserve first, then what is on the way. What is left over has a row without a
// line, so the sums are those of the registers.
type Report struct{}

// _supply builds the rows from the sources of the WITH clause in BuildQuery.
// A quantity Q spread over cumulative demand gives a line
// LEAST(upto, Q) - LEAST(upto - awaited, Q).
const _supply = `
	have AS (
		SELECT o.id AS customer_order_id, o.work_order_id, o.organization_id, s.item_id, s.characteristic_id,
			SUM(s.reserved) AS reserved, SUM(CASE WHEN s.warehouse_id = o.warehouse_id THEN s.reserved ELSE 0 END) AS in_warehouse, SUM(s.placed) AS placed
		FROM orders o JOIN (
			SELECT customer_order_id, organization_id, item_id, characteristic_id, warehouse_id, quantity AS reserved, 0 AS placed FROM reserve
			UNION ALL SELECT customer_order_id, organization_id, item_id, characteristic_id, NULL, 0, quantity FROM placed
		) s ON s.customer_order_id = o.id AND s.organization_id = o.organization_id
		GROUP BY 1, 2, 3, 4, 5
	), demand AS (
		SELECT o.id AS customer_order_id, o.work_order_id, o.organization_id, a.item_id, a.characteristic_id, g.code, g.work_order_line, a.quantity AS awaited,
			SUM(a.quantity) OVER (PARTITION BY o.id, a.item_id, a.characteristic_id ORDER BY g.code) AS upto
		FROM orders o
		JOIN awaited a ON a.customer_order_id = o.id AND a.organization_id = o.organization_id
		JOIN doc_customer_orders__goods g ON g.document_id = o.id AND g.code::text = a.order_line
	), spread AS (
		SELECT d.*,
			LEAST(d.upto, h.reserved) - LEAST(d.upto - d.awaited, h.reserved) AS reserved,
			LEAST(d.upto, h.in_warehouse) - LEAST(d.upto - d.awaited, h.in_warehouse) AS in_warehouse,
			LEAST(d.upto, h.reserved + h.placed) - LEAST(d.upto - d.awaited, h.reserved + h.placed) AS had
		FROM demand d CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(reserved), 0) AS reserved, COALESCE(SUM(in_warehouse), 0) AS in_warehouse, COALESCE(SUM(placed), 0) AS placed
			FROM have WHERE have.customer_order_id = d.customer_order_id AND have.item_id = d.item_id
				AND have.characteristic_id IS NOT DISTINCT FROM d.characteristic_id
		) h
	), need AS (
		SELECT w.id AS work_order_id, w.organization_id, l.code, l.work_code, l.item_id, l.characteristic_id, l.quantity, COALESCE(i.quantity, 0) AS in_workshop
		FROM work_orders w JOIN (
			SELECT document_id, code, NULL::int AS work_code, item_id, characteristic_id, quantity FROM doc_work_orders__goods
			UNION ALL SELECT document_id, code, work_code, item_id, characteristic_id, quantity FROM doc_work_orders__materials
		) l ON l.document_id = w.id
		LEFT JOIN (SELECT work_order_id, line_code, SUM(quantity) AS quantity FROM issued GROUP BY 1, 2) i ON i.work_order_id = w.id AND i.line_code = l.code::text
		WHERE w.active
	), lines AS (
		SELECT COALESCE(n.work_order_id, s.work_order_id) AS work_order_id, COALESCE(n.organization_id, s.organization_id) AS organization_id,
			COALESCE(n.code, s.work_order_line) AS line_code, n.work_code, COALESCE(n.item_id, s.item_id) AS item_id,
			COALESCE(n.characteristic_id, s.characteristic_id) AS characteristic_id, s.customer_order_id,
			COALESCE(n.quantity, 0) AS required, COALESCE(n.in_workshop, 0) AS in_workshop, COALESCE(s.awaited, 0) AS ordered, COALESCE(s.reserved, 0) AS reserved,
			COALESCE(s.in_warehouse, 0) AS in_warehouse, COALESCE(s.had - s.reserved, 0) AS placed
		FROM need n FULL JOIN spread s ON s.work_order_id = n.work_order_id AND s.work_order_line = n.code
		UNION ALL
		SELECT h.work_order_id, h.organization_id, NULL, NULL, h.item_id, h.characteristic_id, h.customer_order_id, 0, 0, 0,
			h.reserved - COALESCE(s.reserved, 0), h.in_warehouse - COALESCE(s.in_warehouse, 0), h.placed - COALESCE(s.had - s.reserved, 0)
		FROM have h LEFT JOIN (
			SELECT customer_order_id, item_id, characteristic_id, SUM(reserved) AS reserved, SUM(in_warehouse) AS in_warehouse, SUM(had) AS had FROM spread GROUP BY 1, 2, 3
		) s ON s.customer_order_id = h.customer_order_id AND s.item_id = h.item_id AND s.characteristic_id IS NOT DISTINCT FROM h.characteristic_id
		WHERE h.reserved > COALESCE(s.reserved, 0) OR h.placed > COALESCE(s.had - s.reserved, 0)
	)`

// BuildQuery implements readpolicy.DatasetExecutor. A work order whose
// supplying order the reader may not see is left out: its lines would look as
// if nobody had ordered them.
func (Report) BuildQuery(ctx context.Context, _ map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	fail := func(err error) (squirrel.SelectBuilder, error) { return squirrel.SelectBuilder{}, err }
	workOrders, err := access.Source("work_order")
	if err != nil {
		return fail(err)
	}
	workOrders = workOrders.Columns("d.id", "d.date", "d.organization_id", "d.warehouse_id", "d.status NOT IN ('closed', 'cancelled') AS active").Where("NOT d.deletion_mark")
	orders, err := access.Source("customer_order")
	if err != nil {
		return fail(err)
	}
	orders = orders.Columns("o.id", "o.work_order_id", "o.organization_id").
		Where("o.work_order_id IS NOT NULL AND NOT o.deletion_mark AND o.posted AND o.status = 'in_progress'")
	charAllowed := func(entity, col string) bool {
		p := security.GetFieldPolicy(ctx, entity, "read")
		return p == nil || p.IsFieldAllowed(col)
	}
	withChar := charAllowed("work_order", "goods.characteristic_id") &&
		charAllowed("work_order", "materials.characteristic_id") &&
		charAllowed(customer_orders.Register.Key(), "characteristic_id") &&
		charAllowed(stock.Register.Key(), "characteristic_id") &&
		charAllowed(supplier_orders.Register.Key(), "characteristic_id")
	balances := func(register string, columns ...string) (squirrel.SelectBuilder, error) {
		queryCols := append(append([]string(nil), columns...), "organization_id", "customer_order_id", "item_id", "quantity")
		if withChar {
			queryCols = append(queryCols, "characteristic_id")
		}
		q, err := access.RegisterSource(ctx, register, readpolicy.RegisterQuery{Columns: queryCols})
		if err != nil {
			return squirrel.SelectBuilder{}, err
		}
		sel := append(append([]string(nil), columns...), "organization_id", "customer_order_id", "item_id", "quantity")
		if withChar {
			sel = append(sel, "characteristic_id")
		} else {
			sel = append(sel, "NULL::uuid AS characteristic_id")
		}
		return q.Columns(sel...).Where("customer_order_id IS NOT NULL AND quantity <> 0"), nil
	}
	awaited, err := balances(customer_orders.Register.Key(), "order_line")
	if err != nil {
		return fail(err)
	}
	reserve, err := balances(stock.Register.Key(), "warehouse_id")
	if err != nil {
		return fail(err)
	}
	placed, err := balances(supplier_orders.Register.Key())
	if err != nil {
		return fail(err)
	}
	issued := squirrel.Select("NULL::uuid AS work_order_id", "NULL::text AS line_code", "0::bigint AS quantity").Where("FALSE")
	if _, _, enabled := access.RegisterView(work_in_progress.Register.Key()); enabled {
		columns := []string{"work_order_id", "line_code", "quantity"}
		if issued, err = access.RegisterSource(ctx, work_in_progress.Register.Key(), readpolicy.RegisterQuery{Columns: columns}); err != nil {
			return fail(err)
		}
		issued = issued.Columns(columns...).Where("quantity <> 0")
	}
	charSelect := "NULL::uuid AS characteristic_id"
	if withChar {
		charSelect = "l.characteristic_id"
	}
	rows := squirrel.Select("l.work_order_id", "w.date", "l.organization_id", "l.line_code", "l.work_code", "l.item_id", charSelect, "l.customer_order_id",
		"l.required AS "+ColumnRequired, "l.ordered AS "+ColumnOrdered, "l.in_workshop AS "+ColumnInWorkshop,
		"GREATEST(0, l.required - l.in_workshop - l.ordered) AS "+ColumnNotOrdered,
		"l.reserved AS "+ColumnReserved, "l.in_warehouse AS "+ColumnInWarehouse, "l.placed AS "+ColumnPlaced,
		"GREATEST(0, l.ordered - l.reserved - l.placed) AS "+ColumnLacking).
		From("lines l").Join("all_work_orders w ON w.id = l.work_order_id").
		PrefixExpr(squirrel.Expr(`WITH all_work_orders AS (?), readable_orders AS (?), awaited AS (?), reserve AS (?), placed AS (?), issued AS (?), work_orders AS (
		SELECT * FROM all_work_orders w WHERE NOT EXISTS (
			SELECT 1 FROM doc_customer_orders o WHERE o.work_order_id = w.id AND NOT o.deletion_mark AND o.posted AND o.status = 'in_progress'
				AND o.id NOT IN (SELECT id FROM readable_orders))
	), orders AS (
		SELECT o.*, w.warehouse_id FROM readable_orders o JOIN work_orders w ON w.id = o.work_order_id
	),`+_supply, workOrders, orders, awaited, reserve, placed, issued))
	return squirrel.Select().FromSelect(rows, "base"), nil
}

var _ readpolicy.DatasetExecutor = Report{}
