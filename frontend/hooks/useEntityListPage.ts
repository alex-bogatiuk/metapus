"use client"

import type { FilterFieldMeta } from "@/components/shared/filter-config-dialog"
import { useDebouncedValue } from "@/hooks/useDebouncedValue"
import { useEntityFiltersMeta } from "@/hooks/useEntityFiltersMeta"
import { useLatestRequest } from "@/hooks/useLatestRequest"
import { useListSelection, type ListSelectionState } from "@/hooks/useListSelection"
import { useHasTabCache, useTabState } from "@/hooks/useTabState"
import { useUrlSort } from "@/hooks/useUrlSort"
import { buildFilterItems, indexFilterFields, restoreTypedFilters, PERIOD_FILTER_KEY, periodRange, isNullaryOperator, type FilterValues } from "@/lib/filter-utils"
import { loadedListQuery } from "@/lib/entity-list-cache"
import { normalizeListFields } from "@/lib/list-projection"
import { scopeKey } from "@/lib/auth-scope"
import { useAuthStore } from "@/stores/useAuthStore"
import {
  appendWindowPage,
  createEmptyWindow,
  createWindowFromPage,
  prependWindowPage,
  replaceWindowItems,
  type ListPageWindow,
} from "@/lib/list-window"
import { ApiError } from "@/lib/api"
import { createTabStateKey, useTabStateStore, type TabStateKey } from "@/stores/useTabStateStore"
import { useUserPrefsStore } from "@/stores/useUserPrefsStore"
import type { AdvancedFilterItem } from "@/types/common"
import { usePathname, useRouter, useSearchParams } from "next/navigation"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { useFieldMetadataRevision } from "@/stores/useOptionsStore"
import { toast } from "sonner"

const tabStateKeys = {
  focusedId: createTabStateKey<string | null>("entityList.focusedId"),
  focusedColumnKey: createTabStateKey<string | null>("entityList.focusedColumnKey"),
  searchQuery: createTabStateKey<string>("entityList.searchQuery"),
  filterValues: createTabStateKey<FilterValues | undefined>("entityList.filterValues"),
  selection: createTabStateKey<ListSelectionState>("entityList.selection"),
  windowSource: createTabStateKey<WindowSource | null>("entityList.windowSource"),
}

/** The request the window's rows answer. They stay on screen while the next one runs. */
interface WindowSource {
  /** Session and roles the rows were read with: rows never outlive them. */
  access: string
  query: string
  fields?: readonly string[]
}

// ── Types ───────────────────────────────────────────────────────────────

interface ListResponse<T> {
  items: T[]
  totalCount?: number | null
  nextCursor?: string
  prevCursor?: string
  hasMore?: boolean
  hasPrev?: boolean
  targetIndex?: number
}

interface EntityListApi<T> {
  list: (params?: {
    limit?: number
    search?: string
    orderBy?: string
    filter?: AdvancedFilterItem[]
    includeDeleted?: boolean
    after?: string
    before?: string
    around?: string
    skipCount?: boolean
    fields?: readonly string[]
  }) => Promise<ListResponse<T>>
}

interface UseEntityListPageOptions<T extends { id: string }> {
  tableActive: boolean
  /** Current view mode included in cache identity (table/kanban/calendar). */
  viewMode?: string
  /** Public list-row keys requested from the server; normalized deterministically. */
  fields?: readonly string[]
  windowState: TabStateKey<ListPageWindow<T>>
  /** Entity key for metadata & prefs (e.g. "GoodsReceipt", "currency"). */
  entityKey: string
  /** The entity is not in the metadata registry, so it has no filter fields to ask for. */
  withoutMetadata?: boolean
  /** API object with `list` method. */
  api: EntityListApi<T>
  /** Period field key for filter sidebar (e.g. "date"). Omit for catalogs without date filter. */
  periodField?: string
  /** Default limit for list queries. */
  limit?: number
  /** Derived filter fields translated by the caller's API fetcher. */
  additionalFilterFields?: readonly FilterFieldMeta[]
}

