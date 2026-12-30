// Package tax_invoice is the primary closing tax document (Счёт-фактура / УПД)
// formalized for a posted goods issue or a closed work order.
//
// Posting a TaxInvoice never writes to stock, sales, cost or settlement
// registers: it issues an immutable legal revision and FNS v5.03 XML snapshot.
package tax_invoice

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "tax_invoice", Name: "TaxInvoice", Route: "tax-invoices", Table: "doc_tax_invoices",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	Number: entity.NumberRule{Prefix: "СФ"},
	Parts:  []entity.Part{{Key: "lines", Field: "lines"}},
}

// TaxInvoice is a Счёт-фактура (СЧФ), УПД status 1 (СЧФДОП) or УПД status 2 (ДОП).
type TaxInvoice struct {
	entity.Document
	Basis             entity.TypedRef     `db:"basis" json:"basis" meta:"label:Основание,refs:goods_issue|work_order,copy:false" binding:"required"`
	DocFunction       closing.DocFunction `db:"doc_function" json:"docFunction" meta:"label:Вид документа,default:upd_1" binding:"required"`
	OrganizationID    *id.ID              `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization,readOnly:true"`
	CustomerID        id.ID               `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty,readOnly:true"`
	PayerID           *id.ID              `db:"payer_id" json:"payerId,omitempty" meta:"label:Плательщик,ref:counterparty,readOnly:true"`
	ContractID        *id.ID              `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract,readOnly:true"`
	ShipperID         *id.ID              `db:"shipper_id" json:"shipperId,omitempty" meta:"label:Грузоотправитель,ref:counterparty,group:Отгрузка"`
	ConsigneeID       *id.ID              `db:"consignee_id" json:"consigneeId,omitempty" meta:"label:Грузополучатель,ref:counterparty,group:Отгрузка"`
	CurrencyID        id.ID               `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency,readOnly:true"`
	VATMode           vat.Mode            `db:"vat_mode" json:"vatMode" meta:"label:Режим НДС,readOnly:true"`
	PaymentDocRef     string              `db:"payment_doc_ref" json:"paymentDocRef" meta:"label:К платёжно-расчётному документу (стр. 5),group:Реквизиты СФ/УПД"`
	AdvanceInvoiceRef string              `db:"advance_invoice_ref" json:"advanceInvoiceRef" meta:"label:К авансовому счёту-фактуре (стр. 5б),group:Реквизиты СФ/УПД"`
	StateContractID   string              `db:"state_contract_id" json:"stateContractId" meta:"label:Идентификатор госконтракта (стр. 8),group:Реквизиты СФ/УПД"`
	RevisionNo        int                 `db:"revision_no" json:"revisionNo" meta:"label:Номер исправления,readOnly:true,copy:false,total:false"`
	CorrectionDate    *time.Time          `db:"correction_date" json:"correctionDate,omitempty" meta:"label:Дата исправления,readOnly:true,copy:false"`
	CorrectionReason  string              `db:"correction_reason" json:"correctionReason" meta:"label:Причина исправления,readOnly:true,copy:false"`
	SourceHash        string              `db:"source_hash" json:"sourceHash" meta:"label:Отпечаток основания,readOnly:true,copy:false"`
	AmountWithoutVAT  types.MinorUnits    `db:"amount_without_vat" json:"amountWithoutVat" meta:"label:Сумма без НДС,readOnly:true"`
	VATAmount         types.MinorUnits    `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	TotalAmount       types.MinorUnits    `db:"total_amount" json:"totalAmount" meta:"label:Всего с НДС,readOnly:true"`
	EDOStatus         closing.EDOState    `db:"edo_status" json:"edoStatus" meta:"label:Статус ЭДО,readOnly:true,copy:false"`
	Lines             []Line              `db:"-" json:"lines" meta:"label:Товары, работы и услуги,copy:false"`
}

// Line is a single billable row of a TaxInvoice (doc_tax_invoices__lines).
type Line struct {
	LineID           id.ID              `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int                `db:"line_no" json:"lineNo" meta:"label:№"`
	SourceKind       closing.SourceKind `db:"source_kind" json:"sourceKind" meta:"label:Вид,readOnly:true"`
	SourceLineNo     int                `db:"source_line_no" json:"sourceLineNo" meta:"label:Строка основания,readOnly:true,total:false"`
	ItemID           id.ID              `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item,readOnly:true"`
	ItemName         string             `db:"item_name" json:"itemName" meta:"label:Наименование,readOnly:true"`
	Unit             string             `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true"`
	OKEICode         string             `db:"okei_code" json:"okeiCode" meta:"label:ОКЕИ,readOnly:true"`
	Quantity         types.Quantity     `db:"quantity" json:"quantity" meta:"label:Количество,readOnly:true"`
	PriceWithoutVAT  types.MinorUnits   `db:"price_without_vat" json:"priceWithoutVat" meta:"label:Цена без НДС,readOnly:true"`
	AmountWithoutVAT types.MinorUnits   `db:"amount_without_vat" json:"amountWithoutVat" meta:"label:Сумма без НДС,readOnly:true"`
	VATRateID        *id.ID             `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,readOnly:true"`
	VATRateLabel     string             `db:"vat_rate_label" json:"vatRateLabel" meta:"label:Ставка,readOnly:true"`
	VATAmount        types.MinorUnits   `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total            types.MinorUnits   `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	CountryCode      string             `db:"country_code" json:"countryCode" meta:"label:Код страны"`
	CustomsDeclNo    string             `db:"customs_decl_no" json:"customsDeclNo" meta:"label:РНПТ / ГТД"`
	MarkingKind      string             `db:"marking_kind" json:"markingKind" meta:"label:Маркировка,readOnly:true"`
}

