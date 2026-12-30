package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/aging"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/contract_trade"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/item_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/order_state_history"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/aging_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/contract_trade_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/customer_order_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/goods_issue_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/line_code_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/order_state_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlements_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/storage_bin_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_order_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/workshop_cost_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/catalogs/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// ContractExtension adds sales pricing to the platform's contracts.
var ContractExtension = registry.Extend[contract.Contract, contract_trade.ContractTrade](Name, "Продажи").
	OnWrite(contract_trade.BeforeWrite(price_type_repo.Reader{}, contract_trade_repo.Reader{})).
	MassEdit("priceTypeId")

func register(reg *registry.Registry) {
	registerInteractions(reg)
	search := registry.DeclarePoint[ItemSearch](reg, OrderSearch, codeSearch{})
	issues := registry.DeclarePoint[IssueValidator](reg, IssueCheck, noIssueCheck{})
	receipts := registry.DeclarePoint[ReceiptObserver](reg, ReceiptPosted, noReceiptObserver{})
	issueDrafts := registry.DeclarePoint[IssueDraftCompleter](reg, IssueDrafts, noIssueDrafts{})
	bankReceipts := registerMoney(reg)
	registerLabels(reg)
	var binsEnabled bins.Enabled
	analyticsOpts := registerAnalytics(reg, func(ctx context.Context) (bool, error) { return binsEnabled(ctx) })
	binsEnabled = registerBins(reg, analyticsOpts)
	metadata.RegisterEnum[settlements.Kind]([]metadata.EnumValue{
		{Value: string(settlements.Debt), Label: "Долг"},
		{Value: string(settlements.Advance), Label: "Аванс"},
	})
	metadata.RegisterEnum[settlements.Mode]([]metadata.EnumValue{
		{Value: string(settlements.Auto), Label: "Автоматически"},
		{Value: string(settlements.Manual), Label: "Вручную"},
	})
	metadata.RegisterEnum[stock_operations.Kind]([]metadata.EnumValue{
		{Value: string(stock_operations.Transfer), Label: "Перемещение"},
		{Value: string(stock_operations.WriteOff), Label: "Списание"},
		{Value: string(stock_operations.Surplus), Label: "Оприходование"},
		{Value: string(stock_operations.Consumption), Label: "Материалы работ"},
		{Value: string(stock_operations.SalesReturn), Label: "Возврат от покупателя"},
		{Value: string(stock_operations.PurchaseReturn), Label: "Возврат поставщику"},
		{Value: string(stock_operations.SalesCorrection), Label: "Корректировка реализации"},
		{Value: string(stock_operations.PurchaseCorrection), Label: "Корректировка поступления"},
	})
	metadata.RegisterEnum[sales.CostKind]([]metadata.EnumValue{
		{Value: string(sales.CostSold), Label: "Продано"},
		{Value: string(sales.CostRestored), Label: "Возвращено"},
		{Value: string(sales.CostRevalued), Label: "Изменилась цена поступления"},
	})
	metadata.RegisterEnum[inventory_cost.Operation]([]metadata.EnumValue{
		{Value: string(inventory_cost.Issue), Label: "Выдано в цех"},
		{Value: string(inventory_cost.Return), Label: "Возвращено из цеха"},
		{Value: string(inventory_cost.Consumption), Label: "Израсходовано по наряду"},
	})
	metadata.RegisterEnum[vat.Mode]([]metadata.EnumValue{
		{Value: string(vat.Included), Label: "В сумме"},
		{Value: string(vat.OnTop), Label: "Сверху"},
		{Value: string(vat.None), Label: "Без НДС"},
	})
	metadata.RegisterEnum[vat.Input]([]metadata.EnumValue{
		{Value: string(vat.Deduct), Label: "К вычету"},
		{Value: string(vat.Cost), Label: "В стоимость"},
	})
	reg.RegisterCatalog(registry.Catalog[vat_rate.VATRate](registry.Presentation{
		Singular: "Ставка НДС", Plural: "Ставки НДС", NewLabel: "Новая ставка НДС", Genitive: "ставку НДС",
		GenitivePlural: "ставок НДС",
		Description:    "Ставки налога для строк документов. Основная ставка действует для номенклатуры, у которой нет своей.",
	}).Configure(func(s *domain.CatalogService[*vat_rate.VATRate]) {
		hook := vat_rate.BeforeSave(vat_repo.Writer{})
		s.Hooks().OnBeforeCreate(hook)
		s.Hooks().OnBeforeUpdate(hook)
	}))
	metadata.RegisterEnum[item.Kind]([]metadata.EnumValue{
		{Value: string(item.Goods), Label: "Товар"},
		{Value: string(item.Service), Label: "Услуга"},
		{Value: string(item.Work), Label: "Работа"},
	})
	reg.RegisterCatalog(registry.Catalog[item.Item](registry.Presentation{
		Singular: "Номенклатура", Plural: "Номенклатура", NewLabel: "Новая позиция", Genitive: "позицию номенклатуры",
		GenitivePlural: "номенклатуры",
		Description:    "Товары, услуги и работы. На складе учитываются только товары.",
	}).MassEdit("parentId", "manufacturer", "vatRateId", "priceGroupId", "analogGroupId").
		ListSearch(itemBarcodeSearch).Scan(func(ctx context.Context, code string) ([]registry.ScanMatch, error) {
		return search.Get().Search(ctx, code)
	}).Configure(func(s *domain.CatalogService[*item.Item]) {
		s.Hooks().OnBeforeUpdate(item.BeforeUpdate(item_repo.Writer{}))
	}))
	registerItemCodes(reg)
	reg.RegisterCatalog(registry.Catalog[warehouse.Warehouse](registry.Presentation{
		Singular: "Склад", Plural: "Склады", NewLabel: "Новый склад", Genitive: "склад",
		GenitivePlural: "складов",
		Description:    "Места, где хранятся товары. Остатки учитываются по каждому складу отдельно.",
	}))
	statuses := make([]metadata.EnumValue, len(order_state.Values))
	for i, v := range order_state.Values {
		statuses[i] = metadata.EnumValue{Value: v.Value, Label: v.Label}
	}
	metadata.RegisterEnum[order_state.Status](statuses)
	reg.RegisterCatalog(registry.Catalog[order_state.State](registry.Presentation{
		Singular: "Состояние заказа", Plural: "Состояния заказов покупателей", NewLabel: "Новое состояние", Genitive: "состояние заказа",
		GenitivePlural: "состояний заказов покупателей",
		Description:    "Ваши названия для этапов заказа, например «Ожидает предоплаты» или «Готов к выдаче».",
	}))
	priceTypes := price_type_repo.Reader{}
	reg.RegisterCatalog(registry.Catalog[price_type.PriceType](registry.Presentation{
		Singular: "Вид цен", Plural: "Виды цен", NewLabel: "Новый вид цен", Genitive: "вид цен",
		GenitivePlural: "видов цен",
		Description:    "Для расчётных цен выберите базовый вид, наценку и шаг округления в валюте вида цен.",
	}).Configure(func(s *domain.CatalogService[*price_type.PriceType]) {
		hook := price_type.BeforeSave(price_type_repo.Writer{})
		s.Hooks().OnBeforeCreate(hook)
		s.Hooks().OnBeforeUpdate(hook)
	}))
	reg.RegisterExtension(ContractExtension)
	reg.RegisterAccumulation(stock.Register)
	reg.RegisterAccumulation(supplier_settlements.Register)
	reg.RegisterAccumulation(customer_orders.Register)
	reg.RegisterAccumulation(customer_settlements.Register)
	reg.RegisterAccumulation(purchases.Register)
	reg.RegisterAccumulation(sales.Register)
	reg.RegisterAccumulation(inventory_cost.Register)
	// A closed order awaits nothing and holds no reserve: no posting may
	// change that, whichever document it is.
	customer_orders.Register.Control(composeControl(customer_order.ControlAwaited(customer_order_repo.Orders{}), customerOrdersAnalyticsControl(analyticsOpts)))
	stock.Register.Control(composeControl(customer_order.ControlReserve(customer_order_repo.Orders{}), stockAnalyticsControl(analyticsOpts)))
	customer_settlements.Register.Control(open_items.ControlCustomers(settlements_repo.Reader{}))
	supplier_settlements.Register.Control(open_items.ControlSuppliers(settlements_repo.Reader{}))
	reg.RegisterInformation(order_state_history.Register)
	reg.RegisterInformation(item_prices.Register)
	reg.RegisterSettings(customer_order.Settings.Checked(customer_order.CheckSettings(order_state_repo.New())))
	reg.RegisterSettings(aging.Settings)
	for _, ds := range reportDatasets() {
		reg.RegisterDataset(ds)
	}
	reg.RegisterDatasetExecutor(CustomerDemandReport, demand_repo.Report{})
	reg.RegisterDatasetExecutor(CustomerDebtAgingReport, aging_repo.Report{})
	reg.RegisterDatasetExecutor(SupplierDebtAgingReport, aging_repo.Report{Suppliers: true})
	reg.RegisterDatasetExecutor(WorkOrdersReport, work_order_repo.Journal{})
	reg.RegisterDatasetExecutor(WorkOutputReport, work_order_repo.Output{})
	reg.RegisterDatasetExecutor(PieceworkReport, work_order_repo.Piecework{Enabled: registry.HoldOption(reg, WorkExecution)})
	reg.RegisterDatasetExecutor(WorkOrderSupplyReport, work_supply_repo.Report{})
	reg.RegisterDatasetExecutor(WorkshopCostReport, workshop_cost_repo.Balances{})
	reg.RegisterDatasetExecutor(WorkshopReconciliationReport, workshop_cost_repo.Reconciliation{})
	prices := registry.DeclarePoint[pricing.LinePricer](reg, LinePrices, pricing.RegisterPrices{Types: price_type_repo.Reader{ReadOnly: true}})
	var onWorkOrderClosed func(context.Context, *work_order.WorkOrder) error
	orders := registerWorkOrders(reg, priceTypes, prices.Get, binsEnabled, analyticsOpts, &onWorkOrderClosed)
	customerOrders := registry.Document[customer_order.CustomerOrder](registry.Presentation{
		Singular: "Заказ покупателя", Plural: "Заказы покупателей", NewLabel: "Новый заказ покупателя", Genitive: "заказ покупателя",
		GenitivePlural: "заказов покупателей",
		Description:    "Товары, работы и услуги для покупателя. Товары можно зарезервировать на складе.",
	}).PickColumns("goods", item.Definition.Key, orderPickColumns(priceTypes, prices.Get)).
		FillPart("goods", "Заполнить по заказ-наряду", work_supply.FillOrder(work_supply_repo.Reader{}, workSupplyAccess{}), WorkOrders).
		Print(printforms.CustomerOrder, printforms.CustomerOrderForm).Configure(func(s *domain.BaseDocumentService[*customer_order.CustomerOrder]) {
		// Settlement validation locks the contract before ApplyContractPriceType
		// reads its extension. BeforeSave then checks the price type and fills lines.
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		s.GetHooks().On(domain.TransactionClearDeletionMark, func(ctx context.Context, doc *customer_order.CustomerOrder) error {
			return work_supply.CheckRestored(ctx, work_supply_repo.Reader{}, doc)
		})
		hook := customer_order.BeforeSave(order_state_repo.New(), priceTypes, vat_repo.Reader{}, prices.Get(), line_code_repo.CustomerOrders)
		configurePriceTypeHooks(s, func(ctx context.Context, doc, stored *customer_order.CustomerOrder) error {
			// The work order's row comes before the order's own (work_supply).
			if err := work_supply.PrepareOrder(ctx, work_supply_repo.Reader{}, workSupplyAccess{}, doc, stored); err != nil {
				return err
			}
			if err := pricing.PrepareSale(ctx, item_repo.Reader{}, doc.SaleLines(), stored.SaleLines(), nil); err != nil {
				return err
			}
			if doc.WorkOrderID != nil {
				if err := customer_order.SaveSupply(ctx, order_state_repo.New(), line_code_repo.CustomerOrders, doc); err != nil {
					return err
				}
				return work_supply.CheckOrder(ctx, work_supply_repo.Reader{}, doc)
			}
			if err := customer_order.ApplyContractPriceType(ctx, contract_trade_repo.Reader{}, doc, stored == nil); err != nil {
				return err
			}
			if stored == nil {
				return hook(ctx, doc, true, nil)
			}
			if err := open_items.GuardOrder(ctx, settlements.Customers, doc, stored); err != nil {
				return err
			}
			return hook(ctx, doc, false, stored.PriceTypeID)
		})
		configureAnalytics(s, analytics_repo.StoredIn("doc_customer_orders__goods", true, true), analyticsOpts)
	})
	reg.RegisterDocument(customerOrderRegistration{customerOrders})
	reg.RegisterDocument(goodsReceiptRegistration{registry.Document[goods_receipt.GoodsReceipt](registry.Presentation{
		Singular: "Приходная накладная", Plural: "Приходные накладные", NewLabel: "Новая приходная накладная", Genitive: "приходную накладную",
		GenitivePlural: "приходных накладных",
		Description:    "Поступления товаров от поставщиков. Проведённая накладная увеличивает остатки на складе.",
	}).FillPart("goods", "Заполнить по заказам поставщику", goods_receipt.FillSupplierOrders(receiptSources)).Configure(func(s *domain.BaseDocumentService[*goods_receipt.GoodsReceipt]) {
		configureStockItems(s, func(d *goods_receipt.GoodsReceipt) []goods_receipt.GoodsLine { return d.Goods },
			func(l *goods_receipt.GoodsLine) id.ID { return l.ItemID })
		configurePackages(s, "doc_goods_receipts__goods")
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		configureAmounts(s)
		configureReceiptVAT(s)
		pick := goods_receipt.PickSupplierOrderLines(supplierOrderAccess{}, demand_repo.Reader{})
		s.GetHooks().OnBeforeCreate(pick)
		s.GetHooks().OnBeforeUpdate(pick)
		configureInvoice(s)
		configureBins(s, storage_bin_repo.StoredIn("doc_goods_receipts__goods", "bin_id"), binsEnabled)
		configureAnalytics(s, analytics_repo.StoredIn("doc_goods_receipts__goods", true, true), analyticsOpts)
		configureSeriesOrigins(s, "doc_goods_receipts__goods")
		guardAdjusted(s, adjustments.ReceiptOf)
		s.GetHooks().On(domain.TransactionPost, func(ctx context.Context, doc *goods_receipt.GoodsReceipt) error {
			return receipts.Get().OnReceiptPosted(ctx, doc)
		})
	})})
	goodsIssues := registry.Document[goods_issue.GoodsIssue](registry.Presentation{
		Singular: "Расходная накладная", Plural: "Расходные накладные", NewLabel: "Новая расходная накладная", Genitive: "расходную накладную",
		GenitivePlural: "расходных накладных",
		Description:    "Продажа товаров, услуг и работ. Со склада списываются только товары.",
	}).Print(printforms.GoodsIssue, printforms.GoodsIssueForm).Configure(func(s *domain.BaseDocumentService[*goods_issue.GoodsIssue]) {
		s.GetHooks().On(domain.TransactionPost, issues.Get().CheckIssue)
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		check := func(ctx context.Context, issue *goods_issue.GoodsIssue) error {
			return customer_order.CheckNotSupplying(ctx, customer_order_repo.Orders{}, issue.CustomerOrderID)
		}
		s.GetHooks().OnBeforeCreate(check)
		s.GetHooks().OnBeforeUpdate(check)
		pick := goods_issue.PickOrderLines(orderLineReaders{}, goods_issue_repo.StoredLines{})
		s.GetHooks().OnBeforeCreate(pick)
		s.GetHooks().OnBeforeUpdate(pick)
		configurePriceTypeHooks(s, prepareIssue(priceTypes, prices.Get()))
		configureVAT(s)
		configureInvoice(s)
		configureBins(s, storage_bin_repo.StoredIn("doc_goods_issues__goods", "bin_id"), binsEnabled)
		configureAnalytics(s, analytics_repo.StoredIn("doc_goods_issues__goods", true, true), analyticsOpts)
		guardAdjusted(s, adjustments.IssueOf)
	})
	reg.RegisterDocument(goodsIssueRegistration{goodsIssues})
	registerBilling(reg, billingDesk{bank: bankReceipts, orders: customerOrders, issues: goodsIssues, work: orders})
	reg.RegisterDocument(priceSettingRegistration{registry.Document[price_setting.PriceSetting](registry.Presentation{
		Singular: "Установка цен", Plural: "Установки цен номенклатуры", NewLabel: "Новая установка цен", Genitive: "установку цен",
		GenitivePlural: "установок цен номенклатуры",
		Description:    "Цены продажи, которые начинают действовать с даты документа.",
	}).Configure(func(s *domain.BaseDocumentService[*price_setting.PriceSetting]) {
		hook := price_setting.BeforeSave(priceTypes)
		configurePriceTypeHooks(s, func(ctx context.Context, doc, stored *price_setting.PriceSetting) error {
			previous := id.Nil()
			if stored != nil {
				previous = stored.PriceTypeID
			}
			return hook(ctx, doc, previous)
		})
	})})
	reg.RegisterDocument(registry.Document[month_closing.MonthClosing](registry.Presentation{
		Singular: "Закрытие месяца", Plural: "Закрытия месяца", NewLabel: "Новое закрытие месяца", Genitive: "закрытие месяца",
		GenitivePlural: "закрытий месяца",
		Description:    "Расчёт себестоимости продаж, перемещений, списаний и выданного в цех за месяц по средней стоимости товаров.",
	}).Configure(func(s *domain.BaseDocumentService[*month_closing.MonthClosing]) {
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		configureAccountingCurrency(s)
	}))
	registerWarehouseDocuments(reg, binsEnabled, analyticsOpts)
	adjDocs := registerAdjustments(reg, binsEnabled, analyticsOpts)
	registerSupplierOrders(reg, analyticsOpts)
	registerExecution(reg, orders)
	reg.RegisterBasis(registry.Basis("Расходная накладная", notSupplying(func(ctx context.Context, source *customer_order.CustomerOrder, target *goods_issue.GoodsIssue) error {
		if err := goods_issue.FromCustomerOrder(orderLineReaders{})(ctx, source, target); err != nil {
			return err
		}
		return issueDrafts.Get().CompleteIssueDraft(ctx, source, target)
	})))
	reg.RegisterBasis(registry.Basis("Заказ поставщику", supplier_order.ForCustomerOrder(demand_repo.Reader{}, demandAccess{})))
	reg.RegisterBasis(registry.Basis("Приходная накладная под заказ", goods_receipt.ForCustomerOrder(demand_repo.Reader{}, demandAccess{})))
	reg.RegisterBasis(registry.Basis("Приходный кассовый ордер", open_items.ForIssue[cash_receipt.CashReceipt](settlementReaders{})))
	reg.RegisterBasis(registry.Basis("Поступление на счёт", open_items.ForIssue[bank_receipt.BankReceipt](settlementReaders{})))
	reg.RegisterBasis(registry.Basis("Расходный кассовый ордер", open_items.ForReceipt[cash_payment.CashPayment](settlementReaders{})))
	reg.RegisterBasis(registry.Basis("Списание со счёта", open_items.ForReceipt[bank_payment.BankPayment](settlementReaders{})))
	reg.RegisterBasis(registry.Basis("Предоплата из кассы", open_items.ForSupplierOrder[cash_payment.CashPayment](settlementReaders{}, supplierOrderAccess{})))
	reg.RegisterBasis(registry.Basis("Предоплата со счёта", open_items.ForSupplierOrder[bank_payment.BankPayment](settlementReaders{}, supplierOrderAccess{})))
	reg.RegisterBasis(registry.Basis("Предоплата в кассу", notPaid(open_items.ForOrder[cash_receipt.CashReceipt](settlementReaders{}))))
	reg.RegisterBasis(registry.Basis("Предоплата на счёт", notPaid(open_items.ForOrder[bank_receipt.BankReceipt](settlementReaders{}))))
	reg.RegisterBasis(registry.Basis("Возврат аванса из кассы", open_items.RefundOrder[cash_payment.CashPayment](settlementReaders{})))
	reg.RegisterBasis(registry.Basis("Возврат аванса со счёта", open_items.RefundOrder[bank_payment.BankPayment](settlementReaders{})))
	registerRoles(reg)
	registerClosing(reg, goodsIssues, orders, adjDocs.salesCorrections, adjDocs.salesReturns, &onWorkOrderClosed)
	registerRetail(reg, priceTypes, prices.Get, binsEnabled, analyticsOpts)
}

