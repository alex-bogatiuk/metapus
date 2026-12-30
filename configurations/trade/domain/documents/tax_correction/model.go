// Package tax_correction is the corrective closing tax document (КСФ / УКД)
// formalized for a posted SalesCorrection or SalesReturn (S01).
//
// Posting a TaxCorrection never writes to stock, sales, cost or settlement
// registers: it issues an immutable legal revision and FNS v5.02 XML snapshot
// using the stored "before" and "after" values from S01.
package tax_correction

import (
	"context"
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
	Key: "tax_correction", Name: "TaxCorrection", Route: "tax-corrections", Table: "doc_tax_corrections",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	Number: entity.NumberRule{Prefix: "КСФ"},
	Parts:  []entity.Part{{Key: "lines", Field: "lines"}},
}

// TaxCorrection is a КСФ (КСЧФ), УКД status 1 (КСЧФДИС) or УКД status 2 (ДИС).
type TaxCorrection struct {
	entity.Document
	Basis                entity.TypedRef     `db:"basis" json:"basis" meta:"label:Основание,refs:sales_correction|sales_return,copy:false" binding:"required"`
	TaxInvoiceID         id.ID               `db:"tax_invoice_id" json:"taxInvoiceId" meta:"label:Исходный СФ / УПД,ref:tax_invoice,readOnly:true,copy:false"`
	PreviousCorrectionID *id.ID              `db:"previous_correction_id" json:"previousCorrectionId,omitempty" meta:"label:Предыдущий КСФ / УКД,ref:tax_correction,readOnly:true,copy:false"`
	DocFunction          closing.DocFunction `db:"doc_function" json:"docFunction" meta:"label:Вид документа,default:ukd_1" binding:"required"`
	OrganizationID       *id.ID              `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization,readOnly:true"`
	CustomerID           id.ID               `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty,readOnly:true"`
	PayerID              *id.ID              `db:"payer_id" json:"payerId,omitempty" meta:"label:Плательщик,ref:counterparty,readOnly:true"`
	ContractID           *id.ID              `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract,readOnly:true"`
	CurrencyID           id.ID               `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency,readOnly:true"`
	VATMode              vat.Mode            `db:"vat_mode" json:"vatMode" meta:"label:Режим НДС,readOnly:true"`
	RevisionNo           int                 `db:"revision_no" json:"revisionNo" meta:"label:Номер исправления,readOnly:true,copy:false,total:false"`
	CorrectionDate       *time.Time          `db:"correction_date" json:"correctionDate,omitempty" meta:"label:Дата исправления,readOnly:true,copy:false"`
	CorrectionReason     string              `db:"correction_reason" json:"correctionReason" meta:"label:Причина исправления,readOnly:true,copy:false"`
	SourceHash           string              `db:"source_hash" json:"sourceHash" meta:"label:Отпечаток основания,readOnly:true,copy:false"`
	IncreaseWithoutVAT   types.MinorUnits    `db:"increase_without_vat" json:"increaseWithoutVat" meta:"label:Увеличение без НДС,readOnly:true"`
	IncreaseVAT          types.MinorUnits    `db:"increase_vat" json:"increaseVat" meta:"label:Увеличение НДС,readOnly:true"`
	IncreaseTotal        types.MinorUnits    `db:"increase_total" json:"increaseTotal" meta:"label:Всего увеличение,readOnly:true"`
	DecreaseWithoutVAT   types.MinorUnits    `db:"decrease_without_vat" json:"decreaseWithoutVat" meta:"label:Уменьшение без НДС,readOnly:true"`
	DecreaseVAT          types.MinorUnits    `db:"decrease_vat" json:"decreaseVat" meta:"label:Уменьшение НДС,readOnly:true"`
	DecreaseTotal        types.MinorUnits    `db:"decrease_total" json:"decreaseTotal" meta:"label:Всего уменьшение,readOnly:true"`
	EDOStatus            closing.EDOState    `db:"edo_status" json:"edoStatus" meta:"label:Статус ЭДО,readOnly:true,copy:false"`
	Lines                []Line              `db:"-" json:"lines" meta:"label:Изменённые позиции,copy:false"`
}

