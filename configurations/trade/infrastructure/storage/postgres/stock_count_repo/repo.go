// Package stock_count_repo reads stock counts and what documents entered on
// their basis have taken from them, in the transaction of the context.
package stock_count_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Repo implements stock_count.Counts. Its fields are the documents entered on
// the basis of a count; their table part goods has an item, a bin and a
// quantity.
type Repo struct{ WriteOffs, Surpluses entity.Definition }

// EnteredIn implements stock_count.Entered: drafts are in it too.
func (r Repo) EnteredIn(side stock_count.Side) stock_count.Entered {
	return func(ctx context.Context, count id.ID) (map[stock_count.Place]types.Quantity, error) {
		return r.taken(ctx, side, "NOT d.deletion_mark AND d.id <> $4", count, id.Nil())
	}
}

// Posted implements stock_count.Counts.
func (r Repo) Posted(ctx context.Context, side stock_count.Side, count, besides id.ID) (map[stock_count.Place]types.Quantity, error) {
	return r.taken(ctx, side, "d.posted AND d.id <> $4", count, besides)
}

func (r Repo) taken(ctx context.Context, side stock_count.Side, which string, count, besides id.ID) (map[stock_count.Place]types.Quantity, error) {
	def := r.WriteOffs
	if side == stock_count.Surplus {
		def = r.Surpluses
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, fmt.Sprintf(`
		SELECT l.item_id, COALESCE(l.characteristic_id, $3), COALESCE(l.series_id, $3), COALESCE(l.bin_id, $3), sum(l.quantity)::bigint
		FROM %s d JOIN %s l ON l.document_id = d.id
		WHERE d.basis_type = $1 AND d.basis_id = $2 AND %s
		GROUP BY 1, 2, 3, 4`, pgx.Identifier{def.Table}.Sanitize(), pgx.Identifier{def.Table + "__goods"}.Sanitize(), which),
		stock_count.Definition.Name, count, id.Nil(), besides)
	if err != nil {
		return nil, fmt.Errorf("read what %s took from a stock count: %w", def.Table, err)
	}
	defer rows.Close()
	taken := map[stock_count.Place]types.Quantity{}
	for rows.Next() {
		var place stock_count.Place
		var quantity types.Quantity
		if err := rows.Scan(&place.Item, &place.Characteristic, &place.Series, &place.Bin, &quantity); err != nil {
			return nil, fmt.Errorf("read what %s took from a stock count: %w", def.Table, err)
		}
		taken[place] = quantity
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read what %s took from a stock count: %w", def.Table, err)
	}
	return taken, nil
}

// Lock implements stock_count.Counts. The count's row is locked, so a change of
// the count waits too, and its header and lines are of one state.
func (Repo) Lock(ctx context.Context, count id.ID) (*stock_count.StockCount, error) {
	querier := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	stored := &stock_count.StockCount{}
	err := querier.QueryRow(ctx, `
		SELECT id, posted, organization_id, warehouse_id, by_bins, by_characteristics, by_series
		FROM doc_stock_counts WHERE id = $1 FOR NO KEY UPDATE`, count).
		Scan(&stored.ID, &stored.Posted, &stored.OrganizationID, &stored.WarehouseID,
			&stored.ByBins, &stored.ByCharacteristics, &stored.BySeries)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock stock count: %w", err)
	}
	rows, err := querier.Query(ctx, `
		SELECT item_id, characteristic_id, series_id, bin_id, book, actual
		FROM doc_stock_counts__goods WHERE document_id = $1 ORDER BY line_no`, count)
	if err != nil {
		return nil, fmt.Errorf("read lines of a stock count: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var line stock_count.GoodsLine
		if err := rows.Scan(&line.ItemID, &line.CharacteristicID, &line.SeriesID, &line.BinID, &line.Book, &line.Actual); err != nil {
			return nil, fmt.Errorf("read lines of a stock count: %w", err)
		}
		stored.Goods = append(stored.Goods, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read lines of a stock count: %w", err)
	}
	return stored, nil
}

var _ stock_count.Counts = Repo{}
