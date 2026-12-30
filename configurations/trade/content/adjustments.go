package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/adjustments_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/storage_bin_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// adjusting are the rules of returns and corrections.
var adjusting = adjustments.Rules{Reader: adjustments_repo.Reader{}, Rates: vat_repo.Reader{}, Access: adjustmentAccess{}}

type adjustmentDocs struct {
	salesReturns     *registry.AutoDocument[sales_return.SalesReturn, *sales_return.SalesReturn]
	salesCorrections *registry.AutoDocument[sales_correction.SalesCorrection, *sales_correction.SalesCorrection]
}

// registerAdjustments declares the returns and the corrections of invoices,
// what they are entered on the basis of and the refunds entered on theirs.
func registerAdjustments(reg *registry.Registry, binsEnabled bins.Enabled, analyticsOpts analyticsOptions) adjustmentDocs {
	salesReturns := registry.Document[sales_return.SalesReturn](registry.Presentation{
		Singular: "Возврат от покупателя", Plural: "Возвраты от покупателей", NewLabel: "Новый возврат от покупателя", Genitive: "возврат от покупателя",
		GenitivePlural: "возвратов от покупателей",
		Description:    "Товары расходной накладной, которые покупатель вернул на склад. Цена и НДС берутся из накладной. Детали заказ-наряда возвращают через наряд: откройте его и оформите возврат из цеха.",
	}).FillPart("goods", "Заполнить по накладной", fillAdjustment[*sales_return.SalesReturn]).
		Print(printforms.SalesReturn, printforms.SalesReturnForm).
		Configure(func(s *domain.BaseDocumentService[*sales_return.SalesReturn]) {
			configureAdjustment(s, "doc_sales_returns__goods", binsEnabled, analyticsOpts)
		})
	reg.RegisterDocument(salesReturnRegistration{salesReturns})
	reg.RegisterDocument(purchaseReturnRegistration{registry.Document[purchase_return.PurchaseReturn](registry.Presentation{
		Singular: "Возврат поставщику", Plural: "Возвраты поставщикам", NewLabel: "Новый возврат поставщику", Genitive: "возврат поставщику",
		GenitivePlural: "возвратов поставщикам",
		Description:    "Товары приходной накладной, которые отдали обратно поставщику. Вернуть можно только свободный остаток склада: резервы под заказы не уменьшаются.",
	}).FillPart("goods", "Заполнить по накладной", fillAdjustment[*purchase_return.PurchaseReturn]).
		Print(printforms.PurchaseReturn, printforms.PurchaseReturnForm).
		Configure(func(s *domain.BaseDocumentService[*purchase_return.PurchaseReturn]) {
			configureAdjustment(s, "doc_purchase_returns__goods", binsEnabled, analyticsOpts)
		})})
	salesCorrections := registry.Document[sales_correction.SalesCorrection](registry.Presentation{
		Singular: "Корректировка реализации", Plural: "Корректировки реализации", NewLabel: "Новая корректировка реализации", Genitive: "корректировку реализации",
		GenitivePlural: "корректировок реализации",
		Description:    "Новые количество, цена и НДС строк расходной накладной. Сама накладная не меняется. Количество можно только уменьшить: товар вернётся на склад.",
	}).FillPart("goods", "Заполнить по накладной", fillAdjustment[*sales_correction.SalesCorrection]).
		Print(printforms.SalesCorrection, printforms.SalesCorrectionForm).
		Configure(func(s *domain.BaseDocumentService[*sales_correction.SalesCorrection]) {
			configureAdjustment(s, "doc_sales_corrections__goods", binsEnabled, analyticsOpts)
		})
	reg.RegisterDocument(salesCorrectionRegistration{salesCorrections})
	reg.RegisterDocument(purchaseCorrectionRegistration{registry.Document[purchase_correction.PurchaseCorrection](registry.Presentation{
		Singular: "Корректировка поступления", Plural: "Корректировки поступления", NewLabel: "Новая корректировка поступления", Genitive: "корректировку поступления",
		GenitivePlural: "корректировок поступления",
		Description:    "Новые количество, цена и НДС строк приходной накладной. Новая цена войдёт в себестоимость при закрытии месяца, в том числе уже проданного товара.",
	}).FillPart("goods", "Заполнить по накладной", fillAdjustment[*purchase_correction.PurchaseCorrection]).
		Print(printforms.PurchaseCorrection, printforms.PurchaseCorrectionForm).
		Configure(func(s *domain.BaseDocumentService[*purchase_correction.PurchaseCorrection]) {
			configureAdjustment(s, "doc_purchase_corrections__goods", binsEnabled, analyticsOpts)
		})})

	reg.RegisterBasis(registry.Basis("Возврат от покупателя", func(ctx context.Context, _ *goods_issue.GoodsIssue, target *sales_return.SalesReturn) error {
		return adjusting.Fill(ctx, target)
	}))
	reg.RegisterBasis(registry.Basis("Корректировка реализации", func(ctx context.Context, _ *goods_issue.GoodsIssue, target *sales_correction.SalesCorrection) error {
		return adjusting.Fill(ctx, target)
	}))
	reg.RegisterBasis(registry.Basis("Возврат поставщику", func(ctx context.Context, _ *goods_receipt.GoodsReceipt, target *purchase_return.PurchaseReturn) error {
		return adjusting.Fill(ctx, target)
	}))
	reg.RegisterBasis(registry.Basis("Корректировка поступления", func(ctx context.Context, _ *goods_receipt.GoodsReceipt, target *purchase_correction.PurchaseCorrection) error {
		return adjusting.Fill(ctx, target)
	}))

	readers := settlementReaders{}
	reg.RegisterBasis(registry.Basis("Возврат денег из кассы", adjustments.ForRefund[sales_return.SalesReturn, *sales_return.SalesReturn, cash_payment.CashPayment](adjusting, readers, sales_return.Definition.Key)))
	reg.RegisterBasis(registry.Basis("Возврат денег со счёта", adjustments.ForRefund[sales_return.SalesReturn, *sales_return.SalesReturn, bank_payment.BankPayment](adjusting, readers, sales_return.Definition.Key)))
	reg.RegisterBasis(registry.Basis("Возврат денег из кассы", adjustments.ForRefund[sales_correction.SalesCorrection, *sales_correction.SalesCorrection, cash_payment.CashPayment](adjusting, readers, sales_correction.Definition.Key)))
	reg.RegisterBasis(registry.Basis("Возврат денег со счёта", adjustments.ForRefund[sales_correction.SalesCorrection, *sales_correction.SalesCorrection, bank_payment.BankPayment](adjusting, readers, sales_correction.Definition.Key)))
	reg.RegisterBasis(registry.Basis("Возврат денег в кассу", adjustments.ForRefund[purchase_return.PurchaseReturn, *purchase_return.PurchaseReturn, cash_receipt.CashReceipt](adjusting, readers, purchase_return.Definition.Key)))
	reg.RegisterBasis(registry.Basis("Возврат денег на счёт", adjustments.ForRefund[purchase_return.PurchaseReturn, *purchase_return.PurchaseReturn, bank_receipt.BankReceipt](adjusting, readers, purchase_return.Definition.Key)))
	reg.RegisterBasis(registry.Basis("Возврат денег в кассу", adjustments.ForRefund[purchase_correction.PurchaseCorrection, *purchase_correction.PurchaseCorrection, cash_receipt.CashReceipt](adjusting, readers, purchase_correction.Definition.Key)))
	reg.RegisterBasis(registry.Basis("Возврат денег на счёт", adjustments.ForRefund[purchase_correction.PurchaseCorrection, *purchase_correction.PurchaseCorrection, bank_receipt.BankReceipt](adjusting, readers, purchase_correction.Definition.Key)))
	return adjustmentDocs{salesReturns: salesReturns, salesCorrections: salesCorrections}
}

