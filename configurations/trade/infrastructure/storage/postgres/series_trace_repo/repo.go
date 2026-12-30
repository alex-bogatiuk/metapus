// Package series_trace_repo reads batch/lot traceability and available stock
// slices from PostgreSQL in the transaction of the context.
package series_trace_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/series_trace"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Reader implements series_trace.Reader.
type Reader struct{}

func (Reader) SeriesMeta(ctx context.Context, seriesID id.ID) (*series_trace.RawSeries, error) {
	var (
		out      series_trace.RawSeries
		prodDate *time.Time
		expDate  *time.Time
	)
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT s.id, s.code, s.name, s.batch_number, s.owner_id, s.characteristic_id,
		       s.production_date, s.expiry_date, i.serial_numbers,
		       s.origin_document_type, s.origin_document_id
		FROM cat_item_series s
		JOIN cat_items i ON i.id = s.owner_id
		WHERE s.id = $1`, seriesID).Scan(
		&out.ID, &out.Code, &out.Name, &out.BatchNumber, &out.ItemID, &out.CharacteristicID,
		&prodDate, &expDate, &out.SerialNumber, &out.OriginType, &out.OriginID,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read series metadata: %w", err)
	}
	out.ProductionDate = toDatePtr(prodDate)
	out.ExpiryDate = toDatePtr(expDate)
	return &out, nil
}

func (Reader) SeriesMetaBatch(ctx context.Context, ids []id.ID) (map[id.ID]series_trace.RawSeries, error) {
	out := make(map[id.ID]series_trace.RawSeries, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT s.id, s.code, s.name, s.batch_number, s.owner_id, s.characteristic_id,
		       s.production_date, s.expiry_date, i.serial_numbers,
		       s.origin_document_type, s.origin_document_id
		FROM cat_item_series s
		JOIN cat_items i ON i.id = s.owner_id
		WHERE s.id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("read series metadata batch: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			r        series_trace.RawSeries
			prodDate *time.Time
			expDate  *time.Time
		)
		if err := rows.Scan(
			&r.ID, &r.Code, &r.Name, &r.BatchNumber, &r.ItemID, &r.CharacteristicID,
			&prodDate, &expDate, &r.SerialNumber, &r.OriginType, &r.OriginID,
		); err != nil {
			return nil, fmt.Errorf("scan series metadata: %w", err)
		}
		r.ProductionDate = toDatePtr(prodDate)
		r.ExpiryDate = toDatePtr(expDate)
		out[r.ID] = r
	}
	return out, rows.Err()
}

func (Reader) SeriesStockBalances(ctx context.Context, seriesID id.ID, scope series_trace.OrgScope) ([]series_trace.RawStockBalance, error) {
	if !scope.Unrestricted && len(scope.OrgIDs) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT organization_id, warehouse_id, characteristic_id, series_id, customer_order_id, quantity
		FROM reg_stock_balances
		WHERE series_id = $1 AND quantity <> 0
		  AND ($2::boolean OR organization_id = ANY($3::uuid[]))
		ORDER BY organization_id, warehouse_id, customer_order_id`,
		seriesID, scope.Unrestricted, scope.OrgIDs)
	if err != nil {
		return nil, fmt.Errorf("read series stock balances: %w", err)
	}
	defer rows.Close()
	var out []series_trace.RawStockBalance
	for rows.Next() {
		var r series_trace.RawStockBalance
		if err := rows.Scan(&r.OrganizationID, &r.WarehouseID, &r.CharacteristicID, &r.SeriesID, &r.CustomerOrderID, &r.Quantity); err != nil {
			return nil, fmt.Errorf("scan series stock balance: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (Reader) SeriesBinBalances(ctx context.Context, seriesID id.ID, scope series_trace.OrgScope) ([]series_trace.RawBinBalance, error) {
	if !scope.Unrestricted && len(scope.OrgIDs) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT organization_id, warehouse_id, characteristic_id, series_id, bin_id, quantity
		FROM reg_bin_stock_balances
		WHERE series_id = $1 AND quantity <> 0
		  AND ($2::boolean OR organization_id = ANY($3::uuid[]))
		ORDER BY organization_id, warehouse_id, bin_id`,
		seriesID, scope.Unrestricted, scope.OrgIDs)
	if err != nil {
		return nil, fmt.Errorf("read series bin balances: %w", err)
	}
	defer rows.Close()
	var out []series_trace.RawBinBalance
	for rows.Next() {
		var r series_trace.RawBinBalance
		if err := rows.Scan(&r.OrganizationID, &r.WarehouseID, &r.CharacteristicID, &r.SeriesID, &r.BinID, &r.Quantity); err != nil {
			return nil, fmt.Errorf("scan series bin balance: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (Reader) SeriesWorkshopBalances(ctx context.Context, seriesID id.ID, scope series_trace.OrgScope) ([]series_trace.RawWorkshopBalance, error) {
	if !scope.Unrestricted && len(scope.OrgIDs) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT organization_id, work_order_id, line_code, warehouse_id, SUM(quantity)::bigint
		FROM reg_work_in_progress_balances
		WHERE series_id = $1 AND quantity <> 0
		  AND ($2::boolean OR organization_id = ANY($3::uuid[]))
		GROUP BY organization_id, work_order_id, line_code, warehouse_id
		HAVING SUM(quantity) <> 0
		ORDER BY organization_id, work_order_id, line_code, warehouse_id`,
		seriesID, scope.Unrestricted, scope.OrgIDs)
	if err != nil {
		return nil, fmt.Errorf("read series workshop balances: %w", err)
	}
	defer rows.Close()
	var out []series_trace.RawWorkshopBalance
	for rows.Next() {
		var r series_trace.RawWorkshopBalance
		if err := rows.Scan(&r.OrganizationID, &r.WorkOrderID, &r.LineCode, &r.WarehouseID, &r.Quantity); err != nil {
			return nil, fmt.Errorf("scan series workshop balance: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (Reader) SeriesMovements(ctx context.Context, seriesID id.ID, scope series_trace.OrgScope, includeWorkshop bool) ([]series_trace.RawMovement, error) {
	if !scope.Unrestricted && len(scope.OrgIDs) == 0 {
		return nil, nil
	}
	nilID := id.Nil()
	query := `
		SELECT period, line_id, 'stock'::text AS register, record_type, recorder_type, recorder_id,
		       organization_id, warehouse_id, customer_order_id, $4::uuid AS work_order_id, ''::text AS line_code, quantity
		FROM reg_stock_movements
		WHERE series_id = $1
		  AND ($2::boolean OR organization_id = ANY($3::uuid[]))`
	if includeWorkshop {
		query += `
		UNION ALL
		SELECT period, line_id, 'work_in_progress'::text AS register, record_type, recorder_type, recorder_id,
		       organization_id, warehouse_id, customer_order_id, work_order_id, line_code, quantity
		FROM reg_work_in_progress_movements
		WHERE series_id = $1
		  AND ($2::boolean OR organization_id = ANY($3::uuid[]))`
	}
	query += ` ORDER BY period ASC, register ASC, line_id ASC`
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, seriesID, scope.Unrestricted, scope.OrgIDs, nilID)
	if err != nil {
		return nil, fmt.Errorf("read series movements: %w", err)
	}
	defer rows.Close()
	var out []series_trace.RawMovement
	for rows.Next() {
		var m series_trace.RawMovement
		if err := rows.Scan(
			&m.Period, &m.LineID, &m.Register, &m.RecordType, &m.RecorderType, &m.RecorderID,
			&m.OrganizationID, &m.WarehouseID, &m.CustomerOrderID, &m.WorkOrderID, &m.LineCode, &m.Quantity,
		); err != nil {
			return nil, fmt.Errorf("scan series movement: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (Reader) DocumentBatches(ctx context.Context, docID id.ID, scope series_trace.OrgScope, includeWorkshop bool) ([]series_trace.RawDocumentBatch, error) {
	if !scope.Unrestricted && len(scope.OrgIDs) == 0 {
		return nil, nil
	}
	nilID := id.Nil()
	wipUnion := ""
	wipBal := "0::bigint AS rem_wip"
	wipJoin := ""
	if includeWorkshop {
		wipUnion = `
			UNION ALL
			SELECT series_id, SUM(CASE WHEN record_type = 'receipt' THEN quantity ELSE -quantity END) AS qty
			FROM reg_work_in_progress_movements
			WHERE recorder_id = $1 AND series_id <> $4
			  AND ($2::boolean OR organization_id = ANY($3::uuid[]))
			GROUP BY series_id`
		wipBal = "COALESCE(wb.qty, 0)::bigint AS rem_wip"
		wipJoin = `
			LEFT JOIN (
				SELECT series_id, SUM(quantity) AS qty FROM reg_work_in_progress_balances
				WHERE quantity <> 0 AND ($2::boolean OR organization_id = ANY($3::uuid[]))
				GROUP BY series_id
			) wb ON wb.series_id = s.id`
	}
	query := fmt.Sprintf(`
		WITH touched AS (
			SELECT series_id, SUM(qty)::bigint AS moved_qty
			FROM (
				SELECT series_id, SUM(CASE WHEN record_type = 'receipt' THEN quantity ELSE -quantity END) AS qty
				FROM reg_stock_movements
				WHERE recorder_id = $1 AND series_id <> $4
				  AND ($2::boolean OR organization_id = ANY($3::uuid[]))
				GROUP BY series_id
				%s
			) t
			GROUP BY series_id
		)
		SELECT s.id, s.code, s.name, s.batch_number, s.owner_id, s.characteristic_id,
		       s.production_date, s.expiry_date, i.serial_numbers,
		       s.origin_document_type, s.origin_document_id,
		       touched.moved_qty,
		       COALESCE(sb.qty, 0)::bigint AS rem_stock,
		       %s
		FROM touched
		JOIN cat_item_series s ON s.id = touched.series_id
		JOIN cat_items i ON i.id = s.owner_id
		LEFT JOIN (
			SELECT series_id, SUM(quantity) AS qty FROM reg_stock_balances
			WHERE quantity <> 0 AND ($2::boolean OR organization_id = ANY($3::uuid[]))
			GROUP BY series_id
		) sb ON sb.series_id = s.id
		%s
		ORDER BY s.name, s.id`, wipUnion, wipBal, wipJoin)

	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, docID, scope.Unrestricted, scope.OrgIDs, nilID)
	if err != nil {
		return nil, fmt.Errorf("read document batches: %w", err)
	}
	defer rows.Close()
	var out []series_trace.RawDocumentBatch
	for rows.Next() {
		var (
			b        series_trace.RawDocumentBatch
			prodDate *time.Time
			expDate  *time.Time
		)
		if err := rows.Scan(
			&b.Series.ID, &b.Series.Code, &b.Series.Name, &b.Series.BatchNumber, &b.Series.ItemID, &b.Series.CharacteristicID,
			&prodDate, &expDate, &b.Series.SerialNumber, &b.Series.OriginType, &b.Series.OriginID,
			&b.MovedQty, &b.RemainingStock, &b.RemainingWorkshop,
		); err != nil {
			return nil, fmt.Errorf("scan document batch: %w", err)
		}
		b.Series.ProductionDate = toDatePtr(prodDate)
		b.Series.ExpiryDate = toDatePtr(expDate)
		out = append(out, b)
	}
	return out, rows.Err()
}

func (Reader) ItemFlags(ctx context.Context, itemID id.ID) (series_trace.RawItemFlags, error) {
	var f series_trace.RawItemFlags
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT use_characteristics, use_series, serial_numbers FROM cat_items WHERE id = $1`, itemID).
		Scan(&f.UseCharacteristics, &f.UseSeries, &f.SerialNumbers)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("read item tracking flags: %w", err)
	}
	return f, nil
}

func (Reader) AvailableStock(ctx context.Context, orgID, warehouseID, itemID id.ID, customerOrderID *id.ID) ([]series_trace.RawStockBalance, error) {
	nilID := id.Nil()
	orderID := nilID
	if customerOrderID != nil {
		orderID = *customerOrderID
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT organization_id, warehouse_id, characteristic_id, series_id, customer_order_id, quantity
		FROM reg_stock_balances
		WHERE organization_id = $1 AND warehouse_id = $2 AND item_id = $3 AND quantity > 0
		  AND (customer_order_id = $4 OR ($5 <> $4 AND customer_order_id = $5))`,
		orgID, warehouseID, itemID, nilID, orderID)
	if err != nil {
		return nil, fmt.Errorf("read available stock: %w", err)
	}
	defer rows.Close()
	var out []series_trace.RawStockBalance
	for rows.Next() {
		var r series_trace.RawStockBalance
		if err := rows.Scan(&r.OrganizationID, &r.WarehouseID, &r.CharacteristicID, &r.SeriesID, &r.CustomerOrderID, &r.Quantity); err != nil {
			return nil, fmt.Errorf("scan available stock: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (Reader) AvailableBinStock(ctx context.Context, orgID, warehouseID, itemID id.ID) ([]series_trace.RawBinBalance, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT organization_id, warehouse_id, characteristic_id, series_id, bin_id, quantity
		FROM reg_bin_stock_balances
		WHERE organization_id = $1 AND warehouse_id = $2 AND item_id = $3 AND quantity > 0`,
		orgID, warehouseID, itemID)
	if err != nil {
		return nil, fmt.Errorf("read available bin stock: %w", err)
	}
	defer rows.Close()
	var out []series_trace.RawBinBalance
	for rows.Next() {
		var r series_trace.RawBinBalance
		if err := rows.Scan(&r.OrganizationID, &r.WarehouseID, &r.CharacteristicID, &r.SeriesID, &r.BinID, &r.Quantity); err != nil {
			return nil, fmt.Errorf("scan available bin stock: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func toDatePtr(t *time.Time) *types.Date {
	if t == nil {
		return nil
	}
	d := types.DateOf(*t, time.UTC)
	return &d
}

var _ series_trace.Reader = Reader{}
