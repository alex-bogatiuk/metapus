package content

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/supply_status"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// SupplyStatus is the processing that shows how a work order is supplied and
// what a warehouse can give it.
const SupplyStatus = "work_order_supply"

type supplyRequest struct {
	WorkOrderID id.ID `json:"workOrderId" meta:"label:Заказ-наряд,ref:work_order" binding:"required"`
	// WarehouseID is what the goods are issued from, the work order's when empty.
	WarehouseID *id.ID `json:"warehouseId,omitempty" meta:"label:Склад выдачи,ref:warehouse"`
	// Code is the line the command trace is about.
	Code int `json:"code,omitempty" meta:"label:Код строки наряда"`
}

// OrderSupply shares the line calculation and access checks with add-ons.
func OrderSupply(enabled workshop.Enabled) supply_status.Service {
	return supply_status.Service{Reader: work_supply_repo.Reader{}, Access: supplyStatusAccess{}, Workshop: enabled}
}

func registerSupplyStatus(reg *registry.Registry, enabled workshop.Enabled) {
	workOrders := registry.HoldOption(reg, WorkOrders)
	inUse := func(ctx context.Context) error {
		if on, err := workOrders(ctx); err != nil || on {
			return err
		}
		return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Чтобы видеть обеспечение нарядов, включите опцию «"+WorkOrders.Label()+"»")
	}
	supply := OrderSupply(enabled)
	reg.RegisterProcessing(registry.Processing[supplyRequest]{
		Key: SupplyStatus, Label: "Наличие по заказ-наряду", Subsystem: "Закупки и склад", Option: WorkOrders.Key(),
		Description: "Выберите наряд и склад: по каждой детали видно, сколько свободно, в резерве, едет, в цехе и можно ли её выдать.",
		Commands: []processing.Command[supplyRequest]{
			{Key: "status", Label: "Показать обеспечение", Preview: func(ctx context.Context, p supplyRequest) (processing.Result, error) {
				if err := inUse(ctx); err != nil {
					return processing.Result{}, err
				}
				status, err := supply.Status(ctx, p.WorkOrderID, p.WarehouseID)
				if err != nil {
					return processing.Result{}, err
				}
				return processing.Output("Обеспечение на текущий момент", status)
			}},
			{Key: "trace", Label: "Показать документы строки", Preview: func(ctx context.Context, p supplyRequest) (processing.Result, error) {
				if err := inUse(ctx); err != nil {
					return processing.Result{}, err
				}
				trace, err := supply.Trace(ctx, p.WorkOrderID, p.Code)
				if err != nil {
					return processing.Result{}, err
				}
				return processing.Output("Из чего складывается обеспечение", trace)
			}},
		},
	})
}

// supplyStatusAccess answers supply_status.Access by the request's read access.
type supplyStatusAccess struct{ workshopAccess }

func (supplyStatusAccess) MayReadDemand(ctx context.Context, organization id.ID) bool {
	if !(demandAccess{}).MayRead(ctx, organization) {
		return false
	}
	reads, ok := readaccess.FromContext(ctx)
	return !ok || mayReadAwaited(ctx, reads, organization)
}

func (supplyStatusAccess) Names(ctx context.Context, catalog string, objects []id.ID) (map[id.ID]string, error) {
	names, err := readableNames(ctx, catalog, objects)
	if apperror.IsForbidden(err) {
		return map[id.ID]string{}, nil
	}
	return names, err
}

func (supplyStatusAccess) Expected(ctx context.Context, orders []id.ID) (map[id.ID]types.Date, error) {
	expected := map[id.ID]types.Date{}
	reads, ok := readaccess.FromContext(ctx)
	if !ok || len(orders) == 0 {
		return expected, nil
	}
	rows, err := reads.ReadIDs(ctx, supplier_order.Definition.Key, orders)
	if apperror.IsForbidden(err) {
		return expected, nil
	}
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if day, ok := row.Fields["expectedDate"].(time.Time); ok {
			expected[row.ID] = types.DateOf(day, time.UTC)
		}
	}
	return expected, nil
}

var _ supply_status.Access = supplyStatusAccess{}
