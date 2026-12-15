package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// Reports of the trade configuration over its registers. The platform
// applies each register's permission, RLS and read rules before it sums.
const (
	StockBalancesReport       = "trade-stock-balances"
	CustomerSettlementsReport = "trade-customer-settlements"
	SalesReport               = "trade-sales"
)

// reportDatasets are the configuration's reports: stock balances and
// turnovers by warehouse, item and order; customers' debts at a date; sales
// of a period.
func reportDatasets() []*schema.Dataset {
	return []*schema.Dataset{
		registerreport.Dataset(StockBalancesReport, "Остатки и обороты запасов", stock.Register, schema.ViewBalancesAndTurnovers),
		registerreport.Dataset(CustomerSettlementsReport, "Расчёты с покупателями", customer_settlements.Register, schema.ViewBalances),
		registerreport.Dataset(SalesReport, "Продажи", sales.Register, schema.ViewTurnovers),
	}
}
