// Package settlements holds what settlements by document consist of: the
// positions a counterparty owes or has paid in advance, and how a payment or
// an invoice is spread over them. It reads nothing: domain/open_items brings
// it the balances of the settlement registers, which declare their
// dimensions with the types of this package.
package settlements

import (
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Kind tells a debt from an advance. It is a dimension of the registers and
// not only the sign of the balance: a debt without an invoice and an advance
// without an order would pay each other off unnoticed otherwise.
type Kind string

const (
	Debt    Kind = "debt"
	Advance Kind = "advance"
)

// Mode says who spreads a document's sum over the positions.
type Mode string

const (
	// Auto leaves it to the server.
	Auto Mode = "auto"
	// Manual keeps the user's lines.
	Manual Mode = "manual"
)

// The documents settlements are kept by, by the entity names of their
// definitions: the documents import this package.
const (
	WorkOrder     = "WorkOrder"
	GoodsIssue    = "GoodsIssue"
	GoodsReceipt  = "GoodsReceipt"
	CustomerOrder = "CustomerOrder"
	SupplierOrder = "SupplierOrder"
)

const (
	// CodeOverdrawn refuses a posting that leaves a debt paid, or an advance
	// spent, by more than there is.
	CodeOverdrawn = "TRADE_SETTLEMENT_OVERDRAWN"
	// CodeDocumentMismatch refuses a line of another party's document.
	CodeDocumentMismatch = "TRADE_SETTLEMENT_DOCUMENT_MISMATCH"
	// CodeOrderHasAdvance keeps the parties of an order money came for.
	CodeOrderHasAdvance = "TRADE_ORDER_HAS_ADVANCE"
)

// Side is whom the settlements are with.
type Side int

const (
	Customers Side = iota + 1
	Suppliers
)

// invoice is the document a debt of the side is for.
func (s Side) invoice() string {
	if s == Suppliers {
		return GoodsReceipt
	}
	return GoodsIssue
}

// Order is the document an advance of the side is for.
func (s Side) Order() string {
	if s == Suppliers {
		return SupplierOrder
	}
	return CustomerOrder
}

// Keeps reports whether settlements of the side are kept by documents of the
// type: a customer may be a supplier too, and their documents are not mixed.
func (s Side) Keeps(documentType string) bool {
	return s == Customers && documentType == WorkOrder || documentType == s.invoice() || documentType == s.Order()
}

func isOrder(documentType string) bool {
	return documentType == CustomerOrder || documentType == SupplierOrder
}

// Key is whose settlements they are; a nil contract is settlements without one.
type Key struct {
	Side                                                   Side
	OrganizationID, CounterpartyID, ContractID, CurrencyID id.ID
}

// Position is what is owed or paid in advance: for a document, or without
// one. The debt of an invoice and the advance of an order name them.
type Position struct {
	Kind     Kind
	Document entity.TypedRef
}

// Open is a position with something left to settle.
type Open struct {
	Position
	// Amount is above zero for a debt and an advance alike.
	Amount types.MinorUnits
	// Date and Number are the document's, Day the calendar day of Date in the
	// tenant's time zone, Due the invoice's day to pay by.
	Date     time.Time
	Day, Due types.Date
	Number   string
	// Closed tells an order that awaits nothing more.
	Closed bool
}

// Line is a part of a payment, the row of its table part «Расшифровка
// платежа» (doc_*__allocation).
type Line struct {
	LineID             id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo             int              `db:"line_no" json:"lineNo" meta:"label:№"`
	Kind               Kind             `db:"kind" json:"kind" meta:"label:Тип расчётов"`
	SettlementDocument entity.TypedRef  `db:"settlement_document" json:"settlementDocument" meta:"label:Документ расчётов,refs:goods_issue|goods_receipt|customer_order|supplier_order|work_order"`
	Amount             types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма"`
}

// Position is what the line settles.
func (l Line) Position() Position { return Position{Kind: l.Kind, Document: l.SettlementDocument} }

// Same reports whether the lines settle the same positions with the same
// amounts in the same order.
func Same(a, b []Line) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Position() != b[i].Position() || a[i].Amount != b[i].Amount {
			return false
		}
	}
	return true
}

