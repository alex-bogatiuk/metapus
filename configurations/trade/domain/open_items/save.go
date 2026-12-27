package open_items

import (
	"context"
	"maps"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type dated interface{ GetDate() time.Time }

// Payment is a cash or bank document.
type Payment interface {
	posting.Postable
	dated
	payments.Document
}

// Invoice is a goods issue or receipt.
type Invoice interface {
	posting.Postable
	dated
	settlement_parties.Document
	SettlementTerms() settlements.Terms
	SetPrepayment(settlements.Mode, []settlements.Line)
	SetDueDate(types.Date)
}

// paymentInputs are what the spreading of a payment depends on.
type paymentInputs struct {
	key       settlements.Key
	mode      settlements.Mode
	operation string
	amount    types.MinorUnits
	basis     entity.TypedRef
	day       types.Date
}

// SpreadPayment runs before a payment is saved, once its parties are
// checked: it settles the lines of its allocation (settlements.Resolve).
// stored is the payment as it is stored, nil for a new one.
func SpreadPayment(ctx context.Context, reader Reader, d, stored Payment) error {
	h := d.Payment()
	var before []settlements.Line
	if stored != nil {
		var err error
		if before, err = reader.Allocation(ctx, d.GetDocumentType(), d.GetID()); err != nil {
			return err
		}
	}
	side, settles := h.Side()
	if h.Basis.Type == settlements.WorkOrder && (!settles || side != settlements.Customers) {
		return apperror.NewValidation("Выберите оплату покупателя или возврат покупателю")
	}
	if !settles {
		// The stored lines are those of the operation it had before. Lines the
		// user has entered stay, for Header.Validate to refuse them.
		if settlements.Same(h.Allocation, before) {
			h.Allocation = nil
		}
		d.SetAllocation(settlements.Auto, h.Allocation)
		return nil
	}
	location, err := customer_settlements.Register.Location(ctx)
	if err != nil {
		return err
	}
	inputs := func(d Payment) paymentInputs {
		h := d.Payment()
		side, _ := h.Side()
		return paymentInputs{
			key: keyOf(side, h.Parties()), mode: h.Mode, operation: h.Operation, amount: h.Amount, basis: h.Basis, day: types.DateOf(d.GetDate(), location),
		}
	}
	same := stored != nil && inputs(d) == inputs(stored)
	mode, spread := settlements.Resolve(h.Mode, h.Allocation, before, d.IsPosted(), same)
	key := keyOf(side, h.Parties())
	switch {
	case mode == settlements.Manual:
		d.SetAllocation(mode, h.Allocation)
		return checkLines(ctx, reader, key, h.Allocation, "allocation", h.Basis, h.Refund())
	case !spread:
		d.SetAllocation(mode, before)
		return checkLines(ctx, reader, key, before, "allocation", h.Basis, h.Refund())
	case h.Basis.Type == settlements.WorkOrder:
		return allocateWorkOrder(ctx, reader, d, key)
	}

	left, err := balancesWithout(ctx, key, d.GetID())
	if err != nil {
		return err
	}
	open, err := openOf(ctx, reader, location, left)
	if err != nil {
		return err
	}
	// A basis of other settlements is only where the payment came from: the
	// user has changed the parties or the operation since.
	basis := h.Basis
	if !basis.IsZero() {
		documents, err := reader.Documents(ctx, []entity.TypedRef{basis})
		if err != nil {
			return err
		}
		if document, ok := documents[basis]; !ok || !side.Keeps(basis.Type) || !document.settles(key) {
			basis = entity.TypedRef{}
		} else if document.Supplies {
			return customer_order.RefusePayment()
		}
	}
	if h.Refund() {
		d.SetAllocation(mode, settlements.Refund(h.Amount, basis, open))
	} else {
		d.SetAllocation(mode, settlements.Payment(h.Amount, types.DateOf(d.GetDate(), location), basis, open))
	}
	return nil
}

// SaveInvoice runs before an invoice is saved, once its total is calculated:
// it fills the day to pay by and takes the advances that pay the invoice.
// stored is the invoice as it is stored, nil for a new one.
func SaveInvoice(ctx context.Context, reader Reader, d, stored Invoice) error {
	location, err := customer_settlements.Register.Location(ctx)
	if err != nil {
		return err
	}
	day := func(d Invoice) types.Date { return types.DateOf(d.GetDate(), location) }
	expected := func(d Invoice) (types.Date, error) {
		contract := d.SettlementParties().ContractID
		if contract == nil {
			return day(d), nil
		}
		term, err := reader.PaymentTerm(ctx, *contract)
		return day(d).AddDays(term), err
	}

	terms := d.SettlementTerms()
	key := keyOf(terms.Side, d.SettlementParties())
	// The due day the form sends back is still the calculated one when it is
	// what the stored contract and day gave.
	recalculate := terms.DueDate == nil || terms.DueDate.IsZero()
	if stored != nil && !recalculate && (day(stored) != day(d) || keyOf(terms.Side, stored.SettlementParties()).ContractID != key.ContractID) {
		calculated, err := expected(stored)
		if err != nil {
			return err
		}
		recalculate = *terms.DueDate == calculated
	}
	if recalculate {
		due, err := expected(d)
		if err != nil {
			return err
		}
		d.SetDueDate(due)
	} else if terms.DueDate.Before(day(d)) {
		return apperror.NewValidation("Срок оплаты не может быть раньше даты накладной").WithDetail("field", "dueDate")
	}
	return spreadInvoice(ctx, reader, d, stored, key, location)
}

// invoiceInputs are what the offset of an invoice depends on, besides what it
// has of each order.
type invoiceInputs struct {
	key   settlements.Key
	mode  settlements.Mode
	total types.MinorUnits
	day   types.Date
}

func spreadInvoice(ctx context.Context, reader Reader, d, stored Invoice, key settlements.Key, location *time.Location) error {
	terms := d.SettlementTerms()
	inputs := func(d Invoice) invoiceInputs {
		terms := d.SettlementTerms()
		return invoiceInputs{key: keyOf(terms.Side, d.SettlementParties()), mode: terms.Mode, total: terms.Total, day: types.DateOf(d.GetDate(), location)}
	}
	var before []settlements.Line
	same := false
	if stored != nil {
		var err error
		if before, err = reader.Prepayment(ctx, d.GetDocumentType(), d.GetID()); err != nil {
			return err
		}
		// stored is a header: the orders of a receipt are in its lines.
		orders := stored.SettlementTerms().Orders
		if terms.Side == settlements.Suppliers {
			if orders, err = reader.ReceivedOrders(ctx, d.GetID()); err != nil {
				return err
			}
		}
		same = inputs(d) == inputs(stored) && maps.Equal(terms.Orders, orders)
	}
	mode, spread := settlements.Resolve(terms.Mode, terms.Prepayment, before, d.IsPosted(), same)
	switch {
	case mode == settlements.Manual:
		d.SetPrepayment(mode, terms.Prepayment)
		return checkLines(ctx, reader, key, terms.Prepayment, "prepayment", entity.TypedRef{}, false)
	case !spread:
		d.SetPrepayment(mode, before)
		return nil
	}

	left, err := balancesWithout(ctx, key, d.GetID())
	if err != nil {
		return err
	}
	// What has been paid by the invoice's own payments needs no advance. They
	// are below zero without the invoice's debt.
	limit := terms.Total + min(left[settlements.Position{Kind: settlements.Debt, Document: terms.Document}], 0)
	for position := range left {
		if position.Kind != settlements.Advance {
			delete(left, position)
		}
	}
	open, err := openOf(ctx, reader, location, left)
	if err != nil {
		return err
	}
	d.SetPrepayment(mode, settlements.Prepayment(limit, terms.Orders, open))
	return nil
}

// Check runs in the posting transaction: the documents of the lines may have
// changed since the document was saved.
func Check(ctx context.Context, reader Reader, d posting.Postable) error {
	switch doc := d.(type) {
	case Payment:
		h := doc.Payment()
		if side, ok := h.Side(); ok {
			return checkLines(ctx, reader, keyOf(side, h.Parties()), h.Allocation, "allocation", h.Basis, h.Refund())
		}
	case Invoice:
		terms := doc.SettlementTerms()
		return checkLines(ctx, reader, keyOf(terms.Side, doc.SettlementParties()), terms.Prepayment, "prepayment", entity.TypedRef{}, false)
	}
	return nil
}
