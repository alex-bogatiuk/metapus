"use client"

import React, { useEffect, useRef } from "react"
import { Check, ChevronRight, Folder, FolderOpen, Layers, Loader2, Minus, Plus, Search, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { PickColumnCells, PickColumnHeads, pickColumnsAfter, PickColumnsNote } from "@/components/shared/pick-columns"
import { ScrollSentinel } from "@/components/shared/scroll-sentinel"
import { cn } from "@/lib/utils"
import { formatCellValue } from "@/lib/metadata-columns"
import { formatSummaryNumber } from "@/lib/selection-summary"
import { parseQuantity, pickedAfter, type PickTarget } from "@/lib/pick-lines"
import { toast } from "sonner"
import { isImeComposing } from "@/lib/keyboard-utils"
import { pickerItemName, useCatalogPickerData, type PickerItemRow } from "@/hooks/useCatalogPickerData"
import { usePickColumns, type PickColumnsSource } from "@/hooks/usePickColumns"
import { useSameTargetDoubleClick } from "@/hooks/useSameTargetDoubleClick"
import type { DocumentCurrency } from "@/hooks/useDocumentCurrency"

export interface TablePartInlinePickerProps {
    target: PickTarget
    endpoint: string
    inDocument: ReadonlyMap<string, string>
    disabled?: boolean
    /** Takes the height its flex column gives it (from md up) instead of a fixed one. */
    fill?: boolean
    /** Columns of the document's own beside the items (the free stock, the price). */
    pick?: PickColumnsSource
    currency?: DocumentCurrency | null
    onSetQuantity: (item: { id: string; name: string; code?: string }, quantity: string | null) => void
}

function toPickerDescriptor(item: PickerItemRow) {
    return {
        id: item.id,
        name: pickerItemName(item),
        code: typeof item.code === "string" ? item.code : undefined,
    }
}

/**
 * The «Подбор» tab of a table part: the catalog in the form itself, with
 * a «В документе» column. A number typed there (or stepped with +/−) is how
 * much of the item the document holds, and its lines change at once
 * (setPickedQuantity). What the document holds is on the «Строки» tab.
 */
export function TablePartInlinePicker({
    target,
    endpoint,
    inDocument,
    disabled = false,
    fill = false,
    pick,
    currency = null,
    onSetQuantity,
}: TablePartInlinePickerProps) {
    const integer = target.quantity?.type === "integer"
    const hasQuantity = target.quantity !== null
    const isDoubleClick = useSameTargetDoubleClick()

    const {
        catalogTitle,
        columns,
        folders,
        hasTree,
        treeRows,
        moreGroups, groupsError, groupsLoading, loadMoreGroups,
        group,
        groupName,
        expanded,
        chooseGroup,
        toggleGroup,
        search,
        setSearch,
        prefixQuantity,
        query,
        items,
        loading,
        loadingMore,
        nextCursor,
        loadMore,
        highlight,
        setHighlight,
    } = useCatalogPickerData({
        active: true,
        endpoint,
        integer,
        fallbackTitle: target.item.label,
    })
    const picked = usePickColumns(pick, items.map((item) => item.id))
    const pickedAfterColumn = pickColumnsAfter(columns)

    const searchRef = useRef<HTMLInputElement>(null)
    const listRef = useRef<HTMLDivElement>(null)
    const treeRef = useRef<HTMLDivElement>(null)

    useEffect(() => {
        treeRef.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" })
    }, [group])

    const applyDelta = (item: PickerItemRow, delta: string) => {
        if (disabled) return
        const next = pickedAfter(inDocument.get(item.id), delta)
        onSetQuantity(toPickerDescriptor(item), next)
    }

    /** Applies what was typed in an item's cell; a number it cannot take puts the cell back. */
    const commitInput = (item: PickerItemRow, input: HTMLInputElement) => {
        if (disabled || input.value === input.defaultValue) return
        const cleaned = input.value.replace(/\s/g, "")
        if (!cleaned || /^0+([.,]0*)?$/.test(cleaned)) {
            onSetQuantity(toPickerDescriptor(item), null)
            return
        }
        const parsed = parseQuantity(cleaned, integer)
        if (parsed) {
            onSetQuantity(toPickerDescriptor(item), parsed)
            return
        }
        input.value = input.defaultValue
        toast.error(integer ? "Количество — целое положительное число" : "Количество — положительное число")
    }

    const focusQtyInput = (index: number) => {
        const input = listRef.current?.querySelector<HTMLInputElement>(`input[data-inline-qty-index="${index}"]`)
        if (!input) return false
        input.focus()
        input.select()
        return true
    }

    const onSearchKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
        if (isImeComposing(event)) return
        const last = items.length - 1
        const step = (delta: number) => {
            event.preventDefault()
            setHighlight((index) => Math.max(0, Math.min(Math.max(0, last), index + delta)))
        }
        if (event.key === "ArrowDown") return step(1)
        if (event.key === "ArrowUp") return step(-1)
        if (event.key === "Escape" && search) {
            event.preventDefault()
            setSearch("")
            return
        }
        if (event.key === "Enter") {
            event.preventDefault()
            const item = items[highlight]
            if (!item) return
            if (event.shiftKey && hasQuantity) {
                focusQtyInput(highlight)
                return
            }
            applyDelta(item, prefixQuantity ?? "1")
            if (prefixQuantity) setSearch(query)
        }
    }

    const onTreeKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
        const index = group ? treeRows.findIndex((row) => row.node.id === group) : -1
        const move = (to: number) => {
            event.preventDefault()
            if (to < 0) return chooseGroup(null)
            const row = treeRows[Math.min(to, treeRows.length - 1)]
            if (row) chooseGroup(row.node.id)
        }
        if (event.key === "ArrowDown") return move(index + 1)
        if (event.key === "ArrowUp") return move(index - 1)
        const row = index === -1 ? undefined : treeRows[index]
        if (event.key === "ArrowRight" && row?.hasChildren) {
            event.preventDefault()
            if (!expanded.has(row.node.id)) toggleGroup(row.node.id, true)
            else move(index + 1)
        }
        if (event.key === "ArrowLeft" && row) {
            event.preventDefault()
            if (expanded.has(row.node.id)) toggleGroup(row.node.id, false)
            else if (row.node.parentId && folders?.some((folder) => folder.id === row.node.parentId)) chooseGroup(row.node.parentId)
            else chooseGroup(null)
        }
        if (event.key === "Enter") {
            event.preventDefault()
            searchRef.current?.focus()
        }
    }

    return (
        <div
            className={cn(
                "grid h-[420px] grid-cols-1",
                fill && "md:h-auto md:min-h-0 md:flex-1 md:grid-rows-[minmax(0,1fr)]",
                hasTree && "md:grid-cols-[200px_minmax(0,1fr)]",
            )}
            onKeyDown={(event) => {
                if (event.key === "/" && document.activeElement?.tagName !== "INPUT") {
                    event.preventDefault()
                    searchRef.current?.focus()
                }
            }}
        >
            {hasTree && (
                <div className="hidden min-h-0 flex-col border-r bg-muted/20 md:flex">
                    <div className="border-b px-3 py-2 text-xs font-medium text-muted-foreground">Группы</div>
                    <div
                        ref={treeRef}
                        role="tree"
                        aria-label="Группы"
                        tabIndex={0}
                        onKeyDown={onTreeKeyDown}
                        className="min-h-0 flex-1 overflow-auto py-1 text-xs outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring"
                    >
                        <div
                            role="treeitem"
                            aria-selected={group === null}
                            aria-level={1}
                            className={cn(
                                "mx-1 flex cursor-pointer items-center gap-1.5 rounded px-2 py-1",
                                group === null ? "bg-accent font-medium shadow-[inset_2px_0_0_hsl(var(--ring))]" : "hover:bg-muted/60",
                            )}
                            onClick={() => chooseGroup(null)}
                        >
                            <Layers className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                            <span className="truncate">Все позиции</span>
                        </div>
                        {treeRows.map(({ node, depth, hasChildren }) => {
                            const isOpen = expanded.has(node.id)
                            const selected = group === node.id
                            return (
                                <div
                                    key={node.id}
                                    role="treeitem"
                                    aria-selected={selected}
                                    aria-level={depth + 2}
                                    aria-expanded={hasChildren ? isOpen : undefined}
                                    className={cn(
                                        "mx-1 flex cursor-pointer items-center gap-1 rounded py-1 pr-2",
                                        selected ? "bg-accent font-medium shadow-[inset_2px_0_0_hsl(var(--ring))]" : "hover:bg-muted/60",
                                    )}
                                    style={{ paddingLeft: 4 + depth * 12 }}
                                    onClick={() => chooseGroup(node.id)}
                                    onDoubleClick={(event) => { if (hasChildren && isDoubleClick(event)) toggleGroup(node.id) }}
                                >
                                    <button
                                        type="button"
                                        tabIndex={-1}
                                        aria-label={isOpen ? "Свернуть" : "Развернуть"}
                                        className={cn(
                                            "flex h-4 w-4 shrink-0 items-center justify-center rounded text-muted-foreground hover:text-foreground",
                                            !hasChildren && "invisible",
                                        )}
                                        onClick={(event) => {
                                            event.stopPropagation()
                                            toggleGroup(node.id)
                                        }}
                                        // Two quick clicks here have already folded and unfolded it.
                                        onDoubleClick={(event) => event.stopPropagation()}
                                    >
                                        <ChevronRight className={cn("h-3 w-3 transition-transform duration-150", isOpen && "rotate-90")} />
                                    </button>
                                    {selected || isOpen
                                        ? <FolderOpen className="h-3.5 w-3.5 shrink-0 text-primary/80" />
                                        : <Folder className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
                                    <span className="truncate">{node.name}</span>
                                </div>
                            )
                        })}
                    </div>
                    {moreGroups && (
                        <Button type="button" variant="ghost" size="sm" disabled={groupsLoading} onClick={loadMoreGroups}>
                            {groupsLoading ? "Загрузка…" : groupsError ? "Повторить загрузку групп" : "Загрузить ещё группы"}
                        </Button>
                    )}
                </div>
            )}

            <div className="flex min-h-0 flex-col">
                <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
                    <div className="relative min-w-48 flex-1">
                        <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                        <Input
                            ref={searchRef}
                            value={search}
                            onChange={(event) => setSearch(event.target.value)}
                            onKeyDown={onSearchKeyDown}
                            placeholder={hasQuantity ? "Поиск (/) · 3*название + Enter добавит сразу три" : "Поиск в справочнике (/)"}
                            aria-label="Поиск в справочнике"
                            className="h-8 pl-8 text-xs"
                        />
                    </div>
                    {groupName && (
                        <span className="flex max-w-44 shrink-0 items-center gap-1 rounded-md border bg-background py-0.5 pl-2 pr-0.5 text-xs">
                            <FolderOpen className="h-3 w-3 shrink-0 text-primary/80" />
                            <span className="truncate">{groupName}</span>
                            <button
                                type="button"
                                aria-label="Искать во всех группах"
                                className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
                                onClick={() => chooseGroup(null)}
                            >
                                <X className="h-3 w-3" />
                            </button>
                        </span>
                    )}
                    {prefixQuantity && (
                        <Badge variant="secondary" className="tabular-nums text-primary bg-primary/10">
                            × {formatSummaryNumber(prefixQuantity)}
                        </Badge>
                    )}
                    {loading && <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-muted-foreground" />}
                </div>

                <PickColumnsNote picked={picked} />

                <div ref={listRef} className="min-h-0 flex-1 overflow-auto" aria-label={catalogTitle}>
                    <table className={cn("w-full table-fixed border-collapse text-sm", picked.columns.length > 0 && "min-w-[54rem]")}>
                        <thead className="sticky top-0 z-10 bg-muted/85 text-xs text-muted-foreground backdrop-blur-sm">
                            <tr className="border-b">
                                {columns.map((column) => (
                                    <React.Fragment key={column.key}>
                                        <th
                                            className={cn(
                                                "truncate px-3 py-1.5 text-left font-medium",
                                                column.align === "right" && "text-right",
                                                column.key === "code" ? "w-24" : column.key !== "name" && "w-32",
                                            )}
                                        >
                                            {column.label}
                                        </th>
                                        {column.key === pickedAfterColumn && <PickColumnHeads picked={picked} currency={currency} />}
                                    </React.Fragment>
                                ))}
                                <th className="sticky right-0 w-36 bg-[color:color-mix(in_srgb,hsl(var(--primary))_10%,hsl(var(--card)))] px-3 py-1.5 text-center font-semibold text-foreground">
                                    В документе
                                </th>
                            </tr>
                        </thead>
                        <tbody>
                            {items.map((item, index) => {
                                const held = inDocument.get(item.id)
                                const isActive = Boolean(held)
                                return (
                                    <tr
                                        key={item.id}
                                        className={cn(
                                            "border-b border-border/60 transition-colors",
                                            index === highlight ? "bg-accent/50" : "hover:bg-muted/40",
                                            isActive && "bg-primary/5",
                                        )}
                                        onClick={() => setHighlight(index)}
                                    >
                                        {columns.map((column) => (
                                            <React.Fragment key={column.key}>
                                                <td
                                                    className={cn(
                                                        "truncate px-3 py-1.5",
                                                        column.align === "right" && "text-right tabular-nums",
                                                        column.key === "code" && "font-mono text-xs text-muted-foreground",
                                                    )}
                                                >
                                                    {formatCellValue(item[column.key], column.type, item)}
                                                </td>
                                                {column.key === pickedAfterColumn && <PickColumnCells picked={picked} currency={currency} itemId={item.id} />}
                                            </React.Fragment>
                                        ))}
                                        <td className="sticky right-0 bg-[color:color-mix(in_srgb,hsl(var(--primary))_5%,hsl(var(--card)))] px-2 py-1">
                                            {hasQuantity ? (
                                                <div className="flex items-center justify-center">
                                                    <div className="flex items-center rounded-md border bg-background">
                                                        <Button
                                                            type="button"
                                                            size="icon"
                                                            variant="ghost"
                                                            tabIndex={-1}
                                                            disabled={disabled || !held}
                                                            aria-label={`Уменьшить «${pickerItemName(item)}»`}
                                                            className="h-6 w-6 rounded-r-none"
                                                            onClick={(event) => {
                                                                event.stopPropagation()
                                                                applyDelta(item, "-1")
                                                            }}
                                                        >
                                                            <Minus className="h-3 w-3" />
                                                        </Button>
                                                        <input
                                                            key={`${item.id}:${held ?? ""}`}
                                                            data-inline-qty-index={index}
                                                            defaultValue={held ? formatSummaryNumber(held) : ""}
                                                            disabled={disabled}
                                                            placeholder="0"
                                                            inputMode={integer ? "numeric" : "decimal"}
                                                            aria-label={`Количество «${pickerItemName(item)}»`}
                                                            className={cn(
                                                                "h-6 w-14 border-x bg-transparent text-center text-xs tabular-nums outline-none focus:bg-accent",
                                                                isActive && "font-semibold text-primary",
                                                            )}
                                                            onClick={(event) => event.stopPropagation()}
                                                            onFocus={(event) => event.currentTarget.select()}
                                                            onBlur={(event) => commitInput(item, event.currentTarget)}
                                                            onKeyDown={(event) => {
                                                                if (isImeComposing(event)) return
                                                                // Moving off the cell applies it (onBlur), once.
                                                                if (event.key === "Enter") {
                                                                    event.preventDefault()
                                                                    if (!focusQtyInput(index + 1)) commitInput(item, event.currentTarget)
                                                                } else if (event.key === "ArrowDown") {
                                                                    event.preventDefault()
                                                                    focusQtyInput(index + 1)
                                                                } else if (event.key === "ArrowUp") {
                                                                    event.preventDefault()
                                                                    focusQtyInput(Math.max(0, index - 1))
                                                                } else if (event.key === "Escape") {
                                                                    event.preventDefault()
                                                                    event.currentTarget.value = event.currentTarget.defaultValue
                                                                    searchRef.current?.focus()
                                                                }
                                                            }}
                                                        />
                                                        <Button
                                                            type="button"
                                                            size="icon"
                                                            variant="ghost"
                                                            tabIndex={-1}
                                                            disabled={disabled}
                                                            aria-label={`Увеличить «${pickerItemName(item)}»`}
                                                            className="h-6 w-6 rounded-l-none"
                                                            onClick={(event) => {
                                                                event.stopPropagation()
                                                                applyDelta(item, "1")
                                                            }}
                                                        >
                                                            <Plus className="h-3 w-3" />
                                                        </Button>
                                                    </div>
                                                </div>
                                            ) : (
                                                <div className="flex justify-center">
                                                    <Button
                                                        type="button"
                                                        size="sm"
                                                        variant={isActive ? "secondary" : "outline"}
                                                        disabled={disabled}
                                                        className="h-6 gap-1 px-2 text-xs"
                                                        onClick={(event) => {
                                                            event.stopPropagation()
                                                            onSetQuantity(toPickerDescriptor(item), isActive ? null : "1")
                                                        }}
                                                    >
                                                        {isActive ? <><Check className="h-3 w-3" />В документе</> : <><Plus className="h-3 w-3" />Добавить</>}
                                                    </Button>
                                                </div>
                                            )}
                                        </td>
                                    </tr>
                                )
                            })}
                            {!loading && items.length === 0 && (
                                <tr>
                                    <td colSpan={columns.length + picked.columns.length + 1} className="px-3 py-10 text-center text-xs text-muted-foreground">
                                        {query ? `Ничего не найдено по «${query}»` : "Справочник пуст"}
                                    </td>
                                </tr>
                            )}
                        </tbody>
                    </table>
                    <ScrollSentinel
                        onIntersect={loadMore}
                        loading={loadingMore}
                        enabled={!!nextCursor}
                        scrollContainer={listRef}
                        rootMargin="0px 0px 300px 0px"
                    />
                </div>
            </div>
        </div>
    )
}
