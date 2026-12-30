package pos_cash_operation

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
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

// Prepare locks the open shift (and main cash desk if specified) and fills
// derived organization, pos register and currency before saving.
func Prepare(ctx context.Context, r retail.Reader, enabled Enabled, doc, stored *PosCashOperation) error {
	if err := requireEnabled(ctx, enabled); err != nil {
		return err
	}
	if err := doc.Validate(ctx); err != nil {
		return err
	}
	if stored != nil && stored.ShiftID != doc.ShiftID {
		return apperror.NewValidation("Нельзя перенести кассовую операцию в другую смену").WithDetail("field", "shiftId")
	}
	shift, err := r.LockShift(ctx, doc.ShiftID)
	if err != nil {
		return err
	}
	if shift == nil || shift.DeletionMark {
		return apperror.NewValidation("Кассовая смена не найдена или помечена на удаление").WithDetail("field", "shiftId")
	}
	if shift.Status != retail.ShiftOpen {
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Кассовая смена закрыта: операции по кассе ККМ недоступны")
	}
	doc.PosRegisterID = shift.PosRegisterID
	doc.OrganizationID = &shift.OrganizationID
	doc.CurrencyID = shift.CurrencyID
	return checkCashDesk(ctx, r, doc)
}

// CheckOnPost re-verifies shift openness and main cash desk validity inside the
// posting transaction.
func CheckOnPost(ctx context.Context, r retail.Reader, enabled Enabled, doc *PosCashOperation) error {
	if err := requireEnabled(ctx, enabled); err != nil {
		return err
	}
	shift, err := r.LockShift(ctx, doc.ShiftID)
	if err != nil {
		return err
	}
	if shift == nil || shift.DeletionMark || shift.Status != retail.ShiftOpen {
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Кассовая смена закрыта: проведение кассовой операции недоступно")
	}
	return checkCashDesk(ctx, r, doc)
}

// GuardShiftOpen blocks unposting or deleting a cash operation in a closed shift.
func GuardShiftOpen(ctx context.Context, r retail.Reader, doc *PosCashOperation) error {
	shift, err := r.LockShift(ctx, doc.ShiftID)
	if err != nil {
		return err
	}
	if shift == nil || shift.Status != retail.ShiftOpen {
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Кассовая смена закрыта: изменение и удаление операций недоступны")
	}
	return nil
}

func checkCashDesk(ctx context.Context, r retail.Reader, doc *PosCashOperation) error {
	if doc.CashDeskID == nil {
		return nil
	}
	cd, err := r.LockCashDesk(ctx, *doc.CashDeskID)
	if err != nil {
		return err
	}
	if cd == nil {
		return apperror.NewValidation("Выберите действующую основную кассу").WithDetail("field", "cashDeskId")
	}
	if doc.OrganizationID == nil || cd.OwnerID != *doc.OrganizationID {
		return apperror.NewValidation("Основная касса должна принадлежать организации кассы ККМ").WithDetail("field", "cashDeskId")
	}
	if cd.CurrencyID != doc.CurrencyID {
		return apperror.NewValidation("Валюта основной кассы должна совпадать с валютой кассы ККМ").WithDetail("field", "cashDeskId")
	}
	return nil
}
