package parts_repo

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Source is private even when the associated line is visible in an order.
type Source struct {
	Line, Item, OriginBrand id.ID
	Article                 string
	Supplier, Currency      id.ID
	Purchase                types.MinorUnits
}

func SaveSources(ctx context.Context, order id.ID, sources []Source) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	for _, s := range sources {
		_, err := q.Exec(ctx, `INSERT INTO doc_customer_orders__part_selection
 (document_id,line_id,item_id,origin_brand_id,origin_article,supplier_id,currency_id,purchase)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, order, s.Line, s.Item, s.OriginBrand, s.Article, s.Supplier, s.Currency, s.Purchase)
		if err != nil {
			return err
		}
	}
	return nil
}

// Remove sources whose item or line disappeared during a normal order edit.
func PruneSources(ctx context.Context, order id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `DELETE FROM doc_customer_orders__part_selection s
 WHERE document_id=$1 AND NOT EXISTS (SELECT 1 FROM doc_customer_orders__goods g
 WHERE g.document_id=s.document_id AND g.line_id=s.line_id AND g.item_id=s.item_id)`, order)
	return err
}

type Bound struct {
	Line                     id.ID
	Code                     int
	Item, Supplier, Currency id.ID
	Purchase                 types.MinorUnits
	Quantity                 types.Quantity
}

func Sources(ctx context.Context, order id.ID) ([]Bound, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT g.line_id,g.code,g.item_id,s.supplier_id,s.currency_id,s.purchase,g.quantity
 FROM doc_customer_orders__part_selection s JOIN doc_customer_orders__goods g USING(document_id,line_id,item_id)
 WHERE s.document_id=$1`, order)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Bound])
}

// SaveWorkOrderSources persists private supplier selection floors for work-order goods lines.
func SaveWorkOrderSources(ctx context.Context, workOrder id.ID, sources []Source) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	for _, s := range sources {
		_, err := q.Exec(ctx, `INSERT INTO doc_work_orders__part_selection
 (document_id,line_id,item_id,origin_brand_id,origin_article,supplier_id,currency_id,purchase)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
 ON CONFLICT (document_id, line_id) DO UPDATE SET
 item_id=EXCLUDED.item_id, origin_brand_id=EXCLUDED.origin_brand_id, origin_article=EXCLUDED.origin_article,
 supplier_id=EXCLUDED.supplier_id, currency_id=EXCLUDED.currency_id, purchase=EXCLUDED.purchase`,
			workOrder, s.Line, s.Item, s.OriginBrand, s.Article, s.Supplier, s.Currency, s.Purchase)
		if err != nil {
			return err
		}
	}
	return nil
}

// PruneWorkOrderSources removes stale selection floors whose line or item disappeared.
func PruneWorkOrderSources(ctx context.Context, workOrder id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `DELETE FROM doc_work_orders__part_selection s
 WHERE document_id=$1 AND NOT EXISTS (SELECT 1 FROM doc_work_orders__goods g
 WHERE g.document_id=s.document_id AND g.line_id=s.line_id AND g.item_id=s.item_id)`, workOrder)
	return err
}

// WorkOrderSources loads active selection floors joined to current work-order goods lines.
func WorkOrderSources(ctx context.Context, workOrder id.ID) ([]Bound, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT g.line_id,g.code,g.item_id,s.supplier_id,s.currency_id,s.purchase,g.quantity
 FROM doc_work_orders__part_selection s JOIN doc_work_orders__goods g USING(document_id,line_id,item_id)
 WHERE s.document_id=$1`, workOrder)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Bound])
}
