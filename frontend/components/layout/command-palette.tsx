// frontend/components/layout/command-palette.tsx
"use client"

import { useProcessingNavigation } from "@/hooks/useProcessings"

/**
 * Command Palette (Ctrl+K) — global search and quick-action dialog.
 *
 * UX modeled after Linear/Raycast/VS Code Command Palette:
 * - **Zero-state** (empty query): contextual actions → favorites, with a command for the open page → recent items
 * - **Search-state** (typing): matching navigation, create shortcuts, reports, then records the server finds
 * - **Calc-state** (math expression): inline calculator with copy-to-clipboard
 * - **Data-search** (">prefix"): records only, without navigation
 * - **URL-state** (internal path or same-origin URL): open a page in an app tab
 * - **Preview** (ArrowRight on search result): side panel with entity details
 *
 * Built on shadcn/ui <Command> (cmdk) + <Dialog>.
 * Mounted once in AppShell — available from any screen.
 */

import { useShallow } from "zustand/react/shallow"
import { usePermissions } from "@/hooks/use-permissions"
import { allowed, entryAllowed, withEntityPermissions } from "@/lib/navigation-access"
import {
  Calculator,
  ChevronRight,
  CircleAlert,
  Clock,
  Copy,
  Equal,
  Eye,
  Keyboard,
  Link2,
  Loader2,
  Star,
  StarOff,
  Zap,
} from "lucide-react"
import { useRouter } from "next/navigation"
import * as React from "react"
import { toast } from "sonner"

import type { SearchResultItem } from "@/types/search"

import { EntityPreviewCard } from "@/components/shared/entity-preview-card"
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
  CommandShortcut,
} from "@/components/ui/command"
import { useFavorite } from "@/hooks/useFavorite"
import { useShortcut } from "@/hooks/useShortcut"
import { api } from "@/lib/api"
import { COMMAND_RECORD_PREFIX, commandFilter } from "@/lib/command-filter"
import {
  getTabIdFromHref,
  resolveCommandIntent,
} from "@/lib/command-intent"
import {
  COMMAND_SECTION_LABELS,
  getCommandNavItems,
  type CommandNavItem,
} from "@/lib/command-nav-items"
import { getEntityIcon, getRouteIcon } from "@/lib/entity-icon"
import { parseEntityTypeFromUrl } from "@/lib/entity-url"
import { formatCombo } from "@/lib/keyboard-utils"
import { resolveTitleFromUrl } from "@/lib/tab-utils"
import { cn } from "@/lib/utils"
import { useCommandPaletteStore } from "@/stores/useCommandPaletteStore"
import { useFavoritesStore } from "@/stores/useFavoritesStore"
import { withEntityOptions } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useRecentStore } from "@/stores/useRecentStore"
import { runShortcut } from "@/stores/useShortcutStore"
import { useTabsStore } from "@/stores/useTabsStore"

// ── Constants ───────────────────────────────────────────────────────────

const _maxRecentInPalette = 7
const _maxFavoritesInPalette = 7
const _favoriteCommandWords = "добавить в избранное убрать из избранного"
const _searchDebounceMs = 300
const _minSearchLength = 2
/** Text that may still turn out to be a page name goes to the server a letter later. */
const _minMixedSearchLength = 3

/** Minimum viewport width for preview panel (desktop-only). */
const _minPreviewWidth = 1024

const _noResults: SearchResultItem[] = []

/** UUID v4/v7 pattern — guards preview to entity detail pages only. */
const _uuidRe = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

// ── Preview target type ─────────────────────────────────────────────────

interface PreviewTarget {
  entityType: string
  entityKey: string
  entityId: string
}

// ── Collapsible Command Group ─────────────────────────────────────────

/**
 * A cmdk-compatible collapsible group. When collapsed, children
 * (CommandItems) are not rendered → cmdk skips them in keyboard nav.
 * Expanded by default.
 */
