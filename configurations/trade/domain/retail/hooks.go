package retail

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/pos_register"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// PosRegisterInfo is the locked catalog state of a KKM cash register.
type PosRegisterInfo struct {
	ID               id.ID
	OwnerID          id.ID
	CurrencyID       id.ID
	WarehouseID      id.ID
	CashDeskID       *id.ID
	PriceTypeID      *id.ID
	RetailCustomerID *id.ID
	Active           bool
}

// ShiftInfo is the locked state of a retail shift.
type ShiftInfo struct {
	ID             id.ID
	PosRegisterID  id.ID
	OrganizationID id.ID
	CurrencyID     id.ID
	Status         ShiftStatus
	OpeningCash    types.MinorUnits
	DeletionMark   bool
}

// OriginalReceiptInfo is the locked state of a sale receipt referenced by a return.
type OriginalReceiptInfo struct {
	ID              id.ID
	Operation       ReceiptOperation
	Posted          bool
	DeletionMark    bool
	OrganizationID  id.ID
	WarehouseID     *id.ID
	CurrencyID      id.ID
	CustomerID      id.ID
	TotalAmount     types.MinorUnits
	SoldQty         map[ReturnKey]types.Quantity
	AlreadyReturned map[ReturnKey]types.Quantity
	ReturnedTotal   types.MinorUnits
}

// WorkOrderInfo is the locked state of a work order paid or refunded via KKM.
type WorkOrderInfo struct {
	ID             id.ID
	OrganizationID id.ID
	PayerID        id.ID
	ContractID     *id.ID
	CurrencyID     id.ID
	Status         state.Status
	Posted         bool
	DeletionMark   bool
	TotalAmount    types.MinorUnits
}

// CashDeskInfo is the identity of a main cash desk.
type CashDeskInfo struct {
	OwnerID    id.ID
	CurrencyID id.ID
}

// Reader reads and locks retail records inside the active DB transaction.
type Reader interface {
	LockPosRegister(ctx context.Context, posRegisterID id.ID) (*PosRegisterInfo, error)
	HasOpenShift(ctx context.Context, posRegisterID id.ID, excludeShiftID *id.ID) (bool, error)
	LockShift(ctx context.Context, shiftID id.ID) (*ShiftInfo, error)
	CountDraftOperations(ctx context.Context, shiftID id.ID) (int, error)
	HasAnyOperations(ctx context.Context, shiftID id.ID) (bool, error)
	ComputeShiftTotals(ctx context.Context, shiftID id.ID, openingCash types.MinorUnits) (ShiftTotals, error)
	PosCashBalance(ctx context.Context, orgID, posRegisterID, currencyID id.ID) (types.MinorUnits, error)
	LockOriginalReceipt(ctx context.Context, receiptID, excludeReturnID id.ID) (*OriginalReceiptInfo, error)
	HasPostedReturns(ctx context.Context, receiptID id.ID) (bool, error)
	LockWorkOrder(ctx context.Context, workOrderID id.ID) (*WorkOrderInfo, error)
	LockCashDesk(ctx context.Context, cashDeskID id.ID) (*CashDeskInfo, error)
	ActiveWarehouse(ctx context.Context, warehouseID id.ID) (bool, error)
	ActiveEmployee(ctx context.Context, employeeID id.ID) (bool, error)
	ActiveCustomer(ctx context.Context, customerID id.ID) (bool, error)
	ActivePriceTypeCurrency(ctx context.Context, priceTypeID id.ID) (*id.ID, error)
}

