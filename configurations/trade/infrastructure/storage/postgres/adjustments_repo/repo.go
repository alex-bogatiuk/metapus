// Package adjustments_repo reads invoices with their returns and corrections in
// the document's transaction.
package adjustments_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Reader implements adjustments.Reader.
type Reader struct{}

// queries read the invoices of one side. The column lists follow Invoice.
type queries struct{ header, lines, adjustments string }

var _queries = map[string]queries{
	settlements.GoodsIssue: {
		header: `SELECT number, date, posted AND NOT deletion_mark, organization_id, customer_id, payer_id, contract_id, warehouse_id, currency_id, vat_mode, ''
			FROM doc_goods_issues WHERE id = $1`,
		lines: `SELECT line_no, item_id, characteristic_id, series_id, item_kind, unit, bin_id, quantity, price, amount, vat_rate_id, vat_amount, total
			FROM doc_goods_issues__goods WHERE document_id = $1 ORDER BY line_no`,
		adjustments: adjustmentsOf("goods_issue_id", "SalesReturn", "doc_sales_returns", "SalesCorrection", "doc_sales_corrections"),
	},
	settlements.GoodsReceipt: {
		header: `SELECT number, date, posted AND NOT deletion_mark, organization_id, supplier_id, NULL::uuid, contract_id, warehouse_id, currency_id, vat_mode, input_vat
			FROM doc_goods_receipts WHERE id = $1`,
		lines: `SELECT g.line_no, g.item_id, g.characteristic_id, g.series_id, 'goods', i.unit, g.bin_id, g.quantity, g.price, g.amount, g.vat_rate_id, g.vat_amount, g.total
			FROM doc_goods_receipts__goods g JOIN cat_items i ON i.id = g.item_id WHERE g.document_id = $1 ORDER BY g.line_no`,
		adjustments: adjustmentsOf("goods_receipt_id", "PurchaseReturn", "doc_purchase_returns", "PurchaseCorrection", "doc_purchase_corrections"),
	},
}

// adjustmentsOf reads what the posted documents took off each line.
func adjustmentsOf(source, returnName, returns, correctionName, corrections string) string {
	return `SELECT * FROM (
		SELECT '` + returnName + `', d.id AS id, d.date AS date, FALSE, g.line_no AS line_no, g.source_line,
			g.quantity, g.price, g.amount, g.vat_rate_id, g.vat_amount, g.total
		FROM ` + returns + ` d JOIN ` + returns + `__goods g ON g.document_id = d.id
		WHERE d.` + source + ` = $1 AND d.posted AND NOT d.deletion_mark AND d.id <> $2
		UNION ALL
		SELECT '` + correctionName + `', d.id, d.date, TRUE, g.line_no, g.source_line,
			g.old_quantity - g.quantity, g.price, g.old_amount - g.amount, g.vat_rate_id, g.old_vat_amount - g.vat_amount, g.old_total - g.total
		FROM ` + corrections + ` d JOIN ` + corrections + `__goods g ON g.document_id = d.id
		WHERE d.` + source + ` = $1 AND d.posted AND NOT d.deletion_mark AND d.id <> $2
	) a ORDER BY date, id, line_no`
}

// Invoice implements adjustments.Reader.
func (Reader) Invoice(ctx context.Context, ref entity.TypedRef, except id.ID, lock bool) (*adjustments.Invoice, error) {
	q, ok := _queries[ref.Type]
	if !ok {
		return nil, nil
	}
	db := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	header := q.header
	if lock {
		header += " FOR UPDATE"
	}
	v := adjustments.Invoice{Ref: ref}
	err := db.QueryRow(ctx, header, ref.ID).Scan(&v.Number, &v.Date, &v.Posted, &v.OrganizationID, &v.PartyID, &v.PayerID, &v.ContractID,
		&v.Warehouse, &v.CurrencyID, &v.Mode, &v.Input)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the invoice adjusted: %w", err)
	}

	rows, err := db.Query(ctx, q.lines, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("read the lines of the invoice adjusted: %w", err)
	}
	v.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (adjustments.InvoiceLine, error) {
		var l adjustments.InvoiceLine
		err := row.Scan(&l.Number, &l.ItemID, &l.CharacteristicID, &l.SeriesID, &l.Kind, &l.Unit, &l.BinID, &l.Quantity, &l.Price, &l.Amount, &l.RateID, &l.VATAmount, &l.Total)
		return l, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the lines of the invoice adjusted: %w", err)
	}

	rows, err = db.Query(ctx, q.adjustments, ref.ID, except)
	if err != nil {
		return nil, fmt.Errorf("read the adjustments of the invoice: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var a adjustments.Adjustment
		var c adjustments.Change
		var row int
		if err := rows.Scan(&a.Ref.Type, &a.Ref.ID, &a.Date, &a.Correction, &row, &c.Line, &c.Off.Quantity, &c.Off.Price, &c.Off.Amount, &c.Off.RateID, &c.Off.VATAmount, &c.Off.Total); err != nil {
			return nil, fmt.Errorf("read the adjustments of the invoice: %w", err)
		}
		if last := len(v.Adjustments) - 1; last >= 0 && v.Adjustments[last].Ref == a.Ref {
			v.Adjustments[last].Changes = append(v.Adjustments[last].Changes, c)
			continue
		}
		a.Changes = []adjustments.Change{c}
		v.Adjustments = append(v.Adjustments, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the adjustments of the invoice: %w", err)
	}
	return &v, nil
}

// Refunded implements adjustments.Reader.
func (Reader) Refunded(ctx context.Context, document entity.TypedRef) (types.MinorUnits, error) {
	var refunded types.MinorUnits
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT COALESCE(sum(amount), 0)::bigint FROM (
			SELECT amount FROM doc_cash_payments WHERE basis_type = $1 AND basis_id = $2 AND posted
			UNION ALL SELECT amount FROM doc_bank_payments WHERE basis_type = $1 AND basis_id = $2 AND posted
			UNION ALL SELECT amount FROM doc_cash_receipts WHERE basis_type = $1 AND basis_id = $2 AND posted
			UNION ALL SELECT amount FROM doc_bank_receipts WHERE basis_type = $1 AND basis_id = $2 AND posted
		) p`, document.Type, document.ID).Scan(&refunded)
	if err != nil {
		return 0, fmt.Errorf("read the refunds of a document: %w", err)
	}
	return refunded, nil
}

// InvoiceRef tells whether the document is an invoice, a zero reference for any other.
func (Reader) InvoiceRef(ctx context.Context, document id.ID) (entity.TypedRef, error) {
	ref := entity.TypedRef{ID: document}
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT 'GoodsIssue' FROM doc_goods_issues WHERE id = $1
		UNION ALL SELECT 'GoodsReceipt' FROM doc_goods_receipts WHERE id = $1`, document).Scan(&ref.Type)
	if errors.Is(err, pgx.ErrNoRows) {
		return entity.TypedRef{}, nil
	}
	if err != nil {
		return entity.TypedRef{}, fmt.Errorf("read the kind of a document: %w", err)
	}
	return ref, nil
}

var _ adjustments.Reader = Reader{}
