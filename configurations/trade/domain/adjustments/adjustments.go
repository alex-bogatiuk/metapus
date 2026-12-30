// Package adjustments is what the returns and the corrections of invoices have
// in common: a return to the supplier or from a customer (возвраты) gives goods
// back at the invoice's own price and VAT, a correction (корректировки) restates
// the quantity, the price and the VAT of its lines. The invoice stays as it was
// posted. What it amounts to now is the invoice with the posted adjustments
// applied one after another, so none of them can take more than is left.
package adjustments

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	// CodeExceeded refuses to take back more than is left of an invoice's line.
	CodeExceeded = "TRADE_ADJUSTMENT_EXCEEDED"
	// CodeInvoiceAdjusted keeps an invoice as its adjustments found it.
	CodeInvoiceAdjusted = "TRADE_INVOICE_ADJUSTED"
	// CodeOutOfOrder keeps the adjustments a later one was counted from.
	CodeOutOfOrder = "TRADE_ADJUSTMENT_OUT_OF_ORDER"
	// CodeStale asks to save a document whose invoice has changed since.
	CodeStale = "TRADE_ADJUSTMENT_STALE"
	// CodeSourceUnfit refuses an invoice that cannot be adjusted.
	CodeSourceUnfit = "TRADE_ADJUSTMENT_SOURCE_UNFIT"
)

// Header is what every adjustment takes from its invoice, and what it comes to.
type Header struct {
	OrganizationID *id.ID   `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization,readOnly:true"`
	ContractID     *id.ID   `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract,readOnly:true"`
	CurrencyID     id.ID    `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency,readOnly:true"`
	VATMode        vat.Mode `db:"vat_mode" json:"vatMode" meta:"label:НДС,readOnly:true"`
	// CostCurrencyID is the accounting currency the month closing writes the
	// cost in, as it was when the document was created.
	CostCurrencyID id.ID `db:"cost_currency_id" json:"costCurrencyId" meta:"label:Валюта учёта,ref:currency,readOnly:true"`
	// TotalAmount is what a return takes off the invoice, and by how much a
	// correction changes it: below zero when it takes off.
	TotalAmount types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма,readOnly:true"`
	// DebtAmount and RefundAmount are where the sum taken off goes: first to
	// what is still owed for the invoice, the rest is an advance to pay back.
	DebtAmount   types.MinorUnits `db:"debt_amount" json:"debtAmount" meta:"label:Уменьшает долг,readOnly:true,copy:false"`
	RefundAmount types.MinorUnits `db:"refund_amount" json:"refundAmount" meta:"label:К возврату деньгами,readOnly:true,copy:false"`
}

// SetOrganizationID assigns the default organization by value; the invoice's
// one replaces it.
func (h *Header) SetOrganizationID(organization id.ID) { h.OrganizationID = &organization }

// AccountingCurrency is the field a new document takes the accounting currency in.
func (h *Header) AccountingCurrency() *id.ID { return &h.CostCurrencyID }

// ReturnLine is a row of the goods of a return. Several rows may name one line
// of the invoice: the goods may lie in several bins.
type ReturnLine struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo" meta:"label:№"`
	// SourceLine is the number of the invoice's line; left empty, it is found by
	// the item (and characteristic/series if provided) when only one line matches.
	SourceLine       *int           `db:"source_line" json:"sourceLine,omitempty" meta:"label:Строка накладной,total:false,clearOn:itemId"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Unit             string         `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	// BinID is the bin the goods are put into or taken from; without one they
	// lie outside the bins.
	BinID *id.ID `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	// The sums are the invoice line's share.
	Price     types.MinorUnits `db:"price" json:"price" meta:"label:Цена,readOnly:true"`
	Amount    types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,readOnly:true"`
	VATRateID *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,readOnly:true"`
	VATAmount types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total     types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
}

