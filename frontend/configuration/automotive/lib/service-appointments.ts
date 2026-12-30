import { useCallback, useEffect, useMemo, useState } from "react"
import { z } from "zod"
import {
  BOOKING_STATUS_LABELS,
  COMMON_TIME_ZONES,
  formatDateTimeInZone,
  formatTimeInZone,
  isoToLocalInput,
  localInputToIso,
  resourceAvailabilitySchema,
  todayDateString,
  windowSchema,
  type BookingSlot,
  type ScheduleWindow,
} from "@/configuration/trade/lib/resource-schedule"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"
import type {
  CalendarEvent,
  CalendarLegendItem,
  CalendarResource,
  CalendarStatusCategory,
  CalendarTone,
} from "@/lib/resource-calendar"

export const SERVICE_APPOINTMENTS_KEY = "service_appointments"

export {
  BOOKING_STATUS_LABELS,
  COMMON_TIME_ZONES,
  formatDateTimeInZone,
  formatTimeInZone,
  isoToLocalInput,
  localInputToIso,
  todayDateString,
}

const dayResourceSchema = z.object({
  resource: resourceAvailabilitySchema,
  departmentId: z.string().optional(),
  workshopId: z.string().optional(),
  workshop: z.string().optional(),
  serviceBayId: z.string().optional(),
  serviceBay: z.string().optional(),
  workMinutes: z.number(),
  busyMinutes: z.number(),
})

const visitLineSchema = z.object({
  lineId: z.string(),
  resourceId: z.string(),
  resource: z.string().optional(),
  startsAt: z.string(),
  endsAt: z.string(),
})

const visitViewSchema = z.object({
  planned: z.boolean(),
  mechanics: z.number(),
  equipment: z.number(),
  equipmentSkillId: z.string().optional(),
  specializationId: z.string().optional(),
  organizationId: z.string().optional(),
  bookingId: z.string(),
  number: z.string(),
  version: z.number(),
  posted: z.boolean(),
  status: z.string(),
  startsAt: z.string(),
  endsAt: z.string(),
  subject: z.string().optional(),
  cancelReason: z.string().optional(),
  clientName: z.string().optional(),
  phone: z.string().optional(),
  model: z.string().optional(),
  vehicleId: z.string().optional(),
  vehicle: z.string().optional(),
  plate: z.string().optional(),
  customerId: z.string().optional(),
  customer: z.string().optional(),
  repairRequestId: z.string().optional(),
  repairRequest: z.string().optional(),
  workOrderId: z.string().optional(),
  workOrder: z.string().optional(),
  advisorId: z.string().optional(),
  advisor: z.string().optional(),
  lines: z.array(visitLineSchema),
  normSource: z.string().optional(),
  normMinutes: z.number(),
  bookedMinutes: z.number(),
  fittedMinutes: z.number(),
  normDiffers: z.boolean(),
})

const expressOrderViewSchema = z.object({
  workOrderId: z.string(),
  number: z.string(),
  version: z.number(),
  date: z.string(),
  status: z.string(),
  organizationId: z.string().optional(),
  customerId: z.string().optional(),
  customer: z.string().optional(),
  vehicleId: z.string().optional(),
  vehicle: z.string().optional(),
  plate: z.string().optional(),
  advisorId: z.string().optional(),
  advisor: z.string().optional(),
  departmentId: z.string().optional(),
  workshopId: z.string().optional(),
  workshop: z.string().optional(),
  serviceBayId: z.string().optional(),
  serviceBay: z.string().optional(),
  promisedAt: z.string().optional(),
  normMinutes: z.number(),
})

export const serviceDaySchema = z.object({
  date: z.string(),
  from: z.string(),
  to: z.string(),
  timeZone: z.string(),
  resources: z.array(dayResourceSchema),
  commonFreeWindows: z.array(windowSchema),
  visits: z.array(visitViewSchema),
  expressOrders: z.array(expressOrderViewSchema).default([]),
  hidden: z.number(),
})