// configureAmounts completes the prices and amounts of a document's lines
// (pricing.FillAmounts) before configureVAT takes the tax from them.
func configureAmounts[T any, PT interface {
	registry.DocumentModel[T]
	PricedLines() []pricing.PricedLine
}](s *domain.BaseDocumentService[PT]) {
	fill := func(_ context.Context, doc PT) error { return pricing.FillAmounts(doc.PricedLines()) }
	s.GetHooks().OnBeforeCreate(fill)
	s.GetHooks().OnBeforeUpdate(fill)
}

// configureVAT calculates VAT of a document whose prices the user enters. It
// runs after the settlement hooks, which give the document its organization.
func configureVAT[T any, PT interface {
	registry.DocumentModel[T]
	VATTerms() vat.Terms
}](s *domain.BaseDocumentService[PT]) {
	apply := func(ctx context.Context, doc PT) error { return vat.Apply(ctx, vat_repo.Reader{}, doc.VATTerms()) }
	s.GetHooks().OnBeforeCreate(apply)
	s.GetHooks().OnBeforeUpdate(apply)
}

// configureReceiptVAT is configureVAT for a receipt, whose lines may keep the
// supplier's tax: it tells the tax the user entered from the one saved before.
func configureReceiptVAT(s *domain.BaseDocumentService[*goods_receipt.GoodsReceipt]) {
	s.GetHooks().OnBeforeCreate(func(ctx context.Context, receipt *goods_receipt.GoodsReceipt) error {
		return vat.Apply(ctx, vat_repo.Reader{}, receipt.VATTerms())
	})
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, receipt *goods_receipt.GoodsReceipt) error {
		terms := receipt.VATTerms()
		var err error
		if terms.Stored, err = vat_repo.StoredReceiptLines(ctx, receipt.GetID()); err != nil {
			return err
		}
		return vat.Apply(ctx, vat_repo.Reader{}, terms)
	})
}

