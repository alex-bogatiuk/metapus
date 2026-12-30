package retail_receipt

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Enabled reports whether the «Розничные продажи» option is active.
type Enabled func(context.Context) (bool, error)

func requireEnabled(ctx context.Context, enabled Enabled) error {
	if enabled == nil {
		return nil
	}
	on, err := enabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Включите опцию «Розничные продажи» в настройках")
	}
	return nil
}

// Prepare locks the open shift (and original receipt or work order when
// applicable), fills derived header & line fields, and validates business rules
// before saving a retail receipt.
func Prepare(ctx context.Context, r retail.Reader, items retail.ItemReader, enabled Enabled, doc, stored *RetailReceipt) error {
	if err := requireEnabled(ctx, enabled); err != nil {
		return err
	}
	if stored != nil {
		if stored.ShiftID != doc.ShiftID {
			return apperror.NewValidation("Нельзя перенести чек в другую кассовую смену").WithDetail("field", "shiftId")
		}
		if stored.Operation == retail.OperationSale {
			hasRet, err := r.HasPostedReturns(ctx, stored.ID)
			if err != nil {
				return err
			}
			if hasRet {
				return apperror.NewBusinessRule(retail.CodeReceiptHasReturns, "По чеку оформлены возвраты. Сначала отмените проведение чеков возврата")
			}
		}
	}

	shift, err := r.LockShift(ctx, doc.ShiftID)
	if err != nil {
		return err
	}
	if shift == nil || shift.DeletionMark {
		return apperror.NewValidation("Кассовая смена не найдена или помечена на удаление").WithDetail("field", "shiftId")
	}
	if shift.Status != retail.ShiftOpen {
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Кассовая смена закрыта: оформление и изменение чеков недоступно")
	}
	pos, err := r.LockPosRegister(ctx, shift.PosRegisterID)
	if err != nil {
		return err
	}
	if pos == nil {
		return apperror.NewBusinessRule(retail.CodePosRegisterInactive, "Касса ККМ не найдена или помечена на удаление")
	}

	doc.PosRegisterID = shift.PosRegisterID
	doc.OrganizationID = &shift.OrganizationID
	doc.CurrencyID = shift.CurrencyID

	switch doc.Operation {
	case retail.OperationSale, retail.OperationReturn:
		doc.SettlementKind = ""
		if doc.WarehouseID == nil {
			doc.WarehouseID = &pos.WarehouseID
		}
		if id.IsNil(doc.CustomerID) && pos.RetailCustomerID != nil {
			doc.CustomerID = *pos.RetailCustomerID
		}
		if doc.Operation == retail.OperationReturn && doc.OriginalReceiptID != nil {
			doc.Basis = entity.NewTypedRef(Definition.Name, *doc.OriginalReceiptID)
		}
		ids := make([]id.ID, len(doc.Goods))
		for i := range doc.Goods {
			ids[i] = doc.Goods[i].ItemID
		}
		if err := retail.FillGoodsMetadata(ctx, items, ids, func(i int, kind item.Kind, unit string) {
			doc.Goods[i].ItemKind = kind
			doc.Goods[i].Unit = unit
		}); err != nil {
			return err
		}
		if err := pricing.FillAmounts(doc.PricedLines()); err != nil {
			return err
		}
		if doc.Operation == retail.OperationReturn {
			if err := checkReturn(ctx, r, doc); err != nil {
				return err
			}
		}
	case retail.OperationWorkOrderPayment, retail.OperationWorkOrderRefund:
		if doc.WorkOrderID == nil || id.IsNil(*doc.WorkOrderID) {
			return apperror.NewValidation("Укажите заказ-наряд").WithDetail("field", "workOrderId")
		}
		wo, err := r.LockWorkOrder(ctx, *doc.WorkOrderID)
		if err != nil {
			return err
		}
		kind, err := retail.ResolveWorkOrderSettlement(wo, doc.Operation == retail.OperationWorkOrderRefund)
		if err != nil {
			return err
		}
		if wo.OrganizationID != shift.OrganizationID {
			return apperror.NewValidation("Организация заказ-наряда отличается от организации кассовой смены").WithDetail("field", "workOrderId")
		}
		if wo.CurrencyID != shift.CurrencyID {
			return apperror.NewValidation("Валюта заказ-наряда отличается от валюты кассы ККМ").WithDetail("field", "workOrderId")
		}
		doc.CustomerID = wo.PayerID
		doc.ContractID = wo.ContractID
		doc.SettlementKind = kind
		doc.WarehouseID = nil
		doc.Basis = entity.NewTypedRef(settlements.WorkOrder, wo.ID)
	}

	doc.SyncPayments()
	return nil
}

