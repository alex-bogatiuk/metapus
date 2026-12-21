"use client"

import Link from "next/link"
import { ArrowRight, ClipboardList } from "lucide-react"
import { apiFetch, buildListQS } from "@/lib/api"
import { cn } from "@/lib/utils"
import { getStatusColorClass } from "@/lib/status-colors"
import { useWidgetData } from "@/hooks/useWidgetData"
import type { CursorListResponse } from "@/types/common"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import type { WidgetRenderProps } from "@/types/dashboard"
import type { TradeRecentOrdersConfig } from "@/configuration/trade/lib/widget-configs"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"

const STATUS_LABELS: Record<string, string> = {
  open: "Открыт",
  in_progress: "В работе",
  completed: "Выполнен",
  cancelled: "Отменён",
}

function formatShortDate(raw: JsonValue | undefined): string {
  if (typeof raw !== "string" || !raw) return "—"
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return "—"
  return d.toLocaleDateString("ru-RU", { day: "2-digit", month: "2-digit", year: "2-digit" })
}

function readRefName(row: JsonObject, key: string): string {
  const ref = row[key]
  if (ref && typeof ref === "object" && !Array.isArray(ref)) {
    const name = (ref as JsonObject).name
    if (typeof name === "string" && name) return name
  }
  return "—"
}

export default function TradeRecentOrdersRenderer({ config, isEditMode }: WidgetRenderProps<TradeRecentOrdersConfig>) {
  const { limit } = config
  const result = useWidgetData(
    () =>
      apiFetch<CursorListResponse<JsonObject & { id: string }>>(
        `/document/customer-order${buildListQS({ limit, orderBy: "-date" })}`,
      ),
    { key: `widget:trade-recent-orders:${limit}`, isEditMode, pollInterval: 300_000 },
  )

  const items = result.data?.items ?? []

  return (
    <div className="flex h-full min-w-0 flex-col">
      <div className="flex items-center justify-between gap-2 border-b px-4 py-3">
        <div className="flex items-center gap-2">
          <ClipboardList className="h-4 w-4 text-primary" />
          <h3 className="text-sm font-semibold">Последние заказы покупателей</h3>
        </div>
        {!isEditMode && (
          <Button variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs" asChild>
            <Link href="/documents/customer-orders">
              Все заказы
              <ArrowRight className="h-3.5 w-3.5" />
            </Link>
          </Button>
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-auto">
        {result.loading ? (
          <div className="space-y-2 p-4">
            {Array.from({ length: 4 }).map((_, i) => (
              <Skeleton key={i} className="h-9 w-full" />
            ))}
          </div>
        ) : result.error ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 p-4 text-center">
            <p className="text-xs text-destructive">Не удалось загрузить заказы</p>
            <Button variant="outline" size="sm" onClick={result.refetch}>Повторить</Button>
          </div>
        ) : items.length === 0 ? (
          <div className="flex h-full items-center justify-center p-4 text-xs text-muted-foreground">
            Заказов покупателей пока нет
          </div>
        ) : (
          <ul className="divide-y divide-border/60">
            {items.map((item) => {
              const number = typeof item.number === "string" && item.number ? item.number : item.id
              const customer = readRefName(item, "customer")
              const statusRaw = typeof item.status === "string" ? item.status : ""
              const statusLabel = STATUS_LABELS[statusRaw] ?? statusRaw
              const content = (
                <div className="flex items-center justify-between gap-3 px-4 py-2.5 text-xs">
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold text-foreground">{number}</span>
                      <span className="text-muted-foreground tabular-nums">{formatShortDate(item.date)}</span>
                    </div>
                    <p className="mt-0.5 truncate text-muted-foreground">{customer}</p>
                  </div>
                  {statusLabel && (
                    <span
                      className={cn(
                        "shrink-0 rounded-md px-2 py-0.5 text-[11px] font-medium",
                        getStatusColorClass(statusLabel),
                      )}
                    >
                      {statusLabel}
                    </span>
                  )}
                </div>
              )
              return (
                <li key={item.id}>
                  {isEditMode ? (
                    content
                  ) : (
                    <Link
                      href={`/documents/customer-orders/${item.id}`}
                      className="block transition-colors hover:bg-muted/50"
                    >
                      {content}
                    </Link>
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </div>
  )
}
