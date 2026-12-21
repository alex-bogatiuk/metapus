// Package line_code_repo gives customer order lines their codes from the
// tenant's sequence.
package line_code_repo

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Codes reads the next codes in the transaction of the context.
type Codes struct{}

// NextLineCodes takes the next n codes in one query; codes taken by a save
// that rolls back are not given again, which only leaves a gap.
func (Codes) NextLineCodes(ctx context.Context, n int) ([]int, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT nextval('customer_order_line_codes') FROM generate_series(1, $1)`, n)
	if err != nil {
		return nil, fmt.Errorf("take order line codes: %w", err)
	}
	defer rows.Close()
	codes := make([]int, 0, n)
	for rows.Next() {
		var code int
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("take order line codes: %w", err)
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("take order line codes: %w", err)
	}
	return codes, nil
}

var _ customer_order.LineCodes = Codes{}
