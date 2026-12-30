// Package vat_repo reads VAT rates and the organization's tax policy in the
// document transaction and keeps the invariants of the rates.
package vat_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Reader implements vat.Reader.
type Reader struct{ ReadOnly bool }

// Payer reads the organization's «Плательщик НДС»; false for an unknown
// organization, which the settlement checks refuse.
func (Reader) Payer(ctx context.Context, organization id.ID) (bool, error) {
	var payer bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT vat_payer FROM cat_organizations WHERE id = $1`, organization).Scan(&payer)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("read organization VAT policy: %w", err)
	}
	return payer, nil
}

// ItemRates reads the items' own rates and the main one for the others.
func (Reader) ItemRates(ctx context.Context, items []id.ID) (map[id.ID]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT i.id, COALESCE(i.vat_rate_id, m.id)
		FROM cat_items i
		LEFT JOIN cat_vat_rates m ON m.is_main AND NOT m.deletion_mark
		WHERE i.id = ANY($1) AND COALESCE(i.vat_rate_id, m.id) IS NOT NULL`, items)
	if err != nil {
		return nil, fmt.Errorf("read item VAT rates: %w", err)
	}
	rates := map[id.ID]id.ID{}
	var item, rate id.ID
	if _, err := pgx.ForEachRow(rows, []any{&item, &rate}, func() error { rates[item] = rate; return nil }); err != nil {
		return nil, fmt.Errorf("read item VAT rates: %w", err)
	}
	return rates, nil
}

// Percents holds the rates FOR SHARE: a rate a document is being written
// with cannot change its percent meanwhile.
func (r Reader) Percents(ctx context.Context, rates []id.ID) (map[id.ID]types.Quantity, error) {
	query := `SELECT id, percent FROM cat_vat_rates WHERE id = ANY($1) ORDER BY id`
	if !r.ReadOnly {
		query += " FOR SHARE"
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, rates)
	if err != nil {
		return nil, fmt.Errorf("read VAT rates: %w", err)
	}
	percents := map[id.ID]types.Quantity{}
	var rate id.ID
	var percent types.Quantity
	if _, err := pgx.ForEachRow(rows, []any{&rate, &percent}, func() error { percents[rate] = percent; return nil }); err != nil {
		return nil, fmt.Errorf("read VAT rates: %w", err)
	}
	return percents, nil
}

// StoredReceiptLines reads what the taxes of the receipt's saved lines stand
// for; none for a new receipt.
func StoredReceiptLines(ctx context.Context, receipt id.ID) (map[id.ID]vat.StoredLine, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT g.line_id, d.vat_mode, g.vat_rate_id, g.amount, g.vat_amount
		FROM doc_goods_receipts__goods g
		JOIN doc_goods_receipts d ON d.id = g.document_id
		WHERE g.document_id = $1`, receipt)
	if err != nil {
		return nil, fmt.Errorf("read the stored receipt lines: %w", err)
	}
	defer rows.Close()
	lines := map[id.ID]vat.StoredLine{}
	for rows.Next() {
		var lineID id.ID
		var line vat.StoredLine
		if err := rows.Scan(&lineID, &line.Mode, &line.RateID, &line.Amount, &line.VATAmount); err != nil {
			return nil, fmt.Errorf("read the stored receipt lines: %w", err)
		}
		lines[lineID] = line
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the stored receipt lines: %w", err)
	}
	return lines, nil
}

// Writer implements vat_rate.Writer for the catalog's write hook.
type Writer struct{}

// LockWrites takes the exclusive catalog lock of VAT rates.
func (Writer) LockWrites(ctx context.Context) error {
	return catalog_repo.LockCatalog(ctx, vat_rate.Definition)
}

// Lock holds the stored rate for the write; nil for a new one.
func (Writer) Lock(ctx context.Context, rate id.ID) (*vat_rate.VATRate, error) {
	var stored vat_rate.VATRate
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT percent, exempt FROM cat_vat_rates WHERE id = $1 FOR UPDATE`, rate).Scan(&stored.Percent, &stored.Exempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock VAT rate: %w", err)
	}
	return &stored, nil
}

// Referenced tells whether lines of documents are calculated by the rate.
func (Writer) Referenced(ctx context.Context, rate id.ID) (bool, error) {
	var used bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM doc_customer_orders__goods WHERE vat_rate_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__works WHERE vat_rate_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_work_orders__goods WHERE vat_rate_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_issues__goods WHERE vat_rate_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_goods_receipts__goods WHERE vat_rate_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_sales_returns__goods WHERE vat_rate_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_purchase_returns__goods WHERE vat_rate_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_sales_corrections__goods WHERE $1 IN (vat_rate_id, old_vat_rate_id))
		    OR EXISTS (SELECT 1 FROM doc_purchase_corrections__goods WHERE $1 IN (vat_rate_id, old_vat_rate_id))`, rate).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("check VAT rate references: %w", err)
	}
	return used, nil
}

// ClearMain takes the main mark off the other rate that has it.
func (Writer) ClearMain(ctx context.Context, except id.ID) error {
	return catalog_repo.ClearFlag(ctx, vat_rate.Definition, "is_main", squirrel.NotEq{"id": except})
}

var _ vat.Reader = Reader{}
var _ vat_rate.Writer = Writer{}
