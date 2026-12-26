// Package stock_count_repo reads what documents entered on the basis of a
// stock count have taken from it, in the transaction of the context.
package stock_count_repo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// EnteredIn implements stock_count.Entered for the documents of def, whose
// table part goods has an item, a bin and a quantity.
func EnteredIn(def entity.Definition) stock_count.Entered {
	query := fmt.Sprintf(`
		SELECT l.item_id, COALESCE(l.bin_id, $3), sum(l.quantity)::bigint
		FROM %s d JOIN %s l ON l.document_id = d.id
		WHERE d.basis_type = $1 AND d.basis_id = $2 AND NOT d.deletion_mark
		GROUP BY 1, 2`, pgx.Identifier{def.Table}.Sanitize(), pgx.Identifier{def.Table + "__goods"}.Sanitize())
	return func(ctx context.Context, count id.ID) (map[stock_count.Place]types.Quantity, error) {
		rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, stock_count.Definition.Name, count, id.Nil())
		if err != nil {
			return nil, fmt.Errorf("read what %s took from a stock count: %w", def.Table, err)
		}
		defer rows.Close()
		entered := map[stock_count.Place]types.Quantity{}
		for rows.Next() {
			var place stock_count.Place
			var quantity types.Quantity
			if err := rows.Scan(&place.Item, &place.Bin, &quantity); err != nil {
				return nil, fmt.Errorf("read what %s took from a stock count: %w", def.Table, err)
			}
			entered[place] = quantity
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read what %s took from a stock count: %w", def.Table, err)
		}
		return entered, nil
	}
}
