// Package part_brand_repo reads how brands are written in PostgreSQL.
package part_brand_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
)

// Spellings implements part_brand.Spellings.
type Spellings struct{}

var _ part_brand.Spellings = Spellings{}

// Lock takes the catalog lock of brands for brands and synonyms alike, since
// a spelling is unique across both.
func (Spellings) Lock(ctx context.Context) error {
	return catalog_repo.LockCatalog(ctx, part_brand.Definition)
}

func (Spellings) Holder(ctx context.Context, spelling string, except, owner id.ID) (string, bool, error) {
	var name string
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT name FROM cat_part_brands WHERE spelling = $1 AND NOT deletion_mark AND id <> $2
		UNION ALL
		SELECT b.name FROM cat_part_brand_synonyms s JOIN cat_part_brands b ON b.id = s.owner_id
		WHERE s.spelling = $1 AND NOT s.deletion_mark AND NOT b.deletion_mark AND s.id <> $2 AND s.owner_id <> $3
		LIMIT 1`, spelling, except, owner).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find the holder of a brand spelling: %w", err)
	}
	return name, true, nil
}

// Known returns the brands by every way they are written; a brand's own name
// goes before another brand's synonym.
func (Spellings) Known(ctx context.Context) (map[string]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT s.spelling, s.owner_id FROM cat_part_brand_synonyms s JOIN cat_part_brands b ON b.id = s.owner_id
		WHERE NOT s.deletion_mark AND NOT b.deletion_mark
		UNION ALL
		SELECT spelling, id FROM cat_part_brands WHERE NOT deletion_mark`)
	if err != nil {
		return nil, fmt.Errorf("read brand spellings: %w", err)
	}
	defer rows.Close()
	known := map[string]id.ID{}
	for rows.Next() {
		var spelling string
		var brand id.ID
		if err := rows.Scan(&spelling, &brand); err != nil {
			return nil, fmt.Errorf("read brand spellings: %w", err)
		}
		known[spelling] = brand
	}
	return known, rows.Err()
}
