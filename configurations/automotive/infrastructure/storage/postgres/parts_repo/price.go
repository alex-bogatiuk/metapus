package parts_repo

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/supplier_offers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Card struct {
	ID         id.ID
	Name, Unit string
	BrandID    id.ID
	Article    string
	GroupID    id.ID
	Rate       types.Quantity
	Active     bool
}

func (c Card) Part() parts.Part { return parts.Part{BrandID: c.BrandID, Article: c.Article} }

// Cards also returns inactive matches, so a hidden or deleted match can
// never authorize creation of a second card.
func Cards(ctx context.Context, ids []id.ID, keys []parts.Part) ([]Card, error) {
	brands, articles := pairs(keys)
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT i.id,i.name,i.unit,COALESCE(a.brand_id,$4),COALESCE(a.normalized_article,''),COALESCE(i.price_group_id,$4),
 COALESCE(v.percent,0),NOT i.deletion_mark AND NOT i.is_folder AND i.kind='goods'
 FROM cat_items i LEFT JOIN cat_items__automotive a USING(id)
 LEFT JOIN cat_vat_rates v ON v.id=coalesce(i.vat_rate_id,(SELECT id FROM cat_vat_rates WHERE is_main AND NOT deletion_mark))
 WHERE i.id IN (SELECT unnest($1::uuid[]) UNION ALL
 SELECT x.id FROM unnest($2::uuid[],$3::text[]) k(brand_id,normalized_article)
 JOIN cat_items__automotive x USING(brand_id,normalized_article) WHERE x.normalized_article<>'')
 ORDER BY i.name,i.id`, ids, brands, articles, id.Nil())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Card])
}
func pairs(keys []parts.Part) ([]id.ID, []string) {
	brands, articles := make([]id.ID, len(keys)), make([]string, len(keys))
	for i, k := range keys {
		brands[i], articles[i] = k.BrandID, k.Article
	}
	return brands, articles
}
func Offers(ctx context.Context, keys []parts.Part) ([]supplier_offers.Record, error) {
	brands, articles := pairs(keys)
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT o.* FROM unnest($1::uuid[],$2::text[]) k(brand_id,article)
 JOIN reg_supplier_offers o USING(brand_id,article)
 ORDER BY o.delivery_days,o.supplier_id`, brands, articles)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByNameLax[supplier_offers.Record])
}
func MainRate(ctx context.Context) (types.Quantity, error) {
	var rate types.Quantity
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, "SELECT COALESCE((SELECT percent FROM cat_vat_rates WHERE is_main AND NOT deletion_mark),0)").Scan(&rate)
	return rate, err
}

func VisibleCards(ctx context.Context, reads *readaccess.Service, cards []Card) (map[parts.Part]Card, error) {
	ids := make([]id.ID, 0, len(cards))
	for _, c := range cards {
		if c.Active {
			ids = append(ids, c.ID)
		}
	}
	visible, err := reads.ReadIDs(ctx, "item", ids)
	if err != nil {
		return nil, err
	}
	ok := make(map[id.ID]bool, len(visible))
	for _, c := range visible {
		ok[c.ID] = true
	}
	out := make(map[parts.Part]Card, len(visible))
	for _, c := range cards {
		if ok[c.ID] {
			out[c.Part()] = c
		}
	}
	return out, nil
}
