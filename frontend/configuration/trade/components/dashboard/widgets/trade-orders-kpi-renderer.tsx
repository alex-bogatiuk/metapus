"use client"

import { ClipboardList } from "lucide-react"
import { apiFetch, buildListQS } from "@/lib/api"
import { useWidgetData } from "@/hooks/useWidgetData"
import type { CursorListResponse } from "@/types/common"
import type { JsonObject } from "@/lib/json-value"
import type { WidgetRenderProps } from "@/types/dashboard"
import type { TradeOrdersConfig } from "@/configuration/trade/lib/widget-configs"
import { KpiWidgetCard } from "@/components/dashboard/widgets/kpi-widget-card"

export default function TradeOrdersKpiRenderer({ config, isEditMode }: WidgetRenderProps<TradeOrdersConfig>) {
  const { scope } = config
  const result = useWidgetData(
    () => {
      const filter = scope === "active"
        ? [{ field: "status", operator: "in" as const, value: ["open", "in_progress"] }]
        : undefined
      return apiFetch<CursorListResponse<JsonObject & { id: string }>>(
        `/document/customer-order${buildListQS({ limit: 1, filter })}`,
      )
    },
    { key: `widget:trade-orders-kpi:${scope}`, isEditMode, pollInterval: 300_000 },
  )

  // The server's count of the orders; a page of one tells nothing of how many there are.
  const count = result.data?.totalCount ?? null
  const tone = count == null ? "default" : count === 0 ? "calm" : scope === "active" ? "busy" : "default"

  return (
    <KpiWidgetCard
      title={scope === "active" ? "Заказы в работе" : "Заказы покупателей"}
      icon={ClipboardList}
      value={count}
      subtitle={scope === "active" ? "Открытые и в работе" : "Всего в системе"}
      badge={
        scope === "active" && count != null && count > 0
          ? { text: "Активные", tone: "warning" }
          : undefined
      }
      tone={tone}
      href={scope === "active" ? "/documents/customer-orders?view=kanban" : "/documents/customer-orders"}
      interactive={!isEditMode}
      loading={result.loading}
      error={result.error}
      onRetry={result.refetch}
    />
  )
}
