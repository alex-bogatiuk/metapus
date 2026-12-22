package customer_order

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/settings"
)

// OrderSettings are the store's settings of customer orders.
type OrderSettings struct {
	// NewOrderStateID is the state of a new order saved without one.
	NewOrderStateID id.ID `json:"newOrderStateId" meta:"label:Состояние нового заказа,ref:customer_order_state" binding:"required"`
}

// Settings holds the tenant's OrderSettings; a new order starts as «Новый»
// until the store chooses another state.
var Settings = settings.NewGroup(settings.GroupDefinition{
	Key: "customer_orders", Label: "Заказы покупателей",
	Description: "Что подставляется в новые заказы",
}, OrderSettings{NewOrderStateID: order_state.New})

// CheckSettings refuses a state that closes the order: a new order would
// cancel its own lines.
func CheckSettings(statuses order_state.Statuses) func(context.Context, OrderSettings) error {
	return func(ctx context.Context, s OrderSettings) error {
		status, err := statuses.StatusOf(ctx, s.NewOrderStateID)
		if err != nil {
			return err
		}
		if status.Closed() {
			return apperror.NewValidation("Состояние нового заказа не может закрывать заказ. Выберите состояние со статусом «Открыт» или «В работе»").
				WithDetail("field", "newOrderStateId")
		}
		return nil
	}
}
