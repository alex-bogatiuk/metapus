"use client"

import React, { useCallback, useEffect, useLayoutEffect, useMemo, useReducer, useRef } from "react"
import { useVirtualizer } from "@tanstack/react-virtual"
import { Check } from "lucide-react"
import type { DataTableProps, TableScrollAnchor } from "@/components/shared/data-table"
import { useRowMenu } from "@/hooks/useRowMenu"
import { listCard, type ListCardField, type ListCardHints } from "@/lib/list-card"
import { cn } from "@/lib/utils"

const ESTIMATED_CARD_HEIGHT = 61
const OVERSCAN = 8
const BOUNDARY_PREFETCH_ROWS = 25
const INITIAL_VIEWPORT = { width: 0, height: 600 }

type TableProps<T extends { id: string }> = DataTableProps<T>

interface ListCardsProps<T extends { id: string }> extends Pick<TableProps<T>,
    | "data" | "columns" | "selectedIds" | "selectedRecords" | "focusedId" | "revealTarget"
    | "hasMore" | "hasPrev" | "loadingMore" | "loadingPrev" | "onLoadMore" | "onLoadPrev" | "suppressBoundaryLoad"
    | "resetScrollKey" | "scrollTopKey" | "viewportHandleRef" | "renderPrefix" | "renderContextMenu" | "rowClassName"> {
    label: string
    hints?: ListCardHints<T>
    /** Rows are being ticked: a tap ticks a card instead of opening it. */
    picking: boolean
    onOpen: (item: T) => void
    onToggle: (id: string) => void
    scrollContainerRef: React.RefObject<HTMLElement | null>
}

function Field({ field, className }: { field: ListCardField; className?: string }) {
    return (
        <span data-column-key={field.key} className={className}>
            {field.label && `${field.label}: `}{field.content}
        </span>
    )
}

/** A phone number or an article is read whole; a longer value may break. */
const isShort = ({ content }: ListCardField) => typeof content === "string" && content.length <= 24

interface CardProps<T extends { id: string }> extends Pick<ListCardsProps<T>, "columns" | "hints" | "picking" | "renderPrefix" | "rowClassName"> {
    item: T
    index: number
    selected: boolean
    focused: boolean
    measure: (node: HTMLElement | null) => void
    press: (item: T) => void
}

function CardImpl<T extends { id: string }>({
    item, index, columns, hints, picking, selected, focused, renderPrefix, rowClassName, measure, press,
}: CardProps<T>) {
    const { title, amount, badge, details } = listCard(item, columns, hints)
    const prefix = renderPrefix?.(item)
    return (
        <li
            ref={measure}
            data-index={index}
            data-row-id={item.id}
            data-focused={focused ? "true" : undefined}
            data-selected={selected ? "true" : undefined}
            aria-current={focused ? "true" : undefined}
            className="border-b border-border/60"
        >
            <button
                type="button"
                role={picking ? "checkbox" : undefined}
                aria-checked={picking ? selected : undefined}
                onClick={() => press(item)}
                className={cn(
                    "flex w-full select-none items-start gap-2.5 px-4 py-2.5 text-left text-sm leading-snug transition-colors active:bg-accent/65",
                    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
                    (focused || selected) && "shadow-[inset_2px_0_0_hsl(var(--ring))]",
                    selected ? "bg-accent/85" : focused && "bg-accent/50",
                )}
            >
                {picking && (
                    <span
                        aria-hidden
                        className={cn(
                            "mt-px flex size-[18px] shrink-0 items-center justify-center rounded border border-muted-foreground/60",
                            selected && "border-primary bg-primary text-primary-foreground",
                        )}
                    >
                        {selected && <Check className="size-3.5" />}
                    </span>
                )}
                <span className={cn("block min-w-0 flex-1", rowClassName?.(item))}>
                    <span className="flex items-baseline justify-between gap-2.5">
                        {title && <Field field={title} className="min-w-0 font-medium text-foreground [overflow-wrap:anywhere]" />}
                        {amount && <Field field={amount} className="shrink-0 whitespace-nowrap tabular-nums" />}
                    </span>
                    {(prefix || details.length > 0 || badge) && (
                        <span className="mt-1 flex items-center justify-between gap-2.5 text-xs text-muted-foreground">
                            <span className="min-w-0 [overflow-wrap:anywhere]">
                                {prefix && <span className="mr-1.5 inline-flex align-[-2px] [&_svg]:size-3.5">{prefix}</span>}
                                {details.map((field, i) => (
                                    <React.Fragment key={field.key}>
                                        {i > 0 && " · "}
                                        <Field field={field} className={isShort(field) ? "whitespace-nowrap" : undefined} />
                                    </React.Fragment>
                                ))}
                            </span>
                            {badge && (
                                <Field
                                    field={badge}
                                    className={cn("max-w-[55%] shrink-0", badge.className && ["rounded px-1.5 py-0.5 text-right font-medium", badge.className])}
                                />
                            )}
                        </span>
                    )}
                </span>
            </button>
        </li>
    )
}

