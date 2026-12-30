package content

import (
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/analog_group"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/bank_account"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/cash_desk"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/employee"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_barcode"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_package"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_group"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/qualification"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_schedule"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/money_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_surplus"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/item_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/resource_qualifications"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_exceptions"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/schedule_shifts"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// The roles the configuration adds to the platform's.
const (
	RolePurchaser   = "purchaser"
	RoleStorekeeper = "storekeeper"
	RoleCashier     = "cashier"
)

var (
	_read = []string{"read"}
	_edit = []string{"read", "create", "update"}
	// _process is a document's work without marking it for deletion.
	_process = []string{"read", "create", "update", "post", "unpost"}
	_full    = []string{"read", "create", "update", "delete", "post", "unpost"}
)

// registerRoles declares who does what in the trade: the manager sells, buys
// and sets prices, the storekeeper ships, receives, moves
// and counts the goods and gives them to the workshop, the cashier handles
// cash, the accountant keeps the documents, the money and the cost. Reopening
// a closed order stays with the administrator.
func registerRoles(reg *registry.Registry) {
	goods := []entity.Definition{item.Definition, item_characteristic.Definition, item_series.Definition, warehouse.Definition, storage_bin.Definition, vat_rate.Definition, price_type.Definition, order_state.Definition,
		price_group.Definition, analog_group.Definition, item_package.Definition, item_barcode.Definition}
	// What an item is counted and found by: whoever receives it enters its codes, characteristics and batches.
	codes := []entity.Definition{item_package.Definition, item_barcode.Definition, item_characteristic.Definition, item_series.Definition}
	money := []entity.Definition{cash_desk.Definition, bank_account.Definition}
	parties := []string{"catalog:organization:read", "catalog:counterparty:read", "catalog:contract:read", "catalog:currency:read"}
	cash := []entity.Definition{cash_receipt.Definition, cash_payment.Definition}
	bank := []entity.Definition{bank_receipt.Definition, bank_payment.Definition}
	invoices := []entity.Definition{goods_issue.Definition, goods_receipt.Definition}
	workshop := []entity.Definition{workshop_issue.Definition, workshop_return.Definition}
	schedulingCatalogs := []entity.Definition{qualification.Definition, work_schedule.Definition, resource.Definition}
	// Whoever answers for the goods prepares these and does not post them:
	// nobody writes off what they are short of themselves.
	adjustments := []entity.Definition{stock_write_off.Definition, stock_surplus.Definition}
	// Returns move goods, corrections only what the papers say of them.
	returns := []entity.Definition{sales_return.Definition, purchase_return.Definition}
	corrections := []entity.Definition{sales_correction.Definition, purchase_correction.Definition}

	registry.DeclareRole(reg, registry.Role{Code: registry.RoleUser, Grants: allow(_read, goods...)})
	registry.DeclareRole(reg, registry.Role{
		Code: RolePurchaser, Name: "Закупщик", Description: "Закупочные цены и заказы поставщикам",
		Grants: slices.Concat(parties, allow(_read, goods...), allow(_full, supplier_order.Definition), allow(_read, customer_order.Definition),
			readRegisters(customer_orders.Register, supplier_orders.Register, stock.Register),
			[]string{"register:supplier_prices:read", "register:supplier_prices:update"}),
	})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleManager, Grants: slices.Concat(
		allow(_read, goods...), allow(_edit, item.Definition, price_group.Definition, analog_group.Definition), allow(_edit, codes...), allow(_read, money...),
		allow(_full, customer_order.Definition, supplier_order.Definition, price_setting.Definition), allow(_full, invoices...), allow(_full, returns...), allow(_full, corrections...),
		allow(_read, cash...), allow(_read, bank...), allow(_read, money_transfer.Definition, bin_transfer.Definition),
		allow(_full, stock_transfer.Definition), allow(_full, workshop...), allow(_read, stock_count.Definition), allow(_read, adjustments...),
		allow(_edit, schedulingCatalogs...), allow(_full, resource_booking.Definition),
		readRegisters(stock.Register, bin_stock.Register, customer_orders.Register, supplier_orders.Register, customer_settlements.Register, supplier_settlements.Register, sales.Register, purchases.Register, item_prices.Register, stock_operations.Register, work_in_progress.Register, schedule_shifts.Register, schedule_exceptions.Register, resource_qualifications.Register),
		[]string{
			"register:" + schedule_shifts.Register.Key() + ":update",
			"register:" + schedule_exceptions.Register.Key() + ":update",
			"register:" + resource_qualifications.Register.Key() + ":update",
		},
		readReports(StockBalancesReport, BinStockReport, CustomerOrdersReport, SupplierOrdersReport, CustomerDemandReport, CustomerSettlementsReport, CustomerDebtAgingReport, SupplierSettlementsReport, SupplierDebtAgingReport, SalesReport, PurchasesReport, StockOperationsReport, WorkOrdersReport, WorkOutputReport, WorkOrderSupplyReport, WorkInProgressReport),
		[]string{"processing:change_catalog:run", "processing:print_labels:run", "processing:" + SupplyStatus + ":run", "processing:" + SeriesTrace + ":run", "processing:" + MarkingTrace + ":run", "processing:" + MarkingTrace + ":match_delivery", "processing:" + ResourceSchedule + ":run", "processing:" + ResourceSchedule + ":book", "processing:" + ResourceSchedule + ":reschedule"},
	)})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleAccountant, Grants: slices.Concat(
		[]string{"register:supplier_prices:read"},
		allow(_read, goods...), allow(_edit, vat_rate.Definition), allow(_edit, money...),
		allow(_read, customer_order.Definition, supplier_order.Definition, price_setting.Definition), allow(_full, invoices...), allow(_full, returns...), allow(_full, corrections...),
		allow(_full, cash...), allow(_full, bank...), allow(_full, money_transfer.Definition, month_closing.Definition), allow(_read, bin_transfer.Definition),
		allow(_full, stock_transfer.Definition, stock_count.Definition), allow(_full, workshop...), allow(_full, adjustments...),
		allow(_read, schedulingCatalogs...), allow(_read, resource_booking.Definition),
		readRegisters(stock.Register, bin_stock.Register, customer_orders.Register, supplier_orders.Register, customer_settlements.Register, supplier_settlements.Register,
			sales.Register, purchases.Register, inventory_cost.Register, funds.Register, item_prices.Register, stock_operations.Register, work_in_progress.Register,
			schedule_shifts.Register, schedule_exceptions.Register, resource_qualifications.Register),
		readReports(StockBalancesReport, BinStockReport, CustomerOrdersReport, SupplierOrdersReport, CustomerDemandReport, CustomerSettlementsReport, CustomerDebtAgingReport, SupplierSettlementsReport, SupplierDebtAgingReport, SalesReport, PurchasesReport, StockOperationsReport, WorkOrdersReport, WorkOutputReport, WorkOrderSupplyReport, WorkInProgressReport, WorkshopCostReport, WorkshopReconciliationReport),
		[]string{"processing:" + SupplyStatus + ":run", "processing:" + SeriesTrace + ":run", "processing:" + MarkingTrace + ":run", "processing:" + MarkingTrace + ":match_delivery", "processing:" + ResourceSchedule + ":run"},
	)})
	registry.DeclareRole(reg, registry.Role{
		Code: RoleStorekeeper, Name: "Кладовщик", Description: "Приёмка, отгрузка, выдача в цех, перемещение и пересчёт товаров, остатки и ячейки складов",
		Grants: slices.Concat(
			allow(_read, goods...), parties, allow(_read, customer_order.Definition, supplier_order.Definition), allow(_process, invoices...), allow(_process, returns...), allow(_read, corrections...),
			allow(_edit, storage_bin.Definition), allow(_edit, codes...), allow(_process, bin_transfer.Definition, stock_transfer.Definition, stock_count.Definition), allow(_edit, adjustments...),
			// What the workshop is given is in the lines of the work order, and an
			// employee takes it.
			allow(_process, workshop...), allow(_read, work_order.Definition, work_order_state.Definition, employee.Definition),
			readRegisters(stock.Register, bin_stock.Register, customer_orders.Register, supplier_orders.Register, item_prices.Register, work_in_progress.Register),
			readReports(StockBalancesReport, BinStockReport, CustomerOrdersReport, SupplierOrdersReport, CustomerDemandReport, WorkInProgressReport),
			[]string{"processing:print_labels:run", "processing:" + SupplyStatus + ":run", "processing:" + SeriesTrace + ":run", "processing:" + MarkingTrace + ":run", "processing:" + MarkingTrace + ":match_delivery"},
		),
	})
	registry.DeclareRole(reg, registry.Role{
		Code: RoleCashier, Name: "Кассир", Description: "Приём и выдача наличных, расчёты с контрагентами",
		Grants: slices.Concat(
			parties, allow(_read, cash_desk.Definition, bank_account.Definition), allow(_process, cash...), allow(_process, money_transfer.Definition),
			// What the cash is for: the cashier enters it on the basis of these.
			allow(_read, customer_order.Definition, supplier_order.Definition, work_order.Definition, work_order_state.Definition), allow(_read, invoices...), allow(_read, returns...), allow(_read, corrections...),
			readRegisters(customer_orders.Register, supplier_orders.Register, customer_settlements.Register, supplier_settlements.Register),
			readReports(CustomerSettlementsReport, CustomerDebtAgingReport, SupplierSettlementsReport, SupplierDebtAgingReport, WorkOrdersReport),
		),
	})
}

func allow(actions []string, entities ...entity.Definition) []string {
	var codes []string
	for _, def := range entities {
		for _, action := range actions {
			codes = append(codes, def.Permission()+":"+action)
		}
	}
	return codes
}

func readRegisters(registers ...interface{ Key() string }) []string {
	codes := make([]string, len(registers))
	for i, r := range registers {
		codes[i] = "register:" + r.Key() + ":read"
	}
	return codes
}

func readReports(keys ...string) []string {
	codes := make([]string, len(keys))
	for i, key := range keys {
		codes[i] = "report:" + key + ":read"
	}
	return codes
}
