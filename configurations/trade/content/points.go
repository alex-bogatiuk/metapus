package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// LinePrices lets an add-on replace or extend the customer order's line pricing.
var LinePrices = registry.NewPoint[pricing.LinePricer]("line_prices")

// WorkshopDrafts lets an add-on complete an issue to the workshop, or a return
// from it, that is entered on the basis of a work order: the place of the work,
// say.
var WorkshopDrafts = registry.NewPoint[workshop.DraftCompleter]("workshop_drafts")

// OrderSearch extends exact scans used by the order and by item pickers.
var OrderSearch = registry.NewPoint[ItemSearch]("order_search")

type ItemSearch interface {
	Search(context.Context, string) ([]registry.ScanMatch, error)
}
type codeSearch struct{}

func (codeSearch) Search(ctx context.Context, code string) ([]registry.ScanMatch, error) {
	return scanItem(ctx, code)
}

// IssueCheck runs after the issue is posted, still in its transaction.
var IssueCheck = registry.NewPoint[IssueValidator]("issue_check")

type IssueValidator interface {
	CheckIssue(context.Context, *goods_issue.GoodsIssue) error
}
type noIssueCheck struct{}

func (noIssueCheck) CheckIssue(context.Context, *goods_issue.GoodsIssue) error { return nil }
