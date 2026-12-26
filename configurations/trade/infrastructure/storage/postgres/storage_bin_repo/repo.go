// Package storage_bin_repo reads what the checks of storage bins need, in the
// transaction of the context.
package storage_bin_repo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader implements bins.Reader.
type Reader struct{}

// Bins locks the bins FOR SHARE in the order of their IDs: a change of their
// warehouse waits for the document, and the document sees a committed one.
func (Reader) Bins(ctx context.Context, wanted []id.ID) (map[id.ID]bins.Bin, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, owner_id, name, deletion_mark FROM cat_storage_bins WHERE id = ANY($1) ORDER BY id FOR SHARE`, wanted)
	if err != nil {
		return nil, fmt.Errorf("read storage bins: %w", err)
	}
	defer rows.Close()
	found := make(map[id.ID]bins.Bin, len(wanted))
	for rows.Next() {
		var key id.ID
		var bin bins.Bin
		if err := rows.Scan(&key, &bin.Warehouse, &bin.Name, &bin.DeletionMark); err != nil {
			return nil, fmt.Errorf("read storage bins: %w", err)
		}
		found[key] = bin
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read storage bins: %w", err)
	}
	return found, nil
}

// StoredIn reads the bins the stored lines of a document name in columns of
// its table part.
func StoredIn(table string, columns ...string) bins.Stored {
	selects := make([]string, len(columns))
	for i, column := range columns {
		selects[i] = fmt.Sprintf("SELECT %[2]s FROM %[1]s WHERE document_id = $1 AND %[2]s IS NOT NULL",
			pgx.Identifier{table}.Sanitize(), pgx.Identifier{column}.Sanitize())
	}
	query := strings.Join(selects, " UNION ")
	return func(ctx context.Context, document id.ID) (map[id.ID]bool, error) {
		rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, document)
		if err != nil {
			return nil, fmt.Errorf("read the stored bins of %s: %w", table, err)
		}
		found, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
		if err != nil {
			return nil, fmt.Errorf("read the stored bins of %s: %w", table, err)
		}
		stored := make(map[id.ID]bool, len(found))
		for _, bin := range found {
			stored[bin] = true
		}
		return stored, nil
	}
}

// OccupiedWarehouses implements bins.Occupied.
func OccupiedWarehouses(ctx context.Context, limit int) ([]string, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT w.name FROM cat_warehouses w
		WHERE EXISTS (SELECT 1 FROM reg_bin_stock_balances b WHERE b.warehouse_id = w.id AND b.bin_id <> $1 AND b.quantity <> 0)
		ORDER BY w.name, w.id LIMIT $2`, id.Nil(), limit)
	if err != nil {
		return nil, fmt.Errorf("read warehouses with goods in bins: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read warehouses with goods in bins: %w", err)
	}
	return names, nil
}

// Writer implements storage_bin.Writer.
type Writer struct{}

// LockWarehouse locks the bin against the FOR SHARE of the documents.
func (Writer) LockWarehouse(ctx context.Context, bin id.ID) (id.ID, bool, error) {
	var warehouse id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT owner_id FROM cat_storage_bins WHERE id = $1 FOR NO KEY UPDATE`, bin).Scan(&warehouse)
	if errors.Is(err, pgx.ErrNoRows) {
		return id.Nil(), false, nil
	}
	if err != nil {
		return id.Nil(), false, fmt.Errorf("lock storage bin: %w", err)
	}
	return warehouse, true, nil
}

// Moved looks the bin up in the register's movements.
func (Writer) Moved(ctx context.Context, bin id.ID) (bool, error) {
	var moved bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM reg_bin_stock_movements WHERE bin_id = $1)`, bin).Scan(&moved)
	if err != nil {
		return false, fmt.Errorf("check storage bin movements: %w", err)
	}
	return moved, nil
}

var (
	_ bins.Reader        = Reader{}
	_ bins.Occupied      = OccupiedWarehouses
	_ storage_bin.Writer = Writer{}
)
