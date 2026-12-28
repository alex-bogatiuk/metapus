// Package label_repo reads what goods receipts brought, for printing labels.
package label_repo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Receipt is a goods receipt the labels are filled from.
type Receipt struct {
	ID     id.ID
	Number string
	Posted bool
}

// Receipts reads the receipts by date.
func Receipts(ctx context.Context, receipts []id.ID) ([]Receipt, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, number, posted FROM doc_goods_receipts WHERE id = ANY($1) ORDER BY date, number, id`, receipts)
	if err != nil {
		return nil, fmt.Errorf("read goods receipts: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Receipt])
	if err != nil {
		return nil, fmt.Errorf("read goods receipts: %w", err)
	}
	return found, nil
}

// Goods is an item and the number of whole labels its accepted quantity takes.
type Goods struct {
	ItemID id.ID
	Labels int
}

// Accepted sums the lines of the receipts by item, in the order of the lines.
func Accepted(ctx context.Context, receipts []id.ID) ([]Goods, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT item_id, ceil(sum(quantity)::numeric / $2)::bigint
		FROM (
			SELECT l.item_id, l.quantity, row_number() OVER (ORDER BY d.date, d.id, l.line_no) AS place
			FROM doc_goods_receipts__goods l
			JOIN doc_goods_receipts d ON d.id = l.document_id
			WHERE d.id = ANY($1)
		) lines
		GROUP BY item_id HAVING sum(quantity) > 0
		ORDER BY min(place)`, receipts, types.QuantityScale)
	if err != nil {
		return nil, fmt.Errorf("sum accepted goods: %w", err)
	}
	goods, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Goods])
	if err != nil {
		return nil, fmt.Errorf("sum accepted goods: %w", err)
	}
	return goods, nil
}
