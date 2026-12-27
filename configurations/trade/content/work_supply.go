package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/customer_order_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
)

// workSupplyAccess answers work_supply.Access by the request's read access.
// Code of the server itself, with no reader in its context, may read all.
type workSupplyAccess struct{}

func (workSupplyAccess) MayReadWorkOrder(ctx context.Context, workOrder id.ID) (bool, error) {
	return mayRead(ctx, work_order.Definition.Key, workOrder, "organization_id", "customer_id",
		"goods.code", "goods.item_id", "goods.quantity", "materials.code", "materials.item_id", "materials.quantity")
}

func (workSupplyAccess) MayReadOrder(ctx context.Context, order id.ID) (bool, error) {
	return mayRead(ctx, customer_order.Definition.Key, order, "work_order_id",
		"goods.code", "goods.item_id", "goods.quantity", "goods.reserve", "goods.work_order_line")
}

func (workSupplyAccess) MayReadStock(ctx context.Context, organization id.ID) bool {
	reads, ok := readaccess.FromContext(ctx)
	return !ok || mayReadBalances(ctx, reads, stock.Register.Key(), organization, "organization_id", "warehouse_id", "item_id", "customer_order_id", "quantity")
}

// mayRead tells whether the reader sees the object and the fields.
func mayRead(ctx context.Context, key string, object id.ID, fields ...string) (bool, error) {
	if _, ok := readaccess.FromContext(ctx); !ok {
		return true, nil
	}
	rows, err := readableWith(ctx, key, []id.ID{object}, fields...)
	if apperror.IsForbidden(err) {
		return false, nil
	}
	return len(rows) == 1, err
}

var _ work_supply.Access = workSupplyAccess{}

// notSupplying refuses to ship an order that supplies a work order. The order
// is read as it is stored: the field may be hidden from the user.
func notSupplying[T any](fill func(context.Context, *customer_order.CustomerOrder, T) error) func(context.Context, *customer_order.CustomerOrder, T) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, doc T) error {
		if err := customer_order.CheckNotSupplying(ctx, customer_order_repo.Orders{}, &order.ID); err != nil {
			return err
		}
		return fill(ctx, order, doc)
	}
}

// notPaid is notSupplying for a payment of the order.
func notPaid[T any](fill func(context.Context, *customer_order.CustomerOrder, T) error) func(context.Context, *customer_order.CustomerOrder, T) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, doc T) error {
		stored, err := customer_order_repo.Orders{}.Stored(ctx, []id.ID{order.ID})
		if err != nil {
			return err
		}
		if stored[order.ID].Supplies {
			return customer_order.RefusePayment()
		}
		return fill(ctx, order, doc)
	}
}
