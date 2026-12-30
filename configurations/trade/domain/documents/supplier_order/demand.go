package supplier_order

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// ForCustomerOrder fills a supplier order with what the customer order lacks,
// each line bought for it. The supplier is chosen before pricing on save.
func ForCustomerOrder(reader demand.Reader, access demand.Access) func(context.Context, *customer_order.CustomerOrder, *SupplierOrder) error {
	return func(ctx context.Context, source *customer_order.CustomerOrder, order *SupplierOrder) error {
		lines, err := demand.OfOrder(ctx, reader, access, source)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			// One text for every reason: the status may be hidden from the reader.
			return apperror.NewValidation("Заказу покупателя всего хватает. Заказать товар поставщику можно, если заказ покупателя проведён, находится в работе и ждёт товар, который ещё не зарезервирован и не заказан")
		}
		order.WarehouseID, order.CurrencyID = source.Warehouse(), source.CurrencyID
		order.OrganizationID = new(*source.OrganizationID)
		order.fill(lines)
		return nil
	}
}

// FillDemand fills the lines with what the customer orders of the document's
// warehouse lack and nobody has ordered yet, the oldest orders first.
func FillDemand(reader demand.Reader, access demand.Access, organizations settlement_parties.Reader) func(context.Context, *SupplierOrder) error {
	return func(ctx context.Context, order *SupplierOrder) error {
		if order.OrganizationID == nil {
			var err error
			if order.OrganizationID, err = settlement_parties.DefaultOrganization(ctx, organizations); err != nil {
				return err
			}
		}
		if id.IsNil(order.WarehouseID) {
			return apperror.NewValidation("Выберите склад, чтобы заполнить товары по потребности").WithDetail("field", "warehouseId")
		}
		lines, err := demand.OfWarehouse(ctx, reader, access, *order.OrganizationID, order.WarehouseID)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			return apperror.NewValidation("Заказам покупателей этого склада всего хватает: товар зарезервирован или уже заказан поставщикам")
		}
		order.fill(lines)
		return nil
	}
}

func (e *SupplierOrder) fill(lines []demand.Line) {
	e.Goods = make([]GoodsLine, len(lines))
	for i, line := range lines {
		e.Goods[i] = GoodsLine{
			LineID: id.New(), LineNo: i + 1,
			ItemID:           line.Item,
			CharacteristicID: analytics.PtrOf(line.Characteristic),
			Quantity:         line.Quantity,
			CustomerOrderID:  &line.Order,
		}
	}
}
