"use client"

import type { JsonObject } from "@/lib/json-value"

import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react"
import { defaultRangeExtractor, useVirtualizer } from "@tanstack/react-virtual"
import { ArrowDown, ArrowUp, ArrowUpDown } from "lucide-react"
import { toast } from "sonner"
import { Checkbox } from "@/components/ui/checkbox"
import { cn } from "@/lib/utils"
import { summarize, type SummaryOperand } from "@/lib/selection-summary"
import { rowMoveTarget, rowRange } from "@/lib/row-selection"
import { SelectionSummaryPopover } from "@/components/shared/selection-summary-popover"
import { useCompactMode } from "@/hooks/useCompactMode"
import {
    ContextMenu,
    ContextMenuTrigger,
    ContextMenuContent,
} from "@/components/ui/context-menu"

// ── Types ───────────────────────────────────────────────────────────────

export interface Column<T> {
    /** Unique key matching a field in T (used for sorting). */
    key: string
    /** Column header label. */
    label: string
    /** Text alignment. Default = 'left'. */
    align?: "left" | "right" | "center"
    /** Whether column is sortable. Default = false. */
    sortable?: boolean
    /** Custom cell renderer. Falls back to `String(item[key])`. */
    render?: (item: T) => React.ReactNode
    /** Extra className applied to both th and td. */
    className?: string
    /** Default width in pixels. Used as initial width for resize. */
    width?: number
    /** Minimum width in pixels for resize. Default = 60. */
    minWidth?: number
    /** Canonical filter field key (e.g. networkId for a `network` display column). */
    filterKey?: string
    /** Number of a row for selection totals; absent for non-numeric columns. */
    summary?: (item: T) => SummaryOperand | null
    /** Public list-row JSON keys required to render or summarize this column. */
    requiredFields?: readonly string[]
}

export interface TableScrollAnchor {
    rowId: string
    rowOffset: number
}

export interface TableViewportHandle {
    getAnchor: () => TableScrollAnchor | null
    resolveAnchorTop: (anchor: TableScrollAnchor) => number | null
}

export interface DataTableProps<T extends { id: string }> {
    /** Items to display. */
    data: T[]
    /** Column definitions. */
    columns: Column<T>[]

    // ── Selection (from useListSelection) ──────────────────────────────
    selectedIds: string[]
    /** Snapshot of explicitly selected rows, including rows evicted from the active window. */
    selectedRecords?: ReadonlyMap<string, T>
    /** True when Gmail-style "select all by filter" is active. */
    selectAllByFilter?: boolean
    isAllSelected: boolean
    isIndeterminate: boolean
    onToggleAll: () => void
    onToggleItem: (id: string, shiftKey: boolean) => void

    // ── Sorting (controlled, from useUrlSort) ─────────────────────────
    /** Currently sorted column key. */
    sortColumn?: string | null
    /** Current sort direction. */
    sortDirection?: "asc" | "desc"
    /** Called when user clicks a sortable column header. */
    onSort?: (key: string) => void

    // ── Row actions ────────────────────────────────────────────────────
    /** Called on single-click of a row (current-row focus / preview). */
    onRowClick?: (item: T) => void
    /** Called on click of a data cell. Sets the current column for Alt+F. */
    onCellClick?: (item: T, columnKey: string) => void
    /**
     * Row selection by cell clicks (1C style): Shift+click selects the rows
     * from the anchor (the current row before the first Shift+click) to the
     * clicked one ("replace"); Cmd/Ctrl+click toggles the clicked row.
     * With the current row selected, a numeric current column shows totals.
     */
    onSelectRows?: (ids: string[], mode: "replace" | "toggle") => void
    /** Called on double-click of a row. */
    onRowDoubleClick?: (item: T) => void
    /** ID of the current row. Independent of checkbox selection. */
    focusedId?: string | null
    /** Key of the current column (the cell last clicked in the current row). */
    focusedColumnKey?: string | null

    // ── Virtualization & windowing ────────────────────────────────────
    /** Scroll viewport element (Radix ScrollArea viewport). */
    scrollContainerRef?: React.RefObject<HTMLElement | null>
    /** One-shot target to center and focus after ?around= load. */
    revealTarget?: { id: string } | null
    /** Whether more rows exist below the current window. */
    hasMore?: boolean
    /** Whether previous rows exist above the current window. */
    hasPrev?: boolean
    /** True while a forward page request is in flight. */
    loadingMore?: boolean
    /** True while a backward page request is in flight. */
    loadingPrev?: boolean
    /** Request next page when approaching bottom window boundary. */
    onLoadMore?: () => void
    /** Request previous page when approaching top window boundary. */
    onLoadPrev?: () => void
    /** Pause top-boundary auto-loading while initial tab scroll restore is pending. */
    suppressBoundaryLoad?: boolean
    /** Changes when query/sort/filter changes so old scroll anchors are not reused. */
    resetScrollKey?: string
    /** Query the rows answer: rows of another one are read from the top. */
    scrollTopKey?: string | null
    /** Height reserved at the bottom of the viewport (e.g. sticky selection banner). */
    bottomInset?: number
    /** Exposes row-based scroll anchor helpers for tab scroll restoration. */
    viewportHandleRef?: React.MutableRefObject<TableViewportHandle | null>

    // ── Optional prefix column (e.g. status icon) ─────────────────────
    renderPrefix?: (item: T) => React.ReactNode

    // ── Optional context menu (right-click) ──────────────────────────
    /** When provided, right-clicking a row shows a custom context menu
     *  instead of the browser default. Return ContextMenuItem nodes.
     *  @param item — the row that was right-clicked
     *  @param targets — effective target items: all selected items when the
     *                   right-clicked row is part of the selection, otherwise
     *                   just [item] (1C / Windows Explorer pattern).
     *  @param cell — the cell under the pointer, null outside the data columns.
     *  Returning null opens no menu. */
    renderContextMenu?: (item: T, targets: T[], cell: MenuCell | null) => React.ReactNode

