"use client"

import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react"
import { apiFetch } from "@/lib/api"
import { SCOPED_STORAGE_PREFIX } from "@/lib/auth-scope"
import { cacheGroups, cachedGroups, groupGeneration, subscribeGroups, type GroupPage } from "@/lib/catalog-group-cache"
import { buildGroupTree, groupPath, visibleGroups } from "@/lib/group-tree"
import { withReferenceListParams } from "@/lib/reference-utils"
import type { AdvancedFilterItem, CursorListResponse } from "@/types/common"
import type { PickerItemRow } from "./useCatalogPickerData"

function storedGroup(key: string) {
    try { return localStorage.getItem(key) } catch { return null }
}

async function fetchGroups(endpoint: string, conditions: AdvancedFilterItem[], signal: AbortSignal, previous?: GroupPage): Promise<GroupPage> {
    const filter: AdvancedFilterItem[] = [...conditions, { field: "is_folder", operator: "eq", value: true }]
    const folders = new Map(previous?.folders.map((folder) => [folder.id, folder]))
    let after = previous?.after
    const seen = new Set([after])
    for (let page = 0; page < 4; page++) {
        const result = await apiFetch<CursorListResponse<PickerItemRow>>(
            withReferenceListParams(endpoint, { limit: 500, orderBy: "name", filter, after, skipCount: true }),
            { signal },
        )
        signal.throwIfAborted()
        for (const item of result.items ?? []) {
            if (item.isFolder !== true) continue
            folders.set(item.id, {
                id: item.id,
                name: String(item.name ?? item.code ?? item.id),
                parentId: typeof item.parentId === "string" && item.parentId ? item.parentId : null,
            })
        }
        after = result.hasMore ? result.nextCursor : undefined
        if (!result.hasMore) break
        if (!after || seen.has(after)) throw new Error("Group cursor did not advance")
        seen.add(after)
    }
    return { folders: [...folders.values()], after }
}

type State = { key: string; selected: string | null; page?: GroupPage; error?: boolean; loading?: boolean }

export function useCatalogGroups(active: boolean, scope: string | null, revision: number, endpoint: string, filter: AdvancedFilterItem[]) {
    const version = useSyncExternalStore(subscribeGroups, groupGeneration, groupGeneration)
    const storageKey = SCOPED_STORAGE_PREFIX + "pick-group:" + JSON.stringify([scope, endpoint, filter])
    const { key, saved } = useMemo(() => ({
        key: JSON.stringify([storageKey, revision, version]),
        saved: active && scope ? storedGroup(storageKey) : null,
    }), [active, scope, revision, storageKey, version])
    const [state, setState] = useState<State | null>(null)
    const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set())
    const request = useRef<AbortController | null>(null)
    const current = active && state?.key === key ? state : null
    const group = current ? current.selected : saved

    const load = useCallback((previous?: GroupPage) => {
        request.current?.abort()
        const controller = new AbortController()
        request.current = controller
        const { signal } = controller
        const run = async () => {
            if (signal.aborted) return
            setState((old) => ({ key, page: previous, loading: true, selected: old?.key === key ? old.selected : saved }))
            const cached = !previous && scope ? cachedGroups(key) : undefined
            const page = cached ?? await fetchGroups(endpoint, filter, signal, previous)
            if (signal.aborted || version !== groupGeneration()) return
            if (scope && !cached) cacheGroups(key, version, page)
            setState((old) => {
                const selected = old?.key === key ? old.selected : saved
                // An unfinished tree cannot disprove the saved selection.
                const keep = page.after || page.folders.some((folder) => folder.id === selected)
                return { key, page, selected: keep ? selected : null }
            })
            if (!previous) setExpanded(new Set(saved ? groupPath(page.folders, saved).slice(0, -1) : []))
        }
        queueMicrotask(() => {
            run().catch(() => {
                if (!signal.aborted) setState((old) => old && { ...old, loading: false, error: true })
            })
        })
    }, [key, saved, endpoint, filter, scope, version])

    useEffect(() => {
        if (!active) return
        load()
        return () => request.current?.abort()
    }, [active, load])

    const folders = current?.page?.folders
    const tree = useMemo(() => buildGroupTree(folders ?? []), [folders])
    const treeRows = useMemo(() => visibleGroups(tree, expanded), [tree, expanded])
    const chooseGroup = useCallback((id: string | null) => {
        setState((old) => old && { ...old, selected: id })
        if (!scope) return
        try {
            if (id) localStorage.setItem(storageKey, id)
            else localStorage.removeItem(storageKey)
        } catch { /* Storage is optional. */ }
    }, [scope, storageKey])

    const toggleGroup = useCallback((id: string, open?: boolean) => {
        setExpanded((previous) => {
            const next = new Set(previous)
            if (open ?? !next.has(id)) next.add(id)
            else next.delete(id)
            return next
        })
    }, [])

    const moreGroups = !!current?.page?.after || !!current?.error
    return {
        folders, treeRows, group, expanded, chooseGroup, toggleGroup, moreGroups,
        hasTree: moreGroups || !!folders?.length,
        groupName: group ? folders?.find((folder) => folder.id === group)?.name : undefined,
        groupsError: current?.error,
        groupsLoading: current?.loading,
        loadMoreGroups: () => load(current?.page),
        resetGroups: useCallback(() => setState(null), []),
    }
}
