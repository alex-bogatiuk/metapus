"use client"

import { useCallback, useEffect, useState } from "react"
import { useFieldMetadataRevision } from "@/stores/useOptionsStore"
import { apiFetch } from "@/lib/api"
import { buildListQS } from "@/lib/api/core"
import type { ListCountResponse } from "@/types/generated/http-contracts"
import type { CursorListParams } from "@/types/common"

// The membership of a list is independent of page, cursor and ordering.
export function useListCount(basePath: string | undefined, query: CursorListParams | null, revision = 0) {
  const url =
    basePath && query
      ? basePath +
        "/count" +
        buildListQS({
          filter: query.filter,
          search: query.search,
          includeDeleted: query.includeDeleted,
        })
      : null
  const metadataRevision = useFieldMetadataRevision()
  const key = JSON.stringify([url, revision, metadataRevision])
  const [state, setState] = useState<{ key: string; total: number | null; pending?: AbortController; message?: string }>()
  if (state && state.key !== key) setState(undefined)
  const current = state?.key === key ? state : undefined
  useEffect(() => {
    const pending = current?.pending
    return () => pending?.abort()
  }, [current?.pending, key])
  const count = useCallback(async () => {
    if (!url || current?.pending) return
    const pending = new AbortController()
    setState({ key, total: null, pending })
    try {
      const result = await apiFetch<ListCountResponse>(url, { signal: pending.signal })
      if (!pending.signal.aborted)
        setState({
          key,
          total: result.totalCount,
          message: result.totalCount === null ? "Точный итог недоступен. Уточните отбор." : undefined,
        })
    } catch {
      if (!pending.signal.aborted) setState({ key, total: null, message: "Не удалось посчитать строки" })
    }
  }, [url, key, current?.pending])
  return {
    totalCount: current?.total ?? null,
    counting: !!current?.pending,
    countError: current?.message,
    count: url ? count : undefined,
  }
}
