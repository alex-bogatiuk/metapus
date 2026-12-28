import { useCallback, useEffect, useMemo, useState } from "react"
import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"
import type {
  CalendarEvent,
  CalendarLegendItem,
  CalendarResource,
  CalendarStatusCategory,
  CalendarTone,
} from "@/lib/resource-calendar"

export const RESOURCE_SCHEDULE_KEY = "resource_schedule"

export const windowSchema = z.object({
  startsAt: z.string(),
  endsAt: z.string(),
})

const freeWindowSchema = z.object({
  startsAt: z.string(),
  endsAt: z.string(),
  availableUnits: z.number(),
})

const resourceQualSchema = z.object({
  qualificationId: z.string(),
  name: z.string().optional(),
  level: z.number(),
  priority: z.number(),
  validUntil: z.string().optional(),
})

const bookingSlotSchema = z.object({
  bookingId: z.string().optional(),
  lineId: z.string().optional(),
  number: z.string().optional(),
  version: z.number().optional(),
  status: z.string().optional(),
  subject: z.string().optional(),
  customerId: z.string().optional(),
  workOrderId: z.string().optional(),
  qualificationId: z.string().optional(),
  startsAt: z.string(),
  endsAt: z.string(),
  units: z.number(),
  note: z.string().optional(),
  restricted: z.boolean().optional(),
})

export const resourceAvailabilitySchema = z.object({
  id: z.string(),
  code: z.string(),
  name: z.string(),
  organizationId: z.string().optional(),
  kind: z.string(),
  color: z.string(),
  timeZone: z.string(),
  capacity: z.number(),
  scheduleId: z.string().optional(),
  qualifications: z.array(resourceQualSchema),
  workingWindows: z.array(windowSchema),
  bookings: z.array(bookingSlotSchema),
  freeWindows: z.array(freeWindowSchema),
})

export const availabilityOutputSchema = z.object({
  from: z.string(),
  to: z.string(),
  timeZone: z.string(),
  resources: z.array(resourceAvailabilitySchema),
  commonFreeWindows: z.array(windowSchema),
})

const bookingAllocationSchema = z.object({
  lineId: z.string(),
  lineNo: z.number(),
  resourceId: z.string(),
  qualificationId: z.string().optional(),
  startsAt: z.string(),
  endsAt: z.string(),
  units: z.number(),
  note: z.string().optional(),
})

export const bookingActionOutputSchema = z.object({
  bookingId: z.string(),
  number: z.string(),
  version: z.number(),
  status: z.string(),
  posted: z.boolean(),
  subject: z.string().optional(),
  startsAt: z.string(),
  endsAt: z.string(),
  timeZone: z.string().optional(),
  allocations: z.array(bookingAllocationSchema),
})

export type AvailabilityOutput = z.infer<typeof availabilityOutputSchema>
export type ResourceAvailability = z.infer<typeof resourceAvailabilitySchema>
export type BookingSlot = z.infer<typeof bookingSlotSchema>
export type ScheduleWindow = z.infer<typeof windowSchema>
export type FreeScheduleWindow = z.infer<typeof freeWindowSchema>
export type BookingActionOutput = z.infer<typeof bookingActionOutputSchema>

export const RESOURCE_KIND_LABELS: Record<string, string> = {
  employee: "Сотрудник",
  workplace: "Рабочее место / пост",
  equipment: "Оборудование",
  other: "Прочий ресурс",
}

export const BOOKING_STATUS_LABELS: Record<string, string> = {
  draft: "Черновик",
  confirmed: "Подтверждена",
  in_progress: "В работе",
  completed: "Завершена",
  cancelled: "Отменена",
  no_show: "Неявка",
}

export const COMMON_TIME_ZONES = [
  "Europe/Moscow",
  "Europe/Kaliningrad",
  "Asia/Yekaterinburg",
  "Asia/Novosibirsk",
  "Asia/Vladivostok",
  "Europe/Berlin",
  "Europe/Minsk",
  "Asia/Almaty",
  "UTC",
] as const

