package work_order_automotive

import (
	"context"
	"time"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// A vehicle dossier is optional for an express visit.
func (r Reception) IsVisit() bool { return r.VehicleID != nil || r.RepairKindID != nil }

type Handover struct {
	OrderID id.ID `json:"orderId" meta:"label:Заказ-наряд,ref:work_order" binding:"required"`
	Version int   `json:"version" meta:"label:Версия наряда" binding:"required,gt=0"`
}

type Receipt struct {
	Debt         types.MinorUnits `json:"debt"`
	HandedOverAt *time.Time       `json:"handedOverAt,omitempty"`
}

type Handovers interface {
	Issued(context.Context, id.ID) (*time.Time, error)
	Record(context.Context, Handover, id.ID) (time.Time, error)
}

// Deliver checks the current locked order. A retry returns the original
// handover even if a later refund has changed the customer's debt.
func (p Handover) Deliver(ctx context.Context, store Handovers, order *work_order.WorkOrder, visit Reception, debt types.MinorUnits, actor *id.ID) (Receipt, error) {
	if order.ID != p.OrderID || order.Version != p.Version {
		return Receipt{}, apperror.NewConflict("Наряд изменился. Обновите его перед выдачей")
	}
	if !visit.IsVisit() || !order.IsPosted() || order.Status != state.Closed || order.DeletionMark {
		return Receipt{}, apperror.NewValidation("Для выдачи закройте и проведите наряд с автомобилем или видом ремонта")
	}
	at, err := store.Issued(ctx, order.ID)
	if err != nil {
		return Receipt{}, err
	}
	result := Receipt{Debt: debt, HandedOverAt: at}
	if actor == nil || at != nil {
		return result, nil
	}
	if debt != 0 {
		return Receipt{}, apperror.NewBusinessRule("AUTO_OUTSTANDING_DEBT", "Перед выдачей полностью оплатите заказ-наряд")
	}
	stamped, err := store.Record(ctx, p, *actor)
	if err != nil {
		return Receipt{}, err
	}
	result.HandedOverAt = &stamped
	return result, nil
}

// The base locks the order before an edit. Clearing the visit fields must
// not allow a delivered order to be reopened.
func ProtectHandover(store Handovers) func(context.Context, *work_order.WorkOrder, *Reception) error {
	return func(ctx context.Context, o *work_order.WorkOrder, _ *Reception) error {
		if o.Status != state.Working {
			return nil
		}
		at, err := store.Issued(ctx, o.ID)
		if err != nil {
			return err
		}
		if at != nil {
			return apperror.NewBusinessRule("AUTO_ALREADY_DELIVERED", "Автомобиль уже выдан. Для новых работ оформите другой заезд")
		}
		return nil
	}
}
