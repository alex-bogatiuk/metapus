/**
 * The trade configuration's navigation: its catalogs and documents in
 * the sidebar and the command palette, and the route icons, labels and
 * entity keys the tabs need before metadata loads.
 */
import { Award, Barcode, CalendarClock, CalendarRange, CalendarX2, Clock, Package, Replace, UserRound, UsersRound, Wallet, ArrowDownToLine, ArrowLeftRight, ArrowUpFromLine, Landmark, ArrowDownLeft, ArrowUpRight, Boxes, CalendarCheck, ClipboardCheck, ClipboardList, ClipboardPen, Forklift, ListChecks, PackageCheck, PackageMinus, PackageOpen, PackagePlus, PackageSearch, Percent, Plus, Printer, ShoppingCart, Tag, Tags, Truck, Undo2, Warehouse, Wrench } from "lucide-react"
import { registerIcons } from "@/lib/entity-icon"
import { registerRouteEntities } from "@/lib/entity-url"
import { registerNavigation, type NavigationContribution } from "@/lib/navigation"
import { registerRouteLabels } from "@/lib/tab-utils"

/**
 * The menu of the trade follows the work: a section holds the documents,
 * reports, actions and catalogs of one area. Catalogs several areas need are
 * listed in each of them.
 */
export const tradeNavigation: NavigationContribution = {
  replaces: ["Документы", "Справочники", "Отчёты"],
  processings: { section: "Администрирование", group: "Данные" },
  sections: [
    {
      section: "Продажи",
      icon: ShoppingCart,
      groups: [
        {
          label: "Документы",
          items: [
            { entityKey: "work_order", fallback: "Заказ-наряды", create: true, option: "work_orders" },
            { entityKey: "resource_booking", fallback: "Бронирования ресурсов", create: true, option: "resource_scheduling" },
            { entityKey: "customer_order", fallback: "Заказы покупателей", create: true },
            { entityKey: "goods_issue", fallback: "Расходные накладные", create: true },
          ],
        },
        {
          label: "Планирование",
          items: [
            { entityKey: "processing:work_execution", fallback: "Рабочее место исполнителя", option: "work_execution" },
            { entityKey: "processing:resource_schedule", fallback: "Расписание и бронирование", option: "resource_scheduling" },
            { entityKey: "resource", fallback: "Ресурсы", option: "resource_scheduling" },
            { entityKey: "work_schedule", fallback: "Графики смен", option: "resource_scheduling" },
            { entityKey: "qualification", fallback: "Квалификации", option: "resource_scheduling" },
            { entityKey: "schedule_shifts", fallback: "Смены графиков работы", url: "/registers/schedule_shifts", permission: "register:schedule_shifts:read", option: "resource_scheduling" },
            { entityKey: "schedule_exceptions", fallback: "Исключения графиков работы", url: "/registers/schedule_exceptions", permission: "register:schedule_exceptions:read", option: "resource_scheduling" },
            { entityKey: "resource_qualifications", fallback: "Квалификации ресурсов", url: "/registers/resource_qualifications", permission: "register:resource_qualifications:read", option: "resource_scheduling" },
          ],
        },
        {
          label: "Цены",
          items: [
            { entityKey: "price_setting", fallback: "Установки цен номенклатуры", create: true },
            { entityKey: "price_type", fallback: "Виды цен" },
            { entityKey: "price_group", fallback: "Ценовые группы" },
          ],
        },
        {
          label: "Отчёты",
          items: [
            { entityKey: "report-trade-sales", fallback: "Продажи", url: "/reports/trade-sales", permission: "report:trade-sales:read" },
            { entityKey: "report-trade-work-orders", fallback: "Реестр заказ-нарядов", url: "/reports/trade-work-orders", permission: "report:trade-work-orders:read", option: "work_orders" },
            { entityKey: "report-trade-work-output", fallback: "Выработка исполнителей", url: "/reports/trade-work-output", permission: "report:trade-work-output:read", option: "work_orders" },
            { entityKey: "report-trade-piecework", fallback: "Время и сдельные начисления", url: "/reports/trade-piecework", permission: "report:trade-piecework:read", option: "work_execution" },
            { entityKey: "report-trade-work-order-supply", fallback: "Обеспечение заказ-нарядов", url: "/reports/trade-work-order-supply", permission: "report:trade-work-order-supply:read", option: "work_orders" },
            { entityKey: "report-trade-customer-orders", fallback: "Исполнение заказов покупателей", url: "/reports/trade-customer-orders", permission: "report:trade-customer-orders:read" },
            { entityKey: "report-trade-customer-demand", fallback: "Обеспечение заказов покупателей", url: "/reports/trade-customer-demand", permission: "report:trade-customer-demand:read" },
          ],
        },
        {
          label: "Справочники",
          items: [
            { entityKey: "counterparty", fallback: "Контрагенты" },
            { entityKey: "contract", fallback: "Договоры" },
            { entityKey: "item", fallback: "Номенклатура" },
            { entityKey: "employee", fallback: "Сотрудники", option: "work_orders" },
            { entityKey: "crew", fallback: "Бригады", option: "work_orders" },
            { entityKey: "work_order_state", fallback: "Состояния заказ-нарядов", option: "work_orders" },
            { entityKey: "customer_order_state", fallback: "Состояния заказов покупателей" },
          ],
        },
      ],
    },
    {
      section: "Закупки и склад",
      icon: Warehouse,
      groups: [
        {
          label: "Документы",
          items: [
            { entityKey: "supplier_prices", fallback: "Закупочные цены", url: "/registers/supplier_prices", permission: "register:supplier_prices:read" },
            { entityKey: "supplier_order", fallback: "Заказы поставщикам", create: true },
            { entityKey: "goods_receipt", fallback: "Приходные накладные", create: true },
            { entityKey: "goods_issue", fallback: "Расходные накладные", create: true },
          ],
        },
        {
          label: "Внутри склада",
          items: [
            { entityKey: "stock_transfer", fallback: "Перемещения товаров", create: true },
            { entityKey: "bin_transfer", fallback: "Перемещения по ячейкам", create: true },
            { entityKey: "workshop_issue", fallback: "Выдачи в цех", create: true, option: "workshop_stock" },
            { entityKey: "workshop_return", fallback: "Возвраты из цеха", create: true, option: "workshop_stock" },
            { entityKey: "stock_count", fallback: "Инвентаризации", create: true },
            { entityKey: "stock_write_off", fallback: "Списания товаров", create: true },
            { entityKey: "stock_surplus", fallback: "Оприходования товаров", create: true },
          ],
        },
        {
          label: "Отчёты",
          items: [
            { entityKey: "report-trade-customer-demand", fallback: "Обеспечение заказов покупателей", url: "/reports/trade-customer-demand", permission: "report:trade-customer-demand:read" },
            { entityKey: "report-trade-work-order-supply", fallback: "Обеспечение заказ-нарядов", url: "/reports/trade-work-order-supply", permission: "report:trade-work-order-supply:read", option: "work_orders" },
            { entityKey: "report-trade-supplier-orders", fallback: "Исполнение заказов поставщикам", url: "/reports/trade-supplier-orders", permission: "report:trade-supplier-orders:read" },
            { entityKey: "report-trade-stock-balances", fallback: "Остатки и обороты запасов", url: "/reports/trade-stock-balances", permission: "report:trade-stock-balances:read" },
            { entityKey: "report-trade-bin-stock", fallback: "Запасы в ячейках", url: "/reports/trade-bin-stock", permission: "report:trade-bin-stock:read", option: "storage_bins" },
            { entityKey: "report-trade-work-in-progress", fallback: "Детали в цехе", url: "/reports/trade-work-in-progress", permission: "report:trade-work-in-progress:read", option: "workshop_stock" },
            { entityKey: "report-trade-stock-operations", fallback: "Складские операции", url: "/reports/trade-stock-operations", permission: "report:trade-stock-operations:read" },
          ],
        },
        {
          label: "Действия",
          items: [
            { entityKey: "processing:work_order_supply", fallback: "Наличие по заказ-наряду", option: "work_orders" },
            { entityKey: "processing:print_labels", fallback: "Печать ценников и этикеток" },
          ],
        },
        {
          label: "Справочники",
          items: [
            { entityKey: "item", fallback: "Номенклатура" },
            { entityKey: "item_barcode", fallback: "Штрихкоды" },
            { entityKey: "item_package", fallback: "Упаковки" },
            { entityKey: "analog_group", fallback: "Группы аналогов" },
            { entityKey: "counterparty", fallback: "Контрагенты" },
            { entityKey: "contract", fallback: "Договоры" },
            { entityKey: "warehouse", fallback: "Склады" },
            { entityKey: "storage_bin", fallback: "Складские ячейки" },
          ],
        },
      ],
    },
    {
      section: "Деньги",
      icon: Wallet,
      groups: [
        {
          label: "Касса",
          items: [
            { entityKey: "cash_receipt", fallback: "Приходные кассовые ордера", create: true },
            { entityKey: "cash_payment", fallback: "Расходные кассовые ордера", create: true },
            { entityKey: "cash_desk", fallback: "Кассы" },
          ],
        },
        {
          label: "Банк",
          items: [
            { entityKey: "bank_receipt", fallback: "Поступления на счёт", create: true },
            { entityKey: "bank_payment", fallback: "Списания со счёта", create: true },
            { entityKey: "bank_account", fallback: "Банковские счета" },
          ],
        },
        {
          label: "Расчёты",
          items: [
            { entityKey: "report-trade-customer-settlements", fallback: "Расчёты с покупателями", url: "/reports/trade-customer-settlements", permission: "report:trade-customer-settlements:read" },
            { entityKey: "report-trade-supplier-settlements", fallback: "Расчёты с поставщиками", url: "/reports/trade-supplier-settlements", permission: "report:trade-supplier-settlements:read" },
            { entityKey: "counterparty", fallback: "Контрагенты" },
            { entityKey: "contract", fallback: "Договоры" },
          ],
        },
      ],
    },
    {
      section: "Учёт",
      icon: CalendarCheck,
      groups: [
        { label: "Закрытие периода", items: [{ entityKey: "month_closing", fallback: "Закрытия месяца", create: true }] },
        {
          label: "Отчёты",
          items: [
            { entityKey: "report-trade-workshop-cost", fallback: "Стоимость деталей в цехе", url: "/reports/trade-workshop-cost", permission: "report:trade-workshop-cost:read", option: "workshop_stock" },
            { entityKey: "report-trade-workshop-reconciliation", fallback: "Сверка цеха с продажами", url: "/reports/trade-workshop-reconciliation", permission: "report:trade-workshop-reconciliation:read", option: "workshop_stock" },
          ],
        },
        {
          label: "Справочники",
          items: [
            { entityKey: "organization", fallback: "Организации" },
            { entityKey: "vat_rate", fallback: "Ставки НДС" },
          ],
        },
        {
          label: "Валюты",
          items: [
            { entityKey: "currency", fallback: "Валюты" },
            { entityKey: "exchange-rate", fallback: "Курсы валют", url: "/finance/exchange-rates", permission: "register:exchange_rate:read" },
            { entityKey: "rate_source", fallback: "Источники курсов" },
          ],
        },
      ],
    },
    {
      section: "Администрирование",
      groups: [
        {
          label: "Настройка",
          items: [
            { entityKey: "integration_account", fallback: "Аккаунты интеграций" },
            { entityKey: "integration_pool", fallback: "Пулы аккаунтов" },
          ],
        },
        { label: "Данные", after: "Настройка", items: [] },
      ],
    },
  ],
  commands: [
    { id: "nav:bank-payments", label: "Списания со счёта", url: "/documents/bank-payments", keywords: "списания со счёта bank payment", section: "navigate" },
    { id: "nav:bank-receipts", label: "Поступления на счёт", url: "/documents/bank-receipts", keywords: "поступления на счёт bank receipt", section: "navigate" },
    { id: "nav:bank-accounts", label: "Банковские счета", url: "/catalogs/bank-accounts", keywords: "банковские счета bank account", section: "navigate" },
    { id: "nav:cash-payments", label: "Расходные кассовые ордера", url: "/documents/cash-payments", keywords: "расходные кассовые ордера cash payment", section: "navigate" },
    { id: "nav:cash-receipts", label: "Приходные кассовые ордера", url: "/documents/cash-receipts", keywords: "приходные кассовые ордера cash receipt", section: "navigate" },
    { id: "nav:cash-desks", label: "Кассы", url: "/catalogs/cash-desks", keywords: "кассы cash desk", section: "navigate" },
    { id: "nav:items", label: "Номенклатура", url: "/catalogs/items", keywords: "номенклатура запчасти артикул товары items", section: "navigate" },
    { id: "nav:item-barcodes", label: "Штрихкоды", url: "/catalogs/item-barcodes", keywords: "штрихкоды товаров ean barcode", section: "navigate" },
    { id: "nav:item-packages", label: "Упаковки", url: "/catalogs/item-packages", keywords: "упаковки коробка кратность единицы packages", section: "navigate" },
    { id: "nav:analog-groups", label: "Группы аналогов", url: "/catalogs/analog-groups", keywords: "аналоги замена взаимозаменяемые товары analogs", section: "navigate" },
    { id: "nav:price-groups", label: "Ценовые группы", url: "/catalogs/price-groups", keywords: "ценовые группы товаров price groups", section: "navigate" },
    { id: "nav:warehouses", label: "Склады", url: "/catalogs/warehouses", keywords: "склады склад warehouses", section: "navigate" },
    { id: "nav:storage-bins", label: "Складские ячейки", url: "/catalogs/storage-bins", keywords: "складские ячейки полка стеллаж адресное хранение storage bins", section: "navigate" },
    { id: "nav:customer-order-states", label: "Состояния заказов покупателей", url: "/catalogs/customer-order-states", keywords: "состояния статусы заказов покупателей order states", section: "navigate" },
    { id: "nav:price-types", label: "Виды цен", url: "/catalogs/price-types", keywords: "виды цен прайс розница опт price types", section: "navigate" },
    { id: "nav:vat-rates", label: "Ставки НДС", url: "/catalogs/vat-rates", keywords: "ставки ндс налог процент vat rates", section: "navigate" },
    { id: "nav:supplier-prices", label: "Закупочные цены", url: "/registers/supplier_prices", keywords: "поставщик цены закупки", section: "navigate", permission: "register:supplier_prices:read" },
    { id: "nav:supplier-orders", label: "Заказы поставщикам", url: "/documents/supplier-orders", keywords: "заказ поставщику закупка потребность под заказ supplier order purchase", section: "navigate" },
    { id: "create:supplier-order", label: "Создать заказ поставщику", url: "/documents/supplier-orders/new", icon: Plus, keywords: "создать заказ поставщику закупка потребность", section: "create" },
    { id: "nav:goods-receipts", label: "Приходные накладные", url: "/documents/goods-receipts", keywords: "приходная накладная поступление поставщик goods receipt", section: "navigate" },
    { id: "nav:work-orders", label: "Заказ-наряды", url: "/documents/work-orders", keywords: "работы услуги заказ наряд", section: "navigate", option: "work_orders" },
    { id: "create:work-order", label: "Создать заказ-наряд", url: "/documents/work-orders/new", icon: Plus, keywords: "работы услуги заказ наряд", section: "create", option: "work_orders" },
    { id: "nav:work-execution", label: "Рабочее место исполнителя", url: "/processings/work_execution", keywords: "механик работа время простой", section: "navigate", option: "work_execution", permission: "processing:work_execution:run" },
    { id: "nav:resource-schedule", label: "Расписание и бронирование ресурсов", url: "/processings/resource_schedule", keywords: "расписание запись загрузка ресурсы слоты смены бронирование schedule", section: "navigate", option: "resource_scheduling" },
    { id: "nav:resource-bookings", label: "Бронирования ресурсов", url: "/documents/resource-bookings", keywords: "бронирование запись ресурс слот booking", section: "navigate", option: "resource_scheduling" },
    { id: "create:resource-booking", label: "Создать бронирование ресурсов", url: "/documents/resource-bookings/new", icon: Plus, keywords: "создать бронирование запись ресурс", section: "create", option: "resource_scheduling" },
    { id: "nav:resources", label: "Ресурсы", url: "/catalogs/resources", keywords: "ресурсы посты сотрудники оборудование capacity", section: "navigate", option: "resource_scheduling" },
    { id: "nav:work-schedules", label: "Графики смен", url: "/catalogs/work-schedules", keywords: "графики смен цикл часовой пояс schedule", section: "navigate", option: "resource_scheduling" },
    { id: "nav:qualifications", label: "Квалификации", url: "/catalogs/qualifications", keywords: "квалификации навыки допуски специализации qualification", section: "navigate", option: "resource_scheduling" },
    { id: "nav:customer-orders", label: "Заказы покупателей", url: "/documents/customer-orders", keywords: "заказ покупателя резерв под заказ клиент customer order", section: "navigate" },
    { id: "create:customer-order", label: "Создать заказ покупателя", url: "/documents/customer-orders/new", icon: Plus, keywords: "создать заказ покупателя резерв", section: "create" },
    { id: "nav:price-settings", label: "Установки цен номенклатуры", url: "/documents/price-settings", keywords: "установка цен прайс цены продажи price", section: "navigate" },
    { id: "nav:goods-issues", label: "Расходные накладные", url: "/documents/goods-issues", keywords: "расходная накладная продажа отгрузка покупатель goods issue", section: "navigate" },
    { id: "create:goods-issue", label: "Создать расходную накладную", url: "/documents/goods-issues/new", icon: Plus, keywords: "создать расходная накладная продажа отгрузка", section: "create" },
    { id: "nav:bin-transfers", label: "Перемещения по ячейкам", url: "/documents/bin-transfers", keywords: "перемещение по ячейкам раскладка размещение товара bin transfer", section: "navigate" },
    { id: "create:bin-transfer", label: "Создать перемещение по ячейкам", url: "/documents/bin-transfers/new", icon: Plus, keywords: "создать перемещение по ячейкам разложить товар", section: "create" },
    { id: "nav:stock-transfers", label: "Перемещения товаров", url: "/documents/stock-transfers", keywords: "перемещение товаров между складами stock transfer", section: "navigate" },
    { id: "create:stock-transfer", label: "Создать перемещение товаров", url: "/documents/stock-transfers/new", icon: Plus, keywords: "создать перемещение товаров на другой склад", section: "create" },
    { id: "nav:workshop-issues", label: "Выдачи в цех", url: "/documents/workshop-issues", keywords: "выдача в цех детали запчасти материалы наряд ремонт workshop issue", section: "navigate", option: "workshop_stock" },
    { id: "create:workshop-issue", label: "Создать выдачу в цех", url: "/documents/workshop-issues/new", icon: Plus, keywords: "выдать детали запчасти в цех по наряду", section: "create", option: "workshop_stock" },
    { id: "nav:workshop-returns", label: "Возвраты из цеха", url: "/documents/workshop-returns", keywords: "возврат из цеха на склад детали наряд workshop return", section: "navigate", option: "workshop_stock" },
    { id: "create:workshop-return", label: "Создать возврат из цеха", url: "/documents/workshop-returns/new", icon: Plus, keywords: "вернуть детали из цеха на склад", section: "create", option: "workshop_stock" },
    { id: "nav:stock-counts", label: "Инвентаризации", url: "/documents/stock-counts", keywords: "инвентаризация пересчёт сверка остатков склада stock count", section: "navigate" },
    { id: "create:stock-count", label: "Создать инвентаризацию", url: "/documents/stock-counts/new", icon: Plus, keywords: "создать инвентаризацию пересчитать товар", section: "create" },
    { id: "nav:stock-write-offs", label: "Списания товаров", url: "/documents/stock-write-offs", keywords: "списание товаров недостача порча бой write off", section: "navigate" },
    { id: "create:stock-write-off", label: "Создать списание товаров", url: "/documents/stock-write-offs/new", icon: Plus, keywords: "создать списание товаров недостача порча", section: "create" },
    { id: "nav:stock-surpluses", label: "Оприходования товаров", url: "/documents/stock-surpluses", keywords: "оприходование товаров излишки surplus", section: "navigate" },
    { id: "create:stock-surplus", label: "Создать оприходование товаров", url: "/documents/stock-surpluses/new", icon: Plus, keywords: "создать оприходование товаров излишки", section: "create" },
    { id: "nav:month-closings", label: "Закрытия месяца", url: "/documents/month-closings", keywords: "закрытие месяца себестоимость средняя валовая прибыль month closing cost", section: "navigate" },
    { id: "report:trade-stock-balances", label: "Остатки и обороты запасов", url: "/reports/trade-stock-balances", keywords: "остатки обороты запасы склад ведомость stock balances", section: "report", permission: "report:trade-stock-balances:read" },
    { id: "report:trade-bin-stock", label: "Запасы в ячейках", url: "/reports/trade-bin-stock", keywords: "запасы ячейки остатки полки где лежит bin stock", section: "report", permission: "report:trade-bin-stock:read", option: "storage_bins" },
    { id: "report:trade-work-in-progress", label: "Детали в цехе", url: "/reports/trade-work-in-progress", keywords: "детали в цехе незавершённое производство нзп выдано возвращено остаток наряд work in progress", section: "report", permission: "report:trade-work-in-progress:read", option: "workshop_stock" },
    { id: "report:trade-workshop-cost", label: "Стоимость деталей в цехе", url: "/reports/trade-workshop-cost", keywords: "стоимость себестоимость детали в цехе незавершённое производство нзп остаток наряд work in progress cost", section: "report", permission: "report:trade-workshop-cost:read", option: "workshop_stock" },
    { id: "report:trade-workshop-reconciliation", label: "Сверка цеха с продажами", url: "/reports/trade-workshop-reconciliation", keywords: "сверка цех нзп продажи себестоимость закрытие месяца расхождение наряд reconciliation", section: "report", permission: "report:trade-workshop-reconciliation:read", option: "workshop_stock" },
    { id: "report:trade-stock-operations", label: "Складские операции", url: "/reports/trade-stock-operations", keywords: "складские операции перемещения списания оприходования себестоимость потери stock operations", section: "report", permission: "report:trade-stock-operations:read" },
    { id: "report:trade-sales", label: "Продажи", url: "/reports/trade-sales", keywords: "продажи выручка себестоимость sales", section: "report", permission: "report:trade-sales:read" },
    { id: "report:trade-work-orders", label: "Реестр заказ-нарядов", url: "/reports/trade-work-orders", keywords: "наряды оплата аванс долг", section: "report", permission: "report:trade-work-orders:read", option: "work_orders" },
    { id: "report:trade-work-output", label: "Выработка исполнителей", url: "/reports/trade-work-output", keywords: "работы нормо-часы выработка исполнители", section: "report", permission: "report:trade-work-output:read", option: "work_orders" },
    { id: "report:trade-piecework", label: "Время и сдельные начисления", url: "/reports/trade-piecework", keywords: "работы нормо-часы выработка исполнители", section: "report", permission: "report:trade-piecework:read", option: "work_execution" },
    { id: "report:trade-work-order-supply", label: "Обеспечение заказ-нарядов", url: "/reports/trade-work-order-supply", keywords: "обеспечение наряды ремонт запчасти детали материалы не хватает резерв едет work order supply", section: "report", permission: "report:trade-work-order-supply:read", option: "work_orders" },
    { id: "report:trade-customer-settlements", label: "Расчёты с покупателями", url: "/reports/trade-customer-settlements", keywords: "расчёты покупатели долг задолженность дебиторка settlements", section: "report", permission: "report:trade-customer-settlements:read" },
    { id: "report:trade-supplier-settlements", label: "Расчёты с поставщиками", url: "/reports/trade-supplier-settlements", keywords: "расчёты поставщики долг задолженность кредиторка settlements", section: "report", permission: "report:trade-supplier-settlements:read" },
    { id: "report:trade-customer-orders", label: "Исполнение заказов покупателей", url: "/reports/trade-customer-orders", keywords: "исполнение заказы покупателей отгрузка осталось отгрузить строки customer orders fulfilment", section: "report", permission: "report:trade-customer-orders:read" },
    { id: "report:trade-supplier-orders", label: "Исполнение заказов поставщикам", url: "/reports/trade-supplier-orders", keywords: "исполнение заказы поставщикам что едет ещё не поступило осталось получить supplier orders fulfilment", section: "report", permission: "report:trade-supplier-orders:read" },
    { id: "report:trade-customer-demand", label: "Обеспечение заказов покупателей", url: "/reports/trade-customer-demand", keywords: "обеспечение заказы покупателей потребность не хватает дефицит закупить резерв едет customer demand supply", section: "report", permission: "report:trade-customer-demand:read" },
    { id: "create:goods-receipt", label: "Создать приходную накладную", url: "/documents/goods-receipts/new", icon: Plus, keywords: "создать приходная накладная поступление", section: "create" },
  ],
}

