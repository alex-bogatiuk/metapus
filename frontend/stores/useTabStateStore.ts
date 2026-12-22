import { registerScopedStore } from "@/lib/auth-scope"
import { create } from "zustand"
import { createScopedStateRegistry, type ScopedStateKey } from "@/lib/scoped-state"

const registry = createScopedStateRegistry()
/** Declare keys at module scope so they survive component remounts. */
export const createTabStateKey = registry.define
export type TabStateKey<T> = ScopedStateKey<T>

/**
 * Universal tab state cache — persists arbitrary key-value state per tab.
 *
 * Each tab is identified by its pathname (same as tab.id in useTabsStore).
 * When a tab is closed, its cache is cleared by useCloseTab. The page of the
 * open tab stays on screen until the next route is ready, so its cache waits in
 * `leaving` and is cleared by RouteSync (app-shell.tsx) once the route changes,
 * or at once when the tab is opened again, so what was discarded does not return.
 *
 * Used by:
 *  - useTabState hook (drop-in useState replacement)
 *  - List hooks (useEntityListPage) for caching fetched data
 */

interface TabStateStore {
  cache: Record<string, Record<symbol, boolean>>
  /** Closed tabs whose page is still on screen. */
  leaving: string[]
  /** Counts the closed tabs opened again while their page was on screen: the page mounts anew for each. */
  reopened: number
  set: <T>(tabId: string, key: TabStateKey<T>, value: NoInfer<T>) => void
  get: <T>(tabId: string, key: TabStateKey<T>) => T | undefined
  clearKey: <T>(tabId: string, key: TabStateKey<T>) => void
  clearTab: (tabId: string) => void
  /** Clears a closed tab once the route leaves its page. */
  clearTabOnLeave: (tabId: string) => void
  /** The route shows `shownId` now: clears the closed tabs it has left, but not one opened again. */
  clearLeftTabs: (shownId: string, openIds: string[]) => void
  /** Clears the closed tabs that were opened again before the route left their page. */
  clearReopenedTabs: (openIds: string[]) => void
}

export const useTabStateStore = create<TabStateStore>((set, get) => ({
  cache: {},
  leaving: [],
  reopened: 0,

  set: (tabId, key, value) => {
    key.write(tabId, value)
    set((state) => ({
      cache: {
        ...state.cache,
        [tabId]: { ...(state.cache[tabId] ?? {}), [key.id]: value !== undefined },
      },
    }))
  },

  get: (tabId, key) => get().cache[tabId]?.[key.id] ? key.read(tabId) : undefined,

  clearKey: (tabId, key) => {
    key.clear(tabId)
    set((state) => {
      if (!state.cache[tabId]) return state
      const cache = { ...state.cache }
      const tab = { ...cache[tabId] }
      delete tab[key.id]
      if (Reflect.ownKeys(tab).length) cache[tabId] = tab
      else delete cache[tabId]
      return { cache }
    })
  },

  clearTab: (tabId) => {
    registry.clear(tabId)
    set((state) => {
      const { [tabId]: _, ...rest } = state.cache
      return { cache: rest }
    })
  },

  clearTabOnLeave: (tabId) => set((state) =>
    state.leaving.includes(tabId) ? state : { leaving: [...state.leaving, tabId] }),

  clearLeftTabs: (shownId, openIds) => {
    const { leaving, clearTab } = get()
    const left = leaving.filter((id) => id !== shownId)
    if (left.length === 0) return
    set({ leaving: leaving.filter((id) => id === shownId) })
    for (const id of left) {
      if (!openIds.includes(id)) clearTab(id)
    }
  },

  clearReopenedTabs: (openIds) => {
    const { leaving, reopened, clearTab } = get()
    const again = leaving.filter((id) => openIds.includes(id))
    if (again.length === 0) return
    for (const id of again) clearTab(id)
    set({ leaving: leaving.filter((id) => !again.includes(id)), reopened: reopened + 1 })
  },
}))

registerScopedStore(useTabStateStore, () => {
  registry.reset()
  useTabStateStore.setState(useTabStateStore.getInitialState(), true)
})
