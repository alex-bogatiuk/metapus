// Package settlements_repo reads what settlements by document need of the
// documents and of the settlement registers' movements.
package settlements_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader reads in the transaction of the context.
type Reader struct{}

// _documents reads the parties the way EffectivePayerID chooses them.
var _documents = map[string]string{
	settlements.GoodsIssue: `SELECT id, organization_id, COALESCE(payer_id, customer_id), contract_id, currency_id, number, date, due_date, ''
		FROM doc_goods_issues WHERE id = ANY($1)`,
	settlements.GoodsReceipt: `SELECT id, organization_id, supplier_id, contract_id, currency_id, number, date, due_date, ''
		FROM doc_goods_receipts WHERE id = ANY($1)`,
	settlements.CustomerOrder: `SELECT id, organization_id, COALESCE(payer_id, customer_id), contract_id, currency_id, number, date, NULL::date, status
		FROM doc_customer_orders WHERE id = ANY($1)`,
}

// Documents reads the invoices and orders.
func (Reader) Documents(ctx context.Context, refs []entity.TypedRef) (map[entity.TypedRef]open_items.Document, error) {
	byType := map[string][]id.ID{}
	for _, ref := range refs {
		byType[ref.Type] = append(byType[ref.Type], ref.ID)
	}
	documents := make(map[entity.TypedRef]open_items.Document, len(refs))
	for name, ids := range byType {
		query, ok := _documents[name]
		if !ok {
			continue
		}
		rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, ids)
		if err != nil {
			return nil, fmt.Errorf("read documents settled: %w", err)
		}
		var key id.ID
		var status order_state.Status
		for rows.Next() {
			var d open_items.Document
			if err := rows.Scan(&key, &d.OrganizationID, &d.CounterpartyID, &d.ContractID, &d.CurrencyID, &d.Number, &d.Date, &d.Due, &status); err != nil {
				rows.Close()
				return nil, fmt.Errorf("read documents settled: %w", err)
			}
			d.Closed = status.Closed()
			documents[entity.NewTypedRef(name, key)] = d
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read documents settled: %w", err)
		}
	}
	return documents, nil
}

var _allocations = map[string]string{
	cash_receipt.Definition.Name: cash_receipt.Definition.MustPartTable("allocation"),
	cash_payment.Definition.Name: cash_payment.Definition.MustPartTable("allocation"),
	bank_receipt.Definition.Name: bank_receipt.Definition.MustPartTable("allocation"),
	bank_payment.Definition.Name: bank_payment.Definition.MustPartTable("allocation"),
}

// Allocation reads the stored lines of a payment.
func (Reader) Allocation(ctx context.Context, documentType string, document id.ID) ([]settlements.Line, error) {
	table, ok := _allocations[documentType]
	if !ok {
		return nil, fmt.Errorf("%s has no allocation", documentType)
	}
	return lines(ctx, `SELECT line_id, line_no, kind, COALESCE(settlement_document_type, ''), settlement_document_id, amount FROM `+table+`
		WHERE document_id = $1 ORDER BY line_no`, document)
}

// IssuePrepayment reads the stored lines of an issue's prepayment.
func (Reader) IssuePrepayment(ctx context.Context, issue id.ID) ([]settlements.Line, error) {
	return lines(ctx, `SELECT line_id, line_no, 'advance', CASE WHEN customer_order_id IS NULL THEN '' ELSE '`+settlements.CustomerOrder+`' END, customer_order_id, amount
		FROM doc_goods_issues__prepayment WHERE document_id = $1 ORDER BY line_no`, issue)
}

func lines(ctx context.Context, query string, document id.ID) ([]settlements.Line, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, document)
	if err != nil {
		return nil, fmt.Errorf("read stored settlement lines: %w", err)
	}
	defer rows.Close()
	var stored []settlements.Line
	for rows.Next() {
		var line settlements.Line
		var target *id.ID
		if err := rows.Scan(&line.LineID, &line.LineNo, &line.Kind, &line.SettlementDocument.Type, &target, &line.Amount); err != nil {
			return nil, fmt.Errorf("read stored settlement lines: %w", err)
		}
		if target != nil {
			line.SettlementDocument.ID = *target
		}
		stored = append(stored, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read stored settlement lines: %w", err)
	}
	return stored, nil
}

// PaymentTerm reads the days the contract gives to pay, also of a contract
// marked for deletion: the due day of its documents was calculated by it.
func (Reader) PaymentTerm(ctx context.Context, contract id.ID) (int, error) {
	var days int
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT payment_term_days FROM cat_contracts WHERE id = $1`, contract).Scan(&days)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("read the payment term: %w", err)
	}
	return days, nil
}

// Movers reads the documents that moved the position.
func (Reader) Movers(ctx context.Context, key settlements.Key, position settlements.Position, direction entity.RecordType, except id.ID) ([]entity.TypedRef, error) {
	table := customer_settlements.Register.Schema().MovementsTable()
	if key.Side == settlements.Suppliers {
		table = supplier_settlements.Register.Schema().MovementsTable()
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT recorder_type, recorder_id FROM `+table+`
		WHERE organization_id = $1 AND counterparty_id = $2 AND contract_id = $3 AND currency_id = $4
		  AND kind = $5 AND settlement_document_type = $6 AND settlement_document_id = $7
		  AND record_type = $8 AND recorder_id <> $9
		GROUP BY recorder_type, recorder_id
		ORDER BY min(period), recorder_id`,
		key.OrganizationID, key.CounterpartyID, key.ContractID, key.CurrencyID,
		position.Kind, position.Document.Type, position.Document.ID, direction, except)
	if err != nil {
		return nil, fmt.Errorf("read the documents of a settlement: %w", err)
	}
	movers, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entity.TypedRef, error) {
		var ref entity.TypedRef
		err := row.Scan(&ref.Type, &ref.ID)
		return ref, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the documents of a settlement: %w", err)
	}
	return movers, nil
}

var _ open_items.Reader = Reader{}
