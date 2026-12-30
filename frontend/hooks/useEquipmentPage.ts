"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { useRouter, useSearchParams } from "next/navigation"
import { toast } from "sonner"
import { api } from "@/lib/api"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import {
  CheckIdempotencyTracker,
  classifyEquipmentError,
  computeNextPollDelayMs,
  DEFAULT_WORKPLACE_POLL_MS,
  EQUIPMENT_OPTION_KEY,
  isAbortError,
  readSavedWorkplaceId,
  writeSavedWorkplaceId,
  type CheckTargetSignature,
  type ClassifiedEquipmentError,
} from "@/lib/equipment"
import { optionState } from "@/lib/option-access"
import { EQUIPMENT_DIAGNOSE, EQUIPMENT_MANAGE, EQUIPMENT_READ, SYSTEM_ADMIN } from "@/lib/system-permissions"
import { usePermissions } from "@/hooks/use-permissions"
import { useEquipmentPageVisible } from "@/hooks/useEquipmentJob"
import { useAuthStore } from "@/stores/useAuthStore"
import { useOptionAccess } from "@/stores/useOptionsStore"
import type {
  EquipmentDevice,
  EquipmentJob,
  EquipmentWorkplace,
  EquipmentWorkplaceRequest,
  EquipmentWorkplaceUpdate,
} from "@/types/generated/http-contracts"

export interface OrganizationSummary {
  id: string
  code: string
  name: string
}

export interface CheckLaunchOutcome {
  jobId?: string
  error?: ClassifiedEquipmentError
  retainedKey?: boolean
  versionConflict?: boolean
}