/**
 * The list's request without its page: the search, filters, sort and
 * deleted rows it was last loaded with. Views that read the list in their
 * own pages (kanban columns, a calendar month) ask the same thing.
 */
export interface AppliedListQuery {
  orderBy?: string
  filter?: AdvancedFilterItem[]
  includeDeleted?: boolean
  search?: string
}

interface UseEntityListPageReturn<T extends { id: string }> {
  items: T[]
  /** IDs currently present in the active loaded window. */
  windowIdSet: ReadonlySet<string>
  /** Increments on every primary fetch (not incremental pagination) for scroll reset tracking. */
  windowRevision: number
  /** Query the shown rows answer; the applied one may still be loading. */
  windowQuery: string | null
  /** Fields the shown rows were read with, while they differ from the requested ones. */
  heldFields: readonly string[] | undefined
  /** What the list was last loaded with; a new object on every reload. */
  appliedQuery: AppliedListQuery | null
  loading: boolean
  hasCachedItems: boolean
  refreshing: boolean
  loadingMore: boolean
  loadingPrev: boolean
  error: string | null
  refresh: () => void
  // Cursor pagination
  hasMore: boolean
  hasPrev: boolean
  revision: number
  loadMore: () => void
  loadPrev: () => void
  // Selection
  selectedIds: string[]
  selectedRecords: ReadonlyMap<string, T>
  isAllSelected: boolean
  isIndeterminate: boolean
  toggleItem: (id: string, shiftKey: boolean) => void
  selectRows: (ids: string[], mode: "replace" | "toggle") => void
  toggleAll: () => void
  // Virtual select-all (Gmail-style)
  selectAllByFilter: boolean
  excludedIds: string[]
  activateSelectAll: () => void
  clearSelection: () => void
  // Sorting
  sortColumn: string | null
  sortDirection: "asc" | "desc"
  handleSort: (column: string) => void
  setSort: (column: string, direction: "asc" | "desc") => void
  // Filters
  fieldsMeta: FilterFieldMeta[]
  fieldsMetaLoading: boolean
  /** Load the filter fields behind a nested reference. */
  openReference: (path: string) => Promise<void>
  isPrefsLoaded: boolean
  initialFilterValues: FilterValues
  handleFilterValuesChange: (values: FilterValues) => void
  /** Current resolved advanced filter items (for filter-based batch operations). */
  currentFilters: AdvancedFilterItem[]
  // Show deleted
  showDeleted: boolean
  toggleShowDeleted: () => void
  // Current row — independent of checkbox multi-select (1C CurrentRow).
  focusedId: string | null
  setFocusedId: (id: string | null) => void
  /** Click a row to make it current. Does not change checkbox selection. */
  handleRowClick: (item: T) => void
  /** Current list column (the last clicked cell). Used by Alt+F column filter. */
  focusedColumnKey: string | null
  setFocusedColumnKey: (key: string | null) => void
  handleCellClick: (item: T, columnKey: string) => void
  // Around / teleportation
  targetIndex: number | null
  /** One-shot request to scroll to and focus a freshly loaded target row. */
  revealTarget: { id: string } | null
  // In-place updates (avoids full list refresh)
  /** Replace matching items by ID in the current window & selection snapshot. */
  replaceItems: (updated: T[]) => void
  // Search
  /** Current search text (instant, not debounced). */
  searchQuery: string
  /** Update search text — triggers debounced refetch. */
  setSearchQuery: (q: string) => void
}

// A saved condition with an unknown field must never become an unfiltered request.
export function buildListQuery(values: FilterValues, fields: FilterFieldMeta[], periodField: string | undefined,
  orderBy: string | undefined, search: string, showDeleted: boolean): AppliedListQuery | null {
  const indexed = indexFilterFields(fields)
  const restored = restoreTypedFilters(values, fields)
  for (const [key, entry] of Object.entries(restored)) {
    if (!entry || (!isNullaryOperator(entry.operator) && (entry.value == null || entry.value === ""))) continue
    if (key === PERIOD_FILTER_KEY ? !periodRange(entry.value) : !indexed.has(key)) return null
  }
  const filter = buildFilterItems(restored, fields, periodField)
  return { orderBy, search: search || undefined, includeDeleted: showDeleted || undefined, filter: filter.length ? filter : undefined }
}

