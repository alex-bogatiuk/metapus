"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { apiFetch } from "@/lib/api"
import type { JsonObject } from "@/lib/json-value"
import { resolveEntityFromEndpoint, withReferenceListParams } from "@/lib/reference-utils"
import { buildColumnsFromFields, type AutoColumn, type MetadataField } from "@/lib/metadata-columns"
import { splitQuantityPrefix } from "@/lib/pick-lines"
import { scopeKey } from "@/lib/auth-scope"
import { useAuthStore } from "@/stores/useAuthStore"
import { useFieldMetadataRevision } from "@/stores/useOptionsStore"
import { getCachedMetaEntity, readCachedMetaEntity } from "@/lib/api/meta"
import { collectPickerFields } from "@/lib/list-projection"
import { useCatalogGroups } from "./useCatalogGroups"
import type { AdvancedFilterItem, CursorListResponse } from "@/types/common"

export type PickerItemRow = JsonObject & { id: string }

const PAGE = 50
const EMPTY_FILTER: AdvancedFilterItem[] = []
const FALLBACK_COLUMNS: AutoColumn[] = [
    { key: "code", label: "Код", type: "string" },
    { key: "name", label: "Наименование", type: "string" },
]
const HIERARCHY_FIELDS = new Set(["parentId", "isFolder"])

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
    /** Owner and other constraints apply equally to folders and items. */
    filter?: AdvancedFilterItem[]
}

/**
 * Shared data hook for catalog pickers (modal TablePartPickDialog & inline TablePartInlinePicker).
 * Handles metadata columns, hierarchical group tree, debounced search with "3*query" prefix,
 * and cursor pagination.
 */
