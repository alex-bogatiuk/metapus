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
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Reader reads in the transaction of the context.
type Reader struct{}

// _documents reads the parties the way EffectivePayerID chooses them.
var _documents = map[string]string{
	settlements.WorkOrder: `SELECT id, organization_id, COALESCE(payer_id, customer_id), contract_id, currency_id, number, date, NULL::date, status,
 total_amount, posted AND status IN ('in_progress','completed') AND NOT deletion_mark FROM doc_work_orders WHERE id = ANY($1)`,
	settlements.GoodsIssue: `SELECT id, organization_id, COALESCE(payer_id, customer_id), contract_id, currency_id, number, date, due_date, ''
		FROM doc_goods_issues WHERE id = ANY($1)`,
	settlements.GoodsReceipt: `SELECT id, organization_id, supplier_id, contract_id, currency_id, number, date, due_date, ''
		FROM doc_goods_receipts WHERE id = ANY($1)`,
	settlements.CustomerOrder: `SELECT id, organization_id, COALESCE(payer_id, customer_id), contract_id, currency_id, number, date, NULL::date, status,
		work_order_id IS NOT NULL FROM doc_customer_orders WHERE id = ANY($1)`,
	settlements.SupplierOrder: `SELECT id, organization_id, supplier_id, contract_id, currency_id, number, date, NULL::date, status
		FROM doc_supplier_orders WHERE id = ANY($1)`,
}

// closed tells by the status whether an order awaits nothing more; an invoice has none.
func closed(document, status string) bool {
	if document == settlements.WorkOrder {
		return status == "closed"
	}
	if document == settlements.SupplierOrder {
		return supplier_order.Status(status).Closed()
	}
	return order_state.Status(status).Closed()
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
		var status string
		for rows.Next() {
			var d open_items.Document
			values := []any{&key, &d.OrganizationID, &d.CounterpartyID, &d.ContractID, &d.CurrencyID, &d.Number, &d.Date, &d.Due, &status}
			switch name {
			case settlements.WorkOrder:
				values = append(values, &d.WorkTotal, &d.AcceptsAdvance)
			case settlements.CustomerOrder:
				values = append(values, &d.Supplies)
			}
			if err := rows.Scan(values...); err != nil {
				rows.Close()
				return nil, fmt.Errorf("read documents settled: %w", err)
			}
			d.Closed = closed(name, status)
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

// _prepayments reads the lines of an invoice by the order each names.
var _prepayments = map[string]string{
	settlements.GoodsIssue: `SELECT line_id, line_no, 'advance', CASE WHEN customer_order_id IS NULL THEN '' ELSE '` + settlements.CustomerOrder + `' END, customer_order_id, amount
		FROM doc_goods_issues__prepayment WHERE document_id = $1 ORDER BY line_no`,
	settlements.GoodsReceipt: `SELECT line_id, line_no, 'advance', CASE WHEN supplier_order_id IS NULL THEN '' ELSE '` + settlements.SupplierOrder + `' END, supplier_order_id, amount
		FROM doc_goods_receipts__prepayment WHERE document_id = $1 ORDER BY line_no`,
}

// Prepayment reads the stored lines of an invoice's prepayment.
func (Reader) Prepayment(ctx context.Context, documentType string, invoice id.ID) ([]settlements.Line, error) {
	query, ok := _prepayments[documentType]
	if !ok {
		return nil, fmt.Errorf("%s has no prepayment", documentType)
	}
	return lines(ctx, query, invoice)
}

// ReceivedOrders adds up the stored lines of a receipt by supplier order.
func (Reader) ReceivedOrders(ctx context.Context, receipt id.ID) (map[entity.TypedRef]types.MinorUnits, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT supplier_order_id, sum(total)::bigint FROM doc_goods_receipts__goods
		WHERE document_id = $1 AND supplier_order_id IS NOT NULL GROUP BY supplier_order_id`, receipt)
	if err != nil {
		return nil, fmt.Errorf("read the supplier orders of a receipt: %w", err)
	}
	orders := map[entity.TypedRef]types.MinorUnits{}
	var order id.ID
	var total types.MinorUnits
	if _, err := pgx.ForEachRow(rows, []any{&order, &total}, func() error {
		orders[entity.NewTypedRef(settlements.SupplierOrder, order)] = total
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read the supplier orders of a receipt: %w", err)
	}
	return orders, nil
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
