"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"

import { api } from "@/lib/api"
import type { DiagnosticsDBProcess, ProcessSnapshotResponse } from "@/types/generated/http-contracts"

/**
 * Reads what runs for the tenant, again every refreshSec seconds when it is
 * not 0 and the page is visible, and cancels a query.
 */
export function useProcessMonitor(refreshSec: number) {
  const [snapshot, setSnapshot] = useState<ProcessSnapshotResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [cancelling, setCancelling] = useState<number | null>(null)
  // Only the last answer asked for is shown: an earlier one may come later.
  const asked = useRef(0)

  const load = useCallback(async () => {
    const request = ++asked.current
    try {
      const result = await api.system.diagnostics.processes()
      if (request !== asked.current) return
      setSnapshot(result)
      setError(null)
    } catch (err) {
      if (request !== asked.current) return
      setError(err instanceof Error ? err.message : "Не удалось получить список процессов")
    }
    setLoading(false)
  }, [])

  const refresh = useCallback(() => {
    setLoading(true)
    return load()
  }, [load])

  useEffect(() => { void load() }, [load])

  useEffect(() => {
    if (refreshSec === 0 || loading) return
    const timer = setInterval(() => { if (!document.hidden) void refresh() }, refreshSec * 1000)
    return () => clearInterval(timer)
  }, [refreshSec, loading, refresh])

  const cancel = useCallback(async ({ pid, queryStart }: DiagnosticsDBProcess) => {
    if (!queryStart) return
    setCancelling(pid)
    try {
      const { cancelled } = await api.system.diagnostics.cancelQuery(pid, { queryStart })
      if (cancelled) toast.success(`Процессу ${pid} отправлен сигнал отмены запроса`)
      else toast.info("Запрос уже завершился, отменять нечего")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Не удалось отменить запрос")
    } finally {
      setCancelling(null)
    }
    await refresh()
  }, [refresh])

  return { snapshot, loading, error, cancelling, refresh, cancel }
}
