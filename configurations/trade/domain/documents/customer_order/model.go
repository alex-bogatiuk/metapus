// Package customer_order is the customer order (Заказ покупателя): parts a
// customer ordered, with the quantity of each line reserved for the order
// from the warehouse's free stock. The rest is bought for the order: a goods
// receipt under the order reserves it on arrival. A goods issue under the
// order ships from the reserve.
//
// The order's state (order_state) decides what it does: an open order moves
// nothing, an order in progress reserves and awaits shipment, and a
// completed or cancelled one is closed: what was not shipped is cancelled
// and its reserve returns to the free stock (ApplyState).
package customer_order

import (
	"context"
	"database/sql/driver"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "customer_order", Name: "CustomerOrder", Route: "customer-order", Table: "doc_customer_orders",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{"organization": "organization_id"},
	// A document without a number gets the next one of its yearly series (ЗП-2026-00001).
	Number: entity.NumberRule{Prefix: "ЗП"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// The status of the order's state (статусная модель заказа): an open
	// order goes to work and back, and either one is completed or
	// cancelled. Reopening a closed order takes the right to reopen it,
	// since it takes back the reserve and awaits shipment again.
	Statuses: entity.StatusModel{
		Column: "status", Initial: string(order_state.Open), Values: order_state.Values,
		Transitions: []entity.StatusTransition{
			{From: []string{string(order_state.Open)}, To: string(order_state.InProgress)},
			{From: []string{string(order_state.InProgress)}, To: string(order_state.Open)},
			{From: []string{string(order_state.Open), string(order_state.InProgress)}, To: string(order_state.Completed)},
			{From: []string{string(order_state.Open), string(order_state.InProgress)}, To: string(order_state.Cancelled)},
			{From: closed, To: string(order_state.Open), Permission: "reopen", Label: "Возобновление закрытого заказа"},
			{From: closed, To: string(order_state.InProgress), Permission: "reopen", Label: "Возобновление закрытого заказа"},
		},
	},
}

var closed = []string{string(order_state.Completed), string(order_state.Cancelled)}

// CustomerOrder is one order of a customer.
type CustomerOrder struct {
	entity.Document
	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	PayerID        *id.ID `db:"payer_id" json:"payerId,omitempty" meta:"label:Плательщик,ref:counterparty"`
	ContractID     *id.ID `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	CustomerID     id.ID  `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" binding:"required"`
	WarehouseID    *id.ID `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	CurrencyID     id.ID  `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	PriceTypeID    *id.ID `db:"price_type_id" json:"priceTypeId,omitempty" meta:"label:Вид цен,ref:price_type"`
	// WorkOrderID is the work order the order supplies with goods and
	// materials (supply.go), if any. It is chosen once: a copy supplies none.
	WorkOrderID *id.ID `db:"work_order_id" json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order,copy:false,option:work_orders"`
	// VATMode says whether the lines' amounts include VAT; empty takes the
	// default of the organization.
	VATMode vat.Mode `db:"vat_mode" json:"vatMode" meta:"label:НДС"`
	// StateID is the order's state; an order without one is new, a copy too.
	StateID *id.ID `db:"state_id" json:"stateId,omitempty" meta:"label:Состояние,ref:customer_order_state,copy:false"`
	// Status is the status of the state when the order was last saved.
	Status order_state.Status `db:"status" json:"status" meta:"label:Статус,readOnly:true,copy:false"`
	// TotalAmount is what is owed for the document: the sum of the lines' Total.
	TotalAmount types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма,readOnly:true"`
	// ReleasedReserves records exact (item, characteristic, series) reserves
	// returned to free stock when the order closes (populated by ApplyState).
	ReleasedReserves ReleasedReserves `db:"released_reserves" json:"-"`
	Goods            []GoodsLine      `db:"-" json:"goods" meta:"label:Товары и услуги"`
}

// ReleasedReserve is one stock tuple returned to free stock on order close.
type ReleasedReserve struct {
	ItemID           id.ID          `json:"itemId"`
	CharacteristicID id.ID          `json:"characteristicId"`
	SeriesID         id.ID          `json:"seriesId"`
	Quantity         types.Quantity `json:"quantity"`
}

// ReleasedReserves persists a slice of ReleasedReserve in a JSONB column.
type ReleasedReserves []ReleasedReserve

// Value implements driver.Valuer.
func (r ReleasedReserves) Value() (driver.Value, error) {
	if len(r) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// Scan implements sql.Scanner.
func (r *ReleasedReserves) Scan(src any) error {
	if src == nil {
		*r = nil
		return nil
	}
	var raw []byte
	switch v := src.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("scan released_reserves: unsupported type %T", src)
	}
	if len(raw) == 0 {
		*r = nil
		return nil
	}
	var out []ReleasedReserve
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("unmarshal released_reserves: %w", err)
	}
	*r = out
	return nil
}