// CorrectionLine is a row of the goods of a correction: a line of the invoice
// as it is and as it should be.
type CorrectionLine struct {
	LineID           id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int    `db:"line_no" json:"lineNo" meta:"label:№"`
	SourceLine       *int   `db:"source_line" json:"sourceLine,omitempty" meta:"label:Строка накладной,total:false,clearOn:itemId"`
	ItemID           id.ID  `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Unit             string `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true"`
	// What was stands next to what will be, so a change is seen at once.
	OldQuantity types.Quantity `db:"old_quantity" json:"oldQuantity" meta:"label:Количество было,readOnly:true,copy:false"`
	// Quantity can only become less: more goods are another invoice.
	Quantity     types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество"`
	OldPrice     types.MinorUnits `db:"old_price" json:"oldPrice" meta:"label:Цена была,readOnly:true,copy:false"`
	Price        types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount"`
	OldAmount    types.MinorUnits `db:"old_amount" json:"oldAmount" meta:"label:Сумма была,readOnly:true,copy:false"`
	Amount       types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	OldVATRateID *id.ID           `db:"old_vat_rate_id" json:"oldVatRateId,omitempty" meta:"label:Ставка НДС была,ref:vat_rate,readOnly:true,copy:false"`
	VATRateID    *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	OldVATAmount types.MinorUnits `db:"old_vat_amount" json:"oldVatAmount" meta:"label:НДС был,readOnly:true,copy:false"`
	// VATAmount may be corrected to the one of the partner's document
	// (vat.Terms.SupplierTax).
	VATAmount  types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,clearOn:amount|vatRateId"`
	OldTotal   types.MinorUnits `db:"old_total" json:"oldTotal" meta:"label:Всего было,readOnly:true,copy:false"`
	Total      types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	Difference types.MinorUnits `db:"difference" json:"difference" meta:"label:Изменение,readOnly:true"`
	ItemKind   item.Kind        `db:"item_kind" json:"itemKind" meta:"label:Вид,readOnly:true"`
	// BinID is where the goods the quantity became less by are.
	BinID *id.ID `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
}

func (l *CorrectionLine) old() State {
	return State{Quantity: l.OldQuantity, Price: l.OldPrice, Amount: l.OldAmount, RateID: l.OldVATRateID, VATAmount: l.OldVATAmount, Total: l.OldTotal}
}

func (l *CorrectionLine) now() State {
	return State{Quantity: l.Quantity, Price: l.Price, Amount: l.Amount, RateID: l.VATRateID, VATAmount: l.VATAmount, Total: l.Total}
}

// Operation is what the rules see of a document; the pointers are its fields.
type Operation struct {
	Side     settlements.Side
	Document entity.TypedRef
	Date     time.Time
	// Invoice is the document adjusted, zero while none is chosen; Field is
	// the form's field with it.
	Invoice   entity.TypedRef
	Field     string
	Header    *Header
	Warehouse **id.ID
	Party     *id.ID
	Payer     **id.ID    // nil for a supplier
	Input     *vat.Input // nil for a customer
	// Returns are the lines of a return, Corrections those of a correction.
	Returns     *[]ReturnLine
	Corrections *[]CorrectionLine
}

func (o Operation) correction() bool { return o.Corrections != nil }

// Document is a return or a correction.
type Document interface {
	posting.Postable
	settlement_parties.DefaultOrganizationDocument
	bins.Document
	Operation() Operation
}

// State is a line of an invoice at some moment.
type State struct {
	Quantity  types.Quantity
	Price     types.MinorUnits
	Amount    types.MinorUnits
	RateID    *id.ID
	VATAmount types.MinorUnits
	Total     types.MinorUnits
}

func (s State) same(other State) bool {
	return s.Quantity == other.Quantity && s.Price == other.Price && s.Amount == other.Amount && sameRef(s.RateID, other.RateID) &&
		s.VATAmount == other.VATAmount && s.Total == other.Total
}

func (s State) less(part State) State {
	s.Quantity -= part.Quantity
	s.Amount -= part.Amount
	s.VATAmount -= part.VATAmount
	s.Total -= part.Total
	return s
}

// InvoiceLine is a line of an invoice as the adjustments see it.
type InvoiceLine struct {
	Number           int
	ItemID           id.ID
	CharacteristicID *id.ID
	SeriesID         *id.ID
	Kind             item.Kind
	Unit             string
	BinID            *id.ID
	State
}

// Invoice is the invoice adjusted and its posted adjustments.
type Invoice struct {
	Ref                            entity.TypedRef
	Number                         string
	Date                           time.Time
	Posted                         bool
	OrganizationID, PartyID        id.ID
	PayerID, ContractID, Warehouse *id.ID
	CurrencyID                     id.ID
	Mode                           vat.Mode
	Input                          vat.Input
	Lines                          []InvoiceLine
	Adjustments                    []Adjustment // by date and ID
}

// Adjustment is a posted return or correction of an invoice.
type Adjustment struct {
	Ref        entity.TypedRef
	Date       time.Time
	Correction bool
	Changes    []Change
}

// Change is what an adjustment did to a line of its invoice. Off is what it
// took off; a correction also gives the line its Price and RateID.
type Change struct {
	Line int
	Off  State
}

// Reader reads invoices in the document's transaction
// (infrastructure/storage/postgres/adjustments_repo).
type Reader interface {
	// Invoice reads an invoice with its posted adjustments, all but the one
	// named except; nil when there is none. lock holds the invoice's row, so
	// that its adjustments are posted one at a time.
	Invoice(ctx context.Context, ref entity.TypedRef, except id.ID, lock bool) (*Invoice, error)
	// Refunded is what posted payments have paid back on the basis of the document.
	Refunded(ctx context.Context, document entity.TypedRef) (types.MinorUnits, error)
}

// Access tells whether the reader of the context may see the invoice an
// adjustment is filled from.
type Access interface {
	MayReadInvoice(ctx context.Context, invoice entity.TypedRef) (bool, error)
}

// Rules are the rules of returns and corrections over what they read.
type Rules struct {
	Reader Reader
	Rates  vat.Reader
	Access Access
}

func sameRef(a, b *id.ID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func clone(ref *id.ID) *id.ID {
	if ref == nil {
		return nil
	}
	return new(*ref)
}
