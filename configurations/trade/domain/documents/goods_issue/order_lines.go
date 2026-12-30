package goods_issue

import (
	"context"
	"fmt"
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// orderLine is what the customer orders register awaits by within an order.
type orderLine struct {
	line string
	item id.ID
	char id.ID
}

// PickOrderLines runs before the issue is saved. A line names the order line
// it ships by its code, which only the issue's order has: codes are the
// tenant's, not the order's. Without an order a line names none. A code that
// names no line of the order (one of another order, or of a line removed
// since) is dropped and the line is left for the user to name again: the
// line it named is gone, and another one may differ in price. A line saved
// for the first time under an order, naming nothing, takes the one with the
// same item that still awaits shipment, or, of several, the only one that
// awaits the whole quantity. A line the issue already had, by its line ID,
// is not picked again, so a dropped code stays empty until the user names a
// line. Where none or more than one does, the line stays empty for the
// user to name: lines of one item may differ in price. What the issue itself
// has shipped counts as awaited, and named lines take theirs first.
//
// The pick shows what the order's lines await, so only a reader who may see
// that has codes checked and lines picked; for anyone else the lines are
// saved as they came, and posting checks them.
func PickOrderLines(readers LineReaders, stored StoredLines) func(context.Context, *GoodsIssue) error {
	return func(ctx context.Context, issue *GoodsIssue) error { return pickOrderLines(ctx, readers, stored, issue) }
}

// StoredLines gives the line IDs an issue has as it is stored, none for a
// new one; the configuration's storage implements it
// (infrastructure/storage/postgres/goods_issue_repo).
type StoredLines interface {
	LineIDs(ctx context.Context, issue id.ID) (map[id.ID]bool, error)
}

// LineReaders tells whether the reader of the context may see what the lines
// of an order of the organization await: the order with the codes of its
// lines and items, under its record policies, and the lines, items and
// quantities of the customer orders register under the register's. The configuration
// implements it over the platform's read access.
type LineReaders interface {
	MayReadLines(ctx context.Context, order, organization id.ID) (bool, error)
}

func pickOrderLines(ctx context.Context, readers LineReaders, stored StoredLines, issue *GoodsIssue) error {
	if issue.CustomerOrderID == nil {
		for i := range issue.Goods {
			issue.Goods[i].OrderLine = nil
		}
		return nil
	}
	if issue.OrganizationID == nil {
		return nil
	}
	if may, err := readers.MayReadLines(ctx, *issue.CustomerOrderID, *issue.OrganizationID); err != nil || !may {
		return err
	}
	lines, err := orderLines(ctx, *issue.CustomerOrderID, *issue.OrganizationID)
	if err != nil {
		return err
	}
	var empty []int
	for i := range issue.Goods {
		switch code := issue.Goods[i].OrderLine; {
		case code == nil:
			empty = append(empty, i)
		case !lines[customer_orders.Line(*code)]:
			issue.Goods[i].OrderLine = nil
		}
	}
	if len(empty) == 0 {
		return nil
	}
	had, err := stored.LineIDs(ctx, issue.ID)
	if err != nil {
		return err
	}
	var open []int
	for _, i := range empty {
		if !had[issue.Goods[i].LineID] {
			open = append(open, i)
		}
	}
	if len(open) == 0 {
		return nil
	}
	left, err := awaitedByLine(ctx, issue)
	if err != nil {
		return err
	}
	for _, line := range issue.Goods {
		if line.OrderLine != nil {
			left[orderLine{customer_orders.Line(*line.OrderLine), line.ItemID, analytics.RefOf(line.CharacteristicID)}] -= line.Quantity
		}
	}
	for _, i := range open {
		line := &issue.Goods[i]
		charID := analytics.RefOf(line.CharacteristicID)
		var fits, whole []orderLine
		for at, quantity := range left {
			if at.item != line.ItemID || at.char != charID || !quantity.IsPositive() {
				continue
			}
			fits = append(fits, at)
			if quantity >= line.Quantity {
				whole = append(whole, at)
			}
		}
		if len(fits) > 1 {
			fits = whole
		}
		if len(fits) != 1 {
			continue
		}
		code, err := strconv.Atoi(fits[0].line)
		if err != nil {
			return apperror.NewInternal(fmt.Errorf("order line %q of the customer orders register: %w", fits[0].line, err))
		}
		line.OrderLine = new(code)
		left[fits[0]] -= line.Quantity
	}
	return nil
}

// orderLines are the codes of the order's lines that await or awaited
// shipment from the organization: what the order itself put in the register.
func orderLines(ctx context.Context, order, organization id.ID) (map[string]bool, error) {
	movements, err := customer_orders.Register.Movements(ctx, order)
	if err != nil {
		return nil, err
	}
	lines := map[string]bool{}
	for _, m := range movements {
		if m.CustomerOrderID == order && m.OrganizationID == organization {
			lines[m.OrderLine] = true
		}
	}
	return lines, nil
}

// awaitedByLine is what the lines of the issue's order await from its
// organization, without the issue's own posting.
func awaitedByLine(ctx context.Context, issue *GoodsIssue) (map[orderLine]types.Quantity, error) {
	awaited, err := customer_orders.Register.Balances(ctx, accumulation.Filter{
		"customer_order_id": *issue.CustomerOrderID, "organization_id": *issue.OrganizationID,
	})
	if err != nil {
		return nil, err
	}
	own, err := customer_orders.Register.Movements(ctx, issue.ID)
	if err != nil {
		return nil, err
	}
	left := map[orderLine]types.Quantity{}
	for _, b := range awaited {
		left[orderLine{b.OrderLine, b.ItemID, b.CharacteristicID}] += b.Quantity
	}
	for _, m := range own {
		if m.CustomerOrderID == *issue.CustomerOrderID && m.OrganizationID == *issue.OrganizationID {
			left[orderLine{m.OrderLine, m.ItemID, m.CharacteristicID}] += m.Quantity
		}
	}
	return left, nil
}
