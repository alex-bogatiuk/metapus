"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { usePathname } from "next/navigation"
import { api } from "@/lib/api"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import {
  classifyEquipmentError,
  computeNextPollDelayMs,
  DEFAULT_JOB_POLL_MS,
  isAbortError,
  isActiveJobStatus,
  isTerminalJobStatus,
  resolvePostCancelTerminalNotice,
  type ClassifiedEquipmentError,
} from "@/lib/equipment"
import { useAuthStore } from "@/stores/useAuthStore"
import { useTabsStore } from "@/stores/useTabsStore"
import { useWebSocketStore } from "@/stores/useWebSocketStore"
import type { EquipmentJob } from "@/types/generated/http-contracts"

/**
 * True only while the browser document is visible, the user is authenticated,
 * and the route's internal Metapus tab is currently active (if tabs are hydrated).
 */
export function useEquipmentPageVisible(routePrefix: string): boolean {
  const pathname = usePathname()
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated)
  const activeTabId = useTabsStore((s) => s.activeTabId)
  const hydrated = useTabsStore((s) => s._hasHydrated)
  const [docVisible, setDocVisible] = useState<boolean>(() =>
    typeof document === "undefined" ? true : document.visibilityState === "visible",
  )

  useEffect(() => {
    if (typeof document === "undefined") return
    const sync = () => setDocVisible(document.visibilityState === "visible")
    document.addEventListener("visibilitychange", sync)
    return () => document.removeEventListener("visibilitychange", sync)
  }, [])

  const routeActive = pathname === routePrefix || pathname.startsWith(`${routePrefix}/`)
  const tabActive = !hydrated || !activeTabId || activeTabId === routePrefix || activeTabId.startsWith(`${routePrefix}/`) || activeTabId.startsWith(`${routePrefix}?`)
  return isAuthenticated && docVisible && routeActive && tabActive
}

export interface UseEquipmentJobOptions {
  enabled?: boolean
  routePrefix?: string
  onTerminal?: (job: EquipmentJob) => void
  onUpdated?: (job: EquipmentJob) => void
}

export interface UseEquipmentJobResult {
  job: EquipmentJob | null
  loading: boolean
  refreshing: boolean
  polling: boolean
  error: ClassifiedEquipmentError | null
  cancelling: boolean
  cancelNotice: string | null
  refresh: () => Promise<EquipmentJob | null>
  cancel: () => Promise<void>
}

