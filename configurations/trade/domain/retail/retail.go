// Package retail holds the domain rules shared by retail shifts, receipts,
// KKM cash operations and shift reconciliation.
package retail

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Domain business rule codes for retail operations.
const (
	CodeShiftAlreadyOpen    = "TRADE_RETAIL_SHIFT_ALREADY_OPEN"
	CodeShiftClosed         = "TRADE_RETAIL_SHIFT_CLOSED"
	CodeShiftHasDrafts      = "TRADE_RETAIL_SHIFT_HAS_DRAFTS"
	CodeShiftCashMismatch   = "TRADE_RETAIL_SHIFT_CASH_MISMATCH"
	CodeShiftHasOperations  = "TRADE_RETAIL_SHIFT_HAS_OPERATIONS"
	CodePosRegisterInactive = "TRADE_POS_REGISTER_INACTIVE"
	CodeReturnExceeded      = "TRADE_RETAIL_RETURN_EXCEEDED"
	CodeReceiptHasReturns   = "TRADE_RETAIL_RECEIPT_HAS_RETURNS"
	CodeOptionInUse         = "TRADE_RETAIL_OPTION_IN_USE"
)

// ShiftStatus is the lifecycle state of a retail shift.
type ShiftStatus string

const (
	ShiftOpen   ShiftStatus = "open"
	ShiftClosed ShiftStatus = "closed"
)

// ReceiptOperation is what a retail receipt represents.
type ReceiptOperation string

const (
	// OperationSale is a retail sale of goods, services or works.
	OperationSale ReceiptOperation = "sale"
	// OperationReturn is a retail return referencing an earlier sale receipt.
	OperationReturn ReceiptOperation = "return"
	// OperationWorkOrderPayment takes payment for a work order without
	// duplicating its realization (sales/stock stay on the work order).
	OperationWorkOrderPayment ReceiptOperation = "work_order_payment"
	// OperationWorkOrderRefund refunds a work order payment/advance.
	OperationWorkOrderRefund ReceiptOperation = "work_order_refund"
)

func (o ReceiptOperation) IsSaleOrReturn() bool {
	return o == OperationSale || o == OperationReturn
}

func (o ReceiptOperation) IsWorkOrder() bool {
	return o == OperationWorkOrderPayment || o == OperationWorkOrderRefund
}

func (o ReceiptOperation) IsRefund() bool {
	return o == OperationReturn || o == OperationWorkOrderRefund
}

func (o ReceiptOperation) Valid() bool {
	return o.IsSaleOrReturn() || o.IsWorkOrder()
}

// PaymentMethod is how a retail receipt is paid or refunded.
type PaymentMethod string

const (
	PaymentCash PaymentMethod = "cash"
	PaymentCard PaymentMethod = "card"
	PaymentSBP  PaymentMethod = "sbp"
)

func (m PaymentMethod) Valid() bool {
	switch m {
	case PaymentCash, PaymentCard, PaymentSBP:
		return true
	default:
		return false
	}
}

// CashOperationKind is a cash-in or cash-out on a KKM cash register.
type CashOperationKind string

const (
	CashDeposit    CashOperationKind = "deposit"
	CashWithdrawal CashOperationKind = "withdrawal"
)

func (k CashOperationKind) Valid() bool {
	return k == CashDeposit || k == CashWithdrawal
}

// PosAccount returns the funds register account ref for a KKM cash register.
func PosAccount(posRegisterID id.ID) entity.TypedRef {
	return entity.NewTypedRef(payments.PosRegister, posRegisterID)
}

// CashDeskAccount returns the funds register account ref for a main cash desk.
func CashDeskAccount(cashDeskID id.ID) entity.TypedRef {
	return entity.NewTypedRef(payments.CashDesk, cashDeskID)
}

// PaymentSplit holds amounts split by payment method.
type PaymentSplit struct {
	Cash types.MinorUnits
	Card types.MinorUnits
	SBP  types.MinorUnits
}

func (s PaymentSplit) Total() types.MinorUnits { return s.Cash + s.Card + s.SBP }

// ShiftTotals are the reconciled shift figures calculated from all posted
// receipts and KKM cash operations belonging to a shift.
type ShiftTotals struct {
	OpeningCash           types.MinorUnits
	ClosingCash           types.MinorUnits
	SalesCash             types.MinorUnits
	SalesCard             types.MinorUnits
	SalesSBP              types.MinorUnits
	ReturnsCash           types.MinorUnits
	ReturnsCard           types.MinorUnits
	ReturnsSBP            types.MinorUnits
	WorkOrderCash         types.MinorUnits
	WorkOrderCard         types.MinorUnits
	WorkOrderSBP          types.MinorUnits
	WorkOrderRefundCash   types.MinorUnits
	WorkOrderRefundCard   types.MinorUnits
	WorkOrderRefundSBP    types.MinorUnits
	CashIn                types.MinorUnits
	CashOut               types.MinorUnits
	TotalCash             types.MinorUnits
	TotalCard             types.MinorUnits
	TotalSBP              types.MinorUnits
	TotalAmount           types.MinorUnits
	ReceiptCount          int
}

// Reconcile computes net totals by payment method and expected closing cash
// in the KKM drawer from the raw shift figures.
func (t *ShiftTotals) Reconcile() error {
	t.TotalCash = t.SalesCash + t.WorkOrderCash - t.ReturnsCash - t.WorkOrderRefundCash
	t.TotalCard = t.SalesCard + t.WorkOrderCard - t.ReturnsCard - t.WorkOrderRefundCard
	t.TotalSBP = t.SalesSBP + t.WorkOrderSBP - t.ReturnsSBP - t.WorkOrderRefundSBP
	t.TotalAmount = t.TotalCash + t.TotalCard + t.TotalSBP
	t.ClosingCash = t.OpeningCash + t.TotalCash + t.CashIn - t.CashOut
	if t.ClosingCash < 0 {
		return apperror.NewBusinessRule(CodeShiftCashMismatch, "Расчётный остаток наличных в кассе ККМ на конец смены стал отрицательным")
	}
	return nil
}

// ReturnKey identifies the exact item, characteristic and series sold on a
// retail receipt so returns cannot exceed sold quantities or substitute batches.
type ReturnKey struct {
	ItemID           id.ID
	CharacteristicID id.ID
	SeriesID         id.ID
}

// CheckReturnQuantities checks that returning requested quantities does not
// exceed the remaining returnable quantities from an original sale receipt
// per (item, characteristic, series).
func CheckReturnQuantities(sold, alreadyReturned, requested map[ReturnKey]types.Quantity) error {
	for key, qty := range requested {
		avail := sold[key] - alreadyReturned[key]
		if qty > avail {
			return apperror.NewBusinessRule(CodeReturnExceeded, "Количество возврата превышает оставшееся количество по позиции/партии в исходном чеке продажи")
		}
	}
	return nil
}