// CheckOnPost re-verifies shift openness, return quantity limits and work order
// settlement state inside the posting transaction under row locks.
func CheckOnPost(ctx context.Context, r retail.Reader, enabled Enabled, doc *RetailReceipt) error {
	if err := requireEnabled(ctx, enabled); err != nil {
		return err
	}
	shift, err := r.LockShift(ctx, doc.ShiftID)
	if err != nil {
		return err
	}
	if shift == nil || shift.DeletionMark || shift.Status != retail.ShiftOpen {
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Кассовая смена закрыта: проведение чека недоступно")
	}
	if doc.Operation == retail.OperationReturn {
		if err := checkReturn(ctx, r, doc); err != nil {
			return err
		}
	}
	if doc.Operation.IsWorkOrder() {
		if doc.WorkOrderID == nil || id.IsNil(*doc.WorkOrderID) {
			return apperror.NewValidation("Укажите заказ-наряд")
		}
		wo, err := r.LockWorkOrder(ctx, *doc.WorkOrderID)
		if err != nil {
			return err
		}
		kind, err := retail.ResolveWorkOrderSettlement(wo, doc.Operation == retail.OperationWorkOrderRefund)
		if err != nil {
			return err
		}
		if kind != doc.SettlementKind {
			return apperror.NewValidation("Этап заказ-наряда изменился. Сохраните чек повторно перед проведением")
		}
		if doc.OrganizationID == nil || wo.OrganizationID != *doc.OrganizationID || wo.CurrencyID != doc.CurrencyID || wo.PayerID != doc.CustomerID {
			return apperror.NewValidation("Реквизиты заказ-наряда изменились. Сохраните чек повторно перед проведением")
		}
	}
	return nil
}

// GuardShiftAndReturns prevents unposting or deleting a receipt after its shift
// is closed, or unposting/deleting a sale receipt that already has posted returns.
func GuardShiftAndReturns(ctx context.Context, r retail.Reader, doc *RetailReceipt) error {
	shift, err := r.LockShift(ctx, doc.ShiftID)
	if err != nil {
		return err
	}
	if shift == nil || shift.Status != retail.ShiftOpen {
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Кассовая смена закрыта: отмена проведения и удаление чека недоступны")
	}
	if doc.Operation == retail.OperationSale {
		hasRet, err := r.HasPostedReturns(ctx, doc.ID)
		if err != nil {
			return err
		}
		if hasRet {
			return apperror.NewBusinessRule(retail.CodeReceiptHasReturns, "По чеку оформлены возвраты. Сначала отмените проведение чеков возврата")
		}
	}
	return nil
}

