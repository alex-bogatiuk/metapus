// Package supplier_order is the supplier order (Заказ поставщику): what is
// ordered from whom, for which warehouse and by when. A posted order awaits its
// lines; goods receipts bring them, in parts or not, and what the supplier
// refused is no longer awaited.
//
// A line may be bought for a customer order: then it places that order's demand
// (package demand), and on arrival the goods are reserved for it.
package supplier_order

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/packaging"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Status is the status of a supplier order. Whether it is ordered at all is
// told by its posting: an unposted order is being prepared.
type Status string

// The statuses of a supplier order.
const (
	InProgress Status = "in_progress"
	Completed  Status = "completed"
	Cancelled  Status = "cancelled"
)

// Closed tells whether the order awaits nothing more.
func (s Status) Closed() bool { return s == Completed || s == Cancelled }

var closed = []string{string(Completed), string(Cancelled)}

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "supplier_order", Name: "SupplierOrder", Route: "supplier-order", Table: "doc_supplier_orders",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{"organization": "organization_id", "warehouse": "warehouse_id"},
	// A document without a number gets the next one of its yearly series (ЗС-2026-00001).
	Number: entity.NumberRule{Prefix: "ЗС"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	Statuses: entity.StatusModel{
		Column: "status", Initial: string(InProgress),
		Values: []entity.StatusValue{
			{Value: string(InProgress), Label: "В работе"},
			{Value: string(Completed), Label: "Выполнен", Closed: true},
			{Value: string(Cancelled), Label: "Отменён", Closed: true},
		},
		// Reopening a closed order takes the right to, as the customer order's does.
		Transitions: []entity.StatusTransition{
			{From: []string{string(InProgress)}, To: string(Completed)},
			{From: []string{string(InProgress)}, To: string(Cancelled)},
			{From: closed, To: string(InProgress), Permission: "reopen", Label: "Возобновление закрытого заказа"},
		},
	},
}

// SupplierOrder is one order to a supplier.
type SupplierOrder struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:customer_order,copy:false"`

	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	SupplierID     id.ID  `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" binding:"required"`
	ContractID     *id.ID `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	WarehouseID    id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	// ExpectedDate is the day the goods are expected on.
	ExpectedDate    *types.Date `db:"expected_date" json:"expectedDate,omitempty" meta:"label:Ожидаемая дата,copy:false"`
	CurrencyID      id.ID       `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	PriceCurrencyID *id.ID      `db:"price_currency_id" json:"priceCurrencyId,omitempty" meta:"label:Валюта прайса,ref:currency"`
	// VATMode says whether the lines' amounts include VAT; empty takes the
	// default of the organization.
	VATMode vat.Mode `db:"vat_mode" json:"vatMode" meta:"label:НДС"`
	// Status is a new order's InProgress; a copy's too.
	Status Status `db:"status" json:"status" meta:"label:Статус,copy:false"`
	// TotalAmount is what was ordered: the sum of the lines' Total. What the
	// supplier refused stays in it.
	TotalAmount types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма,readOnly:true"`
	Goods       []GoodsLine      `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_supplier_orders__goods).
type GoodsLine struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo" meta:"label:№"`
	// Code names the line for its receipts for as long as it exists (line_codes).
	Code             int            `db:"code" json:"code" meta:"label:Код строки,readOnly:true,total:false,copy:false"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество,recalc:packages*packageRatio,recalcOn:packages|packageRatio"`
	// PackageID, Packages and PackageRatio are how the quantity was entered:
	// so many packages of so many units (packaging.Fill). Quantity stays in
	// the item's unit.
	PackageID     *id.ID            `db:"package_id" json:"packageId,omitempty" meta:"label:Упаковка,ref:item_package,ownedBy:itemId"`
	Packages      types.Quantity    `db:"packages" json:"packages" meta:"label:Упаковок,recalc:quantity/packageRatio,recalcOn:quantity|packageRatio,clearOn:packageId,copy:false"`
	PackageRatio  types.Quantity    `db:"package_ratio" json:"packageRatio" meta:"label:В упаковке,from:packageId.ratio,readOnly:true,total:false,copy:false"`
	Price         *types.MinorUnits `db:"price" json:"price,omitempty" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount,clearOn:itemId,copy:false"`
	PriceOrigin   string            `db:"price_origin" json:"priceOrigin" meta:"label:Источник цены,readOnly:true,copy:false"`
	RefreshPrice  bool              `db:"refresh_price" json:"refreshPrice" meta:"label:Обновить цену при записи,copy:false"`
	PriceSnapshot json.RawMessage   `db:"price_snapshot" json:"-"`
	Amount        types.MinorUnits  `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price,clearOn:itemId,copy:false"`
	// VATRateID, VATAmount and Total: see vat.Apply.
	VATRateID *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total     types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	// CustomerOrderID is whom the line is bought for, none for the stock.
	CustomerOrderID *id.ID `db:"customer_order_id" json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order,copy:false"`
	// Refused is how much of Quantity the supplier will not bring. It is not
	// awaited, so the customer order lacks it again.
	Refused types.Quantity `db:"refused" json:"refused" meta:"label:Отказ,copy:false"`
	// Cancelled is what a closed order no longer awaits; ApplyStatus fills it.
	Cancelled types.Quantity `db:"cancelled" json:"cancelled" meta:"label:Не поставлено,readOnly:true,copy:false"`
}