// CheckPosRegister validates linked catalogs on saving a PosRegister.
func CheckPosRegister(ctx context.Context, r Reader, p *pos_register.PosRegister) error {
	if err := p.Validate(ctx); err != nil {
		return err
	}
	ok, err := r.ActiveWarehouse(ctx, p.WarehouseID)
	if err != nil {
		return err
	}
	if !ok {
		return apperror.NewValidation("Выберите действующий склад").WithDetail("field", "warehouseId")
	}
	if p.CashDeskID != nil {
		cd, err := r.LockCashDesk(ctx, *p.CashDeskID)
		if err != nil {
			return err
		}
		if cd == nil {
			return apperror.NewValidation("Выберите действующую основную кассу").WithDetail("field", "cashDeskId")
		}
		if cd.OwnerID != p.OwnerID {
			return apperror.NewValidation("Основная касса должна принадлежать той же организации").WithDetail("field", "cashDeskId")
		}
		if cd.CurrencyID != p.CurrencyID {
			return apperror.NewValidation("Валюта основной кассы должна совпадать с валютой кассы ККМ").WithDetail("field", "cashDeskId")
		}
	}
	if p.PriceTypeID != nil {
		ptCur, err := r.ActivePriceTypeCurrency(ctx, *p.PriceTypeID)
		if err != nil {
			return err
		}
		if ptCur == nil {
			return apperror.NewValidation("Выберите действующий вид цен").WithDetail("field", "priceTypeId")
		}
		if *ptCur != p.CurrencyID {
			return apperror.NewValidation("Валюта вида цен должна совпадать с валютой кассы ККМ").WithDetail("field", "priceTypeId")
		}
	}
	if p.RetailCustomerID != nil {
		ok, err := r.ActiveCustomer(ctx, *p.RetailCustomerID)
		if err != nil {
			return err
		}
		if !ok {
			return apperror.NewValidation("Выберите действующего розничного покупателя").WithDetail("field", "retailCustomerId")
		}
	}
	return nil
}

// ShiftTarget is the view of RetailShift used by PrepareShift.
type ShiftTarget interface {
	GetID() id.ID
	GetPosRegisterID() id.ID
	GetCashierID() *id.ID
	GetStatus() ShiftStatus
	SetStatus(ShiftStatus)
	SetHeader(orgID, currencyID id.ID, openedAt time.Time, closedAt *time.Time)
	ApplyTotals(ShiftTotals)
	GetOpeningCash() types.MinorUnits
	GetOpenedAt() time.Time
	GetClosedAt() *time.Time
}

// ItemReader loads item kinds/units for retail receipt lines.
type ItemReader interface {
	Items(ctx context.Context, ids []id.ID) (map[id.ID]item.Classification, error)
}

// FillGoodsMetadata fills ItemKind and Unit on retail receipt goods lines.
func FillGoodsMetadata(ctx context.Context, reader ItemReader, ids []id.ID, set func(i int, kind item.Kind, unit string)) error {
	if len(ids) == 0 {
		return nil
	}
	items, err := reader.Items(ctx, ids)
	if err != nil {
		return err
	}
	for i, itemID := range ids {
		it, ok := items[itemID]
		if !ok {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: выберите действующую номенклатуру", i+1))
		}
		set(i, it.Kind, it.Unit)
	}
	return nil
}

// ResolveWorkOrderSettlement validates the work order state and returns the
// settlement kind (Debt for closed work orders, Advance for in_progress/completed).
func ResolveWorkOrderSettlement(wo *WorkOrderInfo, refund bool) (settlements.Kind, error) {
	if wo == nil || wo.DeletionMark {
		return "", apperror.NewValidation("Заказ-наряд не найден или помечен на удаление").WithDetail("field", "workOrderId")
	}
	if wo.Status == state.Closed {
		if !wo.Posted {
			return "", apperror.NewValidation("Закрытый заказ-наряд не проведён").WithDetail("field", "workOrderId")
		}
		return settlements.Debt, nil
	}
	if !refund && (!wo.Posted || (wo.Status != state.Working && wo.Status != state.Completed)) {
		return "", apperror.NewValidation("Проведите заказ-наряд и начните работу перед приёмом аванса").WithDetail("field", "workOrderId")
	}
	if refund && (!wo.Posted || wo.Status == state.Draft || wo.Status == state.Cancelled) {
		return "", apperror.NewValidation("Возврат возможен только по проведённому заказ-наряду в работе, выполненному или закрытому").WithDetail("field", "workOrderId")
	}
	return settlements.Advance, nil
}
