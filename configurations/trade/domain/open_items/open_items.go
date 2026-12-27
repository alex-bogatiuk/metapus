// Package open_items settles documents by position (settlements.Position): it
// reads what a counterparty owes and has paid in advance from the settlement
// registers, spreads payments and invoices over it when they are saved,
// refuses a posting that would pay or spend more than there is, and fills
// payments on the basis of invoices and orders.
package open_items

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Document is an invoice or an order as it is stored.
type Document struct {
	OrganizationID, CounterpartyID, CurrencyID id.ID
	ContractID                                 *id.ID
	Number                                     string
	Date                                       time.Time
	Due                                        types.Date
	// Closed tells an order that awaits nothing more.
	Closed bool
	// Supplies tells a customer order that supplies a work order: the customer
	// owes for the work order, never for it.
	Supplies bool
	// Work orders carry both deposits and invoiced debt on the same reference.
	WorkTotal      types.MinorUnits
	AcceptsAdvance bool
}

// Reader reads what the registers do not hold, in the transaction of the
// context (infrastructure/storage/postgres/settlements_repo).
type Reader interface {
	// Documents reads the invoices and orders; one that is not found is left out.
	Documents(ctx context.Context, refs []entity.TypedRef) (map[entity.TypedRef]Document, error)
	// Allocation are the stored lines of a payment, documentType being its entity name.
	Allocation(ctx context.Context, documentType string, document id.ID) ([]settlements.Line, error)
	// Prepayment are the stored lines of an invoice's prepayment, documentType
	// being its entity name.
	Prepayment(ctx context.Context, documentType string, invoice id.ID) ([]settlements.Line, error)
	// ReceivedOrders is settlements.Terms.Orders of the receipt as it is stored.
	ReceivedOrders(ctx context.Context, receipt id.ID) (map[entity.TypedRef]types.MinorUnits, error)
	// PaymentTerm is the days a contract gives to pay.
	PaymentTerm(ctx context.Context, contract id.ID) (int, error)
	// Movers are the documents other than except that moved the position in
	// the direction, the earliest first.
	Movers(ctx context.Context, key settlements.Key, position settlements.Position, direction entity.RecordType, except id.ID) ([]entity.TypedRef, error)
}

// row is a movement or a balance of either register.
type row struct {
	key      settlements.Key
	position settlements.Position
	amount   types.MinorUnits
}

func customerRow(m customer_settlements.Movement) row {
	return row{
		key: settlements.Key{
			Side: settlements.Customers, OrganizationID: m.OrganizationID, CounterpartyID: m.CounterpartyID, ContractID: m.ContractID, CurrencyID: m.CurrencyID,
		},
		position: settlements.Position{Kind: m.Kind, Document: m.SettlementDocument}, amount: signed(m.MovementBase, m.Amount),
	}
}

func supplierRow(m supplier_settlements.Movement) row {
	return row{
		key: settlements.Key{
			Side: settlements.Suppliers, OrganizationID: m.OrganizationID, CounterpartyID: m.CounterpartyID, ContractID: m.ContractID, CurrencyID: m.CurrencyID,
		},
		position: settlements.Position{Kind: m.Kind, Document: m.SettlementDocument}, amount: signed(m.MovementBase, m.Amount),
	}
}

// signed is what the movement adds to the balance; a balance has no record type.
func signed(base entity.MovementBase, amount types.MinorUnits) types.MinorUnits {
	if base.RecordType == entity.RecordTypeExpense {
		return -amount
	}
	return amount
}

func rowsOf[M any](rows []M, err error, convert func(M) row) ([]row, error) {
	if err != nil {
		return nil, err
	}
	converted := make([]row, len(rows))
	for i := range rows {
		converted[i] = convert(rows[i])
	}
	return converted, nil
}

func balances(ctx context.Context, side settlements.Side, filter accumulation.Filter) ([]row, error) {
	if side == settlements.Suppliers {
		rows, err := supplier_settlements.Register.Balances(ctx, filter)
		return rowsOf(rows, err, supplierRow)
	}
	rows, err := customer_settlements.Register.Balances(ctx, filter)
	return rowsOf(rows, err, customerRow)
}

