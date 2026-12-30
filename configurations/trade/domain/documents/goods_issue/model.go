// Package goods_issue is the goods issue (Расходная накладная): a sale of
// goods, services or work. Posting takes only goods from the organization's
// stock: each line's Reserve from the reserve of the issue's
// customer order, the rest from the free stock. Under an order it also takes
// the shipped quantity from the order's line each line names. The registers refuse an issue of more
// than the organization has at the warehouse, than is free, than the order reserved or than it
// ordered.
package goods_issue

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "goods_issue", Name: "GoodsIssue", Route: "goods-issue", Table: "doc_goods_issues",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{"organization": "organization_id"},
	// A document without a number gets the next one of its yearly series (РН-2026-00001).
	Number: entity.NumberRule{Prefix: "РН"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}, {Key: "prepayment", Field: "prepayment"}},
	// An issue changed in a closed month moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// GoodsIssue is one sale to a customer.
type GoodsIssue struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:customer_order"`

	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	PayerID        *id.ID `db:"payer_id" json:"payerId,omitempty" meta:"label:Плательщик,ref:counterparty"`
	ContractID     *id.ID `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	CustomerID     id.ID  `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" binding:"required"`
	WarehouseID    *id.ID `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	CurrencyID     id.ID  `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	// VATMode says whether the lines' amounts include VAT; empty takes the
	// default of the organization.
	VATMode vat.Mode `db:"vat_mode" json:"vatMode" meta:"label:НДС"`
	// CustomerOrderID is the order the issue ships, if any. A copy ships no
	// order, so it takes neither the order nor what its lines have from it.
	CustomerOrderID *id.ID `db:"customer_order_id" json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order,copy:false"`
	// TotalAmount is what is owed for the document: the sum of the lines' Total.
	TotalAmount types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма,readOnly:true"`
	// DueDate is the last day to pay; an empty one takes the contract's term.
	DueDate *types.Date `db:"due_date" json:"dueDate,omitempty" meta:"label:Срок оплаты,copy:false"`
	// AllocationMode and Prepayment say how much of the customer's advances
	// pays the issue (settlements.Resolve).
	AllocationMode settlements.Mode `db:"allocation_mode" json:"allocationMode" meta:"label:Зачёт аванса,default:auto,copy:false"`
	Goods          []GoodsLine      `db:"-" json:"goods" meta:"label:Товары и услуги"`
	Prepayment     []PrepaymentLine `db:"-" json:"prepayment" meta:"label:Зачёт аванса,copy:false"`
}

// PrepaymentLine is a row of the prepayment table part
// (doc_goods_issues__prepayment): what of the advance for an order, or of the
// one without an order, pays the issue.
type PrepaymentLine struct {
	LineID          id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo          int              `db:"line_no" json:"lineNo" meta:"label:№"`
	CustomerOrderID *id.ID           `db:"customer_order_id" json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order"`
	Amount          types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма"`
}

// GoodsLine is a row of the goods table part (doc_goods_issues__goods).
type GoodsLine struct {
	LineID           id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int    `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID  `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	// These values come from the catalog on selection and survive later edits.
	ItemKind item.Kind        `db:"item_kind" json:"itemKind" meta:"label:Вид,readOnly:true,copy:false"`
	Unit     string           `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true,copy:false"`
	TimeNorm types.Quantity   `db:"time_norm" json:"timeNorm" meta:"label:Норма (ч),readOnly:true,total:false,copy:false"`
	Tariff   types.MinorUnits `db:"tariff" json:"tariff" meta:"label:Тариф за час,total:false,clearOn:itemId"`
	Quantity types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество"`
	// Reserve is how much of Quantity comes from the order's reserve.
	Reserve types.Quantity `db:"reserve" json:"reserve" meta:"label:Из резерва,copy:false"`
	// BinID is the bin the goods are taken from; without one they lie outside the bins.
	BinID  *id.ID           `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	Price  types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount,clearOn:itemId"`
	Amount types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	// VATRateID, VATAmount and Total: see vat.Apply. Total is what is owed.
	// The rate belongs to the item: with another one the form empties it, and
	// vat.Fill takes the new item's. The price is specific to the selected item.
	VATRateID *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total     types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	// OrderLine is the code of the customer order's line this one ships
	// (customer_order.GoodsLine.Code). PickOrderLines fills an empty one.
	OrderLine *int `db:"order_line" json:"orderLine,omitempty" meta:"label:Строка заказа,total:false,copy:false"`
}

// Warehouse returns the register key, empty for a sale without stock.
func (e *GoodsIssue) Warehouse() id.ID {
	if e.WarehouseID == nil {
		return id.Nil()
	}
	return *e.WarehouseID
}

func (GoodsIssue) EntityDefinition() entity.Definition { return Definition }

func (e *GoodsIssue) GetDocumentType() string { return Definition.Name }

