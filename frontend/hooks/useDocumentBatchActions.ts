"use client"

import { useCallback, useRef, useState } from "react"
import type {
    AdvancedFilterItem,
    BatchActionResponse,
    BatchActionType,
} from "@/types/common"
import type { DocumentCapabilities } from "@/types/metadata"
import { toast } from "sonner"
import { batchProgressSchema } from "@/lib/schemas/events"
import { allowsDocumentBatchAction } from "@/lib/document-capabilities"
import { jsonObjectSnapshot } from "@/lib/json-value"
import { EXPLICIT_BATCH_LIMIT } from "@/hooks/useListSelection"

// ── Types ───────────────────────────────────────────────────────────────

/** Minimal document shape required by the hook (Pattern #7 — strict typing). */
interface DocumentLike {
    id: string
    posted: boolean
    deletionMark: boolean
}

/** Narrow API surface — only the methods the hook actually calls. */
interface BatchCapableApi<T> {
    list?: (params?: { limit?: number; filter?: AdvancedFilterItem[]; includeDeleted?: boolean }) => Promise<{ items: T[] }>
    batchAction: (ids: string[], action: BatchActionType) => Promise<BatchActionResponse>
    /** Base API path (used by SSE streaming). */
    _basePath: string
}

interface UseDocumentBatchActionsOptions<T extends DocumentLike> {
    /** Document API instance (e.g. api.goodsReceipts). */
    api: BatchCapableApi<T> | null
    /** Replace items in-place without scroll reset. */
    replaceItems: (updated: T[]) => void
    /** Full list refresh (used for large batches). */
    refresh: () => void
    /** Current items (needed for keyboard shortcut targets). */
    items: T[]
    /** IDs currently present in the loaded window (used to detect off-window targets). */
    windowIdSet?: ReadonlySet<string>
    /** Currently selected IDs. */
    selectedIds: string[]
    /** Focused item ID (for single-item actions). */
    focusedId: string | null
    /** Whether virtual "select all by filter" is active. */
    selectAllByFilter: boolean
    /** IDs excluded from virtual select (user manually unchecked). */
    excludedIds: string[]
    /** Current resolved filter items (for filter-based batch). */
    currentFilters: AdvancedFilterItem[]
    search?: string
    orderBy?: string
    totalCount: number | null
    /** Whether showing deleted entities. */
    showDeleted: boolean
    /** Clear selection (called after filter-based batch completes). */
    clearSelection: () => void
    /** Metadata-driven document capabilities. */
    capabilities: DocumentCapabilities | undefined
}

interface UseDocumentBatchActionsReturn<T extends DocumentLike> {
    /** Post selected/targeted documents. */
    handlePostBatch: (docs: T[], explicitIds?: readonly string[]) => Promise<void>
    /** Unpost selected/targeted documents. */
    handleUnpostBatch: (docs: T[], explicitIds?: readonly string[]) => Promise<void>
    /** Set or clear deletion mark on documents. */
    handleToggleDeletionMarkBatch: (docs: T[], mark: boolean, explicitIds?: readonly string[]) => Promise<void>
    /** Whether a batch action is currently in progress. */
    batchBusy: boolean
    /** Build context menu items for DataTable's renderContextMenu. */
    getBatchMenuCounts: (targets: T[]) => {
        postableCount: number
        unpostableCount: number
        markableCount: number
        unmarkeableCount: number
    }
}

// ── Constants ───────────────────────────────────────────────────────────

/**
 * Threshold: if N ≤ this value we do point-update (single list request with `in`),
 * otherwise we call `refresh()` which re-fetches the active list window.
 */
const POINT_UPDATE_THRESHOLD = 20
const REFETCH_CHUNK_SIZE = 100

// ── Hook ────────────────────────────────────────────────────────────────

/**
 * Universal hook for batch document operations (post, unpost, deletion mark).
 *
 * Supports two modes:
 *  1. ID-based: sends explicit IDs (normal multi-select, re-reading off-window
 *     IDs from the server with current permissions before acting)
 *  2. Filter-based: sends current filter (virtual "select all by filter", Gmail-style)
 */
