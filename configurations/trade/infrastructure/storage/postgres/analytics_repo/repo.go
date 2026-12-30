// Package analytics_repo implements PostgreSQL persistence checks for item
// characteristics, series/batches, serial-number uniqueness, option disable
// guards and batch origin tracking.
package analytics_repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_barcode"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	_serialLockNamespace int32 = 0x54525352 // "TRSR"
	_originLockNamespace int32 = 0x54524F52 // "TROR"
)

// CharacteristicWriter implements item_characteristic.Writer.
type CharacteristicWriter struct{}

func (CharacteristicWriter) Lock(ctx context.Context, key id.ID) (id.ID, error) {
	var owner id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT owner_id FROM cat_item_characteristics WHERE id = $1 FOR UPDATE`, key).Scan(&owner)
	if err != nil {
		return id.Nil(), fmt.Errorf("lock item characteristic: %w", err)
	}
	return owner, nil
}

func (CharacteristicWriter) Referenced(ctx context.Context, key id.ID) (bool, error) {
	var used bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM cat_item_series WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM cat_item_barcodes WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_customer_orders__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_supplier_orders__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_receipts__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_issues__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_sales_returns__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_purchase_returns__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_sales_corrections__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_purchase_corrections__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_retail_receipts__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_bin_transfers__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_transfers__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_counts__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_surpluses__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_write_offs__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_workshop_issues__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_workshop_returns__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__goods WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__materials WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM reg_stock_movements WHERE characteristic_id = $1)
		    OR EXISTS (SELECT 1 FROM reg_work_in_progress_movements WHERE characteristic_id = $1)`, key).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("check item characteristic references: %w", err)
	}
	return used, nil
}

var _ item_characteristic.Writer = CharacteristicWriter{}

// SeriesWriter implements item_series.Writer.
type SeriesWriter struct{}

func (SeriesWriter) Lock(ctx context.Context, key id.ID) (item_series.Stored, error) {
	var (
		st         item_series.Stored
		originType *string
		originID   *id.ID
	)
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT owner_id, characteristic_id, origin_document_type, origin_document_id
		FROM cat_item_series WHERE id = $1 FOR UPDATE`, key).Scan(&st.OwnerID, &st.CharacteristicID, &originType, &originID)
	if err != nil {
		return st, fmt.Errorf("lock item series: %w", err)
	}
	if originType != nil && originID != nil {
		st.OriginDocument = entity.NewTypedRef(*originType, *originID)
	}
	return st, nil
}

func (SeriesWriter) Referenced(ctx context.Context, key id.ID) (bool, error) {
	var used bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM doc_customer_orders__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_receipts__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_issues__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_sales_returns__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_purchase_returns__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_sales_corrections__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_purchase_corrections__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_retail_receipts__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_bin_transfers__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_transfers__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_counts__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_surpluses__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_write_offs__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_workshop_issues__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_workshop_returns__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__goods WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__materials WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM reg_stock_movements WHERE series_id = $1)
		    OR EXISTS (SELECT 1 FROM reg_work_in_progress_movements WHERE series_id = $1)`, key).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("check item series references: %w", err)
	}
	return used, nil
}

func (SeriesWriter) Characteristic(ctx context.Context, key id.ID) (item_series.CharacteristicInfo, bool, error) {
	var info item_series.CharacteristicInfo
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT owner_id, name, deletion_mark FROM cat_item_characteristics WHERE id = $1 FOR SHARE`, key).
		Scan(&info.OwnerID, &info.Name, &info.DeletionMark)
	if err == pgx.ErrNoRows {
		return info, false, nil
	}
	if err != nil {
		return info, false, fmt.Errorf("read characteristic for series: %w", err)
	}
	return info, true, nil
}

func (SeriesWriter) SerialExists(ctx context.Context, ownerID id.ID, name string, excludeID id.ID) (bool, error) {
	var exists bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM cat_item_series
			WHERE owner_id = $1
			  AND NOT deletion_mark
			  AND lower(btrim(name)) = lower(btrim($2))
			  AND id <> $3
		)`, ownerID, name, excludeID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check serial uniqueness: %w", err)
	}
	return exists, nil
}

var _ item_series.Writer = SeriesWriter{}

// BarcodeCharacteristicReader implements item_barcode.CharacteristicReader.
type BarcodeCharacteristicReader struct{}

