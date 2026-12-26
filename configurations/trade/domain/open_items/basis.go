package open_items

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// SourceReaders tells whether the reader of the context may see what a
// payment is filled from: the fields of the basis, which comes with the
// hidden ones empty, and the balances of the settlement register for the
// organization. The configuration implements it over the platform's read access.
type SourceReaders interface {
	goods_issue.LineReaders
	MayReadSettlements(ctx context.Context, side settlements.Side, organization id.ID) (bool, error)
	MayReadFields(ctx context.Context, document string, fields ...string) bool
}

// Settling is a payment entered on a basis.
type Settling[T any] interface {
	*T
	payments.Document
}

// ForIssue fills a payment of what the customer still owes for the issue.
func ForIssue[T any, P Settling[T]](readers SourceReaders) func(context.Context, *goods_issue.GoodsIssue, P) error {
	return func(ctx context.Context, issue *goods_issue.GoodsIssue, payment P) error {
		parties := issue.SettlementParties()
		if err := maySettle(ctx, readers, settlements.Customers, goods_issue.Definition.Key, parties.OrganizationID, "payer_id", "customer_id"); err != nil {
			return err
		}
		return forInvoice(ctx, issue, payments.CustomerPayment, payment)
	}
}

// ForReceipt fills a payment of what the supplier is still owed for the receipt.
func ForReceipt[T any, P Settling[T]](readers SourceReaders) func(context.Context, *goods_receipt.GoodsReceipt, P) error {
	return func(ctx context.Context, receipt *goods_receipt.GoodsReceipt, payment P) error {
		parties := receipt.SettlementParties()
		if err := maySettle(ctx, readers, settlements.Suppliers, goods_receipt.Definition.Key, parties.OrganizationID, "supplier_id"); err != nil {
			return err
		}
		return forInvoice(ctx, receipt, payments.SupplierPayment, payment)
	}
}

func forInvoice(ctx context.Context, invoice Invoice, operation string, payment payments.Document) error {
	terms := invoice.SettlementTerms()
	debt, err := left(ctx, terms.Side, settlements.Position{Kind: settlements.Debt, Document: terms.Document})
	if err != nil {
		return err
	}
	if debt <= 0 {
		return apperror.NewValidation("По накладной нечего оплачивать: она уже оплачена или не проведена")
	}
	fill(payment, keyOf(terms.Side, invoice.SettlementParties()), operation, debt)
	return nil
}

// ForOrder fills a prepayment of what the order has not shipped yet, less
// the advance it already has.
func ForOrder[T any, P Settling[T]](readers SourceReaders) func(context.Context, *customer_order.CustomerOrder, P) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, payment P) error {
		if err := mayPrepay(ctx, readers, order, "posted", "status", "total_amount", "goods.quantity", "goods.price", "goods.amount", "goods.vat_amount", "goods.total"); err != nil {
			return err
		}
		if !order.IsPosted() || order.Status.Closed() {
			return apperror.NewValidation("Предоплату можно ввести по проведённому заказу, который ещё не закрыт")
		}
		// An open order awaits nothing in the register yet: all of it is ahead.
		amount := order.TotalAmount
		if order.Status == order_state.InProgress {
			var err error
			if amount, err = goods_issue.UnshippedTotal(ctx, readers, order); err != nil {
				return err
			}
		}
		if amount <= 0 {
			return apperror.NewValidation("Заказ уже отгружен. Оплату введите на основании накладной")
		}
		advance, err := orderAdvance(ctx, order)
		if err != nil {
			return err
		}
		if amount -= advance; amount <= 0 {
			return apperror.NewValidation("Неотгруженная часть заказа уже оплачена авансом")
		}
		fill(payment, keyOf(settlements.Customers, order.SettlementParties()), payments.CustomerPayment, amount)
		return nil
	}
}

// RefundOrder fills a refund of the advance the order has.
func RefundOrder[T any, P Settling[T]](readers SourceReaders) func(context.Context, *customer_order.CustomerOrder, P) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, payment P) error {
		if err := mayPrepay(ctx, readers, order); err != nil {
			return err
		}
		advance, err := orderAdvance(ctx, order)
		if err != nil {
			return err
		}
		if advance <= 0 {
			return apperror.NewValidation("Под заказ нет аванса, который можно вернуть")
		}
		fill(payment, keyOf(settlements.Customers, order.SettlementParties()), payments.CustomerRefund, advance)
		return nil
	}
}

func mayPrepay(ctx context.Context, readers SourceReaders, order *customer_order.CustomerOrder, fields ...string) error {
	fields = append(fields, "payer_id", "customer_id")
	return maySettle(ctx, readers, settlements.Customers, customer_order.Definition.Key, order.OrganizationID, fields...)
}

// maySettle refuses a reader who may not see all the draft is filled from:
// without the hidden contract it would settle something else.
func maySettle(ctx context.Context, readers SourceReaders, side settlements.Side, document string, organization *id.ID, fields ...string) error {
	forbidden := apperror.NewForbidden("Нет прав видеть расчёты или реквизиты документа, по которым заполняется оплата")
	if organization == nil || !readers.MayReadFields(ctx, document, append(fields, "organization_id", "contract_id", "currency_id")...) {
		return forbidden
	}
	may, err := readers.MayReadSettlements(ctx, side, *organization)
	if err == nil && !may {
		err = forbidden
	}
	return err
}

func orderAdvance(ctx context.Context, order *customer_order.CustomerOrder) (types.MinorUnits, error) {
	balance, err := left(ctx, settlements.Customers, settlements.Position{Kind: settlements.Advance, Document: entity.NewTypedRef(settlements.CustomerOrder, order.ID)})
	return -balance, err
}

// left is the balance of a document's position.
func left(ctx context.Context, side settlements.Side, position settlements.Position) (types.MinorUnits, error) {
	rows, err := balances(ctx, side, accumulation.Filter{"kind": position.Kind, "settlement_document": position.Document})
	if err != nil {
		return 0, err
	}
	var balance types.MinorUnits
	for _, r := range rows {
		balance += r.amount
	}
	return balance, nil
}

func fill(payment payments.Document, key settlements.Key, operation string, amount types.MinorUnits) {
	h := payments.Header{Operation: operation, OrganizationID: new(key.OrganizationID), CounterpartyID: new(key.CounterpartyID), CurrencyID: key.CurrencyID, Amount: amount}
	if !id.IsNil(key.ContractID) {
		h.ContractID = new(key.ContractID)
	}
	payment.SetSettlement(h)
}