    // ── Optional per-row className (e.g. deletion mark styling) ─────
    /** When provided, the returned className is applied to the row <tr>. */
    rowClassName?: (item: T) => string | undefined

    // ── Column resize ─────────────────────────────────────────────────
    /** Computed pixel widths per column (from useColumnResize). */
    colWidths?: number[]
    /** Callback when user starts dragging a column resize handle. */
    onResizeStart?: (colIndex: number, e: React.MouseEvent) => void
    /** True while a resize is in progress (disables text selection). */
    isResizing?: boolean
}

/** The cell a context menu was opened on. */
export interface MenuCell {
    columnKey: string
    /** What the cell shows. */
    text: string
}

/** Marks the full value a cell copies when its visible text is shortened. */
export const COPY_VALUE_ATTR = "data-copy-value"

const EMPTY_CELL_TEXT = "—"
const VIRTUAL_OVERSCAN = 10
const BOUNDARY_PREFETCH_ROWS = 25
const DEFAULT_ROW_HEIGHT = 36
const COMPACT_ROW_HEIGHT = 28
const INITIAL_VIEWPORT_HEIGHT = 600
const RANGE_OUT_OF_WINDOW_MESSAGE =
    "Начало диапазона вне загруженного окна. Выберите диапазон в пределах загруженных строк или используйте «Выбрать всё по отбору»."

function isEditable(el: Element | null): boolean {
    if (!el) return false
    if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) return true
    return el instanceof HTMLElement && el.isContentEditable
}

/** Text a cell puts on the clipboard: an explicit full value, else what it shows. */
export function cellCopyText(cell: HTMLElement): string {
    const marked = cell.matches(`[${COPY_VALUE_ATTR}]`)
        ? cell
        : cell.querySelector<HTMLElement>(`[${COPY_VALUE_ATTR}]`)
    const text = marked
        ? marked.getAttribute(COPY_VALUE_ATTR) ?? ""
        : (cell.innerText || cell.textContent || "").trim()
    return text === EMPTY_CELL_TEXT ? "" : text
}

function SortIcon({
    colKey,
    sortColumn,
    sortDirection,
}: {
    colKey: string
    sortColumn: string | null
    sortDirection: "asc" | "desc"
}) {
    if (sortColumn !== colKey) {
        return <ArrowUpDown aria-hidden="true" className="ml-1 inline h-3 w-3 shrink-0 opacity-0 group-hover:opacity-40 group-focus-visible:opacity-40" />
    }
    return sortDirection === "asc" ? (
        <ArrowUp aria-hidden="true" className="ml-1 inline h-3 w-3 shrink-0 text-primary" />
    ) : (
        <ArrowDown aria-hidden="true" className="ml-1 inline h-3 w-3 shrink-0 text-primary" />
    )
}

function alignClass(align?: "left" | "right" | "center"): string {
    if (align === "right") return "text-right"
    if (align === "center") return "text-center"
    return "text-left"
}

/** Row interactions, stable across renders so unchanged rows skip re-rendering. */
interface RowEvents<T> {
    click: (item: T) => void
    doubleClick: (item: T) => void
    toggle: (id: string, shiftKey: boolean) => void
    cellClick: (item: T, columnKey: string, event: React.MouseEvent) => void
    dismissSummary: () => void
}

interface DataTableRowProps<T extends { id: string }> {
    item: T
    columns: Column<T>[]
    isSelected: boolean
    isFocused: boolean
    /** The current column, given to the current row only. */
    currentColumnKey: string | null
    /** Selection totals shown at the current cell, given to the current row only. */
    summary: ReturnType<typeof summarize> | null
    /** Shift+click extends the selection, so it must not select text. */
    rangeSelect: boolean
    compact: boolean
    renderPrefix?: (item: T) => React.ReactNode
    rowClassName?: (item: T) => string | undefined
    events: RowEvents<T>
}