function CollapsibleCommandGroup({
  heading,
  children,
  defaultOpen = true,
}: {
  heading: string
  children: React.ReactNode
  defaultOpen?: boolean
}) {
  const [open, setOpen] = React.useState(defaultOpen)

  return (
    // An open group whose items are all filtered out leaves no heading behind.
    <div className={cn("overflow-hidden p-1 text-foreground", open && "[&:not(:has([cmdk-item]))]:hidden")} cmdk-group="">
      <button
        type="button"
        onClick={() => setOpen((prev) => !prev)}
        className="flex w-full items-center gap-1 px-2 py-1.5 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors select-none"
        // Prevent cmdk from treating this as an item selection
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault()
            e.stopPropagation()
            setOpen((prev) => !prev)
          }
        }}
        tabIndex={-1}
      >
        <ChevronRight
          className={cn(
            "h-3 w-3 shrink-0 transition-transform duration-150",
            open && "rotate-90",
          )}
        />
        {heading}
      </button>
      {open && (
        <div cmdk-group-items="">
          {children}
        </div>
      )}
    </div>
  )
}

// ── Component ───────────────────────────────────────────────────────────

export function CommandPalette() {
  const router = useRouter()
  const isOpen = useCommandPaletteStore((s) => s.isOpen)
  const setOpen = useCommandPaletteStore((s) => s.setOpen)

  const openTab = useTabsStore((s) => s.openTab)

  // We read version to trigger re-render when actions change
  useCommandPaletteStore((s) => s.version)

  const contextActions = useCommandPaletteStore.getState().getAllActions()
  const favorites = useFavoritesStore((s) => s.items)
  const recent = useRecentStore((s) => s.items)
  const metadata = useMetadataStore(useShallow((state) => ({ entities: state.entities, byKey: state.byKey, byRoute: state.byRoute, loaded: state.loaded })))
  const options = useOptionAccess()
  const permissions = usePermissions()
  // Lists the user may no longer open are left out; record links stay.
  const accessible = React.useCallback(<T extends { url: string }>(items: T[]) => withEntityOptions(
    withEntityPermissions(items, metadata.entities).filter((item) => allowed(item.permission, permissions.has)),
    metadata,
    options,
  ), [metadata, options, permissions])
  const recentItems = React.useMemo(() => accessible(recent), [accessible, recent])
  const favoriteItems = React.useMemo(() => accessible(favorites), [accessible, favorites])
  const activeTab = useTabsStore((s) => s.tabs.find((tab) => tab.id === s.activeTabId))
  const currentFavorite = useFavorite(activeTab)

  // ── Search input state (controlled) ─────────────────────────────────

  const [search, setSearch] = React.useState("")
  const inputRef = React.useRef<HTMLInputElement>(null)

  const commandIntent = React.useMemo(
    () => resolveCommandIntent(
      search,
      typeof window === "undefined" ? null : window.location.origin,
    ),
    [search],
  )

  // ── Preview panel state ─────────────────────────────────────────────

  const [previewTarget, setPreviewTarget] = React.useState<PreviewTarget | null>(null)

  // Desktop gate: only show preview on wide screens
  const [isDesktop, setIsDesktop] = React.useState(false)

  React.useEffect(() => {
    const check = () => setIsDesktop(window.innerWidth >= _minPreviewWidth)
    check()
    window.addEventListener("resize", check)
    return () => window.removeEventListener("resize", check)
  }, [])

  // Reset search and preview when palette opens/closes
  React.useEffect(() => {
    if (!isOpen) {
      setSearch("")
      setPreviewTarget(null)
    }
  }, [isOpen])

  // Close preview when search changes
  React.useEffect(() => {
    setPreviewTarget(null)
  }, [search])

  // ── Global data search (debounced) ──────────────────────────────────

  // Records only: user typed ">" prefix (e.g. ">ООО" or ">GR-SEED")
  const isDataSearchMode = commandIntent.type === "data-search"
  // Plain text looks for records too, below the pages it matches.
  const typedQuery = commandIntent.type === "data-search" || commandIntent.type === "text-search" ? commandIntent.query : ""
  const dataSearchQuery = typedQuery.length >= (isDataSearchMode ? _minSearchLength : _minMixedSearchLength)
    ? typedQuery
    : ""

  // Kept with their query: an answer to an earlier text is never offered for the current one.
  const [found, setFound] = React.useState<{ query: string; items: SearchResultItem[] }>({ query: "", items: _noResults })
  const isSearching = found.query !== dataSearchQuery
  const searchResults = isSearching ? _noResults : found.items

  React.useEffect(() => {
    if (!dataSearchQuery) {
      setFound({ query: "", items: _noResults })
      return
    }

    let current = true
    const finish = (items: SearchResultItem[]) => {
      if (current) setFound({ query: dataSearchQuery, items })
    }
    const timer = setTimeout(() => {
      api.search.query(dataSearchQuery).then((res) => finish(res.results ?? _noResults), () => finish(_noResults))
    }, _searchDebounceMs)

    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [dataSearchQuery])

  // Group search results by entityName for display
  const groupedResults = React.useMemo(() => {
    const groups = new Map<string, SearchResultItem[]>()
    for (const item of searchResults) {
      const existing = groups.get(item.entityName) ?? []
      existing.push(item)
      groups.set(item.entityName, existing)
    }
    return groups
  }, [searchResults])

  // ── Calculator ──────────────────────────────────────────────────────

  const calcResult = commandIntent.type === "calculator"
    ? commandIntent.result
    : null

  const handleCopyResult = React.useCallback(() => {
    if (!calcResult) return
    // Copy raw numeric value (not formatted) for paste into other fields
    navigator.clipboard.writeText(String(calcResult.value))
    toast.success("Скопировано в буфер обмена", {
      description: calcResult.formatted,
    })
    setOpen(false)
  }, [calcResult, setOpen])

  // Build nav items (memoized since metadata rarely changes)
  const { commands: processingCommands } = useProcessingNavigation()
  const navItems = React.useMemo<CommandNavItem[]>(() => {
    return getCommandNavItems(metadata, options)
      .filter(item => entryAllowed(item, metadata.entities, permissions.has))
      .concat(processingCommands)
  }, [metadata, options, permissions, processingCommands])
  // Recalculate when palette opens (metadata might have loaded since last open)

  // ── Navigation handler ──────────────────────────────────────────────

  const navigateTo = React.useCallback(
    (url: string, title: string) => {
      const result = openTab({ id: getTabIdFromHref(url), title, url })
      if (result.warning) toast.warning(result.warning)
      router.push(url)
      setOpen(false)
    },
    [openTab, router, setOpen],
  )

  // ── Keyboard shortcut: Ctrl+K ───────────────────────────────────────

  const handleToggle = React.useCallback(() => {
    useCommandPaletteStore.getState().toggle()
  }, [])

  useShortcut(
    "general.command-palette",
    "mod+k",
    "Командная строка",
    "general",
    handleToggle,
  )

  const handleOpenUrl = React.useCallback(() => {
    const currentUrl = `${window.location.pathname}${window.location.search}${window.location.hash}`
    setSearch(currentUrl)
    setOpen(true)
    requestAnimationFrame(() => inputRef.current?.select())
  }, [setOpen])

  useShortcut(
    "nav.open-url",
    "mod+l",
    "Открыть страницу по ссылке",
    "navigation",
    handleOpenUrl,
  )

  // ── Preview activation via ArrowRight ─────────────────────────────────
  // cmdk manages highlighted state internally via data-selected attribute.
  // We read it from the DOM instead of tracking React state, because cmdk
  // keyboard navigation does NOT fire onFocus/onMouseEnter on items.

  const searchResultsRef = React.useRef<SearchResultItem[]>(searchResults)
  searchResultsRef.current = searchResults

  /**
   * Resolve PreviewTarget from the currently selected cmdk item.
   * Handles three value prefixes:
   *   - "record:<id> ..."  → lookup in searchResults
   *   - "fav:<url> ..."    → parse entityKey and UUID from the URL
   *   - "recent:<title>..." → parse entityKey from URL, extract UUID
   */
  const resolvePreviewFromCmdk = React.useCallback(
    (dataValue: string): PreviewTarget | null => {
      const getMetadata = useMetadataStore.getState().getEntity

      // 1) Global data search results
      if (dataValue.startsWith(COMMAND_RECORD_PREFIX)) {
        const match = searchResultsRef.current.find((item) =>
          dataValue.includes(item.entityId),
        )
        if (!match) return null
        return {
          entityType: match.entityType,
          entityKey: match.entityKey,
          entityId: match.entityId,
        }
      }

      // 2) Favorites — only record pages have a preview
      if (dataValue.startsWith("fav:")) {
        const url = dataValue.slice("fav:".length).split(" ", 1)[0]
        const entityId = recordIdFromUrl(url)
        const entityKey = parseEntityTypeFromUrl(url)
        const meta = entityKey ? getMetadata(entityKey) : undefined
        if (!entityId || !entityKey || !meta) return null
        return { entityType: meta.type, entityKey, entityId }
      }

      // 3) Recent — RecentItem has url + entityType (entity key, optional)
      if (dataValue.startsWith("recent:")) {
        const recent = recentItems.find((r) => {
          const segments = r.url.split("/")
          const uuid = segments[segments.length - 1]
          // Only match detail pages (valid UUID), skip list pages
          return uuid && _uuidRe.test(uuid) && dataValue.includes(uuid)
        })
        if (!recent) return null
        const entityKey =
          recent.entityType ?? parseEntityTypeFromUrl(recent.url)
        if (!entityKey) return null
        const meta = getMetadata(entityKey)
        if (!meta) return null
        const segments = recent.url.split("/")
        const entityId = segments[segments.length - 1]
        if (!entityId || !_uuidRe.test(entityId)) return null
        return {
          entityType: meta.type,
          entityKey,
          entityId,
        }
      }

      return null
    },
    [recentItems],
  )

  // Ref avoids adding previewTarget to handleKeyDown deps (keeps callback stable).
  const previewOpenRef = React.useRef(false)
  previewOpenRef.current = previewTarget !== null

  const handleKeyDown = React.useCallback(
    (e: React.KeyboardEvent) => {
      // Open preview for the current item
      if (e.key === "ArrowRight" && isDesktop) {
        const selectedEl = document.querySelector<HTMLElement>(
          '[cmdk-item][data-selected="true"]',
        )
        if (!selectedEl) return

        const value = selectedEl.getAttribute("data-value") ?? ""
        const target = resolvePreviewFromCmdk(value)
        if (!target) return

        e.preventDefault()
        setPreviewTarget(target)
      }

      // Auto-update preview on ↑/↓ when preview panel is already open.
      // cmdk processes arrow keys in the same tick but DOM updates after,
      // so we use rAF to read the new data-selected element.
      if (
        (e.key === "ArrowUp" || e.key === "ArrowDown") &&
        previewOpenRef.current
      ) {
        requestAnimationFrame(() => {
          const selectedEl = document.querySelector<HTMLElement>(
            '[cmdk-item][data-selected="true"]',
          )
          if (!selectedEl) return
          const value = selectedEl.getAttribute("data-value") ?? ""
          const target = resolvePreviewFromCmdk(value)
          if (target) setPreviewTarget(target)
        })
      }
    },
    [isDesktop, resolvePreviewFromCmdk],
  )

  // ── Escape hierarchy: close preview first, then dialog ────────────────
  // Uses Radix onEscapeKeyDown — fires before Dialog closes, so we can
  // call preventDefault() to keep the dialog open.

  const handleEscapeKeyDown = React.useCallback(
    (e: KeyboardEvent) => {
      if (previewTarget) {
        e.preventDefault()
        setPreviewTarget(null)
      }
    },
    [previewTarget],
  )

  // ── Determine what to show ────────────────────────────────────────────

  const hasContextActions = contextActions.length > 0
  const query = search.trim().toLowerCase()
  // The newest ones until something is typed, then every one with the typed words in its title.
  const shownFavorites = query
    ? favoriteItems.filter(({ title }) => query.split(/\s+/).every((word) => title.toLowerCase().includes(word)))
    : favoriteItems.slice(0, _maxFavoritesInPalette)
  const hasFavorites = shownFavorites.length > 0
  // Matched by the start of a word, not fuzzily: a search for a page must not end in this command.
  const showFavoriteCommand = currentFavorite.canToggle
    && (!query || (query.length >= 3 && ` ${_favoriteCommandWords}`.includes(` ${query}`)))
  const hasRecent = recentItems.length > 0
  const showPreview = previewTarget !== null && isDesktop
  const isUrlMode = commandIntent.type === "internal-url"
    || commandIntent.type === "external-url"
    || commandIntent.type === "invalid-url"

  // Group nav items by section for search results
  const navBySection = React.useMemo(() => {
    const grouped = new Map<CommandNavItem["section"], CommandNavItem[]>()
    for (const item of navItems) {
      const existing = grouped.get(item.section) ?? []
      existing.push(item)
      grouped.set(item.section, existing)
    }
    return grouped
  }, [navItems])

  // The command for the open page is never the first row while there is something to go to:
  // Ctrl+K and Enter must open a page, not change the bookmarks.
  const favoritesPlace = isDataSearchMode || isUrlMode || (!hasFavorites && !showFavoriteCommand)
    ? undefined
    : hasFavorites ? "first" : hasContextActions || hasRecent ? "after-recent" : "last"
  const favoritesGroup = favoritesPlace && (
    <CollapsibleCommandGroup heading="Избранное">
      {shownFavorites.map((fav) => {
        const IconComponent = getRouteIcon(fav.url)
        const hasPreview = isDesktop && recordIdFromUrl(fav.url) !== undefined
        return (
          <CommandItem
            key={`fav:${fav.url}`}
            value={`fav:${fav.url} ${fav.title}`}
            onSelect={() => navigateTo(fav.url, fav.title)}
            className="group/fav"
          >
            <IconComponent className="mr-2 h-3.5 w-3.5 text-muted-foreground" />
            <span className="truncate">{fav.title}</span>
            {/* Preview hint — only for record pages */}
            {hasPreview && (
              <span className="ml-auto flex items-center gap-1 text-[10px] shrink-0 transition-opacity opacity-0 group-data-[selected=true]/fav:opacity-60 text-muted-foreground">
                <Eye className="h-3 w-3" />
                →
              </span>
            )}
            <button
              className={cn(
                "flex h-5 w-5 shrink-0 items-center justify-center rounded-sm opacity-0 transition-opacity group-data-[selected=true]/fav:opacity-100 hover:bg-muted",
                !hasPreview && "ml-auto",
              )}
              aria-label="Убрать из избранного"
              onMouseDown={(e) => {
                // Prevent cmdk from stealing focus / triggering onSelect
                e.preventDefault()
                e.stopPropagation()
                useFavoritesStore.getState().removeFavorite(fav.url)
                toast.success("Убрано из избранного")
              }}
            >
              <StarOff className="h-3 w-3 text-muted-foreground" />
            </button>
          </CommandItem>
        )
      })}
      {showFavoriteCommand && (
        <CommandItem
          value={`bookmark-page ${_favoriteCommandWords}`}
          onSelect={() => {
            currentFavorite.toggle()
            setOpen(false)
          }}
        >
          {currentFavorite.isFavorite
            ? <StarOff className="mr-2 h-3.5 w-3.5 text-muted-foreground" />
            : <Star className="mr-2 h-3.5 w-3.5 text-muted-foreground" />}
          <span className="truncate">
            {currentFavorite.isFavorite
              ? `Убрать «${activeTab?.title}» из избранного`
              : `Добавить «${activeTab?.title}» в избранное`}
          </span>
        </CommandItem>
      )}
    </CollapsibleCommandGroup>
  )

  return (
    <CommandDialog
      open={isOpen}
      onOpenChange={setOpen}
      onEscapeKeyDown={handleEscapeKeyDown}
      filter={commandFilter}
      dialogClassName={cn(
        "transition-all duration-200",
        showPreview && "sm:max-w-[820px]",
      )}
    >
      <div className={cn("flex", showPreview && "divide-x")}>
        {/* ── Left column: Command list ──────────────────────── */}
        <div className={cn("flex-1 min-w-0", showPreview && "max-w-[500px]")} onKeyDown={handleKeyDown}>
          <CommandInput
            ref={inputRef}
            placeholder="Раздел, запись, команда, ссылка или выражение…"
            value={search}
            onValueChange={setSearch}
          />
          <CommandList className="max-h-[400px]">
            {!isUrlMode && !calcResult && !isSearching && searchResults.length === 0 && (
              <CommandEmpty>
                <div className="flex flex-col items-center gap-2 py-4">
                  <span className="text-sm text-muted-foreground">Ничего не найдено</span>
                  <span className="text-xs text-muted-foreground/70">
                    Попробуйте другой запрос
                  </span>
                </div>
              </CommandEmpty>
            )}

            {/* ── Internal URL result or actionable URL error ──────────── */}
            {commandIntent.type === "internal-url" && (
              <CommandGroup heading="Ссылка" forceMount>
                <CommandItem
                  forceMount
                  value={`url:${commandIntent.href}`}
                  onSelect={() => navigateTo(
                    commandIntent.href,
                    resolveTitleFromUrl(commandIntent.pathname),
                  )}
                >
                  <Link2 className="text-muted-foreground" />
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span>Открыть страницу</span>
                    <span className="truncate text-xs text-muted-foreground">
                      {commandIntent.href}
                    </span>
                  </div>
                  <CommandShortcut>Enter</CommandShortcut>
                </CommandItem>
              </CommandGroup>
            )}

            {commandIntent.type === "external-url" && (
              <CommandGroup heading="Ссылка" forceMount>
                <CommandItem forceMount disabled value={`external-url:${commandIntent.value}`}>
                  <CircleAlert className="text-destructive" />
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span>Ссылка ведёт за пределы Metapus</span>
                    <span className="truncate text-xs text-muted-foreground">
                      Вставьте ссылку на страницу Metapus.
                    </span>
                  </div>
                </CommandItem>
              </CommandGroup>
            )}

            {commandIntent.type === "invalid-url" && (
              <CommandGroup heading="Ссылка" forceMount>
                <CommandItem forceMount disabled value={`invalid-url:${commandIntent.value}`}>
                  <CircleAlert className="text-destructive" />
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span>Ссылка не распознана</span>
                    <span className="truncate text-xs text-muted-foreground">
                      Проверьте адрес страницы.
                    </span>
                  </div>
                </CommandItem>
              </CommandGroup>
            )}

            {/* ── Calculator result ─────────────────────────────────────── */}
            {calcResult && (
              <CommandGroup heading="Калькулятор" forceMount>
                <CommandItem
                  forceMount
                  value={`calc:${search}`}
                  onSelect={handleCopyResult}
                  className="flex items-center gap-3"
                >
                  <Calculator className="h-4 w-4 text-muted-foreground" />
                  <span className="text-sm text-muted-foreground">{search}</span>
                  <Equal className="h-3 w-3 text-muted-foreground/60" />
                  <span className="text-lg font-semibold tabular-nums">
                    {calcResult.formatted}
                  </span>
                  <span className="ml-auto flex items-center gap-1 text-[10px] text-muted-foreground/60">
                    <Copy className="h-3 w-3" />
                    Enter
                  </span>
                </CommandItem>
              </CommandGroup>
            )}

            {/* ── Zero-state: Contextual Actions (hidden in data search mode) */}
            {hasContextActions && !isDataSearchMode && !isUrlMode && (
              <CommandGroup heading="Действия">
                {contextActions.map((action) => (
                  <CommandItem
                    key={action.id}
                    value={`action:${action.id} ${action.label}`}
                    onSelect={() => {
                      action.action()
                      setOpen(false)
                    }}
                  >
                    {action.icon ? (
                      <action.icon className="mr-2 h-4 w-4 text-muted-foreground" />
                    ) : (
                      <Zap className="mr-2 h-4 w-4 text-muted-foreground" />
                    )}
                    <span>{action.label}</span>
                    {action.shortcut && (
                      <CommandShortcut>{action.shortcut.join("+")}</CommandShortcut>
                    )}
                  </CommandItem>
                ))}
              </CommandGroup>
            )}

            {/* ── Zero-state: Favorites (hidden in data search mode) ── */}
            {favoritesPlace === "first" && (
              <>
                {hasContextActions && <CommandSeparator />}
                {favoritesGroup}
              </>
            )}

            {/* ── Zero-state: Recent Items (hidden in data search mode) */}
            {hasRecent && !isDataSearchMode && !isUrlMode && (
              <>
                {(hasContextActions || hasFavorites) && <CommandSeparator />}
                <CollapsibleCommandGroup heading="Недавние">
                  {recentItems.slice(0, _maxRecentInPalette).map((recent) => {
                    const IconComponent = getEntityIcon(recent.entityType ?? "")
                    // Extract UUID from URL for cmdk value (needed for preview resolution)
                    const urlSegments = recent.url.split("/")
                    const entityUuid = urlSegments[urlSegments.length - 1]
                    return (
                      <CommandItem
                        key={`recent:${recent.url}`}
                        value={`recent:${entityUuid} ${recent.title} ${recent.entityType ?? ""}`}
                        onSelect={() => navigateTo(recent.url, recent.title)}
                        className="group/recent"
                      >
                        <Clock className="mr-2 h-3.5 w-3.5 text-muted-foreground" />
                        <IconComponent className="mr-1.5 h-3.5 w-3.5 text-muted-foreground" />
                        <span className="truncate">{recent.title}</span>
                        {/* Preview hint — only for entity detail pages (valid UUID) */}
                        {isDesktop && _uuidRe.test(entityUuid) && (
                          <span className="ml-auto flex items-center gap-1 text-[10px] shrink-0 transition-opacity opacity-0 group-data-[selected=true]/recent:opacity-60 text-muted-foreground">
                            <Eye className="h-3 w-3" />
                            →
                          </span>
                        )}
                        <span className={cn(
                          "text-[10px] text-muted-foreground/60",
                          isDesktop ? "" : "ml-auto",
                        )}>
                          {formatCompactTime(recent.visitedAt)}
                        </span>
                      </CommandItem>
                    )
                  })}
                </CollapsibleCommandGroup>
              </>
            )}

            {favoritesPlace === "after-recent" && (
              <>
                <CommandSeparator />
                {favoritesGroup}
              </>
            )}

            {/* ── Search-state: Navigation items by section (hidden in data search mode) */}
            {!isDataSearchMode && !isUrlMode && <CommandSeparator />}
            {!isDataSearchMode && !isUrlMode && (["navigate", "create", "report", "system"] as const).map((section) => {
              const items = navBySection.get(section) ?? []
              const isSystem = section === "system"
              if (items.length === 0 && !isSystem) return null
              return (
                <CollapsibleCommandGroup key={section} heading={COMMAND_SECTION_LABELS[section]}>
                  {items.map((item) => (
                    <CommandItem
                      key={item.id}
                      value={`${item.id} ${item.label} ${item.keywords}`}
                      onSelect={() => navigateTo(item.url, item.label)}
                      keywords={[item.keywords]}
                    >
                      <item.icon className="mr-2 h-4 w-4 text-muted-foreground" />
                      <span>{item.label}</span>
                    </CommandItem>
                  ))}
                  {isSystem && (
                    <CommandItem
                      value="sys:shortcuts Горячие клавиши"
                      keywords={["горячие клавиши сочетания хоткеи помощь справка help shortcuts hotkeys keyboard"]}
                      onSelect={() => {
                        setOpen(false)
                        runShortcut("general.help")
                      }}
                    >
                      <Keyboard className="mr-2 h-4 w-4 text-muted-foreground" />
                      <span>Горячие клавиши</span>
                      <CommandShortcut>{formatCombo("mod+/")}</CommandShortcut>
                    </CommandItem>
                  )}
                </CollapsibleCommandGroup>
              )
            })}

            {favoritesPlace === "last" && favoritesGroup}

            {/* ── Records: below the pages, so a late answer does not move the selected row ── */}
            {searchResults.length > 0 && (
              <>
                {Array.from(groupedResults.entries()).map(([entityName, items]) => {
                  const entityMeta = useMetadataStore.getState().getEntityByName(entityName)
                  const heading = entityMeta?.presentation.plural ?? entityName
                  return (
                    <CommandGroup key={`search:${entityName}`} heading={heading}>
                      {items.map((item) => {
                        const IconComponent = getEntityIcon(item.entityKey)
                        return (
                          <CommandItem
                            key={`search:${item.entityId}`}
                            value={`${COMMAND_RECORD_PREFIX}${item.entityId} ${item.title}`}
                            onSelect={() => navigateTo(item.url, item.title)}
                            className="group/search"
                          >
                            <IconComponent className="mr-2 h-3.5 w-3.5 text-muted-foreground" />
                            <span className="truncate">{item.title}</span>
                            {item.subtitle && (
                              <span className="ml-1 text-xs text-muted-foreground">
                                {item.subtitle}
                              </span>
                            )}
                            {/* Preview hint — visible on desktop when item is selected by cmdk */}
                            {isDesktop && (
                              <span className="ml-auto flex items-center gap-1 text-[10px] shrink-0 transition-opacity opacity-0 group-data-[selected=true]/search:opacity-60 text-muted-foreground">
                                <Eye className="h-3 w-3" />
                                →
                              </span>
                            )}
                          </CommandItem>
                        )
                      })}
                    </CommandGroup>
                  )
                })}
              </>
            )}

            {/* ── Search loading indicator ────────────────────────────── */}
            {isSearching && dataSearchQuery && (
              <div className="flex items-center justify-center gap-2 py-4 text-sm text-muted-foreground" cmdk-loading="">
                <Loader2 className="h-4 w-4 animate-spin" />
                <span>Поиск…</span>
              </div>
            )}
          </CommandList>
        </div>

        {/* ── Right column: Preview panel ────────────────────── */}
        {showPreview && previewTarget && (
          <div className="w-[320px] shrink-0 border-l bg-muted/20">
            <EntityPreviewCard
              entityType={previewTarget.entityType}
              entityKey={previewTarget.entityKey}
              entityId={previewTarget.entityId}
              onNavigate={navigateTo}
            />
          </div>
        )}
      </div>
    </CommandDialog>
  )
}

// ── Helpers ─────────────────────────────────────────────────────────────

/** The record a catalog or document page shows; undefined for lists and other pages. */
function recordIdFromUrl(url: string): string | undefined {
  const [section, , id, ...rest] = url.split("/").filter(Boolean)
  if ((section !== "catalogs" && section !== "documents") || rest.length > 0) return undefined
  return id && _uuidRe.test(id) ? id : undefined
}

function formatCompactTime(iso: string): string {
  const now = Date.now()
  const then = new Date(iso).getTime()
  const diffMin = Math.floor((now - then) / 60_000)

  if (diffMin < 1) return "сейчас"
  if (diffMin < 60) return `${diffMin}м`

  const diffHours = Math.floor(diffMin / 60)
  if (diffHours < 24) return `${diffHours}ч`

  const diffDays = Math.floor(diffHours / 24)
  if (diffDays === 1) return "вчера"
  if (diffDays < 7) return `${diffDays}д`

  return new Date(iso).toLocaleDateString("ru-RU", {
    day: "numeric",
    month: "short",
  })
}
