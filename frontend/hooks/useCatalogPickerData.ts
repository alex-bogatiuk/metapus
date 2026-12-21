"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { apiFetch } from "@/lib/api"
import type { JsonObject } from "@/lib/json-value"
import { resolveEntityFromEndpoint, withReferenceListParams } from "@/lib/reference-utils"
import { buildColumnsFromFields, type AutoColumn, type MetadataField } from "@/lib/metadata-columns"
import { splitQuantityPrefix } from "@/lib/pick-lines"
import { buildGroupTree, groupPath, visibleGroups, type GroupFolder } from "@/lib/group-tree"
import type { AdvancedFilterItem, CursorListResponse } from "@/types/common"

export type PickerItemRow = JsonObject & { id: string }

const PAGE = 50
const GROUP_PAGE = 500
const GROUP_PAGES = 4
const GROUP_KEY = "metapus-pick-group:"

const columnsCache = new Map<string, AutoColumn[]>()
const FALLBACK_COLUMNS: AutoColumn[] = [
    { key: "code", label: "Код", type: "string" },
    { key: "name", label: "Наименование", type: "string" },
]
const HIERARCHY_FIELDS = new Set(["parentId", "isFolder"])

function readStored(key: string): string | null {
    try { return localStorage.getItem(key) } catch { return null }
}

function writeStored(key: string, value: string | null) {
    try {
        if (value) localStorage.setItem(key, value)
        else localStorage.removeItem(key)
    } catch { /* per-viewer convenience only */ }
}

function pickColumns(fields: MetadataField[]): AutoColumn[] {
    const own = fields.filter((field) => !HIERARCHY_FIELDS.has(field.name))
    const rank = (field: MetadataField) => (field.name === "code" ? 0 : field.name === "name" ? 1 : 2)
    const ordered = own
        .map((field, index) => ({ field, index }))
        .sort((a, b) => rank(a.field) - rank(b.field) || a.index - b.index)
        .map(({ field }) => field)
    return buildColumnsFromFields(ordered, 4)
}

export function pickerItemName(item: JsonObject): string {
    return String(item.name ?? item.number ?? item.code ?? "")
}

export interface UseCatalogPickerDataOptions {
    active: boolean
    endpoint: string
    integer: boolean
    fallbackTitle?: string
}

/**
 * Shared data hook for catalog pickers (modal TablePartPickDialog & inline TablePartInlinePicker).
 * Handles metadata columns, hierarchical group tree, debounced search with "3*query" prefix,
 * and cursor pagination.
 */