export function formatTimeInZone(iso: string, timeZone: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  try {
    return new Intl.DateTimeFormat("ru-RU", {
      timeZone,
      hour: "2-digit",
      minute: "2-digit",
    }).format(date)
  } catch {
    return date.toISOString().slice(11, 16)
  }
}

export function formatDateTimeInZone(iso: string, timeZone: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  try {
    return new Intl.DateTimeFormat("ru-RU", {
      timeZone,
      day: "2-digit",
      month: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
    }).format(date)
  } catch {
    return date.toISOString()
  }
}

/** Converts an ISO timestamp to "YYYY-MM-DDTHH:mm" in the given IANA zone for datetime-local inputs. */
export function isoToLocalInput(iso: string, timeZone: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ""
  try {
    const parts = new Intl.DateTimeFormat("en-CA", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    }).formatToParts(date)
    const get = (type: string) => parts.find(p => p.type === type)?.value ?? ""
    const hour = get("hour") === "24" ? "00" : get("hour")
    return `${get("year")}-${get("month")}-${get("day")}T${hour}:${get("minute")}`
  } catch {
    return date.toISOString().slice(0, 16)
  }
}

/** Converts a "YYYY-MM-DDTHH:mm" wall-clock string in the given IANA time zone into a UTC ISO string. */
export function localInputToIso(localValue: string, timeZone: string): string | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(localValue.trim())
  if (!match) return null
  const year = Number(match[1])
  const month = Number(match[2])
  const day = Number(match[3])
  const hour = Number(match[4])
  const minute = Number(match[5])
  const utcGuess = Date.UTC(year, month - 1, day, hour, minute, 0, 0)
  try {
    const fmt = new Intl.DateTimeFormat("en-CA", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      hour12: false,
    })
    const offsetAt = (ms: number): number => {
      const parts = fmt.formatToParts(new Date(ms))
      const num = (type: string) => Number(parts.find(p => p.type === type)?.value ?? "0")
      const h = num("hour") === 24 ? 0 : num("hour")
      const asUtc = Date.UTC(num("year"), num("month") - 1, num("day"), h, num("minute"), num("second"))
      return asUtc - ms
    }
    const off1 = offsetAt(utcGuess)
    const candidate = utcGuess - off1
    const off2 = offsetAt(candidate)
    return new Date(utcGuess - off2).toISOString()
  } catch {
    return new Date(utcGuess).toISOString()
  }
}

export function todayDateString(timeZone: string): string {
  try {
    const parts = new Intl.DateTimeFormat("en-CA", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).formatToParts(new Date())
    const get = (type: string) => parts.find(p => p.type === type)?.value ?? ""
    return `${get("year")}-${get("month")}-${get("day")}`
  } catch {
    return new Date().toISOString().slice(0, 10)
  }
}

export interface AvailabilityQuery {
  date: string
  days: number
  timeZone: string
  kind: string
  qualificationId: string
  minDurationMinutes: number
  resourceIds?: string[]
}

export async function previewAvailability(query: AvailabilityQuery): Promise<AvailabilityOutput> {
  const fromIso = localInputToIso(`${query.date}T00:00`, query.timeZone)
  if (!fromIso) {
    throw new Error("Укажите корректную дату")
  }
  const startDate = new Date(`${query.date}T00:00:00Z`)
  startDate.setUTCDate(startDate.getUTCDate() + Math.max(1, query.days))
  const endDateStr = startDate.toISOString().slice(0, 10)
  const toIso = localInputToIso(`${endDateStr}T00:00`, query.timeZone)
  if (!toIso) {
    throw new Error("Укажите корректный период")
  }

  const params: JsonObject = {
    from: fromIso,
    to: toIso,
    timeZone: query.timeZone,
  }
  if (query.kind) params.kind = query.kind
  if (query.qualificationId) params.qualificationId = query.qualificationId
  if (query.minDurationMinutes > 0) params.minDurationMinutes = query.minDurationMinutes
  if (query.resourceIds && query.resourceIds.length > 0) {
    params.resources = query.resourceIds.map(resourceId => ({ resourceId }))
  }

  const res = await processingsApi.preview(RESOURCE_SCHEDULE_KEY, "availability", params)
  return availabilityOutputSchema.parse(res.data)
}

