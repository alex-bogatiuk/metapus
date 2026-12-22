import { AlertCircle, AlertTriangle, Info, List, ShieldAlert } from "lucide-react"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import type { EventLogStats } from "@/types/event-log"

const CARDS = [
  { severity: "", count: "total", label: "Все", color: "text-foreground", icon: List },
  { severity: "info", count: "info", label: "Информация", color: "text-blue-600", icon: Info },
  { severity: "warning", count: "warning", label: "Предупреждения", color: "text-yellow-600", icon: AlertTriangle },
  { severity: "error", count: "error", label: "Ошибки", color: "text-red-600", icon: AlertCircle },
  { severity: "critical", count: "critical", label: "Критические", color: "text-red-800", icon: ShieldAlert },
] as const

/** Counters of each severity that filter the list; the chosen one pressed again shows all. */
export function StatsCards({ stats, loading, severity, onSeverityChange }: {
  stats: EventLogStats | null
  loading: boolean
  severity: string
  onSeverityChange: (severity: string) => void
}) {
  return (
    <div role="group" aria-label="Важность" aria-busy={loading || undefined} className="grid grid-cols-2 md:grid-cols-5 gap-3">
      {CARDS.map((card) => {
        const chosen = severity === card.severity
        return (
          <button
            key={card.severity}
            type="button"
            aria-pressed={chosen}
            onClick={() => onSeverityChange(chosen ? "" : card.severity)}
            className={cn(
              "flex items-center gap-3 rounded-lg border bg-card px-4 py-2.5 text-left shadow-xs transition-colors hover:bg-muted/50",
              "focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
              chosen && "border-foreground/40 bg-muted hover:bg-muted",
            )}
          >
            <card.icon className={cn("h-5 w-5 shrink-0", card.color)} aria-hidden />
            <span className="min-w-0">
              <span className="block truncate text-xs text-muted-foreground">{card.label}</span>
              {stats
                ? <span className={cn("block text-xl font-semibold tabular-nums", card.color)}>{stats[card.count].toLocaleString("ru-RU")}</span>
                : <Skeleton className="mt-1 h-6 w-10" />}
            </span>
          </button>
        )
      })}
    </div>
  )
}
