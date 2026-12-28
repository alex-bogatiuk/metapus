// Package parts_repo reads only direct edges and the requested model's fitments.
package parts_repo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
)

// Candidates returns IDs only. Resolve every name, owner and code through
// the author's projection, including the synonyms themselves.
func Candidates(ctx context.Context, reads *readaccess.Service, key, spelling string) ([]readaccess.Projection, error) {
	var args []any
	var query string
	switch key {
	case "part_brand", "part_brand_synonym":
		if key == "part_brand" {
			query = "SELECT id FROM cat_part_brands WHERE NOT deletion_mark"
		} else {
			query = "SELECT id FROM cat_part_brand_synonyms WHERE NOT deletion_mark"
		}
		if spelling != "" {
			query += " AND spelling=$1"
			args = []any{spelling}
		}
	case "vehicle_model":
		query = "SELECT id FROM cat_vehicle_models WHERE NOT deletion_mark"
	case "vehicle_trim":
		query = "SELECT id FROM cat_vehicle_trims WHERE NOT deletion_mark"
	default:
		return nil, apperror.NewInternal(fmt.Errorf("unknown parts catalog %q", key))
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, err
	}
	return reads.ReadIDs(ctx, key, ids)
}

// Brands maps accessible spellings to active brands. Pass "" to prepare an import.
func Brands(ctx context.Context, reads *readaccess.Service, spelling string) (map[string]id.ID, error) {
	if err := reads.RequireFields(ctx, "part_brand", "name", "spelling"); err != nil {
		return nil, err
	}
	if err := reads.RequireFields(ctx, "part_brand_synonym", "name", "spelling", "owner_id"); err != nil {
		return nil, err
	}
	brands, err := Candidates(ctx, reads, "part_brand", spelling)
	if err != nil {
		return nil, err
	}
	synonyms, err := Candidates(ctx, reads, "part_brand_synonym", spelling)
	if err != nil {
		return nil, err
	}
	names := make(map[string]id.ID, len(brands)+len(synonyms))
	owners := make([]id.ID, 0, len(synonyms))
	for _, s := range synonyms {
		owner, _ := s.Fields["ownerId"].(id.ID)
		owners = append(owners, owner)
	}
	active, err := reads.ReadIDs(ctx, "part_brand", owners)
	if err != nil {
		return nil, err
	}
	visible := make(map[id.ID]bool, len(active))
	for _, b := range active {
		visible[b.ID] = true
	}
	for i, s := range synonyms {
		name, _ := s.Fields["name"].(string)
		if visible[owners[i]] {
			names[part_brand.Spelling(name)] = owners[i]
		}
	}
	for _, b := range brands {
		name, _ := b.Fields["name"].(string)
		names[part_brand.Spelling(name)] = b.ID
	}
	return names, nil
}

func Crosses(ctx context.Context, reads *readaccess.Service, p parts.Part) ([]parts.Cross, error) {
	return CrossesFor(ctx, reads, []parts.Part{p})
}

func CrossesFor(ctx context.Context, reads *readaccess.Service, keys []parts.Part) ([]parts.Cross, error) {
	brands, articles := pairs(keys)
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 WITH wanted AS (SELECT * FROM unnest($1::uuid[],$2::text[]) AS p(brand_id,article))
 SELECT c.* FROM wanted JOIN reg_part_crosses c USING(brand_id,article)
 UNION SELECT c.* FROM wanted w JOIN reg_part_crosses c ON c.bilateral
 AND c.target_brand_id=w.brand_id AND c.target_article=w.article`, brands, articles)
	if err != nil {
		return nil, err
	}
	rules, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[parts.Cross])
	if err != nil {
		return nil, err
	}
	return readaccess.ReadableRecords(ctx, reads, parts.Crosses.Key(), rules, "brand_id", "article", "target_brand_id", "target_article", "source", "kind", "bilateral", "priority")
}

func Fitments(ctx context.Context, reads *readaccess.Service, keys []parts.Part, model, trim id.ID) (map[parts.Part][]parts.Fitment, error) {
	brands := make([]id.ID, len(keys))
	articles := make([]string, len(keys))
	for i, k := range keys {
		brands[i], articles[i] = k.BrandID, k.Article
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT f.brand_id,f.article,model_id,trim_id,fits,note FROM unnest($1::uuid[], $2::text[]) AS p(brand_id,article)
 JOIN reg_part_fitments f USING (brand_id,article)
 WHERE model_id=$3 AND ($4=$5::uuid OR trim_id IN ($4,$5))`, brands, articles, model, trim, id.Nil())
	if err != nil {
		return nil, err
	}
	rules, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[parts.Fitment])
	if err != nil {
		return nil, err
	}
	visible, err := readaccess.ReadableRecords(ctx, reads, parts.Fitments.Key(), rules, "brand_id", "article", "model_id", "trim_id", "fits", "note")
	if err != nil {
		return nil, err
	}
	// A hidden trim exception must never turn a general rule into approval.
	if len(visible) != len(rules) {
		return nil, apperror.NewForbidden("Нет доступа ко всем условиям применяемости")
	}
	out := make(map[parts.Part][]parts.Fitment, len(keys))
	for _, f := range visible {
		k := parts.Part{BrandID: f.BrandID, Article: f.Article}
		out[k] = append(out[k], f)
	}
	return out, nil
}

// Lock serializes an absent-to-present transition. Callers sort keys first.
func Lock(ctx context.Context, key string) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('automotive:' || $1::text,0))", key)
	return err
}
