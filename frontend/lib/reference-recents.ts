import { currentScopeKey, SCOPED_STORAGE_PREFIX } from "./auth-scope"
import { filterReferenceSchema } from "./schemas/filters"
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
const RECENT_STORAGE_PREFIX = SCOPED_STORAGE_PREFIX + "ref-recent:"
const RECENT_MAX = 5

/**
 * The storage key of the recent selections of a field. Only the field's
 * static filter is part of it: a per-record exclusion (excludeSubtreeOf)
 * would give every record its own, never cleared key.
 */
export function recentsStorageKey(apiEndpoint: string, filter?: AdvancedFilterItem[]): string {
  const key = `${RECENT_STORAGE_PREFIX}${currentScopeKey()}:${apiEndpoint}`
  return filter?.length ? `${key}::${JSON.stringify(filter)}` : key
}

export function getRecentSelections(apiEndpoint: string, filter?: AdvancedFilterItem[]): ReferenceOption[] {
  if (!currentScopeKey() || typeof localStorage === "undefined") return []
  try {
    const raw = localStorage.getItem(recentsStorageKey(apiEndpoint, filter))
    return raw ? filterReferenceSchema.array().parse(JSON.parse(raw)) : []
  } catch {
    return []
  }
}

export function storeRecentSelections(apiEndpoint: string, items: ReferenceOption[], filter?: AdvancedFilterItem[]): void {
  if (!currentScopeKey() || typeof localStorage === "undefined") return
  try {
    // Keep only the presentation, never the full row from a catalog or document.
    const recent = items.slice(0, RECENT_MAX).map(({ id, name, number, code }) => ({ id, name: name || number || id, code }))
    localStorage.setItem(recentsStorageKey(apiEndpoint, filter), JSON.stringify(recent))
  } catch {
    // Storage may be disabled or full.
  }
}

export function pushRecentSelection(apiEndpoint: string, item: ReferenceOption, filter?: AdvancedFilterItem[]): void {
  if (!item.id) return
  const previous = getRecentSelections(apiEndpoint, filter)
  storeRecentSelections(apiEndpoint, [item, ...previous.filter(r => r.id !== item.id)], filter)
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