export function useCatalogPickerData({ active, endpoint, integer, fallbackTitle }: UseCatalogPickerDataOptions) {
    const resolved = useMemo(() => resolveEntityFromEndpoint(endpoint), [endpoint])
    const catalogTitle = resolved?.entity.presentation.plural ?? fallbackTitle ?? "Справочник"
    const entityName = resolved?.entityName ?? ""
    const hasGroups = resolved?.entity.hierarchy?.type === "groups_and_items"

    // ── Columns from metadata (cached per entity) ───────────────────────
    const [loadedColumns, setLoadedColumns] = useState<Record<string, AutoColumn[]>>({})
    const columns = columnsCache.get(entityName) ?? loadedColumns[entityName] ?? FALLBACK_COLUMNS
    useEffect(() => {
        if (!active || !entityName || columnsCache.has(entityName)) return
        let cancelled = false
        apiFetch<{ fields: MetadataField[] }>(`/meta/${entityName}`)
            .then((meta) => {
                const built = pickColumns(meta.fields)
                const list = built.length ? built : FALLBACK_COLUMNS
                columnsCache.set(entityName, list)
                if (!cancelled) setLoadedColumns((previous) => ({ ...previous, [entityName]: list }))
            })
            .catch(() => {})
        return () => { cancelled = true }
    }, [active, entityName])

    // ── Group tree (hierarchical catalogs) ──────────────────────────────
    const [folders, setFolders] = useState<GroupFolder[] | null>(null)
    const [group, setGroup] = useState<string | null>(null)
    const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set())

    useEffect(() => {
        if (!active || !hasGroups) return
        let cancelled = false
        const filter: AdvancedFilterItem[] = [{ field: "is_folder", operator: "eq", value: true }]
        const load = async () => {
            const found: GroupFolder[] = []
            let after: string | undefined
            for (let page = 0; page < GROUP_PAGES; page++) {
                const result = await apiFetch<CursorListResponse<PickerItemRow>>(
                    withReferenceListParams(endpoint, { limit: GROUP_PAGE, orderBy: "name", filter, after }),
                )
                for (const item of result.items ?? []) {
                    if (item.isFolder !== true) continue
                    found.push({
                        id: item.id,
                        name: pickerItemName(item),
                        parentId: typeof item.parentId === "string" && item.parentId ? item.parentId : null,
                    })
                }
                if (!result.hasMore || !result.nextCursor) break
                after = result.nextCursor
            }
            return found
        }
        load()
            .then((found) => {
                if (cancelled) return
                setFolders(found)
                const last = readStored(GROUP_KEY + endpoint)
                if (last && found.some((folder) => folder.id === last)) {
                    setGroup(last)
                    setExpanded(new Set(groupPath(found, last).slice(0, -1)))
                }
            })
            .catch(() => { if (!cancelled) setFolders([]) })
        return () => { cancelled = true }
    }, [active, endpoint, hasGroups])

    const hasTree = hasGroups && !!folders && folders.length > 0
    const tree = useMemo(() => buildGroupTree(folders ?? []), [folders])
    const treeRows = useMemo(() => visibleGroups(tree, expanded), [tree, expanded])
    const groupName = group ? folders?.find((folder) => folder.id === group)?.name : undefined

    const chooseGroup = useCallback((id: string | null) => {
        setGroup(id)
        writeStored(GROUP_KEY + endpoint, id)
    }, [endpoint])

    const toggleGroup = useCallback((id: string, open?: boolean) => {
        setExpanded((previous) => {
            const next = new Set(previous)
            if (open ?? !next.has(id)) next.add(id)
            else next.delete(id)
            return next
        })
    }, [])

    const listFilter = useMemo<AdvancedFilterItem[] | undefined>(() => {
        if (!hasTree) return undefined
        const items: AdvancedFilterItem[] = [{ field: "is_folder", operator: "eq", value: false }]
        if (group) items.push({ field: "parent_id", operator: "in_hierarchy", value: group })
        return items
    }, [hasTree, group])

    // ── Search & pagination ─────────────────────────────────────────────
    const [search, setSearch] = useState("")
    const { quantity: prefixQuantity, text: query } = splitQuantityPrefix(search, integer)
    const [items, setItems] = useState<PickerItemRow[]>([])
    const [loading, setLoading] = useState(false)
    const [loadingMore, setLoadingMore] = useState(false)
    const [nextCursor, setNextCursor] = useState<string | null>(null)
    const [highlight, setHighlight] = useState(0)
    const requestSeq = useRef(0)

    useEffect(() => {
        if (!active) return
        const seq = ++requestSeq.current
        const timer = setTimeout(() => {
            setLoading(true)
            apiFetch<CursorListResponse<PickerItemRow>>(
                withReferenceListParams(endpoint, {
                    limit: PAGE,
                    search: query.trim() || undefined,
                    orderBy: "name",
                    filter: listFilter,
                }),
            )
                .then((result) => {
                    if (seq !== requestSeq.current) return
                    setItems((result.items ?? []).filter((item) => item.isFolder !== true))
                    setNextCursor(result.hasMore ? result.nextCursor ?? null : null)
                    setHighlight(0)
                })
                .catch(() => { if (seq === requestSeq.current) setItems([]) })
                .finally(() => { if (seq === requestSeq.current) setLoading(false) })
        }, query ? 180 : 0)
        return () => clearTimeout(timer)
    }, [active, endpoint, query, listFilter])

    const loadMore = useCallback(() => {
        if (!nextCursor || loadingMore) return
        const seq = requestSeq.current
        setLoadingMore(true)
        apiFetch<CursorListResponse<PickerItemRow>>(
            withReferenceListParams(endpoint, {
                limit: PAGE,
                search: query.trim() || undefined,
                orderBy: "name",
                after: nextCursor,
                filter: listFilter,
            }),
        )
            .then((result) => {
                if (seq !== requestSeq.current) return
                setItems((previous) => [...previous, ...(result.items ?? []).filter((item) => item.isFolder !== true)])
                setNextCursor(result.hasMore ? result.nextCursor ?? null : null)
            })
            .catch(() => {})
            .finally(() => setLoadingMore(false))
    }, [endpoint, query, nextCursor, loadingMore, listFilter])

    const resetData = useCallback(() => {
        setSearch("")
        setFolders(null)
    }, [])

    return {
        catalogTitle,
        columns,
        folders,
        hasTree,
        treeRows,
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
        resetData,
    }
}
