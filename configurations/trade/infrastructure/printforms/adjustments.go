package printforms

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// The printed forms of returns and corrections of invoices.
var (
	SalesReturnForm        = standardForm("Возврат от покупателя")
	PurchaseReturnForm     = standardForm("Возврат поставщику")
	SalesCorrectionForm    = standardForm("Корректировка реализации")
	PurchaseCorrectionForm = standardForm("Корректировка поступления")
)

func standardForm(label string) printing.PrintFormDef {
	return printing.PrintFormDef{Name: "standard", Label: label, Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard}
}

// invoice is the invoice a document changes.
type invoice struct {
	id            *id.ID
	table, column string
}

func issueRef(ref *id.ID) invoice { return invoice{ref, "doc_goods_issues", "goods_issue_id"} }

func receiptRef(ref *id.ID) invoice { return invoice{ref, "doc_goods_receipts", "goods_receipt_id"} }

// SalesReturn fills the form of a customer's return.
func SalesReturn(ctx context.Context, doc *sales_return.SalesReturn, policy *security.FieldPolicy) (*printing.PrintData, error) {
	return fill(ctx, policy, header{
		title: SalesReturnForm.Label, number: doc.Number, date: doc.Date, invoice: issueRef(doc.GoodsIssueID),
		organization: doc.OrganizationID, customer: &doc.CustomerID, payer: doc.PayerID,
		contract: doc.ContractID, warehouse: doc.WarehouseID, currency: doc.CurrencyID,
		mode: doc.VATMode, total: doc.TotalAmount, signatures: []string{"Сдал", "Принял"},
	}, returned(doc.Goods))
}

// PurchaseReturn fills the form of a return to the supplier.
func PurchaseReturn(ctx context.Context, doc *purchase_return.PurchaseReturn, policy *security.FieldPolicy) (*printing.PrintData, error) {
	return fill(ctx, policy, header{
		title: PurchaseReturnForm.Label, number: doc.Number, date: doc.Date, invoice: receiptRef(doc.GoodsReceiptID),
		organization: doc.OrganizationID, supplier: &doc.SupplierID,
		contract: doc.ContractID, warehouse: doc.WarehouseID, currency: doc.CurrencyID,
		mode: doc.VATMode, total: doc.TotalAmount, signatures: []string{"Отпустил", "Получил"},
	}, returned(doc.Goods))
}

// SalesCorrection fills the form of a corrected sale.
func SalesCorrection(ctx context.Context, doc *sales_correction.SalesCorrection, policy *security.FieldPolicy) (*printing.PrintData, error) {
	return fill(ctx, policy, header{
		title: SalesCorrectionForm.Label, number: doc.Number, date: doc.Date, invoice: issueRef(doc.GoodsIssueID), totalLabel: "Изменение суммы",
		organization: doc.OrganizationID, customer: &doc.CustomerID, payer: doc.PayerID,
		contract: doc.ContractID, warehouse: doc.WarehouseID, currency: doc.CurrencyID,
		mode: doc.VATMode, total: doc.TotalAmount, signatures: []string{"Продавец", "Покупатель"},
	}, corrected(doc.Goods))
}

// PurchaseCorrection fills the form of a corrected receipt.
func PurchaseCorrection(ctx context.Context, doc *purchase_correction.PurchaseCorrection, policy *security.FieldPolicy) (*printing.PrintData, error) {
	return fill(ctx, policy, header{
		title: PurchaseCorrectionForm.Label, number: doc.Number, date: doc.Date, invoice: receiptRef(doc.GoodsReceiptID), totalLabel: "Изменение суммы",
		organization: doc.OrganizationID, supplier: &doc.SupplierID,
		contract: doc.ContractID, warehouse: doc.WarehouseID, currency: doc.CurrencyID,
		mode: doc.VATMode, total: doc.TotalAmount, signatures: []string{"Поставщик", "Покупатель"},
	}, corrected(doc.Goods))
}

func returned(goods []adjustments.ReturnLine) []line {
	lines := make([]line, len(goods))
	for i, l := range goods {
		lines[i] = line{number: i + 1, item: l.ItemID, characteristic: l.CharacteristicID, series: l.SeriesID, quantity: l.Quantity, price: l.Price, amount: l.Amount, rate: l.VATRateID, vat: l.VATAmount, total: l.Total}
	}
	return lines
}

// corrected prints each line as it was and as it is now.
func corrected(goods []adjustments.CorrectionLine) []line {
	lines := make([]line, 0, 2*len(goods))
	for i, l := range goods {
		lines = append(lines,
			line{number: i + 1, prefix: "Было · ", before: true, item: l.ItemID, characteristic: l.CharacteristicID, series: l.SeriesID, quantity: l.OldQuantity, price: l.OldPrice, amount: l.OldAmount, rate: l.OldVATRateID, vat: l.OldVATAmount, total: l.OldTotal},
			line{number: i + 1, prefix: "Стало · ", item: l.ItemID, characteristic: l.CharacteristicID, series: l.SeriesID, quantity: l.Quantity, price: l.Price, amount: l.Amount, rate: l.VATRateID, vat: l.VATAmount, total: l.Total})
	}
	return lines
}
