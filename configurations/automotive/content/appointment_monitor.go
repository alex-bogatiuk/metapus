package content

import (
	"context"
	"time"

	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/supply_status"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
)

// One card per booking or unbooked express work order on the day board.
// Do not copy the order, contact fields, settlement terms, audit trail or
// supplier documents into it.
type workshopCard struct {
	AsOf     time.Time             `json:"asOf"`
	Status   string                `json:"status"`
	Tracking bool                  `json:"tracking"`
	Works    *[]trade.WorkProgress `json:"works"`
	Supply   *partStatus           `json:"supply,omitempty"`
}
type partStatus struct {
	Active   bool                 `json:"active"`
	Workshop bool                 `json:"workshop"`
	Reason   string               `json:"reason,omitempty"`
	Lines    []supply_status.Line `json:"lines"`
}

func (s *appointments) monitor(ctx context.Context, p appointmentParams) (processing.Result, error) {
	var empty processing.Result
	if err := s.enabled(ctx); err != nil {
		return empty, err
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return empty, apperror.NewValidation("Выберите запись или заказ-наряд цеха")
	}

	var doc *work_order.WorkOrder
	switch {
	case p.BookingID != nil:
		if err := reads.RequireFields(ctx, "resource_booking", "work_order_id", "organization_id", "posted", "status"); err != nil {
			return empty, err
		}
		b, err := s.bookings.ReadForProcessing(ctx, ServiceAppointments, *p.BookingID, false)
		if err != nil {
			return empty, err
		}
		if b.Version != p.Version || b.DeletionMark || !b.Posted || !b.Occupies() || b.WorkOrderID == nil {
			return empty, apperror.NewConflict("Обновите список записей с заказ-нарядом")
		}
		if err := reads.RequireFields(ctx, "work_order", "number", "status", "organization_id", "posted"); err != nil {
			return empty, err
		}
		doc, err = s.orders.ReadForProcessing(ctx, ServiceAppointments, *b.WorkOrderID, false)
		if err != nil {
			return empty, err
		}
		if doc.DeletionMark || doc.OrganizationID == nil || b.OrganizationID == nil || *b.OrganizationID != *doc.OrganizationID {
			return empty, apperror.NewForbidden("Заказ-наряд недоступен")
		}
	case p.WorkOrderID != nil:
		if err := reads.RequireFields(ctx, "work_order", "number", "status", "organization_id", "posted"); err != nil {
			return empty, err
		}
		var err error
		doc, err = s.orders.ReadForProcessing(ctx, ServiceAppointments, *p.WorkOrderID, false)
		if err != nil {
			return empty, err
		}
		if doc.DeletionMark || !doc.Posted || (p.Version > 0 && doc.Version != p.Version) {
			return empty, apperror.NewConflict("Обновите список заказ-нарядов цеха")
		}
	default:
		return empty, apperror.NewValidation("Выберите запись или заказ-наряд цеха")
	}

	track, err := s.execution(ctx)
	if err != nil {
		return empty, err
	}
	card := workshopCard{AsOf: time.Now().UTC(), Tracking: track && doc.Posted && permitted(ctx, "processing:work_execution:run"), Status: string(doc.Status)}
	works, err := trade.OrderProgress(ctx, doc, card.Tracking, card.AsOf)
	if err != nil && !apperror.IsForbidden(err) {
		return empty, err
	}
	if err == nil {
		card.Works = &works
	} else {
		card.Tracking = false
	}
	if permitted(ctx, "processing:"+trade.SupplyStatus+":run") && reads.RequireFields(ctx, "work_order", "materials.work_code", "warehouse_id", "workshop_stock") == nil {
		status, err := s.supply.Status(ctx, doc.ID, nil)
		if err != nil && !apperror.IsForbidden(err) {
			return empty, err
		}
		if err == nil {
			card.Supply = &partStatus{status.Active, status.Workshop, status.Reason, status.Lines}
		}
	}
	return processing.Output("Монитор цеха", card)
}
