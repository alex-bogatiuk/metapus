// Package goods_receipt is the goods receipt (Приходная накладная): parts
// received from a supplier into a warehouse. Posting adds them to the stock:
// free, or reserved for the customer order a line was bought for. A line that
// brings what was ordered names the supplier order and its line, and that much
// is no longer awaited from the supplier.
package goods_receipt

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/packaging"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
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
	Key: "goods_receipt", Name: "GoodsReceipt", Route: "goods-receipt", Table: "doc_goods_receipts",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{"organization": "organization_id"},
	// A document without a number gets the next one of its yearly series (ПН-2026-00001).
	Number: entity.NumberRule{Prefix: "ПН"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}, {Key: "prepayment", Field: "prepayment"}},
	// A receipt changed in a closed month moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// GoodsReceipt is one delivery from a supplier.
type GoodsReceipt struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:customer_order|supplier_order"`

	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	ContractID     *id.ID `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	SupplierID     id.ID  `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" binding:"required"`
	WarehouseID    id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	CurrencyID     id.ID  `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	// VATMode says whether the lines' amounts include VAT; empty takes the
	// default of the organization.
	VATMode vat.Mode `db:"vat_mode" json:"vatMode" meta:"label:НДС"`
	// InputVAT says whether the supplier's VAT is deducted or is part of the
	// cost of the goods; empty takes the default of the organization.
	InputVAT vat.Input `db:"input_vat" json:"inputVat" meta:"label:Входящий НДС"`
	// TotalAmount is what is owed for the document: the sum of the lines' Total.
	TotalAmount types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма,readOnly:true"`
	// DueDate is the last day to pay; an empty one takes the contract's term.
	DueDate *types.Date `db:"due_date" json:"dueDate,omitempty" meta:"label:Срок оплаты,copy:false"`
	// AllocationMode and Prepayment say how much of the advances to the
	// supplier pays the receipt (settlements.Resolve).
	AllocationMode settlements.Mode `db:"allocation_mode" json:"allocationMode" meta:"label:Зачёт аванса,default:auto,copy:false"`
	Goods          []GoodsLine      `db:"-" json:"goods" meta:"label:Товары"`
	Prepayment     []PrepaymentLine `db:"-" json:"prepayment" meta:"label:Зачёт аванса,copy:false"`
}

// PrepaymentLine is a row of the prepayment table part
// (doc_goods_receipts__prepayment): what of the advance for a supplier order,
// or of the one without an order, pays the receipt.
type PrepaymentLine struct {
	LineID          id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo          int              `db:"line_no" json:"lineNo" meta:"label:№"`
	SupplierOrderID *id.ID           `db:"supplier_order_id" json:"supplierOrderId,omitempty" meta:"label:Заказ поставщику,ref:supplier_order"`
	Amount          types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма"`
}

// GoodsLine is a row of the goods table part (doc_goods_receipts__goods).
type GoodsLine struct {
	LineID           id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество,recalc:packages*packageRatio,recalcOn:packages|packageRatio"`
	// PackageID, Packages and PackageRatio are how the quantity was entered:
	// so many packages of so many units (packaging.Fill). Quantity stays in
	// the item's unit.
	PackageID    *id.ID         `db:"package_id" json:"packageId,omitempty" meta:"label:Упаковка,ref:item_package,ownedBy:itemId"`
	Packages     types.Quantity `db:"packages" json:"packages" meta:"label:Упаковок,recalc:quantity/packageRatio,recalcOn:quantity|packageRatio,clearOn:packageId,copy:false"`
	PackageRatio types.Quantity `db:"package_ratio" json:"packageRatio" meta:"label:В упаковке,from:packageId.ratio,readOnly:true,total:false,copy:false"`
	// BinID is the bin the goods are put into; without one they lie outside the bins.
	BinID  *id.ID           `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	Price  types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount"`
	Amount types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	// VATRateID, VATAmount and Total: see vat.Apply. Total is what is owed.
	// The rate belongs to the item: with another one the form empties it, and
	// vat.Fill takes the new item's. The price stays: nothing prices a receipt.
	// The user may correct VATAmount to the supplier's (vat.Terms.SupplierTax).
	VATRateID *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,clearOn:amount|vatRateId"`
	Total     types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	// CustomerOrderID is the order the goods arrive reserved for (авторезерв),
	// none for the free stock. A copy is bought for no order.
	CustomerOrderID *id.ID `db:"customer_order_id" json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order,copy:false"`
	// SupplierOrderID and SupplierOrderLine are the supplier order's line the
	// goods were ordered by (supplier_order.GoodsLine.Code). An empty code is
	// filled by PickSupplierOrderLines.
	SupplierOrderID   *id.ID `db:"supplier_order_id" json:"supplierOrderId,omitempty" meta:"label:Заказ поставщику,ref:supplier_order,copy:false"`
	SupplierOrderLine *int   `db:"supplier_order_line" json:"supplierOrderLine,omitempty" meta:"label:Строка заказа поставщику,total:false,copy:false"`
	// PlacedOrderID is the customer order that line was bought for. It differs
	// from CustomerOrderID when the customer no longer needs the goods.
	PlacedOrderID *id.ID `db:"placed_order_id" json:"placedOrderId,omitempty" meta:"label:Куплено под заказ,ref:customer_order,readOnly:true,copy:false"`
}

