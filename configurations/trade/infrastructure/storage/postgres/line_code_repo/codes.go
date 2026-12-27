// Package line_code_repo gives the lines of orders their codes from the
// tenant's sequences.
package line_code_repo

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/line_codes"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Codes is a sequence, read in the transaction of the context.
type Codes string

// The sequences of the configuration.
const (
	CustomerOrders Codes = "customer_order_line_codes"
	SupplierOrders Codes = "supplier_order_line_codes"
	WorkOrders     Codes = "work_order_line_codes"
)

// Next takes the next n codes in one query; codes taken by a save that rolls
// back are not given again, which only leaves a gap.
func (c Codes) Next(ctx context.Context, n int) ([]int, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT nextval($2::text::regclass) FROM generate_series(1, $1)`, n, string(c))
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

var _ line_codes.Source = Codes("")
