package open_items

import (
	"context"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func workBalance(ctx context.Context, order id.ID, kind settlements.Kind) (types.MinorUnits, error) {
	return left(ctx, settlements.Customers, settlements.Position{Kind: kind, Document: entity.NewTypedRef(settlements.WorkOrder, order)})
}

// WorkOrderDebt returns the current open debt in the document currency.
func WorkOrderDebt(ctx context.Context, order id.ID) (types.MinorUnits, error) {
	return workBalance(ctx, order, settlements.Debt)
}

// ForWorkOrder suggests only the unpaid (or refundable) part of this order.
func ForWorkOrder[T any, P Settling[T]](readers SourceReaders, refund bool) func(context.Context, *work_order.WorkOrder, P) error {
	return func(ctx context.Context, o *work_order.WorkOrder, p P) error {
		if err := maySettle(ctx, readers, settlements.Customers, work_order.Definition.Key, o.OrganizationID, "payer_id", "customer_id", "posted", "status", "total_amount"); err != nil {
			return err
		}
		kind := settlements.Advance
		if o.Status == state.Closed {
			kind = settlements.Debt
		} else if !refund && (!o.IsPosted() || o.Status != state.Working && o.Status != state.Completed) {
			return apperror.NewValidation("Проведите заказ-наряд и начните работу перед приёмом аванса")
		}
		balance, err := workBalance(ctx, o.ID, kind)
		if err != nil {
			return err
		}
		amount := balance
		if kind == settlements.Advance {
			amount += o.TotalAmount
		}
		operation := payments.CustomerPayment
		if refund {
			operation = payments.CustomerRefund
			amount = o.TotalAmount - amount
		}
		if amount <= 0 {
			return apperror.NewValidation("По заказ-наряду нет суммы для этой операции")
		}
		fill(p, keyOf(settlements.Customers, o.SettlementParties()), operation, amount)
		return nil
	}
}

// PrepareWorkOrder runs with the order row locked. Reopening reverses the
// application of the advance together with the sale in the same posting.
func PrepareWorkOrder(ctx context.Context, o, stored *work_order.WorkOrder) error {
	o.AppliedAdvance = 0
	if stored == nil {
		return nil
	}
	var advance types.MinorUnits
	if stored.Status == state.Closed {
		debt, err := WorkOrderDebt(ctx, o.ID)
		if err != nil {
			return err
		}
		if debt != stored.TotalAmount-stored.AppliedAdvance {
			return apperror.NewValidation("Перед возвратом заказ-наряда в работу отмените расчёты после закрытия")
		}
		advance = stored.AppliedAdvance
	} else {
		balance, err := workBalance(ctx, o.ID, settlements.Advance)
		if err != nil {
			return err
		}
		advance = -balance
	}
	if advance == 0 {
		return nil
	}
	if keyOf(settlements.Customers, o.SettlementParties()) != keyOf(settlements.Customers, stored.SettlementParties()) || o.Status == state.Cancelled || o.Status == state.Draft || advance > o.TotalAmount {
		return apperror.NewBusinessRule(settlements.CodeOrderHasAdvance, "Сначала верните аванс по заказ-наряду или исправьте оплату")
	}
	if o.Status == state.Closed {
		o.AppliedAdvance = advance
	}
	return nil
}

func allocateWorkOrder(ctx context.Context, reader Reader, d Payment, key settlements.Key) error {
	h := d.Payment()
	docs, err := reader.Documents(ctx, []entity.TypedRef{h.Basis})
	if err != nil {
		return err
	}
	order, ok := docs[h.Basis]
	if !ok || !order.settles(key) {
		return apperror.NewBusinessRule(settlements.CodeDocumentMismatch, "Проверьте организацию, плательщика, договор и валюту заказ-наряда")
	}
	kind := settlements.Advance
	if order.Closed {
		kind = settlements.Debt
	}
	if err := order.checkWorkLine(kind, h.Refund()); err != nil {
		return err
	}
	d.SetAllocation(settlements.Auto, []settlements.Line{{LineID: id.New(), LineNo: 1, Kind: kind, SettlementDocument: h.Basis, Amount: h.Amount}})
	return nil
}

func (d Document) checkWorkLine(kind settlements.Kind, refund bool) error {
	if d.Closed != (kind == settlements.Debt) || !d.Closed && !refund && !d.AcceptsAdvance {
		return apperror.NewValidation("Проверьте этап заказ-наряда и обновите распределение платежа")
	}
	return nil
}

// A refund cannot create more debt than the original sale. The ordinary
// sign control guards the opposite limit for each position.
func checkWorkBalances(ctx context.Context, reader Reader, doc posting.Postable, rows []row) error {
	var refs []entity.TypedRef
	for _, b := range rows {
		if b.position.Document.Type == settlements.WorkOrder && b.amount != 0 {
			refs = append(refs, b.position.Document)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	docs, err := reader.Documents(ctx, refs)
	if err != nil {
		return err
	}
	if o, ok := doc.(*work_order.WorkOrder); ok {
		docs[entity.NewTypedRef(settlements.WorkOrder, o.ID)] = Document{Closed: o.Status == state.Closed, WorkTotal: o.TotalAmount}
	}
	for _, b := range rows {
		ref := b.position.Document
		if ref.Type != settlements.WorkOrder || b.amount == 0 {
			continue
		}
		order, ok := docs[ref]
		if !ok || order.Closed != (b.position.Kind == settlements.Debt) || b.amount > order.WorkTotal || b.amount < -order.WorkTotal {
			return apperror.NewBusinessRule(settlements.CodeOverdrawn, "Сумма платежа или возврата превышает доступный остаток по заказ-наряду")
		}
	}
	return nil
}