func (TaxInvoice) EntityDefinition() entity.Definition { return Definition }

func (e *TaxInvoice) GetDocumentType() string { return Definition.Name }

func (e *TaxInvoice) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

func (e *TaxInvoice) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if e.Basis.IsZero() {
		return apperror.NewValidation("Выберите документ-основание (расходную накладную или закрытый заказ-наряд)").WithDetail("field", "basis")
	}
	if e.Basis.Type != "GoodsIssue" && e.Basis.Type != "WorkOrder" {
		if e.Basis.Type == "GoodsReceipt" || e.Basis.Type == "PurchaseReturn" || e.Basis.Type == "PurchaseCorrection" {
			return closing.SupplierOwnedError(e.Basis.Type)
		}
		return apperror.NewValidation("Основанием счёта-фактуры/УПД может быть только расходная накладная или заказ-наряд").WithDetail("field", "basis")
	}
	if !e.DocFunction.IsPrimary() {
		return apperror.NewValidation("Укажите вид документа: Счёт-фактура, УПД (статус 1) или УПД (статус 2)").WithDetail("field", "docFunction")
	}
	if e.RevisionNo < 0 {
		return apperror.NewValidation("Номер исправления не может быть отрицательным")
	}
	if e.RevisionNo > 0 && e.CorrectionDate == nil {
		return apperror.NewValidation("Укажите дату исправления")
	}
	if e.EDOStatus == "" {
		e.EDOStatus = closing.EDODraft
	}
	return nil
}

func (e *TaxInvoice) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if len(e.Lines) == 0 {
		return apperror.NewValidation("В закрывающем документе нет строк для выпуска")
	}
	for _, l := range e.Lines {
		if !l.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", l.LineNo))
		}
	}
	return e.Validate(ctx)
}

// ApplySnapshot copies calculated lines and totals from a built PrimarySnapshot.
func (e *TaxInvoice) ApplySnapshot(s closing.PrimarySnapshot, sourceHash string) {
	e.OrganizationID = new(s.Seller.ID)
	e.CustomerID = s.Buyer.ID
	if s.Customer != nil {
		e.CustomerID = s.Customer.ID
		e.PayerID = new(s.Buyer.ID)
	} else {
		e.PayerID = nil
	}
	e.CurrencyID = s.Currency.ID
	e.VATMode = s.VATMode
	e.SourceHash = sourceHash
	e.AmountWithoutVAT = s.AmountWithoutVAT
	e.VATAmount = s.VATAmount
	e.TotalAmount = s.TotalAmount
	if e.EDOStatus == "" {
		e.EDOStatus = closing.EDODraft
	}
	lines := make([]Line, len(s.Lines))
	for i, l := range s.Lines {
		lines[i] = Line{
			LineID:           id.New(),
			LineNo:           l.LineNo,
			SourceKind:       l.SourceKind,
			SourceLineNo:     l.SourceLineNo,
			ItemID:           l.ItemID,
			ItemName:         l.ItemName,
			Unit:             l.Unit,
			OKEICode:         l.OKEICode,
			Quantity:         l.Quantity,
			PriceWithoutVAT:  l.PriceWithoutVAT,
			AmountWithoutVAT: l.AmountWithoutVAT,
			VATRateID:        l.VATRateID,
			VATRateLabel:     l.VATRateLabel,
			VATAmount:        l.VATAmount,
			Total:            l.Total,
			CountryCode:      l.CountryCode,
			CustomsDeclNo:    l.CustomsDeclNo,
			MarkingKind:      l.MarkingKind,
		}
	}
	e.Lines = lines
}
