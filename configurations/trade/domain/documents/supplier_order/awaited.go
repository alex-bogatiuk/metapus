package supplier_order

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// AwaitedTotal is what the goods the order still awaits cost at its prices,
// with VAT, and whether it awaits any: the prices of an order are optional.
func AwaitedTotal(ctx context.Context, order *SupplierOrder) (total types.MinorUnits, awaits bool, err error) {
	balances, err := supplier_orders.Register.Balances(ctx, accumulation.Filter{"supplier_order_id": order.ID})
	if err != nil {
		return 0, false, err
	}
	left := map[string]types.Quantity{}
	for _, b := range balances {
		left[b.OrderLine] += b.Quantity
	}
	for _, line := range order.Goods {
		quantity := left[supplier_orders.Line(line.Code)]
		if !quantity.IsPositive() {
			continue
		}
		awaits = true
		if line.Price == nil {
			return 0, true, apperror.NewValidation("В заказе поставщику нет цен на часть ожидаемых товаров. Заполните цены, чтобы рассчитать предоплату")
		}
		amount, err := pricing.RestAmount(line.UnitPrice(), line.Amount, line.Quantity, quantity)
		if err != nil {
			return 0, false, apperror.NewInternal(fmt.Errorf("amount awaited by supplier order line %d: %w", line.Code, err))
		}
		if order.VATMode == vat.OnTop {
			tax, err := proportion.Of(line.VATAmount, quantity, line.Quantity)
			if err != nil {
				return 0, false, apperror.NewInternal(fmt.Errorf("tax awaited by supplier order line %d: %w", line.Code, err))
			}
			amount += tax
		}
		if total += amount; total.IsNegative() {
			return 0, false, apperror.NewValidation("Сумма заказа превышает допустимое значение")
		}
	}
	return total, awaits, nil
}