export function useDocumentBatchActions<T extends DocumentLike>(
    options: UseDocumentBatchActionsOptions<T>,
): UseDocumentBatchActionsReturn<T> {
    const {
        api: docApi, replaceItems, refresh, items, windowIdSet,
        selectAllByFilter, excludedIds, currentFilters, search, orderBy, totalCount, showDeleted,
        clearSelection,
        capabilities,
    } = options
    const [batchBusy, setBatchBusy] = useState(false)
    const busyRef = useRef(false)

    const isActionAllowed = useCallback(
        (action: BatchActionType) => allowsDocumentBatchAction(
            capabilities, selectAllByFilter ? "batchActionByFilter" : "batchAction", action,
        ),
        [capabilities, selectAllByFilter],
    )

    // Re-read selected records whose page was evicted from the active window so
    // actions always evaluate current permissions and up-to-date server state.
    const resolveFreshDocuments = useCallback(
        async (docs: T[], explicitIds?: readonly string[]): Promise<T[] | null> => {
            const candidateIds = explicitIds && explicitIds.length > 0
                ? [...new Set(explicitIds)]
                : [...new Set(docs.map((d) => d.id))]
            if (candidateIds.length === 0) return []

            if (candidateIds.length > EXPLICIT_BATCH_LIMIT) {
                toast.error(
                    `За один раз можно обработать не более ${EXPLICIT_BATCH_LIMIT} выбранных записей. Уменьшите выделение или используйте «Выбрать всё по отбору».`,
                )
                return null
            }

            const inWindowById = new Map<string, T>()
            for (const item of items) inWindowById.set(item.id, item)
            const activeSet = windowIdSet ?? inWindowById

            const resolved: T[] = []
            const missingIds: string[] = []
            for (const id of candidateIds) {
                const live = inWindowById.get(id)
                if (live && activeSet.has(id)) {
                    resolved.push(live)
                } else {
                    missingIds.push(id)
                }
            }

            if (missingIds.length === 0) return resolved

            if (!docApi?.list) {
                const fallbackById = new Map(docs.map((d) => [d.id, d]))
                for (const id of missingIds) {
                    const snap = fallbackById.get(id)
                    if (snap) resolved.push(snap)
                }
                return resolved
            }

            // Re-read missing records in bounded chunks with current server permissions.
            for (let offset = 0; offset < missingIds.length; offset += REFETCH_CHUNK_SIZE) {
                const chunk = missingIds.slice(offset, offset + REFETCH_CHUNK_SIZE)
                const res = await docApi.list({
                    limit: chunk.length,
                    filter: [{ field: "id", operator: "in", value: chunk }],
                    includeDeleted: true,
                })
                for (const fresh of res.items ?? []) {
                    resolved.push(fresh)
                }
            }
            return resolved
        },
        [docApi, items, windowIdSet],
    )

    // ── Adaptive refetch ────────────────────────────────────────────────
    const refetchAfterBatch = useCallback(
        async (ids: string[]) => {
            if (ids.length > POINT_UPDATE_THRESHOLD || !docApi?.list) {
                refresh()
            } else {
                try {
                    const res = await docApi.list({
                        limit: ids.length,
                        filter: [{ field: "id", operator: "in", value: ids }],
                        includeDeleted: true,
                    })
                    if (res.items && res.items.length > 0) {
                        replaceItems(res.items)
                    }
                } catch {
                    refresh()
                }
            }
        },
        [docApi, replaceItems, refresh],
    )

    // ── Generic batch executor (ID-based) ───────────────────────────────
    const executeResolvedBatch = useCallback(
        async (
            docs: T[],
            action: BatchActionType,
            filterEligible: (doc: T) => boolean,
            successMsg: (result: BatchActionResponse) => string,
            explicitIds?: readonly string[],
        ) => {
            if (!docApi || busyRef.current || !isActionAllowed(action)) return
            busyRef.current = true
            setBatchBusy(true)

            try {
                const verified = await resolveFreshDocuments(docs, explicitIds)
                if (verified === null) return

                const eligible = verified.filter(filterEligible)
                if (eligible.length === 0) {
                    toast.info("Нет доступных документов, подходящих для этого действия.")
                    return
                }

                const ids = eligible.map((d) => d.id)
                const result = await docApi.batchAction(ids, action)

                await refetchAfterBatch(ids)
                // After a full refresh the marked documents are not in the list any more.
                if (action === "setDeletionMark" && !showDeleted && ids.length > POINT_UPDATE_THRESHOLD) clearSelection()

                if (result.failed > 0) {
                    toast.warning(`${successMsg(result)}, ошибок: ${result.failed}`)
                } else {
                    toast.success(successMsg(result))
                }
            } catch (err) {
                toast.error(
                    err instanceof Error ? err.message : "Действие отклонено. Проверьте права доступа и состояние документа.",
                )
            } finally {
                busyRef.current = false
                setBatchBusy(false)
            }
        },
        [docApi, isActionAllowed, resolveFreshDocuments, refetchAfterBatch, showDeleted, clearSelection],
    )

    // ── Filter-based batch executor with SSE progress ────────
    const executeFilterBatch = useCallback(
        async (
            action: BatchActionType,
            successLabel: string,
        ) => {
            if (!docApi || busyRef.current || !isActionAllowed(action)) return
            const labels = { post: "Провести", unpost: "Отменить проведение", setDeletionMark: "Пометить на удаление", clearDeletionMark: "Снять пометку удаления" }
            const scope = totalCount === null ? "все доступные документы по текущему отбору" : `документы по текущему отбору (${Math.max(0, totalCount - excludedIds.length)})`
            const excluded = excludedIds.length ? ` Исключено документов: ${excludedIds.length}.` : ""
            if (!window.confirm(`${labels[action]} — ${scope}?${excluded}`)) return
            busyRef.current = true
            setBatchBusy(true)

            const abortController = new AbortController()
            const toastId = toast.loading("Подготовка...", {
                cancel: {
                    label: "Отменить",
                    onClick: () => abortController.abort(),
                },
                duration: Infinity,
            })

            try {
                const { fetchSSE } = await import("@/lib/sse-fetch")
                const basePath = docApi._basePath

                await fetchSSE(
                    `${basePath}/batch-action-by-filter`,
                    jsonObjectSnapshot({
                        filter: currentFilters,
                        search, orderBy,
                        action,
                        excludeIds: excludedIds.length > 0 ? excludedIds : undefined,
                        includeDeleted: showDeleted || undefined,
                    }),
                    batchProgressSchema,
                    (event) => {
                        switch (event.type) {
                            case "started":
                                toast.loading(
                                    `${successLabel}: 0 / ${event.total.toLocaleString("ru-RU")}`,
                                    {
                                        id: toastId,
                                        cancel: {
                                            label: "Отменить",
                                            onClick: () => abortController.abort(),
                                        },
                                        duration: Infinity,
                                    },
                                )
                                break
                            case "progress": {
                                const pct = Math.round((event.processed / event.total) * 100)
                                toast.loading(
                                    `${successLabel}: ${event.processed.toLocaleString("ru-RU")} / ${event.total.toLocaleString("ru-RU")} (${pct}%)`,
                                    {
                                        id: toastId,
                                        cancel: {
                                            label: "Отменить",
                                            onClick: () => abortController.abort(),
                                        },
                                        duration: Infinity,
                                    },
                                )
                                break
                            }
                            case "completed":
                                if (event.failed > 0) {
                                    toast.warning(
                                        `${successLabel}: ${event.success.toLocaleString("ru-RU")}, ошибок: ${event.failed.toLocaleString("ru-RU")}`,
                                        { id: toastId },
                                    )
                                } else {
                                    toast.success(
                                        `${successLabel}: ${event.success.toLocaleString("ru-RU")}`,
                                        { id: toastId },
                                    )
                                }
                                break
                            case "cancelled":
                                toast.warning(
                                    `Отменено. ${successLabel}: ${event.success.toLocaleString("ru-RU")} из ${event.total.toLocaleString("ru-RU")}`,
                                    { id: toastId },
                                )
                                break
                        }
                    },
                    abortController.signal,
                )

                refresh()
                clearSelection()
            } catch (err) {
                if (abortController.signal.aborted) {
                    toast.warning("Операция отменена пользователем", { id: toastId })
                } else {
                    toast.error(
                        err instanceof Error ? err.message : "Действие отклонено. Проверьте права доступа и состояние документа.",
                        { id: toastId },
                    )
                }
                refresh()
                clearSelection()
            } finally {
                busyRef.current = false
                setBatchBusy(false)
            }
        },
        [docApi, currentFilters, search, orderBy, totalCount, excludedIds, showDeleted, refresh, clearSelection, isActionAllowed],
    )

    // ── Post batch ──────────────────────────────────────────────────────
    const handlePostBatch = useCallback(
        async (docs: T[], explicitIds?: readonly string[]) => {
            if (selectAllByFilter) {
                await executeFilterBatch("post", "Проведено")
                return
            }
            await executeResolvedBatch(
                docs,
                "post",
                (d) => !d.deletionMark,
                (r) => `Проведено: ${r.success}`,
                explicitIds,
            )
        },
        [executeResolvedBatch, executeFilterBatch, selectAllByFilter],
    )

    // ── Unpost batch ────────────────────────────────────────────────────
    const handleUnpostBatch = useCallback(
        async (docs: T[], explicitIds?: readonly string[]) => {
            if (selectAllByFilter) {
                await executeFilterBatch("unpost", "Отменено проведение")
                return
            }
            await executeResolvedBatch(
                docs,
                "unpost",
                (d) => d.posted,
                (r) => `Отменено проведение: ${r.success}`,
                explicitIds,
            )
        },
        [executeResolvedBatch, executeFilterBatch, selectAllByFilter],
    )

    // ── Deletion mark batch ─────────────────────────────────────────────
    const handleToggleDeletionMarkBatch = useCallback(
        async (docs: T[], mark: boolean, explicitIds?: readonly string[]) => {
            if (selectAllByFilter) {
                const action = mark ? "setDeletionMark" as const : "clearDeletionMark" as const
                await executeFilterBatch(
                    action,
                    mark ? "Помечено на удаление" : "Снято пометок",
                )
                return
            }
            const action = mark ? ("setDeletionMark" as const) : ("clearDeletionMark" as const)
            await executeResolvedBatch(
                docs,
                action,
                (d) => (mark ? !d.deletionMark : d.deletionMark),
                (r) => (mark ? `Помечено на удаление: ${r.success}` : `Снято пометок: ${r.success}`),
                explicitIds,
            )
        },
        [executeResolvedBatch, executeFilterBatch, selectAllByFilter],
    )

    // ── Accurate counts for context menu ────────────────────────────────
    const getBatchMenuCounts = useCallback((targets: T[]) => {
        return {
            postableCount: isActionAllowed("post") ? targets.filter((d) => !d.deletionMark).length : 0,
            unpostableCount: isActionAllowed("unpost") ? targets.filter((d) => d.posted).length : 0,
            markableCount: isActionAllowed("setDeletionMark") ? targets.filter((d) => !d.deletionMark).length : 0,
            unmarkeableCount: isActionAllowed("clearDeletionMark") ? targets.filter((d) => d.deletionMark).length : 0,
        }
    }, [isActionAllowed])

    return {
        handlePostBatch,
        handleUnpostBatch,
        handleToggleDeletionMarkBatch,
        batchBusy,
        getBatchMenuCounts,
    }
}
