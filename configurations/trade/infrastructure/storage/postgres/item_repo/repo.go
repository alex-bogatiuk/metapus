// Package item_repo reads the item classification used in trade documents.
package item_repo

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader locks items in ID order for a document write. A read-only
// preview uses the transaction snapshot without holding row locks.
type Reader struct {
	ReadOnly bool
}

func (r Reader) Items(ctx context.Context, ids []id.ID) (map[id.ID]item.Classification, error) {
	query := `SELECT id, kind, unit, time_norm, hourly
		FROM cat_items WHERE id = ANY($1) AND NOT is_folder`
	if !r.ReadOnly {
		query += " ORDER BY id FOR SHARE"
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, ids)
	if err != nil {
		return nil, fmt.Errorf("read item classification: %w", err)
	}
	defer rows.Close()
	result := make(map[id.ID]item.Classification, len(ids))
	for rows.Next() {
		var key id.ID
		var c item.Classification
		if err := rows.Scan(&key, &c.Kind, &c.Unit, &c.TimeNorm, &c.Hourly); err != nil {
			return nil, fmt.Errorf("scan item classification: %w", err)
		}
		result[key] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read item classification: %w", err)
	}
	return result, nil
}

var _ item.Reader = Reader{}

// Writer takes an exclusive row lock before checking the referencing lines.
// A concurrent document either committed before this check or will see the
// new classification when acquiring its share lock.
type Writer struct{}

func (Writer) Lock(ctx context.Context, key id.ID) (item.Classification, error) {
	var c item.Classification
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT kind, unit, time_norm, hourly FROM cat_items WHERE id = $1 FOR UPDATE`, key).Scan(&c.Kind, &c.Unit, &c.TimeNorm, &c.Hourly)
	if err != nil {
		return c, fmt.Errorf("lock item classification: %w", err)
	}
	return c, nil
}

// Referenced includes drafts: they can later be posted without being edited.
func (Writer) Referenced(ctx context.Context, key id.ID) (bool, error) {
	var used bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM doc_customer_orders__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_supplier_orders__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_receipts__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_issues__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_bin_transfers__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_transfers__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_counts__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_surpluses__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_stock_write_offs__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__works WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__goods WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__materials WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM reg_supplier_prices WHERE item_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_price_settings__prices WHERE item_id = $1)`, key).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("check item references: %w", err)
	}
	return used, nil
}

var _ item.Writer = Writer{}
