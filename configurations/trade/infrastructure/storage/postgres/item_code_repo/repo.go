// Package item_code_repo finds items by the codes a scanner reads.
package item_code_repo

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_barcode"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// maxFound bounds an answer: nobody chooses among more.
const maxFound = 20

// Barcode is a stored barcode a scanned code matches.
type Barcode struct {
	ID, ItemID id.ID
	// CharacteristicID is nil for a barcode not tied to a characteristic.
	CharacteristicID   *id.ID
	CharacteristicName string
	// PackageID is nil for the code of the item's unit.
	PackageID   *id.ID
	PackageName string
	Ratio       types.Quantity
}

// Barcodes finds the barcodes equal to the code (item_barcode.Key) of items,
// characteristics and packages that are not marked for deletion.
func Barcodes(ctx context.Context, code string) ([]Barcode, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT b.id, b.owner_id,
		       b.characteristic_id, coalesce(c.name, ''),
		       b.package_id, coalesce(p.name, ''), coalesce(p.ratio, 0)
		FROM cat_item_barcodes b
		JOIN cat_items i ON i.id = b.owner_id AND NOT i.deletion_mark AND NOT i.is_folder
		LEFT JOIN cat_item_characteristics c ON c.id = b.characteristic_id
		LEFT JOIN cat_item_packages p ON p.id = b.package_id
		WHERE b.scan_key = $1 AND NOT b.deletion_mark
		  AND c.deletion_mark IS NOT TRUE
		  AND p.deletion_mark IS NOT TRUE
		ORDER BY i.name, i.id LIMIT $2`, item_barcode.Key(code), maxFound)
	if err != nil {
		return nil, fmt.Errorf("find items by barcode: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Barcode, error) {
		var b Barcode
		return b, row.Scan(&b.ID, &b.ItemID, &b.CharacteristicID, &b.CharacteristicName, &b.PackageID, &b.PackageName, &b.Ratio)
	})
	if err != nil {
		return nil, fmt.Errorf("find items by barcode: %w", err)
	}
	return found, nil
}

// The columns ItemsBy searches.
const (
	Code    = "code"
	Article = "article"
)

// ItemsBy finds the items whose code or article equals the scanned text, as it
// is or in upper case. Their indexes serve the equality.
func ItemsBy(ctx context.Context, column, text string) ([]id.ID, error) {
	name := pgx.Identifier{column}.Sanitize()
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, fmt.Sprintf(`
		SELECT id FROM cat_items
		WHERE %[1]s = ANY($1) AND %[1]s != '' AND NOT deletion_mark AND NOT is_folder
		ORDER BY name, id LIMIT $2`, name), []string{text, strings.ToUpper(text)}, maxFound)
	if err != nil {
		return nil, fmt.Errorf("find items by %s: %w", column, err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("find items by %s: %w", column, err)
	}
	return found, nil
}
