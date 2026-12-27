package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/contract_trade_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// orderPickColumns are the free stock and the price «Каталог» shows in the
// order's form. The add-on's pricer is known only after the registration.
func orderPickColumns(priceTypes price_type.Reader, pricer func() pricing.LinePricer) registry.PickColumns[*customer_order.CustomerOrder] {
	return SalePickColumns(priceTypes, pricer, customer_order.Definition.Key, "goods", func(o *customer_order.CustomerOrder) *customer_order.CustomerOrder { return o })
}

// SalePickColumns supplies stock and prices to a sales document or estimate.
func SalePickColumns[T any](priceTypes price_type.Reader, pricer func() pricing.LinePricer, document, part string, header func(T) *customer_order.CustomerOrder) registry.PickColumns[T] {
	fill := customer_order.PickItems(customer_order.PickSources{
		Access: orderPickAccess{document, part}, Items: item_repo.Reader{ReadOnly: true}, Settlements: settlement_parties_repo.Reader{}, Contracts: contract_trade_repo.Reader{},
		PriceTypes: priceTypes, Taxes: vat_repo.Reader{}, Pricer: pricer,
	})
	return registry.NewPickColumns(func(ctx context.Context, q registry.PickQuery[T]) (registry.PickAnswer[customer_order.PickRow], error) {
		answer, err := fill(ctx, header(q.Document), q.New, q.Items)
		return registry.PickAnswer[customer_order.PickRow]{Rows: answer.Rows, Hidden: answer.Hidden, Notes: answer.Notes}, err
	})
}

// orderPickAccess answers customer_order.PickAccess by the request's read
// access. The stock is read by its balances, which record policies cannot
// filter: a reader with any of the register's record policies sees no stock,
// as one outside the organization's scope.
type orderPickAccess struct{ document, part string }

func (a orderPickAccess) MayReadStock(ctx context.Context, organization id.ID) bool {
	reads, ok := readaccess.FromContext(ctx)
	if a.part == "works" {
		return false
	}
	register := stock.Register.Key()
	return ok && reads.RequireFields(ctx, register, "organization_id", "warehouse_id", "item_id", "customer_order_id", "quantity") == nil &&
		len(security.GetApplicableRules(ctx, register, "read")) == 0 &&
		security.GetDataScope(ctx).CanAccessRecord(register, map[string]string{settlement_parties.OrganizationDimension: organization.String()})
}

// MayReadPrices goes by the price of the order's line: saving the order would
// show it there. The prices register's own right is not needed, as for the
// save (pricing.LinePricer).
func (a orderPickAccess) MayReadPrices(ctx context.Context) bool {
	reads, ok := readaccess.FromContext(ctx)
	return ok && a.part != "materials" && reads.RequireFields(ctx, a.document, a.part+".price", a.part+".item_id") == nil
}

var _ customer_order.PickAccess = orderPickAccess{}
