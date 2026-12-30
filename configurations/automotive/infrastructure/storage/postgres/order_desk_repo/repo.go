// Package order_desk_repo provides PostgreSQL read queries for the automotive
// order desk (Стол заказов), storage-zone bin picking and readiness checks.
package order_desk_repo

import (
	"context"
	"fmt"
	"time"

	binauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/storage_bin_automotive"
	soauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/supplier_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/order_desk"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/order_line_statuses"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// BoardFilter limits which posted shop customer orders are scanned.
type BoardFilter struct {
	OrganizationID  *id.ID
	WarehouseID     *id.ID
	CustomerID      *id.ID
	CustomerOrderID *id.ID
	SupplierID      *id.ID
	IncludeClosed   bool
	Limit           int
}

// OrderHeader holds raw customer order metadata before readaccess masking.
type OrderHeader struct {
	ID             id.ID
	Number         string
	Date           time.Time
	Version        int
	Status         string
	Posted         bool
	OrganizationID id.ID
	WarehouseID    id.ID
	CustomerID     id.ID
	CurrencyID     id.ID
	VehicleID      *id.ID
	VIN            string
	CreatedBy      string
	UpdatedBy      string
}

// OrderLine holds one goods line of a customer order with automotive extensions.
type OrderLine struct {
	OrderID          id.ID
	LineID           id.ID
	LineNo           int
	Code             int
	ItemID           id.ID
	ItemName         string
	Article          string
	BrandID          *id.ID
	BrandName        string
	Unit             string
	Quantity         types.Quantity
	Reserve          types.Quantity
	Cancelled        types.Quantity
	Price            types.MinorUnits
	RequestedArticle string
	FitmentChecked   bool
	OriginLineCode   int
}

// BalanceKey identifies a customer order line in the customer_orders register.
type BalanceKey struct {
	OrderID id.ID
	Code    int
	ItemID  id.ID
}

// ItemKey identifies an item within a customer order.
type ItemKey struct {
	OrderID id.ID
	ItemID  id.ID
}

// SupplySnapshot holds register balances for a batch of customer orders.
type SupplySnapshot struct {
	Awaited  map[BalanceKey]types.Quantity
	Reserved map[ItemKey]types.Quantity
	Placed   map[ItemKey]types.Quantity
	Received map[ItemKey]types.Quantity
}

// SupplierAllocation holds one supplier order line linked to a customer order.
type SupplierAllocation struct {
	SupplierOrderID   id.ID
	Number            string
	Version           int
	Posted            bool
	Status            string
	SupplierID        id.ID
	OrganizationID    id.ID
	WarehouseID       id.ID
	HeaderExpected    *types.Date
	LineID            id.ID
	LineCode          int
	ItemID            id.ID
	CustomerOrderID   id.ID
	Quantity          types.Quantity
	Refused           types.Quantity
	Cancelled         types.Quantity
	Awaited           types.Quantity
	Received          types.Quantity
	ExternalNumber    string
	ExpectedDate      *types.Date
	SupplierStatus    soauto.LineStatus
	SubstituteArticle string
	RefusalReason     string
}

// ReceiptOrderLine is one received line reserved for a customer order.
type ReceiptOrderLine struct {
	ReceiptID       id.ID
	ReceiptNumber   string
	WarehouseID     id.ID
	OrganizationID  id.ID
	CustomerOrderID id.ID
	ItemID          id.ID
	Quantity        types.Quantity
	BinID           *id.ID
}

// HistoryKey identifies a customer order line in reg_order_line_statuses.
type HistoryKey struct {
	OrderID   id.ID
	OrderLine string
}

// CustomerOrderIDs returns candidate posted non-workshop customer order IDs.
func CustomerOrderIDs(ctx context.Context, f BoardFilter) ([]id.ID, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT o.id
		FROM doc_customer_orders o
		WHERE o.posted = TRUE
		  AND o.deletion_mark = FALSE
		  AND o.work_order_id IS NULL
		  AND (o.status = 'in_progress' OR ($1::bool AND o.status = 'completed'))
		  AND ($2::uuid IS NULL OR o.organization_id = $2)
		  AND ($3::uuid IS NULL OR o.warehouse_id = $3)
		  AND ($4::uuid IS NULL OR o.customer_id = $4)
		  AND ($5::uuid IS NULL OR o.id = $5)
		  AND ($6::uuid IS NULL OR EXISTS (
		      SELECT 1 FROM doc_supplier_orders so
		      JOIN doc_supplier_orders__goods sol ON sol.document_id = so.id
		      WHERE so.deletion_mark = FALSE AND so.supplier_id = $6 AND sol.customer_order_id = o.id
		  ))
		ORDER BY o.date DESC, o.number DESC, o.id DESC
		LIMIT $7`,
		f.IncludeClosed || f.CustomerOrderID != nil,
		f.OrganizationID, f.WarehouseID, f.CustomerID, f.CustomerOrderID, f.SupplierID, limit)
	if err != nil {
		return nil, fmt.Errorf("list candidate customer orders: %w", err)
	}
	defer rows.Close()
	ids := make([]id.ID, 0, 32)
	for rows.Next() {
		var oid id.ID
		if err := rows.Scan(&oid); err != nil {
			return nil, fmt.Errorf("scan customer order id: %w", err)
		}
		ids = append(ids, oid)
	}
	return ids, rows.Err()
}

// OrdersData loads headers and goods lines for the given customer order IDs.
func OrdersData(ctx context.Context, orderIDs []id.ID) ([]OrderHeader, map[id.ID][]OrderLine, error) {
	if len(orderIDs) == 0 {
		return nil, nil, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	hRows, err := q.Query(ctx, `
		SELECT o.id, o.number, o.date, o.version, o.status, o.posted,
		       COALESCE(o.organization_id, '00000000-0000-0000-0000-000000000000'::uuid),
		       COALESCE(o.warehouse_id, '00000000-0000-0000-0000-000000000000'::uuid),
		       o.customer_id, o.currency_id,
		       a.vehicle_id, COALESCE(a.vin, ''),
		       COALESCE(o.created_by::text, ''), COALESCE(o.updated_by::text, '')
		FROM doc_customer_orders o
		LEFT JOIN doc_customer_orders__automotive a ON a.id = o.id
		WHERE o.id = ANY($1)
		ORDER BY o.date DESC, o.number DESC, o.id DESC`, orderIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("load order desk headers: %w", err)
	}
	defer hRows.Close()
	headers := make([]OrderHeader, 0, len(orderIDs))
	for hRows.Next() {
		var h OrderHeader
		if err := hRows.Scan(&h.ID, &h.Number, &h.Date, &h.Version, &h.Status, &h.Posted,
			&h.OrganizationID, &h.WarehouseID, &h.CustomerID, &h.CurrencyID,
			&h.VehicleID, &h.VIN, &h.CreatedBy, &h.UpdatedBy); err != nil {
			return nil, nil, fmt.Errorf("scan order desk header: %w", err)
		}
		headers = append(headers, h)
	}
	if err := hRows.Err(); err != nil {
		return nil, nil, err
	}

	lRows, err := q.Query(ctx, `
		SELECT l.document_id, l.line_id, l.line_no, l.code, l.item_id,
		       i.name, i.article, ia.brand_id, COALESCE(b.name, ''),
		       l.unit, l.quantity, l.reserve, l.cancelled, l.price,
		       COALESCE(la.requested_article, ''), COALESCE(la.fitment_checked, FALSE), COALESCE(la.origin_line_code, 0)
		FROM doc_customer_orders__goods l
		JOIN cat_items i ON i.id = l.item_id
		LEFT JOIN cat_items__automotive ia ON ia.id = i.id
		LEFT JOIN cat_part_brands b ON b.id = ia.brand_id
		LEFT JOIN doc_customer_orders__goods__automotive la ON la.line_id = l.line_id
		WHERE l.document_id = ANY($1) AND l.item_kind = 'goods'
		ORDER BY l.document_id, l.line_no, l.code`, orderIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("load order desk lines: %w", err)
	}
	defer lRows.Close()
	lines := make(map[id.ID][]OrderLine, len(orderIDs))
	for lRows.Next() {
		var l OrderLine
		if err := lRows.Scan(&l.OrderID, &l.LineID, &l.LineNo, &l.Code, &l.ItemID,
			&l.ItemName, &l.Article, &l.BrandID, &l.BrandName,
			&l.Unit, &l.Quantity, &l.Reserve, &l.Cancelled, &l.Price,
			&l.RequestedArticle, &l.FitmentChecked, &l.OriginLineCode); err != nil {
			return nil, nil, fmt.Errorf("scan order desk line: %w", err)
		}
		lines[l.OrderID] = append(lines[l.OrderID], l)
	}
	return headers, lines, lRows.Err()
}

// SupplyBalances loads awaited, reserved, placed and received quantities for the given orders.
func SupplyBalances(ctx context.Context, orderIDs []id.ID) (SupplySnapshot, error) {
	snap := SupplySnapshot{
		Awaited:  make(map[BalanceKey]types.Quantity),
		Reserved: make(map[ItemKey]types.Quantity),
		Placed:   make(map[ItemKey]types.Quantity),
		Received: make(map[ItemKey]types.Quantity),
	}
	if len(orderIDs) == 0 {
		return snap, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)

	aRows, err := q.Query(ctx, `
		SELECT customer_order_id, order_line::int, item_id, SUM(quantity)::bigint
		FROM reg_customer_orders_balances
		WHERE customer_order_id = ANY($1) AND quantity <> 0
		GROUP BY 1, 2, 3`, orderIDs)
	if err != nil {
		return snap, fmt.Errorf("load awaited balances: %w", err)
	}
	defer aRows.Close()
	for aRows.Next() {
		var k BalanceKey
		var qty types.Quantity
		if err := aRows.Scan(&k.OrderID, &k.Code, &k.ItemID, &qty); err != nil {
			return snap, fmt.Errorf("scan awaited balance: %w", err)
		}
		snap.Awaited[k] = qty
	}
	if err := aRows.Err(); err != nil {
		return snap, err
	}

	rRows, err := q.Query(ctx, `
		SELECT customer_order_id, item_id, SUM(quantity)::bigint
		FROM reg_stock_balances
		WHERE customer_order_id = ANY($1) AND quantity <> 0
		GROUP BY 1, 2`, orderIDs)
	if err != nil {
		return snap, fmt.Errorf("load reserved balances: %w", err)
	}
	defer rRows.Close()
	for rRows.Next() {
		var k ItemKey
		var qty types.Quantity
		if err := rRows.Scan(&k.OrderID, &k.ItemID, &qty); err != nil {
			return snap, fmt.Errorf("scan reserved balance: %w", err)
		}
		snap.Reserved[k] = qty
	}
	if err := rRows.Err(); err != nil {
		return snap, err
	}

	pRows, err := q.Query(ctx, `
		SELECT customer_order_id, item_id, SUM(quantity)::bigint
		FROM reg_supplier_orders_balances
		WHERE customer_order_id = ANY($1) AND quantity <> 0
		GROUP BY 1, 2`, orderIDs)
	if err != nil {
		return snap, fmt.Errorf("load placed balances: %w", err)
	}
	defer pRows.Close()
	for pRows.Next() {
		var k ItemKey
		var qty types.Quantity
		if err := pRows.Scan(&k.OrderID, &k.ItemID, &qty); err != nil {
			return snap, fmt.Errorf("scan placed balance: %w", err)
		}
		snap.Placed[k] = qty
	}
	if err := pRows.Err(); err != nil {
		return snap, err
	}

	recRows, err := q.Query(ctx, `
		SELECT g.customer_order_id, g.item_id, SUM(g.quantity)::bigint
		FROM doc_goods_receipts__goods g
		JOIN doc_goods_receipts r ON r.id = g.document_id
		WHERE r.posted = TRUE AND r.deletion_mark = FALSE AND g.customer_order_id = ANY($1)
		GROUP BY 1, 2`, orderIDs)
	if err != nil {
		return snap, fmt.Errorf("load received totals: %w", err)
	}
	defer recRows.Close()
	for recRows.Next() {
		var k ItemKey
		var qty types.Quantity
		if err := recRows.Scan(&k.OrderID, &k.ItemID, &qty); err != nil {
			return snap, fmt.Errorf("scan received total: %w", err)
		}
		snap.Received[k] = qty
	}
	return snap, recRows.Err()
}

// SupplierAllocations loads supplier order lines placed for the given customer orders.
func SupplierAllocations(ctx context.Context, orderIDs []id.ID) ([]SupplierAllocation, error) {
	if len(orderIDs) == 0 {
		return nil, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT so.id, so.number, so.version, so.posted, so.status,
		       so.supplier_id, COALESCE(so.organization_id, '00000000-0000-0000-0000-000000000000'::uuid), so.warehouse_id, so.expected_date,
		       l.line_id, l.code, l.item_id, l.customer_order_id,
		       l.quantity, l.refused, l.cancelled,
		       COALESCE(b.awaited, 0)::bigint,
		       COALESCE(rec.received, 0)::bigint,
		       COALESCE(la.external_number, ''), la.expected_date,
		       COALESCE(la.supplier_status, ''), COALESCE(la.substitute_article, ''), COALESCE(la.refusal_reason, '')
		FROM doc_supplier_orders so
		JOIN doc_supplier_orders__goods l ON l.document_id = so.id
		LEFT JOIN doc_supplier_orders__goods__automotive la ON la.line_id = l.line_id
		LEFT JOIN (
		    SELECT supplier_order_id, order_line::int AS line_code, SUM(quantity)::bigint AS awaited
		    FROM reg_supplier_orders_balances
		    WHERE customer_order_id = ANY($1)
		    GROUP BY 1, 2
		) b ON b.supplier_order_id = so.id AND b.line_code = l.code
		LEFT JOIN (
		    SELECT g.supplier_order_id, g.supplier_order_line AS line_code, SUM(g.quantity)::bigint AS received
		    FROM doc_goods_receipts__goods g
		    JOIN doc_goods_receipts r ON r.id = g.document_id
		    WHERE r.posted = TRUE AND r.deletion_mark = FALSE AND g.supplier_order_id IS NOT NULL AND g.supplier_order_line IS NOT NULL
		    GROUP BY 1, 2
		) rec ON rec.supplier_order_id = so.id AND rec.line_code = l.code
		WHERE so.deletion_mark = FALSE AND l.customer_order_id = ANY($1)
		ORDER BY so.date DESC, so.number DESC, l.line_no`, orderIDs)
	if err != nil {
		return nil, fmt.Errorf("load supplier allocations: %w", err)
	}
	defer rows.Close()
	out := make([]SupplierAllocation, 0, 16)
	for rows.Next() {
		var a SupplierAllocation
		var headerExpected, lineExpected *time.Time
		if err := rows.Scan(&a.SupplierOrderID, &a.Number, &a.Version, &a.Posted, &a.Status,
			&a.SupplierID, &a.OrganizationID, &a.WarehouseID, &headerExpected,
			&a.LineID, &a.LineCode, &a.ItemID, &a.CustomerOrderID,
			&a.Quantity, &a.Refused, &a.Cancelled,
			&a.Awaited, &a.Received,
			&a.ExternalNumber, &lineExpected,
			&a.SupplierStatus, &a.SubstituteArticle, &a.RefusalReason); err != nil {
			return nil, fmt.Errorf("scan supplier allocation: %w", err)
		}
		if headerExpected != nil {
			d := types.DateOf(*headerExpected, time.UTC)
			a.HeaderExpected = &d
		}
		if lineExpected != nil {
			d := types.DateOf(*lineExpected, time.UTC)
			a.ExpectedDate = &d
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ReceiptTotalsBySupplierLine returns total received quantity per line code of a supplier order.
func ReceiptTotalsBySupplierLine(ctx context.Context, supplierOrderID id.ID) (map[int]types.Quantity, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT g.supplier_order_line, SUM(g.quantity)::bigint
		FROM doc_goods_receipts__goods g
		JOIN doc_goods_receipts r ON r.id = g.document_id
		WHERE r.posted = TRUE AND r.deletion_mark = FALSE
		  AND g.supplier_order_id = $1 AND g.supplier_order_line IS NOT NULL
		GROUP BY 1`, supplierOrderID)
	if err != nil {
		return nil, fmt.Errorf("load receipt totals by supplier line: %w", err)
	}
	defer rows.Close()
	out := make(map[int]types.Quantity)
	for rows.Next() {
		var code int
		var qty types.Quantity
		if err := rows.Scan(&code, &qty); err != nil {
			return nil, fmt.Errorf("scan supplier line receipt total: %w", err)
		}
		out[code] = qty
	}
	return out, rows.Err()
}

// BinStocks reads positive bin stock balances with automotive zone attributes
// for one organization, warehouse and item set.
func BinStocks(ctx context.Context, orgID, warehouseID id.ID, itemIDs []id.ID) (map[id.ID][]order_desk.BinStock, error) {
	out := make(map[id.ID][]order_desk.BinStock)
	if id.IsNil(orgID) || id.IsNil(warehouseID) || len(itemIDs) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT b.item_id, b.bin_id,
		       COALESCE(sb.code, ''), COALESCE(sb.name, ''),
		       COALESCE(ba.zone, ''), COALESCE(ba.rack, ''), COALESCE(ba.row, ''), COALESCE(ba.shelf, ''), COALESCE(ba.barcode, ''),
		       b.quantity
		FROM reg_bin_stock_balances b
		LEFT JOIN cat_storage_bins sb ON sb.id = b.bin_id
		LEFT JOIN cat_storage_bins__automotive ba ON ba.id = b.bin_id
		WHERE b.organization_id = $1 AND b.warehouse_id = $2 AND b.item_id = ANY($3) AND b.quantity > 0`,
		orgID, warehouseID, itemIDs)
	if err != nil {
		return nil, fmt.Errorf("load bin stocks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var itemID, rawBin id.ID
		var stock order_desk.BinStock
		if err := rows.Scan(&itemID, &rawBin, &stock.BinCode, &stock.BinName,
			&stock.Zone, &stock.Rack, &stock.Row, &stock.Shelf, &stock.Barcode,
			&stock.Quantity); err != nil {
			return nil, fmt.Errorf("scan bin stock: %w", err)
		}
		if !id.IsNil(rawBin) {
			binID := rawBin
			stock.BinID = &binID
		}
		out[itemID] = append(out[itemID], stock)
	}
	return out, rows.Err()
}

// BinInfo loads storage bin name and automotive zone for a set of bin IDs.
func BinInfo(ctx context.Context, binIDs []id.ID) (map[id.ID]order_desk.BinStock, error) {
	out := make(map[id.ID]order_desk.BinStock, len(binIDs))
	if len(binIDs) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT sb.id, sb.code, sb.name,
		       COALESCE(ba.zone, ''), COALESCE(ba.rack, ''), COALESCE(ba.row, ''), COALESCE(ba.shelf, ''), COALESCE(ba.barcode, '')
		FROM cat_storage_bins sb
		LEFT JOIN cat_storage_bins__automotive ba ON ba.id = sb.id
		WHERE sb.id = ANY($1)`, binIDs)
	if err != nil {
		return nil, fmt.Errorf("load bin info: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key id.ID
		var b order_desk.BinStock
		if err := rows.Scan(&key, &b.BinCode, &b.BinName, &b.Zone, &b.Rack, &b.Row, &b.Shelf, &b.Barcode); err != nil {
			return nil, fmt.Errorf("scan bin info: %w", err)
		}
		k := key
		b.BinID = &k
		out[key] = b
	}
	return out, rows.Err()
}

// ItemBarcodes returns the first active barcode per item for label printing.
func ItemBarcodes(ctx context.Context, itemIDs []id.ID) (map[id.ID]string, error) {
	out := make(map[id.ID]string, len(itemIDs))
	if len(itemIDs) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT DISTINCT ON (owner_id) owner_id, name
		FROM cat_item_barcodes
		WHERE deletion_mark = FALSE AND owner_id = ANY($1)
		ORDER BY owner_id, id`, itemIDs)
	if err != nil {
		return nil, fmt.Errorf("load item barcodes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var itemID id.ID
		var code string
		if err := rows.Scan(&itemID, &code); err != nil {
			return nil, fmt.Errorf("scan item barcode: %w", err)
		}
		out[itemID] = code
	}
	return out, rows.Err()
}

// ReceiptOrderLines loads lines of a posted goods receipt that arrive reserved for customer orders.
func ReceiptOrderLines(ctx context.Context, receiptID id.ID) ([]ReceiptOrderLine, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT r.id, r.number, r.warehouse_id,
		       COALESCE(r.organization_id, '00000000-0000-0000-0000-000000000000'::uuid),
		       g.customer_order_id, g.item_id, g.quantity, g.bin_id
		FROM doc_goods_receipts r
		JOIN doc_goods_receipts__goods g ON g.document_id = r.id
		WHERE r.id = $1 AND r.posted = TRUE AND r.deletion_mark = FALSE AND g.customer_order_id IS NOT NULL
		ORDER BY g.line_no`, receiptID)
	if err != nil {
		return nil, fmt.Errorf("load receipt order lines: %w", err)
	}
	defer rows.Close()
	out := make([]ReceiptOrderLine, 0, 8)
	for rows.Next() {
		var l ReceiptOrderLine
		if err := rows.Scan(&l.ReceiptID, &l.ReceiptNumber, &l.WarehouseID, &l.OrganizationID,
			&l.CustomerOrderID, &l.ItemID, &l.Quantity, &l.BinID); err != nil {
			return nil, fmt.Errorf("scan receipt order line: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// LatestEvents returns the latest status event for each (customer_order_id, order_line).
func LatestEvents(ctx context.Context, orderIDs []id.ID) (map[HistoryKey]order_line_statuses.Record, error) {
	out := make(map[HistoryKey]order_line_statuses.Record)
	if len(orderIDs) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT DISTINCT ON (customer_order_id, order_line)
		       period, customer_order_id, order_line, supplier_order_id, supplier_line,
		       status, external_number, expected_date, original_article, substitute_article,
		       item_id, refusal_reason, author_id
		FROM reg_order_line_statuses
		WHERE customer_order_id = ANY($1)
		ORDER BY customer_order_id, order_line, period DESC`, orderIDs)
	if err != nil {
		return nil, fmt.Errorf("load latest order line events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r order_line_statuses.Record
		if err := rows.Scan(&r.Period, &r.CustomerOrderID, &r.OrderLine, &r.SupplierOrderID, &r.SupplierLine,
			&r.Status, &r.ExternalNumber, &r.ExpectedDate, &r.OriginalArticle, &r.SubstituteArticle,
			&r.ItemID, &r.RefusalReason, &r.AuthorID); err != nil {
			return nil, fmt.Errorf("scan latest order line event: %w", err)
		}
		out[HistoryKey{OrderID: r.CustomerOrderID, OrderLine: r.OrderLine}] = r
	}
	return out, rows.Err()
}

// History returns chronological events (newest first) for one customer order and one or more line codes.
func History(ctx context.Context, orderID id.ID, orderLines []string) ([]order_line_statuses.Record, error) {
	if id.IsNil(orderID) || len(orderLines) == 0 {
		return nil, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT period, customer_order_id, order_line, supplier_order_id, supplier_line,
		       status, external_number, expected_date, original_article, substitute_article,
		       item_id, refusal_reason, author_id
		FROM reg_order_line_statuses
		WHERE customer_order_id = $1 AND order_line = ANY($2)
		ORDER BY period DESC`, orderID, orderLines)
	if err != nil {
		return nil, fmt.Errorf("load order line history: %w", err)
	}
	defer rows.Close()
	out := make([]order_line_statuses.Record, 0, 16)
	for rows.Next() {
		var r order_line_statuses.Record
		if err := rows.Scan(&r.Period, &r.CustomerOrderID, &r.OrderLine, &r.SupplierOrderID, &r.SupplierLine,
			&r.Status, &r.ExternalNumber, &r.ExpectedDate, &r.OriginalArticle, &r.SubstituteArticle,
			&r.ItemID, &r.RefusalReason, &r.AuthorID); err != nil {
			return nil, fmt.Errorf("scan order line history: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AppendEvent inserts a status event into reg_order_line_statuses, advancing
// Period by 1 microsecond if the exact timestamp already exists for that key.
func AppendEvent(ctx context.Context, rec order_line_statuses.Record) error {
	if rec.Period.IsZero() {
		rec.Period = time.Now().UTC()
	}
	rec.Period = rec.Period.UTC().Truncate(time.Microsecond)
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var latest *time.Time
	if err := q.QueryRow(ctx, `
		SELECT MAX(period) FROM reg_order_line_statuses
		WHERE customer_order_id = $1 AND order_line = $2`,
		rec.CustomerOrderID, rec.OrderLine).Scan(&latest); err != nil {
		return fmt.Errorf("read latest event timestamp: %w", err)
	}
	if latest != nil && !rec.Period.After(latest.UTC()) {
		rec.Period = latest.UTC().Add(time.Microsecond)
	}
	return order_line_statuses.Register.Set(ctx, rec)
}

// CustomerOrderLineCodes returns matching line codes for an item inside a customer order.
func CustomerOrderLineCodes(ctx context.Context, orderID, itemID id.ID) ([]int, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT code FROM doc_customer_orders__goods
		WHERE document_id = $1 AND item_id = $2
		ORDER BY line_no, code`, orderID, itemID)
	if err != nil {
		return nil, fmt.Errorf("read customer order line codes: %w", err)
	}
	defer rows.Close()
	var codes []int
	for rows.Next() {
		var code int
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("scan line code: %w", err)
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}

// FreeStock returns free warehouse stock (customer_order_id = nil) for the given items.
func FreeStock(ctx context.Context, orgID, warehouseID id.ID, itemIDs []id.ID) (map[id.ID]types.Quantity, error) {
	out := make(map[id.ID]types.Quantity, len(itemIDs))
	if id.IsNil(orgID) || id.IsNil(warehouseID) || len(itemIDs) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT item_id, SUM(quantity)::bigint
		FROM reg_stock_balances
		WHERE organization_id = $1 AND warehouse_id = $2 AND customer_order_id = $3 AND item_id = ANY($4) AND quantity > 0
		GROUP BY 1`, orgID, warehouseID, id.Nil(), itemIDs)
	if err != nil {
		return nil, fmt.Errorf("load free stock: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var itemID id.ID
		var qty types.Quantity
		if err := rows.Scan(&itemID, &qty); err != nil {
			return nil, fmt.Errorf("scan free stock: %w", err)
		}
		out[itemID] = qty
	}
	return out, rows.Err()
}

// EnsureZoneImport keeps the zone package used for SQL scans.
var _ binauto.Zone