func fillAdjustment[D adjustments.Document](ctx context.Context, doc D) error {
	return adjusting.Fill(ctx, doc)
}

// configureAdjustment completes a document by its invoice ahead of the
// settlement hooks: the parties are the invoice's, not the default ones.
func configureAdjustment[T any, PT interface {
	registry.DocumentModel[T]
	adjustments.Document
	analytics.Document
	AccountingCurrency() *id.ID
}](s *domain.BaseDocumentService[PT], lines string, binsEnabled bins.Enabled, analyticsOpts analyticsOptions) {
	configureAccountingCurrency(s)
	s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error { return adjusting.Save(ctx, doc, nil) })
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error {
		stored, err := s.Repo.GetByID(ctx, doc.GetID())
		if err != nil {
			return err
		}
		return adjusting.Save(ctx, doc, stored)
	})
	configureSettlementHooks(s, settlement_parties_repo.Reader{})
	configureBins(s, storage_bin_repo.StoredIn(lines, "bin_id"), binsEnabled)
	configureAnalytics(s, analytics_repo.StoredIn(lines, true, true), analyticsOpts)
	s.GetHooks().On(domain.TransactionUnpost, func(ctx context.Context, doc PT) error { return adjusting.CheckUnpost(ctx, doc) })
}

// guardAdjusted keeps an invoice as its posted returns and corrections found
// it. It runs after the hooks that complete the invoice.
func guardAdjusted[T any, PT registry.DocumentModel[T]](s *domain.BaseDocumentService[PT], view func(PT) adjustments.Invoice) {
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error { return adjusting.GuardInvoice(ctx, view(doc)) })
}

// invoiceLocks takes the row of the invoice before a return or a correction is
// posted, so that two of them cannot take the same goods back, and refuses to
// unpost an invoice that has them (posting.PostingResourceLocker). It writes
// nothing.
type invoiceLocks struct{}

func (invoiceLocks) Name() string { return "invoice locks" }

func (invoiceLocks) RecordFromSet(context.Context, *posting.MovementSet) error { return nil }