export interface BookResourcesInput {
  resourceIds: string[]
  startsAt: string
  endsAt: string
  timeZone: string
  subject: string
  qualificationId?: string
  note?: string
  units?: number
}

export async function createResourceBooking(input: BookResourcesInput): Promise<BookingActionOutput> {
  const params: JsonObject = {
    resources: input.resourceIds.map(resourceId => ({ resourceId })),
    startsAt: input.startsAt,
    endsAt: input.endsAt,
    timeZone: input.timeZone,
    subject: input.subject,
  }
  if (input.qualificationId) params.qualificationId = input.qualificationId
  if (input.note) params.note = input.note
  if (input.units && input.units > 1) params.units = input.units

  const res = await processingsApi.run(RESOURCE_SCHEDULE_KEY, "book", params)
  return bookingActionOutputSchema.parse(res.result?.data)
}

export interface RescheduleBookingInput {
  bookingId: string
  version: number
  startsAt: string
  endsAt: string
  timeZone: string
  lineId?: string
  targetResourceId?: string
  note?: string
}

export async function rescheduleResourceBooking(input: RescheduleBookingInput): Promise<BookingActionOutput> {
  const params: JsonObject = {
    bookingId: input.bookingId,
    version: input.version,
    startsAt: input.startsAt,
    endsAt: input.endsAt,
    timeZone: input.timeZone,
  }
  if (input.lineId) params.lineId = input.lineId
  if (input.targetResourceId) params.targetResourceId = input.targetResourceId
  if (input.note) params.note = input.note

  const res = await processingsApi.run(RESOURCE_SCHEDULE_KEY, "reschedule", params)
  return bookingActionOutputSchema.parse(res.result?.data)
}

export const TRADE_BOOKING_LEGEND: readonly CalendarLegendItem[] = [
  { id: "status-confirmed", label: "Подтверждена", swatch: "info" },
  { id: "status-in-progress", label: "В работе", swatch: "warning" },
  { id: "status-completed", label: "Завершена", swatch: "success" },
]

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

export interface CalendarSlotRef {
  resource: ResourceAvailability
  slot: BookingSlot
}

export function mapAvailabilityToCalendar(
  data: AvailabilityOutput | null,
  canReschedule: boolean,
): {
  resources: CalendarResource[]
  events: CalendarEvent[]
  slotLookup: Map<string, CalendarSlotRef>
} {
  if (!data) {
    return { resources: [], events: [], slotLookup: new Map() }
  }

  const resources: CalendarResource[] = []
  const events: CalendarEvent[] = []
  const slotLookup = new Map<string, CalendarSlotRef>()

  for (const res of data.resources) {
    const tone = toTone(res.color)
    const kindLabel = RESOURCE_KIND_LABELS[res.kind] || res.kind
    resources.push({
      id: res.id,
      name: res.name,
      code: res.code,
      group: kindLabel,
      subtitle: `${kindLabel} · ${res.timeZone}`,
      tone,
      capacity: res.capacity,
      workingWindows: res.workingWindows,
      freeWindows: res.freeWindows,
      badges: res.qualifications.map(
        q => `${q.name || q.qualificationId} · ур. ${q.level}${q.validUntil ? ` (до ${q.validUntil})` : ""}`,
      ),
    })

    res.bookings.forEach((slot, idx) => {
      const eventId = slot.lineId
        ? `${slot.bookingId ?? "slot"}:${slot.lineId}`
        : `${slot.bookingId ?? "restricted"}:${res.id}:${slot.startsAt}:${idx}`
      const isClosed =
        slot.status === "completed" ||
        slot.status === "cancelled" ||
        slot.status === "no_show"
      const editable =
        !slot.restricted &&
        canReschedule &&
        Boolean(slot.bookingId && slot.version) &&
        !isClosed

      const title = slot.restricted
        ? "Занято"
        : slot.number
          ? slot.subject
            ? `${slot.number} · ${slot.subject}`
            : slot.number
          : slot.subject || "Бронирование"

      events.push({
        id: eventId,
        resourceId: res.id,
        startsAt: slot.startsAt,
        endsAt: slot.endsAt,
        title,
        subtitle: slot.restricted ? undefined : slot.note || undefined,
        statusLabel: slot.restricted || !slot.status ? undefined : BOOKING_STATUS_LABELS[slot.status] || slot.status,
        statusCategory: slot.status ? STATUS_CATEGORY[slot.status] ?? "neutral" : "neutral",
        tone,
        units: slot.units,
        editable,
        restricted: slot.restricted,
      })
      slotLookup.set(eventId, { resource: res, slot })
    })
  }

  return { resources, events, slotLookup }
}

