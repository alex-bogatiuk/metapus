"use client"

import { useShallow } from "zustand/react/shallow"
import { useListCount } from "@/hooks/useListCount"
import { ListCount } from "./list-count"
import React, { useMemo, useCallback, useRef, useState } from "react"
import Link from "next/link"
import { usePathname, useRouter, useSearchParams } from "next/navigation"
import { Plus, Copy, Pencil, Trash2, ArchiveRestore, ListFilter, CircleCheckBig, CircleOff, PanelBottomClose, PanelBottomOpen, FileText, Table2, Kanban, CalendarDays, ListChecks, RefreshCw, FileUp, ArrowUpDown, SquareCheckBig, type LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { usePermissions } from "@/hooks/use-permissions"
import { MASS_EDIT_LIMIT, MASS_EDIT_PERMISSION, MASS_EDIT_URL, selectForMassEdit } from "@/lib/mass-edit"
import { allowed, entityActionPermission, entityCreatePermission, entityEntryRoute, entityUpdatePermission } from "@/lib/navigation-access"
import { entityOptionState, optionAllowsEntry } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"
import { currentView, ListViewMenu } from "@/components/shared/list-view-menu"
import { DataToolbar } from "@/components/shared/data-toolbar"
import { CatalogImportDialog } from "@/components/shared/catalog-import-dialog"
import { allowsDocumentBatchAction, hasDocumentCapability } from "@/lib/document-capabilities"
import { findHTTPContract } from "@/lib/http-contracts"
import { DataTable, type Column, type MenuCell, type TableViewportHandle } from "@/components/shared/data-table"
import { ListKanbanView, type ListKanbanConfig, type ListKanbanStatusOption } from "@/components/shared/list-kanban-view"
import { ListCalendarView, type ListCalendarConfig } from "@/components/shared/list-calendar-view"
import { ColumnChooserPopover } from "@/components/shared/column-chooser-popover"
import { FilterSidebar } from "@/components/shared/filter-sidebar"
import { ListPickingCommands, ListPickingHeading, ListSelectionBar, type RowCommand } from "@/components/shared/list-selection-bar"
import { ListCards } from "@/components/shared/list-cards"
import { ListSortSheet } from "@/components/shared/list-sort-sheet"
import type { ListCardHints } from "@/lib/list-card"
import { useIsMobile } from "@/hooks/use-mobile"
import { ListContent } from "@/components/shared/list-content"
import { ListSelectionStatus } from "@/components/shared/list-selection-status"
import { ScrollArea, ScrollBar } from "@/components/ui/scroll-area"
import { cellValueFilter } from "@/lib/list-column-filter"
import { hasConditions, type FilterEntry, type FilterValues } from "@/lib/filter-utils"
import type { JsonObject } from "@/lib/json-value"
import { EXPLICIT_BATCH_LIMIT } from "@/hooks/useListSelection"
import { collectTableFields } from "@/lib/list-projection"
import type { ListPageWindow } from "@/lib/list-window"
import {
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuShortcut,
} from "@/components/ui/context-menu"
import { useEntityListPage } from "@/hooks/useEntityListPage"
import { useDocumentBatchActions } from "@/hooks/useDocumentBatchActions"
import { useListViews } from "@/hooks/useListViews"
import { useColumnResize } from "@/hooks/useColumnResize"
import { useVisibleColumns } from "@/hooks/useVisibleColumns"
import { useListExport, type ExportColumn } from "@/hooks/useListExport"
import { useUserPrefsStore } from "@/stores/useUserPrefsStore"
import { useShortcut } from "@/hooks/useShortcut"
import { useScrollRestore } from "@/hooks/useScrollRestore"
import { useColumnFilterContext } from "@/hooks/useColumnFilterContext"
import type { CursorListParams, CursorListResponse, AdvancedFilterItem, BatchActionResponse, BatchActionType } from "@/types/common"
import type { ListViewConfig } from "@/types/list-view"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { apiFetch } from "@/lib/api"
import type { DocumentCapabilities } from "@/types/metadata"
import { toast } from "sonner"
import { showApiError } from "@/components/shared/show-api-error"

// ── Config ──────────────────────────────────────────────────────────────

export type ListViewMode = "table" | "kanban" | "calendar"

export interface CatalogListViewsConfig<T> {
  kanban?: ListKanbanConfig<T>
  calendar?: ListCalendarConfig<T>
}

export type { ListKanbanConfig, ListKanbanStatusOption, ListCalendarConfig }

export interface CatalogListPageConfig<T extends { id: string }> {
  windowState: import("@/stores/useTabStateStore").TabStateKey<ListPageWindow<T>>
  /** Page title shown in toolbar. If entityKey is provided, resolved from metadata store. */
  title: string
  /** Entity key for metadata-driven label resolution and filter metadata (e.g. "token"). */
  entityKey: string
  /** The rows are not a metadata entity: they have no filter fields and no deletion marks to show. */
  withoutMetadata?: boolean
  /**
   * The rows are the records of a register, not objects with a page: they are
   * not searched by text, copied, marked for deletion or exported. What a
   * person may do with one is in these commands; `refresh` reads the list anew.
   */
  records?: {
    onOpen: (item: T, refresh: () => void) => void
    /** Undefined when the person may add no record. */
    onCreate?: (refresh: () => void) => void
    renderContextMenu?: (item: T, targets: T[], refresh: () => void) => React.ReactNode
  }
  /** Route for creating a new entity. */
  createHref?: string
  /** Route for editing an entity; only the rows of a register have none. */
  editHref?: (item: T) => string
  /** Column definitions for DataTable. */
  columns: Column<T>[]
  /** Which columns name a row on a phone, where it is a card; see lib/list-card. */
  card?: ListCardHints<T>
  /** API fetcher function (e.g. api.counterparties.list). */
  prepareQuery?: (params?: CursorListParams) => CursorListParams
  fetcher: (params?: CursorListParams) => Promise<CursorListResponse<T>>
  /** What the list is for, shown while it is empty; an entity's own comes from its metadata. */
  description?: string
  /** What is missing from the empty list, in the genitive: «правил автоматизации». */
  genitivePlural?: string
  /** Max items per fetch. Default 100. */
  limit?: number
  /** Default selected filter keys. */
  defaultFilterKeys?: string[]
  additionalFilterFields?: readonly import("@/components/shared/filter-config-dialog").FilterFieldMeta[]
  /** Period field key for filter sidebar (omit for catalogs without date filter). */
  periodField?: string
  /** Full column registry (all possible columns). When provided, enables Column Chooser. */
  allColumns?: Column<T>[]
  /** Default visible column keys. Required when allColumns is provided. */
  defaultVisibleKeys?: string[]
  /** API base path for export (e.g. "/catalog/tokens"). If omitted, export is disabled. */
  basePath?: string
  /** Optional row prefix renderer (e.g., posted/deletionMark icons for documents). */
  renderPrefix?: (item: T) => React.ReactNode
  /** Optional row className (e.g., opacity+strikethrough for deletion-marked documents). */
  rowClassName?: (item: T) => string | undefined
  /** Optional context menu renderer — enables right-click menus on rows (custom override). */
  renderContextMenu?: (item: T, targets: T[]) => React.ReactNode
  /**
   * Extra row-click side effect (preview panel, detail fetch, …).
   * Current-row focus is always applied first; this runs after it.
   * Do not use this prop to "enable" highlighting — that is a list primitive.
   */
  onRowClick?: (item: T) => void
  /** Optional details area for the focused row. Business actions remain in the caller. */
  renderSelectionPanel?: (item: T | null, refresh: () => void) => React.ReactNode
  /** Optional copy button handler — enables "Copy" toolbar button (custom override). */
  onCopyClick?: (() => void) | null
  /**
   * Document mode: enables batch actions, document context menu, keyboard
   * shortcuts (copy / deletion mark / post), and select-all banner.
   * Current-row focus is independent of this flag — it is a list primitive.
   * When set, `renderContextMenu` and `onCopyClick` are auto-generated
   * unless a custom override is provided.
   */
  documentMode?: {
    /** API base path for batch operations (e.g. "/document/goods-receipt"). */
    basePath: string
    /** Metadata-driven generic document capabilities. */
    capabilities: DocumentCapabilities | undefined
  }
  /** Optional alternative list views (Kanban by status, Calendar by date). */
  views?: CatalogListViewsConfig<T>
  /** True when the backend GET /list endpoint accepts ?fields=... projection. */
  supportsFieldProjection?: boolean
  /** Extra public list-row keys always required by table renderers/commands/selection panel. */
  extraTableFields?: readonly string[]
  /** True when the catalog opens fields for the bulk change of selected items. */
  massEdit?: boolean
}

// ── Component ───────────────────────────────────────────────────────────

/** Minimal document shape for batch actions (documents always have these fields). */
interface DocumentLike {
  id: string
  posted: boolean
  deletionMark: boolean
}

function isDocumentRow<T extends { id: string }>(row: T): row is T & DocumentLike {
  return "posted" in row && typeof row.posted === "boolean" && "deletionMark" in row && typeof row.deletionMark === "boolean"
}

const SELECTION_PANEL_STORAGE_KEY = "metapus-selection-panel-collapsed"

export function CatalogListPage<T extends { id: string }>({
  config,
}: {
  config: CatalogListPageConfig<T>
}) {
  const router = useRouter()
  const pathname = usePathname()
  const searchParams = useSearchParams()
  const scrollContainerRef = useRef<HTMLDivElement>(null)
  const viewportHandleRef = useRef<TableViewportHandle | null>(null)

  // ── Alternative views (Table / Kanban / Calendar, URL-driven) ─────
  const hasKanban = Boolean(config.views?.kanban)
  const hasCalendar = Boolean(config.views?.calendar)
  const hasAltViews = hasKanban || hasCalendar

  const rawViewParam = searchParams.has("around") ? "table" : searchParams.get("view")
  const viewMode: ListViewMode =
    rawViewParam === "kanban" && hasKanban
      ? "kanban"
      : rawViewParam === "calendar" && hasCalendar
        ? "calendar"
        : "table"

  const setViewMode = useCallback(
    (next: ListViewMode) => {
      const params = new URLSearchParams(searchParams.toString())
      if (next === "table") {
        params.delete("view")
      } else {
        params.set("view", next)
      }
      const qs = params.toString()
      router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false })
    },
    [pathname, router, searchParams],
  )

  const kanbanConfig = config.views?.kanban
  const configuredHref = config.editHref
  const editHref = useCallback((item: T) => configuredHref?.(item) ?? pathname, [configuredHref, pathname])

  // ── Column Chooser (opt-in — computed before list fetch for ?fields=) ─
  const hasColumnChooser = !!config.allColumns && !!config.defaultVisibleKeys
  const colChooser = useVisibleColumns({
    entityKey: config.entityKey,
    allColumns: config.allColumns ?? config.columns,
    defaultVisibleKeys: config.defaultVisibleKeys ?? config.columns.map((c) => c.key),
  })
  const effectiveColumns = hasColumnChooser ? colChooser.visibleColumns : config.columns
  const [columnChooserOpen, setColumnChooserOpen] = useState(false)

  const tableFields = useMemo(
    () => (config.supportsFieldProjection ? collectTableFields(effectiveColumns, config.extraTableFields) : undefined),
    [config.supportsFieldProjection, effectiveColumns, config.extraTableFields],
  )

  const tableActive = viewMode === "table"
  const {
    items: tableItems,
    windowIdSet,
    windowRevision,
    windowQuery,
    heldFields,
    appliedQuery,
    loading,
    refreshing,
    loadingMore,
    loadingPrev,
    error,
    refresh,
    hasMore,
    hasPrev,
    loadMore,
    loadPrev,
    selectedIds,
    selectedRecords,
    isAllSelected,
    isIndeterminate,
    toggleItem,
    selectRows,
    toggleAll,
    sortColumn,
    sortDirection,
    handleSort,
    setSort,
    fieldsMeta,
    fieldsMetaLoading,
    openReference,
    isPrefsLoaded,
    initialFilterValues,
    handleFilterValuesChange,
    showDeleted,
    toggleShowDeleted,
    focusedId: tableFocusedId,
    handleRowClick: focusRow,
    focusedColumnKey,
    handleCellClick: focusCell,
    searchQuery,
    setSearchQuery,
    revision,
    selectAllByFilter,
    excludedIds,
    activateSelectAll,
    clearSelection,
    replaceItems,
    revealTarget,
  } = useEntityListPage<T>({
    tableActive,
    viewMode,
    fields: tableFields,
    windowState: config.windowState,
    entityKey: config.entityKey,
    withoutMetadata: config.withoutMetadata,
    api: { list: config.fetcher },
    periodField: config.periodField,
    limit: config.limit ?? 100,
    additionalFilterFields: config.additionalFilterFields,
  })

  const prepared = appliedQuery && (config.prepareQuery?.(appliedQuery) ?? appliedQuery)
  const currentFilters = useMemo(() => prepared?.filter ?? [], [prepared?.filter])
  const counter = useListCount(config.basePath, tableActive ? prepared : null, revision)
  // Without a page before or after, the loaded rows are the whole list and its size is exact.
  const rowsComplete = tableActive && !!appliedQuery && !loading && !error && !hasMore && !hasPrev
  const listComplete = rowsComplete && !refreshing
  const totalCount = listComplete ? tableItems.length : counter.totalCount
  const [card, setCard] = useState<{item: T; query: typeof appliedQuery; mode: ListViewMode} | null>(null)
  const activeCard = card && card.mode === viewMode && card.query === appliedQuery ? card.item : null
  const clearCard = useCallback(() => setCard(null), [])
  if (card && !activeCard) setCard(null)
  // A column just turned on waits for rows that carry its fields.
  const shownColumns = useMemo(() => {
    if (!heldFields) return effectiveColumns
    const read = new Set(heldFields)
    return effectiveColumns.filter((column) => collectTableFields([column])?.every((field) => read.has(field)) ?? true)
  }, [effectiveColumns, heldFields])
  const items = useMemo(() => tableActive ? tableItems : activeCard ? [activeCard] : [], [tableActive, tableItems, activeCard])
  const focusedId = tableActive ? tableFocusedId : activeCard?.id ?? null

  // ── Document mode: batch actions + context menu ──────────────────────
  const isDocumentMode = !!config.documentMode
  const docBasePath = config.documentMode?.basePath ?? ""
  const documentCapabilities = config.documentMode?.capabilities
  const hasDocCapability = useCallback(
    (key: keyof DocumentCapabilities) => hasDocumentCapability(documentCapabilities, key),
    [documentCapabilities],
  )
  const metadata = useMetadataStore(useShallow((state) => ({ byKey: state.byKey, byRoute: state.byRoute, loaded: state.loaded })))
  const options = useOptionAccess()
  const permissions = usePermissions()
  const route = config.createHref && entityEntryRoute(config.createHref)
  const entity = metadata.byKey[config.entityKey] ?? (route ? metadata.byRoute[route] : undefined)
  const optionState = entityOptionState(entity?.key ?? config.entityKey, metadata, options)
  const optionAllowed = !entity && !route ? true : optionAllowsEntry(optionState)
  const canCreate = optionAllowed && allowed(entityCreatePermission(entity), permissions.has)
  const disabledOptionLabel = optionState === "disabled" && entity?.option
    ? options.byKey.get(entity.option)?.label ?? entity.option
    : undefined
  const createHref = canCreate && (!isDocumentMode || hasDocCapability("create")) ? config.createHref : undefined
  const canDocCopy = isDocumentMode && hasDocCapability("copy") && !!createHref
  const canDocUpdate = isDocumentMode && hasDocCapability("update")
  const batchRoute = selectAllByFilter ? "batchActionByFilter" : "batchAction"
  const mayDelete = allowed(entityActionPermission(entity, "delete"), permissions.has)
  const canDocSetDeletionMark = mayDelete && allowsDocumentBatchAction(documentCapabilities, batchRoute, "setDeletionMark")
  const canDocPost = allowed(entityActionPermission(entity, "post"), permissions.has) && allowsDocumentBatchAction(documentCapabilities, batchRoute, "post")
  const canDocUnpost = allowed(entityActionPermission(entity, "unpost"), permissions.has) && allowsDocumentBatchAction(documentCapabilities, batchRoute, "unpost")
  const canDocBatchActionByFilter = hasDocCapability("batchActionByFilter")
    && (hasDocCapability("setDeletionMark") || hasDocCapability("post") || hasDocCapability("unpost"))
  const records = config.records
  const canMarkItems = !isDocumentMode && !records && !!config.basePath && mayDelete
  const canExportList = !records && (!isDocumentMode || hasDocCapability("exportList"))
  // Declared catalogs load items from a file (their import route exists).
  // A load creates and updates, so the server asks for both rights.
  const updatePermission = entityUpdatePermission(entity)
  const canImport = !isDocumentMode && !!config.basePath && !!findHTTPContract("api", "POST", `${config.basePath}/import`)
    && allowed(entityCreatePermission(entity), permissions.has) && allowed(updatePermission, permissions.has)
  const [importOpen, setImportOpen] = useState(false)
  const canMassEdit = !!config.massEdit && optionAllowed && !!entity && !!updatePermission
    && permissions.has(MASS_EDIT_PERMISSION) && permissions.has(updatePermission)
  const massEditKey = canMassEdit ? entity.key : undefined
  const openMassEdit = useCallback((ids: readonly string[], rows: (id: string) => T | undefined) => {
    if (!massEditKey) return
    if (ids.length === 0) {
      toast.info("Отметьте в списке объекты, которые нужно изменить.")
      return
    }
    if (ids.length > MASS_EDIT_LIMIT) {
      toast.error(`За один раз можно изменить не более ${MASS_EDIT_LIMIT} объектов.`)
      return
    }
    selectForMassEdit(massEditKey, ids.map((id) => ({ id, name: (rows(id) as { name?: string } | undefined)?.name ?? "" })))
    router.push(MASS_EDIT_URL)
  }, [massEditKey, router])

  // Build a batch-capable API adapter from basePath (generic — works for any document entity)
  const fetchList = config.fetcher
  const batchApi = useMemo(() => {
    if (!isDocumentMode) return null
    return {
      list: (params?: { limit?: number; filter?: AdvancedFilterItem[]; includeDeleted?: boolean }) =>
        // The re-read rows replace the shown ones, so they carry the fields of the columns.
        fetchList({ ...params, skipCount: true, fields: tableFields }).then(response => ({ items: response.items.filter(isDocumentRow) })),
      batchAction: (ids: string[], action: BatchActionType) =>
        apiFetch<BatchActionResponse>(`${docBasePath}/batch-action`, {
          method: "POST",
          body: JSON.stringify({ ids, action }),
        }),
      _basePath: docBasePath,
    }
  }, [isDocumentMode, docBasePath, fetchList, tableFields])

  const docItems = items.filter(isDocumentRow)

  const batchActions = useDocumentBatchActions<T & DocumentLike>({
    api: batchApi,
    replaceItems: tableActive ? replaceItems : refresh,
    refresh,
    items: docItems,
    windowIdSet,
    selectedIds,
    focusedId,
    selectAllByFilter,
    excludedIds,
    currentFilters,
    search: prepared?.search,
    orderBy: prepared?.orderBy,
    totalCount,
    showDeleted,
    clearSelection,
    capabilities: documentCapabilities,
  })

  // Current row is a list primitive (catalogs and documents). Extra
  // onRowClick from config is composed after focus, not a replacement —
  // otherwise a custom handler can silently drop highlighting.
  const extraOnRowClick = config.onRowClick
  const onRowClick = useCallback(
    (item: T) => {
      if (tableActive) focusRow(item)
      else setCard({item, query: appliedQuery, mode: viewMode})
      extraOnRowClick?.(item)
    },
    [focusRow, extraOnRowClick, tableActive, appliedQuery, viewMode],
  )

  // ── Universal Copy handler (both document & catalog) ─────────────
  const canCopy = isDocumentMode
    ? canDocCopy
    : !!createHref && !!config.editHref

  const handleCopy = useCallback(() => {
    if (!canCopy) return
    const targetId = focusedId ?? (selectedIds.length === 1 ? selectedIds[0] : null)
    if (targetId && config.editHref) {
      // Derive the "new" page from editHref pattern
      const editUrl = editHref({ id: targetId } as T)
      const listBase = editUrl.substring(0, editUrl.lastIndexOf("/"))
      router.push(`${listBase}/new?copyFrom=${targetId}`)
    }
  }, [canCopy, focusedId, selectedIds, config.editHref, editHref, router])

  const copyFromItem = useCallback((targetItem: T) => {
    const editUrl = editHref(targetItem)
    const listBase = editUrl.substring(0, editUrl.lastIndexOf("/"))
    router.push(`${listBase}/new?copyFrom=${targetItem.id}`)
  }, [editHref, router])

  // ── Document mode: deletion mark handler ──────────────────────────
  const handleDocDeleteMark = useCallback(() => {
    if (!isDocumentMode || !canDocSetDeletionMark) return
    const targetIds = selectedIds.length > 0 ? selectedIds : focusedId ? [focusedId] : []
    if (targetIds.length === 0) return
    const docById = new Map(docItems.map((d) => [d.id, d]))
    const targets: (T & DocumentLike)[] = []
    for (const id of targetIds) {
      const row = docById.get(id) ?? selectedRecords.get(id)
      if (row && isDocumentRow(row)) targets.push(row)
    }
    const shouldMark = targets.length === 0 || targets.some((d) => !d.deletionMark)
    void batchActions.handleToggleDeletionMarkBatch(targets, shouldMark, targetIds)
  }, [isDocumentMode, canDocSetDeletionMark, focusedId, docItems, selectedIds, selectedRecords, batchActions])

  // ── Catalog mode: deletion mark handler ────────────────────────────
  const handleToggleCatalogDeletionMark = useCallback(async (targets: T[], mark: boolean, explicitIds?: readonly string[]) => {
    if (!config.basePath) return
    const candidateIds = explicitIds && explicitIds.length > 0
      ? [...new Set(explicitIds)]
      : [...new Set(targets.map((t) => t.id))]
    if (candidateIds.length === 0) return
    if (candidateIds.length > EXPLICIT_BATCH_LIMIT) {
      toast.error(`За один раз можно обработать не более ${EXPLICIT_BATCH_LIMIT} выбранных записей.`)
      return
    }
    try {
      const inWindowById = new Map(items.map((item) => [item.id, item]))
      const resolved: T[] = []
      const missingIds: string[] = []
      for (const id of candidateIds) {
        const live = inWindowById.get(id)
        if (live && windowIdSet.has(id)) resolved.push(live)
        else missingIds.push(id)
      }
      if (missingIds.length > 0) {
        for (let offset = 0; offset < missingIds.length; offset += 100) {
          const chunk = missingIds.slice(offset, offset + 100)
          const res = await fetchList({
            limit: chunk.length,
            filter: [{ field: "id", operator: "in", value: chunk }],
            includeDeleted: true,
            skipCount: true,
            fields: tableFields,
          })
          for (const fresh of res.items ?? []) resolved.push(fresh)
        }
      }
      const eligible = resolved.filter((item) => {
        const isMarked = Boolean((item as { deletionMark?: boolean }).deletionMark)
        return mark ? !isMarked : isMarked
      })
      if (eligible.length === 0) {
        toast.info("Нет доступных записей, подходящих для этого действия.")
        return
      }
      await Promise.all(
        eligible.map((t) =>
          apiFetch<void>(`${config.basePath}/${t.id}/deletion-mark`, {
            method: "POST",
            body: JSON.stringify({ marked: mark }),
          })
        )
      )
      const updated = eligible.map((t) => ({ ...t, deletionMark: mark }))
      if (!showDeleted && mark) {
        // The marked rows leave the list, so they leave the selection too.
        const gone = new Set(eligible.map((t) => t.id))
        if (selectedIds.some((id) => gone.has(id))) selectRows(selectedIds.filter((id) => !gone.has(id)), "replace")
        refresh()
      } else {
        replaceItems(updated)
      }
      toast.success(
        mark
          ? eligible.length === 1
            ? "Помечено на удаление"
            : `Помечено на удаление: ${eligible.length}`
          : eligible.length === 1
          ? "Пометка удаления снята"
          : `Пометка удаления снята: ${eligible.length}`
      )
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось изменить пометку удаления")
    }
  }, [config.basePath, showDeleted, refresh, replaceItems, items, windowIdSet, fetchList, tableFields, selectedIds, selectRows])

  const handleCatalogDeleteMarkShortcut = useCallback(() => {
    if (!canMarkItems) return
    const targetIds = selectedIds.length > 0 ? selectedIds : focusedId ? [focusedId] : []
    if (targetIds.length === 0) return
    const byId = new Map(items.map((item) => [item.id, item]))
    const targets: T[] = []
    for (const id of targetIds) {
      const row = byId.get(id) ?? selectedRecords.get(id)
      if (row) targets.push(row)
    }
    const shouldMark = targets.length === 0 || targets.some((d) => !(d as { deletionMark?: boolean }).deletionMark)
    void handleToggleCatalogDeletionMark(targets, shouldMark, targetIds)
  }, [canMarkItems, selectedIds, items, selectedRecords, focusedId, handleToggleCatalogDeletionMark])

  // ── Keyboard shortcuts ─────────────────────────────────────────────
  useShortcut("list.copy", "f9", "Создать копию", "list", handleCopy, { enabled: canCopy })
  useShortcut(
    "list.delete",
    "delete",
    "Пометить на удаление",
    "list",
    isDocumentMode
      ? (canDocSetDeletionMark ? handleDocDeleteMark : () => {})
      : handleCatalogDeleteMarkShortcut
  )
  useShortcut(
    "list.create",
    "insert",
    "Создать",
    "list",
    () => {
      if (createHref) router.push(createHref)
      else records?.onCreate?.(refresh)
    },
    { enabled: !!createHref || !!records?.onCreate }
  )

  // Handled by DataTable while focus is in the list; listed here for the help dialog.
  useShortcut("list.nav-rows", "arrowdown", "Перейти по строкам (также ↑, PgUp, PgDn, Home, End)", "list", () => {}, { passive: true })
  useShortcut("list.nav-select", "shift+arrowdown", "Выделить строки (также Shift+↑)", "list", () => {}, { passive: true })
  useShortcut("list.nav-columns", "arrowright", "Перейти по колонкам (также ←)", "list", () => {}, { passive: true })
  useShortcut("list.open", "enter", "Открыть", "list", () => {}, { passive: true })

  // ── Commands on rows: the context menu and the selection bar share them ──
  const rowCommands = useCallback((targets: T[], ids?: readonly string[]): { deletion: RowCommand[]; posting: RowCommand[] } => {
    const command = (allowedHere: boolean, count: number, rest: Omit<RowCommand, "count">): RowCommand[] =>
      allowedHere && (selectAllByFilter || count > 0) ? [{ ...rest, count: selectAllByFilter ? null : count }] : []
    if (!isDocumentMode) {
      const marked = targets.filter((item) => (item as { deletionMark?: boolean }).deletionMark).length
      return {
        posting: [],
        deletion: [
          ...command(canMarkItems, targets.length - marked, { key: "mark", label: "Пометить на удаление", icon: Trash2, run: () => void handleToggleCatalogDeletionMark(targets, true, ids) }),
          ...command(canMarkItems, marked, { key: "unmark", label: "Снять пометку удаления", icon: ArchiveRestore, run: () => void handleToggleCatalogDeletionMark(targets, false, ids) }),
        ],
      }
    }
    const documents = targets.filter(isDocumentRow)
    const counts = batchActions.getBatchMenuCounts(documents)
    const disabled = batchActions.batchBusy
    return {
      deletion: [
        ...command(canDocSetDeletionMark, counts.markableCount, { key: "mark", label: "Пометить на удаление", icon: Trash2, disabled, run: () => void batchActions.handleToggleDeletionMarkBatch(documents, true, ids) }),
        ...command(canDocSetDeletionMark, counts.unmarkeableCount, { key: "unmark", label: "Снять пометку удаления", icon: ArchiveRestore, disabled, run: () => void batchActions.handleToggleDeletionMarkBatch(documents, false, ids) }),
      ],
      posting: [
        ...command(canDocPost, counts.postableCount, { key: "post", label: "Провести", icon: CircleCheckBig, disabled, run: () => void batchActions.handlePostBatch(documents, ids) }),
        ...command(canDocUnpost, counts.unpostableCount, { key: "unpost", label: "Отменить проведение", icon: CircleOff, disabled, run: () => void batchActions.handleUnpostBatch(documents, ids) }),
      ],
    }
  }, [isDocumentMode, selectAllByFilter, canMarkItems, canDocSetDeletionMark, canDocPost, canDocUnpost, batchActions, handleToggleCatalogDeletionMark])

  // ── Document mode: context menu ───────────────────────────────────
  const renderDocContextMenu = useCallback((item: T, targets: T[]) => {
    if (!isDocumentMode) return null
    const isBatch = selectAllByFilter || targets.length > 1
    const { deletion, posting } = rowCommands(targets)
    const virtualTotal = totalCount === null ? null : Math.max(0, totalCount - excludedIds.length)
    const fmtCount = (n: number | null) =>
      selectAllByFilter
        ? virtualTotal === null ? " по отбору" : ` (${virtualTotal.toLocaleString("ru-RU")})`
        : isBatch ? ` (${n})` : ""
    const menuItem = ({ key, label, icon: Icon, count, disabled, run }: RowCommand) => (
      <ContextMenuItem key={key} disabled={disabled} onClick={run}>
        <Icon className="mr-2 h-4 w-4" />
        {label}{fmtCount(count)}
        {!isBatch && (key === "mark" || key === "unmark") && <ContextMenuShortcut>Del</ContextMenuShortcut>}
      </ContextMenuItem>
    )

    return (
      <>
        {createHref && (
          <ContextMenuItem onClick={() => createHref && router.push(createHref)}>
            <Plus className="mr-2 h-4 w-4" />
            Создать
            <ContextMenuShortcut>Ins</ContextMenuShortcut>
          </ContextMenuItem>
        )}
        {!isBatch && canCopy && (
          <ContextMenuItem onClick={() => copyFromItem(item)}>
            <Copy className="mr-2 h-4 w-4" />
            Создать копию
            <ContextMenuShortcut>F9</ContextMenuShortcut>
          </ContextMenuItem>
        )}
        {!isBatch && canDocUpdate && (
          <ContextMenuItem onClick={() => router.push(editHref(item))}>
            <Pencil className="mr-2 h-4 w-4" />
            Изменить
            <ContextMenuShortcut>F2</ContextMenuShortcut>
          </ContextMenuItem>
        )}
        {deletion.length > 0 && <ContextMenuSeparator />}
        {deletion.map(menuItem)}
        {posting.length > 0 && <ContextMenuSeparator />}
        {posting.map(menuItem)}
      </>
    )
  }, [isDocumentMode, createHref, canDocUpdate, canCopy, copyFromItem, rowCommands, selectAllByFilter, totalCount, excludedIds, editHref, router])

  // ── Catalog mode: context menu ────────────────────────────────────
  const renderCatalogContextMenu = useCallback((item: T, targets: T[]) => {
    if (isDocumentMode) return null
    const isBatch = targets.length > 1
    const { deletion } = rowCommands(targets)
    const canCopyItem = !isBatch && canCopy

    return (
      <>
        {createHref && (
          <ContextMenuItem onClick={() => router.push(createHref)}>
            <Plus className="mr-2 h-4 w-4" />
            Создать
            <ContextMenuShortcut>Ins</ContextMenuShortcut>
          </ContextMenuItem>
        )}
        {canCopyItem && (
          <ContextMenuItem onClick={() => copyFromItem(item)}>
            <Copy className="mr-2 h-4 w-4" />
            Создать копию
            <ContextMenuShortcut>F9</ContextMenuShortcut>
          </ContextMenuItem>
        )}
        {!isBatch && (
          <ContextMenuItem onClick={() => router.push(editHref(item))}>
            <Pencil className="mr-2 h-4 w-4" />
            Изменить
            <ContextMenuShortcut>F2</ContextMenuShortcut>
          </ContextMenuItem>
        )}
        {massEditKey && (
          <ContextMenuItem onClick={() => openMassEdit(targets.map((t) => t.id), (id) => targets.find((t) => t.id === id))}>
            <ListChecks className="mr-2 h-4 w-4" />
            Изменить реквизиты…{isBatch ? ` (${targets.length})` : ""}
          </ContextMenuItem>
        )}
        {deletion.length > 0 && <ContextMenuSeparator />}
        {deletion.map(({ key, label, icon: Icon, count, run }) => (
          <ContextMenuItem key={key} onClick={run}>
            <Icon className="mr-2 h-4 w-4" />
            {label}{isBatch ? ` (${count})` : ""}
            {!isBatch && <ContextMenuShortcut>Del</ContextMenuShortcut>}
          </ContextMenuItem>
        ))}
      </>
    )
  }, [isDocumentMode, editHref, router, createHref, canCopy, copyFromItem, rowCommands, massEditKey, openMassEdit])

  // ── Resolve effective handlers (document mode auto-generated vs catalog mode vs custom override) ──
  const hasDocContextMenu = !!createHref || canDocCopy || canDocUpdate || canDocSetDeletionMark || canDocPost || canDocUnpost
  const renderRecordMenu = records?.renderContextMenu
  const renderRowMenu = records
    ? renderRecordMenu && ((item: T, targets: T[]) => renderRecordMenu(item, targets, refresh))
    : (canCreate ? config.renderContextMenu : undefined) ?? (
    isDocumentMode ? (hasDocContextMenu ? renderDocContextMenu : undefined) : renderCatalogContextMenu
  )
  // The row's commands, then the filter by the value of the cell under the pointer (1C "Найти: …").
  const addFilterRef = useRef<((key: string, entry: FilterEntry) => void) | null>(null)
  const renderContextMenu = (item: T, targets: T[], cell: MenuCell | null) => {
    const commands = renderRowMenu?.(item, targets)
    const column = cell && effectiveColumns.find((col) => col.key === cell.columnKey)
    const filter = column && cellValueFilter(item as JsonObject, column, fieldsMeta)
    if (!filter) return commands ?? null
    const { value } = filter.entry
    const shown = cell.text.replace(/\s+/g, " ") || (typeof value === "boolean" ? (value ? "Да" : "Нет") : "")
    const text = shown ? `Отобрать: ${filter.field.label} — ${shown}` : `Отобрать: ${filter.field.label}`
    return (
      <>
        {commands}
        {commands && <ContextMenuSeparator />}
        <ContextMenuItem title={text} onClick={() => addFilterRef.current?.(filter.field.key, filter.entry)}>
          <ListFilter className="mr-2 h-4 w-4 shrink-0" />
          <span className="truncate">{text}</span>
        </ContextMenuItem>
      </>
    )
  }
  const effectiveCopyClick = !canCreate || records ? undefined : config.onCopyClick !== undefined
    ? config.onCopyClick
    : canCopy
      ? (focusedId || selectedIds.length === 1 ? handleCopy : null)
      : undefined
  const effectiveSelectAll = isDocumentMode && canDocBatchActionByFilter
    ? { activateSelectAll, clearSelection }
    : undefined

  // ── Selection bar ─────────────────────────────────────────────────
  const massEditSelected = () => openMassEdit(selectedIds, (id) => items.find((item) => item.id === id) ?? selectedRecords.get(id))
  const selectionCommands = (): RowCommand[] => {
    if (!tableActive || records || !(selectAllByFilter || selectedIds.length)) return []
    const byId = new Map(items.map((item) => [item.id, item]))
    const targets = selectedIds.flatMap((id) => byId.get(id) ?? selectedRecords.get(id) ?? [])
    const { posting, deletion } = rowCommands(targets, selectedIds)
    const massEdit: RowCommand[] = massEditKey
      ? [{ key: "mass-edit", label: "Изменить реквизиты…", icon: ListChecks, count: selectedIds.length, run: massEditSelected }]
      : []
    return [...posting, ...massEdit, ...deletion]
  }
  const barCommands = selectionCommands()

  // ── Cards on a phone ──────────────────────────────────────────────
  const phone = useIsMobile()
  const openItem = (item: T) => records ? records.onOpen(item, refresh) : router.push(editHref(item))
  const canPick = phone && tableActive && !records
    && (canMarkItems || !!massEditKey || canDocSetDeletionMark || canDocPost || canDocUnpost)
  // «Выбрать несколько» shows the ticks before anything is ticked; after that the ticks themselves keep them.
  const [pickingStarted, setPickingStarted] = useState(false)
  const ticked = selectAllByFilter || selectedIds.length > 0
  if (pickingStarted && (ticked || !canPick)) setPickingStarted(false)
  const picking = phone && tableActive && (ticked || pickingStarted)
  const stopPicking = () => {
    setPickingStarted(false)
    clearSelection()
  }
  const selectShown = () => selectRows([...new Set([...selectedIds, ...items.map((item) => item.id)])], "replace")
  const selectedCount = !selectAllByFilter ? selectedIds.length : totalCount === null ? null : Math.max(0, totalCount - excludedIds.length)
  const [filterSlot, setFilterSlot] = useState<HTMLElement | null>(null)
  const [sortOpen, setSortOpen] = useState(false)
  const sortableColumns = effectiveColumns.filter((column) => column.sortable)

  const metaLabel = useMetadataStore((s) => s.getLabel(config.entityKey, "plural"))
  const title = metaLabel || config.title

  // ── List Export ────────────────────────────────────────────────────────
  const { exportToExcel, exporting } = useListExport({
    basePath: canExportList ? config.basePath ?? "" : "",
  })

  const handleExport = useCallback(() => {
    if (!appliedQuery) return
    const cols: ExportColumn[] = effectiveColumns.map((c) => ({
      key: c.key,
      label: c.label,
    }))
    exportToExcel({
      columns: cols,
      filters: currentFilters,
      orderBy: sortColumn ? `${sortDirection === "desc" ? "-" : ""}${sortColumn}` : undefined,
      includeDeleted: showDeleted,
      search: appliedQuery.search,
    })
  }, [effectiveColumns, exportToExcel, sortColumn, sortDirection, showDeleted, appliedQuery, currentFilters])

  // ── Column resize with persistence ────────────────────────────────────
  const storedWidths = useUserPrefsStore((s) => s.getListColumnWidths(config.entityKey))
  const setListColumnWidths = useUserPrefsStore((s) => s.setListColumnWidths)

  const resizeDefs = useMemo(
    () => effectiveColumns.map((col) => ({ key: col.key, width: col.width, minWidth: col.minWidth })),
    [effectiveColumns]
  )

  const handleWidthsChange = useCallback(
    (widths: Record<string, number>) => setListColumnWidths(config.entityKey, widths),
    [config.entityKey, setListColumnWidths]
  )

  const { colWidths, onResizeStart, isResizing } = useColumnResize({
    columns: resizeDefs,
    storedWidths,
    onWidthsChange: handleWidthsChange,
  })

  // ── Mod+F → focus search input (M5) ───────────────────────────────
  const searchInputRef = useRef<HTMLInputElement | null>(null)
  useShortcut("list.search", "mod+f", "Поиск", "list", () => {
    searchInputRef.current?.focus()
    searchInputRef.current?.select()
  })

  const columnFilterContext = useColumnFilterContext({
    focusedColumnKey,
    focusedId,
    items,
    columns: effectiveColumns,
    fieldsMeta,
  })

  // ── Mod+Shift+E → export to Excel ─────────────────────────────────
  useShortcut("list.export", "mod+shift+e", "Экспорт в Excel", "list", () => {
    if (config.basePath && canExportList && !exporting) handleExport()
  })

  // ── Scroll restoration on tab switch (M2) ─────────────────────────
  const scrollRestoring = useScrollRestore(scrollContainerRef, {
    viewportHandleRef,
    ready: !loading && tableActive,
  })
  const boundaryLoadPaused = scrollRestoring || refreshing || !!error || !appliedQuery

  // ── Saved Views ───────────────────────────────────────────────────
  const getCurrentConfig = useCallback((): ListViewConfig => ({
    filters: initialFilterValues,
    columns: hasColumnChooser ? colChooser.visibleKeys : effectiveColumns.map((c) => c.key),
    sortColumn: sortColumn ?? null,
    sortDir: sortDirection,
  }), [initialFilterValues, hasColumnChooser, colChooser.visibleKeys, effectiveColumns, sortColumn, sortDirection])

  const [viewResetKey, setViewResetKey] = useState(0)

  const handleApplyViewConfig = useCallback((viewConfig: ListViewConfig) => {
    // Apply filters
    handleFilterValuesChange(viewConfig.filters ?? {})
    // Apply columns (if column chooser enabled)
    if (hasColumnChooser && viewConfig.columns?.length > 0) {
      colChooser.reorderColumns(viewConfig.columns)
    }
    // Apply sort
    if (viewConfig.sortColumn) {
      setSort(viewConfig.sortColumn, viewConfig.sortDir)
    }
    // Force FilterSidebar remount to pick up new initialFilterValues from store.
    setViewResetKey((k) => k + 1)
  }, [handleFilterValuesChange, hasColumnChooser, colChooser, setSort])

  // An empty list says whether there is nothing at all or nothing of what was asked.
  const narrowed = !!appliedQuery && (!!appliedQuery.search || !!appliedQuery.filter?.length)
  const showEverything = () => {
    setSearchQuery("")
    changeConditions({})
    setViewResetKey((k) => k + 1)
  }

  const missing = config.genitivePlural ?? entity?.presentation.genitivePlural
  // The commands of the toolbar that put the first record into an empty list.
  const firstRecord = (createHref || records?.onCreate) && (
    <div className="flex flex-wrap items-center justify-center gap-2">
      {createHref ? (
        <Button size="sm" asChild><Link href={createHref}><Plus className="mr-1.5 h-3.5 w-3.5" />Создать</Link></Button>
      ) : (
        <Button size="sm" onClick={() => records?.onCreate?.(refresh)}><Plus className="mr-1.5 h-3.5 w-3.5" />Создать</Button>
      )}
      {canImport && (
        <Button variant="outline" size="sm" onClick={() => setImportOpen(true)}><FileUp className="mr-1.5 h-3.5 w-3.5" />Загрузить из файла</Button>
      )}
    </div>
  )

  const listViewsHook = useListViews({
    entityType: config.entityKey,
    onApplyConfig: handleApplyViewConfig,
    getCurrentConfig,
  })
  const shownView = currentView(listViewsHook.views, listViewsHook.activeViewId, initialFilterValues)
  const chooseView = (id: string | null) => {
    // Without a view the conditions are the user's own: there is nothing to leave.
    if (id === null && !shownView) return
    listViewsHook.selectView(id)
    if (id === null) {
      handleFilterValuesChange({})
      setViewResetKey((k) => k + 1)
    }
  }
  /** The conditions the filter panel applies: with all of them dropped the list leaves its view. */
  const changeConditions = (next: FilterValues) => {
    handleFilterValuesChange(next)
    if (shownView && hasConditions(shownView.config.filters) && !hasConditions(next)) listViewsHook.selectView(null)
  }
  const hasViews = listViewsHook.views.length > 0
  const shouldRenderFilterSidebar = isPrefsLoaded && (fieldsMeta.length > 0 || fieldsMetaLoading)

  const [isSelectionPanelCollapsed, setIsSelectionPanelCollapsed] = useState(() => {
    if (typeof window === "undefined") return false
    const stored = window.localStorage.getItem(SELECTION_PANEL_STORAGE_KEY)
    return stored !== null ? stored === "true" : false
  })

  const toggleSelectionPanel = useCallback(() => {
    setIsSelectionPanelCollapsed((prev) => {
      const next = !prev
      window.localStorage.setItem(SELECTION_PANEL_STORAGE_KEY, String(next))
      return next
    })
  }, [])

  const focusedItem = useMemo(
    () => items.find((item) => item.id === focusedId) ?? null,
    [items, focusedId],
  )

  const focusedItemTitle = useMemo(() => {
    if (!focusedItem) return null
    const candidate = focusedItem as { number?: string; name?: string }
    return candidate.number ?? candidate.name ?? null
  }, [focusedItem])

  const showDetails = (item: T) => {
    onRowClick(item)
    if (isSelectionPanelCollapsed) toggleSelectionPanel()
  }
  // A long press also starts ticking, and shows the details a tap no longer does.
  const renderCardMenu = (item: T, targets: T[], cell: MenuCell | null) => {
    const menu = renderContextMenu(item, targets, cell)
    if (!canPick && !config.renderSelectionPanel) return menu
    return (
      <>
        {canPick && (
          <ContextMenuItem onClick={() => toggleItem(item.id, false)}>
            <ListChecks className="mr-2 h-4 w-4" />
            {selectedIds.includes(item.id) ? "Снять выбор" : "Выбрать"}
          </ContextMenuItem>
        )}
        {config.renderSelectionPanel && (
          <ContextMenuItem onClick={() => showDetails(item)}>
            <PanelBottomOpen className="mr-2 h-4 w-4" />
            Показать детали
          </ContextMenuItem>
        )}
        {menu && <ContextMenuSeparator />}
        {menu}
      </>
    )
  }
  const resetFilters = error && isPrefsLoaded && !appliedQuery
    && <Button variant="outline" size="sm" onClick={() => changeConditions({})}>Сбросить отбор</Button>
  const views: { mode: ListViewMode; label: string; icon: LucideIcon; offered: boolean }[] = [
    { mode: "table", label: "Показать списком", icon: Table2, offered: true },
    { mode: "kanban", label: "Показать канбаном", icon: Kanban, offered: hasKanban },
    { mode: "calendar", label: "Показать календарём", icon: CalendarDays, offered: hasCalendar },
  ]
  const otherViews = views.filter(({ mode, offered }) => offered && mode !== viewMode)

  return (
    <div className="flex h-full flex-col" data-list-page>
      <DataToolbar
        title={title}
        onCreateHref={createHref}
        onCreate={records?.onCreate && (() => records.onCreate?.(refresh))}
        showSearch={!records}
        // On a phone a tap opens the row, so there is no current one to copy: the command is in its menu.
        onCopyClick={phone ? undefined : effectiveCopyClick}
        crowded={hasViews || hasAltViews}
        viewMenu={(shouldRenderFilterSidebar || hasViews) && (
          <ListViewMenu
            saved={listViewsHook}
            view={shownView}
            filters={initialFilterValues}
            onSelect={chooseView}
          />
        )}
        searchValue={searchQuery}
        onSearchChange={setSearchQuery}
        searchInputRef={(el) => { searchInputRef.current = el }}
        selectionBar={barCommands.length > 0 ? (
          <ListSelectionBar
            selectedCount={selectedCount}
            selectAllByFilter={selectAllByFilter}
            commands={barCommands}
            onClear={clearSelection}
          />
        ) : undefined}
        picking={picking ? {
          heading: <ListPickingHeading selectedCount={selectedCount} selectAllByFilter={selectAllByFilter} onClear={stopPicking} />,
          commands: <ListPickingCommands selectedCount={selectedCount} commands={barCommands} />,
        } : undefined}
        filterSlotRef={phone ? setFilterSlot : undefined}
        extraButtons={phone ? resetFilters : (
          <>
            {resetFilters}
            {hasAltViews && (
              <div className="inline-flex items-center rounded-md border bg-muted/40 p-0.5" role="group" aria-label="Режим отображения">
                <Button
                  type="button"
                  variant={viewMode === "table" ? "secondary" : "ghost"}
                  size="sm"
                  className={cn("h-[1.625rem] gap-1 px-2 text-xs", viewMode === "table" && "bg-background shadow-xs")}
                  title="Таблица"
                  onClick={() => setViewMode("table")}
                >
                  <Table2 className="h-3.5 w-3.5" />
                  <span className="sr-only [@container(min-width:1040px)]:not-sr-only">Таблица</span>
                </Button>
                {hasKanban && (
                  <Button
                    type="button"
                    variant={viewMode === "kanban" ? "secondary" : "ghost"}
                    size="sm"
                    className={cn("h-[1.625rem] gap-1 px-2 text-xs", viewMode === "kanban" && "bg-background shadow-xs")}
                    title="Канбан"
                    onClick={() => setViewMode("kanban")}
                  >
                    <Kanban className="h-3.5 w-3.5" />
                    <span className="sr-only [@container(min-width:1040px)]:not-sr-only">Канбан</span>
                  </Button>
                )}
                {hasCalendar && (
                  <Button
                    type="button"
                    variant={viewMode === "calendar" ? "secondary" : "ghost"}
                    size="sm"
                    className={cn("h-[1.625rem] gap-1 px-2 text-xs", viewMode === "calendar" && "bg-background shadow-xs")}
                    title="Календарь"
                    onClick={() => setViewMode("calendar")}
                  >
                    <CalendarDays className="h-3.5 w-3.5" />
                    <span className="sr-only [@container(min-width:1040px)]:not-sr-only">Календарь</span>
                  </Button>
                )}
              </div>
            )}
          </>
        )}
        menuItems={[
          { label: "Обновить", icon: RefreshCw, onClick: refresh },
          ...(phone ? [
            ...(tableActive && sortableColumns.length > 0 ? [{ label: "Сортировка", icon: ArrowUpDown, onClick: () => setSortOpen(true) }] : []),
            ...(canPick && items.length > 0 ? [{ label: "Выбрать несколько", icon: SquareCheckBig, onClick: () => setPickingStarted(true) }] : []),
            ...otherViews.map(({ mode, label, icon }) => ({ label, icon, onClick: () => setViewMode(mode) })),
          ] : []),
          ...(config.withoutMetadata || records ? [] : [{
            label: "Помеченные на удаление",
            checked: showDeleted,
            onClick: toggleShowDeleted,
          }]),
          ...(canImport ? [{ label: "Загрузить из файла…", icon: FileUp, onClick: () => setImportOpen(true) }] : []),
          // On a phone rows are ticked first, and the command is over them.
          ...(massEditKey && !phone ? [{
            label: selectedIds.length > 0 ? `Изменить реквизиты… (${selectedIds.length})` : "Изменить реквизиты…",
            icon: ListChecks,
            onClick: massEditSelected,
          }] : []),
        ]}
        onColumnChooserClick={hasColumnChooser ? () => setColumnChooserOpen(true) : undefined}
        onExportClick={config.basePath && canExportList ? handleExport : undefined}
        showExport={!records}
        exporting={exporting}
      />
      {disabledOptionLabel && (
        <Alert>
          <AlertDescription>Опция «{disabledOptionLabel}» выключена. Новые объекты создать нельзя.</AlertDescription>
        </Alert>
      )}
      {canImport && (
        <CatalogImportDialog
          open={importOpen}
          onOpenChange={setImportOpen}
          basePath={config.basePath ?? ""}
          title={title}
          onImported={refresh}
          disabledOptionLabel={disabledOptionLabel}
        />
      )}

      <div className="flex flex-1 overflow-hidden">
        <div className="flex flex-1 flex-col min-w-0 overflow-hidden">
          <ScrollArea className="flex-1" viewportRef={scrollContainerRef} fitWidth={phone && tableActive}>
            <ListContent
              initialLoading={loading}
              refreshing={refreshing}
              error={error}
              isEmpty={!appliedQuery || (tableActive && items.length === 0 && !hasMore)}
              onRetry={refresh}
              emptyMessage={narrowed ? "По этим условиям ничего не найдено" : missing && `Здесь пока нет ${missing}`}
              emptyDescription={narrowed ? undefined : config.description ?? entity?.presentation.description}
              emptyAction={narrowed ? <Button variant="outline" size="sm" onClick={showEverything}>Сбросить поиск и отбор</Button> : firstRecord}
            >
              {viewMode === "kanban" && kanbanConfig ? (
                <ListKanbanView
                  fetcher={config.fetcher}
                  query={appliedQuery}
                  config={kanbanConfig}
                  focusedId={focusedId}
                  onCardClick={onRowClick}
                  onCardOpen={(item) => router.push(editHref(item))}
                  renderPrefix={config.renderPrefix}
                  rowClassName={config.rowClassName}
                />
              ) : viewMode === "calendar" && config.views?.calendar ? (
                <ListCalendarView
                  fetcher={config.fetcher}
                  query={appliedQuery}
                  config={config.views.calendar}
                  focusedId={focusedId}
                  onMonthChange={clearCard}
                  onItemClick={onRowClick}
                  onItemOpen={(item) => router.push(editHref(item))}
                  renderPrefix={config.renderPrefix}
                />
              ) : (
                <>
                  {loadingPrev && (
                    <div className="sticky top-10 max-md:top-0 z-20 h-0 overflow-visible pointer-events-none flex justify-center">
                      <span className="mt-1 rounded-full border bg-background/95 px-3 py-1 text-xs text-muted-foreground shadow-sm">
                        Загрузка предыдущих строк…
                      </span>
                    </div>
                  )}
                  {phone ? (
                    <ListCards
                      label={title}
                      data={items}
                      columns={shownColumns}
                      hints={config.card}
                      picking={picking}
                      selectedIds={selectedIds}
                      selectedRecords={selectedRecords}
                      focusedId={focusedId}
                      onOpen={(item) => {
                        onRowClick(item)
                        openItem(item)
                      }}
                      onToggle={(id) => toggleItem(id, false)}
                      scrollContainerRef={scrollContainerRef}
                      revealTarget={revealTarget}
                      hasMore={hasMore}
                      hasPrev={hasPrev}
                      loadingMore={loadingMore}
                      loadingPrev={loadingPrev}
                      onLoadMore={loadMore}
                      onLoadPrev={loadPrev}
                      suppressBoundaryLoad={boundaryLoadPaused}
                      resetScrollKey={String(windowRevision)}
                      scrollTopKey={windowQuery}
                      viewportHandleRef={viewportHandleRef}
                      renderPrefix={config.renderPrefix}
                      rowClassName={config.rowClassName}
                      renderContextMenu={renderRowMenu || fieldsMeta.length > 0 || canPick ? renderCardMenu : undefined}
                    />
                  ) : <DataTable
                    data={items}
                    columns={shownColumns}
                    selectedIds={selectedIds}
                    selectedRecords={selectedRecords}
                    selectAllByFilter={selectAllByFilter}
                    isAllSelected={isAllSelected}
                    isIndeterminate={isIndeterminate}
                    onToggleAll={toggleAll}
                    onToggleItem={toggleItem}
                    sortColumn={sortColumn}
                    sortDirection={sortDirection}
                    onSort={handleSort}
                    focusedId={focusedId}
                    focusedColumnKey={focusedColumnKey}
                    onRowClick={onRowClick}
                    onCellClick={focusCell}
                    onSelectRows={selectRows}
                    onRowDoubleClick={openItem}
                    scrollContainerRef={scrollContainerRef}
                    revealTarget={revealTarget}
                    hasMore={hasMore}
                    hasPrev={hasPrev}
                    loadingMore={loadingMore}
                    loadingPrev={loadingPrev}
                    onLoadMore={loadMore}
                    onLoadPrev={loadPrev}
                    suppressBoundaryLoad={boundaryLoadPaused}
                    resetScrollKey={String(windowRevision)}
                    scrollTopKey={windowQuery}
                    viewportHandleRef={viewportHandleRef}
                    colWidths={colWidths}
                    onResizeStart={onResizeStart}
                    isResizing={isResizing}
                    renderPrefix={config.renderPrefix}
                    rowClassName={config.rowClassName}
                    renderContextMenu={renderRowMenu || fieldsMeta.length > 0 ? renderContextMenu : undefined}
                  />}
                  {loadingMore && (
                    <div className="flex items-center justify-center py-2 text-xs text-muted-foreground">
                      Загрузка следующих строк…
                    </div>
                  )}
                </>
              )}
            </ListContent>
            {/* Without it a table or a board wider than the area is cut off, as beside the open filters. */}
            <ScrollBar orientation="horizontal" />
          </ScrollArea>

          {/* Status line: the list's size and the selection, outside the rows so it never covers them. */}
          {tableActive && appliedQuery && !loading && !error && !(rowsComplete && items.length === 0) && (
            <div className="flex h-8 shrink-0 items-center gap-4 border-t border-border px-3" data-list-status>
              {/* A phone has no room for the count beside the offer to tick them all. */}
              {(rowsComplete || !picking) && <ListCount loaded={items.length} complete={rowsComplete} counter={counter} />}
              <ListSelectionStatus
                selectedCount={selectedIds.length}
                totalCount={totalCount}
                selectAllByFilter={!!effectiveSelectAll && selectAllByFilter}
                excludedCount={excludedIds.length}
                // Cards have no header with a tick for all of them.
                onSelectAll={effectiveSelectAll?.activateSelectAll ?? (picking && !isAllSelected ? selectShown : undefined)}
                selectAllLabel={effectiveSelectAll || rowsComplete ? undefined : `Выбрать показанные ${items.length.toLocaleString("ru-RU")}`}
                hideCount={picking}
                onClearAll={effectiveSelectAll?.clearSelection}
              />
            </div>
          )}

          {config.renderSelectionPanel && (
            <div
              className={cn(
                "shrink-0 border-t bg-card",
                isSelectionPanelCollapsed && "h-9"
              )}
            >
              <div
                className={cn(
                  "flex cursor-pointer items-center justify-between bg-muted/20 px-3 text-xs text-muted-foreground hover:bg-muted/30 transition-colors select-none",
                  isSelectionPanelCollapsed ? "h-full" : "h-9 border-b"
                )}
                onClick={toggleSelectionPanel}
              >
                <span className="flex items-center gap-1.5 font-medium text-foreground/80">
                  <FileText className="h-4 w-4 text-muted-foreground" />
                  {focusedItemTitle ? `Детали: ${focusedItemTitle}` : "Детали выбранного документа"}
                </span>
                <TooltipProvider delayDuration={300}>
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        variant="ghost"
                        size="icon"
                        className="h-7 w-7 text-muted-foreground hover:text-foreground shrink-0"
                        onClick={(e) => {
                          e.stopPropagation()
                          toggleSelectionPanel()
                        }}
                      >
                        {isSelectionPanelCollapsed ? (
                          <PanelBottomOpen className="h-4 w-4" />
                        ) : (
                          <PanelBottomClose className="h-4 w-4" />
                        )}
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent side="top">
                      {isSelectionPanelCollapsed ? "Развернуть панель деталей" : "Свернуть панель деталей"}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              </div>

              {!isSelectionPanelCollapsed && (
                <div className="max-h-72 overflow-y-auto">
                  {config.renderSelectionPanel(focusedItem, refresh)}
                </div>
              )}
            </div>
          )}
        </div>

        {shouldRenderFilterSidebar && (
          <FilterSidebar
            key={`${config.entityKey}-filters-${viewResetKey}`}
            showGroups={false}
            showDetails={false}
            fieldsMeta={fieldsMeta}
            onOpenReference={openReference}
            defaultSelectedKeys={config.defaultFilterKeys}
            periodField={config.periodField}
            onFilterValuesChange={changeConditions}
            initialFilterValues={initialFilterValues}
            columnFilterContext={columnFilterContext}
            addFilterRef={addFilterRef}
            phoneButtonSlot={filterSlot}
            phoneButtonIcon={hasViews}
          />
        )}
      </div>

      {phone && (
        <ListSortSheet
          open={sortOpen}
          onOpenChange={setSortOpen}
          columns={sortableColumns}
          sortColumn={sortColumn}
          sortDirection={sortDirection}
          onSort={handleSort}
        />
      )}

      {/* Column Chooser */}
      {hasColumnChooser && (
        <ColumnChooserPopover
          allColumns={colChooser.orderedAllColumns}
          visibleKeys={colChooser.visibleKeys}
          onToggle={colChooser.toggleColumn}
          onReorder={colChooser.reorderColumns}
          onReset={colChooser.resetColumns}
          open={columnChooserOpen}
          onOpenChange={setColumnChooserOpen}
        />
      )}
    </div>
  )
}
