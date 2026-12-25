import { useCallback, useEffect } from "react"
import { toast } from "sonner"
import { getTabIdFromHref } from "@/lib/command-intent"
import { MAX_FAVORITES, useFavoritesStore } from "@/stores/useFavoritesStore"
import { isGuessedTitle, type Tab } from "@/stores/useTabsStore"

/** The home page is always at hand, and an unsaved record has no address of its own yet. */
function canBookmark(url: string): boolean {
  return url !== "/" && !url.endsWith("/new")
}

/**
 * The bookmark of a tab's page: a list, a record, a report, a processing.
 * The key is the page's path, as it is for tabs.
 */
export function useFavorite(tab: Pick<Tab, "id" | "title"> | undefined) {
  const url = getTabIdFromHref(tab?.id ?? "/")
  const title = tab?.title ?? ""
  // Saving replaces the whole list, so nothing may be added before the saved one is here.
  const isLoaded = useFavoritesStore((s) => s.isLoaded)
  const isFavorite = useFavoritesStore((s) => s.items.some((item) => item.url === url))

  const toggle = useCallback(() => {
    const { items, toggleFavorite, isFavorite: isSaved } = useFavoritesStore.getState()
    const saved = isSaved(url)
    if (!saved && items.length >= MAX_FAVORITES) {
      toast.error(`Максимум ${MAX_FAVORITES} избранных. Удалите неактуальные.`)
      return
    }
    toggleFavorite({ url, title })
    toast.success(saved ? "Убрано из избранного" : "Добавлено в избранное")
  }, [url, title])

  return { isFavorite, canToggle: isLoaded && canBookmark(url), toggle }
}

/**
 * Once an open page knows its real name, a bookmark saved with another title takes it.
 * A name still being typed into the form is not the record's yet.
 */
export function useFavoriteTitle(tab: Tab, isActive: boolean) {
  const url = getTabIdFromHref(tab.id)
  const title = isActive && !tab.isDirty && !isGuessedTitle(tab) ? tab.title : undefined
  const isFavorite = useFavoritesStore((s) => s.items.some((item) => item.url === url))

  useEffect(() => {
    if (isFavorite && title) useFavoritesStore.getState().refreshTitle(url, title)
  }, [isFavorite, url, title])
}
