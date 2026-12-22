/**
 * The trade configuration's navigation: its catalogs and documents in
 * the sidebar and the command palette, and the route icons, labels and
 * entity keys the tabs need before metadata loads.
 */
import { Wallet, ArrowDownToLine, ArrowUpFromLine, Landmark, ArrowDownLeft, ArrowUpRight, CalendarCheck, ClipboardList, ListChecks, PackageCheck, PackageOpen, Percent, Plus, Tag, Tags, Warehouse, Wrench } from "lucide-react"
import { registerIcons } from "@/lib/entity-icon"
import { registerRouteEntities } from "@/lib/entity-url"
import { registerNavigation } from "@/lib/navigation"
import { registerRouteLabels } from "@/lib/tab-utils"

export function registerTradeNavigation(): void {
  registerIcons({ entities: { cash_desk: Wallet, cash_receipt: ArrowDownToLine, cash_payment: ArrowUpFromLine, bank_account: Landmark, bank_receipt: ArrowDownLeft, bank_payment: ArrowUpRight, item: Wrench, warehouse: Warehouse, goods_receipt: PackageOpen, goods_issue: PackageCheck, customer_order: ClipboardList, customer_order_state: ListChecks, price_type: Tag, vat_rate: Percent, price_setting: Tags, month_closing: CalendarCheck } })

  registerRouteEntities({ "cash-desks": "cash_desk", "cash-receipts": "cash_receipt", "cash-payments": "cash_payment", "bank-accounts": "bank_account", "bank-receipts": "bank_receipt", "bank-payments": "bank_payment", items: "item", warehouses: "warehouse", "goods-receipts": "goods_receipt", "goods-issues": "goods_issue", "customer-orders": "customer_order", "customer-order-states": "customer_order_state", "price-types": "price_type", "vat-rates": "vat_rate", "price-settings": "price_setting", "month-closings": "month_closing" })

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
      "customer-orders": "Заказы покупателей",
      "customer-order": "Заказы покупателей",
      "customer-order-states": "Состояния заказов покупателей",
      "price-types": "Виды цен",
      "vat-rates": "Ставки НДС",
      "price-settings": "Установки цен номенклатуры",
      "price-setting": "Установки цен номенклатуры",
      "month-closings": "Закрытия месяца",
      "month-closing": "Закрытия месяца",
    },
  })

  registerNavigation({
    sections: [
      {
        section: "Деньги",
        groups: [
          {
            label: "Касса и банк",
            items: [
              { entityKey: "cash_desk", fallback: "Кассы" },
              { entityKey: "cash_receipt", fallback: "Приходные кассовые ордера" },
              { entityKey: "cash_payment", fallback: "Расходные кассовые ордера" },
              { entityKey: "bank_account", fallback: "Банковские счета" },
              { entityKey: "bank_receipt", fallback: "Поступления на счёт" },
              { entityKey: "bank_payment", fallback: "Списания со счёта" },
            ],
          },
        ],
      },
      {
        section: "Документы",
        groups: [
          {
            label: "Склад и закупки",
            items: [{ entityKey: "goods_receipt", fallback: "Приходные накладные" }],
          },
          {
            label: "Продажи",
            items: [
              { entityKey: "customer_order", fallback: "Заказы покупателей" },
              { entityKey: "goods_issue", fallback: "Расходные накладные" },
              { entityKey: "price_setting", fallback: "Установки цен номенклатуры" },
            ],
          },
          {
            label: "Закрытие периода",
            items: [{ entityKey: "month_closing", fallback: "Закрытия месяца" }],
          },
        ],
      },
      {
        section: "Отчёты",
        groups: [
          {
            label: "Склад, продажи и расчёты",
            items: [
              { entityKey: "report-trade-stock-balances", fallback: "Остатки и обороты запасов", url: "/reports/trade-stock-balances", permission: "report:trade-stock-balances:read" },
              { entityKey: "report-trade-sales", fallback: "Продажи", url: "/reports/trade-sales", permission: "report:trade-sales:read" },
              { entityKey: "report-trade-customer-settlements", fallback: "Расчёты с покупателями", url: "/reports/trade-customer-settlements", permission: "report:trade-customer-settlements:read" },
              { entityKey: "report-trade-customer-orders", fallback: "Исполнение заказов покупателей", url: "/reports/trade-customer-orders", permission: "report:trade-customer-orders:read" },
            ],
          },
        ],
      },
      {
        section: "Справочники",
        groups: [
          {
            label: "Товары и склады",
            prepend: true,
            items: [
              { entityKey: "item", fallback: "Номенклатура" },
              { entityKey: "warehouse", fallback: "Склады" },
              { entityKey: "customer_order_state", fallback: "Состояния заказов покупателей" },
              { entityKey: "price_type", fallback: "Виды цен" },
              { entityKey: "vat_rate", fallback: "Ставки НДС" },
            ],
          },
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
      { id: "nav:warehouses", label: "Склады", url: "/catalogs/warehouses", keywords: "склады склад warehouses", section: "navigate" },
      { id: "nav:customer-order-states", label: "Состояния заказов покупателей", url: "/catalogs/customer-order-states", keywords: "состояния статусы заказов покупателей order states", section: "navigate" },
      { id: "nav:price-types", label: "Виды цен", url: "/catalogs/price-types", keywords: "виды цен прайс розница опт price types", section: "navigate" },
      { id: "nav:vat-rates", label: "Ставки НДС", url: "/catalogs/vat-rates", keywords: "ставки ндс налог процент vat rates", section: "navigate" },
      { id: "nav:goods-receipts", label: "Приходные накладные", url: "/documents/goods-receipts", keywords: "приходная накладная поступление поставщик goods receipt", section: "navigate" },
      { id: "nav:customer-orders", label: "Заказы покупателей", url: "/documents/customer-orders", keywords: "заказ покупателя резерв под заказ клиент customer order", section: "navigate" },
      { id: "create:customer-order", label: "Создать заказ покупателя", url: "/documents/customer-orders/new", icon: Plus, keywords: "создать заказ покупателя резерв", section: "create" },
      { id: "nav:price-settings", label: "Установки цен номенклатуры", url: "/documents/price-settings", keywords: "установка цен прайс цены продажи price", section: "navigate" },
      { id: "nav:goods-issues", label: "Расходные накладные", url: "/documents/goods-issues", keywords: "расходная накладная продажа отгрузка покупатель goods issue", section: "navigate" },
      { id: "create:goods-issue", label: "Создать расходную накладную", url: "/documents/goods-issues/new", icon: Plus, keywords: "создать расходная накладная продажа отгрузка", section: "create" },
      { id: "nav:month-closings", label: "Закрытия месяца", url: "/documents/month-closings", keywords: "закрытие месяца себестоимость средняя валовая прибыль month closing cost", section: "navigate" },
      { id: "report:trade-stock-balances", label: "Остатки и обороты запасов", url: "/reports/trade-stock-balances", keywords: "остатки обороты запасы склад ведомость stock balances", section: "report", permission: "report:trade-stock-balances:read" },
      { id: "report:trade-sales", label: "Продажи", url: "/reports/trade-sales", keywords: "продажи выручка себестоимость sales", section: "report", permission: "report:trade-sales:read" },
      { id: "report:trade-customer-settlements", label: "Расчёты с покупателями", url: "/reports/trade-customer-settlements", keywords: "расчёты покупатели долг задолженность дебиторка settlements", section: "report", permission: "report:trade-customer-settlements:read" },
      { id: "report:trade-customer-orders", label: "Исполнение заказов покупателей", url: "/reports/trade-customer-orders", keywords: "исполнение заказы покупателей отгрузка осталось отгрузить строки customer orders fulfilment", section: "report", permission: "report:trade-customer-orders:read" },
      { id: "create:goods-receipt", label: "Создать приходную накладную", url: "/documents/goods-receipts/new", icon: Plus, keywords: "создать приходная накладная поступление", section: "create" },
    ],
  })
}