func (GoodsReceipt) EntityDefinition() entity.Definition { return Definition }

func (e *GoodsReceipt) GetDocumentType() string { return Definition.Name }

func (e *GoodsReceipt) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties returns the references used to validate settlements.
func (e *GoodsReceipt) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: e.OrganizationID, ContractID: e.ContractID,
		CounterpartyID: e.SupplierID, CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Supply,
	}
}

// SettlementTerms are what the receipt is paid by and when (open_items).
func (e *GoodsReceipt) SettlementTerms() settlements.Terms {
	terms := settlements.Terms{
		Side: settlements.Suppliers, Document: entity.NewTypedRef(Definition.Name, e.ID), Total: e.TotalAmount,
		Mode: e.AllocationMode, DueDate: e.DueDate,
	}
	for _, line := range e.Goods {
		if line.SupplierOrderID != nil {
			if terms.Orders == nil {
				terms.Orders = map[entity.TypedRef]types.MinorUnits{}
			}
			terms.Orders[entity.NewTypedRef(settlements.SupplierOrder, *line.SupplierOrderID)] += line.Total
		}
	}
	for _, line := range e.Prepayment {
		prepaid := settlements.Line{LineID: line.LineID, LineNo: line.LineNo, Kind: settlements.Advance, Amount: line.Amount}
		if line.SupplierOrderID != nil {
			prepaid.SettlementDocument = entity.NewTypedRef(settlements.SupplierOrder, *line.SupplierOrderID)
		}
		terms.Prepayment = append(terms.Prepayment, prepaid)
	}
	return terms
}

// SetPrepayment keeps how the advances pay the receipt.
func (e *GoodsReceipt) SetPrepayment(mode settlements.Mode, lines []settlements.Line) {
	e.AllocationMode, e.Prepayment = mode, make([]PrepaymentLine, len(lines))
	for i, line := range lines {
		e.Prepayment[i] = PrepaymentLine{LineID: line.LineID, LineNo: line.LineNo, Amount: line.Amount}
		if !line.SettlementDocument.IsZero() {
			e.Prepayment[i].SupplierOrderID = new(line.SettlementDocument.ID)
		}
	}
}

// SetDueDate keeps the last day to pay.
func (e *GoodsReceipt) SetDueDate(due types.Date) { e.DueDate = &due }

// SetOrganizationID assigns the default organization by value.
func (e *GoodsReceipt) SetOrganizationID(organization id.ID) {
	e.OrganizationID = &organization
}

// PricedLines are the fields pricing.FillAmounts completes.
func (e *GoodsReceipt) PricedLines() []pricing.PricedLine {
	lines := make([]pricing.PricedLine, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount}
	}
	return lines
}

// PackedLines are the fields packaging.Fill completes.
func (e *GoodsReceipt) PackedLines() []packaging.Line {
	lines := make([]packaging.Line, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = packaging.Line{LineID: line.LineID, ItemID: line.ItemID, PackageID: &line.PackageID, Packages: &line.Packages, Ratio: &line.PackageRatio, Quantity: &line.Quantity}
	}
	return lines
}

// VATTerms are the fields VAT is calculated from and written to.
func (e *GoodsReceipt) VATTerms() vat.Terms {
	terms := vat.Terms{Organization: e.OrganizationID, Mode: &e.VATMode, Input: &e.InputVAT, SupplierTax: true, DocumentTotal: &e.TotalAmount, Lines: make([]vat.Line, len(e.Goods))}
	for i := range e.Goods {
		line := &e.Goods[i]
		terms.Lines[i] = vat.Line{LineID: line.LineID, Quantity: line.Quantity, ItemID: line.ItemID, Amount: line.Amount, RateID: &line.VATRateID, VATAmount: &line.VATAmount, Total: &line.Total}
	}
	return terms
}

// BinPlaces are the bins the lines name.
func (e *GoodsReceipt) BinPlaces() []bins.Place {
	places := make([]bins.Place, len(e.Goods))
	for i := range e.Goods {
		places[i] = bins.Place{LineNo: e.Goods[i].LineNo, Warehouse: e.WarehouseID, Bin: &e.Goods[i].BinID}
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *GoodsReceipt) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			Quantity:       l.Quantity,
			Characteristic: &l.CharacteristicID,
			Series:         &l.SeriesID,
			RequireSeries:  true,
			CheckSerialQty: true,
		}
	}
	return lines
}

// SeriesIDs returns all non-nil series referenced by this receipt (for origin sync).
func (e *GoodsReceipt) SeriesIDs() []id.ID {
	var out []id.ID
	for _, l := range e.Goods {
		if l.SeriesID != nil && !id.IsNil(*l.SeriesID) {
			out = append(out, *l.SeriesID)
		}
	}
	return out
}