export function useCatalogPickerData({ active, endpoint, integer, fallbackTitle, filter: conditions = EMPTY_FILTER }: UseCatalogPickerDataOptions) {
    const resolved = useMemo(() => resolveEntityFromEndpoint(endpoint), [endpoint])
    const catalogTitle = resolved?.entity.presentation.plural ?? fallbackTitle ?? "Справочник"
    const entityName = resolved?.entityName ?? ""
    const hasGroups = resolved?.entity.hierarchy?.type === "groups_and_items"

    const scope = useAuthStore((s) => scopeKey(s.cacheScope))
    const revision = useFieldMetadataRevision()
    const columnKey = JSON.stringify([scope, revision, entityName])
    const cachedMeta = active && entityName ? readCachedMetaEntity(entityName) : undefined
    const cachedColumns = useMemo(() => {
        if (!cachedMeta) return null
        const built = pickColumns(cachedMeta.fields)
        return built.length ? built : FALLBACK_COLUMNS
    }, [cachedMeta])
    const [loaded, setLoaded] = useState<{ key: string; columns: AutoColumn[]; listProjection?: boolean }>()
    const columns = loaded?.key === columnKey ? loaded.columns : (cachedColumns ?? FALLBACK_COLUMNS)
    const columnsReady = !active || !entityName || loaded?.key === columnKey || cachedColumns !== null
    const supportsFieldProjection = Boolean(
        resolved?.entity.listProjection || (loaded?.key === columnKey ? loaded.listProjection : cachedMeta?.listProjection),
    )
    const pickerFields = useMemo(
        () => (supportsFieldProjection ? collectPickerFields(columns, { isDocument: resolved?.entityType === "document", hasGroups }) : undefined),
        [supportsFieldProjection, columns, resolved?.entityType, hasGroups],
    )
    const fieldsKey = pickerFields ? pickerFields.join(",") : ""
    useEffect(() => {
        if (!active || !entityName) return
        let live = true
        getCachedMetaEntity(entityName)
            .then((meta) => {
                if (!live) return
                const built = pickColumns(meta.fields)
                setLoaded({ key: columnKey, columns: built.length ? built : FALLBACK_COLUMNS, listProjection: meta.listProjection })
            })
            .catch(() => {
                if (!live) return
                setLoaded({ key: columnKey, columns: FALLBACK_COLUMNS })
            })
        return () => { live = false }
    }, [active, entityName, columnKey])

    // Equivalent inline filters must not restart pending reads on every render.
    const filterKey = JSON.stringify(conditions)
    const filter = useMemo(() => JSON.parse(filterKey) as AdvancedFilterItem[], [filterKey])
    const { resetGroups, ...groups } = useCatalogGroups(active && hasGroups, scope, revision, endpoint, filter)
    const { group } = groups
    const listFilter = useMemo<AdvancedFilterItem[]>(() => {
        if (!hasGroups) return filter
        const items: AdvancedFilterItem[] = [...filter, { field: "is_folder", operator: "eq", value: false }]
        if (group) items.push({ field: "parent_id", operator: "in_hierarchy", value: group })
        return items
    }, [hasGroups, group, filter])

    // ── Search & pagination ─────────────────────────────────────────────
    const [search, setSearch] = useState("")
    const { quantity: prefixQuantity, text: query } = splitQuantityPrefix(search, integer)
    const pageKey = JSON.stringify([scope, revision, endpoint, listFilter, query, fieldsKey])
    const [page, setPage] = useState<{ key: string; items: PickerItemRow[]; after?: string }>()
    const items = page?.key === pageKey ? page.items : []
    const nextCursor = page?.key === pageKey ? page.after ?? null : null
    const [loading, setLoading] = useState(false)
    const [loadingMore, setLoadingMore] = useState(false)
    const [highlight, setHighlight] = useState(0)
    const pageSignal = useRef<AbortSignal | null>(null)

    const waitForColumns = supportsFieldProjection && !columnsReady

    useEffect(() => {
        if (!active || waitForColumns) return
        const controller = new AbortController()
        const { signal } = controller
        pageSignal.current = null
        const requestFields = fieldsKey ? fieldsKey.split(",") : undefined
        const timer = setTimeout(() => {
            setLoading(true)
            setLoadingMore(false)
            apiFetch<CursorListResponse<PickerItemRow>>(
                withReferenceListParams(endpoint, {
                    limit: PAGE,
                    search: query.trim() || undefined,
                    orderBy: "name",
                    filter: listFilter,
                    skipCount: true,
                    fields: requestFields,
                }),
                { signal },
            )
                .then((result) => {
                    if (signal.aborted) return
                    pageSignal.current = signal
                    setPage({
                        key: pageKey,
                        items: (result.items ?? []).filter((item) => item.isFolder !== true),
                        after: result.hasMore ? result.nextCursor : undefined,
                    })
                    setHighlight(0)
                })
                .catch(() => { if (!signal.aborted) setPage(undefined) })
                .finally(() => { if (!signal.aborted) setLoading(false) })
        }, query ? 180 : 0)
        return () => {
            clearTimeout(timer)
            controller.abort()
        }
    }, [active, endpoint, query, listFilter, pageKey, waitForColumns, fieldsKey])

    const loadMore = useCallback(() => {
        const signal = pageSignal.current
        if (!signal || signal.aborted || !nextCursor || loadingMore) return
        setLoadingMore(true)
        apiFetch<CursorListResponse<PickerItemRow>>(
            withReferenceListParams(endpoint, {
                limit: PAGE,
                search: query.trim() || undefined,
                orderBy: "name",
                after: nextCursor,
                filter: listFilter,
                skipCount: true,
                fields: pickerFields,
            }),
            { signal },
        )
            .then((result) => {
                if (signal.aborted) return
                setPage((previous) => previous?.key === pageKey ? {
                    key: pageKey,
                    items: [...previous.items, ...(result.items ?? []).filter((item) => item.isFolder !== true)],
                    after: result.hasMore ? result.nextCursor : undefined,
                } : previous)
            })
            .catch(() => {})
            .finally(() => { if (!signal.aborted) setLoadingMore(false) })
    }, [endpoint, query, nextCursor, loadingMore, listFilter, pageKey, pickerFields])

    const resetData = useCallback(() => {
        setSearch("")
        resetGroups()
    }, [resetGroups, setSearch])

    return {
        catalogTitle,
        columns,
        ...groups,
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
