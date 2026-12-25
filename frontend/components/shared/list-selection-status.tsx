import { Button } from "@/components/ui/button"

const format = (n: number) => n.toLocaleString("ru-RU")

interface ListSelectionStatusProps {
  /** Rows ticked one by one. */
  selectedCount: number
  /** Rows matching the filter, when known. */
  totalCount: number | null
  /** Every row matching the filter is selected, except excludedCount. */
  selectAllByFilter?: boolean
  excludedCount?: number
  /** Offered where the list's batch actions accept a filter. */
  onSelectAll?: () => void
  /** What onSelectAll takes when that is not every row matching the filter. */
  selectAllLabel?: string
  /** The number of ticked rows is already said elsewhere on the page. */
  hideCount?: boolean
  onClearAll?: () => void
}

/**
 * The selection part of a list's status line: "Выбрано N · Выбрать все M",
 * or "Выбраны все M · Очистить выбор" once the selection covers the filter.
 * Renders nothing without a selection.
 */
export function ListSelectionStatus({
  selectedCount,
  totalCount,
  selectAllByFilter = false,
  excludedCount = 0,
  onSelectAll,
  selectAllLabel,
  hideCount = false,
  onClearAll,
}: ListSelectionStatusProps) {
  if (selectAllByFilter) {
    const count = totalCount === null ? null : Math.max(0, totalCount - excludedCount)
    return (
      <div className="flex items-center gap-1.5 whitespace-nowrap text-xs tabular-nums text-muted-foreground" role="status">
        <span>
          Выбраны все <strong className="font-medium text-foreground">{count === null ? "по отбору" : format(count)}</strong>
          {excludedCount > 0 && <> (исключено: {format(excludedCount)})</>}
        </span>
        {onClearAll && (
          <Button type="button" variant="link" size="sm" className="h-6 px-1 text-xs" onClick={onClearAll}>
            Очистить выбор
          </Button>
        )}
      </div>
    )
  }
  if (selectedCount === 0) return null
  const canSelectAll = onSelectAll && totalCount !== 0 && (totalCount === null || selectedCount < totalCount)
  return (
    <div className="flex items-center gap-1.5 whitespace-nowrap text-xs tabular-nums text-muted-foreground" role="status">
      {!hideCount && (
        <span>
          Выбрано <strong className="font-medium text-foreground">{format(selectedCount)}</strong>
        </span>
      )}
      {canSelectAll && (
        <Button type="button" variant="link" size="sm" className="h-6 px-1 text-xs" onClick={onSelectAll}>
          {selectAllLabel ?? `Выбрать все ${totalCount === null ? "по отбору" : format(totalCount)}`}
        </Button>
      )}
    </div>
  )
}
