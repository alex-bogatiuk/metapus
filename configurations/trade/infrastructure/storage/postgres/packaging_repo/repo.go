// Package packaging_repo reads the packages of items for the documents that
// count goods in them.
package packaging_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_package"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/packaging"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader implements packaging.Reader.
type Reader struct{}

// Packages locks the packages FOR SHARE in the order of their IDs: a change of
// a ratio waits for the document, and the document sees a committed one.
func (Reader) Packages(ctx context.Context, ids []id.ID) (map[id.ID]packaging.Package, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, owner_id, name, ratio, deletion_mark FROM cat_item_packages WHERE id = ANY($1) ORDER BY id FOR SHARE`, ids)
	if err != nil {
		return nil, fmt.Errorf("read item packages: %w", err)
	}
	defer rows.Close()
	found := make(map[id.ID]packaging.Package, len(ids))
	for rows.Next() {
		var key id.ID
		var pack packaging.Package
		if err := rows.Scan(&key, &pack.ItemID, &pack.Name, &pack.Ratio, &pack.DeletionMark); err != nil {
			return nil, fmt.Errorf("read item packages: %w", err)
		}
		found[key] = pack
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read item packages: %w", err)
	}
	return found, nil
}

// LockOwner implements item_package.Owners.
func (Reader) LockOwner(ctx context.Context, pack id.ID) (id.ID, bool, error) {
	var owner id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT owner_id FROM cat_item_packages WHERE id = $1 FOR NO KEY UPDATE`, pack).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return id.Nil(), false, nil
	}
	if err != nil {
		return id.Nil(), false, fmt.Errorf("lock item package: %w", err)
	}
	return owner, true, nil
}

// StoredIn reads the snapshots the stored lines of a document's table part hold.
func StoredIn(table string) packaging.Stored {
	query := fmt.Sprintf(`SELECT line_id, item_id, package_id, package_ratio FROM %s WHERE document_id = $1 AND package_id IS NOT NULL`,
		pgx.Identifier{table}.Sanitize())
	return func(ctx context.Context, document id.ID) (map[id.ID]packaging.Snapshot, error) {
		rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, document)
		if err != nil {
			return nil, fmt.Errorf("read the stored packages of %s: %w", table, err)
		}
		defer rows.Close()
		stored := map[id.ID]packaging.Snapshot{}
		for rows.Next() {
			var line id.ID
			var was packaging.Snapshot
			if err := rows.Scan(&line, &was.ItemID, &was.PackageID, &was.Ratio); err != nil {
				return nil, fmt.Errorf("read the stored packages of %s: %w", table, err)
			}
			stored[line] = was
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read the stored packages of %s: %w", table, err)
		}
		return stored, nil
	}
}

var (
	_ packaging.Reader    = Reader{}
	_ item_package.Owners = Reader{}
)
