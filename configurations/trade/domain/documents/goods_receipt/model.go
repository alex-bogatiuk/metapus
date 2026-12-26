// Package goods_receipt is the goods receipt (Приходная накладная): parts
// received from a supplier into a warehouse. Posting adds them to the stock:
// free, or reserved for the customer order a line was bought for.
package goods_receipt

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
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
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// A receipt changed in a closed month moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// GoodsReceipt is one delivery from a supplier.
type GoodsReceipt struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:customer_order"`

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
	Goods       []GoodsLine      `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_goods_receipts__goods).
type GoodsLine struct {
	LineID   id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo   int              `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID   id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	Quantity types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество"`
	Price    types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount"`
	Amount   types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	// VATRateID, VATAmount and Total: see vat.Apply. Total is what is owed.
	// The rate belongs to the item: with another one the form empties it, and
	// vat.Fill takes the new item's. The price stays: nothing prices a receipt.
	// The user may correct VATAmount to the supplier's (vat.Terms.SupplierTax).
	VATRateID *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,clearOn:amount|vatRateId"`
	Total     types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	// CustomerOrderID is the order the line was bought for; it arrives
	// reserved for that order (авторезерв). A copy is bought for no order.
	CustomerOrderID *id.ID `db:"customer_order_id" json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order,copy:false"`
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

// VATTerms are the fields VAT is calculated from and written to.
func (e *GoodsReceipt) VATTerms() vat.Terms {
	terms := vat.Terms{Organization: e.OrganizationID, Mode: &e.VATMode, Input: &e.InputVAT, SupplierTax: true, DocumentTotal: &e.TotalAmount, Lines: make([]vat.Line, len(e.Goods))}
	for i := range e.Goods {
		line := &e.Goods[i]
		terms.Lines[i] = vat.Line{LineID: line.LineID, Quantity: line.Quantity, ItemID: line.ItemID, Amount: line.Amount, RateID: &line.VATRateID, VATAmount: &line.VATAmount, Total: &line.Total}
	}
	return terms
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
	return nil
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
	return e.Validate(ctx)
}

// RegisterMovements adds every line's quantity to the organization's stock,
// free or reserved for the line's customer order, and records the line as
// a purchase, which the month closing takes into the stock's cost. The
// supplier is owed the total with VAT.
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
		stock.Register.Receipt(out, stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID, ItemID: line.ItemID, CustomerOrderID: stock.OrderOf(line.CustomerOrderID), Quantity: line.Quantity,
		})
		purchases.Register.Turnover(out, purchases.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID, ItemID: line.ItemID, SupplierID: e.SupplierID, CurrencyID: e.CurrencyID,
			Quantity: line.Quantity, Amount: cost, VATAmount: deducted,
		})
	}
	if !amount.IsZero() {
		supplier_settlements.Register.Receipt(out, supplier_settlements.Movement{
			OrganizationID: *e.OrganizationID, CounterpartyID: e.SupplierID,
			ContractID: customer_settlements.ContractOf(e.ContractID), CurrencyID: e.CurrencyID, Amount: amount,
		})
	}
	return nil
}

var (
	_ accumulation.Source         = (*GoodsReceipt)(nil)
	_ settlement_parties.Document = (*GoodsReceipt)(nil)
)