// ── Hook ────────────────────────────────────────────────────────────────

export function useEntityListPage<T extends { id: string }>(
  options: UseEntityListPageOptions<T>,
): UseEntityListPageReturn<T> {
  const { entityKey, api: entityApi, periodField, tableActive, viewMode = "table", limit = 100 } = options
  const listEntities = entityApi.list
  const requests = useLatestRequest()
  const authScope = useAuthStore((s) => `${s.generation}|${scopeKey(s.cacheScope)}`)
  const authRoles = useAuthStore((s) => {
    if (!s.user) return ""
    const roles = (s.user.roles ?? []).map((r) => r.code).sort().join(",")
    return `${s.user.isAdmin ? "1" : "0"}:${roles}`
  })
  const normalizedFields = useMemo(() => normalizeListFields(options.fields), [options.fields])
  const fieldsKey = useMemo(() => (normalizedFields ? normalizedFields.join(",") : ""), [normalizedFields])
  const stableFields = useMemo<readonly string[] | undefined>(
    () => (fieldsKey ? fieldsKey.split(",") : undefined),
    [fieldsKey],
  )

  // ── URL search params (for ?around= teleportation) ─────────────────
  const pathname = usePathname()
  const router = useRouter()
  const searchParams = useSearchParams()
  const aroundId = searchParams.get("around")

  // ── Sorting (read early — orderBy needed by fetch callbacks) ───────
  const { sortColumn, sortDirection, handleSort, setSort, orderBy } = useUrlSort()

  // ── Tab-cached bounded page window (persists across tab switches) ────
  const emptyWindow = useMemo(() => createEmptyWindow<T>(), [])
  const [pageWindow, setPageWindow] = useTabState(options.windowState, emptyWindow)
  const revision = useFieldMetadataRevision()
  const [reload, setReload] = useState(0)
  const [windowRevision, setWindowRevision] = useState(0)
  const [loadedQuery, setLoadedQuery] = useTabState(loadedListQuery, null)
  const [windowSource, setWindowSource] = useTabState(tabStateKeys.windowSource, null)
  const [focusedId, setFocusedId] = useTabState(tabStateKeys.focusedId, null)
  const [focusedColumnKey, setFocusedColumnKey] = useTabState(tabStateKeys.focusedColumnKey, null)

  const handleRowClick = useCallback((item: T) => {
    setFocusedId(item.id)
  }, [setFocusedId])

  const handleCellClick = useCallback((item: T, columnKey: string) => {
    setFocusedId(item.id)
    setFocusedColumnKey(columnKey)
  }, [setFocusedId, setFocusedColumnKey])

  // Check if we have cached data (for skipping initial fetch)
  const hasCachedItems = useHasTabCache(options.windowState)

  // ── Transient state (not cached — derived from cache hit) ──────────
  const [loading, setLoading] = useState(!hasCachedItems)
  const [refreshing, setRefreshing] = useState(false)
  const [hasLoadedItems, setHasLoadedItems] = useState(hasCachedItems)
  const [loadingMore, setLoadingMore] = useState(false)
  const [loadingPrev, setLoadingPrev] = useState(false)
  // A failure belongs to its query: another one starts without it.
  const [failure, setFailure] = useState<{ key: string; message: string } | null>(null)
  const [targetIndex, setTargetIndex] = useState<number | null>(null)
  const [revealTarget, setRevealTarget] = useState<{ id: string } | null>(null)
  const hasListContentRef = useRef(hasCachedItems)

  // ── Search (M5) ─────────────────────────────────────────────────────
  const [searchQuery, setSearchQuery] = useTabState(tabStateKeys.searchQuery, "")
  const debouncedSearch = useDebouncedValue(searchQuery, 300)

  const busyRef = useRef(false)
  const [savedFilters, setFilterValues] = useTabState(tabStateKeys.filterValues, undefined)

  // ── User prefs ───────────────────────────────────────────────────────
  const isPrefsLoaded = useUserPrefsStore((s) => s.isLoaded)
  const prefsFailed = useUserPrefsStore((s) => s.loadFailed)
  const initialListFilters = useUserPrefsStore((s) => s.listFilters[entityKey])
  const setListFilters = useUserPrefsStore((s) => s.setListFilters)
  const showDeleted = useUserPrefsStore(
    (s) => s.interface.showDeletedEntities?.[entityKey] ?? false,
  )
  const updateInterface = useUserPrefsStore((s) => s.updateInterface)
  const values = savedFilters ?? initialListFilters ?? {}

  // ── Filter metadata from backend, down to the fields of the filters in use ──
  const [metadataRetry, setMetadataRetry] = useState(0)
  const { fieldsMeta: storedFieldsMeta, loading: fieldsMetaLoading, error: metadataError, openReference } =
    useEntityFiltersMeta(options.withoutMetadata ? "" : entityKey, metadataRetry, Object.keys(values))
  const fieldsMeta = useMemo(() => options.additionalFilterFields?.length
    ? [...storedFieldsMeta, ...options.additionalFilterFields]
    : storedFieldsMeta, [storedFieldsMeta, options.additionalFilterFields])
  const needsMeta = Object.keys(values).some((key) => key !== PERIOD_FILTER_KEY && values[key] != null)
  const ready = isPrefsLoaded && (!needsMeta || !fieldsMetaLoading)
  const query = ready && !prefsFailed && !(needsMeta && metadataError)
    ? buildListQuery(values, fieldsMeta, periodField, orderBy, debouncedSearch, showDeleted) : null
  const filterError = prefsFailed ? "Не удалось загрузить настройки списка. Повторите запрос."
    : ready && !query ? "Не удалось восстановить отбор. Проверьте сохранённые фильтры или сбросьте их." : null
  const accessKey = `${authScope}|${authRoles}`
  const baseQueryKey = JSON.stringify([accessKey, entityKey, viewMode, query, revision])
  const queryKey = JSON.stringify([accessKey, entityKey, viewMode, query, revision, fieldsKey])
  const requestKey = JSON.stringify([query, revision, reload])
  const contentKey = JSON.stringify(query)
  const error = failure?.key === queryKey ? failure.message : null
  const setError = useCallback((message: string | null) => {
    setFailure(message === null ? null : { key: queryKey, message })
  }, [queryKey])
  // A metadata response that does not change the query must not restart any view.
  const appliedQuery = useMemo<AppliedListQuery | null>(() => {
    const [request] = JSON.parse(requestKey) as [AppliedListQuery | null, number, number]
    return request
  }, [requestKey])
  const currentFilters = useMemo(() => appliedQuery?.filter ?? [], [appliedQuery])

  // Clear held rows immediately whenever session, tenant or permissions change.
  const lastAccessKeyRef = useRef(accessKey)
  useEffect(() => {
    if (lastAccessKeyRef.current !== accessKey) {
      lastAccessKeyRef.current = accessKey
      requests.invalidate()
      setPageWindow(emptyWindow)
      setLoadedQuery(null)
    }
  }, [accessKey, requests, setPageWindow, emptyWindow, setLoadedQuery])

  // ── Fetch ────────────────────────────────────────────────────────────
  const beginPrimaryLoad = useCallback(() => {
    setLoadingMore(false)
    setLoadingPrev(false)
    busyRef.current = false
    setError(null)
    if (hasListContentRef.current) {
      setLoading(false)
      setRefreshing(true)
    } else {
      setRefreshing(false)
      setLoading(true)
    }
  }, [setError])

  const finishPrimaryLoad = useCallback(() => {
    setLoading(false)
    setRefreshing(false)
  }, [])

  const markItemsLoaded = useCallback(() => {
    hasListContentRef.current = true
    setHasLoadedItems(true)
  }, [])

  const handledAround = useRef<string | null>(null)
  const prevBaseQueryKeyRef = useRef<string | null>(null)
  const fetchData = useCallback(
    async (query: AppliedListQuery, around?: string, silentAround = false) => {
      const isCurrent = requests.begin()
      beginPrimaryLoad()

      try {
        const params = { ...query, limit, skipCount: true, fields: stableFields }
        let res: ListResponse<T>
        let targetFound = false
        try {
          res = await listEntities({ ...params, around })
          targetFound = !!around && res.items.some((item) => item.id === around)
        } catch (err) {
          if (!isCurrent()) return
          if (!around || !(err instanceof ApiError) || err.status !== 404) throw err
          res = await listEntities(params)
        }
        if (!isCurrent()) return
        if (around && !targetFound && !silentAround) {
          toast.info("Не удалось показать запись в текущем списке. Возможно, она скрыта фильтрами или недоступна.")
        }
        if (res.hasMore && !res.nextCursor) throw new Error("Не удалось продолжить загрузку списка")
        setPageWindow(
          createWindowFromPage({
            items: res.items ?? [],
            prevCursor: res.prevCursor,
            nextCursor: res.nextCursor,
            hasPrev: res.hasPrev,
            hasMore: res.hasMore,
          }),
        )
        // A silent reload keeps the rows under the reader's eyes in place.
        if (!silentAround) setWindowRevision((v) => v + 1)
        setWindowSource({ access: accessKey, query: contentKey, fields: stableFields })
        setLoadedQuery(queryKey)
        setTargetIndex(targetFound ? res.targetIndex ?? null : null)
        setRevealTarget(targetFound && around && !silentAround ? { id: around } : null)
        if (around && !silentAround) setFocusedId(targetFound ? around : null)
        markItemsLoaded()
        if (around && !silentAround) {
          handledAround.current = around
          // Consume only this command; preserve sort, other params and any newer navigation.
          const url = new URL(window.location.href)
          if (url.pathname === pathname && url.searchParams.get("around") === around) {
            url.searchParams.delete("around")
            url.searchParams.delete("view")
            router.replace(`${url.pathname}${url.search}${url.hash}`, { scroll: false })
          }
        }
      } catch (err) {
        if (isCurrent()) {
          const denied = err instanceof ApiError && (err.status === 401 || err.status === 403)
          if (denied) {
            setPageWindow(emptyWindow)
            setLoadedQuery(null)
            hasListContentRef.current = false
            setHasLoadedItems(false)
          }
          const tab = useTabStateStore.getState()
          const kept = !denied && tab.get(pathname, tabStateKeys.windowSource)?.query === contentKey
            && !!tab.get(pathname, options.windowState)?.items.length
          setError(err instanceof Error ? err.message : "Не удалось загрузить список. Проверьте соединение или обновите страницу.")
          if (around && !silentAround && hasListContentRef.current) toast.error("Не удалось показать запись. Обновите список.")
          else if (kept) toast.error("Не удалось обновить список. Показаны прежние строки.")
        }
      } finally {
        if (isCurrent()) finishPrimaryLoad()
      }
    },
    [listEntities, limit, stableFields, setPageWindow, emptyWindow, setLoadedQuery, setWindowSource, setError, queryKey, accessKey, contentKey, options.windowState, setFocusedId, beginPrimaryLoad, finishPrimaryLoad, markItemsLoaded, requests, pathname, router],
  )

  useEffect(() => {
    if (!tableActive || !appliedQuery) {
      requests.invalidate()
      if (!tableActive && loadedQuery !== null) setLoadedQuery(null)
      return
    }
    if (!aroundId) handledAround.current = null
    if (loadedQuery === queryKey && (!aroundId || aroundId === handledAround.current)) {
      prevBaseQueryKeyRef.current = baseQueryKey
      return
    }
    const projectionOnlyChange = !aroundId && loadedQuery !== null && prevBaseQueryKeyRef.current === baseQueryKey
    prevBaseQueryKeyRef.current = baseQueryKey
    let targetAround: string | undefined = aroundId ?? undefined
    let silentAround = false
    if (projectionOnlyChange) {
      const currentWin = useTabStateStore.getState().get(pathname, options.windowState)
      if (focusedId && currentWin?.idSet.has(focusedId)) {
        targetAround = focusedId
        silentAround = true
      } else if (currentWin?.hasPrev && currentWin.items.length > 0) {
        targetAround = currentWin.items[0].id
        silentAround = true
      }
    }
    let cancelled = false
    queueMicrotask(() => {
      if (!cancelled) void fetchData(appliedQuery, targetAround, silentAround)
    })
    return () => { cancelled = true; requests.invalidate() }
  }, [tableActive, appliedQuery, aroundId, queryKey, baseQueryKey, loadedQuery, focusedId, pathname, options.windowState, fetchData, requests, setLoadedQuery])

  const handleFilterValuesChange = useCallback((next: FilterValues) => {
    setFilterValues(next)
    setListFilters(entityKey, next)
  }, [setListFilters, entityKey, setFilterValues])

  const refresh = useCallback(() => {
    if (prefsFailed) {
      void useUserPrefsStore.getState().loadPreferences()
      return
    }
    if (metadataError) setMetadataRetry((n) => n + 1)
    setLoadedQuery(null)
    setReload((n) => n + 1)
  }, [setLoadedQuery, prefsFailed, metadataError])

  const toggleShowDeleted = useCallback(() => {
    const current = useUserPrefsStore.getState().interface.showDeletedEntities ?? {}
    updateInterface({ showDeletedEntities: { ...current, [entityKey]: !showDeleted } })
  }, [entityKey, showDeleted, updateInterface])

  // ── Load more (forward cursor with bounded window eviction) ─────────
  const loadMore = useCallback(async () => {
    const currentWin = useTabStateStore.getState().get(pathname, options.windowState) ?? emptyWindow
    const afterCursor = currentWin.nextCursor
    if (!tableActive || !appliedQuery || loadedQuery !== queryKey || !afterCursor || busyRef.current) return
    const isCurrent = requests.capture()
    busyRef.current = true
    setLoadingMore(true)
    try {
      const res = await listEntities({ ...appliedQuery, limit, skipCount: true, after: afterCursor, fields: stableFields })
      if (!isCurrent()) return
      if (res.hasMore && (!res.nextCursor || res.nextCursor === afterCursor)) {
        throw new Error("Не удалось продолжить загрузку списка")
      }
      setPageWindow((prev) =>
        appendWindowPage(prev, {
          items: res.items ?? [],
          prevCursor: res.prevCursor,
          nextCursor: res.nextCursor,
          hasMore: res.hasMore,
        }),
      )
    } catch (err) {
      if (isCurrent()) {
        if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
          setPageWindow(emptyWindow)
          setLoadedQuery(null)
        }
        setError(err instanceof Error ? err.message : "Не удалось загрузить список. Проверьте соединение или обновите страницу.")
      }
    } finally {
      busyRef.current = false
      if (isCurrent()) setLoadingMore(false)
    }
  }, [pathname, options.windowState, emptyWindow, listEntities, appliedQuery, tableActive, loadedQuery, queryKey, limit, stableFields, setPageWindow, setLoadedQuery, setError, requests])

  // ── Load prev (backward cursor with bounded window eviction) ────────
  const loadPrev = useCallback(async () => {
    const currentWin = useTabStateStore.getState().get(pathname, options.windowState) ?? emptyWindow
    const beforeCursor = currentWin.prevCursor
    if (!tableActive || !appliedQuery || loadedQuery !== queryKey || !beforeCursor || busyRef.current) return
    const isCurrent = requests.capture()
    busyRef.current = true
    setLoadingPrev(true)
    try {
      const res = await listEntities({ ...appliedQuery, limit, skipCount: true, before: beforeCursor, fields: stableFields })
      if (!isCurrent()) return
      if (res.hasPrev && (!res.prevCursor || res.prevCursor === beforeCursor)) {
        throw new Error("Не удалось загрузить предыдущую страницу списка")
      }
      setPageWindow((prev) =>
        prependWindowPage(prev, {
          items: res.items ?? [],
          prevCursor: res.prevCursor,
          nextCursor: res.nextCursor,
          hasPrev: res.hasPrev,
        }),
      )
    } catch (err) {
      if (isCurrent()) {
        if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
          setPageWindow(emptyWindow)
          setLoadedQuery(null)
        }
        setError(err instanceof Error ? err.message : "Не удалось загрузить список. Проверьте соединение или обновите страницу.")
      }
    } finally {
      busyRef.current = false
      if (isCurrent()) setLoadingPrev(false)
    }
  }, [pathname, options.windowState, emptyWindow, listEntities, appliedQuery, tableActive, loadedQuery, queryKey, limit, stableFields, setPageWindow, setLoadedQuery, setError, requests])

  // ── Rows on screen ─────────────────────────────────────────────────
  // While a request runs, the rows of the previous one stay. If a different
  // query fails, they go: they must not pass for its result.
  const fresh = loadedQuery === queryKey
  const held = !fresh && pageWindow.items.length > 0 && windowSource?.access === accessKey
    && (!error || windowSource.query === contentKey)
  const rowsShown = !!appliedQuery && tableActive && (fresh || held)

  // ── Selection (decoupled from active window) ────────────────────────
  const activeItems = useMemo(
    () => (rowsShown ? pageWindow.items : []),
    [rowsShown, pageWindow.items],
  )
  // Held rows are left out, so an action reads them again before it runs.
  const activeIdSet = useMemo(
    () => (rowsShown && fresh ? pageWindow.idSet : emptyWindow.idSet),
    [rowsShown, fresh, pageWindow.idSet, emptyWindow.idSet],
  )

  const {
    selectedIds, selectedRecords, isAllSelected, isIndeterminate, toggleItem, selectRows, toggleAll,
    selectAllByFilter, excludedIds, activateSelectAll, clearSelection, syncSelectedRecords, retainFor,
  } = useListSelection(activeItems, tabStateKeys.selection)

  // ── In-place item replacement (updates active window + selection snapshots) ─
  const replaceItems = useCallback(
    (updated: T[]) => {
      if (updated.length === 0) return
      setPageWindow((prev) => replaceWindowItems(prev, updated))
      syncSelectedRecords(updated)
    },
    [setPageWindow, syncSelectedRecords],
  )

  // Another set of rows clears the selection; the same one, as on a return to the tab, keeps it.
  // Before the list query is known (preferences, metadata) the selection is left alone.
  const membership = appliedQuery
    ? JSON.stringify([currentFilters, debouncedSearch, showDeleted, tableActive, revision])
    : null
  useEffect(() => { if (membership !== null) retainFor(membership) }, [membership, retainFor])

  return {
    items: activeItems,
    windowIdSet: activeIdSet,
    windowRevision,
    windowQuery: windowSource?.query ?? null,
    heldFields: rowsShown && held ? windowSource?.fields : undefined,
    appliedQuery,
    loading: !ready || (tableActive && !filterError && (loading || (!fresh && !held && !error))),
    hasCachedItems: hasLoadedItems,
    refreshing: refreshing || (rowsShown && held && !error),
    loadingMore,
    loadingPrev,
    error: filterError ?? (tableActive ? error : null),
    refresh,
    hasMore: (fresh || held) && pageWindow.hasMore,
    hasPrev: (fresh || held) && pageWindow.hasPrev,
    revision: reload,
    loadMore,
    loadPrev,
    selectedIds,
    selectedRecords,
    isAllSelected,
    isIndeterminate,
    toggleItem,
    selectRows,
    toggleAll,
    selectAllByFilter,
    excludedIds,
    activateSelectAll,
    clearSelection,
    sortColumn,
    sortDirection,
    handleSort,
    setSort,
    fieldsMeta,
    fieldsMetaLoading,
    openReference,
    isPrefsLoaded: isPrefsLoaded && !prefsFailed,
    initialFilterValues: values,
    handleFilterValuesChange,
    currentFilters,
    showDeleted,
    toggleShowDeleted,
    focusedId,
    setFocusedId,
    handleRowClick,
    focusedColumnKey,
    setFocusedColumnKey,
    handleCellClick,
    targetIndex,
    revealTarget,
    replaceItems,
    searchQuery,
    setSearchQuery,
  }
}