export const visitDraftSchema = z.object({
  organizationId: z.string().optional(),
  customerId: z.string().optional(),
  repairRequestId: z.string().optional(),
  repairRequest: z.string().optional(),
  workOrderId: z.string().optional(),
  workOrder: z.string().optional(),
  clientName: z.string().optional(),
  phone: z.string().optional(),
  model: z.string().optional(),
  vehicleId: z.string().optional(),
  vehicleModelId: z.string().optional(),
  advisorId: z.string().optional(),
  departmentId: z.string().optional(),
  workshopId: z.string().optional(),
  subject: z.string().optional(),
  normMinutes: z.number(),
  fittedMinutes: z.number(),
  booked: z.string().optional(),
})

export const visitResultSchema = z.object({
  bookingId: z.string(),
  number: z.string(),
  version: z.number(),
  status: z.string(),
  startsAt: z.string(),
  endsAt: z.string(),
  repairRequestId: z.string().optional(),
  workOrderId: z.string().optional(),
})

export type ServiceDayView = z.infer<typeof serviceDaySchema>
export type ServiceDayResource = z.infer<typeof dayResourceSchema>
export type ServiceVisit = z.infer<typeof visitViewSchema>
export type ExpressWorkOrder = z.infer<typeof expressOrderViewSchema>
export type ServiceVisitDraft = z.infer<typeof visitDraftSchema>
export type ServiceVisitResult = z.infer<typeof visitResultSchema>

export const SERVICE_VISIT_LEGEND: readonly CalendarLegendItem[] = [
  { id: "visit-confirmed", label: "Записан", swatch: "info" },
  { id: "visit-in-progress", label: "В приёмке / в работе", swatch: "warning" },
  { id: "visit-completed", label: "Завершена", swatch: "success" },
]

export function formatMinutes(minutes: number): string {
  if (minutes <= 0) return "0 мин"
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (h === 0) return `${m} мин`
  if (m === 0) return `${h} ч`
  return `${h} ч ${m} мин`
}

export function formatLoadPercent(busyMinutes: number, workMinutes: number): string {
  if (workMinutes <= 0) return "Выходной"
  const pct = Math.min(100, Math.round((busyMinutes / workMinutes) * 100))
  return `Загрузка ${pct}% (${formatMinutes(busyMinutes)} / ${formatMinutes(workMinutes)})`
}

export function addMinutesIso(iso: string, minutes: number): string {
  const ms = Date.parse(iso)
  if (Number.isNaN(ms)) return iso
  return new Date(ms + minutes * 60_000).toISOString()
}

export function shiftDate(dateStr: string, deltaDays: number): string {
  const d = new Date(`${dateStr}T00:00:00Z`)
  if (Number.isNaN(d.getTime())) return dateStr
  d.setUTCDate(d.getUTCDate() + deltaDays)
  return d.toISOString().slice(0, 10)
}

export interface ServiceDayQuery {
  date: string
  timeZone: string
  departmentId?: string
  workshopId?: string
}

export async function previewServiceDay(query: ServiceDayQuery): Promise<ServiceDayView> {
  const params: JsonObject = {
    date: query.date,
    timeZone: query.timeZone,
  }
  if (query.departmentId) params.departmentId = query.departmentId
  if (query.workshopId) params.workshopId = query.workshopId
  const res = await processingsApi.preview(SERVICE_APPOINTMENTS_KEY, "day", params)
  return serviceDaySchema.parse(res.data)
}

export async function prefillServiceVisit(input: {
  repairRequestId?: string
  workOrderId?: string
}): Promise<ServiceVisitDraft> {
  const params: JsonObject = {}
  if (input.repairRequestId) params.repairRequestId = input.repairRequestId
  if (input.workOrderId) params.workOrderId = input.workOrderId
  const res = await processingsApi.preview(SERVICE_APPOINTMENTS_KEY, "prefill", params)
  return visitDraftSchema.parse(res.data)
}

export interface BookServiceVisitInput {
  resourceIds: string[]
  startsAt: string
  endsAt: string
  timeZone: string
  repairRequestId?: string
  workOrderId?: string
  organizationId?: string
  customerId?: string
  clientName?: string
  phone?: string
  model?: string
  vehicleId?: string
  vehicleModelId?: string
  advisorId?: string
  subject?: string
}

