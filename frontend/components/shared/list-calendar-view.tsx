"use client"

import React, { useMemo, useState, useCallback } from "react"
import { AlertCircle, ChevronLeft, ChevronRight, Loader2 } from "lucide-react"
import { cn } from "@/lib/utils"
import { getStatusColorClass } from "@/lib/status-colors"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import type { AppliedListQuery } from "@/hooks/useEntityListPage"
import { useListViewItems, type ListFetcher } from "@/hooks/useListViewItems"
import { useSameTargetDoubleClick } from "@/hooks/useSameTargetDoubleClick"
import { parseWireDate } from "@/lib/calendar-date"

export interface ListCalendarConfig<T> {
  /** The list filter field of the date (its column, e.g. "date"). */
  dateFilterField: string
  /** Extracts date (ISO string or Date) from item. */
  getDate: (item: T) => string | Date | null
  /** Event pill title. */
  getTitle: (item: T) => string
  /** Optional secondary label shown in tooltip and day popover. */
  getSubtitle?: (item: T) => string | null
  /** Optional status label used for semantic color tinting. */
  getStatusLabel?: (item: T) => string | null
  /** Public list-row JSON keys required by calendar events (independent of table columns). */
  requiredFields?: readonly string[]
}

interface ListCalendarViewProps<T extends { id: string }> {
  fetcher: ListFetcher<T>
  query: AppliedListQuery | null
  config: ListCalendarConfig<T>
  focusedId: string | null
  onMonthChange?: () => void
  onItemClick: (item: T) => void
  onItemOpen: (item: T) => void
  renderPrefix?: (item: T) => React.ReactNode
}

const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"] as const
const MAX_PILLS_PER_DAY = 4
/** The most documents the six weeks shown may hold; past it the calendar asks to narrow the list. */
const MONTH_CAP = 1000
const MONTH_PAGE = 500

function parseItemDate(raw: string | Date | null): Date | null {
  if (!raw) return null
  if (typeof raw === "string") return parseWireDate(raw) ?? null
  return Number.isNaN(raw.getTime()) ? null : raw
}

function dayKey(year: number, month: number, day: number): string {
  return `${year}-${String(month + 1).padStart(2, "0")}-${String(day).padStart(2, "0")}`
}

function dateToDayKey(d: Date): string {
  return dayKey(d.getFullYear(), d.getMonth(), d.getDate())
}

interface CalendarCell {
  key: string
  year: number
  month: number
  day: number
  inCurrentMonth: boolean
  isToday: boolean
}

function buildMonthGrid(year: number, month: number): CalendarCell[] {
  const today = new Date()
  const todayKey = dateToDayKey(today)
  const firstOfMonth = new Date(year, month, 1)
  // Monday = 0, ..., Sunday = 6
  const startOffset = (firstOfMonth.getDay() + 6) % 7
  const gridStart = new Date(year, month, 1 - startOffset)

  const cells: CalendarCell[] = []
  for (let i = 0; i < 42; i++) {
    const d = new Date(gridStart.getFullYear(), gridStart.getMonth(), gridStart.getDate() + i)
    const key = dateToDayKey(d)
    cells.push({
      key,
      year: d.getFullYear(),
      month: d.getMonth(),
      day: d.getDate(),
      inCurrentMonth: d.getMonth() === month && d.getFullYear() === year,
      isToday: key === todayKey,
    })
  }
  return cells
}

const monthTitleFormatter = new Intl.DateTimeFormat("ru-RU", {
  month: "long",
  year: "numeric",
})

/**
 * The list by days of a month. The six weeks shown are read from the server
 * with the list's search and filters, all of them, so a day shows every
 * document it has, not those of a loaded page.
 */