export function useEquipmentJob(jobId: string | null, opts?: UseEquipmentJobOptions): UseEquipmentJobResult {
  const enabled = opts?.enabled ?? true
  const routePrefix = opts?.routePrefix ?? "/admin/equipment"
  const pageVisible = useEquipmentPageVisible(routePrefix)
  const lastWsMessage = useWebSocketStore((s) => s.lastMessage)

  const [job, setJob] = useState<EquipmentJob | null>(null)
  const [loading, setLoading] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  const [error, setError] = useState<ClassifiedEquipmentError | null>(null)
  const [cancelling, setCancelling] = useState(false)
  const [cancelNotice, setCancelNotice] = useState<string | null>(null)

  const onTerminalRef = useRef(opts?.onTerminal)
  const onUpdatedRef = useRef(opts?.onUpdated)
  useEffect(() => {
    onTerminalRef.current = opts?.onTerminal
    onUpdatedRef.current = opts?.onUpdated
  }, [opts?.onTerminal, opts?.onUpdated])

  const requestSeqRef = useRef(0)
  const abortRef = useRef<AbortController | null>(null)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const consecutiveErrorsRef = useRef(0)
  const terminalNotifiedRef = useRef<string | null>(null)
  const jobRef = useRef<EquipmentJob | null>(null)
  const stopPollingRef = useRef(false)
  const cancelSubmittedRef = useRef(false)

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      clearTimeout(timerRef.current)
      timerRef.current = null
    }
  }, [])

  const abortInFlight = useCallback(() => {
    if (abortRef.current) {
      abortRef.current.abort()
      abortRef.current = null
    }
  }, [])

  // Reset state whenever jobId changes
  useEffect(() => {
    clearTimer()
    abortInFlight()
    requestSeqRef.current++
    consecutiveErrorsRef.current = 0
    terminalNotifiedRef.current = null
    stopPollingRef.current = false
    cancelSubmittedRef.current = false
    jobRef.current = null
    setJob(null)
    setError(null)
    setCancelNotice(null)
    setCancelling(false)
    setLoading(Boolean(jobId && enabled))
    setRefreshing(false)
  }, [jobId, enabled, clearTimer, abortInFlight])

  const fetchJob = useCallback(async (isInitial: boolean): Promise<{ data: EquipmentJob | null; err?: Error }> => {
    if (!jobId || !enabled) return { data: null }
    abortInFlight()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    const generation = getSessionGeneration()

    if (isInitial) setLoading(true)
    else setRefreshing(true)

    try {
      const data = await api.equipment.getJob(jobId, { signal: controller.signal })
      if (requestSeqRef.current !== seq || !isCurrentSession(generation)) {
        return { data: null }
      }
      consecutiveErrorsRef.current = 0
      jobRef.current = data
      setJob(data)
      setError(null)
      onUpdatedRef.current?.(data)

      if (isTerminalJobStatus(data.status)) {
        stopPollingRef.current = true
        if (cancelSubmittedRef.current) {
          cancelSubmittedRef.current = false
          setCancelNotice(resolvePostCancelTerminalNotice(data.status))
        }
        if (terminalNotifiedRef.current !== data.id) {
          terminalNotifiedRef.current = data.id
          onTerminalRef.current?.(data)
        }
      }
      return { data }
    } catch (err) {
      if (isAbortError(err) || requestSeqRef.current !== seq || !isCurrentSession(generation)) {
        return { data: null }
      }
      const classified = classifyEquipmentError(err, "Не удалось загрузить состояние задания")
      setError(classified)
      if (classified.kind === "unauthorized" || classified.kind === "forbidden" || classified.kind === "not_found") {
        stopPollingRef.current = true
        if (classified.kind === "forbidden" || classified.kind === "not_found") {
          jobRef.current = null
          setJob(null)
        }
      } else {
        consecutiveErrorsRef.current += 1
      }
      return { data: null, err: err instanceof Error ? err : undefined }
    } finally {
      if (requestSeqRef.current === seq && isCurrentSession(generation)) {
        setLoading(false)
        setRefreshing(false)
      }
    }
  }, [jobId, enabled, abortInFlight])

  // Visibility-aware polling loop: stops automatically on terminal status, hidden tab, or access loss.
  useEffect(() => {
    clearTimer()
    if (!jobId || !enabled || !pageVisible) {
      abortInFlight()
      return
    }
    if (stopPollingRef.current && jobRef.current && isTerminalJobStatus(jobRef.current.status)) {
      return
    }

    let cancelled = false

    const step = async (initial: boolean) => {
      if (cancelled) return
      const { data, err } = await fetchJob(initial)
      if (cancelled || stopPollingRef.current) return
      if (data && isTerminalJobStatus(data.status)) return

      const delay = computeNextPollDelayMs(DEFAULT_JOB_POLL_MS, consecutiveErrorsRef.current, err)
      clearTimer()
      timerRef.current = setTimeout(() => {
        void step(false)
      }, delay)
    }

    void step(jobRef.current === null)

    return () => {
      cancelled = true
      clearTimer()
      abortInFlight()
    }
  }, [jobId, enabled, pageVisible, fetchJob, clearTimer, abortInFlight])

  // Optional WS wakeup: if a notification arrives while active & non-terminal, refresh sooner.
  useEffect(() => {
    if (!lastWsMessage || !jobId || !enabled || !pageVisible) return
    if (jobRef.current && isTerminalJobStatus(jobRef.current.status)) return
    if (lastWsMessage.type === "equipment.job.finished" || lastWsMessage.type === "notification") {
      clearTimer()
      void fetchJob(false)
    }
  }, [lastWsMessage, jobId, enabled, pageVisible, clearTimer, fetchJob])

  const refresh = useCallback(async () => {
    stopPollingRef.current = false
    consecutiveErrorsRef.current = 0
    clearTimer()
    const { data } = await fetchJob(jobRef.current === null)
    return data
  }, [clearTimer, fetchJob])

  const cancel = useCallback(async () => {
    const current = jobRef.current
    if (!current || !isActiveJobStatus(current.status) || current.cancelRequested || cancelling) return
    const generation = getSessionGeneration()
    setCancelling(true)
    setCancelNotice(null)
    try {
      cancelSubmittedRef.current = true
      await api.equipment.cancelJob(current.id, { version: current.version })
      if (!isCurrentSession(generation)) return
      const updated = await refresh()
      if (!isCurrentSession(generation)) return
      if (updated && isTerminalJobStatus(updated.status)) {
        cancelSubmittedRef.current = false
        setCancelNotice(resolvePostCancelTerminalNotice(updated.status))
      } else if (updated?.status === "running" && updated.cancelRequested) {
        // The JobCard renders the dedicated "Запрошена отмена" alert while status === "running".
        setCancelNotice(null)
      }
    } catch (err) {
      cancelSubmittedRef.current = false
      if (!isCurrentSession(generation)) return
      const classified = classifyEquipmentError(err, "Не удалось отменить задание")
      if (classified.kind === "conflict") {
        const updated = await refresh()
        if (!isCurrentSession(generation)) return
        if (updated && isTerminalJobStatus(updated.status)) {
          setCancelNotice("Задание уже завершилось на сервере — показан подтверждённый результат.")
        } else {
          setCancelNotice("Состояние задания изменилось — данные обновлены.")
        }
      } else {
        setError(classified)
      }
    } finally {
      if (isCurrentSession(generation)) setCancelling(false)
    }
  }, [cancelling, refresh])

  const polling = Boolean(
    jobId && enabled && pageVisible && !stopPollingRef.current && (!job || isActiveJobStatus(job.status)),
  )

  return {
    job,
    loading,
    refreshing,
    polling,
    error,
    cancelling,
    cancelNotice,
    refresh,
    cancel,
  }
}
