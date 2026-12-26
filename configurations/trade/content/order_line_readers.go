package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// orderLineReaders answers goods_issue.LineReaders by the request's read
// access. Code of the server itself, with no reader in its context, may.
type orderLineReaders struct{}

func (orderLineReaders) MayReadLines(ctx context.Context, order, organization id.ID) (bool, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true, nil
	}
	if !mayReadBalances(ctx, reads, customer_orders.Register.Key(), organization, "order_line", "item_id", "quantity") ||
		reads.RequireFields(ctx, customer_order.Definition.Key, "goods.code", "goods.item_id") != nil {
		return false, nil
	}
	rows, err := reads.ReadIDs(ctx, customer_order.Definition.Key, []id.ID{order})
	if apperror.IsForbidden(err) {
		return false, nil
	}
	return len(rows) == 1, err
}

// mayReadBalances tells whether the reader sees the register's balances of
// the organization with the fields. Record policies cannot filter balances: a
// reader with any of the register's record policies sees none of them, as one
// outside the organization's scope.
func mayReadBalances(ctx context.Context, reads *readaccess.Service, register string, organization id.ID, fields ...string) bool {
	return reads.RequireFields(ctx, register, fields...) == nil &&
		len(security.GetApplicableRules(ctx, register, "read")) == 0 &&
		security.GetDataScope(ctx).CanAccessRecord(register, map[string]string{settlement_parties.OrganizationDimension: organization.String()})
}

var _ goods_issue.LineReaders = orderLineReaders{}
