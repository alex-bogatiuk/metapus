// Package retail_receipt defines the чек ККМ document (doc_retail_receipts).
// A receipt belongs to an open retail shift and supports four operations:
//   - sale: retail sale of goods/services/works (stock/bin_stock Expense, sales Turnover +, funds Receipt for cash)
//   - return: retail return referencing an original sale receipt (stock/bin_stock Receipt, sales Turnover -, funds Expense for cash)
//   - work_order_payment: payment on a work order (customer_settlements Expense on Debt/Advance, funds Receipt for cash; ZERO stock/sales movements)
//   - work_order_refund: refund of a work order payment/advance (customer_settlements Receipt, funds Expense for cash; ZERO stock/sales movements)
package retail_receipt

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "retail_receipt", Name: "RetailReceipt", Route: "retail-receipt", Table: "doc_retail_receipts",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "ЧК"},
	RLSDimensions: map[string]string{"organization": "organization_id", "pos_register": "pos_register_id"},
	Parts:         []entity.Part{{Key: "goods", Field: "goods"}, {Key: "payments", Field: "payments"}},
	Sequence:      entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// RetailReceipt is one KKM receipt in a retail shift.
type RetailReceipt struct {
	entity.Document
	Basis             entity.TypedRef         `db:"basis" json:"basis" meta:"label:Основание,refs:work_order|retail_receipt,copy:false"`
	Operation         retail.ReceiptOperation `db:"operation" json:"operation" meta:"label:Вид операции,default:sale" binding:"required"`
	ShiftID           id.ID                   `db:"shift_id" json:"shiftId" meta:"label:Кассовая смена,ref:retail_shift" binding:"required"`
	PosRegisterID     id.ID                   `db:"pos_register_id" json:"posRegisterId" meta:"label:Касса ККМ,ref:pos_register,readOnly:true"`
	OrganizationID    *id.ID                  `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization,readOnly:true"`
	WarehouseID       *id.ID                  `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	CurrencyID        id.ID                   `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency,readOnly:true"`
	CustomerID        id.ID                   `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" binding:"required"`
	ContractID        *id.ID                  `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	OriginalReceiptID *id.ID                  `db:"original_receipt_id" json:"originalReceiptId,omitempty" meta:"label:Чек продажи,ref:retail_receipt,copy:false"`
	WorkOrderID       *id.ID                  `db:"work_order_id" json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order,option:work_orders,copy:false"`
	SettlementKind    settlements.Kind        `db:"settlement_kind" json:"settlementKind" meta:"label:Вид расчётов,readOnly:true,copy:false"`
	VATMode           vat.Mode                `db:"vat_mode" json:"vatMode" meta:"label:НДС"`
	TotalAmount       types.MinorUnits        `db:"total_amount" json:"totalAmount" meta:"label:Итого,readOnly:true"`
	CashAmount        types.MinorUnits        `db:"cash_amount" json:"cashAmount" meta:"label:Наличными,readOnly:true,copy:false"`
	CardAmount        types.MinorUnits        `db:"card_amount" json:"cardAmount" meta:"label:Картой,readOnly:true,copy:false"`
	SBPAmount         types.MinorUnits        `db:"sbp_amount" json:"sbpAmount" meta:"label:СБП,readOnly:true,copy:false"`
	Goods             []GoodsLine             `db:"-" json:"goods" meta:"label:Товары и услуги"`
	Payments          []PaymentLine           `db:"-" json:"payments" meta:"label:Оплата"`
}

// GoodsLine is a row of doc_retail_receipts__goods.
type GoodsLine struct {
	LineID           id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int              `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID           `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID           `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string           `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	ItemKind         item.Kind        `db:"item_kind" json:"itemKind" meta:"label:Вид,readOnly:true,copy:false"`
	Unit             string           `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true,copy:false"`
	Quantity         types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество"`
	BinID            *id.ID           `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	Price            types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount,clearOn:itemId"`
	Amount           types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	VATRateID        *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount        types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total            types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
}

