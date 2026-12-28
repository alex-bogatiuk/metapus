package parts_repo

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func ItemIDs(ctx context.Context, article, text string) ([]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT i.id FROM cat_items__automotive a JOIN cat_items i USING(id)
 WHERE i.kind='goods' AND NOT i.deletion_mark AND NOT i.is_folder AND
 ((a.normalized_article=$1 AND $1<>'') OR ($2<>'' AND strpos(lower(i.name),lower($2))>0))
 ORDER BY (a.normalized_article=$1) DESC,i.name,i.id LIMIT 101`, article, text)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[id.ID])
}

// Seeds uses indexed exact numbers and also accepts a name fragment. Keys
// from protected sources are considered only after their field checks.
func Seeds(ctx context.Context, reads *readaccess.Service, article, text string, brand, model id.ID, offers bool) ([]parts.Part, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT DISTINCT brand_id,article,supplier FROM (
 SELECT brand_id,article,supplier_id AS supplier FROM reg_supplier_offers WHERE $5 AND (article=$1 OR ($2<>'' AND strpos(lower(name),lower($2))>0))
 UNION ALL SELECT brand_id,article,$6::uuid FROM reg_part_fitments WHERE (article=$1 OR ($2='' AND model_id=$4))
 UNION ALL SELECT brand_id,article,$6::uuid FROM reg_part_crosses WHERE article=$1
 UNION ALL SELECT target_brand_id,target_article,$6::uuid FROM reg_part_crosses WHERE bilateral AND target_article=$1
 ) s WHERE ($3=$6::uuid OR brand_id=$3) ORDER BY article,brand_id,supplier LIMIT 501`, article, text, brand, model, offers, id.Nil())
	if err != nil {
		return nil, err
	}
	type seed struct {
		Brand    id.ID
		Article  string
		Supplier id.ID
	}
	seeds, err := pgx.CollectRows(rows, pgx.RowToStructByPos[seed])
	if err != nil {
		return nil, err
	}
	// A hidden supplier's description must not act as a search alias for a
	// visible card or a cross from another supplier.
	suppliers := make([]id.ID, 0, len(seeds))
	for _, r := range seeds {
		if !id.IsNil(r.Supplier) {
			suppliers = append(suppliers, r.Supplier)
		}
	}
	names, err := Names(ctx, reads, "counterparty", suppliers)
	if err != nil {
		return nil, err
	}
	keys := make([]parts.Part, 0, len(seeds))
	for _, r := range seeds {
		if id.IsNil(r.Supplier) || names[r.Supplier] != "" {
			keys = append(keys, parts.Part{BrandID: r.Brand, Article: r.Article})
		}
	}
	return keys, nil
}

type Sale struct {
	ItemID    id.ID
	Date      time.Time
	Quantity  types.Quantity
	Document  id.ID
	Warehouse id.ID
}

func History(ctx context.Context, reads *readaccess.Service, customer, org id.ID, items []id.ID) ([]Sale, error) {
	if id.IsNil(customer) || len(items) == 0 || reads.RequireFields(ctx, "goods_issue", "date", "posted", "customer_id", "organization_id", "warehouse_id", "goods.item_id", "goods.quantity") != nil {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT g.item_id,d.date,g.quantity,d.id,d.warehouse_id FROM doc_goods_issues d JOIN doc_goods_issues__goods g ON g.document_id=d.id
 WHERE d.posted AND NOT d.deletion_mark AND d.customer_id=$1 AND d.organization_id=$2 AND g.item_id=ANY($3) AND d.warehouse_id IS NOT NULL
 ORDER BY d.date DESC,d.id,g.line_no LIMIT 300`, customer, org, items)
	if err != nil {
		return nil, err
	}
	sales, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Sale])
	if err != nil {
		return nil, err
	}
	docs, warehouses := make([]id.ID, len(sales)), make([]id.ID, len(sales))
	for i, r := range sales {
		docs[i], warehouses[i] = r.Document, r.Warehouse
	}
	visible, err := reads.ReadIDs(ctx, "goods_issue", docs)
	if err != nil {
		return nil, err
	}
	known := make(map[id.ID]bool, len(visible))
	for _, d := range visible {
		known[d.ID] = true
	}
	places, err := Names(ctx, reads, "warehouse", warehouses)
	if err != nil {
		return nil, err
	}
	out := make([]Sale, 0, len(sales))
	for _, r := range sales {
		if known[r.Document] && places[r.Warehouse] != "" {
			out = append(out, r)
		}
	}
	return out, nil
}
func Names(ctx context.Context, reads *readaccess.Service, key string, ids []id.ID) (map[id.ID]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if err := reads.RequireFields(ctx, key, "name"); err != nil {
		return nil, err
	}
	rows, err := reads.ReadIDs(ctx, key, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]string, len(rows))
	for _, r := range rows {
		out[r.ID], _ = r.Fields["name"].(string)
	}
	return out, nil
}
func MayReadBalances(ctx context.Context, reads *readaccess.Service, key string, org id.ID, extra string) bool {
	return reads.RequireFields(ctx, key, "organization_id", "warehouse_id", "item_id", "quantity", extra) == nil &&
		len(security.GetApplicableRules(ctx, key, "read")) == 0 && security.GetDataScope(ctx).CanAccessRecord(key, map[string]string{"organization": org.String()})
}