export function registerTradeNavigation(): void {
  registerIcons({ entities: { cash_desk: Wallet, cash_receipt: ArrowDownToLine, cash_payment: ArrowUpFromLine, bank_account: Landmark, bank_receipt: ArrowDownLeft, bank_payment: ArrowUpRight, item: Wrench, warehouse: Warehouse, storage_bin: Boxes, goods_receipt: PackageOpen, goods_issue: PackageCheck, bin_transfer: ArrowLeftRight, stock_transfer: Truck, stock_count: ClipboardCheck, stock_write_off: PackageMinus, stock_surplus: PackagePlus, workshop_issue: Forklift, workshop_return: Undo2, employee: UserRound, crew: UsersRound, work_order: ClipboardPen, work_order_state: ListChecks, customer_order: ClipboardList, supplier_prices: Tags, supplier_order: ClipboardPen, customer_order_state: ListChecks, price_type: Tag, price_group: Tags, analog_group: Replace, item_package: Package, item_barcode: Barcode, vat_rate: Percent, price_setting: Tags, month_closing: CalendarCheck, qualification: Award, work_schedule: CalendarRange, resource: UsersRound, resource_booking: CalendarClock, schedule_shifts: Clock, schedule_exceptions: CalendarX2, resource_qualifications: Award, "processing:print_labels": Printer, "processing:work_order_supply": PackageSearch, "processing:work_execution": Clock, "processing:resource_schedule": CalendarClock }, pages: { "/processings/print_labels": Printer, "/processings/work_order_supply": PackageSearch, "/processings/work_execution": Clock, "/processings/resource_schedule": CalendarClock } })

  registerRouteEntities({ "cash-desks": "cash_desk", "cash-receipts": "cash_receipt", "cash-payments": "cash_payment", "bank-accounts": "bank_account", "bank-receipts": "bank_receipt", "bank-payments": "bank_payment", items: "item", warehouses: "warehouse", "storage-bins": "storage_bin", "goods-receipts": "goods_receipt", "goods-issues": "goods_issue", "bin-transfers": "bin_transfer", "stock-transfers": "stock_transfer", "stock-counts": "stock_count", "stock-write-offs": "stock_write_off", "stock-surpluses": "stock_surplus", "workshop-issues": "workshop_issue", "workshop-returns": "workshop_return", employees: "employee", crews: "crew", "work-order-states": "work_order_state", "work-orders": "work_order", "customer-orders": "customer_order", "supplier-orders": "supplier_order", "customer-order-states": "customer_order_state", "price-types": "price_type", "price-groups": "price_group", "analog-groups": "analog_group", "item-packages": "item_package", "item-barcodes": "item_barcode", "vat-rates": "vat_rate", "price-settings": "price_setting", "month-closings": "month_closing", qualifications: "qualification", "work-schedules": "work_schedule", resources: "resource", "resource-bookings": "resource_booking" })

  registerRouteLabels({
    entities: {
      "cash-desks": "Кассы",
      "cash-desk": "Кассы",
      "cash-receipts": "Приходные кассовые ордера",
      "cash-receipt": "Приходные кассовые ордера",
      "cash-payments": "Расходные кассовые ордера",
      "cash-payment": "Расходные кассовые ордера",
      "bank-accounts": "Банковские счета",
      "bank-account": "Банковские счета",
      "bank-receipts": "Поступления на счёт",
      "bank-receipt": "Поступления на счёт",
      "bank-payments": "Списания со счёта",
      "bank-payment": "Списания со счёта",
      items: "Номенклатура",
      item: "Номенклатура",
      warehouses: "Склады",
      warehouse: "Склады",
      "goods-receipts": "Приходные накладные",
      "goods-receipt": "Приходные накладные",
      "goods-issues": "Расходные накладные",
      "goods-issue": "Расходные накладные",
      "storage-bins": "Складские ячейки",
      "storage-bin": "Складские ячейки",
      "bin-transfers": "Перемещения по ячейкам",
      "bin-transfer": "Перемещения по ячейкам",
      "stock-transfers": "Перемещения товаров",
      "stock-transfer": "Перемещения товаров",
      "stock-counts": "Инвентаризации",
      "stock-count": "Инвентаризации",
      "stock-write-offs": "Списания товаров",
      "stock-write-off": "Списания товаров",
      "stock-surpluses": "Оприходования товаров",
      "stock-surplus": "Оприходования товаров",
      "workshop-issues": "Выдачи в цех",
      "workshop-returns": "Возвраты из цеха",
      employees: "Сотрудники",
      crews: "Бригады",
      "work-order-states": "Состояния заказ-нарядов",
      "work-orders": "Заказ-наряды",
      "work-order": "Заказ-наряды",
      "customer-orders": "Заказы покупателей",
      "customer-order": "Заказы покупателей",
      supplier_prices: "Закупочные цены",
      "supplier-orders": "Заказы поставщикам",
      "supplier-order": "Заказы поставщикам",
      "customer-order-states": "Состояния заказов покупателей",
      "price-types": "Виды цен",
      "price-groups": "Ценовые группы",
      "analog-groups": "Группы аналогов",
      "item-packages": "Упаковки",
      "item-barcodes": "Штрихкоды",
      "vat-rates": "Ставки НДС",
      "price-settings": "Установки цен номенклатуры",
      "price-setting": "Установки цен номенклатуры",
      "month-closings": "Закрытия месяца",
      "month-closing": "Закрытия месяца",
      qualifications: "Квалификации",
      qualification: "Квалификации",
      "work-schedules": "Графики смен",
      "work-schedule": "Графики смен",
      resources: "Ресурсы",
      resource: "Ресурсы",
      "resource-bookings": "Бронирования ресурсов",
      "resource-booking": "Бронирования ресурсов",
      schedule_shifts: "Смены графиков работы",
      schedule_exceptions: "Исключения графиков работы",
      resource_qualifications: "Квалификации ресурсов",
    },
  })

  registerNavigation(tradeNavigation)
}