// configurePriceTypeHooks calls hook with the document as it is stored, nil for
// a new one.
func configurePriceTypeHooks[T any, PT registry.DocumentModel[T]](s *domain.BaseDocumentService[PT], hook func(context.Context, PT, PT) error) {
	s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error {
		return hook(ctx, doc, nil)
	})
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error {
		stored, err := s.GetByID(ctx, doc.GetID())
		if err != nil {
			return err
		}
		return hook(ctx, doc, stored)
	})
}

type priceSettingRegistration struct {
	*registry.AutoDocument[price_setting.PriceSetting, *price_setting.PriceSetting]
}

func (priceSettingRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"price_type_id": {"price_type_id"}, "item_id": {"prices.item_id"},
		"price": {"prices.price"}, "currency_id": {"currency_id"},
	}
}

var _ registry.MovementSourceProvider = priceSettingRegistration{}

// goodsReceiptRegistration declares the fields behind the goods receipt's
// stock movements, so a field policy on the document hides them alike.
type goodsReceiptRegistration struct {
	*registry.AutoDocument[goods_receipt.GoodsReceipt, *goods_receipt.GoodsReceipt]
}

func (goodsReceiptRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"warehouse_id": {"warehouse_id"}, "item_id": {"goods.item_id"},
		"characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": {"goods.quantity"},
		"customer_order_id": {"goods.customer_order_id", "goods.placed_order_id"}, "bin_id": {"goods.bin_id"},
		"supplier_order_id": {"goods.supplier_order_id"}, "order_line": {"goods.supplier_order_line"},
		"organization_id": {"organization_id"}, "counterparty_id": {"supplier_id"}, "supplier_id": {"supplier_id"},
		"contract_id": {"contract_id"}, "currency_id": {"currency_id"},
		"amount": {"goods.amount", "goods.vat_amount", "goods.total", "total_amount", "prepayment.amount"}, "vat_amount": {"input_vat", "goods.vat_amount"}, "source_document": {},
		"kind": {"prepayment.amount"}, "settlement_document": {"prepayment.supplier_order_id"},
	}
}