export async function bookServiceVisit(input: BookServiceVisitInput): Promise<ServiceVisitResult> {
  const params: JsonObject = {
    resources: input.resourceIds.map(resourceId => ({ resourceId })),
    startsAt: input.startsAt,
    endsAt: input.endsAt,
    timeZone: input.timeZone,
  }
  if (input.repairRequestId) params.repairRequestId = input.repairRequestId
  if (input.workOrderId) params.workOrderId = input.workOrderId
  if (input.organizationId) params.organizationId = input.organizationId
  if (input.customerId) params.customerId = input.customerId
  if (input.clientName?.trim()) params.clientName = input.clientName.trim()
  if (input.phone?.trim()) params.phone = input.phone.trim()
  if (input.model?.trim()) params.model = input.model.trim()
  if (input.vehicleId) params.vehicleId = input.vehicleId
  if (input.vehicleModelId) params.vehicleModelId = input.vehicleModelId
  if (input.advisorId) params.advisorId = input.advisorId
  if (input.subject?.trim()) params.subject = input.subject.trim()
  const res = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "book", params)
  return visitResultSchema.parse(res.result?.data)
}

export async function rescheduleServiceVisit(input: {
  bookingId: string
  version: number
  startsAt?: string
  endsAt?: string
  lineId?: string
  targetResourceId?: string
}): Promise<ServiceVisitResult> {
  const params: JsonObject = {
    bookingId: input.bookingId,
    version: input.version,
  }
  if (input.startsAt) params.startsAt = input.startsAt
  if (input.endsAt) params.endsAt = input.endsAt
  if (input.lineId) params.lineId = input.lineId
  if (input.targetResourceId) params.targetResourceId = input.targetResourceId
  const res = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "reschedule", params)
  return visitResultSchema.parse(res.result?.data)
}

export async function fitServiceVisitNorm(input: {
  bookingId: string
  version: number
}): Promise<ServiceVisitResult> {
  const res = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "fit_norm", {
    bookingId: input.bookingId,
    version: input.version,
  })
  return visitResultSchema.parse(res.result?.data)
}

export async function cancelServiceVisit(input: {
  bookingId: string
  version: number
  reason: string
}): Promise<ServiceVisitResult> {
  const res = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "cancel", {
    bookingId: input.bookingId,
    version: input.version,
    reason: input.reason.trim(),
  })
  return visitResultSchema.parse(res.result?.data)
}

export async function markServiceNoShow(input: {
  bookingId: string
  version: number
}): Promise<ServiceVisitResult> {
  const res = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "no_show", {
    bookingId: input.bookingId,
    version: input.version,
  })
  return visitResultSchema.parse(res.result?.data)
}

export async function receiveServiceVisit(input: {
  bookingId: string
  version: number
  customerId?: string
  vehicleId?: string
}): Promise<ServiceVisitResult> {
  const params: JsonObject = {
    bookingId: input.bookingId,
    version: input.version,
  }
  if (input.customerId) params.customerId = input.customerId
  if (input.vehicleId) params.vehicleId = input.vehicleId
  const res = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "receive", params)
  return visitResultSchema.parse(res.result?.data)
}

export async function openServiceEstimate(input: {
  bookingId: string
  version: number
}): Promise<ServiceVisitResult> {
  const res = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "estimate", {
    bookingId: input.bookingId,
    version: input.version,
  })
  return visitResultSchema.parse(res.result?.data)
}

const STATUS_CATEGORY: Record<string, CalendarStatusCategory> = {
  draft: "neutral",
  confirmed: "info",
  in_progress: "warning",
  completed: "success",
  cancelled: "danger",
  no_show: "danger",
}

const VALID_TONES = new Set<string>(["blue", "emerald", "amber", "violet", "rose", "slate"])

function toTone(color: string): CalendarTone {
  return VALID_TONES.has(color) ? (color as CalendarTone) : "blue"
}

export interface ServiceCalendarEventRef {
  dayResource: ServiceDayResource
  slot: BookingSlot
  visit?: ServiceVisit
}