func (BarcodeCharacteristicReader) Characteristics(ctx context.Context, ids []id.ID) (map[id.ID]id.ID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx,
		`SELECT id, owner_id FROM cat_item_characteristics WHERE id = ANY($1) ORDER BY id FOR SHARE`, ids)
	if err != nil {
		return nil, fmt.Errorf("read barcode characteristics: %w", err)
	}
	defer rows.Close()
	out := make(map[id.ID]id.ID, len(ids))
	for rows.Next() {
		var key, owner id.ID
		if err := rows.Scan(&key, &owner); err != nil {
			return nil, fmt.Errorf("scan barcode characteristic: %w", err)
		}
		out[key] = owner
	}
	return out, rows.Err()
}

var _ item_barcode.CharacteristicReader = BarcodeCharacteristicReader{}

// Reader implements analytics.Reader.
type Reader struct{}

func (Reader) Characteristics(ctx context.Context, ids []id.ID) (map[id.ID]analytics.Characteristic, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx,
		`SELECT id, owner_id, name, deletion_mark FROM cat_item_characteristics WHERE id = ANY($1) ORDER BY id FOR SHARE`, ids)
	if err != nil {
		return nil, fmt.Errorf("read item characteristics: %w", err)
	}
	defer rows.Close()
	out := make(map[id.ID]analytics.Characteristic, len(ids))
	for rows.Next() {
		var key id.ID
		var c analytics.Characteristic
		if err := rows.Scan(&key, &c.OwnerID, &c.Name, &c.DeletionMark); err != nil {
			return nil, fmt.Errorf("scan item characteristic: %w", err)
		}
		out[key] = c
	}
	return out, rows.Err()
}

func (Reader) Series(ctx context.Context, ids []id.ID) (map[id.ID]analytics.Series, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// FOR KEY SHARE blocks catalog re-own/delete (FOR UPDATE) while staying
	// compatible with SyncOrigin's non-key UPDATE (FOR NO KEY UPDATE), avoiding
	// lock-upgrade deadlocks when concurrent receipts touch the same series.
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx,
		`SELECT id, owner_id, characteristic_id, name, deletion_mark FROM cat_item_series WHERE id = ANY($1) ORDER BY id FOR KEY SHARE`, ids)
	if err != nil {
		return nil, fmt.Errorf("read item series: %w", err)
	}
	defer rows.Close()
	out := make(map[id.ID]analytics.Series, len(ids))
	for rows.Next() {
		var key id.ID
		var s analytics.Series
		if err := rows.Scan(&key, &s.OwnerID, &s.CharacteristicID, &s.Name, &s.DeletionMark); err != nil {
			return nil, fmt.Errorf("scan item series: %w", err)
		}
		out[key] = s
	}
	return out, rows.Err()
}

