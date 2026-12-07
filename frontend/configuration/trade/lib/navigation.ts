/**
 * The trade configuration's navigation: its catalogs and documents in
 * the sidebar and the command palette, and the route icons, labels and
 * entity keys the tabs need before metadata loads.
 */
import { CalendarCheck, ClipboardList, ListChecks, PackageCheck, PackageOpen, Plus, Tag, Tags, Warehouse, Wrench } from "lucide-react"
import { registerIcons } from "@/lib/entity-icon"
import { registerRouteEntities } from "@/lib/entity-url"
import { registerNavigation } from "@/lib/navigation"
import { registerRouteLabels } from "@/lib/tab-utils"

export function registerTradeNavigation(): void {
  registerIcons({ entities: { item: Wrench, warehouse: Warehouse, goods_receipt: PackageOpen, goods_issue: PackageCheck, customer_order: ClipboardList, customer_order_state: ListChecks, price_type: Tag, price_setting: Tags, month_closing: CalendarCheck } })

  registerRouteEntities({ items: "item", warehouses: "warehouse", "goods-receipts": "goods_receipt", "goods-issues": "goods_issue", "customer-orders": "customer_order", "customer-order-states": "customer_order_state", "price-types": "price_type", "price-settings": "price_setting", "month-closings": "month_closing" })

  registerRouteLabels({
    entities: {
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
      "price-settings": "Установки цен номенклатуры",
      "price-setting": "Установки цен номенклатуры",
      "month-closings": "Закрытия месяца",
      "month-closing": "Закрытия месяца",
    },
  })

  registerNavigation({
    sections: [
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
            ],
          },
        ],
      },
    ],
    commands: [
      { id: "nav:items", label: "Номенклатура", url: "/catalogs/items", keywords: "номенклатура запчасти артикул товары items", section: "navigate" },
      { id: "nav:warehouses", label: "Склады", url: "/catalogs/warehouses", keywords: "склады склад warehouses", section: "navigate" },
      { id: "nav:customer-order-states", label: "Состояния заказов покупателей", url: "/catalogs/customer-order-states", keywords: "состояния статусы заказов покупателей order states", section: "navigate" },
      { id: "nav:price-types", label: "Виды цен", url: "/catalogs/price-types", keywords: "виды цен прайс розница опт price types", section: "navigate" },
      { id: "nav:goods-receipts", label: "Приходные накладные", url: "/documents/goods-receipts", keywords: "приходная накладная поступление поставщик goods receipt", section: "navigate" },
      { id: "nav:customer-orders", label: "Заказы покупателей", url: "/documents/customer-orders", keywords: "заказ покупателя резерв под заказ клиент customer order", section: "navigate" },
      { id: "create:customer-order", label: "Создать заказ покупателя", url: "/documents/customer-orders/new", icon: Plus, keywords: "создать заказ покупателя резерв", section: "create" },
      { id: "nav:price-settings", label: "Установки цен номенклатуры", url: "/documents/price-settings", keywords: "установка цен прайс цены продажи price", section: "navigate" },
      { id: "nav:goods-issues", label: "Расходные накладные", url: "/documents/goods-issues", keywords: "расходная накладная продажа отгрузка покупатель goods issue", section: "navigate" },
      { id: "create:goods-issue", label: "Создать расходную накладную", url: "/documents/goods-issues/new", icon: Plus, keywords: "создать расходная накладная продажа отгрузка", section: "create" },
      { id: "nav:month-closings", label: "Закрытия месяца", url: "/documents/month-closings", keywords: "закрытие месяца себестоимость средняя валовая прибыль month closing cost", section: "navigate" },
      { id: "create:goods-receipt", label: "Создать приходную накладную", url: "/documents/goods-receipts/new", icon: Plus, keywords: "создать приходная накладная поступление", section: "create" },
    ],
  })
}