export function ListCalendarView<T extends { id: string }>({
  fetcher,
  query,
  config,
  focusedId,
  onMonthChange, onItemClick,
  onItemOpen,
  renderPrefix,
}: ListCalendarViewProps<T>) {
  const isDoubleClick = useSameTargetDoubleClick()
  const now = new Date()
  const [viewMonth, setViewMonth] = useState<{ year: number; month: number }>(() => ({
    year: now.getFullYear(),
    month: now.getMonth(),
  }))

  const cells = useMemo(
    () => buildMonthGrid(viewMonth.year, viewMonth.month),
    [viewMonth.year, viewMonth.month],
  )
  // The grid's days, from its first to its last.
  const range = useMemo(() => {
    const first = cells[0]
    const last = cells[cells.length - 1]
    return [
      { field: config.dateFilterField, operator: "gte" as const, value: dayKey(first.year, first.month, first.day) },
      { field: config.dateFilterField, operator: "lte" as const, value: dayKey(last.year, last.month, last.day) },
    ]
  }, [cells, config.dateFilterField])
  const month = useListViewItems(fetcher, query, range, { pageSize: MONTH_PAGE, all: { cap: MONTH_CAP }, fields: config.requiredFields })

  const byDay = useMemo(() => {
    const map = new Map<string, T[]>()
    for (const item of month.items) {
      const d = parseItemDate(config.getDate(item))
      if (!d) continue
      const key = dateToDayKey(d)
      const list = map.get(key)
      if (list) list.push(item)
      else map.set(key, [item])
    }
    return map
  }, [month.items, config])

  const visibleInMonthCount = useMemo(() => {
    let total = 0
    for (const cell of cells) {
      if (!cell.inCurrentMonth) continue
      total += byDay.get(cell.key)?.length ?? 0
    }
    return total
  }, [cells, byDay])

  const goPrevMonth = useCallback(() => {
    onMonthChange?.()
    setViewMonth((prev) =>
      prev.month === 0
        ? { year: prev.year - 1, month: 11 }
        : { year: prev.year, month: prev.month - 1 },
    )
  }, [onMonthChange])

  const goNextMonth = useCallback(() => {
    onMonthChange?.()
    setViewMonth((prev) =>
      prev.month === 11
        ? { year: prev.year + 1, month: 0 }
        : { year: prev.year, month: prev.month + 1 },
    )
  }, [onMonthChange])

  const goToday = useCallback(() => {
    const d = new Date()
    onMonthChange?.()
    setViewMonth({ year: d.getFullYear(), month: d.getMonth() })
  }, [onMonthChange])

  const monthTitle = useMemo(() => {
    const formatted = monthTitleFormatter.format(new Date(viewMonth.year, viewMonth.month, 1))
    return formatted.charAt(0).toUpperCase() + formatted.slice(1)
  }, [viewMonth.year, viewMonth.month])

  return (
    <div className="flex min-h-full flex-col gap-3 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5">
          <Button variant="outline" size="icon" className="h-7 w-7" onClick={goPrevMonth} aria-label="Предыдущий месяц">
            <ChevronLeft className="h-4 w-4" />
          </Button>
          <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" onClick={goToday}>
            Сегодня
          </Button>
          <Button variant="outline" size="icon" className="h-7 w-7" onClick={goNextMonth} aria-label="Следующий месяц">
            <ChevronRight className="h-4 w-4" />
          </Button>
          <h2 className="ml-2 text-sm font-semibold text-foreground">{monthTitle}</h2>
        </div>

        <div className="flex items-center gap-2 text-xs text-muted-foreground" aria-live="polite">
          {month.loading
            ? <Loader2 className="h-3.5 w-3.5 animate-spin" aria-label="Загрузка" />
            : !month.tooMany && !month.error && (
              <Badge variant="secondary" className="font-normal tabular-nums">В месяце: {visibleInMonthCount}</Badge>
            )}
        </div>
      </div>

      {(month.tooMany || month.error) && (
        <p className="flex items-center gap-1.5 rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">
          <AlertCircle className="h-3.5 w-3.5 shrink-0" />
          {month.error ?? `За эти шесть недель больше ${MONTH_CAP} документов. Уточните отбор, чтобы увидеть их по дням`}
        </p>
      )}

      <div className="grid grid-cols-7 overflow-hidden rounded-lg border bg-border gap-px">
        {WEEKDAYS.map((day, idx) => (
          <div
            key={day}
            className={cn(
              "bg-muted/50 px-2 py-1.5 text-center text-[11px] font-semibold",
              idx >= 5 ? "text-muted-foreground" : "text-foreground",
            )}
          >
            {day}
          </div>
        ))}

        {cells.map((cell) => {
          const dayItems = byDay.get(cell.key) ?? []
          const visibleItems = dayItems.slice(0, MAX_PILLS_PER_DAY)
          const overflowCount = dayItems.length - visibleItems.length

          return (
            <div
              key={cell.key}
              className={cn(
                "flex min-h-28 flex-col bg-background p-1.5 transition-colors",
                !cell.inCurrentMonth && "bg-muted/20 text-muted-foreground/60",
                cell.isToday && "bg-primary/5 ring-1 ring-inset ring-primary/40",
              )}
            >
              <div className="mb-1 flex items-center justify-between">
                <span
                  className={cn(
                    "inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1 text-[11px] font-medium tabular-nums",
                    cell.isToday && "bg-primary text-primary-foreground",
                  )}
                >
                  {cell.day}
                </span>
                {dayItems.length > 0 && (
                  <span className="text-[10px] tabular-nums text-muted-foreground">
                    {dayItems.length}
                  </span>
                )}
              </div>

              <div className="flex flex-col gap-1">
                {visibleItems.map((item) => {
                  const title = config.getTitle(item)
                  const subtitle = config.getSubtitle?.(item)
                  const statusLabel = config.getStatusLabel?.(item)
                  const toneClass = statusLabel
                    ? getStatusColorClass(statusLabel)
                    : "bg-secondary text-secondary-foreground"
                  return (
                    <button
                      key={item.id}
                      type="button"
                      title={subtitle ? `${title} — ${subtitle}` : title}
                      onClick={() => onItemClick(item)}
                      onDoubleClick={(event) => { if (isDoubleClick(event)) onItemOpen(item) }}
                      className={cn(
                        "flex w-full items-center gap-1 truncate rounded px-1.5 py-0.5 text-left text-[11px] font-medium transition-opacity hover:opacity-85",
                        toneClass,
                        item.id === focusedId && "ring-1 ring-primary",
                      )}
                    >
                      {renderPrefix && <span className="shrink-0 scale-75">{renderPrefix(item)}</span>}
                      <span className="truncate">{title}</span>
                    </button>
                  )
                })}

                {overflowCount > 0 && (
                  <Popover>
                    <PopoverTrigger asChild>
                      <button
                        type="button"
                        className="rounded px-1.5 py-0.5 text-left text-[11px] font-medium text-primary hover:bg-primary/10"
                      >
                        +{overflowCount} ещё
                      </button>
                    </PopoverTrigger>
                    <PopoverContent align="start" className="w-72 p-2">
                      <div className="mb-1.5 text-xs font-semibold text-foreground">
                        {cell.key} ({dayItems.length})
                      </div>
                      <div className="flex max-h-64 flex-col gap-1 overflow-y-auto">
                        {dayItems.map((item) => {
                          const title = config.getTitle(item)
                          const subtitle = config.getSubtitle?.(item)
                          return (
                            <button
                              key={item.id}
                              type="button"
                              onClick={() => onItemOpen(item)}
                              className="flex flex-col rounded-md px-2 py-1.5 text-left text-xs hover:bg-accent"
                            >
                              <span className="font-medium text-foreground">{title}</span>
                              {subtitle && (
                                <span className="truncate text-[11px] text-muted-foreground">
                                  {subtitle}
                                </span>
                              )}
                            </button>
                          )
                        })}
                      </div>
                    </PopoverContent>
                  </Popover>
                )}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}
