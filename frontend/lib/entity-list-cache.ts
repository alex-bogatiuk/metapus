import { createTabStateKey, useTabStateStore } from "@/stores/useTabStateStore"

// Invalidate only the loaded page. The tab keeps its filters, sort and focus.
export const loadedListQuery = createTabStateKey<string | null>("entityList.loadedQuery")

export function invalidateListPage(path: string) {
  useTabStateStore.getState().clearKey(path, loadedListQuery)
}
