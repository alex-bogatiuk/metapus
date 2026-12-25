"use client"

import { useCallback, useMemo, useState, type MouseEvent, type PointerEvent, type ReactElement, type ReactNode } from "react"
import { ContextMenu, ContextMenuContent, ContextMenuTrigger } from "@/components/ui/context-menu"
import { cellCopyText, type MenuCell } from "@/components/shared/data-table"

interface RowMenuOptions<T extends { id: string }> {
    data: readonly T[]
    dataIndexById: ReadonlyMap<string, number>
    selectedSet: ReadonlySet<string>
    /** The ticked rows, those outside the loaded window included. */
    resolveSelectedRows: () => T[]
    renderContextMenu?: (item: T, targets: T[], cell: MenuCell | null) => ReactNode
    onOpen?: () => void
}

const rowIdAt = (target: EventTarget) =>
    target instanceof Element ? target.closest<HTMLElement>("[data-row-id]")?.dataset.rowId ?? null : null

const cellAt = (target: EventTarget): MenuCell | null => {
    const cell = target instanceof Element ? target.closest<HTMLElement>("[data-column-key]") : null
    return cell ? { columnKey: cell.dataset.columnKey ?? "", text: cellCopyText(cell) } : null
}

/**
 * One context menu serves all the rows of a list: the row under the pointer
 * when it opens becomes its subject (1C / Windows Explorer pattern: a row in
 * the selection targets the whole selection, any other row only itself).
 * Returns a function that puts the element with the rows under the menu.
 */
export function useRowMenu<T extends { id: string }>({
    data, dataIndexById, selectedSet, resolveSelectedRows, renderContextMenu, onOpen,
}: RowMenuOptions<T>): (rows: ReactElement) => ReactElement {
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

    const noteMenuRow = (event: MouseEvent) => {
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
    const noteTouchMenuRow = (event: PointerEvent) => {
        if (event.pointerType === "mouse") return
        setMenuRowId(rowIdAt(event.target))
        setMenuCell(cellAt(event.target))
    }
    const changeOpen = useCallback((open: boolean) => {
        if (open) onOpen?.()
        else setMenuRowId(null)
    }, [onOpen])

    const withMenu = (rows: ReactElement) => renderContextMenu ? (
        <ContextMenu onOpenChange={changeOpen}>
            <ContextMenuTrigger asChild onContextMenu={noteMenuRow} onPointerDown={noteTouchMenuRow}>
                {rows}
            </ContextMenuTrigger>
            <ContextMenuContent className="min-w-56 max-w-80">
                {menuRow && renderContextMenu(menuRow, menuTargets, menuCell)}
            </ContextMenuContent>
        </ContextMenu>
    ) : rows
    return withMenu
}
