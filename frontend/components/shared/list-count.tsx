import { Button } from "@/components/ui/button"
import type { useListCount } from "@/hooks/useListCount"
import { plural } from "@/lib/marked-objects"

const format = (n: number) => n.toLocaleString("ru-RU")

/** "N записей" for a complete list, else "Показано N" / "Показано N из M". */
export function listCountText(loaded: number, total: number | null, complete: boolean): string {
  if (complete) return format(loaded) + " " + plural(loaded, "запись", "записи", "записей")
  return "Показано " + format(loaded) + (total === null ? "" : " из " + format(total))
}

/**
 * The row count of a list for its status line. A list without further pages
 * (complete) knows its size, so it never asks the server; otherwise the total
 * is counted on demand and shown next to the rows loaded so far.
 */
export function ListCount({
  loaded,
  complete,
  counter,
}: {
  loaded: number
  /** No page before or after the loaded rows: they are the whole list. */
  complete: boolean
  counter: ReturnType<typeof useListCount>
}) {
  const total = complete ? loaded : counter.totalCount
  return (
    <div className="flex items-center gap-1.5 whitespace-nowrap text-xs tabular-nums text-muted-foreground">
      <span>{listCountText(loaded, total, complete)}</span>
      {!complete && counter.countError && <span role="status">· {counter.countError}</span>}
      {!complete && total === null && counter.count && (
        <Button
          type="button"
          variant="link"
          size="sm"
          className="h-6 px-1 text-xs"
          disabled={counter.counting}
          onClick={counter.count}
        >
          {counter.counting ? "Подсчёт…" : "Посчитать все"}
        </Button>
      )}
    </div>
  )
}