func movements(ctx context.Context, side settlements.Side, document id.ID) ([]row, error) {
	if side == settlements.Suppliers {
		rows, err := supplier_settlements.Register.Movements(ctx, document)
		return rowsOf(rows, err, supplierRow)
	}
	rows, err := customer_settlements.Register.Movements(ctx, document)
	return rowsOf(rows, err, customerRow)
}

// balancesWithout are the balances of the key as they would be without the
// document's own movements: a document that is posted again is spread as if
// it were new.
func balancesWithout(ctx context.Context, key settlements.Key, document id.ID) (map[settlements.Position]types.MinorUnits, error) {
	rows, err := balances(ctx, key.Side, accumulation.Filter{
		"organization_id": key.OrganizationID, "counterparty_id": key.CounterpartyID, "contract_id": key.ContractID, "currency_id": key.CurrencyID,
	})
	if err != nil {
		return nil, err
	}
	own, err := movements(ctx, key.Side, document)
	if err != nil {
		return nil, err
	}
	left := map[settlements.Position]types.MinorUnits{}
	for _, r := range rows {
		left[r.position] += r.amount
	}
	for _, r := range own {
		if r.key == key {
			left[r.position] -= r.amount
		}
	}
	return left, nil
}

// openOf describes what is left to settle.
func openOf(ctx context.Context, reader Reader, location *time.Location, left map[settlements.Position]types.MinorUnits) ([]settlements.Open, error) {
	var refs []entity.TypedRef
	for position := range left {
		if !position.Document.IsZero() {
			refs = append(refs, position.Document)
		}
	}
	documents, err := reader.Documents(ctx, refs)
	if err != nil {
		return nil, err
	}
	var open []settlements.Open
	for position, balance := range left {
		if position.Kind == settlements.Advance {
			balance = -balance
		}
		if balance <= 0 {
			continue
		}
		document := documents[position.Document]
		open = append(open, settlements.Open{
			Position: position, Amount: balance, Date: document.Date, Day: types.DateOf(document.Date, location),
			Due: document.Due, Number: document.Number, Closed: document.Closed,
		})
	}
	return open, nil
}

func keyOf(side settlements.Side, parties settlement_parties.Parties) settlements.Key {
	key := settlements.Key{Side: side, CounterpartyID: parties.CounterpartyID, CurrencyID: parties.CurrencyID, ContractID: customer_settlements.ContractOf(parties.ContractID)}
	if parties.OrganizationID != nil {
		key.OrganizationID = *parties.OrganizationID
	}
	return key
}

// settles reports whether the document's settlements are the key's.
func (d Document) settles(key settlements.Key) bool {
	return d.OrganizationID == key.OrganizationID && d.CounterpartyID == key.CounterpartyID &&
		customer_settlements.ContractOf(d.ContractID) == key.ContractID && d.CurrencyID == key.CurrencyID
}

// checkLines refuses a line of a document whose settlements are not the key's.
func checkLines(ctx context.Context, reader Reader, key settlements.Key, lines []settlements.Line, part string, basis entity.TypedRef, refund bool) error {
	var refs []entity.TypedRef
	for _, line := range lines {
		if basis.Type == settlements.WorkOrder && line.SettlementDocument != basis || line.SettlementDocument.Type == settlements.WorkOrder && part != "allocation" {
			return apperror.NewValidation("Распределите оплату по указанному заказ-наряду")
		}
		if !line.SettlementDocument.IsZero() {
			refs = append(refs, line.SettlementDocument)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	documents, err := reader.Documents(ctx, refs)
	if err != nil {
		return err
	}
	for i, line := range lines {
		if line.SettlementDocument.IsZero() {
			continue
		}
		document, ok := documents[line.SettlementDocument]
		if !ok || !document.settles(key) {
			return apperror.NewBusinessRule(settlements.CodeDocumentMismatch,
				fmt.Sprintf("Строка %d: у документа расчётов другая организация, контрагент, договор или валюта", i+1)).
				WithDetail("field", fmt.Sprintf("%s[%d]", part, i))
		}
		if document.Supplies {
			return customer_order.RefusePayment()
		}
		if line.SettlementDocument.Type == settlements.WorkOrder {
			if err := document.checkWorkLine(line.Kind, refund); err != nil {
				return err
			}
		}
	}
	return nil
}
