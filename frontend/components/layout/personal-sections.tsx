// frontend/components/layout/personal-sections.tsx
"use client"

import { useMemo, useRef } from "react"
import { Clock, MoreHorizontal, Pin, PinOff, Star, StarOff } from "lucide-react"
import { toast } from "sonner"

import { rowActionClass, type ResolvedNavSection, type ResolvedSectionItem } from "@/components/layout/section-panel"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { useAccessibleLinks } from "@/hooks/useAccessibleLinks"
import { useFavorite } from "@/hooks/useFavorite"
import { getRouteIcon } from "@/lib/entity-icon"
import { groupRecentByDay, type VisitSnapshot } from "@/lib/recent-visits"
import { cn } from "@/lib/utils"
import { useFavoritesStore } from "@/stores/useFavoritesStore"
import { useRecentStore } from "@/stores/useRecentStore"
import { useUserPrefsStore } from "@/stores/useUserPrefsStore"
import type { FavoriteItem } from "@/types/user-prefs"

export const FAVORITES_BUTTON_ID = "nav-favorites"

/** The star of a recent page: always in sight on a favourite one. */
function RecentStar({ url, title, touch }: { url: string; title: string; touch: boolean }) {
  const { isFavorite, canToggle, toggle } = useFavorite({ id: url, title })
  if (!canToggle) return null
  const label = isFavorite ? `Убрать «${title}» из избранного` : `Добавить «${title}» в избранное`
  return (
    <button type="button" onClick={toggle} aria-label={label} title={label} className={rowActionClass(touch, isFavorite)}>
      <Star aria-hidden className={cn("size-4", isFavorite && "fill-current text-[hsl(var(--palette-yellow))]")} />
    </button>
  )
}

const actionsButtons = () => Array.from(document.querySelectorAll<HTMLElement>("[data-favorite-actions]"))

/** Pinning and removing, in words: the pin in the panel's header already holds the panel itself. */
function FavoriteActions({ item, touch }: { item: FavoriteItem; touch: boolean }) {
  // The row changes its place or goes away, and its button with it: the focus follows the
  // row, or takes the next one, so the keyboard stays in the list.
  const focusUrl = useRef(item.url)

  const togglePinned = () => {
    focusUrl.current = item.url
    useFavoritesStore.getState().setPinned(item.url, !item.pinned)
  }
  const remove = () => {
    const urls = actionsButtons().map((button) => button.dataset.favoriteActions!)
    const index = urls.indexOf(item.url)
    focusUrl.current = urls[index + 1] ?? urls[index - 1] ?? ""
    useFavoritesStore.getState().removeFavorite(item.url)
    toast.success("Убрано из избранного")
  }
  const restoreFocus = (e: Event) => {
    const target = actionsButtons().find((button) => button.dataset.favoriteActions === focusUrl.current)
      ?? document.getElementById(FAVORITES_BUTTON_ID)
    if (!target) return
    e.preventDefault()
    target.focus()
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button type="button" data-favorite-actions={item.url} aria-label={`Действия: ${item.title}`} title="Действия" className={rowActionClass(touch)}>
          <MoreHorizontal aria-hidden className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56" onCloseAutoFocus={restoreFocus}>
        <DropdownMenuItem className={cn("gap-2", touch && "min-h-11")} onSelect={togglePinned}>
          {item.pinned ? <PinOff aria-hidden className="size-4" /> : <Pin aria-hidden className="size-4" />}
          {item.pinned ? "Открепить" : "Закрепить сверху"}
        </DropdownMenuItem>
        <DropdownMenuItem className={cn("gap-2", touch && "min-h-11")} onSelect={remove}>
          <StarOff aria-hidden className="size-4" />
          Убрать из избранного
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function favoriteItem(item: FavoriteItem): ResolvedSectionItem {
  return {
    title: item.title,
    url: item.url,
    exact: true,
    icon: getRouteIcon(item.url),
    action: (touch) => <FavoriteActions item={item} touch={touch} />,
  }
}

/** The user's own sections of the menu: the pages they visited and the ones they keep. */
export function usePersonalSections(visits: VisitSnapshot): { recent: ResolvedNavSection; favorites: ResolvedNavSection } {
  const accessible = useAccessibleLinks()
  const recentItems = useRecentStore((s) => s.items)
  const favoriteItems = useFavoritesStore((s) => s.items)
  const favoritesLoaded = useFavoritesStore((s) => s.isLoaded)
  const loadFailed = useUserPrefsStore((s) => s.loadFailed)

  const recent = useMemo((): ResolvedNavSection => ({
    title: "Недавнее",
    icon: Clock,
    empty: "Здесь появятся страницы, которые вы открывали",
    groups: groupRecentByDay(accessible(recentItems), visits).map(({ label, items }) => ({
      label,
      items: items.map(({ url, title }) => ({
        title,
        url,
        exact: true,
        icon: getRouteIcon(url),
        action: (touch) => <RecentStar url={url} title={title} touch={touch} />,
      })),
    })),
  }), [accessible, recentItems, visits])

  const favorites = useMemo((): ResolvedNavSection => {
    const items = accessible(favoriteItems)
    const pinned = items.filter((item) => item.pinned)
    return {
      title: "Избранное",
      icon: Star,
      empty: favoritesLoaded
        ? "В избранном пока пусто. Дважды щёлкните вкладку страницы или нажмите звезду в «Недавнем», чтобы добавить её сюда."
        : loadFailed ? "Не удалось загрузить избранное. Обновите страницу." : "Загрузка…",
      groups: [
        { label: "Закреплённые", items: pinned.map(favoriteItem) },
        // Without pinned pages the panel's own title says it all.
        { label: pinned.length > 0 ? "Остальные" : "", items: items.filter((item) => !item.pinned).map(favoriteItem) },
      ],
    }
  }, [accessible, favoriteItems, favoritesLoaded, loadFailed])

  return { recent, favorites }
}