// GoodsLine is a row of the goods table part (doc_customer_orders__goods).
// Reserve is how much of Quantity the order takes from the free stock now.
type GoodsLine struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo" meta:"label:№"`
	// Code names the line for as long as it exists: lines move and change
	// their numbers, shipments refer to the code (КодСтроки). Codes come from
	// one sequence of the tenant, so a code names a line of one order only.
	Code   int   `db:"code" json:"code" meta:"label:Код строки,readOnly:true,total:false,copy:false"`
	ItemID id.ID `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	// CharacteristicID is the variant ordered (optional when option is OFF).
	CharacteristicID *id.ID `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	// SeriesID is optional on a customer order: required only when Reserve > 0 for
	// a series-tracked item; otherwise the concrete batch is chosen at receipt/issue.
	SeriesID *id.ID `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	// These values come from the catalog on selection and survive later edits.
	ItemKind item.Kind        `db:"item_kind" json:"itemKind" meta:"label:Вид,readOnly:true,copy:false"`
	Unit     string           `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true,copy:false"`
	TimeNorm types.Quantity   `db:"time_norm" json:"timeNorm" meta:"label:Норма (ч),readOnly:true,total:false,copy:false"`
	Tariff   types.MinorUnits `db:"tariff" json:"tariff" meta:"label:Тариф за час,total:false,clearOn:itemId"`
	Quantity types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество"`
	Reserve  types.Quantity   `db:"reserve" json:"reserve" meta:"label:Резерв"`
	// Price belongs to the item: with another one the form empties it, and
	// FillPrices takes the new item's when the order is saved.
	Price  types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount,clearOn:itemId"`
	Amount types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	// VATRateID, VATAmount and Total: see vat.Apply. Total is what is owed.
	// The rate belongs to the item as the price does: vat.Fill takes the new item's.
	VATRateID *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total     types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	// Cancelled is how much of Quantity a closed order no longer ships, and
	// Released how much reserve it returned to the free stock; ApplyState
	// fills both when the order is closed.
	Cancelled types.Quantity `db:"cancelled" json:"cancelled" meta:"label:Отменено,readOnly:true,copy:false"`
	Released  types.Quantity `db:"released" json:"released" meta:"label:Снято с резерва,readOnly:true,copy:false"`
	// WorkOrderLine is the code of the line of goods or materials this one
	// supplies in the order's work order.
	WorkOrderLine *int `db:"work_order_line" json:"workOrderLine,omitempty" meta:"label:Строка наряда,total:false,copy:false,option:work_orders"`
}

// Warehouse returns the register key, empty for a sale without stock.
func (e *CustomerOrder) Warehouse() id.ID {
	if e.WarehouseID == nil {
		return id.Nil()
	}
	return *e.WarehouseID
}

func (CustomerOrder) EntityDefinition() entity.Definition { return Definition }

func (e *CustomerOrder) GetDocumentType() string { return Definition.Name }

func (e *CustomerOrder) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// EffectivePayerID returns the customer when a separate payer is absent.
func (e *CustomerOrder) EffectivePayerID() id.ID {
	if e.PayerID == nil || id.IsNil(*e.PayerID) {
		return e.CustomerID
	}
	return *e.PayerID
}

// SettlementParties returns the references used to validate settlements.
func (e *CustomerOrder) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: e.OrganizationID, PayerID: e.PayerID, ContractID: e.ContractID,
		CounterpartyID: e.EffectivePayerID(), CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Sale,
	}
}

// SetOrganizationID assigns the default organization by value.
func (e *CustomerOrder) SetOrganizationID(organization id.ID) {
	e.OrganizationID = &organization
}

// SaleLines binds the document to the shared catalog and tariff calculation.
func (e *CustomerOrder) SaleLines() []pricing.SaleLine {
	if e == nil {
		return nil
	}
	lines := make([]pricing.SaleLine, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = pricing.SaleLine{
			LineID: line.LineID, ItemID: line.ItemID,
			Kind: &line.ItemKind, Unit: &line.Unit, TimeNorm: &line.TimeNorm, Tariff: &line.Tariff,
			PricedLine: pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount},
		}
	}
	return lines
}

// PricedLines are the fields pricing.FillAmounts completes.
func (e *CustomerOrder) PricedLines() []pricing.PricedLine {
	lines := make([]pricing.PricedLine, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount}
	}
	return lines
}