// Line holds the before, after, increase and decrease values of a KSF/UKD row.
type Line struct {
	LineID              id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo              int              `db:"line_no" json:"lineNo" meta:"label:№"`
	OriginalLineNo      int              `db:"original_line_no" json:"originalLineNo" meta:"label:Стр. исх. СФ,readOnly:true,total:false"`
	ItemID              id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item,readOnly:true"`
	ItemName            string           `db:"item_name" json:"itemName" meta:"label:Наименование,readOnly:true"`
	Unit                string           `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true"`
	OKEICode            string           `db:"okei_code" json:"okeiCode" meta:"label:ОКЕИ,readOnly:true"`
	OldQuantity         types.Quantity   `db:"old_quantity" json:"oldQuantity" meta:"label:Кол-во было,readOnly:true"`
	NewQuantity         types.Quantity   `db:"new_quantity" json:"newQuantity" meta:"label:Кол-во стало,readOnly:true"`
	OldPriceWithoutVAT  types.MinorUnits `db:"old_price_without_vat" json:"oldPriceWithoutVat" meta:"label:Цена без НДС была,readOnly:true"`
	NewPriceWithoutVAT  types.MinorUnits `db:"new_price_without_vat" json:"newPriceWithoutVat" meta:"label:Цена без НДС стала,readOnly:true"`
	OldAmountWithoutVAT types.MinorUnits `db:"old_amount_without_vat" json:"oldAmountWithoutVat" meta:"label:Без НДС было,readOnly:true"`
	NewAmountWithoutVAT types.MinorUnits `db:"new_amount_without_vat" json:"newAmountWithoutVat" meta:"label:Без НДС стало,readOnly:true"`
	OldVATRateID        *id.ID           `db:"old_vat_rate_id" json:"oldVatRateId,omitempty" meta:"label:Ставка была,ref:vat_rate,readOnly:true"`
	OldVATRateLabel     string           `db:"old_vat_rate_label" json:"oldVatRateLabel" meta:"label:Ставка было,readOnly:true"`
	NewVATRateID        *id.ID           `db:"new_vat_rate_id" json:"newVatRateId,omitempty" meta:"label:Ставка стала,ref:vat_rate,readOnly:true"`
	NewVATRateLabel     string           `db:"new_vat_rate_label" json:"newVatRateLabel" meta:"label:Ставка стало,readOnly:true"`
	OldVATAmount        types.MinorUnits `db:"old_vat_amount" json:"oldVatAmount" meta:"label:НДС был,readOnly:true"`
	NewVATAmount        types.MinorUnits `db:"new_vat_amount" json:"newVatAmount" meta:"label:НДС стал,readOnly:true"`
	OldTotal            types.MinorUnits `db:"old_total" json:"oldTotal" meta:"label:Всего было,readOnly:true"`
	NewTotal            types.MinorUnits `db:"new_total" json:"newTotal" meta:"label:Всего стало,readOnly:true"`
	IncreaseWithoutVAT  types.MinorUnits `db:"increase_without_vat" json:"increaseWithoutVat" meta:"label:Увел. без НДС,readOnly:true"`
	IncreaseVAT         types.MinorUnits `db:"increase_vat" json:"increaseVat" meta:"label:Увел. НДС,readOnly:true"`
	IncreaseTotal       types.MinorUnits `db:"increase_total" json:"increaseTotal" meta:"label:Увел. всего,readOnly:true"`
	DecreaseWithoutVAT  types.MinorUnits `db:"decrease_without_vat" json:"decreaseWithoutVat" meta:"label:Умен. без НДС,readOnly:true"`
	DecreaseVAT         types.MinorUnits `db:"decrease_vat" json:"decreaseVat" meta:"label:Умен. НДС,readOnly:true"`
	DecreaseTotal       types.MinorUnits `db:"decrease_total" json:"decreaseTotal" meta:"label:Умен. всего,readOnly:true"`
}