// SerialHoldings serializes concurrent postings of the same unique serial
// number via per-series advisory transaction locks and sums its physical
// quantity across stock and work_in_progress.
func (Reader) SerialHoldings(ctx context.Context, seriesIDs []id.ID) (map[id.ID]analytics.SerialHolding, error) {
	if len(seriesIDs) == 0 {
		return nil, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
		SELECT s.id, s.name, i.name
		FROM cat_item_series s
		JOIN cat_items i ON i.id = s.owner_id
		WHERE s.id = ANY($1) AND i.serial_numbers = TRUE
		ORDER BY s.id`, seriesIDs)
	if err != nil {
		return nil, fmt.Errorf("identify serial-tracked series: %w", err)
	}
	type meta struct {
		id         id.ID
		seriesName string
		itemName   string
	}
	var tracked []meta
	for rows.Next() {
		var m meta
		if err := rows.Scan(&m.id, &m.seriesName, &m.itemName); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan serial-tracked series: %w", err)
		}
		tracked = append(tracked, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(tracked) == 0 {
		return nil, nil
	}

	// Acquire transaction-scoped advisory locks in deterministic sorted ID order
	// so two concurrent receipts of the same serial into different warehouses
	// cannot both observe balance <= 1.
	trackedIDs := make([]id.ID, len(tracked))
	out := make(map[id.ID]analytics.SerialHolding, len(tracked))
	for i, m := range tracked {
		trackedIDs[i] = m.id
		out[m.id] = analytics.SerialHolding{SeriesName: m.seriesName, ItemName: m.itemName}
		if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, _serialLockNamespace, m.id.String()); err != nil {
			return nil, fmt.Errorf("lock serial number balance: %w", err)
		}
	}

	balRows, err := q.Query(ctx, `
		SELECT series_id, COALESCE(SUM(qty), 0)::bigint
		FROM (
			SELECT series_id, quantity AS qty FROM reg_stock_balances WHERE series_id = ANY($1) AND quantity <> 0
			UNION ALL
			SELECT series_id, quantity AS qty FROM reg_work_in_progress_balances WHERE series_id = ANY($1) AND quantity <> 0
		) t
		GROUP BY series_id`, trackedIDs)
	if err != nil {
		return nil, fmt.Errorf("sum serial holdings: %w", err)
	}
	defer balRows.Close()
	for balRows.Next() {
		var sid id.ID
		var total types.Quantity
		if err := balRows.Scan(&sid, &total); err != nil {
			return nil, fmt.Errorf("scan serial holding: %w", err)
		}
		h := out[sid]
		h.Total = total
		out[sid] = h
	}
	return out, balRows.Err()
}

var _ analytics.Reader = Reader{}

// StoredIn returns a Stored loader for one document goods table part.
func StoredIn(table string, hasChar, hasSeries bool) analytics.Stored {
	quotedTable := pgx.Identifier{table}.Sanitize()
	return func(ctx context.Context, docID id.ID) (analytics.StoredSet, error) {
		set := analytics.StoredSet{
			Characteristics: make(map[id.ID]bool),
			Series:          make(map[id.ID]bool),
		}
		if id.IsNil(docID) || (!hasChar && !hasSeries) {
			return set, nil
		}
		q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
		if hasChar {
			rows, err := q.Query(ctx, fmt.Sprintf(
				`SELECT DISTINCT characteristic_id FROM %s WHERE document_id = $1 AND characteristic_id IS NOT NULL`, quotedTable), docID)
			if err != nil {
				return set, fmt.Errorf("read stored characteristics from %s: %w", table, err)
			}
			for rows.Next() {
				var key id.ID
				if err := rows.Scan(&key); err != nil {
					rows.Close()
					return set, err
				}
				set.Characteristics[key] = true
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return set, err
			}
		}
		if hasSeries {
			rows, err := q.Query(ctx, fmt.Sprintf(
				`SELECT DISTINCT series_id FROM %s WHERE document_id = $1 AND series_id IS NOT NULL`, quotedTable), docID)
			if err != nil {
				return set, fmt.Errorf("read stored series from %s: %w", table, err)
			}
			for rows.Next() {
				var key id.ID
				if err := rows.Scan(&key); err != nil {
					rows.Close()
					return set, err
				}
				set.Series[key] = true
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return set, err
			}
		}
		return set, nil
	}
}

// StoredInTables combines StoredIn across multiple table parts of the same
// document (e.g. work_order goods + materials).
func StoredInTables(tables ...string) analytics.Stored {
	return func(ctx context.Context, docID id.ID) (analytics.StoredSet, error) {
		combined := analytics.StoredSet{
			Characteristics: make(map[id.ID]bool),
			Series:          make(map[id.ID]bool),
		}
		for _, tbl := range tables {
			part, err := StoredIn(tbl, true, true)(ctx, docID)
			if err != nil {
				return combined, err
			}
			for k := range part.Characteristics {
				combined.Characteristics[k] = true
			}
			for k := range part.Series {
				combined.Series[k] = true
			}
		}
		return combined, nil
	}
}

// OccupiedCharacteristics lists items with non-zero balances under a characteristic
// across stock, bin_stock, work_in_progress, customer_orders and supplier_orders.
func OccupiedCharacteristics(ctx context.Context, limit int) ([]analytics.OccupiedItem, error) {
	nilID := id.Nil()
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		WITH active AS (
			SELECT item_id, 'склад' AS reason FROM reg_stock_balances WHERE characteristic_id <> $1 AND quantity <> 0
			UNION
			SELECT item_id, 'ячейки' AS reason FROM reg_bin_stock_balances WHERE characteristic_id <> $1 AND quantity <> 0
			UNION
			SELECT item_id, 'цех' AS reason FROM reg_work_in_progress_balances WHERE characteristic_id <> $1 AND quantity <> 0
			UNION
			SELECT item_id, 'заказы покупателей' AS reason FROM reg_customer_orders_balances WHERE characteristic_id <> $1 AND quantity <> 0
			UNION
			SELECT item_id, 'заказы поставщикам' AS reason FROM reg_supplier_orders_balances WHERE characteristic_id <> $1 AND quantity <> 0
		)
		SELECT i.name, string_agg(a.reason, ', ' ORDER BY a.reason)
		FROM active a
		JOIN cat_items i ON i.id = a.item_id
		GROUP BY i.id, i.name
		ORDER BY i.name, i.id
		LIMIT $2`, nilID, limit)
	if err != nil {
		return nil, fmt.Errorf("read occupied characteristics: %w", err)
	}
	defer rows.Close()
	out := make([]analytics.OccupiedItem, 0, limit)
	for rows.Next() {
		var o analytics.OccupiedItem
		if err := rows.Scan(&o.ItemName, &o.Reason); err != nil {
			return nil, fmt.Errorf("scan occupied characteristic: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// OccupiedSeries lists items with non-zero balances under a series across
// stock (free + reserves), bin_stock and work_in_progress.
func OccupiedSeries(ctx context.Context, limit int) ([]analytics.OccupiedItem, error) {
	nilID := id.Nil()
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		WITH active AS (
			SELECT item_id, 'склад' AS reason FROM reg_stock_balances WHERE series_id <> $1 AND quantity <> 0
			UNION
			SELECT item_id, 'ячейки' AS reason FROM reg_bin_stock_balances WHERE series_id <> $1 AND quantity <> 0
			UNION
			SELECT item_id, 'цех' AS reason FROM reg_work_in_progress_balances WHERE series_id <> $1 AND quantity <> 0
		)
		SELECT i.name, string_agg(a.reason, ', ' ORDER BY a.reason)
		FROM active a
		JOIN cat_items i ON i.id = a.item_id
		GROUP BY i.id, i.name
		ORDER BY i.name, i.id
		LIMIT $2`, nilID, limit)
	if err != nil {
		return nil, fmt.Errorf("read occupied series: %w", err)
	}
	defer rows.Close()
	out := make([]analytics.OccupiedItem, 0, limit)
	for rows.Next() {
		var o analytics.OccupiedItem
		if err := rows.Scan(&o.ItemName, &o.Reason); err != nil {
			return nil, fmt.Errorf("scan occupied series: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// OriginUpdater implements analytics.OriginUpdater.
type OriginUpdater struct{}

// SyncOrigin recomputes origin_document for each series from its earliest posted
// GoodsReceipt or StockSurplus document (or clears it if none remain).
func (OriginUpdater) SyncOrigin(ctx context.Context, seriesIDs []id.ID) error {
	if len(seriesIDs) == 0 {
		return nil
	}
	sorted := slices.Clone(seriesIDs)
	slices.SortFunc(sorted, func(a, b id.ID) int { return strings.Compare(a.String(), b.String()) })
	sorted = slices.Compact(sorted)

	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	// Serialize origin recomputation per series via advisory locks in sorted ID
	// order; the UPDATE only touches non-key columns (FOR NO KEY UPDATE) and
	// never conflicts with Reader.Series's FOR KEY SHARE.
	for _, sid := range sorted {
		if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, _originLockNamespace, sid.String()); err != nil {
			return fmt.Errorf("lock item series for origin sync: %w", err)
		}
	}
	_, err := q.Exec(ctx, `
		WITH candidates AS (
			SELECT g.series_id, 'GoodsReceipt'::text AS doc_type, d.id AS doc_id, d.date
			FROM doc_goods_receipts__goods g
			JOIN doc_goods_receipts d ON d.id = g.document_id
			WHERE g.series_id = ANY($1) AND d.posted = TRUE AND NOT d.deletion_mark
			UNION ALL
			SELECT g.series_id, 'StockSurplus'::text AS doc_type, d.id AS doc_id, d.date
			FROM doc_stock_surpluses__goods g
			JOIN doc_stock_surpluses d ON d.id = g.document_id
			WHERE g.series_id = ANY($1) AND d.posted = TRUE AND NOT d.deletion_mark
		),
		earliest AS (
			SELECT DISTINCT ON (series_id) series_id, doc_type, doc_id
			FROM candidates
			ORDER BY series_id, date ASC, doc_id ASC
		)
		UPDATE cat_item_series s
		SET origin_document_type = e.doc_type,
		    origin_document_id   = e.doc_id
		FROM unnest($1::uuid[]) AS target(id)
		LEFT JOIN earliest e ON e.series_id = target.id
		WHERE s.id = target.id
		  AND (s.origin_document_type IS DISTINCT FROM e.doc_type OR s.origin_document_id IS DISTINCT FROM e.doc_id)`,
		sorted)
	if err != nil {
		return fmt.Errorf("sync series origin documents: %w", err)
	}
	return nil
}

var _ analytics.OriginUpdater = OriginUpdater{}
