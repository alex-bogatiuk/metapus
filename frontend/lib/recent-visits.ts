import { getTabIdFromHref } from "@/lib/command-intent"
import type { RecentItem } from "@/stores/useRecentStore"

/** The visits as they were when the list was opened. */
export interface VisitSnapshot {
  now: Date
  visitedAt: Record<string, string>
}

export function takeVisitSnapshot(items: RecentItem[], now = new Date()): VisitSnapshot {
  return { now, visitedAt: Object.fromEntries(items.map((item) => [getTabIdFromHref(item.url), item.visitedAt])) }
}

/**
 * Recent pages by day, the latest first. A page visited again keeps its place from the
 * snapshot, so the rows of an open list do not move from under the pointer; a page that
 * was not listed yet comes on top.
 */
export function groupRecentByDay<T extends RecentItem>(items: T[], { now, visitedAt }: VisitSnapshot): { label: string; items: T[] }[] {
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1).getTime()
  const groups = [
    { label: "Сегодня", from: today, items: [] as T[] },
    { label: "Вчера", from: yesterday, items: [] as T[] },
    { label: "Ранее", from: -Infinity, items: [] as T[] },
  ]
  const placed = items
    .map((item) => ({ item, at: Date.parse(visitedAt[getTabIdFromHref(item.url)] ?? item.visitedAt) }))
    .sort((a, b) => b.at - a.at)
  for (const { item, at } of placed) groups.find(({ from }) => at >= from)?.items.push(item)
  return groups.filter((group) => group.items.length > 0).map((group) => ({ label: group.label, items: group.items }))
}