function DataTableRowImpl<T extends { id: string }>({
    item,
    columns,
    isSelected,
    isFocused,
    currentColumnKey,
    summary,
    rangeSelect,
    compact,
    renderPrefix,
    rowClassName,
    events,
}: DataTableRowProps<T>) {
    const rowH = compact ? "h-7" : "h-9"
    const cellPx = compact ? "px-2" : "px-4"
    return (
        <tr
            data-row-id={item.id}
            tabIndex={-1}
            data-focused={isFocused ? "true" : undefined}
            data-selected={isSelected ? "true" : undefined}
            aria-current={isFocused ? "true" : undefined}
            className={cn(
                // The sticky header and the bottom banner must not cover a row revealed by the keyboard.
                "cursor-pointer border-b border-border/60 transition-colors scroll-mt-10 scroll-mb-12",
                rowH,
                (isFocused || isSelected) && "shadow-[inset_2px_0_0_hsl(var(--ring))]",
                isFocused
                    ? "bg-accent ring-1 ring-inset ring-ring/55"
                    : isSelected
                        ? "bg-accent/85"
                        : "hover:bg-accent/65",
                rowClassName?.(item)
            )}
            onClick={() => events.click(item)}
            onDoubleClick={() => events.doubleClick(item)}
        >
            {/* Checkbox cell — same fixed width as header, centered */}
            <td className="w-[40px] min-w-[40px] max-w-[40px] px-0 py-0">
                <div className={cn("flex items-center justify-center", rowH)}>
                    <Checkbox
                        checked={isSelected}
                        tabIndex={-1}
                        aria-label="Выбрать строку"
                        onClick={(e: React.MouseEvent) => {
                            e.stopPropagation()
                            events.toggle(item.id, e.shiftKey)
                        }}
                        onCheckedChange={() => {
                            /* handled by onClick to capture shiftKey */
                        }}
                    />
                </div>
            </td>

            {/* Optional prefix cell */}
            {renderPrefix && (
                <td className="w-[32px] min-w-[32px] max-w-[32px] px-1 py-0">
                    <div className={cn("flex items-center", rowH)}>
                        {renderPrefix(item)}
                    </div>
                </td>
            )}

            {/* Data cells — fixed height, horizontally clipped */}
            {columns.map((col) => {
                const isCurrentCell = currentColumnKey === col.key
                const cell = (
                    <td
                        key={col.key}
                        data-column-key={col.key}
                        data-current-cell={isCurrentCell ? "true" : undefined}
                        className={cn(
                            "py-0 scroll-mt-10 scroll-mb-12",
                            cellPx, rowH,
                            alignClass(col.align),
                            isCurrentCell && "relative z-[1] shadow-[inset_0_0_0_1px_hsl(var(--ring))]",
                            col.className
                        )}
                        onMouseDown={(event) => { if (event.shiftKey && rangeSelect) event.preventDefault() }}
                        onClick={(event) => events.cellClick(item, col.key, event)}
                    >
                        <div className={cn("flex items-center min-w-0 whitespace-nowrap overflow-hidden text-ellipsis", rowH,
                            col.align === "right" && "justify-end", col.align === "center" && "justify-center")}>
                            {col.render
                                ? col.render(item)
                                : String((item as JsonObject)[col.key] ?? "")}
                        </div>
                    </td>
                )
                return isCurrentCell && summary ? (
                    <SelectionSummaryPopover key={col.key} summary={summary} label={col.label} onDismiss={events.dismissSummary}>
                        {cell}
                    </SelectionSummaryPopover>
                ) : cell
            })}
        </tr>
    )
}

// memo() drops the type parameter; the cast restores it.
const DataTableRow = React.memo(DataTableRowImpl) as typeof DataTableRowImpl

/** The list page (marked data-list-page) whose toolbar hands focus back to the table. */
const LIST_PAGE_SELECTOR = "[data-list-page]"
/** Menus, dialogs and popovers: focus inside them still belongs to what opened them. */
export const OVERLAY_SELECTOR = '[role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"], [data-radix-popper-content-wrapper]'
const OPEN_OVERLAY_SELECTOR = '[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"], [role="menu"][data-state="open"]'

/** Spacer row keeps semantic <table> geometry without entering keyboard nav or a11y tree. */
function SpacerRow({ height, colSpan, slot }: { height: number; colSpan: number; slot: string }) {
    if (height <= 0) return null
    return (
        <tr aria-hidden="true" data-virtual-spacer={slot} className="pointer-events-none border-0">
            <td colSpan={colSpan} style={{ height, padding: 0, border: 0 }} />
        </tr>
    )
}

// ── Component ───────────────────────────────────────────────────────────