func checkReturn(ctx context.Context, r retail.Reader, doc *RetailReceipt) error {
	if doc.OriginalReceiptID == nil || id.IsNil(*doc.OriginalReceiptID) {
		return apperror.NewValidation("Для возврата укажите исходный чек продажи").WithDetail("field", "originalReceiptId")
	}
	orig, err := r.LockOriginalReceipt(ctx, *doc.OriginalReceiptID, doc.ID)
	if err != nil {
		return err
	}
	if orig == nil || orig.DeletionMark || !orig.Posted || orig.Operation != retail.OperationSale {
		return apperror.NewValidation("Исходный чек должен быть проведённым чеком продажи").WithDetail("field", "originalReceiptId")
	}
	if doc.OrganizationID == nil || orig.OrganizationID != *doc.OrganizationID {
		return apperror.NewValidation("Организация возврата должна совпадать с организацией исходного чека").WithDetail("field", "originalReceiptId")
	}
	if orig.CurrencyID != doc.CurrencyID {
		return apperror.NewValidation("Валюта возврата должна совпадать с валютой исходного чека").WithDetail("field", "originalReceiptId")
	}
	requested := map[retail.ReturnKey]types.Quantity{}
	for _, line := range doc.Goods {
		key := retail.ReturnKey{
			ItemID:           line.ItemID,
			CharacteristicID: analytics.RefOf(line.CharacteristicID),
			SeriesID:         analytics.RefOf(line.SeriesID),
		}
		requested[key] += line.Quantity
	}
	if err := retail.CheckReturnQuantities(orig.SoldQty, orig.AlreadyReturned, requested); err != nil {
		return err
	}
	if doc.TotalAmount > 0 && orig.ReturnedTotal+doc.TotalAmount > orig.TotalAmount {
		return apperror.NewBusinessRule(retail.CodeReturnExceeded, "Сумма возвратов превышает сумму исходного чека продажи")
	}
	return nil
}

// OpenShiftFinder locates a single open shift for pre-filling basis entries.
type OpenShiftFinder interface {
	FindSingleOpenShift(ctx context.Context, orgID, currencyID id.ID) (*id.ID, *id.ID, error)
}

// FromWorkOrder builds a retail payment or refund receipt on the basis of a
// work order, calculating the exact unpaid debt (or available advance) and
// leaving Goods empty so realization is never duplicated.
func FromWorkOrder(enabled Enabled, finder OpenShiftFinder, refund bool) func(context.Context, *work_order.WorkOrder, *RetailReceipt) error {
	return func(ctx context.Context, o *work_order.WorkOrder, target *RetailReceipt) error {
		if err := requireEnabled(ctx, enabled); err != nil {
			return err
		}
		if o.OrganizationID == nil {
			return apperror.NewValidation("У заказ-наряда не указана организация")
		}
		kind := settlements.Advance
		if o.Status == state.Closed {
			kind = settlements.Debt
		} else if !refund && (!o.IsPosted() || (o.Status != state.Working && o.Status != state.Completed)) {
			return apperror.NewValidation("Проведите заказ-наряд и начните работу перед приёмом аванса")
		}
		var amount types.MinorUnits
		if kind == settlements.Debt {
			debt, err := open_items.WorkOrderDebt(ctx, o.ID)
			if err != nil {
				return err
			}
			if refund {
				amount = o.TotalAmount - debt
			} else {
				amount = debt
			}
		} else {
			rows, err := customer_settlements.Register.Balances(ctx, accumulation.Filter{
				"kind":                settlements.Advance,
				"settlement_document": entity.NewTypedRef(settlements.WorkOrder, o.ID),
			})
			if err != nil {
				return err
			}
			var adv types.MinorUnits
			for _, row := range rows {
				adv += -row.Amount
			}
			if refund {
				amount = adv
			} else {
				amount = o.TotalAmount - adv
			}
		}
		if amount <= 0 {
			return apperror.NewValidation("По заказ-наряду нет суммы для этой операции")
		}
		op := retail.OperationWorkOrderPayment
		if refund {
			op = retail.OperationWorkOrderRefund
		}
		target.Operation = op
		target.WorkOrderID = new(o.ID)
		target.Basis = entity.NewTypedRef(settlements.WorkOrder, o.ID)
		target.OrganizationID = new(*o.OrganizationID)
		target.CustomerID = o.EffectivePayerID()
		if o.ContractID != nil {
			target.ContractID = new(*o.ContractID)
		}
		target.CurrencyID = o.CurrencyID
		target.SettlementKind = kind
		target.Payments = []PaymentLine{{LineID: id.New(), LineNo: 1, Method: retail.PaymentCash, Amount: amount}}
		target.SyncPayments()
		if finder != nil {
			if shiftID, posID, err := finder.FindSingleOpenShift(ctx, *o.OrganizationID, o.CurrencyID); err == nil && shiftID != nil {
				target.ShiftID = *shiftID
				if posID != nil {
					target.PosRegisterID = *posID
				}
			}
		}
		return nil
	}
}