var _ registry.MovementSourceProvider = goodsReceiptRegistration{}

// goodsIssueRegistration declares the fields behind the goods issue's stock
// movements, as goodsReceiptRegistration does for the receipt.
type goodsIssueRegistration struct {
	*registry.AutoDocument[goods_issue.GoodsIssue, *goods_issue.GoodsIssue]
}

func (goodsIssueRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"warehouse_id": {"warehouse_id"}, "item_id": {"goods.item_id"},
		"characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": {"goods.quantity", "goods.reserve"},
		"customer_order_id": {"customer_order_id"}, "order_line": {"goods.order_line"}, "work_order_id": {}, "work_code": {}, "bin_id": {"goods.bin_id"},
		"organization_id": {"organization_id"}, "counterparty_id": {"payer_id", "customer_id"}, "customer_id": {"customer_id"},
		"contract_id": {"contract_id"}, "currency_id": {"currency_id"}, "amount": {"goods.amount", "goods.total", "total_amount", "prepayment.amount"},
		"kind": {"prepayment.amount"}, "settlement_document": {"prepayment.customer_order_id"},
		"revenue": {"goods.amount", "goods.vat_amount", "goods.total"}, "vat_amount": {"goods.vat_amount"}, "cost": {}, "source_document": {},
	}
}

var _ registry.MovementSourceProvider = goodsIssueRegistration{}

// customerOrderRegistration declares the fields behind the customer order's
// movements; the order is its own customer_order_id.
type customerOrderRegistration struct {
	*registry.AutoDocument[customer_order.CustomerOrder, *customer_order.CustomerOrder]
}

func (customerOrderRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"warehouse_id": {"warehouse_id"}, "item_id": {"goods.item_id"},
		"characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"organization_id": {"organization_id"}, "order_line": {"goods.code"},
		"quantity": {"goods.quantity", "goods.reserve", "goods.cancelled", "goods.released"},
	}
}

var _ registry.MovementSourceProvider = customerOrderRegistration{}
