import type { AdvancedFilterItem } from "@/types/common"

/**
 * Option item for the reference field dropdown.
 * Matches the {id, name} shape returned by catalog list endpoints.
 */
export interface ReferenceOption {
  id: string
  name: string
  code?: string
  /** Documents use `number` instead of `name` */
  number?: string
}

// ── Recent selections: last 5 per apiEndpoint and filter (like 1C) ────
// Stored in localStorage to persist across sessions.
export const RECENT_STORAGE_PREFIX = "metapus-ref-recent:"
const RECENT_MAX = 5

/**
 * The storage key of the recent selections of a field. Only the field's
 * static filter is part of it: a per-record exclusion (excludeSubtreeOf)
 * would give every record its own, never cleared key.
 */
export function recentsStorageKey(apiEndpoint: string, filter?: AdvancedFilterItem[]): string {
  if (!filter?.length) return apiEndpoint
  return `${apiEndpoint}::${JSON.stringify(filter)}`
}

export function getRecentSelections(apiEndpoint: string, filter?: AdvancedFilterItem[]): ReferenceOption[] {
  if (typeof window === "undefined") return []
  try {
    const raw = localStorage.getItem(RECENT_STORAGE_PREFIX + recentsStorageKey(apiEndpoint, filter))
    return raw ? JSON.parse(raw) as ReferenceOption[] : []
  } catch {
    return []
  }
}

export function pushRecentSelection(apiEndpoint: string, item: ReferenceOption, filter?: AdvancedFilterItem[]): void {
  if (typeof window === "undefined" || !item.id) return
  try {
    const prev = getRecentSelections(apiEndpoint, filter)
    // Remove duplicate, prepend new, cap at RECENT_MAX
    const next = [item, ...prev.filter((r) => r.id !== item.id)].slice(0, RECENT_MAX)
    localStorage.setItem(RECENT_STORAGE_PREFIX + recentsStorageKey(apiEndpoint, filter), JSON.stringify(next))
  } catch {
    // ignore quota errors
  }
}

/**
 * The recent selections a field may offer: without the record whose subtree
 * is excluded. Its descendants cannot be told apart here; the server refuses
 * them as a cycle.
 */
export function offeredRecents(recent: ReferenceOption[], excludeSubtreeOf?: string): ReferenceOption[] {
  return excludeSubtreeOf ? recent.filter((r) => r.id !== excludeSubtreeOf) : recent
}

/** The list filter of a field: its static filter and, for a record's own parent, no record of its subtree. */
export function referenceRequestFilter(filter?: AdvancedFilterItem[], excludeSubtreeOf?: string): AdvancedFilterItem[] | undefined {
  if (!excludeSubtreeOf) return filter
  return [...(filter ?? []), { field: "id", operator: "nin_hierarchy", value: excludeSubtreeOf }]
}