// memo() drops the type parameter; the cast restores it.
const Card = React.memo(CardImpl) as typeof CardImpl

/**
 * The rows of a list on a phone: a card of two lines in place of a table row
 * that does not fit across the screen. A tap opens the row, a long press shows
 * its commands. Names wrap, so the cards differ in height and are measured one
 * by one; the scroll position is kept by the card at the top.
 */
export function ListCards<T extends { id: string }>({
    label, data, columns, hints, picking, selectedIds, selectedRecords, focusedId, onOpen, onToggle,
    scrollContainerRef, revealTarget, hasMore, hasPrev, loadingMore, loadingPrev, onLoadMore, onLoadPrev,
    suppressBoundaryLoad, resetScrollKey, scrollTopKey, viewportHandleRef, renderPrefix, renderContextMenu, rowClassName,
}: ListCardsProps<T>) {
    const dataIndexById = useMemo(() => new Map(data.map((item, index) => [item.id, index])), [data])
    const getItemKey = useCallback((index: number) => data[index]?.id ?? index, [data])

    // eslint-disable-next-line react-hooks/incompatible-library
    const virtualizer = useVirtualizer({
        count: data.length,
        getScrollElement: () => scrollContainerRef.current,
        estimateSize: () => ESTIMATED_CARD_HEIGHT,
        overscan: OVERSCAN,
        getItemKey,
        initialRect: INITIAL_VIEWPORT,
    })
    const rows = virtualizer.getVirtualItems()

    const getAnchor = useCallback((): TableScrollAnchor | null => {
        const viewport = scrollContainerRef.current
        const top = viewport && virtualizer.getVirtualItemForOffset(viewport.scrollTop)
        return viewport && top ? { rowId: String(top.key), rowOffset: viewport.scrollTop - top.start } : null
    }, [scrollContainerRef, virtualizer])

    const [, redraw] = useReducer((count: number) => count + 1, 0)
    // Loading or dropping a page above moves the cards: the one at the top stays where it is.
    const shown = useRef<{ data: T[]; resetScrollKey?: string; scrollTopKey?: string | null; anchor: TableScrollAnchor | null }>(
        { data, resetScrollKey, scrollTopKey, anchor: null })
    useLayoutEffect(() => {
        const previous = shown.current
        shown.current = { data, resetScrollKey, scrollTopKey, anchor: previous.anchor }
        const viewport = scrollContainerRef.current
        if (!viewport) return
        if (previous.scrollTopKey !== scrollTopKey) {
            viewport.scrollTop = 0
            shown.current.anchor = null
        } else if (previous.data !== data && previous.resetScrollKey === resetScrollKey && previous.anchor) {
            const start = virtualizer.measurementsCache[dataIndexById.get(previous.anchor.rowId) ?? -1]?.start
            if (start === undefined) return
            viewport.scrollTop = start + previous.anchor.rowOffset
            // The scroll event comes after the paint: without this the cards of the old place would flash first.
            virtualizer.scrollOffset = viewport.scrollTop
            redraw()
        }
    }, [data, dataIndexById, resetScrollKey, scrollTopKey, scrollContainerRef, virtualizer])
    useEffect(() => {
        const viewport = scrollContainerRef.current
        if (!viewport) return
        const note = () => { shown.current.anchor = getAnchor() }
        viewport.addEventListener("scroll", note, { passive: true })
        return () => viewport.removeEventListener("scroll", note)
    }, [scrollContainerRef, getAnchor])

    useEffect(() => {
        if (!viewportHandleRef) return
        viewportHandleRef.current = {
            getAnchor,
            resolveAnchorTop: ({ rowId, rowOffset }) => {
                const start = virtualizer.measurementsCache[dataIndexById.get(rowId) ?? -1]?.start
                return start === undefined ? null : start + rowOffset
            },
        }
        return () => { viewportHandleRef.current = null }
    }, [viewportHandleRef, getAnchor, dataIndexById, virtualizer])

    const revealed = useRef<object | null>(null)
    useLayoutEffect(() => {
        if (!revealTarget || revealed.current === revealTarget) return
        const index = dataIndexById.get(revealTarget.id)
        if (index === undefined) return
        revealed.current = revealTarget
        virtualizer.scrollToIndex(index, { align: "center" })
    }, [revealTarget, dataIndexById, virtualizer])

    const first = virtualizer.range?.startIndex ?? 0
    const last = virtualizer.range?.endIndex ?? -1
    useEffect(() => {
        if (suppressBoundaryLoad || (revealTarget && revealed.current !== revealTarget)) return
        if (hasMore && !loadingMore && (data.length === 0 || last >= data.length - 1 - BOUNDARY_PREFETCH_ROWS)) onLoadMore?.()
        if (hasPrev && !loadingPrev && data.length > 0 && last >= 0 && first <= BOUNDARY_PREFETCH_ROWS) onLoadPrev?.()
    }, [suppressBoundaryLoad, revealTarget, hasMore, loadingMore, onLoadMore, hasPrev, loadingPrev, onLoadPrev, data.length, first, last])

    const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds])
    const resolveSelectedRows = useCallback(
        () => selectedIds.flatMap((id) => data[dataIndexById.get(id) ?? -1] ?? selectedRecords?.get(id) ?? []),
        [selectedIds, data, dataIndexById, selectedRecords],
    )
    // Lifting the finger after a long press may still count as a tap on the card.
    const menuOpened = useRef(false)
    const noteMenu = useCallback(() => { menuOpened.current = true }, [])
    const withRowMenu = useRowMenu({ data, dataIndexById, selectedSet, resolveSelectedRows, renderContextMenu, onOpen: noteMenu })

    const latest = useRef({ picking, onOpen, onToggle })
    useEffect(() => { latest.current = { picking, onOpen, onToggle } })
    const press = useCallback((item: T) => {
        if (menuOpened.current) return
        if (latest.current.picking) latest.current.onToggle(item.id)
        else latest.current.onOpen(item)
    }, [])

    return withRowMenu(
        <ul
            aria-label={label}
            className="bg-workspace-surface"
            style={{ paddingTop: rows[0]?.start ?? 0, paddingBottom: rows.length ? virtualizer.getTotalSize() - rows[rows.length - 1].end : 0 }}
            onPointerDownCapture={() => { menuOpened.current = false }}
            onKeyDownCapture={() => { menuOpened.current = false }}
        >
            {rows.map(({ index }) => {
                const item = data[index]
                return item && (
                    <Card
                        key={item.id}
                        item={item}
                        index={index}
                        columns={columns}
                        hints={hints}
                        picking={picking}
                        selected={selectedSet.has(item.id)}
                        focused={focusedId === item.id}
                        renderPrefix={renderPrefix}
                        rowClassName={rowClassName}
                        measure={virtualizer.measureElement}
                        press={press}
                    />
                )
            })}
        </ul>,
    )
}
