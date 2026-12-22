"use client"

import { useRef, useCallback, useMemo } from "react"
import { toast } from "sonner"
import { useTabState } from "@/hooks/useTabState"
import type { TabStateKey } from "@/stores/useTabStateStore"

/** Matches backend BatchActionRequest max IDs (`binding:"max=500"`). */
export const EXPLICIT_BATCH_LIMIT = 500

const RANGE_OUT_OF_WINDOW_MESSAGE =
    "Начало диапазона вне загруженного окна. Выберите диапазон в пределах загруженных строк или используйте «Выбрать всё по отбору»."

/** A list's selection as its tab keeps it, so leaving the tab and coming back restores it. */
export interface ListSelectionState<T extends { id: string } = { id: string }> {
    selectedIds: string[]
    savedRecords: ReadonlyMap<string, T>
    selectAllByFilter: boolean
    excludedIds: string[]
    /** The rows the selection was made among (filter, search…); null before the first. */
    membership: string | null
}

const emptySelection: ListSelectionState = {
    selectedIds: [],
    savedRecords: new Map(),
    selectAllByFilter: false,
    excludedIds: [],
    membership: null,
}

type SetStateAction<V> = V | ((prev: V) => V)

export interface UseListSelectionReturn<T extends { id: string } = { id: string }> {
    selectedIds: string[]
    /** Snapshot of explicitly selected rows (includes rows evicted from the active window). */
    selectedRecords: ReadonlyMap<string, T>
    isAllSelected: boolean
    isIndeterminate: boolean
    /** True when user activated virtual "select all by filter" mode. */
    selectAllByFilter: boolean
    /** IDs explicitly excluded from virtual select all (user unchecked). */
    excludedIds: string[]
    toggleItem: (id: string, shiftKey: boolean) => void
    /** Cell-click selection: replace it with a range, or toggle one row. Leaves "select all by filter". */
    selectRows: (ids: string[], mode: "replace" | "toggle") => void
    toggleAll: () => void
    clearSelection: () => void
    /** Activate virtual "select all by filter" mode. */
    activateSelectAll: () => void
    /** Keep snapshots fresh when in-place updates replace items. */
    syncSelectedRecords: (updated: readonly T[]) => void
    /**
     * Ties the selection to the rows it was made among: a new membership
     * (another filter or search) clears it, the same one, as after a return
     * to the tab, keeps it.
     */
    retainFor: (membership: string) => void
}

/**
 * Hook to manage selection state for a list of items, decoupled from the
 * currently loaded page window so evicting pages never drops explicit selection.
 */
