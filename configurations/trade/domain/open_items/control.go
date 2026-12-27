package open_items

import (
	"context"
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
)

// ControlCustomers is the control of the customer settlements register
// (Register.Control): no debt is paid and no advance is spent by more than
// there is. The document of a payment keeps what it settles, so an invoice
// that was paid is changed after its payments are, and the refusal names them.
func ControlCustomers(reader Reader) func(context.Context, posting.Postable, []customer_settlements.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []customer_settlements.Movement) error {
		rows, _ := rowsOf(balances, nil, customerRow)
		if err := checkWorkBalances(ctx, reader, doc, rows); err != nil {
			return err
		}
		return checkSigns(ctx, reader, customer_settlements.Register.Present, doc, rows)
	}
}

// ControlSuppliers is ControlCustomers for the suppliers.
func ControlSuppliers(reader Reader) func(context.Context, posting.Postable, []supplier_settlements.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []supplier_settlements.Movement) error {
		rows, _ := rowsOf(balances, nil, supplierRow)
		return checkSigns(ctx, reader, supplier_settlements.Register.Present, doc, rows)
	}
}

type present func(context.Context, []entity.TypedRef) (map[entity.TypedRef]domain.RefResolveResult, error)

func checkSigns(ctx context.Context, reader Reader, name present, doc posting.Postable, balances []row) error {
	for _, b := range balances {
		if b.position.Kind == settlements.Debt && b.amount < 0 || b.position.Kind == settlements.Advance && b.amount > 0 {
			return overdrawn(ctx, reader, name, doc, b)
		}
	}
	return nil
}

// maxNamed keeps the message readable.
const maxNamed = 5

// overdrawn names what is overdrawn and the documents in the way: those that
// paid the debt, or spent the advance. It tells no sums, and of a document
// the user may not read only that there is one.
func overdrawn(ctx context.Context, reader Reader, name present, doc posting.Postable, b row) error {
	direction := entity.RecordTypeExpense
	if b.position.Kind == settlements.Advance {
		direction = entity.RecordTypeReceipt
	}
	movers, err := reader.Movers(ctx, b.key, b.position, direction, doc.GetID())
	if err != nil {
		return err
	}
	refs := movers
	if !b.position.Document.IsZero() {
		refs = append([]entity.TypedRef{b.position.Document}, movers...)
	}
	named, err := name(ctx, refs)
	if err != nil {
		return err
	}

	message := whatIsOverdrawn(b.position, named)
	var numbers []string
	var links []apperror.ObjectLink
	if document, ok := named[b.position.Document]; ok && b.position.Document.ID != doc.GetID() {
		links = append(links, apperror.ObjectLink{Name: document.Presentation, URL: document.URL()})
	}
	readable := 0
	for _, mover := range movers {
		document, ok := named[mover]
		if !ok {
			continue
		}
		if readable++; readable > maxNamed {
			continue
		}
		number := document.Number
		if number == "" {
			number = document.Presentation
		}
		numbers = append(numbers, number)
		links = append(links, apperror.ObjectLink{Name: number, URL: document.URL()})
	}
	switch hidden := len(movers) - readable; {
	case len(movers) == 0:
		message += ". Уменьшите сумму в этом документе"
	case readable == 0:
		message += ". Сначала нужно изменить документы, к которым у вас нет доступа"
	default:
		message += ". Сначала измените или отмените: " + strings.Join(numbers, ", ")
		if readable > maxNamed {
			message += fmt.Sprintf(" и ещё %d", readable-maxNamed)
		}
		if hidden > 0 {
			message += ". Есть и документы, к которым у вас нет доступа"
		}
	}
	if spreadsItself(doc) {
		message += ". Или запишите этот документ ещё раз: распределение рассчитается по текущим остаткам"
	}
	refusal := apperror.NewBusinessRule(settlements.CodeOverdrawn, message)
	if len(links) > 0 {
		refusal = refusal.WithObjects(links...)
	}
	return refusal
}

func whatIsOverdrawn(position settlements.Position, named map[entity.TypedRef]domain.RefResolveResult) string {
	document := named[position.Document].Presentation
	if position.Document.Type == settlements.WorkOrder {
		if document == "" {
			document = "Заказ-наряд"
		}
		if position.Kind == settlements.Advance {
			return document + " — зачтено и возвращено больше полученного аванса"
		}
		return document + " — оплата превысит остаток долга"
	}
	if position.Kind == settlements.Advance {
		switch {
		case position.Document.IsZero():
			return "Аванс без заказа: зачтено и возвращено больше, чем получено"
		case document == "":
			document = "Аванс под заказ"
		}
		return document + ": зачтено и возвращено больше, чем получено аванса"
	}
	switch {
	case position.Document.IsZero():
		return "Долг без накладной: оплачено больше, чем он есть"
	case document == "":
		document = "Накладная"
	}
	return document + ": оплата и зачёт аванса станут больше её суммы"
}

// spreadsItself reports whether saving the document again would spread it
// anew: it was saved in Auto and the balances have changed since.
func spreadsItself(doc posting.Postable) bool {
	if doc.IsPosted() {
		return false
	}
	switch d := doc.(type) {
	case Payment:
		return d.Payment().Mode == settlements.Auto
	case Invoice:
		return d.SettlementTerms().Mode == settlements.Auto
	}
	return false
}

// Order is an order of a customer or to a supplier, paid for in advance.
type Order interface {
	settlement_parties.Document
	GetID() id.ID
}

// GuardOrder refuses to give an order with an advance to another
// organization, counterparty, contract or currency than those it is stored
// with: the money was paid under the stored ones and an invoice of the others
// could not use it. Unposting and closing the order are allowed, as they do
// not make the money disappear.
func GuardOrder(ctx context.Context, side settlements.Side, order, stored Order) error {
	if keyOf(side, order.SettlementParties()) == keyOf(side, stored.SettlementParties()) {
		return nil
	}
	advance, err := orderAdvance(ctx, side, order.GetID())
	if err != nil {
		return err
	}
	if advance == 0 {
		return nil
	}
	message := "Под заказ получен аванс, поэтому организацию, плательщика, договор и валюту заказа изменить нельзя. Сначала верните аванс или измените оплату"
	if side == settlements.Suppliers {
		message = "Под заказ выдан аванс, поэтому организацию, поставщика, договор и валюту заказа изменить нельзя. Сначала оформите возврат аванса или измените оплату"
	}
	return apperror.NewBusinessRule(settlements.CodeOrderHasAdvance, message)
}
