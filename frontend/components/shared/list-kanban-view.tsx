"use client"

import React, { useMemo } from "react"
import { AlertCircle, Loader2 } from "lucide-react"
import { cn } from "@/lib/utils"
import { statusLabelClass } from "@/lib/status-colors"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import type { AppliedListQuery } from "@/hooks/useEntityListPage"
import { useListViewItems, type ListFetcher } from "@/hooks/useListViewItems"
import { useSameTargetDoubleClick } from "@/hooks/useSameTargetDoubleClick"

export interface ListKanbanStatusOption {
  value: string
  label: string
}

export interface ListKanbanConfig<T> {
  /** The list filter field of the status (its column, e.g. "status"). */
  statusFilterField: string
  /** The status columns, in the document's order. */
  statuses: readonly ListKanbanStatusOption[]
  /** Primary card title (e.g., number or name). */
  getTitle: (item: T) => string
  /** Optional secondary text shown below the title. */
  getSubtitle?: (item: T) => string | null
  /** Optional formatted date shown in card footer. */
  getDate?: (item: T) => string | null
  /** Optional formatted amount shown in card footer. */
  getAmount?: (item: T) => string | null
  /** Public list-row JSON keys required by kanban cards (independent of table columns). */
  requiredFields?: readonly string[]
}

interface ListKanbanViewProps<T extends { id: string }> {
  fetcher: ListFetcher<T>
  query: AppliedListQuery | null
  config: ListKanbanConfig<T>
  focusedId: string | null
  onCardClick: (item: T) => void
  onCardOpen: (item: T) => void
  renderPrefix?: (item: T) => React.ReactNode
  rowClassName?: (item: T) => string | undefined
}

const COLUMN_PAGE = 30

/**
 * The list as a board, a column per status. Each column reads its own rows
 * from the server with the list's search, filters and sort, so its count is
 * every document in the status, not those of a loaded page. The board only
 * shows: a status changes in the document (for a customer order, by its
 * state), so cards are not dragged.
 */
export function ListKanbanView<T extends { id: string }>({ fetcher, query, config, ...card }: ListKanbanViewProps<T>) {
  return (
    <div className="flex min-h-full gap-3 overflow-x-auto p-3" role="list" aria-label="Канбан по статусам">
      {config.statuses.map((status) => (
        <KanbanColumn key={status.value} status={status} fetcher={fetcher} query={query} config={config} {...card} />
      ))}
    </div>
  )
}

interface KanbanColumnProps<T extends { id: string }> extends Omit<ListKanbanViewProps<T>, "config"> {
  status: ListKanbanStatusOption
  config: ListKanbanConfig<T>
}

function KanbanColumn<T extends { id: string }>({
  status, fetcher, query, config, focusedId, onCardClick, onCardOpen, renderPrefix, rowClassName,
}: KanbanColumnProps<T>) {
  const extra = useMemo(() => [{ field: config.statusFilterField, operator: "eq" as const, value: status.value }], [config.statusFilterField, status.value])
  const column = useListViewItems(fetcher, query, extra, { pageSize: COLUMN_PAGE, fields: config.requiredFields })
  const count = column.totalCount ?? column.items.length
  const titleId = `kanban-${status.value}`
  const isDoubleClick = useSameTargetDoubleClick()
  return (
    <section role="listitem" aria-labelledby={titleId} className="flex w-72 shrink-0 flex-col rounded-lg border bg-muted/30">
      <header className="flex items-center justify-between gap-2 border-b px-3 py-2">
        <span id={titleId} className={statusLabelClass(status.label)}>
          {status.label}
        </span>
        {column.loading
          ? <Loader2 className="h-3.5 w-3.5 animate-spin text-muted-foreground" aria-label="Загрузка" />
          : <Badge variant="secondary" className="tabular-nums" aria-label={column.totalCount === null ? `Загружено ${count}` : `Документов: ${count}`}>{column.totalCount === null ? `Загружено ${count}` : count}</Badge>}
      </header>
      <div className="flex min-h-24 flex-col gap-2 p-2">
        {column.error && (
          <p className="flex items-center gap-1.5 rounded-md bg-destructive/10 px-2 py-1.5 text-xs text-destructive">
            <AlertCircle className="h-3.5 w-3.5 shrink-0" />{column.error}
          </p>
        )}
        {!column.loading && !column.error && !column.hasMore && column.items.length === 0 && (
          <p className="px-1 py-4 text-center text-xs text-muted-foreground">Нет документов</p>
        )}
        {column.items.map((item) => {
          const subtitle = config.getSubtitle?.(item)
          const date = config.getDate?.(item)
          const amount = config.getAmount?.(item)
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => onCardClick(item)}
              onDoubleClick={(event) => { if (isDoubleClick(event)) onCardOpen(item) }}
              onKeyDown={(event) => { if (event.key === "Enter") { event.preventDefault(); onCardOpen(item) } }}
              className={cn(
                "flex flex-col gap-1 rounded-md border bg-card px-2.5 py-2 text-left text-xs shadow-xs transition-colors hover:bg-accent/40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring",
                item.id === focusedId && "ring-1 ring-primary",
                rowClassName?.(item),
              )}
            >
              <span className="flex items-center gap-1.5 font-medium text-foreground">
                {renderPrefix?.(item)}
                <span className="truncate">{config.getTitle(item)}</span>
              </span>
              {subtitle && <span className="truncate text-muted-foreground">{subtitle}</span>}
              {(date || amount) && (
                <span className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                  <span>{date}</span>
                  {amount && <span className="font-medium tabular-nums text-foreground">{amount}</span>}
                </span>
              )}
            </button>
          )
        })}
        {column.hasMore && (
          <Button type="button" variant="ghost" size="sm" className="h-7 text-xs" disabled={column.loadingMore} onClick={column.loadMore}>
            {column.loadingMore && <Loader2 className="mr-1 h-3 w-3 animate-spin" />}
            Показать ещё{column.totalCount !== null ? ` (${column.totalCount - column.items.length})` : ""}
          </Button>
        )}
      </div>
    </section>
  )
}