export function DataTable<T extends { id: string }>({
    data,
    columns,
    selectedIds,
    selectedRecords,
    selectAllByFilter = false,
    isAllSelected,
    isIndeterminate,
    onToggleAll,
    onToggleItem,
    sortColumn = null,
    sortDirection = "asc",
    onSort,
    onRowClick,
    onCellClick,
    onSelectRows,
    onRowDoubleClick,
    focusedId = null,
    focusedColumnKey = null,
    scrollContainerRef,
    revealTarget = null,
    hasMore = false,
    hasPrev = false,
    loadingMore = false,
    loadingPrev = false,
    onLoadMore,
    onLoadPrev,
    suppressBoundaryLoad = false,
    resetScrollKey,
    scrollTopKey = null,
    bottomInset = 0,
    viewportHandleRef,
    renderPrefix,
    renderContextMenu,
    rowClassName,
    colWidths,
    onResizeStart,
    isResizing,
}: DataTableProps<T>) {

    const compact = useCompactMode()
    const cellPx = compact ? "px-2" : "px-4"
    const thPy = compact ? "py-1" : "py-2"
    const fontSize = compact ? "text-xs" : "text-sm"
    const defaultRowHeight = compact ? COMPACT_ROW_HEIGHT : DEFAULT_ROW_HEIGHT

    const tableRef = useRef<HTMLTableElement>(null)
    const theadRef = useRef<HTMLTableSectionElement>(null)
    const [measuredRowHeight, setMeasuredRowHeight] = useState<{ compact: boolean; height: number } | null>(null)
    const [headerHeight, setHeaderHeight] = useState(33)
    const [tableOffsetTop, setTableOffsetTop] = useState(0)

    const rowHeight = measuredRowHeight && measuredRowHeight.compact === compact
        ? measuredRowHeight.height
        : defaultRowHeight

    const resolveViewport = useCallback((): HTMLElement | null => {
        if (scrollContainerRef?.current) return scrollContainerRef.current
        const table = tableRef.current
        if (!table) return null
        return table.closest<HTMLElement>("[data-radix-scroll-area-viewport]") ?? table.parentElement
    }, [scrollContainerRef])

    // Index map for O(1) lookup of rows in the active window.
    const dataIndexById = useMemo(() => {
        const map = new Map<string, number>()
        for (let i = 0; i < data.length; i++) map.set(data[i].id, i)
        return map
    }, [data])

    const focusedIndex = focusedId ? (dataIndexById.get(focusedId) ?? -1) : -1

    const scrollMargin = tableOffsetTop + headerHeight
    const getItemKey = useCallback((index: number) => data[index]?.id ?? index, [data])
    const estimateSize = useCallback(() => rowHeight, [rowHeight])
    const rangeExtractor = useCallback((range: Parameters<typeof defaultRangeExtractor>[0]) => {
        const base = defaultRangeExtractor(range)
        if (focusedIndex < 0 || focusedIndex >= range.count) return base
        if (base.length === 0) return [focusedIndex]
        if (focusedIndex < base[0]) return [focusedIndex, ...base]
        if (focusedIndex > base[base.length - 1]) return [...base, focusedIndex]
        return base
    }, [focusedIndex])

    // eslint-disable-next-line react-hooks/incompatible-library
    const virtualizer = useVirtualizer({
        count: data.length,
        getScrollElement: resolveViewport,
        estimateSize,
        overscan: VIRTUAL_OVERSCAN,
        getItemKey,
        rangeExtractor,
        scrollMargin,
        scrollPaddingStart: headerHeight,
        scrollPaddingEnd: bottomInset,
        initialRect: { width: 0, height: INITIAL_VIEWPORT_HEIGHT },
    })

    // Recalculate virtualizer measurements when density or measured row height changes.
    useLayoutEffect(() => {
        virtualizer.measure()
    }, [virtualizer, rowHeight, compact, scrollMargin])

    // Measure actual row height and sticky thead height from the rendered DOM.
    useLayoutEffect(() => {
        const table = tableRef.current
        if (!table) return
        const firstRow = table.querySelector<HTMLElement>("tr[data-row-id]")
        if (firstRow) {
            const h = firstRow.getBoundingClientRect().height
            if (h > 0 && Math.abs(h - rowHeight) > 0.5) {
                setMeasuredRowHeight({ compact, height: h })
            }
        }
        const thead = theadRef.current
        if (thead) {
            const hh = thead.getBoundingClientRect().height
            if (hh > 0 && Math.abs(hh - headerHeight) > 0.5) {
                setHeaderHeight(hh)
            }
        }
        const viewport = resolveViewport()
        if (viewport) {
            const offset = Math.max(0, table.getBoundingClientRect().top - viewport.getBoundingClientRect().top + viewport.scrollTop)
            if (Math.abs(offset - tableOffsetTop) > 1) {
                setTableOffsetTop(offset)
            }
        }
    }, [compact, data.length, rowHeight, headerHeight, tableOffsetTop, resolveViewport])

    // Keep thead height updated on column/layout resizes.
    useEffect(() => {
        const thead = theadRef.current
        if (!thead || typeof ResizeObserver === "undefined") return
        const observer = new ResizeObserver(() => {
            const hh = thead.getBoundingClientRect().height
            if (hh > 0) setHeaderHeight((prev) => (Math.abs(prev - hh) > 0.5 ? hh : prev))
        })
        observer.observe(thead)
        return () => observer.disconnect()
    }, [])

    // Track last scrollTop so scroll-anchor restoration works even if the browser
    // clamps scrollTop when an eviction shrinks scrollHeight slightly.
    const lastScrollTopRef = useRef(0)
    useEffect(() => {
        const viewport = resolveViewport()
        if (!viewport) return
        lastScrollTopRef.current = viewport.scrollTop
        const onScroll = () => {
            lastScrollTopRef.current = viewport.scrollTop
        }
        viewport.addEventListener("scroll", onScroll, { passive: true })
        return () => viewport.removeEventListener("scroll", onScroll)
    }, [resolveViewport])

    // Preserve visual scroll position whenever prepending or evicting pages shifts row indices.
    const prevSnapshotRef = useRef<{ data: T[]; resetKey: string | undefined; topKey: string | null }>({
        data,
        resetKey: resetScrollKey,
        topKey: scrollTopKey,
    })
    const pendingRevealRef = useRef<{ id: string; columnKey: string | null; align: "auto" | "center" } | null>(null)

    useLayoutEffect(() => {
        const prev = prevSnapshotRef.current
        prevSnapshotRef.current = { data, resetKey: resetScrollKey, topKey: scrollTopKey }

        if (prev.topKey !== scrollTopKey) {
            const viewport = resolveViewport()
            if (viewport) viewport.scrollTop = 0
            lastScrollTopRef.current = 0
            return
        }
        if (prev.resetKey !== resetScrollKey) {
            return
        }
        if (prev.data === data || prev.data.length === 0 || data.length === 0) return

        const viewport = resolveViewport()
        if (!viewport) return

        const prevScrollTop = lastScrollTopRef.current
        const relativeTop = Math.max(0, prevScrollTop - tableOffsetTop)
        const prevTopIndex = Math.min(prev.data.length - 1, Math.floor(relativeTop / rowHeight))
        const anchorRow = prev.data[prevTopIndex]
        if (!anchorRow) return

        const newIndex = dataIndexById.get(anchorRow.id)
        if (newIndex === undefined || newIndex === prevTopIndex) return

        const rowDelta = relativeTop - prevTopIndex * rowHeight
        const nextScrollTop = Math.max(0, tableOffsetTop + newIndex * rowHeight + rowDelta)
        viewport.scrollTop = nextScrollTop
        lastScrollTopRef.current = nextScrollTop
        virtualizer.measure()
    }, [data, dataIndexById, resetScrollKey, scrollTopKey, resolveViewport, rowHeight, tableOffsetTop, virtualizer])

    // Expose scroll anchor helpers for tab scroll restoration (useScrollRestore).
    useEffect(() => {
        if (!viewportHandleRef) return
        viewportHandleRef.current = {
            getAnchor: () => {
                const viewport = resolveViewport()
                if (!viewport || data.length === 0) return null
                const relativeTop = Math.max(0, viewport.scrollTop - tableOffsetTop)
                const idx = Math.min(data.length - 1, Math.floor(relativeTop / rowHeight))
                const row = data[idx]
                if (!row) return null
                return { rowId: row.id, rowOffset: relativeTop - idx * rowHeight }
            },
            resolveAnchorTop: (anchor) => {
                const idx = dataIndexById.get(anchor.rowId)
                if (idx === undefined) return null
                return Math.max(0, tableOffsetTop + idx * rowHeight + anchor.rowOffset)
            },
        }
        return () => {
            viewportHandleRef.current = null
        }
    }, [viewportHandleRef, resolveViewport, data, dataIndexById, tableOffsetTop, rowHeight])

    // Reveal and focus target after ?around= load.
    const revealSettledRef = useRef<object | null>(null)
    useLayoutEffect(() => {
        if (!revealTarget || revealSettledRef.current === revealTarget) return
        const idx = dataIndexById.get(revealTarget.id)
        if (idx === undefined) return
        revealSettledRef.current = revealTarget
        pendingRevealRef.current = { id: revealTarget.id, columnKey: null, align: "center" }
        virtualizer.scrollToIndex(idx, { align: "center" })
    }, [revealTarget, dataIndexById, virtualizer])

    // Once a virtualized target row mounts in DOM, focus it and ensure horizontal cell visibility.
    const virtualItems = virtualizer.getVirtualItems()
    useEffect(() => {
        const pending = pendingRevealRef.current
        if (!pending) return
        if (isEditable(document.activeElement)) {
            pendingRevealRef.current = null
            return
        }
        const table = tableRef.current
        if (!table) return
        const row = table.querySelector<HTMLElement>(`tr[data-row-id="${CSS.escape(pending.id)}"]`)
        if (!row) return
        pendingRevealRef.current = null
        const cell = pending.columnKey
            ? row.querySelector<HTMLElement>(`td[data-column-key="${CSS.escape(pending.columnKey)}"]`)
            : null
        if (cell) {
            cell.scrollIntoView({ block: "nearest", inline: "nearest" })
        }
        row.focus({ preventScroll: true })
    }, [virtualItems, data, focusedId, focusedColumnKey])

    // Window-boundary pagination: load next/previous pages as the visible range nears an edge.
    // Read live viewport.scrollTop so a synchronous scroll-anchor adjustment in useLayoutEffect
    // immediately prevents duplicate boundary loads before the async scroll event fires.
    const rangeStart = virtualizer.range?.startIndex ?? 0
    const rangeEnd = virtualizer.range?.endIndex ?? -1
    const pendingAround = Boolean(revealTarget && revealSettledRef.current !== revealTarget)

    useEffect(() => {
        if (suppressBoundaryLoad || pendingAround) return
        if (hasMore && !loadingMore && onLoadMore) {
            if (data.length === 0) {
                onLoadMore()
                return
            }
            const viewport = resolveViewport()
            const effectiveEnd = viewport && viewport.clientHeight > 0
                ? Math.min(data.length - 1, Math.ceil((Math.max(0, viewport.scrollTop - tableOffsetTop) + viewport.clientHeight) / rowHeight))
                : rangeEnd
            if (effectiveEnd >= 0 && effectiveEnd >= data.length - 1 - BOUNDARY_PREFETCH_ROWS) {
                onLoadMore()
            }
        }
    }, [suppressBoundaryLoad, pendingAround, hasMore, loadingMore, onLoadMore, data.length, rangeEnd, resolveViewport, tableOffsetTop, rowHeight])

    useEffect(() => {
        if (suppressBoundaryLoad || pendingAround) return
        if (hasPrev && !loadingPrev && onLoadPrev && data.length > 0) {
            const viewport = resolveViewport()
            const effectiveStart = viewport && viewport.clientHeight > 0
                ? Math.floor(Math.max(0, viewport.scrollTop - tableOffsetTop) / rowHeight)
                : rangeStart
            if (effectiveStart <= BOUNDARY_PREFETCH_ROWS) {
                onLoadPrev()
            }
        }
    }, [suppressBoundaryLoad, pendingAround, hasPrev, loadingPrev, onLoadPrev, data.length, rangeStart, resolveViewport, tableOffsetTop, rowHeight])

    // O(1) selection lookup via Set instead of O(N) Array.includes() per row.
    const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds])

    const resolveSelectedRows = useCallback((): T[] => {
        const rows: T[] = []
        for (const id of selectedIds) {
            const idx = dataIndexById.get(id)
            const row = idx !== undefined ? data[idx] : selectedRecords?.get(id)
            if (row) rows.push(row)
        }
        return rows
    }, [selectedIds, dataIndexById, data, selectedRecords])

    // Anchor of Shift+click ranges: the row clicked last without Shift.
    const anchorRef = useRef<string | null>(null)
    const handleCellClick = (item: T, columnKey: string, event: React.MouseEvent) => {
        if (event.shiftKey && onSelectRows) {
            const anchor = anchorRef.current ?? focusedId ?? item.id
            const from = dataIndexById.get(anchor) ?? -1
            const to = dataIndexById.get(item.id) ?? -1
            if (from !== -1 && to !== -1) {
                onSelectRows(data.slice(Math.min(from, to), Math.max(from, to) + 1).map((row) => row.id), "replace")
                anchorRef.current = anchor
            } else {
                toast.info(RANGE_OUT_OF_WINDOW_MESSAGE)
                onSelectRows([item.id], "replace")
                anchorRef.current = item.id
            }
        } else {
            if ((event.metaKey || event.ctrlKey) && onSelectRows) onSelectRows([item.id], "toggle")
            anchorRef.current = item.id
        }
        onCellClick?.(item, columnKey)
    }

    // Totals of the current column over the explicit selection that holds the current row.
    const summaryColumn = columns.find((col) => col.key === focusedColumnKey)
    const summary = useMemo(() => {
        if (selectAllByFilter || !summaryColumn?.summary || !focusedId || !selectedSet.has(focusedId)) return null
        const rows = resolveSelectedRows()
        if (rows.length < 2) return null
        return summarize(rows.map((row) => summaryColumn.summary!(row)))
    }, [selectAllByFilter, summaryColumn, focusedId, selectedSet, resolveSelectedRows])
    const summaryKey = summary ? `${focusedColumnKey}|${selectedIds.length}|${focusedId}` : ""
    const [dismissedSummary, setDismissedSummary] = useState("")
    const shownSummary = summary && dismissedSummary !== summaryKey ? summary : null

    // Rows receive one stable set of handlers that call the latest props, so
    // moving the current row re-renders only the two rows whose state changed.
    const latestRef = useRef({ onRowClick, onRowDoubleClick, onToggleItem, handleCellClick, summaryKey })
    useEffect(() => {
        latestRef.current = { onRowClick, onRowDoubleClick, onToggleItem, handleCellClick, summaryKey }
    })
    const rowEvents = useMemo<RowEvents<T>>(() => ({
        click: (item) => latestRef.current.onRowClick?.(item),
        doubleClick: (item) => latestRef.current.onRowDoubleClick?.(item),
        toggle: (id, shiftKey) => latestRef.current.onToggleItem(id, shiftKey),
        cellClick: (item, columnKey, event) => latestRef.current.handleCellClick(item, columnKey, event),
        dismissSummary: () => setDismissedSummary(latestRef.current.summaryKey),
    }), [])

    // One context menu serves the whole body: the row under the pointer when
    // it opens becomes its subject (1C / Windows Explorer pattern: a row in
    // the selection targets the whole selection, any other row only itself).
    const [menuRowId, setMenuRowId] = useState<string | null>(null)
    const [menuCell, setMenuCell] = useState<MenuCell | null>(null)
    const menuRow = useMemo(() => {
        if (menuRowId === null) return undefined
        const idx = dataIndexById.get(menuRowId)
        return idx !== undefined ? data[idx] : undefined
    }, [menuRowId, dataIndexById, data])
    const menuTargets = useMemo(() => {
        if (!menuRow) return []
        return selectedSet.has(menuRow.id) ? resolveSelectedRows() : [menuRow]
    }, [menuRow, selectedSet, resolveSelectedRows])
    const rowIdAt = (target: EventTarget) =>
        target instanceof Element ? target.closest<HTMLElement>("tr[data-row-id]")?.dataset.rowId ?? null : null
    const cellAt = (target: EventTarget): MenuCell | null => {
        const cell = target instanceof Element ? target.closest<HTMLElement>("td[data-column-key]") : null
        return cell ? { columnKey: cell.dataset.columnKey ?? "", text: cellCopyText(cell) } : null
    }
    const noteMenuRow = (event: React.MouseEvent) => {
        const id = rowIdAt(event.target)
        const index = id === null ? undefined : dataIndexById.get(id)
        const cell = cellAt(event.target)
        // Prevented, the event opens no menu: there is no row to act on, or nothing to do with it.
        if (index === undefined || !renderContextMenu?.(data[index], [data[index]], cell)) {
            event.preventDefault()
            return
        }
        setMenuRowId(id)
        setMenuCell(cell)
    }
    // A touch long-press opens the menu without a contextmenu event.
    const noteTouchMenuRow = (event: React.PointerEvent) => {
        if (event.pointerType === "mouse") return
        setMenuRowId(rowIdAt(event.target))
        setMenuCell(cellAt(event.target))
    }

    // 1C-style copy: Cmd/Ctrl+C (or Edit → Copy) with no text selected puts
    // the current cell's value on the clipboard. A real text selection,
    // focus in an editor, or focus outside this table keeps the native copy.
    useEffect(() => {
        const currentCellText = (): string | null => {
            const table = tableRef.current
            if (!table || table.offsetParent === null) return null
            const selection = document.getSelection()
            if (selection && !selection.isCollapsed && selection.toString() !== "") return null
            const active = document.activeElement
            if (isEditable(active)) return null
            if (active && active !== document.body && !table.contains(active)) return null
            if ((!active || active === document.body) && document.querySelector(OPEN_OVERLAY_SELECTOR)) return null
            const cell = table.querySelector<HTMLElement>('td[data-current-cell="true"]')
            return cell ? cellCopyText(cell) : null
        }
        // Keyboard path: Safari fires no `copy` event when nothing is
        // selected, so the shortcut writes through the Clipboard API.
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.defaultPrevented || event.altKey || event.shiftKey) return
            if (!(event.metaKey || event.ctrlKey) || event.code !== "KeyC") return
            if (!navigator.clipboard?.writeText) return
            const text = currentCellText()
            if (text === null) return
            event.preventDefault()
            void navigator.clipboard.writeText(text).catch(() => {})
        }
        // Menu path (Edit → Copy) and browsers without the Clipboard API.
        const onCopy = (event: ClipboardEvent) => {
            if (event.defaultPrevented || !event.clipboardData) return
            const text = currentCellText()
            if (text === null) return
            event.clipboardData.setData("text/plain", text)
            event.preventDefault()
        }
        document.addEventListener("keydown", onKeyDown)
        document.addEventListener("copy", onCopy)
        return () => {
            document.removeEventListener("keydown", onKeyDown)
            document.removeEventListener("copy", onCopy)
        }
    }, [])

    // Keyboard navigation (1C style) while focus is in the table or nowhere:
    // ↑/↓, PageUp/PageDown, Home/End move the current row, and with Shift
    // select the rows from the anchor to it; ←/→ move the current column;
    // Enter opens the current row. Keys typed into an editor or dialog are left alone.
    const navigateRef = useRef<(event: KeyboardEvent) => void>(() => {})
    useEffect(() => {
        navigateRef.current = (event) => {
            if (event.defaultPrevented || event.altKey || event.metaKey || event.ctrlKey) return
            const table = tableRef.current
            if (!table || table.offsetParent === null) return
            const active = document.activeElement
            if (isEditable(active)) return
            const idle = !active || active === document.body
            if (idle && document.querySelector(OPEN_OVERLAY_SELECTOR)) return
            if (!idle && !table.contains(active)) return

            const visiblePageSize = () => {
                const viewport = resolveViewport()
                const viewportH = viewport?.clientHeight ?? INITIAL_VIEWPORT_HEIGHT
                return Math.max(1, Math.floor((viewportH - headerHeight - bottomInset) / rowHeight) - 1)
            }

            const revealIndex = (targetIdx: number, id: string, columnKey: string | null) => {
                pendingRevealRef.current = { id, columnKey, align: "auto" }
                virtualizer.scrollToIndex(targetIdx, { align: "auto" })
                // If the row is already mounted right now, focus after scroll unless already handled or user focused an editor.
                requestAnimationFrame(() => {
                    if (pendingRevealRef.current?.id !== id) return
                    if (isEditable(document.activeElement)) {
                        pendingRevealRef.current = null
                        return
                    }
                    const row = table.querySelector<HTMLElement>(`tr[data-row-id="${CSS.escape(id)}"]`)
                    if (!row) return
                    pendingRevealRef.current = null
                    const cell = columnKey ? row.querySelector<HTMLElement>(`td[data-column-key="${CSS.escape(columnKey)}"]`) : null
                    if (cell) cell.scrollIntoView({ block: "nearest", inline: "nearest" })
                    row.focus({ preventScroll: true })
                })
            }

            const index = focusedId ? (dataIndexById.get(focusedId) ?? -1) : -1

            if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
                if (event.shiftKey || index === -1 || columns.length === 0) return
                const at = columns.findIndex((col) => col.key === focusedColumnKey)
                const step = event.key === "ArrowRight" ? 1 : -1
                const next = at === -1 ? 0 : Math.min(columns.length - 1, Math.max(0, at + step))
                event.preventDefault()
                onCellClick?.(data[index], columns[next].key)
                revealIndex(index, data[index].id, columns[next].key)
                return
            }
            if (event.key === "Enter") {
                // A focused control in a cell (a button, a link) handles Enter itself.
                if (event.shiftKey || index === -1 || !onRowDoubleClick || !(idle || active?.tagName === "TR")) return
                event.preventDefault()
                onRowDoubleClick(data[index])
                return
            }

            const target = rowMoveTarget(event.key, index, data.length, visiblePageSize)
            if (target === null) return
            event.preventDefault()
            const item = data[target]
            if (event.shiftKey && onSelectRows) {
                const anchor = anchorRef.current ?? focusedId ?? item.id
                if (!dataIndexById.has(anchor)) {
                    toast.info(RANGE_OUT_OF_WINDOW_MESSAGE)
                    onSelectRows([item.id], "replace")
                    anchorRef.current = item.id
                } else {
                    onSelectRows(rowRange(data.map((row) => row.id), anchor, item.id), "replace")
                    anchorRef.current = anchor
                }
            } else {
                anchorRef.current = item.id
            }
            onRowClick?.(item)
            if (focusedColumnKey) onCellClick?.(item, focusedColumnKey)
            revealIndex(target, item.id, focusedColumnKey)
        }
    })
    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => navigateRef.current(event)
        document.addEventListener("keydown", onKeyDown)
        return () => document.removeEventListener("keydown", onKeyDown)
    }, [])

    // 1C style: when a menu or dialog of this list closes and hands focus
    // back to a toolbar button, focus returns to the current row, so the
    // keyboard keeps working in the table. Focus given to an editor (search,
    // a filter field) or to anything outside the list page stays where it is.
    useEffect(() => {
        let fromOverlay = false
        const noteOrigin = (event: Event) => {
            fromOverlay = event.target instanceof Element && event.target.closest(OVERLAY_SELECTOR) !== null
        }
        const onFocusIn = (event: FocusEvent) => {
            if (!fromOverlay) return
            const target = event.target
            const table = tableRef.current
            if (!(target instanceof HTMLElement) || !table || table.contains(target) || isEditable(target)) return
            if (target.closest(OVERLAY_SELECTOR)) return
            const page = table.closest(LIST_PAGE_SELECTOR)
            if (!page?.contains(target)) return
            fromOverlay = false
            requestAnimationFrame(() => {
                // Another overlay may have opened meanwhile (a menu item that opens a dialog).
                if (document.activeElement !== target || document.querySelector(OPEN_OVERLAY_SELECTOR)) return
                const row = table.querySelector<HTMLElement>('tr[data-focused="true"]')
                if (row) row.focus({ preventScroll: true })
                else target.blur()
            })
        }
        document.addEventListener("pointerdown", noteOrigin, true)
        document.addEventListener("keydown", noteOrigin, true)
        document.addEventListener("focusin", onFocusIn)
        return () => {
            document.removeEventListener("pointerdown", noteOrigin, true)
            document.removeEventListener("keydown", noteOrigin, true)
            document.removeEventListener("focusin", onFocusIn)
        }
    }, [])

    // Determine the checked state for the header checkbox
    const headerChecked = isAllSelected
        ? true
        : isIndeterminate
            ? ("indeterminate" as const)
            : false

    const totalColSpan = 1 + (renderPrefix ? 1 : 0) + columns.length
    const totalSize = virtualizer.getTotalSize()

    const renderedBody: React.ReactNode[] = []
    if (virtualItems.length > 0) {
        let cursorY = scrollMargin
        for (let i = 0; i < virtualItems.length; i++) {
            const vItem = virtualItems[i]
            const item = data[vItem.index]
            if (!item) continue
            const gap = Math.round(vItem.start - cursorY)
            if (gap > 0) {
                renderedBody.push(
                    <SpacerRow
                        key={`spacer-before-${vItem.index}`}
                        height={gap}
                        colSpan={totalColSpan}
                        slot={i === 0 ? "top" : `gap-${i}`}
                    />
                )
            }
            const isFocused = focusedId === item.id
            renderedBody.push(
                <DataTableRow
                    key={item.id}
                    item={item}
                    columns={columns}
                    isSelected={selectedSet.has(item.id)}
                    isFocused={isFocused}
                    currentColumnKey={isFocused ? focusedColumnKey : null}
                    summary={isFocused ? shownSummary : null}
                    rangeSelect={Boolean(onSelectRows)}
                    compact={compact}
                    renderPrefix={renderPrefix}
                    rowClassName={rowClassName}
                    events={rowEvents}
                />
            )
            cursorY = vItem.end
        }
        const trailing = Math.round(scrollMargin + totalSize - cursorY)
        if (trailing > 0) {
            renderedBody.push(
                <SpacerRow key="spacer-bottom" height={trailing} colSpan={totalColSpan} slot="bottom" />
            )
        }
    }

    return (
        <table
            ref={tableRef}
            className={cn(
                "w-full table-fixed",
                fontSize,
                isResizing && "select-none"
            )}
        >
            {/* Colgroup — controls column widths for resize */}
            <colgroup>
                {/* Checkbox column */}
                <col style={{ width: 40 }} />
                {/* Optional prefix column */}
                {renderPrefix && <col style={{ width: 32 }} />}
                {/* Data columns */}
                {columns.map((col, i) => (
                    <col
                        key={col.key}
                        style={{
                            width: colWidths?.[i] ?? col.width ?? undefined,
                        }}
                    />
                ))}
            </colgroup>

            <thead ref={theadRef} className="sticky top-0 z-10">
                <tr className="border-b border-border/70 bg-muted/85 backdrop-blur-sm">
                    {/* Checkbox column — fixed width, centered */}
                    <th scope="col" className={cn("w-[40px] min-w-[40px] max-w-[40px] px-0", thPy)}>
                        <div className="flex items-center justify-center">
                            <Checkbox
                                checked={headerChecked}
                                onCheckedChange={onToggleAll}
                                aria-label={headerChecked === false ? "Выбрать все строки" : "Очистить выбор"}
                            />
                        </div>
                    </th>

                    {/* Optional prefix column (status icon, etc.) */}
                    {renderPrefix && (
                        <th scope="col" className={cn("w-[32px] min-w-[32px] max-w-[32px] px-1", thPy)}>
                            <span className="sr-only">Состояние</span>
                        </th>
                    )}

                    {/* Data columns with resize handles */}
                    {columns.map((col, colIndex) => {
                        const sortable = Boolean(col.sortable && onSort)
                        const sorted = sortable && sortColumn === col.key
                        const label = (
                            <>
                                <span className="truncate">{col.label}</span>
                                {sortable && (
                                    <SortIcon
                                        colKey={col.key}
                                        sortColumn={sortColumn}
                                        sortDirection={sortDirection}
                                    />
                                )}
                            </>
                        )
                        return (
                            <th
                                key={col.key}
                                scope="col"
                                aria-sort={sorted ? (sortDirection === "asc" ? "ascending" : "descending") : undefined}
                                data-column-key={col.key}
                                data-focused-column={focusedColumnKey === col.key ? "true" : undefined}
                                className={cn(
                                    "relative text-xs font-medium text-muted-foreground select-none",
                                    alignClass(col.align),
                                    sortable ? "p-0" : [cellPx, thPy],
                                    focusedColumnKey === col.key && "text-foreground",
                                    col.className
                                )}
                            >
                                {sortable ? (
                                    // The button fills the cell, so the whole header stays the click target.
                                    <button
                                        type="button"
                                        className={cn(
                                            "group flex w-full min-h-6 min-w-0 items-center font-medium transition-colors hover:text-foreground",
                                            "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
                                            cellPx, thPy,
                                            col.align === "right" && "justify-end",
                                            col.align === "center" && "justify-center"
                                        )}
                                        onClick={() => { if (!isResizing) onSort?.(col.key) }}
                                    >
                                        {label}
                                    </button>
                                ) : (
                                    <div className="truncate">{col.label}</div>
                                )}

                                {/* Resize handle */}
                                {onResizeStart && (
                                    <div
                                        aria-hidden="true"
                                        className="absolute right-0 top-0 h-full w-[5px] cursor-col-resize z-20 group/resize hover:bg-primary/30 active:bg-primary/50"
                                        onMouseDown={(e) => onResizeStart(colIndex, e)}
                                        onClick={(e) => e.stopPropagation()}
                                    >
                                        <div className="absolute right-0 top-1/4 h-1/2 w-[1px] bg-border group-hover/resize:bg-primary/60" />
                                    </div>
                                )}
                            </th>
                        )
                    })}
                </tr>
            </thead>
            {renderContextMenu ? (
                <ContextMenu onOpenChange={(open) => { if (!open) setMenuRowId(null) }}>
                    <ContextMenuTrigger asChild onContextMenu={noteMenuRow} onPointerDown={noteTouchMenuRow}>
                        <tbody className="bg-workspace-surface">{renderedBody}</tbody>
                    </ContextMenuTrigger>
                    <ContextMenuContent className="min-w-56 max-w-80">
                        {menuRow && renderContextMenu(menuRow, menuTargets, menuCell)}
                    </ContextMenuContent>
                </ContextMenu>
            ) : (
                <tbody className="bg-workspace-surface">{renderedBody}</tbody>
            )}
        </table>
    )
}
