/**
 * Dashboard widgets of the base configuration «Торговля и сервис» (trade):
 * customer orders KPI, sales revenue KPI, customer receivables KPI, stock
 * balances KPI, and recent customer orders list.
 */
import { lazy } from "react"
import { ClipboardList, ListOrdered } from "lucide-react"
import { registerWidget } from "@/lib/widget-registry"
import { registerDefaultDashboard } from "@/lib/dashboard-layout"
import { registerStatusColors } from "@/lib/status-colors"
import type { WidgetConfigEditorProps, WidgetPlacement, WidgetSize } from "@/types/dashboard"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import {
  TRADE_ORDER_SCOPE_LABELS,
  tradeOrdersConfigSchema,
  tradeRecentOrdersConfigSchema,
  type TradeOrdersConfig,
  type TradeRecentOrdersConfig,
} from "@/configuration/trade/lib/widget-configs"

function Choice<K extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: K
  options: Record<K, string>
  onChange: (value: K) => void
}) {
  return (
    <Field>
      <FieldLabel>{label}</FieldLabel>
      <Select value={value} onValueChange={(v) => onChange(v as K)}>
        <SelectTrigger aria-label={label}><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectGroup>
            {(Object.entries(options) as [K, string][]).map(([key, title]) => (
              <SelectItem key={key} value={key}>{title}</SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
    </Field>
  )
}

const OrdersScopeEditor = ({ config, onConfigChange }: WidgetConfigEditorProps<TradeOrdersConfig>) => (
  <Choice
    label="Выборка заказов"
    value={config.scope}
    options={TRADE_ORDER_SCOPE_LABELS}
    onChange={(scope) => onConfigChange({ ...config, scope })}
  />
)

const RecentOrdersLimitEditor = ({ config, onConfigChange }: WidgetConfigEditorProps<TradeRecentOrdersConfig>) => (
  <Field>
    <FieldLabel htmlFor="trade-recent-orders-limit">Количество строк</FieldLabel>
    <Input
      id="trade-recent-orders-limit"
      type="number"
      min={1}
      max={20}
      value={config.limit}
      onChange={(e) => {
        const next = Number(e.target.value)
        if (Number.isInteger(next) && next >= 1 && next <= 20) {
          onConfigChange({ ...config, limit: next })
        }
      }}
    />
    <FieldDescription>От 1 до 20 последних заказов покупателей.</FieldDescription>
  </Field>
)

function registerWidgets() {
  registerWidget({
    type: "trade-orders-kpi",
    label: "Заказы покупателей",
    description: "Количество активных или всех заказов покупателей с переходом к списку",
    icon: ClipboardList,
    category: "kpi",
    allowedSizes: ["2x1", "3x1", "4x1"],
    defaultSize: "2x1",
    configSchema: tradeOrdersConfigSchema,
    defaultConfig: { scope: "active" },
    requiredPermission: "document:customer_order:read",
    configEditor: OrdersScopeEditor,
    component: lazy(() => import("@/configuration/trade/components/dashboard/widgets/trade-orders-kpi-renderer")),
  })

  registerWidget({
    type: "trade-recent-orders",
    label: "Последние заказы",
    description: "Список последних заказов покупателей с их статусами",
    icon: ListOrdered,
    category: "lists",
    allowedSizes: ["4x3", "fullx3", "4x4"],
    defaultSize: "4x3",
    configSchema: tradeRecentOrdersConfigSchema,
    defaultConfig: { limit: 6 },
    requiredPermission: "document:customer_order:read",
    configEditor: RecentOrdersLimitEditor,
    component: lazy(() => import("@/configuration/trade/components/dashboard/widgets/trade-recent-orders-renderer")),
  })
}

function defaultTradeRows(): WidgetPlacement[][] {
  const widget = (key: string, widgetType: string, size: WidgetSize, config: WidgetPlacement["config"]): WidgetPlacement => ({
    instanceId: `default-${key}`,
    widgetType,
    size,
    config,
  })
  return [
    [
      widget("trade-orders", "trade-orders-kpi", "2x1", { scope: "active" }),
    ],
    [
      widget("trade-recent-orders", "trade-recent-orders", "fullx3", { limit: 6 }),
    ],
  ]
}

let registered = false

export function registerTradeWidgets(): void {
  if (registered) return
  registered = true
  registerStatusColors({
    "Открыт": "info",
    "В работе": "warning",
    "Выполнен": "success",
  })
  registerWidgets()
  registerDefaultDashboard(defaultTradeRows)
}