// Sum adds the lines up; every amount must be above zero.
func Sum(lines []Line, field string) (types.MinorUnits, error) {
	var sum types.MinorUnits
	for i, line := range lines {
		if line.Amount <= 0 {
			return 0, lineError(i, field, "amount", "сумма должна быть больше нуля")
		}
		if sum += line.Amount; sum < 0 {
			return 0, apperror.NewValidation("Сумма строк превышает допустимое значение").WithDetail("field", field)
		}
	}
	return sum, nil
}

// ValidatePayment checks the lines of a payment of amount without reading
// storage: what they may settle and that they add up to the payment. A
// refund returns an advance or creates debt. Only a closed work order
// can have its own debt restored by a refund.
func ValidatePayment(side Side, refund bool, amount types.MinorUnits, lines []Line) error {
	const field = "allocation"
	for i, line := range lines {
		switch document := line.SettlementDocument.Type; {
		case line.Kind != Debt && line.Kind != Advance:
			return lineError(i, field, "kind", "выберите тип расчётов")
		case document == "" || document == WorkOrder && side == Customers:
			// Work orders accept both a deposit and a receivable. The transaction
			// checks which kind applies to the current stage.
		case line.Kind == Debt && refund:
			return lineError(i, field, "settlementDocument", "возврат не погашает долг по накладной, оставьте документ пустым")
		case line.Kind == Debt && document != side.invoice():
			return lineError(i, field, "settlementDocument", "для долга выберите "+map[Side]string{Customers: "расходную", Suppliers: "приходную"}[side]+" накладную")
		case line.Kind == Advance && document != side.Order():
			return lineError(i, field, "settlementDocument", "для аванса выберите заказ "+map[Side]string{Customers: "покупателя", Suppliers: "поставщику"}[side])
		}
	}
	sum, err := Sum(lines, field)
	if err != nil {
		return err
	}
	if sum != amount {
		return apperror.NewValidation("Сумма строк расшифровки должна быть равна сумме документа").WithDetail("field", field)
	}
	return nil
}

func lineError(i int, part, column, text string) error {
	return apperror.NewValidation(fmt.Sprintf("Строка %d: %s", i+1, text)).WithDetail("field", fmt.Sprintf("%s[%d].%s", part, i, column))
}

// Resolve decides how the document being saved spreads its sum and returns
// whether the server is to spread it now. Lines the user has entered or
// changed turn the mode to Manual, so an edit is never lost. In Auto the
// server spreads the sum of a document that is not posted, or whose inputs
// have changed; otherwise the stored lines stay, so that a new comment does
// not move the settlements of a posted document.
func Resolve(mode Mode, given, stored []Line, posted, sameInputs bool) (Mode, bool) {
	if mode == "" {
		mode = Auto
	}
	if len(given) > 0 && !Same(given, stored) {
		mode = Manual
	}
	return mode, mode == Auto && (!posted || !sameInputs)
}

// Terms are an invoice as its settlements see it: what it is owed, until
// when, and which advances pay it.
type Terms struct {
	Side Side
	// Document is the invoice itself.
	Document entity.TypedRef
	Total    types.MinorUnits
	// Orders is how much of Total is for each order the invoice ships or
	// brings; a receipt may bring several.
	Orders     map[entity.TypedRef]types.MinorUnits
	Mode       Mode
	Prepayment []Line
	DueDate    *types.Date
}

// Validate checks that the advances do not pay more than the invoice is
// for; field names the invoice's own field for them.
func (t Terms) Validate(field string) error {
	sum, err := Sum(t.Prepayment, field)
	if err != nil {
		return err
	}
	if sum > t.Total {
		return apperror.NewValidation("Зачёт аванса не может быть больше суммы накладной").WithDetail("field", field)
	}
	return nil
}
