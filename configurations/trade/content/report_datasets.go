package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// Reports of the trade configuration over its registers. The platform
// applies each register's permission, RLS and read rules before it sums.
const (
	StockBalancesReport       = "trade-stock-balances"
	CustomerSettlementsReport = "trade-customer-settlements"
	SupplierSettlementsReport = "trade-supplier-settlements"
	SalesReport               = "trade-sales"
	CustomerOrdersReport      = "trade-customer-orders"
	BinStockReport            = "trade-bin-stock"
	StockOperationsReport     = "trade-stock-operations"
)

// reportDatasets are the configuration's reports: stock balances and
// turnovers by warehouse, item and order; debts and advances of customers and suppliers at a date; sales
// of a period; what of each customer order line is shipped and awaited; where
// the stock lies; transfers, write-offs and surpluses with their cost.
func reportDatasets() []*schema.Dataset {
	return []*schema.Dataset{
		registerreport.Dataset(StockBalancesReport, "Остатки и обороты запасов", stock.Register, schema.ViewBalancesAndTurnovers),
		registerreport.Dataset(CustomerSettlementsReport, "Расчёты с покупателями", customer_settlements.Register, schema.ViewBalances),
		registerreport.Dataset(SupplierSettlementsReport, "Расчёты с поставщиками", supplier_settlements.Register, schema.ViewBalances),
		registerreport.Dataset(SalesReport, "Продажи", sales.Register, schema.ViewTurnovers),
		customerOrdersReport(),
		registerreport.Dataset(BinStockReport, "Запасы в ячейках", bin_stock.Register, schema.ViewBalances),
		registerreport.Dataset(StockOperationsReport, "Складские операции", stock_operations.Register, schema.ViewTurnovers),
	}
}

// customerOrdersReport names the sums of the customer orders register as an
// order's fulfilment. What a closed order cancelled is no longer to be
// shipped, so the receipt is not called ordered.
func customerOrdersReport() *schema.Dataset {
	ds := registerreport.Dataset(CustomerOrdersReport, "Исполнение заказов покупателей", customer_orders.Register, schema.ViewBalancesAndTurnovers)
	labels := map[string]string{
		"quantity_opening": "Осталось отгрузить на начало", "quantity_receipt": "К отгрузке",
		"quantity_expense": "Отгружено", "quantity_closing": "Осталось отгрузить",
	}
	for i := range ds.Fields {
		if label, ok := labels[ds.Fields[i].Name]; ok {
			ds.Fields[i].Label = label
		}
	}
	return ds
}
