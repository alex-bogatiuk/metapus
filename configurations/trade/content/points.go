package content

import (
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
