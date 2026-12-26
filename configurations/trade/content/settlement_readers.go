package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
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