export function mapServiceDayToCalendar(
  data: ServiceDayView | null,
  canReschedule: boolean,
): {
  resources: CalendarResource[]
  events: CalendarEvent[]
  eventLookup: Map<string, ServiceCalendarEventRef>
  visitById: Map<string, ServiceVisit>
} {
  const visitById = new Map<string, ServiceVisit>()
  if (!data) {
    return { resources: [], events: [], eventLookup: new Map(), visitById }
  }
  for (const v of data.visits) {
    visitById.set(v.bookingId, v)
  }

  const resources: CalendarResource[] = []
  const events: CalendarEvent[] = []
  const eventLookup = new Map<string, ServiceCalendarEventRef>()

  for (const entry of data.resources) {
    const res = entry.resource
    const tone = toTone(res.color)
    const kindLabel = res.kind === "equipment" ? "Оборудование" : res.kind === "employee" ? "Механик" : "Пост"
    const group = entry.workshop || (res.kind === "equipment" ? "Оборудование" : "Посты")
    const subtitleParts = [
      entry.serviceBay && entry.serviceBay !== res.name ? entry.serviceBay : "",
      kindLabel,
      formatLoadPercent(entry.busyMinutes, entry.workMinutes),
    ].filter(Boolean)

    resources.push({
      id: res.id,
      name: res.name,
      code: res.code,
      group,
      subtitle: subtitleParts.join(" · "),
      tone,
      capacity: res.capacity,
      workingWindows: res.workingWindows,
      freeWindows: res.freeWindows,
      badges: res.qualifications.map(
        q => `${q.name || q.qualificationId} · ур. ${q.level}`,
      ),
    })

    res.bookings.forEach((slot, idx) => {
      const visit = slot.bookingId ? visitById.get(slot.bookingId) : undefined
      const eventId = slot.lineId
        ? `${slot.bookingId ?? "slot"}:${slot.lineId}`
        : `${slot.bookingId ?? "restricted"}:${res.id}:${slot.startsAt}:${idx}`
      const isClosed =
        slot.status === "completed" ||
        slot.status === "cancelled" ||
        slot.status === "no_show"
      const editable =
        !slot.restricted &&
        !visit?.planned &&
        canReschedule &&
        Boolean(slot.bookingId && slot.version) &&
        !isClosed

      const carLabel = visit
        ? [visit.plate, visit.model || visit.vehicle].filter(Boolean).join(" ")
        : ""
      const clientLabel = visit ? [visit.clientName, visit.phone].filter(Boolean).join(" ") : ""
      const title = slot.restricted
        ? "Занято"
        : carLabel && clientLabel
          ? `${carLabel} · ${clientLabel}`
          : carLabel || clientLabel || (slot.number && slot.subject ? `${slot.number} · ${slot.subject}` : slot.subject || slot.number || "Запись")

      const subtitlePartsEvent = slot.restricted
        ? []
        : [
            visit?.subject || slot.subject || "",
            visit?.normDiffers
              ? `Норма ${formatMinutes(visit.normMinutes)} ≠ бронь ${formatMinutes(visit.bookedMinutes)}`
              : "",
          ].filter(Boolean)

      events.push({
        id: eventId,
        resourceId: res.id,
        startsAt: slot.startsAt,
        endsAt: slot.endsAt,
        title,
        subtitle: subtitlePartsEvent.length > 0 ? subtitlePartsEvent.join(" · ") : undefined,
        statusLabel: slot.restricted || !slot.status ? undefined : BOOKING_STATUS_LABELS[slot.status] || slot.status,
        statusCategory: slot.status ? STATUS_CATEGORY[slot.status] ?? "neutral" : "neutral",
        tone,
        units: slot.units,
        editable,
        restricted: slot.restricted,
      })
      eventLookup.set(eventId, { dayResource: entry, slot, visit })
    })
  }

  return { resources, events, eventLookup, visitById }
}