export function useListSelection<T extends { id: string }>(
    items: readonly T[],
    stateKey: TabStateKey<ListSelectionState>,
): UseListSelectionReturn<T> {
    const [stored, setStored] = useTabState(stateKey, emptySelection)
    const state = stored as ListSelectionState<T>
    const { selectedIds, savedRecords, selectAllByFilter, excludedIds } = state
    const update = useCallback(
        <K extends keyof ListSelectionState<T>>(field: K, action: SetStateAction<ListSelectionState<T>[K]>) =>
            setStored((prev) => {
                const current = prev as ListSelectionState<T>
                const value = typeof action === "function"
                    ? (action as (p: ListSelectionState<T>[K]) => ListSelectionState<T>[K])(current[field])
                    : action
                return value === current[field] ? prev : { ...current, [field]: value } as ListSelectionState
            }),
        [setStored],
    )
    const setSelectedIds = useCallback((a: SetStateAction<string[]>) => update("selectedIds", a), [update])
    const setSavedRecords = useCallback((a: SetStateAction<ReadonlyMap<string, T>>) => update("savedRecords", a), [update])
    const setSelectAllByFilter = useCallback((a: SetStateAction<boolean>) => update("selectAllByFilter", a), [update])
    const setExcludedIds = useCallback((a: SetStateAction<string[]>) => update("excludedIds", a), [update])

    const lastClickedIdRef = useRef<string | null>(null)

    const visibleIds = useMemo(() => items.map((item) => item.id), [items])
    const itemsById = useMemo(() => {
        const map = new Map<string, T>()
        for (const item of items) map.set(item.id, item)
        return map
    }, [items])

    const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds])
    const excludedSet = useMemo(() => new Set(excludedIds), [excludedIds])

    // Derive freshest snapshot map: active-window rows override saved off-window snapshots.
    const selectedRecords = useMemo<ReadonlyMap<string, T>>(() => {
        if (selectAllByFilter || selectedIds.length === 0) return new Map()
        const map = new Map<string, T>()
        for (const id of selectedIds) {
            const fresh = itemsById.get(id) ?? savedRecords.get(id)
            if (fresh) map.set(id, fresh)
        }
        return map
    }, [selectAllByFilter, selectedIds, itemsById, savedRecords])

    const isAllSelected = useMemo(() => {
        if (selectAllByFilter) {
            return visibleIds.length > 0 && visibleIds.every((id) => !excludedSet.has(id))
        }
        return visibleIds.length > 0 && visibleIds.every((id) => selectedSet.has(id))
    }, [visibleIds, selectedSet, excludedSet, selectAllByFilter])

    const isIndeterminate = useMemo(() => {
        if (selectAllByFilter) {
            return excludedSet.size > 0 && !visibleIds.every((id) => excludedSet.has(id))
        }
        return !isAllSelected && (selectedSet.size > 0 || visibleIds.some((id) => selectedSet.has(id)))
    }, [visibleIds, selectedSet, excludedSet, isAllSelected, selectAllByFilter])

    const toggleItem = useCallback(
        (id: string, shiftKey: boolean) => {
            if (selectAllByFilter) {
                setExcludedIds((prev) => {
                    const set = new Set(prev)
                    if (set.has(id)) set.delete(id)
                    else set.add(id)
                    return Array.from(set)
                })
                setSelectedIds((prev) =>
                    prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
                )
                lastClickedIdRef.current = id
                return
            }

            if (shiftKey && lastClickedIdRef.current !== null) {
                const lastIdx = visibleIds.indexOf(lastClickedIdRef.current)
                const curIdx = visibleIds.indexOf(id)

                if (lastIdx !== -1 && curIdx !== -1) {
                    const start = Math.min(lastIdx, curIdx)
                    const end = Math.max(lastIdx, curIdx)
                    const rangeIds = visibleIds.slice(start, end + 1)

                    setSelectedIds((prev) => {
                        const set = new Set(prev)
                        rangeIds.forEach((rid) => set.add(rid))
                        return Array.from(set)
                    })
                    setSavedRecords((prev) => {
                        const next = new Map(prev)
                        for (const rid of rangeIds) {
                            const row = itemsById.get(rid)
                            if (row) next.set(rid, row)
                        }
                        return next
                    })
                    lastClickedIdRef.current = id
                    return
                }

                // Anchor was evicted from the current window: report the boundary explicitly.
                if (lastIdx === -1) {
                    toast.info(RANGE_OUT_OF_WINDOW_MESSAGE)
                }
            }

            const willRemove = selectedSet.has(id)
            setSelectedIds((prev) =>
                prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
            )
            setSavedRecords((prev) => {
                const next = new Map(prev)
                if (willRemove) {
                    next.delete(id)
                } else {
                    const row = itemsById.get(id)
                    if (row) next.set(id, row)
                }
                return next
            })
            lastClickedIdRef.current = id
        },
        [visibleIds, itemsById, selectedSet, selectAllByFilter, setSelectedIds, setSavedRecords, setExcludedIds],
    )

    const selectRows = useCallback(
        (ids: string[], mode: "replace" | "toggle") => {
            setSelectAllByFilter(false)
            setExcludedIds([])
            if (mode === "replace") {
                setSelectedIds(ids)
                setSavedRecords((prev) => {
                    const next = new Map<string, T>()
                    for (const id of ids) {
                        const row = itemsById.get(id) ?? prev.get(id)
                        if (row) next.set(id, row)
                    }
                    return next
                })
            } else {
                setSelectedIds((prev) => {
                    const set = new Set(prev)
                    ids.forEach((id) => {
                        if (set.has(id)) set.delete(id)
                        else set.add(id)
                    })
                    return Array.from(set)
                })
                setSavedRecords((prev) => {
                    const next = new Map(prev)
                    for (const id of ids) {
                        if (next.has(id) && selectedSet.has(id)) {
                            next.delete(id)
                        } else if (selectedSet.has(id)) {
                            next.delete(id)
                        } else {
                            const row = itemsById.get(id)
                            if (row) next.set(id, row)
                        }
                    }
                    return next
                })
            }
            lastClickedIdRef.current = ids[ids.length - 1] ?? lastClickedIdRef.current
        },
        [itemsById, selectedSet, setSelectedIds, setSavedRecords, setSelectAllByFilter, setExcludedIds],
    )

    const toggleAll = useCallback(() => {
        if (selectAllByFilter) {
            setSelectAllByFilter(false)
            setExcludedIds([])
            setSelectedIds([])
            setSavedRecords(new Map())
            return
        }

        if (isAllSelected) {
            const visibleSet = new Set(visibleIds)
            setSelectedIds((prev) => prev.filter((id) => !visibleSet.has(id)))
            setSavedRecords((prev) => {
                const next = new Map(prev)
                for (const id of visibleIds) next.delete(id)
                return next
            })
        } else {
            setSelectedIds((prev) => {
                const set = new Set(prev)
                visibleIds.forEach((id) => set.add(id))
                return Array.from(set)
            })
            setSavedRecords((prev) => {
                const next = new Map(prev)
                for (const item of items) next.set(item.id, item)
                return next
            })
        }
    }, [isAllSelected, visibleIds, items, selectAllByFilter, setSelectedIds, setSavedRecords, setSelectAllByFilter, setExcludedIds])

    const clearSelection = useCallback(() => {
        setStored((prev) => ({ ...emptySelection, membership: prev.membership }))
        lastClickedIdRef.current = null
    }, [setStored])

    const retainFor = useCallback((membership: string) => {
        setStored((prev) => (prev.membership === membership ? prev : { ...emptySelection, membership }))
    }, [setStored])

    const activateSelectAll = useCallback(() => {
        setSelectAllByFilter(true)
        setExcludedIds([])
        setSelectedIds(visibleIds.slice())
        setSavedRecords(new Map())
    }, [visibleIds, setSelectedIds, setSavedRecords, setSelectAllByFilter, setExcludedIds])

    const syncSelectedRecords = useCallback((updated: readonly T[]) => {
        if (updated.length === 0) return
        setSavedRecords((prev) => {
            if (prev.size === 0) return prev
            let changed = false
            const next = new Map(prev)
            for (const item of updated) {
                if (next.has(item.id)) {
                    next.set(item.id, item)
                    changed = true
                }
            }
            return changed ? next : prev
        })
    }, [setSavedRecords])

    return {
        selectedIds: selectAllByFilter ? visibleIds.filter((id) => !excludedSet.has(id)) : selectedIds,
        selectedRecords,
        isAllSelected,
        isIndeterminate,
        selectAllByFilter,
        excludedIds,
        toggleItem,
        selectRows,
        toggleAll,
        clearSelection,
        activateSelectAll,
        syncSelectedRecords,
        retainFor,
    }
}
