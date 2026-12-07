package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// LinePrices lets an add-on replace or extend the customer order's line pricing.
var LinePrices = registry.NewPoint[pricing.LinePricer]("line_prices")
