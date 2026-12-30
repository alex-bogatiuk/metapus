package open_items

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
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
		advance, err := orderAdvance(ctx, settlements.Customers, order.ID)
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

// ForSupplierOrder fills a prepayment to the supplier of what has not arrived
// by the order yet, less the advance it already has. awaited tells whether the
// reader may see what the order's lines await.
func ForSupplierOrder[T any, P Settling[T]](readers SourceReaders, awaited goods_receipt.LineReaders) func(context.Context, *supplier_order.SupplierOrder, P) error {
	return func(ctx context.Context, order *supplier_order.SupplierOrder, payment P) error {
		if err := maySettle(ctx, readers, settlements.Suppliers, supplier_order.Definition.Key, order.OrganizationID, "supplier_id", "posted", "status", "vat_mode",
			"goods.quantity", "goods.price", "goods.amount", "goods.vat_amount"); err != nil {
			return err
		}
		if may, err := awaited.MayReadLines(ctx, order.ID, *order.OrganizationID); err != nil {
			return err
		} else if !may {
			return apperror.NewForbidden("Нет прав видеть, что ещё не поступило по заказу поставщику")
		}
		if !order.IsPosted() || order.Status.Closed() {
			return apperror.NewValidation("Предоплату можно ввести по проведённому заказу, который ещё не закрыт")
		}
		amount, awaits, err := supplier_order.AwaitedTotal(ctx, order)
		if err != nil {
			return err
		}
		if !awaits {
			return apperror.NewValidation("По заказу поставщику больше нечего ждать. Оплату введите на основании приходной накладной")
		}
		if amount <= 0 {
			return apperror.NewValidation("В заказе поставщику нет цен на то, что ещё не поступило. Заполните цены, чтобы рассчитать предоплату")
		}
		advance, err := orderAdvance(ctx, settlements.Suppliers, order.ID)
		if err != nil {
			return err
		}
		if amount -= advance; amount <= 0 {
			return apperror.NewValidation("Всё, что ещё не поступило по заказу, уже оплачено авансом")
		}
		fill(payment, keyOf(settlements.Suppliers, order.SettlementParties()), payments.SupplierPayment, amount)
		return nil
	}
}

// RefundOrder fills a refund of the advance the order has.
func RefundOrder[T any, P Settling[T]](readers SourceReaders) func(context.Context, *customer_order.CustomerOrder, P) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, payment P) error {
		if err := mayPrepay(ctx, readers, order); err != nil {
			return err
		}
		advance, err := orderAdvance(ctx, settlements.Customers, order.ID)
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

// InvoiceDebt is what is still owed for the invoice, as it would be without the
// document's own movements.
func InvoiceDebt(ctx context.Context, side settlements.Side, invoice entity.TypedRef, document id.ID) (types.MinorUnits, error) {
	position := settlements.Position{Kind: settlements.Debt, Document: invoice}
	debt, err := left(ctx, side, position)
	if err != nil {
		return 0, err
	}
	own, err := movements(ctx, side, document)
	if err != nil {
		return 0, err
	}
	for _, r := range own {
		if r.position == position {
			debt -= r.amount
		}
	}
	return debt, nil
}

// RefundFree fills a refund of up to amount from the advance the parties of
// the document have without an order. fields are the document's fields the
// draft is filled from, besides those of the settlement itself.
func RefundFree(ctx context.Context, readers SourceReaders, side settlements.Side, document string, parties settlement_parties.Parties, amount types.MinorUnits, payment payments.Document, fields ...string) error {
	if err := maySettle(ctx, readers, side, document, parties.OrganizationID, fields...); err != nil {
		return err
	}
	key := keyOf(side, parties)
	rows, err := balances(ctx, side, accumulation.Filter{
		"organization_id": key.OrganizationID, "counterparty_id": key.CounterpartyID, "contract_id": key.ContractID, "currency_id": key.CurrencyID,
		"kind": settlements.Advance, "settlement_document": entity.TypedRef{},
	})
	if err != nil {
		return err
	}
	var advance types.MinorUnits
	for _, r := range rows {
		advance -= r.amount
	}
	if amount = min(amount, advance); amount <= 0 {
		return apperror.NewValidation("По документу нечего возвращать деньгами: сумма ушла в уменьшение долга, уже возвращена или зачтена в другую накладную")
	}
	operation := payments.CustomerRefund
	if side == settlements.Suppliers {
		operation = payments.SupplierRefund
	}
	fill(payment, key, operation, amount)
	return nil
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

func orderAdvance(ctx context.Context, side settlements.Side, order id.ID) (types.MinorUnits, error) {
	balance, err := left(ctx, side, settlements.Position{Kind: settlements.Advance, Document: entity.NewTypedRef(side.Order(), order)})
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
