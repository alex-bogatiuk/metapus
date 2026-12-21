"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import type { AppliedListQuery } from "@/hooks/useEntityListPage"
import type { AdvancedFilterItem, CursorListParams, CursorListResponse } from "@/types/common"

export type ListFetcher<T> = (params?: CursorListParams) => Promise<CursorListResponse<T>>

export interface ListViewItemsOptions {
    /** Rows a request asks for. */
    pageSize: number
    /**
     * Read every page at once, up to `cap` rows. A view that shows all of
     * a period (a calendar month) needs them all: past the cap it shows none
     * and says so (`tooMany`), rather than a part that looks like the whole.
     */
    all?: { cap: number }
}

export interface ListViewItems<T> {
    items: T[]
    /** How many rows the server counts for the query; null until it says. */
    totalCount: number | null
    hasMore: boolean
    loading: boolean
    loadingMore: boolean
    error: string | null
    /** With `all`: the query has more rows than the cap. */
    tooMany: boolean
    loadMore: () => void
}

interface Request {
    query: AppliedListQuery
    extra: AdvancedFilterItem[]
}

interface Result<T> {
    /** The request these rows answer; another one is still loading. */
    request: Request
    items: T[]
    totalCount: number | null
    cursor: string | null
    error: string | null
    tooMany: boolean
}

/**
 * The rows of the list's query narrowed by `extra`, read from the server in
 * pages: a view's own part of the list (a kanban column, a calendar month),
 * with the same search, filters, sort and rights as the table. A new
 * `query` (the list reloaded) reads it again.
 */
export function useListViewItems<T>(
    fetcher: ListFetcher<T>,
    query: AppliedListQuery | null,
    extra: readonly AdvancedFilterItem[],
    { pageSize, all }: ListViewItemsOptions,
): ListViewItems<T> {
    const extraKey = JSON.stringify(extra)
    const request = useMemo<Request | null>(
        () => (query ? { query, extra: JSON.parse(extraKey) as AdvancedFilterItem[] } : null),
        [query, extraKey],
    )
    const [result, setResult] = useState<Result<T> | null>(null)
    const [loadingMore, setLoadingMore] = useState(false)
    const current = useRef<Request | null>(null)
    const cap = all?.cap

    useEffect(() => {
        current.current = request
        if (!request) return
        const stale = () => current.current !== request
        const params = (after?: string): CursorListParams => ({
            ...request.query, filter: [...(request.query.filter ?? []), ...request.extra], limit: pageSize, after,
        })
        const load = async (): Promise<Result<T>> => {
            let response = await fetcher(params())
            const totalCount = response.totalCount ?? null
            const items = [...(response.items ?? [])]
            while (cap !== undefined && response.hasMore && response.nextCursor && items.length < cap && !stale()) {
                response = await fetcher(params(response.nextCursor))
                items.push(...(response.items ?? []))
            }
            const more = response.hasMore && !!response.nextCursor
            if (cap !== undefined && (more || items.length > cap)) {
                return { request, items: [], totalCount, cursor: null, error: null, tooMany: true }
            }
            return { request, items, totalCount, cursor: more && cap === undefined ? response.nextCursor ?? null : null, error: null, tooMany: false }
        }
        load()
            .then((loaded) => { if (!stale()) setResult(loaded) })
            .catch((err: Error) => {
                if (!stale()) setResult({ request, items: [], totalCount: null, cursor: null, error: err.message || "Не удалось загрузить список", tooMany: false })
            })
    }, [fetcher, request, pageSize, cap])

    const answered = result !== null && result.request === request ? result : null
    const loadMore = useCallback(() => {
        if (!answered?.cursor || loadingMore) return
        const { request: asked, cursor } = answered
        setLoadingMore(true)
        fetcher({ ...asked.query, filter: [...(asked.query.filter ?? []), ...asked.extra], limit: pageSize, after: cursor })
            .then((response) => {
                if (current.current !== asked) return
                setResult((previous) => previous && previous.request === asked
                    ? { ...previous, items: [...previous.items, ...(response.items ?? [])], cursor: response.hasMore ? response.nextCursor ?? null : null }
                    : previous)
            })
            .catch((err: Error) => {
                if (current.current === asked) setResult((previous) => previous && { ...previous, error: err.message || "Не удалось загрузить список" })
            })
            .finally(() => setLoadingMore(false))
    }, [answered, loadingMore, fetcher, pageSize])

    return {
        items: answered?.items ?? [],
        totalCount: answered?.totalCount ?? null,
        hasMore: !!answered?.cursor,
        loading: request !== null && answered === null,
        loadingMore,
        error: answered?.error ?? null,
        tooMany: answered?.tooMany ?? false,
        loadMore,
    }
}