// PaymentLine is a row of doc_retail_receipts__payments.
type PaymentLine struct {
	LineID id.ID                `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int                  `db:"line_no" json:"lineNo" meta:"label:№"`
	Method retail.PaymentMethod `db:"method" json:"method" meta:"label:Способ оплаты,default:cash" binding:"required"`
	Amount types.MinorUnits     `db:"amount" json:"amount" meta:"label:Сумма"`
}

func (RetailReceipt) EntityDefinition() entity.Definition { return Definition }

func (d *RetailReceipt) GetDocumentType() string { return Definition.Name }

func (d *RetailReceipt) GetRLSDimensions() map[string]string {
	dims := settlement_parties.OrganizationDimensions(d.OrganizationID)
	if dims != nil && !id.IsNil(d.PosRegisterID) {
		dims["pos_register"] = d.PosRegisterID.String()
	}
	return dims
}

func (d *RetailReceipt) Warehouse() id.ID {
	if d.WarehouseID == nil {
		return id.Nil()
	}
	return *d.WarehouseID
}

func (d *RetailReceipt) SetOrganizationID(org id.ID) { d.OrganizationID = &org }

func (d *RetailReceipt) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: d.OrganizationID,
		ContractID:     d.ContractID,
		CounterpartyID: d.CustomerID,
		CurrencyID:     d.CurrencyID,
		ContractKind:   settlement_parties.Sale,
	}
}

// PricedLines are the fields pricing.FillAmounts completes.
func (d *RetailReceipt) PricedLines() []pricing.PricedLine {
	lines := make([]pricing.PricedLine, len(d.Goods))
	for i := range d.Goods {
		line := &d.Goods[i]
		lines[i] = pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount}
	}
	return lines
}

// VATTerms are the fields vat.Apply calculates.
func (d *RetailReceipt) VATTerms() vat.Terms {
	terms := vat.Terms{Organization: d.OrganizationID, Mode: &d.VATMode, DocumentTotal: &d.TotalAmount, Lines: make([]vat.Line, len(d.Goods))}
	for i := range d.Goods {
		line := &d.Goods[i]
		terms.Lines[i] = vat.Line{ItemID: line.ItemID, Amount: line.Amount, RateID: &line.VATRateID, VATAmount: &line.VATAmount, Total: &line.Total}
	}
	return terms
}

// BinPlaces are the bins named on retail sale/return lines.
func (d *RetailReceipt) BinPlaces() []bins.Place {
	if !d.Operation.IsSaleOrReturn() {
		return nil
	}
	places := make([]bins.Place, len(d.Goods))
	for i := range d.Goods {
		places[i] = bins.Place{LineNo: d.Goods[i].LineNo, Warehouse: d.Warehouse(), Bin: &d.Goods[i].BinID}
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (d *RetailReceipt) AnalyticsLines() []analytics.Line {
	if !d.Operation.IsSaleOrReturn() {
		return nil
	}
	lines := make([]analytics.Line, len(d.Goods))
	for i := range d.Goods {
		l := &d.Goods[i]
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

// SyncPayments recomputes CashAmount, CardAmount, SBPAmount from Payments
// and returns the payment split. For work-order receipts (which have no goods),
// TotalAmount is set to the payment sum.
func (d *RetailReceipt) SyncPayments() retail.PaymentSplit {
	var split retail.PaymentSplit
	for _, p := range d.Payments {
		switch p.Method {
		case retail.PaymentCash:
			split.Cash += p.Amount
		case retail.PaymentCard:
			split.Card += p.Amount
		case retail.PaymentSBP:
			split.SBP += p.Amount
		}
	}
	d.CashAmount, d.CardAmount, d.SBPAmount = split.Cash, split.Card, split.SBP
	if d.Operation.IsWorkOrder() {
		d.TotalAmount = split.Total()
	}
	return split
}

func (d *RetailReceipt) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	if !d.Operation.Valid() {
		return apperror.NewValidation("Выберите вид операции чека").WithDetail("field", "operation")
	}
	if id.IsNil(d.ShiftID) {
		return apperror.NewValidation("Укажите кассовую смену").WithDetail("field", "shiftId")
	}
	if id.IsNil(d.CustomerID) {
		return apperror.NewValidation("Укажите покупателя").WithDetail("field", "customerId")
	}
	if err := settlement_parties.ValidateOptionalReferences(nil, d.ContractID); err != nil {
		return err
	}

	switch d.Operation {
	case retail.OperationSale:
		if d.OriginalReceiptID != nil {
			return apperror.NewValidation("Чек продажи указывается только для возврата").WithDetail("field", "originalReceiptId")
		}
		if d.WorkOrderID != nil {
			return apperror.NewValidation("Для оплаты заказ-наряда выберите операцию «Оплата заказ-наряда»").WithDetail("field", "workOrderId")
		}
	case retail.OperationReturn:
		if d.OriginalReceiptID == nil || id.IsNil(*d.OriginalReceiptID) {
			return apperror.NewValidation("Для возврата укажите исходный чек продажи").WithDetail("field", "originalReceiptId")
		}
		if *d.OriginalReceiptID == d.ID {
			return apperror.NewValidation("Чек не может ссылаться сам на себя").WithDetail("field", "originalReceiptId")
		}
		if d.WorkOrderID != nil {
			return apperror.NewValidation("Для возврата оплаты заказ-наряда выберите операцию «Возврат по заказ-наряду»").WithDetail("field", "workOrderId")
		}
	case retail.OperationWorkOrderPayment, retail.OperationWorkOrderRefund:
		if d.WorkOrderID == nil || id.IsNil(*d.WorkOrderID) {
			return apperror.NewValidation("Укажите заказ-наряд").WithDetail("field", "workOrderId")
		}
		if d.Operation == retail.OperationWorkOrderPayment && d.OriginalReceiptID != nil {
			return apperror.NewValidation("Чек продажи не указывается при расчётах по заказ-наряду").WithDetail("field", "originalReceiptId")
		}
		if len(d.Goods) > 0 {
			return apperror.NewValidation("При оплате или возврате по заказ-наряду таблица товаров должна быть пустой: реализация уже учтена в заказ-наряде").WithDetail("field", "goods")
		}
	}

	for _, line := range d.Goods {
		if err := pricing.CheckSaleLine(line.LineNo, line.ItemKind, d.WarehouseID, 0, line.BinID); err != nil {
			return err
		}
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", line.LineNo))
		}
		if line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена и сумма не могут быть отрицательными", line.LineNo))
		}
	}

	var payTotal types.MinorUnits
	for i, p := range d.Payments {
		if !p.Method.Valid() {
			return apperror.NewValidation(fmt.Sprintf("Оплата %d: выберите способ оплаты", i+1)).WithDetail("field", "payments")
		}
		if p.Amount <= 0 {
			return apperror.NewValidation(fmt.Sprintf("Оплата %d: сумма должна быть больше нуля", i+1)).WithDetail("field", "payments")
		}
		payTotal += p.Amount
		if payTotal.IsNegative() {
			return apperror.NewValidation("Сумма оплат превышает допустимое значение").WithDetail("field", "payments")
		}
	}
	return nil
}

func (d *RetailReceipt) CanPost(ctx context.Context) error {
	if err := d.Document.CanPost(ctx); err != nil {
		return err
	}
	if err := d.Validate(ctx); err != nil {
		return err
	}
	if d.Operation.IsSaleOrReturn() && len(d.Goods) == 0 {
		return apperror.NewValidation("Добавьте в чек хотя бы одну строку товара или услуги").WithDetail("field", "goods")
	}
	if len(d.Payments) == 0 {
		return apperror.NewValidation("Укажите хотя бы один способ оплаты").WithDetail("field", "payments")
	}
	split := d.SyncPayments()
	if d.TotalAmount <= 0 {
		return apperror.NewValidation("Сумма чека должна быть больше нуля").WithDetail("field", "totalAmount")
	}
	if split.Total() != d.TotalAmount {
		return apperror.NewValidation("Сумма по способам оплаты должна равняться итогу чека").WithDetail("field", "payments")
	}
	if d.Operation.IsWorkOrder() && d.SettlementKind != settlements.Debt && d.SettlementKind != settlements.Advance {
		return apperror.NewValidation("Не определён вид расчётов по заказ-наряду. Сохраните чек перед проведением")
	}
	return nil
}

// RegisterMovements writes the accounting movements of the receipt:
//   - sale: stock/bin_stock Expense, sales Turnover (+), funds Receipt on PosRegister (cash only).
//   - return: stock/bin_stock Receipt, sales Turnover (-), funds Expense on PosRegister (cash only).
//   - work_order_payment: customer_settlements Expense on WorkOrder (Debt or Advance), funds Receipt (cash only). NO stock/sales movements!
//   - work_order_refund: customer_settlements Receipt on WorkOrder (Debt or Advance), funds Expense (cash only). NO stock/sales movements!
func (d *RetailReceipt) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(d.OrganizationID); err != nil {
		return err
	}
	if id.IsNil(d.PosRegisterID) || id.IsNil(d.CurrencyID) {
		return apperror.NewValidation("У чека не заполнены касса ККМ или валюта")
	}
	org := *d.OrganizationID
	split := d.SyncPayments()

	// Cash portion moves the KKM cash drawer in the funds register.
	// Card and SBP payments are reconciled in the shift totals without inflating physical cash.
	if split.Cash > 0 {
		fm := funds.Movement{
			OrganizationID: org,
			Account:        retail.PosAccount(d.PosRegisterID),
			CurrencyID:     d.CurrencyID,
			Amount:         split.Cash,
		}
		if d.Operation.IsRefund() {
			funds.Register.Expense(out, fm)
		} else {
			funds.Register.Receipt(out, fm)
		}
	}

	switch d.Operation {
	case retail.OperationSale, retail.OperationReturn:
		sign, source := int64(1), entity.TypedRef{}
		if d.Operation == retail.OperationReturn {
			sign = -1
			if d.OriginalReceiptID != nil {
				source = entity.NewTypedRef(Definition.Name, *d.OriginalReceiptID)
			}
		}
		for _, line := range d.Goods {
			charID := analytics.RefOf(line.CharacteristicID)
			seriesID := analytics.RefOf(line.SeriesID)
			warehouse := id.Nil()
			if pricing.Stocked(line.ItemKind) {
				warehouse = d.Warehouse()
				sm := stock.Movement{
					OrganizationID:   org,
					WarehouseID:      warehouse,
					ItemID:           line.ItemID,
					CharacteristicID: charID,
					SeriesID:         seriesID,
					CustomerOrderID:  stock.Free(),
					Quantity:         line.Quantity,
				}
				bm := bin_stock.Movement{
					OrganizationID:   org,
					WarehouseID:      warehouse,
					ItemID:           line.ItemID,
					CharacteristicID: charID,
					SeriesID:         seriesID,
					BinID:            bin_stock.BinOf(line.BinID),
					Quantity:         line.Quantity,
				}
				if d.Operation == retail.OperationSale {
					stock.Register.Expense(out, sm)
					bin_stock.Register.Expense(out, bm)
				} else {
					stock.Register.Receipt(out, sm)
					bin_stock.Register.Receipt(out, bm)
				}
			}
			rev := line.Total - line.VATAmount
			sales.Register.Turnover(out, sales.Movement{
				OrganizationID:   org,
				WarehouseID:      warehouse,
				ItemID:           line.ItemID,
				CharacteristicID: charID,
				CustomerID:       d.CustomerID,
				CurrencyID:       d.CurrencyID,
				SourceDocument:   source,
				Quantity:         types.Quantity(sign * int64(line.Quantity)),
				Revenue:          types.MinorUnits(sign * int64(rev)),
				VATAmount:        types.MinorUnits(sign * int64(line.VATAmount)),
			})
		}
	case retail.OperationWorkOrderPayment, retail.OperationWorkOrderRefund:
		// Zero stock, bin_stock, or sales movements: work_order already realized goods and works.
		if d.WorkOrderID == nil || id.IsNil(*d.WorkOrderID) {
			return apperror.NewValidation("Укажите заказ-наряд")
		}
		cm := customer_settlements.Movement{
			OrganizationID:     org,
			CounterpartyID:     d.CustomerID,
			ContractID:         customer_settlements.ContractOf(d.ContractID),
			CurrencyID:         d.CurrencyID,
			Kind:               d.SettlementKind,
			SettlementDocument: entity.NewTypedRef(settlements.WorkOrder, *d.WorkOrderID),
			Amount:             d.TotalAmount,
		}
		if d.Operation == retail.OperationWorkOrderRefund {
			customer_settlements.Register.Receipt(out, cm)
		} else {
			customer_settlements.Register.Expense(out, cm)
		}
	}
	return nil
}

var (
	_ accumulation.Source         = (*RetailReceipt)(nil)
	_ bins.Document               = (*RetailReceipt)(nil)
	_ analytics.Document          = (*RetailReceipt)(nil)
	_ settlement_parties.Document = (*RetailReceipt)(nil)
)