func (e *GoodsIssue) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// EffectivePayerID returns the customer when a separate payer is absent.
func (e *GoodsIssue) EffectivePayerID() id.ID {
	if e.PayerID == nil || id.IsNil(*e.PayerID) {
		return e.CustomerID
	}
	return *e.PayerID
}

// SettlementParties returns the references used to validate settlements.
func (e *GoodsIssue) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: e.OrganizationID, PayerID: e.PayerID, ContractID: e.ContractID,
		CounterpartyID: e.EffectivePayerID(), CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Sale,
	}
}

// SettlementTerms are what the issue is paid by and when (open_items).
func (e *GoodsIssue) SettlementTerms() settlements.Terms {
	terms := settlements.Terms{
		Side: settlements.Customers, Document: entity.NewTypedRef(Definition.Name, e.ID), Total: e.TotalAmount,
		Mode: e.AllocationMode, DueDate: e.DueDate,
	}
	if e.CustomerOrderID != nil {
		terms.Orders = map[entity.TypedRef]types.MinorUnits{entity.NewTypedRef(settlements.CustomerOrder, *e.CustomerOrderID): e.TotalAmount}
	}
	for _, line := range e.Prepayment {
		prepaid := settlements.Line{LineID: line.LineID, LineNo: line.LineNo, Kind: settlements.Advance, Amount: line.Amount}
		if line.CustomerOrderID != nil {
			prepaid.SettlementDocument = entity.NewTypedRef(settlements.CustomerOrder, *line.CustomerOrderID)
		}
		terms.Prepayment = append(terms.Prepayment, prepaid)
	}
	return terms
}

// SetPrepayment keeps how the advances pay the issue.
func (e *GoodsIssue) SetPrepayment(mode settlements.Mode, lines []settlements.Line) {
	e.AllocationMode, e.Prepayment = mode, make([]PrepaymentLine, len(lines))
	for i, line := range lines {
		e.Prepayment[i] = PrepaymentLine{LineID: line.LineID, LineNo: line.LineNo, Amount: line.Amount}
		if !line.SettlementDocument.IsZero() {
			e.Prepayment[i].CustomerOrderID = new(line.SettlementDocument.ID)
		}
	}
}

// SetDueDate keeps the last day to pay.
func (e *GoodsIssue) SetDueDate(due types.Date) { e.DueDate = &due }

// SetOrganizationID assigns the default organization by value.
func (e *GoodsIssue) SetOrganizationID(organization id.ID) {
	e.OrganizationID = &organization
}

// SaleLines binds the document to the shared catalog and tariff calculation.
func (e *GoodsIssue) SaleLines() []pricing.SaleLine {
	if e == nil {
		return nil
	}
	lines := make([]pricing.SaleLine, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = pricing.SaleLine{
			LineID: line.LineID, ItemID: line.ItemID, OrderLine: line.OrderLine,
			Kind: &line.ItemKind, Unit: &line.Unit, TimeNorm: &line.TimeNorm, Tariff: &line.Tariff,
			PricedLine: pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount},
		}
	}
	return lines
}

// PricedLines are the fields pricing.FillAmounts completes.
func (e *GoodsIssue) PricedLines() []pricing.PricedLine {
	lines := make([]pricing.PricedLine, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount}
	}
	return lines
}

// VATTerms are the fields VAT is calculated from and written to.
func (e *GoodsIssue) VATTerms() vat.Terms {
	terms := vat.Terms{Organization: e.OrganizationID, Mode: &e.VATMode, DocumentTotal: &e.TotalAmount, Lines: make([]vat.Line, len(e.Goods))}
	for i := range e.Goods {
		line := &e.Goods[i]
		terms.Lines[i] = vat.Line{ItemID: line.ItemID, Amount: line.Amount, RateID: &line.VATRateID, VATAmount: &line.VATAmount, Total: &line.Total}
	}
	return terms
}

// BinPlaces are the bins the lines name.
func (e *GoodsIssue) BinPlaces() []bins.Place {
	places := make([]bins.Place, len(e.Goods))
	for i := range e.Goods {
		places[i] = bins.Place{LineNo: e.Goods[i].LineNo, Warehouse: e.Warehouse(), Bin: &e.Goods[i].BinID}
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *GoodsIssue) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			ItemKind:       l.ItemKind,
			Quantity:       l.Quantity,
			Characteristic: &l.CharacteristicID,
			Series:         &l.SeriesID,
			RequireSeries:  true,
			CheckSerialQty: true,
		}
	}
	return lines
}