func (TaxCorrection) EntityDefinition() entity.Definition { return Definition }

func (e *TaxCorrection) GetDocumentType() string { return Definition.Name }

func (e *TaxCorrection) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

func (e *TaxCorrection) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if e.Basis.IsZero() {
		return apperror.NewValidation("Выберите основание (корректировку реализации или возврат от покупателя)").WithDetail("field", "basis")
	}
	if e.Basis.Type != "SalesCorrection" && e.Basis.Type != "SalesReturn" {
		if e.Basis.Type == "GoodsReceipt" || e.Basis.Type == "PurchaseReturn" || e.Basis.Type == "PurchaseCorrection" {
			return closing.SupplierOwnedError(e.Basis.Type)
		}
		return apperror.NewValidation("Основанием КСФ/УКД может быть только корректировка реализации или возврат от покупателя").WithDetail("field", "basis")
	}
	if !e.DocFunction.IsCorrective() {
		return apperror.NewValidation("Укажите вид документа: КСФ, УКД (статус 1) или УКД (статус 2)").WithDetail("field", "docFunction")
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

func (e *TaxCorrection) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.TaxInvoiceID) {
		return apperror.NewBusinessRule(closing.CodeOriginalMissing, "Сначала оформите первичный счёт-фактуру или УПД по исходной отгрузке")
	}
	if len(e.Lines) == 0 {
		return apperror.NewValidation("В корректировочном документе нет строк для выпуска")
	}
	return e.Validate(ctx)
}

// ApplySnapshot copies calculated lines and totals from a built CorrectionSnapshot.
func (e *TaxCorrection) ApplySnapshot(s closing.CorrectionSnapshot, prevID *id.ID, sourceHash string) {
	e.TaxInvoiceID = s.Original.ID
	e.PreviousCorrectionID = prevID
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
	e.IncreaseWithoutVAT = s.IncreaseWithoutVAT
	e.IncreaseVAT = s.IncreaseVAT
	e.IncreaseTotal = s.IncreaseTotal
	e.DecreaseWithoutVAT = s.DecreaseWithoutVAT
	e.DecreaseVAT = s.DecreaseVAT
	e.DecreaseTotal = s.DecreaseTotal
	if e.EDOStatus == "" {
		e.EDOStatus = closing.EDODraft
	}
	lines := make([]Line, len(s.Lines))
	for i, l := range s.Lines {
		lines[i] = Line{
			LineID:              id.New(),
			LineNo:              l.LineNo,
			OriginalLineNo:      l.OriginalLineNo,
			ItemID:              l.ItemID,
			ItemName:            l.ItemName,
			Unit:                l.Unit,
			OKEICode:            l.OKEICode,
			OldQuantity:         l.OldQuantity,
			NewQuantity:         l.NewQuantity,
			OldPriceWithoutVAT:  l.OldPriceWithoutVAT,
			NewPriceWithoutVAT:  l.NewPriceWithoutVAT,
			OldAmountWithoutVAT: l.OldAmountWithoutVAT,
			NewAmountWithoutVAT: l.NewAmountWithoutVAT,
			OldVATRateID:        l.OldVATRateID,
			OldVATRateLabel:     l.OldVATRateLabel,
			NewVATRateID:        l.NewVATRateID,
			NewVATRateLabel:     l.NewVATRateLabel,
			OldVATAmount:        l.OldVATAmount,
			NewVATAmount:        l.NewVATAmount,
			OldTotal:            l.OldTotal,
			NewTotal:            l.NewTotal,
			IncreaseWithoutVAT:  l.IncreaseWithoutVAT,
			IncreaseVAT:         l.IncreaseVAT,
			IncreaseTotal:       l.IncreaseTotal,
			DecreaseWithoutVAT:  l.DecreaseWithoutVAT,
			DecreaseVAT:         l.DecreaseVAT,
			DecreaseTotal:       l.DecreaseTotal,
		}
	}
	e.Lines = lines
}
