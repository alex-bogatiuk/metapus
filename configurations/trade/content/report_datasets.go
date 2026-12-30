package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// Reports of the trade configuration over its registers. The platform
// applies each register's permission, RLS and read rules before it sums.
const (
	StockBalancesReport          = "trade-stock-balances"
	CustomerSettlementsReport    = "trade-customer-settlements"
	CustomerDebtAgingReport      = "trade-customer-debt-aging"
	SupplierSettlementsReport    = "trade-supplier-settlements"
	SupplierDebtAgingReport      = "trade-supplier-debt-aging"
	SalesReport                  = "trade-sales"
	CustomerOrdersReport         = "trade-customer-orders"
	BinStockReport               = "trade-bin-stock"
	StockOperationsReport        = "trade-stock-operations"
	SupplierOrdersReport         = "trade-supplier-orders"
	WorkOrdersReport             = "trade-work-orders"
	PieceworkReport              = "trade-piecework"
	WorkOutputReport             = "trade-work-output"
	CustomerDemandReport         = "trade-customer-demand"
	WorkOrderSupplyReport        = "trade-work-order-supply"
	WorkInProgressReport         = "trade-work-in-progress"
	WorkshopCostReport           = "trade-workshop-cost"
	WorkshopReconciliationReport = "trade-workshop-reconciliation"
	FundsReport                  = "trade-funds"
	RetailSalesReport            = "trade-retail-sales"
	PurchasesReport              = "trade-purchases"
)

// reportDatasets are the configuration's reports: stock balances and
// turnovers by warehouse, item and order; debts and advances of customers and suppliers at a date; sales
// and purchases of a period; what of each customer order line is shipped and awaited and of
// each supplier order line has arrived and is on the way; what customer orders
// lack; how the goods of work orders are supplied and what of them the workshop has, at what cost, and how that cost agrees with the sales; where the stock lies; transfers, write-offs and surpluses with their cost.
func reportDatasets() []*schema.Dataset {
	return []*schema.Dataset{
		registerreport.Dataset(StockBalancesReport, "Остатки и обороты запасов", stock.Register, schema.ViewBalancesAndTurnovers),
		registerreport.Dataset(CustomerSettlementsReport, "Расчёты с покупателями", customer_settlements.Register, schema.ViewBalances),
		customerDebtAgingReport(),
		registerreport.Dataset(SupplierSettlementsReport, "Расчёты с поставщиками", supplier_settlements.Register, schema.ViewBalances),
		supplierDebtAgingReport(),
		registerreport.Dataset(SalesReport, "Продажи", sales.Register, schema.ViewTurnovers),
		registerreport.Dataset(PurchasesReport, "Закупки", purchases.Register, schema.ViewTurnovers),
		customerOrdersReport(),
		supplierOrdersReport(),
		customerDemandReport(), workOrdersReport(), workOutputReport(), pieceworkReport(), workOrderSupplyReport(), workInProgressReport(),
		workshopCostReport(), workshopReconciliationReport(),
		registerreport.Dataset(BinStockReport, "Запасы в ячейках", bin_stock.Register, schema.ViewBalances),
		registerreport.Dataset(StockOperationsReport, "Складские операции", stock_operations.Register, schema.ViewTurnovers),
		registerreport.Dataset(FundsReport, "Движение денежных средств", funds.Register, schema.ViewBalancesAndTurnovers),
		retailSalesReport(),
	}
}

// customerOrdersReport names the sums of the customer orders register as an
// order's fulfilment. What a closed order cancelled is no longer to be
// shipped, so the receipt is not called ordered.
func customerOrdersReport() *schema.Dataset {
	return labelled(registerreport.Dataset(CustomerOrdersReport, "Исполнение заказов покупателей", customer_orders.Register, schema.ViewBalancesAndTurnovers), map[string]string{
		"quantity_opening": "Осталось отгрузить на начало", "quantity_receipt": "К отгрузке",
		"quantity_expense": "Отгружено", "quantity_closing": "Осталось отгрузить",
	})
}

// supplierOrdersReport is the same of what suppliers bring; what they refused
// is no longer to arrive.
func supplierOrdersReport() *schema.Dataset {
	return labelled(registerreport.Dataset(SupplierOrdersReport, "Исполнение заказов поставщикам", supplier_orders.Register, schema.ViewBalancesAndTurnovers), map[string]string{
		"quantity_opening": "Осталось получить на начало", "quantity_receipt": "К поступлению",
		"quantity_expense": "Поступило", "quantity_closing": "Осталось получить",
	})
}

// customerDemandReport shows how each customer order is supplied with an item,
// as package demand counts it: now, over all the warehouses. An order that was
// cut keeps its row while something is reserved or on the way for it.
func customerDemandReport() *schema.Dataset {
	awaited, reserved, placed := customer_orders.Register, stock.Register, supplier_orders.Register
	ds := registerreport.Combined(CustomerDemandReport, "Обеспечение заказов покупателей", CustomerDemandReport,
		[]string{"customer_order_id", "item_id", "characteristic_id", "organization_id"},
		registerreport.Sum{Name: demand_repo.ColumnAwaited, Label: "Ждёт отгрузки", Registers: []registerreport.Register{awaited}},
		registerreport.Sum{Name: demand_repo.ColumnReserved, Label: "Зарезервировано", Registers: []registerreport.Register{reserved}},
		registerreport.Sum{Name: demand_repo.ColumnPlaced, Label: "Едет от поставщиков", Registers: []registerreport.Register{placed}},
		registerreport.Sum{Name: demand_repo.ColumnLacking, Label: "Не хватает", Registers: []registerreport.Register{awaited, reserved, placed}},
	)
	// An order belongs to one organization: the column tells little by default.
	ds.FindField("organization_id").Hidden = true
	return ds
}

// workInProgressReport shows what the workshop was given for the lines of work
// orders, what has left it and what it has.
func workInProgressReport() *schema.Dataset {
	return labelled(registerreport.Dataset(WorkInProgressReport, "Детали в цехе", work_in_progress.Register, schema.ViewBalancesAndTurnovers), map[string]string{
		"quantity_opening": "Было в цехе", "quantity_receipt": "Выдано",
		"quantity_expense": "Возвращено и израсходовано", "quantity_closing": "Осталось в цехе",
	})
}

func labelled(ds *schema.Dataset, labels map[string]string) *schema.Dataset {
	for i := range ds.Fields {
		if label, ok := labels[ds.Fields[i].Name]; ok {
			ds.Fields[i].Label = label
		}
	}
	return ds
}
