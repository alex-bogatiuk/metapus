package retail_shift

import (
	"context"
	"time"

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

// PrepareCreate validates and initializes a newly opened retail shift under
// a FOR UPDATE lock on the target PosRegister.
func PrepareCreate(ctx context.Context, r retail.Reader, enabled Enabled, doc *RetailShift, now time.Time) error {
	if err := requireEnabled(ctx, enabled); err != nil {
		return err
	}
	if err := doc.Validate(ctx); err != nil {
		return err
	}
	if doc.Status == retail.ShiftClosed {
		return apperror.NewValidation("Новую кассовую смену нельзя создать сразу закрытой").WithDetail("field", "status")
	}
	pos, err := r.LockPosRegister(ctx, doc.PosRegisterID)
	if err != nil {
		return err
	}
	if pos == nil || !pos.Active {
		return apperror.NewBusinessRule(retail.CodePosRegisterInactive, "Выберите действующую кассу ККМ").WithDetail("field", "posRegisterId")
	}
	if doc.CashierID != nil {
		ok, err := r.ActiveEmployee(ctx, *doc.CashierID)
		if err != nil {
			return err
		}
		if !ok {
			return apperror.NewValidation("Выберите действующего сотрудника-кассира").WithDetail("field", "cashierId")
		}
	}
	openExists, err := r.HasOpenShift(ctx, pos.ID, nil)
	if err != nil {
		return err
	}
	if openExists {
		return apperror.NewBusinessRule(retail.CodeShiftAlreadyOpen, "По этой кассе ККМ уже есть открытая кассовая смена. Закройте текущую смену перед открытием новой")
	}
	openingCash, err := r.PosCashBalance(ctx, pos.OwnerID, pos.ID, pos.CurrencyID)
	if err != nil {
		return err
	}
	doc.OrganizationID = &pos.OwnerID
	doc.CurrencyID = pos.CurrencyID
	doc.Status = retail.ShiftOpen
	doc.OpenedAt = now
	doc.ClosedAt = nil
	doc.ApplyTotals(retail.ShiftTotals{
		OpeningCash: openingCash,
		ClosingCash: openingCash,
	})
	return nil
}

// PrepareUpdate handles updating an open shift or transitioning it to closed
// (with full payment-method and cash-drawer reconciliation).
func PrepareUpdate(ctx context.Context, r retail.Reader, enabled Enabled, doc, stored *RetailShift, now time.Time) error {
	if err := requireEnabled(ctx, enabled); err != nil {
		return err
	}
	if err := doc.Validate(ctx); err != nil {
		return err
	}
	if doc.PosRegisterID != stored.PosRegisterID {
		return apperror.NewValidation("Нельзя изменить кассу ККМ у существующей смены").WithDetail("field", "posRegisterId")
	}
	pos, err := r.LockPosRegister(ctx, stored.PosRegisterID)
	if err != nil {
		return err
	}
	if pos == nil {
		return apperror.NewBusinessRule(retail.CodePosRegisterInactive, "Касса ККМ не найдена или помечена на удаление")
	}
	locked, err := r.LockShift(ctx, stored.ID)
	if err != nil {
		return err
	}
	if locked == nil {
		return apperror.NewNotFound("retail_shift", stored.ID.String())
	}

	doc.OrganizationID = &locked.OrganizationID
	doc.CurrencyID = locked.CurrencyID
	doc.OpenedAt = stored.OpenedAt

	if doc.CashierID != nil {
		ok, err := r.ActiveEmployee(ctx, *doc.CashierID)
		if err != nil {
			return err
		}
		if !ok {
			return apperror.NewValidation("Выберите действующего сотрудника-кассира").WithDetail("field", "cashierId")
		}
	}

	// Closed shift cannot be edited unless explicitly reopened while unposted.
	if locked.Status == retail.ShiftClosed {
		if doc.Status == retail.ShiftOpen && !stored.IsPosted() {
			openExists, err := r.HasOpenShift(ctx, locked.PosRegisterID, &locked.ID)
			if err != nil {
				return err
			}
			if openExists {
				return apperror.NewBusinessRule(retail.CodeShiftAlreadyOpen, "Нельзя повторно открыть смену: по этой кассе ККМ уже открыта другая смена")
			}
			doc.ClosedAt = nil
			totals, err := r.ComputeShiftTotals(ctx, locked.ID, locked.OpeningCash)
			if err != nil {
				return err
			}
			doc.ApplyTotals(totals)
			return nil
		}
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Закрытую кассовую смену нельзя изменять")
	}

	totals, err := r.ComputeShiftTotals(ctx, locked.ID, locked.OpeningCash)
	if err != nil {
		return err
	}

	if doc.Status == retail.ShiftClosed {
		drafts, err := r.CountDraftOperations(ctx, locked.ID)
		if err != nil {
			return err
		}
		if drafts > 0 {
			return apperror.NewBusinessRule(retail.CodeShiftHasDrafts, "В смене есть непроведённые чеки или кассовые операции. Проведите или пометьте их на удаление перед закрытием смены")
		}
		liveCash, err := r.PosCashBalance(ctx, locked.OrganizationID, locked.PosRegisterID, locked.CurrencyID)
		if err != nil {
			return err
		}
		if liveCash != totals.ClosingCash {
			return apperror.NewBusinessRule(retail.CodeShiftCashMismatch, "Расчётный остаток наличных смены не сходится с регистром денег по кассе ККМ")
		}
		doc.ClosedAt = &now
		doc.ApplyTotals(totals)
		return nil
	}

	doc.ClosedAt = nil
	doc.ApplyTotals(totals)
	return nil
}

// GuardDelete refuses deleting a closed shift or a shift that has receipts/operations.
func GuardDelete(ctx context.Context, r retail.Reader, doc *RetailShift) error {
	locked, err := r.LockShift(ctx, doc.ID)
	if err != nil {
		return err
	}
	if locked == nil {
		return nil
	}
	if locked.Status == retail.ShiftClosed {
		return apperror.NewBusinessRule(retail.CodeShiftClosed, "Закрытую кассовую смену нельзя пометить на удаление")
	}
	hasOps, err := r.HasAnyOperations(ctx, locked.ID)
	if err != nil {
		return err
	}
	if hasOps {
		return apperror.NewBusinessRule(retail.CodeShiftHasOperations, "Нельзя удалить смену, в которой есть чеки или операции по кассе ККМ")
	}
	return nil
}

// GuardRestore ensures restoring an open shift does not violate one-open-shift-per-KKM.
func GuardRestore(ctx context.Context, r retail.Reader, doc *RetailShift) error {
	if doc.Status != retail.ShiftOpen {
		return nil
	}
	if _, err := r.LockPosRegister(ctx, doc.PosRegisterID); err != nil {
		return err
	}
	openExists, err := r.HasOpenShift(ctx, doc.PosRegisterID, &doc.ID)
	if err != nil {
		return err
	}
	if openExists {
		return apperror.NewBusinessRule(retail.CodeShiftAlreadyOpen, "Нельзя восстановить смену: по этой кассе ККМ уже открыта другая смена")
	}
	return nil
}
