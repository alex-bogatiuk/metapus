package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// settlementReaders answers open_items.SourceReaders by the request's read
// access, as orderLineReaders does.
type settlementReaders struct{ orderLineReaders }

func (settlementReaders) MayReadSettlements(ctx context.Context, side settlements.Side, organization id.ID) (bool, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true, nil
	}
	register := customer_settlements.Register.Key()
	if side == settlements.Suppliers {
		register = supplier_settlements.Register.Key()
	}
	return mayReadBalances(ctx, reads, register, organization, "kind", "settlement_document", "amount"), nil
}

func (settlementReaders) MayReadFields(ctx context.Context, document string, fields ...string) bool {
	reads, ok := readaccess.FromContext(ctx)
	return !ok || reads.RequireFields(ctx, document, fields...) == nil
}

var _ open_items.SourceReaders = settlementReaders{}

// WorkOrderDebt reads the current receivable for an authorized, closed
// work order. The caller locks the order before making a decision on it.
func WorkOrderDebt(ctx context.Context, order *work_order.WorkOrder) (types.MinorUnits, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || order.OrganizationID == nil || reads.RequireFields(ctx, work_order.Definition.Key, "organization_id", "total_amount", "status", "posted") != nil ||
		!mayReadBalances(ctx, reads, customer_settlements.Register.Key(), *order.OrganizationID, "kind", "settlement_document", "amount", "organization_id", "currency_id") {
		return 0, apperror.NewForbidden("Нет доступа к расчётам по заказ-наряду")
	}
	return open_items.WorkOrderDebt(ctx, order.ID)
}