func (e *GoodsReceipt) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateReferences(e.OrganizationID, nil, e.ContractID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", line.LineNo))
		}
		if line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена и сумма не могут быть отрицательными", line.LineNo))
		}
	}
	return e.SettlementTerms().Validate("prepayment")
}

// CanPost checks the document before posting.
func (e *GoodsReceipt) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.WarehouseID) {
		return apperror.NewValidation("Укажите склад")
	}
	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в накладную хотя бы одну строку")
	}
	for _, line := range e.Goods {
		if line.SupplierOrderID != nil && line.SupplierOrderLine == nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: ни одна строка заказа поставщику не ждёт столько этой номенклатуры. Уменьшите количество, а лишнее примите отдельной строкой без заказа поставщику", line.LineNo))
		}
	}
	return e.Validate(ctx)
}

// RegisterMovements adds every line's quantity to the organization's stock,
// free or reserved for the line's customer order, puts it into the line's
// bin, takes it from what the supplier order awaits, and records the line as
// a purchase, which the month closing takes into the stock's cost. The
// supplier is owed the total with VAT, less the advances that pay it.
func (e *GoodsReceipt) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	var amount types.MinorUnits
	for _, line := range e.Goods {
		amount += line.Total
		if amount.IsNegative() {
			return apperror.NewValidation("Сумма накладной превышает допустимое значение")
		}
		// VAT that is not deducted is part of what the goods cost.
		cost, deducted := line.Total-line.VATAmount, line.VATAmount
		if e.InputVAT != vat.Deduct {
			cost, deducted = line.Total, 0
		}
		charID := analytics.RefOf(line.CharacteristicID)
		seriesID := analytics.RefOf(line.SeriesID)
		stock.Register.Receipt(out, stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			CustomerOrderID: stock.OrderOf(line.CustomerOrderID), Quantity: line.Quantity,
		})
		bin_stock.Register.Receipt(out, bin_stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			BinID: bin_stock.BinOf(line.BinID), Quantity: line.Quantity,
		})
		if line.SupplierOrderID != nil {
			supplier_orders.Register.Expense(out, supplier_orders.Movement{
				OrganizationID: *e.OrganizationID, SupplierID: e.SupplierID, WarehouseID: e.WarehouseID,
				SupplierOrderID: *line.SupplierOrderID, OrderLine: supplier_orders.Line(*line.SupplierOrderLine),
				ItemID: line.ItemID, CharacteristicID: charID,
				CustomerOrderID: supplier_orders.OrderOf(line.PlacedOrderID), Quantity: line.Quantity,
			})
		}
		purchases.Register.Turnover(out, purchases.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID,
			SupplierID: e.SupplierID, CurrencyID: e.CurrencyID,
			Quantity: line.Quantity, Amount: cost, VATAmount: deducted,
		})
	}
	if !amount.IsZero() {
		terms := e.SettlementTerms()
		debt := supplier_settlements.Movement{
			OrganizationID: *e.OrganizationID, CounterpartyID: e.SupplierID,
			ContractID: customer_settlements.ContractOf(e.ContractID), CurrencyID: e.CurrencyID,
			Kind: settlements.Debt, SettlementDocument: terms.Document, Amount: amount,
		}
		supplier_settlements.Register.Receipt(out, debt)
		for _, line := range terms.Prepayment {
			debt.Amount = line.Amount
			supplier_settlements.Register.Expense(out, debt)
			advance := debt
			advance.Kind, advance.SettlementDocument = line.Kind, line.SettlementDocument
			supplier_settlements.Register.Receipt(out, advance)
		}
	}
	return nil
}

// Supplies is what the receipt reserves for customer orders and brings of what
// was placed for them (demand.Check).
func (e *GoodsReceipt) Supplies() (id.ID, map[demand.Key]demand.Supply) {
	supplies := map[demand.Key]demand.Supply{}
	add := func(order *id.ID, itemID, charID id.ID, reserved, placed types.Quantity) {
		if order != nil {
			key := demand.Key{Order: *order, Item: itemID, Characteristic: charID}
			s := supplies[key]
			supplies[key] = demand.Supply{Reserved: s.Reserved + reserved, Placed: s.Placed + placed}
		}
	}
	for _, line := range e.Goods {
		charID := analytics.RefOf(line.CharacteristicID)
		add(line.CustomerOrderID, line.ItemID, charID, line.Quantity, 0)
		add(line.PlacedOrderID, line.ItemID, charID, 0, -line.Quantity)
	}
	return *e.OrganizationID, supplies
}

var (
	_ accumulation.Source         = (*GoodsReceipt)(nil)
	_ demand.Supplier             = (*GoodsReceipt)(nil)
	_ bins.Document               = (*GoodsReceipt)(nil)
	_ analytics.Document          = (*GoodsReceipt)(nil)
	_ settlement_parties.Document = (*GoodsReceipt)(nil)
)
