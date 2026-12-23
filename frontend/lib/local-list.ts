import { buildOrderBy } from "@/hooks/useUrlSort"
import type { CursorListParams, CursorListResponse } from "@/types/common"

/** What each column shows for a row, by column key: the list is searched and sorted by it. */
export type LocalListValues<T> = Record<string, (row: T) => string | number>

const collator = new Intl.Collator("ru", { numeric: true, sensitivity: "base" })

/**
 * Answers a list query over rows the server returns all at once, without a
 * search or a sort of its own. Text columns are searched; numbers only sort.
 */
export function localListPage<T>(rows: readonly T[], params: CursorListParams | undefined, values: LocalListValues<T>): CursorListResponse<T> {
  const search = params?.search?.trim().toLocaleLowerCase("ru")
  const columns = Object.entries(values)
  const items = search
    ? rows.filter((row) => columns.some(([, read]) => {
        const value = read(row)
        return typeof value === "string" && value.toLocaleLowerCase("ru").includes(search)
      }))
    : [...rows]
  const read = columns.find(([key]) => buildOrderBy(key, "asc") === params?.orderBy?.replace(/^-/, ""))?.[1]
  if (read) {
    const direction = params?.orderBy?.startsWith("-") ? -1 : 1
    items.sort((a, b) => {
      const left = read(a)
      const right = read(b)
      return direction * (typeof left === "number" && typeof right === "number" ? left - right : collator.compare(String(left), String(right)))
    })
  }
  return { items, totalCount: items.length, hasMore: false, hasPrev: false }
}
