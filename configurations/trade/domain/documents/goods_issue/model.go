// Package goods_issue is the goods issue (Расходная накладная): parts sold
// to a customer from a warehouse. Posting takes them from the organization's
// stock: each line's Reserve from the reserve of the issue's
// customer order, the rest from the free stock. Under an order it also takes
// the shipped quantity from the order's line each line names. The registers refuse an issue of more
// than the organization has at the warehouse, than is free, than the order reserved or than it
// ordered.
package goods_issue

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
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
	Key: "goods_issue", Name: "GoodsIssue", Route: "goods-issue", Table: "doc_goods_issues",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{"organization": "organization_id"},
	// A document without a number gets the next one of its yearly series (РН-2026-00001).
	Number: entity.NumberRule{Prefix: "РН"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// An issue changed in a closed month moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// GoodsIssue is one sale of parts to a customer.
type GoodsIssue struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:customer_order"`

	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	PayerID        *id.ID `db:"payer_id" json:"payerId,omitempty" meta:"label:Плательщик,ref:counterparty"`
	ContractID     *id.ID `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	CustomerID     id.ID  `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" binding:"required"`
	WarehouseID    id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	CurrencyID     id.ID  `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	// VATMode says whether the lines' amounts include VAT; empty takes the
	// default of the organization.
	VATMode vat.Mode `db:"vat_mode" json:"vatMode" meta:"label:НДС"`
	// CustomerOrderID is the order the issue ships, if any. A copy ships no
	// order, so it takes neither the order nor what its lines have from it.
	CustomerOrderID *id.ID `db:"customer_order_id" json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order,copy:false"`
	// TotalAmount is what is owed for the document: the sum of the lines' Total.
	TotalAmount types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма,readOnly:true"`
	Goods       []GoodsLine      `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_goods_issues__goods).
type GoodsLine struct {
	LineID   id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo   int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID   id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	Quantity types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	// Reserve is how much of Quantity comes from the order's reserve.
	Reserve types.Quantity   `db:"reserve" json:"reserve" meta:"label:Из резерва,copy:false"`
	Price   types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount"`
	Amount  types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	// VATRateID, VATAmount and Total: see vat.Apply. Total is what is owed.
	// The rate belongs to the item: with another one the form empties it, and
	// vat.Fill takes the new item's. The price stays: nothing prices an issue.
	VATRateID *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total     types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	// OrderLine is the code of the customer order's line this one ships
	// (customer_order.GoodsLine.Code). PickOrderLines fills an empty one.
	OrderLine *int `db:"order_line" json:"orderLine,omitempty" meta:"label:Строка заказа,total:false,copy:false"`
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

// SetOrganizationID assigns the default organization by value.
func (e *GoodsIssue) SetOrganizationID(organization id.ID) {
	e.OrganizationID = &organization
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
	return nil
}

// CanPost checks the document before posting; whether the warehouse holds
// the goods is the register's check.
func (e *GoodsIssue) CanPost(ctx context.Context) error {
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
		if e.CustomerOrderID != nil && line.OrderLine == nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите строку заказа. Её можно определить, только если такое количество этой номенклатуры ждёт одна строка заказа", line.LineNo))
		}
	}
	return e.Validate(ctx)
}

// RegisterMovements takes every line's quantity from the organization's stock:
// its reserve from the order's, the rest from the free stock; under an order
// it also takes the quantity from the order. The line is a sale: its
// quantity, revenue and VAT, costed by the month closing. The customer owes
// the total with VAT.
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
		reserve := line.Reserve
		if order == stock.Free() {
			reserve = 0 // Validate refuses a reserve without an order
		}
		if reserve.IsPositive() {
			stock.Register.Expense(out, stock.Movement{
				OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID, ItemID: line.ItemID, CustomerOrderID: order, Quantity: reserve,
			})
		}
		if free := line.Quantity - reserve; free.IsPositive() {
			stock.Register.Expense(out, stock.Movement{
				OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID, ItemID: line.ItemID, CustomerOrderID: stock.Free(), Quantity: free,
			})
		}
		if order != stock.Free() {
			customer_orders.Register.Expense(out, customer_orders.Movement{
				OrganizationID: *e.OrganizationID, CustomerOrderID: order, OrderLine: customer_orders.Line(*line.OrderLine),
				ItemID: line.ItemID, Quantity: line.Quantity,
			})
		}
		sales.Register.Turnover(out, sales.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID, ItemID: line.ItemID, CustomerID: e.CustomerID, CurrencyID: e.CurrencyID,
			Quantity: line.Quantity, Revenue: line.Total - line.VATAmount, VATAmount: line.VATAmount,
		})
	}
	if !amount.IsZero() {
		customer_settlements.Register.Receipt(out, customer_settlements.Movement{
			OrganizationID: *e.OrganizationID, CounterpartyID: e.EffectivePayerID(),
			ContractID: customer_settlements.ContractOf(e.ContractID), CurrencyID: e.CurrencyID, Amount: amount,
		})
	}
	return nil
}

var (
	_ accumulation.Source         = (*GoodsIssue)(nil)
	_ settlement_parties.Document = (*GoodsIssue)(nil)
)