export function useEquipmentPage() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const queryWorkplaceId = searchParams.get("workplace")
  const queryJobId = searchParams.get("job")

  const permissions = usePermissions()
  const options = useOptionAccess()
  const cacheScope = useAuthStore((s) => s.cacheScope)
  const tenantId = cacheScope?.tenantId
  const principalId = cacheScope?.principalId

  const canRead = permissions.has(EQUIPMENT_READ)
  const canManage = permissions.has(EQUIPMENT_MANAGE)
  const canDiagnose = canRead && permissions.has(EQUIPMENT_DIAGNOSE)
  const isSystemAdmin = permissions.has(SYSTEM_ADMIN)

  const equipmentOptionState = optionState(EQUIPMENT_OPTION_KEY, options)
  const optionEnabled = equipmentOptionState === "enabled"
  const optionDisabled = equipmentOptionState === "disabled"
  const optionPending = equipmentOptionState === "options-pending"
  const optionError = equipmentOptionState === "options-error"

  const pageVisible = useEquipmentPageVisible("/admin/equipment")

  // Data state
  const [organizations, setOrganizations] = useState<OrganizationSummary[]>([])
  const [orgsError, setOrgsError] = useState<ClassifiedEquipmentError | null>(null)
  const [workplaces, setWorkplaces] = useState<EquipmentWorkplace[]>([])
  const [workplacesLoading, setWorkplacesLoading] = useState(true)
  const [workplacesError, setWorkplacesError] = useState<ClassifiedEquipmentError | null>(null)
  const [selectionNotice, setSelectionNotice] = useState<string | null>(null)
  const [selectedWorkplaceId, setSelectedWorkplaceId] = useState<string | null>(null)

  const [devices, setDevices] = useState<EquipmentDevice[]>([])
  const [devicesLoading, setDevicesLoading] = useState(false)
  const [devicesError, setDevicesError] = useState<ClassifiedEquipmentError | null>(null)

  const [jobs, setJobs] = useState<EquipmentJob[]>([])
  const [jobsCursor, setJobsCursor] = useState<string | null>(null)
  const [jobsLoading, setJobsLoading] = useState(false)
  const [jobsLoadingMore, setJobsLoadingMore] = useState(false)
  const [jobsError, setJobsError] = useState<ClassifiedEquipmentError | null>(null)

  const [openJobId, setOpenJobId] = useState<string | null>(queryJobId)
  const [deviceActionId, setDeviceActionId] = useState<string | null>(null)
  const [revokingAgentId, setRevokingAgentId] = useState<string | null>(null)
  const [checkingDeviceId, setCheckingDeviceId] = useState<string | null>(null)

  // Refs for race-free cancellation, staleness checks, and idempotency
  const workplacesSeqRef = useRef(0)
  const workplacesAbortRef = useRef<AbortController | null>(null)
  const detailSeqRef = useRef(0)
  const detailAbortRef = useRef<AbortController | null>(null)
  const jobsMoreAbortRef = useRef<AbortController | null>(null)
  const pollTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pollErrorsRef = useRef(0)
  const stopPollingRef = useRef(false)
  const selectedIdRef = useRef<string | null>(null)
  const checkTrackerRef = useRef(new CheckIdempotencyTracker())
  const checkInFlightRef = useRef(false)
  const orgsLoadedRef = useRef(false)

  useEffect(() => {
    selectedIdRef.current = selectedWorkplaceId
  }, [selectedWorkplaceId])

  useEffect(() => {
    if (queryJobId) setOpenJobId(queryJobId)
  }, [queryJobId])

  const orgById = useMemo(() => {
    const map = new Map<string, OrganizationSummary>()
    for (const org of organizations) map.set(org.id, org)
    return map
  }, [organizations])

  const selectedWorkplace = useMemo(
    () => workplaces.find((w) => w.id === selectedWorkplaceId) ?? null,
    [workplaces, selectedWorkplaceId],
  )

  const formatOrganization = useCallback((orgId: string): string => {
    const found = orgById.get(orgId)
    if (!found) return `Организация ${orgId.slice(0, 8)}…`
    return found.code ? `${found.name} (${found.code})` : found.name
  }, [orgById])

  const selectWorkplace = useCallback((nextId: string | null, opts?: { clearNotice?: boolean }) => {
    if (opts?.clearNotice !== false) setSelectionNotice(null)
    checkTrackerRef.current.reset()
    detailAbortRef.current?.abort()
    jobsMoreAbortRef.current?.abort()
    detailSeqRef.current++
    selectedIdRef.current = nextId
    setSelectedWorkplaceId(nextId)
    writeSavedWorkplaceId(tenantId, principalId, nextId)
    setDevices([])
    setDevicesError(null)
    setJobs([])
    setJobsCursor(null)
    setJobsError(null)
  }, [tenantId, principalId])

  // Load accessible organizations (filtered by RLS on server)
  const loadOrganizations = useCallback(async () => {
    const generation = getSessionGeneration()
    try {
      const res = await api.organizations.list({ limit: 200 })
      if (!isCurrentSession(generation)) return
      const items: OrganizationSummary[] = res.items
        .filter((o) => !o.deletionMark)
        .map((o) => ({ id: o.id, code: o.code ?? "", name: o.name ?? o.code ?? o.id.slice(0, 8) }))
      setOrganizations(items)
      setOrgsError(null)
      orgsLoadedRef.current = true
    } catch (err) {
      if (isAbortError(err) || !isCurrentSession(generation)) return
      setOrgsError(classifyEquipmentError(err, "Не удалось загрузить список организаций"))
    }
  }, [])

  // Resolve any missing org ID referenced by a visible workplace
  const resolveMissingOrgs = useCallback(async (list: EquipmentWorkplace[]) => {
    if (!orgsLoadedRef.current) return
    const generation = getSessionGeneration()
    const missing = [...new Set(list.map((w) => w.organizationId))].filter((id) => !orgById.has(id))
    if (missing.length === 0) return
    const fetched: OrganizationSummary[] = []
    for (const orgId of missing) {
      try {
        const org = await api.organizations.get(orgId)
        if (!isCurrentSession(generation)) return
        fetched.push({ id: org.id, code: org.code ?? "", name: org.name })
      } catch {
        // ignore — fallback label handles inaccessible/missing org
      }
    }
    if (fetched.length > 0 && isCurrentSession(generation)) {
      setOrganizations((prev) => {
        const map = new Map(prev.map((o) => [o.id, o]))
        for (const item of fetched) map.set(item.id, item)
        return [...map.values()]
      })
    }
  }, [orgById])

  // Load devices + jobs for a specific workplace (race-safe)
  const loadWorkplaceDetails = useCallback(async (workplaceId: string, opts?: { silent?: boolean }) => {
    detailAbortRef.current?.abort()
    jobsMoreAbortRef.current?.abort()
    const controller = new AbortController()
    detailAbortRef.current = controller
    const seq = ++detailSeqRef.current
    const generation = getSessionGeneration()

    if (!opts?.silent) {
      setDevicesLoading(true)
      setJobsLoading(true)
    }

    const [devResult, jobResult] = await Promise.allSettled([
      api.equipment.listDevices(workplaceId, { signal: controller.signal }),
      api.equipment.listJobs(workplaceId, undefined, { signal: controller.signal }),
    ])

    if (detailSeqRef.current !== seq || !isCurrentSession(generation) || selectedIdRef.current !== workplaceId) {
      return
    }

    let lostAccess = false

    if (devResult.status === "fulfilled") {
      setDevices(devResult.value)
      setDevicesError(null)
    } else if (!isAbortError(devResult.reason)) {
      const classified = classifyEquipmentError(devResult.reason, "Не удалось загрузить устройства рабочего места")
      setDevicesError(classified)
      if (classified.kind === "not_found" || classified.kind === "forbidden") {
        setDevices([])
        lostAccess = true
      }
    }

    if (jobResult.status === "fulfilled") {
      setJobs(jobResult.value.items)
      setJobsCursor(jobResult.value.nextCursor ?? null)
      setJobsError(null)
    } else if (!isAbortError(jobResult.reason)) {
      const classified = classifyEquipmentError(jobResult.reason, "Не удалось загрузить историю проверок")
      setJobsError(classified)
      if (classified.kind === "not_found" || classified.kind === "forbidden") {
        setJobs([])
        setJobsCursor(null)
        lostAccess = true
      }
    }

    setDevicesLoading(false)
    setJobsLoading(false)

    // If selected workplace became inaccessible (assignment revoked / disabled), clear selection and re-fetch list.
    if (lostAccess) {
      setSelectionNotice("Выбранное рабочее место больше недоступно (возможно, снято назначение, изменены права или место отключено).")
      selectWorkplace(null, { clearNotice: false })
    }
  }, [selectWorkplace])

  // Load workplaces list and validate saved preference
  const loadWorkplaces = useCallback(async (opts?: { silent?: boolean; preferId?: string | null }): Promise<{ list: EquipmentWorkplace[] | null; err?: Error }> => {
    if (!canRead) return { list: null }
    workplacesAbortRef.current?.abort()
    const controller = new AbortController()
    workplacesAbortRef.current = controller
    const seq = ++workplacesSeqRef.current
    const generation = getSessionGeneration()

    if (!opts?.silent) setWorkplacesLoading(true)

    try {
      const list = await api.equipment.listWorkplaces({ signal: controller.signal })
      if (workplacesSeqRef.current !== seq || !isCurrentSession(generation)) {
        return { list: null }
      }
      pollErrorsRef.current = 0
      setWorkplaces(list)
      setWorkplacesError(null)
      void resolveMissingOrgs(list)

      const currentId = selectedIdRef.current
      const preferred = opts?.preferId ?? currentId ?? queryWorkplaceId ?? readSavedWorkplaceId(tenantId, principalId)

      if (preferred && list.some((w) => w.id === preferred)) {
        if (currentId !== preferred) {
          selectedIdRef.current = preferred
          setSelectedWorkplaceId(preferred)
          writeSavedWorkplaceId(tenantId, principalId, preferred)
        }
      } else {
        if (currentId && !list.some((w) => w.id === currentId)) {
          setSelectionNotice("Ранее выбранное рабочее место больше недоступно — выбор сброшен.")
        }
        const fallbackId = list.length === 1 ? list[0].id : null
        selectedIdRef.current = fallbackId
        setSelectedWorkplaceId(fallbackId)
        writeSavedWorkplaceId(tenantId, principalId, fallbackId)
        if (!fallbackId) {
          setDevices([])
          setDevicesError(null)
          setJobs([])
          setJobsCursor(null)
          setJobsError(null)
        }
      }
      return { list }
    } catch (err) {
      if (isAbortError(err) || workplacesSeqRef.current !== seq || !isCurrentSession(generation)) {
        return { list: null }
      }
      const classified = classifyEquipmentError(err, "Не удалось загрузить рабочие места")
      setWorkplacesError(classified)
      if (classified.kind === "unauthorized" || classified.kind === "forbidden") {
        stopPollingRef.current = true
        setWorkplaces([])
        selectWorkplace(null, { clearNotice: false })
      } else {
        pollErrorsRef.current += 1
      }
      return { list: null, err: err instanceof Error ? err : undefined }
    } finally {
      if (workplacesSeqRef.current === seq && isCurrentSession(generation)) {
        setWorkplacesLoading(false)
      }
    }
  }, [canRead, queryWorkplaceId, tenantId, principalId, resolveMissingOrgs, selectWorkplace])

  // Initial load & reset on identity/tenant change
  useEffect(() => {
    orgsLoadedRef.current = false
    stopPollingRef.current = false
    pollErrorsRef.current = 0
    checkTrackerRef.current.reset()
    setWorkplaces([])
    setSelectedWorkplaceId(null)
    selectedIdRef.current = null
    setDevices([])
    setJobs([])
    setJobsCursor(null)
    setSelectionNotice(null)
    setWorkplacesError(null)
    setDevicesError(null)
    setJobsError(null)
    setOpenJobId(queryJobId)

    if (!canRead || permissions.loading) return
    void loadOrganizations()
    void loadWorkplaces()

    return () => {
      workplacesAbortRef.current?.abort()
      detailAbortRef.current?.abort()
      jobsMoreAbortRef.current?.abort()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tenantId, principalId, canRead, permissions.loading])

  // Load details when selectedWorkplaceId changes
  useEffect(() => {
    if (!selectedWorkplaceId || !canRead) {
      detailAbortRef.current?.abort()
      return
    }
    void loadWorkplaceDetails(selectedWorkplaceId)
    return () => {
      detailAbortRef.current?.abort()
      jobsMoreAbortRef.current?.abort()
    }
  }, [selectedWorkplaceId, canRead, loadWorkplaceDetails])

  const wasPageVisibleRef = useRef(pageVisible)

  // Periodic background refresh ONLY while page & tab are visible
  useEffect(() => {
    const returnedToVisible = pageVisible && !wasPageVisibleRef.current
    wasPageVisibleRef.current = pageVisible

    if (pollTimerRef.current !== null) {
      clearTimeout(pollTimerRef.current)
      pollTimerRef.current = null
    }
    if (!pageVisible || !canRead || permissions.loading || stopPollingRef.current) {
      return
    }

    let cancelled = false

    const refreshCurrent = async () => {
      if (cancelled || stopPollingRef.current) return undefined
      const { list, err } = await loadWorkplaces({ silent: true })
      if (cancelled || stopPollingRef.current) return err
      const activeId = selectedIdRef.current
      if (list && activeId && list.some((w) => w.id === activeId)) {
        await loadWorkplaceDetails(activeId, { silent: true })
      }
      return err
    }

    const schedule = (delay: number) => {
      if (cancelled || stopPollingRef.current) return
      pollTimerRef.current = setTimeout(async () => {
        const err = await refreshCurrent()
        if (cancelled || stopPollingRef.current) return
        const nextDelay = computeNextPollDelayMs(DEFAULT_WORKPLACE_POLL_MS, pollErrorsRef.current, err)
        schedule(nextDelay)
      }, delay)
    }

    if (returnedToVisible) {
      void refreshCurrent()
    }
    schedule(DEFAULT_WORKPLACE_POLL_MS)

    const onOnline = () => {
      if (document.visibilityState === "visible" && !cancelled && !stopPollingRef.current) {
        void refreshCurrent()
      }
    }
    window.addEventListener("online", onOnline)

    return () => {
      cancelled = true
      window.removeEventListener("online", onOnline)
      if (pollTimerRef.current !== null) {
        clearTimeout(pollTimerRef.current)
        pollTimerRef.current = null
      }
    }
  }, [pageVisible, canRead, permissions.loading, loadWorkplaces, loadWorkplaceDetails])

  // Manual full refresh
  const refreshAll = useCallback(async () => {
    stopPollingRef.current = false
    pollErrorsRef.current = 0
    if (!orgsLoadedRef.current) void loadOrganizations()
    const { list } = await loadWorkplaces()
    const activeId = selectedIdRef.current
    if (list && activeId && list.some((w) => w.id === activeId)) {
      await loadWorkplaceDetails(activeId)
    }
  }, [loadOrganizations, loadWorkplaces, loadWorkplaceDetails])

  // Load next page of jobs (after=nextCursor)
  const loadMoreJobs = useCallback(async () => {
    const activeId = selectedIdRef.current
    if (!activeId || !jobsCursor || jobsLoadingMore) return
    jobsMoreAbortRef.current?.abort()
    const controller = new AbortController()
    jobsMoreAbortRef.current = controller
    const generation = getSessionGeneration()
    setJobsLoadingMore(true)
    try {
      const page = await api.equipment.listJobs(activeId, jobsCursor, { signal: controller.signal })
      if (!isCurrentSession(generation) || selectedIdRef.current !== activeId) return
      setJobs((prev) => {
        const seen = new Set(prev.map((j) => j.id))
        const added = page.items.filter((j) => !seen.has(j.id))
        return [...prev, ...added]
      })
      setJobsCursor(page.nextCursor ?? null)
    } catch (err) {
      if (isAbortError(err) || !isCurrentSession(generation)) return
      toast.error(classifyEquipmentError(err, "Не удалось догрузить историю").message)
    } finally {
      if (isCurrentSession(generation)) setJobsLoadingMore(false)
    }
  }, [jobsCursor, jobsLoadingMore])

  // Workplace CRUD
  const createWorkplace = useCallback(async (payload: EquipmentWorkplaceRequest): Promise<EquipmentWorkplace> => {
    const created = await api.equipment.createWorkplace(payload)
    await loadWorkplaces({ preferId: created.id })
    await loadWorkplaceDetails(created.id)
    toast.success(`Рабочее место «${created.name}» создано`)
    return created
  }, [loadWorkplaces, loadWorkplaceDetails])

  const updateWorkplace = useCallback(async (id: string, payload: EquipmentWorkplaceUpdate): Promise<EquipmentWorkplace> => {
    const updated = await api.equipment.updateWorkplace(id, payload)
    await loadWorkplaces({ preferId: updated.id })
    await loadWorkplaceDetails(updated.id)
    toast.success(`Рабочее место «${updated.name}» сохранено`)
    return updated
  }, [loadWorkplaces, loadWorkplaceDetails])

  const reloadSingleWorkplace = useCallback(async (id: string): Promise<EquipmentWorkplace | null> => {
    try {
      const fresh = await api.equipment.getWorkplace(id)
      setWorkplaces((prev) => prev.map((w) => (w.id === fresh.id ? fresh : w)))
      return fresh
    } catch {
      await loadWorkplaces()
      return null
    }
  }, [loadWorkplaces])

  // Revoke active installation (requires step-up equipment.revoke; works even when option is disabled)
  const revokeInstallation = useCallback(async (agentId: string): Promise<boolean> => {
    const generation = getSessionGeneration()
    setRevokingAgentId(agentId)
    try {
      await api.equipment.revokeAgent(agentId)
      if (!isCurrentSession(generation)) return false
      toast.success("Установка агента отозвана")
      await refreshAll()
      return true
    } catch (err) {
      if (!isCurrentSession(generation)) return false
      const classified = classifyEquipmentError(err, "Не удалось отозвать установку")
      toast.error(classified.message, { description: classified.hint })
      if (classified.kind === "conflict") await refreshAll()
      return false
    } finally {
      if (isCurrentSession(generation)) setRevokingAgentId(null)
    }
  }, [refreshAll])

  // Device approve / disable
  const decideDevice = useCallback(async (device: EquipmentDevice, approve: boolean): Promise<boolean> => {
    const workplaceId = selectedIdRef.current
    if (!workplaceId) return false
    const generation = getSessionGeneration()
    setDeviceActionId(device.id)
    try {
      const body = { workplaceId, version: device.version }
      if (approve) await api.equipment.approveDevice(device.id, body)
      else await api.equipment.disableDevice(device.id, body)
      if (!isCurrentSession(generation)) return false
      toast.success(approve ? "Устройство подтверждено" : "Устройство отключено")
      await loadWorkplaceDetails(workplaceId)
      return true
    } catch (err) {
      if (!isCurrentSession(generation)) return false
      const classified = classifyEquipmentError(
        err,
        approve ? "Не удалось подтвердить устройство" : "Не удалось отключить устройство",
      )
      toast.error(classified.message, { description: classified.hint })
      await loadWorkplaces({ silent: true })
      if (selectedIdRef.current === workplaceId) await loadWorkplaceDetails(workplaceId)
      return false
    } finally {
      if (isCurrentSession(generation)) setDeviceActionId(null)
    }
  }, [loadWorkplaces, loadWorkplaceDetails])

  // Launch device.status@1 check with strict Idempotency-Key management
  const launchDeviceCheck = useCallback(async (
    workplace: EquipmentWorkplace,
    device: EquipmentDevice,
  ): Promise<CheckLaunchOutcome> => {
    if (checkInFlightRef.current) return {}
    checkInFlightRef.current = true
    setCheckingDeviceId(device.id)
    const generation = getSessionGeneration()

    const signature: CheckTargetSignature = {
      workplaceId: workplace.id,
      deviceId: device.id,
      bindingVersion: workplace.version,
      settingsVersion: device.version,
    }
    const key = checkTrackerRef.current.acquire(signature)

    try {
      const accepted = await api.equipment.checkDevice(
        device.id,
        {
          workplaceId: workplace.id,
          bindingVersion: workplace.version,
          settingsVersion: device.version,
        },
        key,
      )
      if (!isCurrentSession(generation)) return {}
      checkTrackerRef.current.onAccepted()
      setOpenJobId(accepted.jobId)
      void loadWorkplaceDetails(workplace.id, { silent: true })
      return { jobId: accepted.jobId }
    } catch (err) {
      if (!isCurrentSession(generation)) return {}
      const { retained, versionConflict } = checkTrackerRef.current.onError(err)
      const classified = classifyEquipmentError(err, "Не удалось запустить проверку устройства")
      if (versionConflict && classified.kind !== "dispatch_disabled") {
        // Refresh latest versions and ask operator to re-confirm target
        await loadWorkplaces({ silent: true })
        if (selectedIdRef.current === workplace.id) {
          await loadWorkplaceDetails(workplace.id, { silent: true })
        }
      }
      return {
        error: classified,
        retainedKey: retained,
        versionConflict: versionConflict && classified.kind !== "dispatch_disabled",
      }
    } finally {
      checkInFlightRef.current = false
      if (isCurrentSession(generation)) setCheckingDeviceId(null)
    }
  }, [loadWorkplaces, loadWorkplaceDetails])

  const hasPendingCheckFor = useCallback((workplace: EquipmentWorkplace, device: EquipmentDevice): boolean => {
    return checkTrackerRef.current.hasPendingFor({
      workplaceId: workplace.id,
      deviceId: device.id,
      bindingVersion: workplace.version,
      settingsVersion: device.version,
    })
  }, [])

  const resetPendingCheckKey = useCallback(() => {
    checkTrackerRef.current.reset()
  }, [])

  // Sync a single job update from the Job Card into the visible history list
  const syncJobInList = useCallback((updated: EquipmentJob) => {
    if (updated.workplaceId !== selectedIdRef.current) return
    setJobs((prev) => {
      const idx = prev.findIndex((j) => j.id === updated.id)
      if (idx === -1) return [updated, ...prev]
      const next = prev.slice()
      next[idx] = updated
      return next
    })
  }, [])

  const handleOpenJob = useCallback((jobId: string | null) => {
    setOpenJobId(jobId)
    if (!jobId && queryJobId) {
      const params = new URLSearchParams(searchParams.toString())
      params.delete("job")
      const qs = params.toString()
      router.replace(qs ? `/admin/equipment?${qs}` : "/admin/equipment")
    }
  }, [queryJobId, router, searchParams])

  return {
    tenantId: tenantId ?? "",
    principalId: principalId ?? "",
    permissionsLoading: permissions.loading,
    canRead,
    canManage,
    canDiagnose,
    isSystemAdmin,
    optionEnabled,
    optionDisabled,
    optionPending,
    optionError,
    pageVisible,
    organizations,
    orgsError,
    formatOrganization,
    workplaces,
    workplacesLoading,
    workplacesError,
    selectionNotice,
    selectedWorkplaceId,
    selectedWorkplace,
    selectWorkplace,
    devices,
    devicesLoading,
    devicesError,
    jobs,
    jobsCursor,
    jobsLoading,
    jobsLoadingMore,
    jobsError,
    openJobId,
    setOpenJobId: handleOpenJob,
    deviceActionId,
    revokingAgentId,
    checkingDeviceId,
    refreshAll,
    loadWorkplaces,
    loadWorkplaceDetails,
    loadMoreJobs,
    createWorkplace,
    updateWorkplace,
    reloadSingleWorkplace,
    revokeInstallation,
    decideDevice,
    launchDeviceCheck,
    hasPendingCheckFor,
    resetPendingCheckKey,
    syncJobInList,
  }
}
