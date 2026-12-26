import { getSessionGeneration, isCurrentSession, registerScopedStore } from "@/lib/auth-scope"
/**
 * Favorites store — per-user page bookmarks, keyed by the page's path.
 *
 * Dedicated Zustand store to keep useUserPrefsStore lean.
 * Items are loaded once from UserPreferencesResponse.favorites
 * and persisted to the backend via PUT /me/preferences/favorites.
 *
 * The order of the list is the order on screen: pinned pages as they were
 * pinned, then the others, the newest first.
 *
 * Self-healing: when a bookmarked page opens with a fresh title,
 * call `refreshTitle()` to update the cached title.
 */

import { toast } from "sonner"
import { create } from "zustand"
import type { FavoriteItem } from "@/types/user-prefs"
import { api } from "@/lib/api"

export const MAX_FAVORITES = 50

interface FavoritesState {
    // Data
    items: FavoriteItem[]
    isLoaded: boolean

    // Actions
    /** Initialize from UserPreferencesResponse (called once at app boot). */
    load: (items: FavoriteItem[]) => void
    /** Add a favorite. Noop if already exists. */
    addFavorite: (item: Pick<FavoriteItem, "url" | "title">) => void
    /** Remove a favorite by its page path. */
    removeFavorite: (url: string) => void
    /** Pin a favorite above the others, or return it to its place among them. */
    setPinned: (url: string, pinned: boolean) => void
    /** Toggle favorite (add if missing, remove if present). */
    toggleFavorite: (item: Pick<FavoriteItem, "url" | "title">) => void
    /** Check if a page is favorited. */
    isFavorite: (url: string) => boolean
    /** Update cached title if it changed (self-healing). */
    refreshTitle: (url: string, newTitle: string) => void
    /** Reset store. */
    reset: () => void
}

/** The list the server has: what is on screen returns to it when a change is not saved. */
let confirmed: FavoriteItem[] = []
let saving: Promise<void> = Promise.resolve()

/**
 * Saves replace the whole list, so they go one by one and the last one wins.
 * `quiet` is for a change the user did not make: it stays on screen and goes with the next save.
 */
function persistToServer(items: FavoriteItem[], quiet = false) {
    const generation = getSessionGeneration()
    const isLatest = () => isCurrentSession(generation) && useFavoritesStore.getState().items === items
    saving = saving.then(async () => {
        // A newer list waits behind this one and holds its change too.
        if (!isLatest()) return
        try {
            await api.preferences.saveFavorites(items)
            if (isCurrentSession(generation)) confirmed = items
        } catch (err) {
            console.error("Failed to save favorites:", err)
            if (quiet || !isLatest()) return
            useFavoritesStore.setState({ items: confirmed })
            toast.error("Не удалось сохранить избранное. Изменение отменено.")
        }
    })
}

export const useFavoritesStore = create<FavoritesState>()((set, get) => ({
    items: [],
    isLoaded: false,

    load: (items) => {
        confirmed = items ?? []
        set({ items: confirmed, isLoaded: true })
    },

    addFavorite: (item) => {
        const { items } = get()
        // Already exists — noop
        if (items.some((f) => f.url === item.url)) {
            return
        }
        if (items.length >= MAX_FAVORITES) {
            return // caller should show toast
        }
        const newItem: FavoriteItem = {
            ...item,
            addedAt: new Date().toISOString(),
        }
        const next = [...items.filter((f) => f.pinned), newItem, ...items.filter((f) => !f.pinned)]
        set({ items: next })
        persistToServer(next)
    },

    removeFavorite: (url) => {
        const next = get().items.filter((f) => f.url !== url)
        set({ items: next })
        persistToServer(next)
    },

    setPinned: (url, pinned) => {
        const { items } = get()
        const item = items.find((f) => f.url === url)
        if (!item || Boolean(item.pinned) === pinned) return

        const others = items.filter((f) => f.url !== url)
        const top = others.filter((f) => f.pinned)
        const rest = others.filter((f) => !f.pinned)
        if (pinned) {
            top.push({ ...item, pinned: true })
        } else {
            const older = rest.findIndex((f) => f.addedAt < item.addedAt)
            rest.splice(older === -1 ? rest.length : older, 0, { url, title: item.title, addedAt: item.addedAt })
        }
        const next = [...top, ...rest]
        set({ items: next })
        persistToServer(next)
    },

    toggleFavorite: (item) => {
        const { isFavorite, addFavorite, removeFavorite } = get()
        if (isFavorite(item.url)) {
            removeFavorite(item.url)
        } else {
            addFavorite(item)
        }
    },

    isFavorite: (url) => get().items.some((f) => f.url === url),

    refreshTitle: (url, newTitle) => {
        const { items } = get()
        const idx = items.findIndex((f) => f.url === url)
        if (idx === -1 || items[idx].title === newTitle) return

        const next = items.map((f, i) =>
            i === idx ? { ...f, title: newTitle } : f,
        )
        set({ items: next })
        persistToServer(next, true)
    },

    reset: () => set({ items: [], isLoaded: false }),
}))

registerScopedStore(useFavoritesStore)
