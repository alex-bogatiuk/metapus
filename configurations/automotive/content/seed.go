package content

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/item_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Seed gives the base's demo items, seeded by SQL without the add-on's
// write hook, their automotive fields: the brand from the demo's
// manufacturer, created when missing, and the normalized article. Without env.Demo it seeds
// nothing; an item that already has its row keeps it.
func (automotive) Seed(ctx context.Context, env configuration.SeedEnv) error {
	if !env.Demo {
		return nil
	}
	rows, err := env.Pool.Query(ctx, `SELECT i.id, i.article, i.manufacturer FROM cat_items i
		WHERE NOT i.is_folder AND NOT EXISTS (SELECT 1 FROM cat_items__automotive a WHERE a.id = i.id)`)
	if err != nil {
		return fmt.Errorf("read demo items: %w", err)
	}
	type demoItem struct {
		id                    id.ID
		article, manufacturer string
	}
	var items []demoItem
	for rows.Next() {
		var item demoItem
		if err := rows.Scan(&item.id, &item.article, &item.manufacturer); err != nil {
			rows.Close()
			return fmt.Errorf("read demo items: %w", err)
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read demo items: %w", err)
	}
	for _, item := range items {
		brand, err := seedBrand(ctx, env, item.manufacturer)
		if err != nil {
			return err
		}
		if _, err := env.Pool.Exec(ctx, `INSERT INTO cat_items__automotive (id, brand_id, normalized_article) VALUES ($1, $2, $3)
			ON CONFLICT (id) DO NOTHING`, item.id, brand, item_automotive.NormalizeArticle(item.article)); err != nil {
			return fmt.Errorf("seed the automotive fields of item %s: %w", item.id, err)
		}
	}
	env.Logger.Info(fmt.Sprintf("automotive demo data seeded: %d items", len(items)))
	return nil
}

// seedBrand finds the brand written as name or creates it; no name, no brand.
func seedBrand(ctx context.Context, env configuration.SeedEnv, name string) (*id.ID, error) {
	spelling := part_brand.Spelling(name)
	if spelling == "" {
		return nil, nil
	}
	brand := id.New()
	if err := env.Pool.QueryRow(ctx, `WITH made AS (
			INSERT INTO cat_part_brands (id, code, name, spelling) VALUES ($1, 'DEMO-' || $3, $2, $3)
			ON CONFLICT (spelling) WHERE deletion_mark = FALSE DO NOTHING RETURNING id
		) SELECT id FROM made UNION ALL SELECT id FROM cat_part_brands WHERE spelling = $3 AND NOT deletion_mark LIMIT 1`,
		brand, name, spelling).Scan(&brand); err != nil {
		return nil, fmt.Errorf("seed brand %s: %w", name, err)
	}
	return &brand, nil
}