func (e *GoodsIssue) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateReferences(e.OrganizationID, e.PayerID, e.ContractID); err != nil {
		return err
	}
	if e.Basis.Type == customer_order.Definition.Name && (e.CustomerOrderID == nil || *e.CustomerOrderID != e.Basis.ID) {
		return apperror.NewValidation("Заказ покупателя не совпадает с основанием накладной").WithDetail("field", "customer_order_id")
	}
	for _, line := range e.Goods {
		if err := pricing.CheckSaleLine(line.LineNo, line.ItemKind, e.WarehouseID, line.Reserve, line.BinID); err != nil {
			return err
		}
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", line.LineNo))
		}
		if line.Reserve.IsNegative() || line.Reserve > line.Quantity {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: значение «Из резерва» не может быть отрицательным или больше количества", line.LineNo))
		}
		if line.Reserve.IsPositive() && e.CustomerOrderID == nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: чтобы отгрузить из резерва, укажите заказ покупателя", line.LineNo))
		}
		if line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена и сумма не могут быть отрицательными", line.LineNo))
		}
	}
	return e.SettlementTerms().Validate("prepayment")
}

// CanPost checks the document before posting; whether the warehouse holds
// the goods is the register's check.
func (e *GoodsIssue) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}

	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в накладную хотя бы одну строку")
	}
	for _, line := range e.Goods {
		if e.CustomerOrderID != nil && line.OrderLine == nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите строку заказа. Её можно определить, только если такое количество этой номенклатуры ждёт одна строка заказа", line.LineNo))
		}
	}
	return e.Validate(ctx)
}

// RegisterMovements takes every line's quantity from the organization's stock:
// its reserve from the order's, the rest from the free stock, and all of it
// from the line's bin; under an order
// it also takes the quantity from the order. The line is a sale: its
// quantity, revenue and VAT, costed by the month closing. The customer owes
// the total with VAT, less the advances that pay it.
func (e *GoodsIssue) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	order := stock.OrderOf(e.CustomerOrderID)
	var amount types.MinorUnits
	for _, line := range e.Goods {
		amount += line.Total
		if amount.IsNegative() {
			return apperror.NewValidation("Сумма накладной превышает допустимое значение")
		}
		charID := analytics.RefOf(line.CharacteristicID)
		seriesID := analytics.RefOf(line.SeriesID)
		warehouse := id.Nil()
		if pricing.Stocked(line.ItemKind) {
			warehouse = e.Warehouse()
			reserve := line.Reserve
			if order == stock.Free() {
				reserve = 0 // Validate refuses a reserve without an order
			}
			if reserve.IsPositive() {
				stock.Register.Expense(out, stock.Movement{
					OrganizationID: *e.OrganizationID, WarehouseID: warehouse,
					ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
					CustomerOrderID: order, Quantity: reserve,
				})
			}
			if free := line.Quantity - reserve; free.IsPositive() {
				stock.Register.Expense(out, stock.Movement{
					OrganizationID: *e.OrganizationID, WarehouseID: warehouse,
					ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
					CustomerOrderID: stock.Free(), Quantity: free,
				})
			}
			bin_stock.Register.Expense(out, bin_stock.Movement{
				OrganizationID: *e.OrganizationID, WarehouseID: warehouse,
				ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
				BinID: bin_stock.BinOf(line.BinID), Quantity: line.Quantity,
			})
		}
		if order != stock.Free() {
			customer_orders.Register.Expense(out, customer_orders.Movement{
				OrganizationID: *e.OrganizationID, CustomerOrderID: order, OrderLine: customer_orders.Line(*line.OrderLine),
				ItemID: line.ItemID, CharacteristicID: charID, Quantity: line.Quantity,
			})
		}
		sales.Register.Turnover(out, sales.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: warehouse,
			ItemID: line.ItemID, CharacteristicID: charID,
			CustomerID: e.CustomerID, CurrencyID: e.CurrencyID,
			Quantity: line.Quantity, Revenue: line.Total - line.VATAmount, VATAmount: line.VATAmount,
		})
	}
	if !amount.IsZero() {
		terms := e.SettlementTerms()
		debt := customer_settlements.Movement{
			OrganizationID: *e.OrganizationID, CounterpartyID: e.EffectivePayerID(),
			ContractID: customer_settlements.ContractOf(e.ContractID), CurrencyID: e.CurrencyID,
			Kind: settlements.Debt, SettlementDocument: terms.Document, Amount: amount,
		}
		customer_settlements.Register.Receipt(out, debt)
		for _, line := range terms.Prepayment {
			debt.Amount = line.Amount
			customer_settlements.Register.Expense(out, debt)
			advance := debt
			advance.Kind, advance.SettlementDocument = line.Kind, line.SettlementDocument
			customer_settlements.Register.Receipt(out, advance)
		}
	}
	return nil
}

var (
	_ accumulation.Source         = (*GoodsIssue)(nil)
	_ bins.Document               = (*GoodsIssue)(nil)
	_ analytics.Document          = (*GoodsIssue)(nil)
	_ settlement_parties.Document = (*GoodsIssue)(nil)
)