export function useServiceAppointments(initial?: {
  date?: string
  timeZone?: string
  repairRequestId?: string
  workOrderId?: string
}) {
  const defaultTz = initial?.timeZone || "Europe/Moscow"
  const [date, setDate] = useState(initial?.date || todayDateString(defaultTz))
  const [timeZone, setTimeZone] = useState(defaultTz)
  const [departmentId, setDepartmentId] = useState("")
  const [workshopId, setWorkshopId] = useState("")
  const [selectedIds, setSelectedIds] = useState<string[]>([])

  const [data, setData] = useState<ServiceDayView | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const [prefill, setPrefill] = useState<ServiceVisitDraft | null>(null)
  const [prefillError, setPrefillError] = useState<string | null>(null)
  const [prefillLoading, setPrefillLoading] = useState(false)

  const repairRequestId = initial?.repairRequestId || ""
  const workOrderId = initial?.workOrderId || ""

  const loadDay = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const result = await previewServiceDay({
        date,
        timeZone,
        departmentId: departmentId || undefined,
        workshopId: workshopId || undefined,
      })
      setData(result)
      setSelectedIds(prev => prev.filter(id => result.resources.some(r => r.resource.id === id)))
    } catch (e) {
      setError(e instanceof Error ? e.message : "Не удалось загрузить расписание автосервиса")
    } finally {
      setLoading(false)
    }
  }, [date, timeZone, departmentId, workshopId])

  useEffect(() => {
    void loadDay()
  }, [loadDay])

  const loadPrefill = useCallback(async () => {
    if (!repairRequestId && !workOrderId) {
      setPrefill(null)
      setPrefillError(null)
      return
    }
    setPrefillLoading(true)
    setPrefillError(null)
    try {
      const draft = await prefillServiceVisit({
        repairRequestId: repairRequestId || undefined,
        workOrderId: workOrderId || undefined,
      })
      setPrefill(draft)
      if (draft.departmentId) setDepartmentId(prev => prev || draft.departmentId!)
      if (draft.workshopId) setWorkshopId(prev => prev || draft.workshopId!)
    } catch (e) {
      setPrefillError(e instanceof Error ? e.message : "Не удалось загрузить данные документа для записи")
    } finally {
      setPrefillLoading(false)
    }
  }, [repairRequestId, workOrderId])

  useEffect(() => {
    void loadPrefill()
  }, [loadPrefill])

  const toggleSelected = useCallback((id: string) => {
    setSelectedIds(prev => (prev.includes(id) ? prev.filter(item => item !== id) : [...prev, id]))
  }, [])

  const selectedResources = useMemo(() => {
    if (!data) return []
    return data.resources.filter(r => selectedIds.includes(r.resource.id))
  }, [data, selectedIds])

  const selectedCommonWindows = useMemo((): ScheduleWindow[] => {
    if (!data || selectedResources.length === 0) return []
    if (selectedResources.length === data.resources.length) {
      return data.commonFreeWindows
    }
    let acc: ScheduleWindow[] = selectedResources[0].resource.freeWindows.map(w => ({
      startsAt: w.startsAt,
      endsAt: w.endsAt,
    }))
    for (const entry of selectedResources.slice(1)) {
      const next: ScheduleWindow[] = []
      for (const a of acc) {
        const aStart = Date.parse(a.startsAt)
        const aEnd = Date.parse(a.endsAt)
        for (const b of entry.resource.freeWindows) {
          const s = Math.max(aStart, Date.parse(b.startsAt))
          const e = Math.min(aEnd, Date.parse(b.endsAt))
          if (e > s) {
            next.push({ startsAt: new Date(s).toISOString(), endsAt: new Date(e).toISOString() })
          }
        }
      }
      acc = next
    }
    return acc
  }, [data, selectedResources])

  return {
    date,
    setDate,
    timeZone,
    setTimeZone,
    departmentId,
    setDepartmentId: (next: string) => {
      setDepartmentId(next)
      setWorkshopId("")
    },
    workshopId,
    setWorkshopId,
    selectedIds,
    setSelectedIds,
    toggleSelected,
    selectedResources,
    selectedCommonWindows,
    data,
    loading,
    error,
    loadDay,
    prefill,
    prefillError,
    prefillLoading,
    loadPrefill,
    clearPrefill: () => {
      setPrefill(null)
      setPrefillError(null)
    },
  }
}
