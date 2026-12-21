// Package goods_issue_repo reads what the goods issue pick needs of an issue
// as it is stored.
package goods_issue_repo

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// StoredLines reads in the transaction of the context.
type StoredLines struct{}

// LineIDs are the IDs of the issue's stored goods lines.
func (StoredLines) LineIDs(ctx context.Context, issue id.ID) (map[id.ID]bool, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT line_id FROM doc_goods_issues__goods WHERE document_id = $1`, issue)
	if err != nil {
		return nil, fmt.Errorf("read the stored goods issue lines: %w", err)
	}
	defer rows.Close()
	lines := map[id.ID]bool{}
	for rows.Next() {
		var line id.ID
		if err := rows.Scan(&line); err != nil {
			return nil, fmt.Errorf("read the stored goods issue lines: %w", err)
		}
		lines[line] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the stored goods issue lines: %w", err)
	}
	return lines, nil
}

var _ goods_issue.StoredLines = StoredLines{}