export function extractErrorMessage(err: Error | string | null | undefined, fallback: string): string {
  if (!err) return fallback
  if (typeof err === "string") return err
  return err.message || fallback
}

export function useResourceSchedule(initialDate?: string, initialTimeZone?: string) {
  const defaultTz = initialTimeZone || "Europe/Moscow"
  const [date, setDate] = useState(initialDate || todayDateString(defaultTz))
  const [days, setDays] = useState(1)
  const [timeZone, setTimeZone] = useState(defaultTz)
  const [kind, setKind] = useState("")
  const [qualificationId, setQualificationId] = useState("")
  const [minDurationMinutes, setMinDurationMinutes] = useState(30)

  const [data, setData] = useState<AvailabilityOutput | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [selectedIds, setSelectedIds] = useState<string[]>([])

  const load = useCallback(async (overrideIds?: string[]) => {
    setLoading(true)
    setError(null)
    try {
      const result = await previewAvailability({
        date,
        days,
        timeZone,
        kind,
        qualificationId,
        minDurationMinutes,
        resourceIds: overrideIds,
      })
      setData(result)
      setSelectedIds(prev => prev.filter(id => result.resources.some(r => r.id === id)))
    } catch (e) {
      setError(e instanceof Error ? e.message : "Не удалось загрузить расписание ресурсов")
    } finally {
      setLoading(false)
    }
  }, [date, days, timeZone, kind, qualificationId, minDurationMinutes])

  useEffect(() => {
    void load()
  }, [load])

  const toggleSelected = useCallback((id: string) => {
    setSelectedIds(prev => (prev.includes(id) ? prev.filter(item => item !== id) : [...prev, id]))
  }, [])

  const selectedResources = useMemo(() => {
    if (!data) return []
    return data.resources.filter(r => selectedIds.includes(r.id))
  }, [data, selectedIds])

  const selectedCommonWindows = useMemo((): ScheduleWindow[] => {
    if (!data || selectedResources.length === 0) return []
    if (selectedResources.length === data.resources.length) {
      return data.commonFreeWindows
    }
    const minMs = Math.max(0, minDurationMinutes) * 60_000
    let acc: ScheduleWindow[] = selectedResources[0].freeWindows.map(w => ({
      startsAt: w.startsAt,
      endsAt: w.endsAt,
    }))
    for (const res of selectedResources.slice(1)) {
      const next: ScheduleWindow[] = []
      for (const a of acc) {
        const aStart = Date.parse(a.startsAt)
        const aEnd = Date.parse(a.endsAt)
        for (const b of res.freeWindows) {
          const s = Math.max(aStart, Date.parse(b.startsAt))
          const e = Math.min(aEnd, Date.parse(b.endsAt))
          if (e - s >= minMs && e > s) {
            next.push({ startsAt: new Date(s).toISOString(), endsAt: new Date(e).toISOString() })
          }
        }
      }
      acc = next
    }
    return acc
  }, [data, selectedResources, minDurationMinutes])

  return {
    date,
    setDate,
    days,
    setDays,
    timeZone,
    setTimeZone,
    kind,
    setKind,
    qualificationId,
    setQualificationId,
    minDurationMinutes,
    setMinDurationMinutes,
    data,
    loading,
    error,
    load,
    selectedIds,
    setSelectedIds,
    toggleSelected,
    selectedResources,
    selectedCommonWindows,
  }
}