func (invoiceLocks) ReverseMovements(context.Context, id.ID, int) error { return nil }

func (invoiceLocks) LockPostingResources(ctx context.Context, doc posting.Postable) error {
	if d, ok := doc.(adjustments.Document); ok {
		return adjusting.Check(ctx, d)
	}
	return nil
}

func (invoiceLocks) LockReversalResources(ctx context.Context, document id.ID) error {
	invoice, err := adjustments_repo.Reader{}.InvoiceRef(ctx, document)
	if err != nil || invoice.IsZero() {
		return err
	}
	return adjusting.GuardReversal(ctx, invoice)
}

var _ posting.PostingResourceLocker = invoiceLocks{}

// adjustmentAccess answers adjustments.Access by the request's read access.
// Code of the server itself, with no reader in its context, may read invoices.
type adjustmentAccess struct{}

func (adjustmentAccess) MayReadInvoice(ctx context.Context, invoice entity.TypedRef) (bool, error) {
	if _, ok := readaccess.FromContext(ctx); !ok {
		return true, nil
	}
	key, party := goods_issue.Definition.Key, "customer_id"
	if invoice.Type == settlements.GoodsReceipt {
		key, party = goods_receipt.Definition.Key, "supplier_id"
	}
	readable, err := readableWith(ctx, key, []id.ID{invoice.ID}, "organization_id", "contract_id", "warehouse_id", "currency_id", "vat_mode", party,
		"goods.item_id", "goods.quantity", "goods.price", "goods.amount", "goods.vat_rate_id", "goods.vat_amount", "goods.total")
	if apperror.IsForbidden(err) {
		return false, nil
	}
	return len(readable) == 1, err
}

// The registrations below declare the fields behind the movements.
type salesReturnRegistration struct {
	*registry.AutoDocument[sales_return.SalesReturn, *sales_return.SalesReturn]
}

func (salesReturnRegistration) MovementSources() map[string][]string {
	return adjustmentSources(settlements.Customers, false)
}

type purchaseReturnRegistration struct {
	*registry.AutoDocument[purchase_return.PurchaseReturn, *purchase_return.PurchaseReturn]
}

func (purchaseReturnRegistration) MovementSources() map[string][]string {
	return adjustmentSources(settlements.Suppliers, false)
}

type salesCorrectionRegistration struct {
	*registry.AutoDocument[sales_correction.SalesCorrection, *sales_correction.SalesCorrection]
}

func (salesCorrectionRegistration) MovementSources() map[string][]string {
	return adjustmentSources(settlements.Customers, true)
}

type purchaseCorrectionRegistration struct {
	*registry.AutoDocument[purchase_correction.PurchaseCorrection, *purchase_correction.PurchaseCorrection]
}

func (purchaseCorrectionRegistration) MovementSources() map[string][]string {
	return adjustmentSources(settlements.Suppliers, true)
}

func adjustmentSources(side settlements.Side, correction bool) map[string][]string {
	quantity := []string{"goods.quantity"}
	tax := []string{"goods.vat_amount"}
	sums := []string{"goods.amount", "goods.vat_amount", "goods.total", "total_amount", "debt_amount", "refund_amount"}
	if correction {
		quantity = append(quantity, "goods.old_quantity")
		tax = append(tax, "goods.old_vat_amount")
		sums = append(sums, "goods.old_amount", "goods.old_vat_amount", "goods.old_total", "goods.difference")
	}
	sources := map[string][]string{
		"organization_id": {"organization_id"}, "warehouse_id": {"warehouse_id"}, "to_warehouse_id": {},
		"item_id": {"goods.item_id"}, "characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": quantity,
		"customer_order_id": {}, "bin_id": {"goods.bin_id"}, "work_order_id": {}, "work_code": {}, "cost": {},
		"contract_id": {"contract_id"}, "currency_id": {"currency_id", "cost_currency_id"}, "kind": {"debt_amount", "refund_amount"},
		"amount": sums, "vat_amount": tax,
	}
	if side == settlements.Suppliers {
		sources["supplier_id"], sources["counterparty_id"] = []string{"supplier_id"}, []string{"supplier_id"}
		sources["source_document"], sources["settlement_document"] = []string{"goods_receipt_id"}, []string{"goods_receipt_id"}
		sources["vat_amount"] = append([]string{"input_vat"}, tax...)
		return sources
	}
	sources["customer_id"], sources["counterparty_id"] = []string{"customer_id"}, []string{"payer_id", "customer_id"}
	sources["source_document"], sources["settlement_document"] = []string{"goods_issue_id"}, []string{"goods_issue_id"}
	sources["revenue"] = sums
	return sources
}

var (
	_ registry.MovementSourceProvider = salesReturnRegistration{}
	_ registry.MovementSourceProvider = purchaseReturnRegistration{}
	_ registry.MovementSourceProvider = salesCorrectionRegistration{}
	_ registry.MovementSourceProvider = purchaseCorrectionRegistration{}
)