// VATTerms are the fields VAT is calculated from and written to.
func (e *CustomerOrder) VATTerms() vat.Terms {
	terms := vat.Terms{Organization: e.OrganizationID, Mode: &e.VATMode, DocumentTotal: &e.TotalAmount, Lines: make([]vat.Line, len(e.Goods))}
	for i := range e.Goods {
		line := &e.Goods[i]
		terms.Lines[i] = vat.Line{ItemID: line.ItemID, Amount: line.Amount, RateID: &line.VATRateID, VATAmount: &line.VATAmount, Total: &line.Total}
	}
	return terms
}

func (e *CustomerOrder) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateReferences(e.OrganizationID, e.PayerID, e.ContractID); err != nil {
		return err
	}
	if err := e.validatePriceType(); err != nil {
		return err
	}
	for _, line := range e.Goods {
		if err := pricing.CheckSaleLine(line.LineNo, line.ItemKind, e.WarehouseID, line.Reserve, nil); err != nil {
			return err
		}
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", line.LineNo))
		}
		if line.Reserve.IsNegative() || line.Reserve > line.Quantity {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: резерв не может быть отрицательным или больше количества", line.LineNo))
		}
		if line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена и сумма не могут быть отрицательными", line.LineNo))
		}
	}
	return e.validateSupply()
}

func (e *CustomerOrder) validatePriceType() error {
	if e.PriceTypeID != nil && id.IsNil(*e.PriceTypeID) {
		return apperror.NewValidation("Выберите вид цен или оставьте поле пустым").WithDetail("field", "price_type_id")
	}
	return nil
}

// CanPost checks the document before posting; whether the free stock holds
// the reserve is the stock register's check.
func (e *CustomerOrder) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}

	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в заказ хотя бы одну строку")
	}
	return e.Validate(ctx)
}

// AnalyticsLines exposes characteristic and series fields for validation.
// SeriesID is required only when reserving from warehouse stock (Reserve > 0).
func (e *CustomerOrder) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			ItemKind:       l.ItemKind,
			Quantity:       l.Reserve,
			Characteristic: &l.CharacteristicID,
			Series:         &l.SeriesID,
			RequireSeries:  l.Reserve.IsPositive(),
			CheckSerialQty: l.Reserve.IsPositive(),
		}
	}
	return lines
}

// RegisterMovements moves nothing for an open order. An order in progress
// or closed awaits its lines less what was cancelled and moves its reserve
// from the free stock to the order; a closed one moves what it released
// back, preserving exact (item, characteristic, series) tuples.
func (e *CustomerOrder) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if !e.Status.Moves() {
		return nil
	}
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		charID := analytics.RefOf(line.CharacteristicID)
		seriesID := analytics.RefOf(line.SeriesID)
		if awaited := line.Quantity - line.Cancelled; awaited.IsPositive() {
			customer_orders.Register.Receipt(out, customer_orders.Movement{
				OrganizationID: *e.OrganizationID, CustomerOrderID: e.ID, OrderLine: customer_orders.Line(line.Code),
				ItemID: line.ItemID, CharacteristicID: charID, Quantity: awaited,
			})
		}
		e.moveStock(out, line.ItemID, charID, seriesID, stock.Free(), e.ID, line.Reserve)
	}
	if e.Status.Closed() {
		if len(e.ReleasedReserves) > 0 {
			for _, rel := range e.ReleasedReserves {
				e.moveStock(out, rel.ItemID, rel.CharacteristicID, rel.SeriesID, e.ID, stock.Free(), rel.Quantity)
			}
		} else {
			// Fallback when a test constructs a closed order directly with line.Released.
			for _, line := range e.Goods {
				e.moveStock(out, line.ItemID, analytics.RefOf(line.CharacteristicID), analytics.RefOf(line.SeriesID), e.ID, stock.Free(), line.Released)
			}
		}
	}
	return nil
}

// moveStock moves quantity of the (item, characteristic, series) from one order's stock to another's.
func (e *CustomerOrder) moveStock(out *accumulation.Movements, itemID, charID, seriesID, from, to id.ID, quantity types.Quantity) {
	if !quantity.IsPositive() {
		return
	}
	stock.Register.Expense(out, stock.Movement{
		OrganizationID: *e.OrganizationID, WarehouseID: e.Warehouse(),
		ItemID: itemID, CharacteristicID: charID, SeriesID: seriesID,
		CustomerOrderID: from, Quantity: quantity,
	})
	stock.Register.Receipt(out, stock.Movement{
		OrganizationID: *e.OrganizationID, WarehouseID: e.Warehouse(),
		ItemID: itemID, CharacteristicID: charID, SeriesID: seriesID,
		CustomerOrderID: to, Quantity: quantity,
	})
}

var (
	_ accumulation.Source         = (*CustomerOrder)(nil)
	_ settlement_parties.Document = (*CustomerOrder)(nil)
	_ analytics.Document          = (*CustomerOrder)(nil)
)
