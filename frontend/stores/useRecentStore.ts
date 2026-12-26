import { registerScopedStore } from "@/lib/auth-scope"
// frontend/stores/useRecentStore.ts
/**
 * Recently visited pages: a page counts as visited while it is on screen.
 *
 * Pure client-side store with localStorage persistence.
 * The only place that records a visit is useRecordVisit, mounted in AppShell.
 */

import { create } from "zustand"
import { persist } from "zustand/middleware"
import { getTabIdFromHref } from "@/lib/command-intent"
import { parseEntityTypeFromUrl } from "@/lib/entity-url"

const _maxRecentItems = 20

export interface RecentItem {
  /** Address as the user left it, with the filters. The path alone is the key, as it is for tabs. */
  url: string
  /** Cached tab title at time of recording. */
  title: string
  /** Entity type key for icon resolution (e.g. "counterparty", "goods_receipt"). */
  entityType?: string
  /** ISO 8601 timestamp of last visit. */
  visitedAt: string
}

interface RecentState {
  items: RecentItem[]

  /**
   * Record a visit: one item per page, the latest first, _maxRecentItems at most.
   * Without a title the page keeps the one it has; a page not listed yet waits for its title.
   */
  addRecent: (entry: { url: string; title?: string }) => void
  /** Remove a single item by its address. */
  removeRecent: (url: string) => void
  /** Clear all recent items. */
  clearAll: () => void
}

export const useRecentStore = create<RecentState>()(
  persist(
    (set, get) => ({
      items: [],

      addRecent: ({ url, title }) => {
        const path = getTabIdFromHref(url)
        // The home page is always at hand, and an unsaved record has no address of its own yet.
        if (path === "/" || path.endsWith("/new")) return

        const { items } = get()
        const isSamePage = (item: RecentItem) => getTabIdFromHref(item.url) === path
        const shownTitle = title ?? items.find(isSamePage)?.title
        if (!shownTitle) return

        const newItem: RecentItem = {
          url,
          title: shownTitle,
          entityType: parseEntityTypeFromUrl(path),
          visitedAt: new Date().toISOString(),
        }
        const filtered = items.filter((item) => !isSamePage(item))
        const next = [newItem, ...filtered].slice(0, _maxRecentItems)

        set({ items: next })
      },

      removeRecent: (url) => {
        set({ items: get().items.filter((item) => item.url !== url) })
      },

      clearAll: () => {
        set({ items: [] })
      },
    }),
    {
      name: "metapus-recent",
      // Only persist items array
      partialize: (state) => ({ items: state.items }),
    },
  ),
)

registerScopedStore(useRecentStore)