// ReturnFromReceipt builds a retail return receipt on the basis of a posted
// sale receipt, filling only remaining returnable quantities.
func ReturnFromReceipt(enabled Enabled, r retail.Reader, finder OpenShiftFinder) func(context.Context, *RetailReceipt, *RetailReceipt) error {
	return func(ctx context.Context, src, target *RetailReceipt) error {
		if err := requireEnabled(ctx, enabled); err != nil {
			return err
		}
		if !src.IsPosted() || src.Operation != retail.OperationSale {
			return apperror.NewValidation("Возврат можно оформить только на основании проведённого чека продажи")
		}
		orig, err := r.LockOriginalReceipt(ctx, src.ID, id.Nil())
		if err != nil {
			return err
		}
		if orig == nil {
			return apperror.NewNotFound("retail_receipt", src.ID.String())
		}
		leftByKey := map[retail.ReturnKey]types.Quantity{}
		for key, sold := range orig.SoldQty {
			if rem := sold - orig.AlreadyReturned[key]; rem.IsPositive() {
				leftByKey[key] = rem
			}
		}
		var goods []GoodsLine
		lineNo := 1
		for _, g := range src.Goods {
			key := retail.ReturnKey{
				ItemID:           g.ItemID,
				CharacteristicID: analytics.RefOf(g.CharacteristicID),
				SeriesID:         analytics.RefOf(g.SeriesID),
			}
			rem := leftByKey[key]
			if !rem.IsPositive() {
				continue
			}
			take := min(g.Quantity, rem)
			leftByKey[key] -= take
			gl := GoodsLine{
				LineID:           id.New(),
				LineNo:           lineNo,
				ItemID:           g.ItemID,
				CharacteristicID: analytics.CopyPtr(g.CharacteristicID),
				SeriesID:         analytics.CopyPtr(g.SeriesID),
				ItemKind:         g.ItemKind,
				Unit:             g.Unit,
				Quantity:         take,
				BinID:            g.BinID,
				Price:            g.Price,
				VATRateID:        g.VATRateID,
			}
			lineNo++
			goods = append(goods, gl)
		}
		if len(goods) == 0 {
			return apperror.NewBusinessRule(retail.CodeReturnExceeded, "Все позиции исходного чека уже возвращены")
		}
		target.Operation = retail.OperationReturn
		target.OriginalReceiptID = new(src.ID)
		target.Basis = entity.NewTypedRef(Definition.Name, src.ID)
		target.OrganizationID = src.OrganizationID
		target.WarehouseID = src.WarehouseID
		target.CurrencyID = src.CurrencyID
		target.CustomerID = src.CustomerID
		target.ContractID = src.ContractID
		target.VATMode = src.VATMode
		target.Goods = goods
		if err := pricing.FillAmounts(target.PricedLines()); err != nil {
			return err
		}
		var total types.MinorUnits
		for _, g := range target.Goods {
			total += g.Amount
		}
		if total > 0 {
			method := retail.PaymentCash
			if src.CashAmount == 0 && src.CardAmount > 0 {
				method = retail.PaymentCard
			} else if src.CashAmount == 0 && src.SBPAmount > 0 {
				method = retail.PaymentSBP
			}
			target.Payments = []PaymentLine{{LineID: id.New(), LineNo: 1, Method: method, Amount: total}}
		}
		target.SyncPayments()
		if finder != nil && src.OrganizationID != nil {
			if shiftID, posID, err := finder.FindSingleOpenShift(ctx, *src.OrganizationID, src.CurrencyID); err == nil && shiftID != nil {
				target.ShiftID = *shiftID
				if posID != nil {
					target.PosRegisterID = *posID
				}
			}
		}
		return nil
	}
}