// Awaited is how much of the line the posted order awaits before any receipt.
func (l GoodsLine) Awaited() types.Quantity { return l.Quantity - l.Refused - l.Cancelled }

func (SupplierOrder) EntityDefinition() entity.Definition { return Definition }

func (e *SupplierOrder) GetDocumentType() string { return Definition.Name }

func (e *SupplierOrder) GetRLSDimensions() map[string]string {
	dims := settlement_parties.OrganizationDimensions(e.OrganizationID)
	dims["warehouse"] = e.WarehouseID.String()
	return dims
}

// SettlementParties returns the references used to validate settlements.
func (e *SupplierOrder) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: e.OrganizationID, ContractID: e.ContractID,
		CounterpartyID: e.SupplierID, CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Supply,
	}
}

// SetOrganizationID assigns the default organization by value.
func (e *SupplierOrder) SetOrganizationID(organization id.ID) { e.OrganizationID = &organization }

// UnitPrice is used by calculations of amounts already agreed in the order.
// An unpriced line contributes nothing to advances and receipts.
func (l GoodsLine) UnitPrice() types.MinorUnits {
	if l.Price == nil {
		return 0
	}
	return *l.Price
}

// PackedLines are the fields packaging.Fill completes.
func (e *SupplierOrder) PackedLines() []packaging.Line {
	lines := make([]packaging.Line, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = packaging.Line{LineID: line.LineID, ItemID: line.ItemID, PackageID: &line.PackageID, Packages: &line.Packages, Ratio: &line.PackageRatio, Quantity: &line.Quantity}
	}
	return lines
}

// VATTerms are the fields VAT is calculated from and written to.
func (e *SupplierOrder) VATTerms() vat.Terms {
	terms := vat.Terms{Organization: e.OrganizationID, Mode: &e.VATMode, DocumentTotal: &e.TotalAmount, Lines: make([]vat.Line, len(e.Goods))}
	for i := range e.Goods {
		line := &e.Goods[i]
		terms.Lines[i] = vat.Line{ItemID: line.ItemID, Amount: line.Amount, RateID: &line.VATRateID, VATAmount: &line.VATAmount, Total: &line.Total}
	}
	return terms
}

func (e *SupplierOrder) Validate(ctx context.Context) error {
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
		if line.Refused.IsNegative() || line.Refused > line.Quantity {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: отказ не может быть отрицательным или больше количества", line.LineNo))
		}
		if line.Price != nil && line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена и сумма не могут быть отрицательными", line.LineNo))
		}
	}
	return nil
}

// CanPost checks the document before posting.
func (e *SupplierOrder) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.WarehouseID) {
		return apperror.NewValidation("Укажите склад")
	}
	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в заказ хотя бы одну строку")
	}
	return e.Validate(ctx)
}

// AnalyticsLines exposes line characteristics for validation (series are
// assigned later when the supplier delivers the batch).
func (e *SupplierOrder) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			Quantity:       l.Quantity,
			Characteristic: &l.CharacteristicID,
		}
	}
	return lines
}

// RegisterMovements awaits every line less what was refused and cancelled.
func (e *SupplierOrder) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		if awaited := line.Awaited(); awaited.IsPositive() {
			supplier_orders.Register.Receipt(out, supplier_orders.Movement{
				OrganizationID: *e.OrganizationID, SupplierID: e.SupplierID, WarehouseID: e.WarehouseID,
				SupplierOrderID: e.ID, OrderLine: supplier_orders.Line(line.Code),
				ItemID: line.ItemID, CharacteristicID: analytics.RefOf(line.CharacteristicID),
				CustomerOrderID: supplier_orders.OrderOf(line.CustomerOrderID), Quantity: awaited,
			})
		}
	}
	return nil
}

// Supplies is what the order places for customer orders (demand.Check).
func (e *SupplierOrder) Supplies() (id.ID, map[demand.Key]demand.Supply) {
	supplies := map[demand.Key]demand.Supply{}
	for _, line := range e.Goods {
		if line.CustomerOrderID != nil {
			key := demand.Key{Order: *line.CustomerOrderID, Item: line.ItemID, Characteristic: analytics.RefOf(line.CharacteristicID)}
			s := supplies[key]
			s.Placed += line.Awaited()
			supplies[key] = s
		}
	}
	return *e.OrganizationID, supplies
}

var (
	_ accumulation.Source         = (*SupplierOrder)(nil)
	_ settlement_parties.Document = (*SupplierOrder)(nil)
	_ demand.Supplier             = (*SupplierOrder)(nil)
	_ analytics.Document          = (*SupplierOrder)(nil)
)
