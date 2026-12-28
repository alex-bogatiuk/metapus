import { z } from "zod"

/**
 * Pure geometry, timezone projection, overlap layout, interaction math, and
 * view-settings helpers for the platform ResourceCalendar component (P02).
 *
 * Platform-level module: contains no business or configuration-specific logic.
 */

export type CalendarScaleMinutes = 15 | 30 | 60
export type CalendarOrientation = "horizontal" | "vertical"
export type CalendarDensity = "compact" | "comfortable"
export type CalendarHoursMode = "working" | "full"

export type CalendarTone =
  | "blue"
  | "emerald"
  | "amber"
  | "violet"
  | "rose"
  | "slate"
  | "info"
  | "success"
  | "warning"
  | "destructive"
  | "neutral"

export type CalendarStatusCategory = "success" | "warning" | "danger" | "info" | "neutral"

export interface CalendarViewSettings {
  scaleMinutes: CalendarScaleMinutes
  orientation: CalendarOrientation
  density: CalendarDensity
  hoursMode: CalendarHoursMode
  showLegend: boolean
  groupByGroup: boolean
}

export const DEFAULT_CALENDAR_VIEW_SETTINGS: CalendarViewSettings = {
  scaleMinutes: 30,
  orientation: "horizontal",
  density: "comfortable",
  hoursMode: "working",
  showLegend: true,
  groupByGroup: false,
}

export const CALENDAR_SCALE_OPTIONS: readonly CalendarScaleMinutes[] = [15, 30, 60]

export interface CalendarWindow {
  startsAt: string
  endsAt: string
}

export interface CalendarFreeWindow extends CalendarWindow {
  availableUnits?: number
}

export interface CalendarResource {
  id: string
  name: string
  code?: string
  group?: string
  subtitle?: string
  tone?: CalendarTone
  capacity: number
  workingWindows: readonly CalendarWindow[]
  freeWindows?: readonly CalendarFreeWindow[]
  badges?: readonly string[]
}

export interface CalendarEvent {
  id: string
  resourceId: string
  startsAt: string
  endsAt: string
  title: string
  subtitle?: string
  statusLabel?: string
  statusCategory?: CalendarStatusCategory
  tone?: CalendarTone
  units?: number
  editable?: boolean
  restricted?: boolean
}

export interface CalendarLegendItem {
  id: string
  label: string
  swatch:
    | "working"
    | "off-hours"
    | "common-free"
    | "restricted"
    | "success"
    | "warning"
    | "danger"
    | "info"
    | "neutral"
  description?: string
}

export interface CalendarEventChange {
  eventId: string
  kind: "move" | "resize-start" | "resize-end"
  fromResourceId: string
  toResourceId: string
  previousStartsAt: string
  previousEndsAt: string
  startsAt: string
  endsAt: string
}

export interface CalendarSlotSelection {
  resourceId: string
  startsAt: string
  endsAt: string
}

export interface CalendarDayBand {
  dateKey: string
  label: string
  slotStartIndex: number
  slotCount: number
}

export interface CalendarTimeSlot {
  index: number
  dayKey: string
  startMs: number
  endMs: number
  label: string
  shortLabel: string
  isHourStart: boolean
  isDayStart: boolean
}

export interface CalendarTimeline {
  timeZone: string
  scaleMinutes: CalendarScaleMinutes
  rangeStartMs: number
  rangeEndMs: number
  startHour: number
  endHour: number
  days: readonly CalendarDayBand[]
  slots: readonly CalendarTimeSlot[]
}

export interface ProjectedSpan {
  startPercent: number
  sizePercent: number
  startSlotIndex: number
  endSlotIndex: number
}

export interface PackedCalendarEvent {
  event: CalendarEvent
  startMs: number
  endMs: number
  subLane: number
  subLaneCount: number
}

export interface PackedLaneResult {
  items: readonly PackedCalendarEvent[]
  laneCount: number
}

export interface ZonedDateParts {
  year: number
  month: number
  day: number
  hour: number
  minute: number
  second: number
}

/** Returns wall-clock parts of a UTC timestamp in the given IANA timezone. */
export function getZonedParts(ms: number, timeZone: string): ZonedDateParts {
  const date = new Date(ms)
  try {
    const parts = new Intl.DateTimeFormat("en-CA", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      hour12: false,
    }).formatToParts(date)
    const num = (type: string) => Number(parts.find(p => p.type === type)?.value ?? "0")
    const rawHour = num("hour")
    return {
      year: num("year"),
      month: num("month"),
      day: num("day"),
      hour: rawHour === 24 ? 0 : rawHour,
      minute: num("minute"),
      second: num("second"),
    }
  } catch {
    return {
      year: date.getUTCFullYear(),
      month: date.getUTCMonth() + 1,
      day: date.getUTCDate(),
      hour: date.getUTCHours(),
      minute: date.getUTCMinutes(),
      second: date.getUTCSeconds(),
    }
  }
}

/** Converts a wall-clock date/time in an IANA timezone to UTC milliseconds. */
export function zonedWallClockToUtcMs(
  year: number,
  month: number,
  day: number,
  hour: number,
  minute: number,
  timeZone: string,
): number {
  const utcGuess = Date.UTC(year, month - 1, day, hour, minute, 0, 0)
  try {
    const offsetAt = (ms: number): number => {
      const p = getZonedParts(ms, timeZone)
      const asUtc = Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second)
      return asUtc - ms
    }
    const off1 = offsetAt(utcGuess)
    const candidate = utcGuess - off1
    const off2 = offsetAt(candidate)
    return utcGuess - off2
  } catch {
    return utcGuess
  }
}

function pad2(n: number): string {
  return String(n).padStart(2, "0")
}

export function formatDayKey(year: number, month: number, day: number): string {
  return `${year}-${pad2(month)}-${pad2(day)}`
}

export function formatSlotTime(ms: number, timeZone: string): string {
  const date = new Date(ms)
  if (Number.isNaN(date.getTime())) return ""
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

export function formatDayHeader(ms: number, timeZone: string): string {
  const date = new Date(ms)
  if (Number.isNaN(date.getTime())) return ""
  try {
    const formatted = new Intl.DateTimeFormat("ru-RU", {
      timeZone,
      weekday: "short",
      day: "2-digit",
      month: "short",
    }).format(date)
    return formatted.charAt(0).toUpperCase() + formatted.slice(1)
  } catch {
    return date.toISOString().slice(0, 10)
  }
}

export function formatIntervalSummary(startsAt: string, endsAt: string, timeZone: string): string {
  const startMs = Date.parse(startsAt)
  const endMs = Date.parse(endsAt)
  if (Number.isNaN(startMs) || Number.isNaN(endMs)) return `${startsAt}–${endsAt}`
  const startParts = getZonedParts(startMs, timeZone)
  const endParts = getZonedParts(endMs, timeZone)
  const sameDay =
    startParts.year === endParts.year &&
    startParts.month === endParts.month &&
    startParts.day === endParts.day
  const startDateStr = `${pad2(startParts.day)}.${pad2(startParts.month)}`
  const startTimeStr = formatSlotTime(startMs, timeZone)
  const endTimeStr = formatSlotTime(endMs, timeZone)
  if (sameDay) {
    return `${startDateStr} ${startTimeStr}–${endTimeStr}`
  }
  const endDateStr = `${pad2(endParts.day)}.${pad2(endParts.month)}`
  return `${startDateStr} ${startTimeStr}–${endDateStr} ${endTimeStr}`
}

function addCalendarDay(year: number, month: number, day: number, delta: number): { year: number; month: number; day: number } {
  const d = new Date(Date.UTC(year, month - 1, day + delta))
  return {
    year: d.getUTCFullYear(),
    month: d.getUTCMonth() + 1,
    day: d.getUTCDate(),
  }
}

/**
 * Computes the visible daily hour window [startHour, endHour].
 * In "full" mode returns [0, 24].
 * In "working" mode fits all working windows and events with ±1h padding so no
 * shift or event is ever hidden or clipped by a display setting.
 */
export function computeVisibleHours(
  hoursMode: CalendarHoursMode,
  timeZone: string,
  resources: readonly CalendarResource[],
  events: readonly CalendarEvent[],
  rangeStartMs: number,
  rangeEndMs: number,
): { startHour: number; endHour: number } {
  if (hoursMode === "full") {
    return { startHour: 0, endHour: 24 }
  }

  let minMinute = 24 * 60
  let maxMinute = 0
  let hasData = false
  let crossesMidnight = false

  const includeInterval = (startsAt: string, endsAt: string) => {
    const rawStart = Date.parse(startsAt)
    const rawEnd = Date.parse(endsAt)
    if (Number.isNaN(rawStart) || Number.isNaN(rawEnd) || rawEnd <= rawStart) return
    const s = Math.max(rawStart, rangeStartMs)
    const e = Math.min(rawEnd, rangeEndMs)
    if (e <= s) return
    hasData = true

    const sp = getZonedParts(s, timeZone)
    // Subtract 1ms from end so an interval ending at 00:00 of the next day stays at 24:00 of the same day.
    const epInclusive = getZonedParts(e - 1, timeZone)
    const sameDay =
      sp.year === epInclusive.year &&
      sp.month === epInclusive.month &&
      sp.day === epInclusive.day
    if (!sameDay) {
      crossesMidnight = true
      return
    }
    const startMin = sp.hour * 60 + sp.minute
    const ep = getZonedParts(e, timeZone)
    const endsAtMidnight =
      ep.hour === 0 &&
      ep.minute === 0 &&
      ep.second === 0 &&
      (ep.day !== sp.day || ep.month !== sp.month || ep.year !== sp.year)
    const endMin = endsAtMidnight ? 24 * 60 : ep.hour * 60 + ep.minute + (ep.second > 0 ? 1 : 0)

    if (startMin < minMinute) minMinute = startMin
    if (endMin > maxMinute) maxMinute = endMin
  }

  for (const r of resources) {
    for (const w of r.workingWindows) {
      includeInterval(w.startsAt, w.endsAt)
    }
  }
  for (const ev of events) {
    includeInterval(ev.startsAt, ev.endsAt)
  }

  if (crossesMidnight) {
    return { startHour: 0, endHour: 24 }
  }
  if (!hasData) {
    return { startHour: 8, endHour: 20 }
  }

  const startHour = Math.max(0, Math.floor(minMinute / 60) - 1)
  const endHour = Math.min(24, Math.ceil(maxMinute / 60) + 1)
  if (endHour <= startHour) {
    return { startHour: 0, endHour: 24 }
  }
  return { startHour, endHour }
}

/**
 * Builds the slot-indexed calendar timeline for [from, to) in the display
 * IANA timezone. Handles multi-day spans and DST transitions cleanly.
 */
export function buildCalendarTimeline(params: {
  from: string
  to: string
  timeZone: string
  scaleMinutes: CalendarScaleMinutes
  hoursMode: CalendarHoursMode
  resources: readonly CalendarResource[]
  events: readonly CalendarEvent[]
}): CalendarTimeline {
  const { timeZone, scaleMinutes, hoursMode, resources, events } = params
  const parsedFrom = Date.parse(params.from)
  const parsedTo = Date.parse(params.to)
  const now = Date.now()
  const rangeStartMs = Number.isNaN(parsedFrom) ? now : parsedFrom
  const rangeEndMs =
    Number.isNaN(parsedTo) || parsedTo <= rangeStartMs
      ? rangeStartMs + 24 * 60 * 60_000
      : parsedTo

  const { startHour, endHour } = computeVisibleHours(
    hoursMode,
    timeZone,
    resources,
    events,
    rangeStartMs,
    rangeEndMs,
  )

  const stepMs = scaleMinutes * 60_000
  const startParts = getZonedParts(rangeStartMs, timeZone)
  const endInclusiveParts = getZonedParts(rangeEndMs - 1, timeZone)
  const endKey = formatDayKey(endInclusiveParts.year, endInclusiveParts.month, endInclusiveParts.day)

  const days: CalendarDayBand[] = []
  const slots: CalendarTimeSlot[] = []

  let cur = { year: startParts.year, month: startParts.month, day: startParts.day }
  // Safety cap at 31 days to match server max span.
  for (let d = 0; d < 31; d++) {
    const dayKey = formatDayKey(cur.year, cur.month, cur.day)
    const dayStartMs = Math.max(
      rangeStartMs,
      zonedWallClockToUtcMs(cur.year, cur.month, cur.day, startHour, 0, timeZone),
    )
    const nextDay = addCalendarDay(cur.year, cur.month, cur.day, 1)
    const dayEndMs = Math.min(
      rangeEndMs,
      endHour >= 24
        ? zonedWallClockToUtcMs(nextDay.year, nextDay.month, nextDay.day, 0, 0, timeZone)
        : zonedWallClockToUtcMs(cur.year, cur.month, cur.day, endHour, 0, timeZone),
    )

    const slotStartIndex = slots.length
    if (dayEndMs > dayStartMs) {
      let cursor = dayStartMs
      while (cursor < dayEndMs) {
        const next = Math.min(cursor + stepMs, dayEndMs)
        const sp = getZonedParts(cursor, timeZone)
        const label = `${pad2(sp.hour)}:${pad2(sp.minute)}`
        slots.push({
          index: slots.length,
          dayKey,
          startMs: cursor,
          endMs: next,
          label,
          shortLabel: sp.minute === 0 ? `${pad2(sp.hour)}:00` : `:${pad2(sp.minute)}`,
          isHourStart: sp.minute === 0,
          isDayStart: slots.length === slotStartIndex,
        })
        cursor = next
      }
      const slotCount = slots.length - slotStartIndex
      if (slotCount > 0) {
        days.push({
          dateKey: dayKey,
          label: formatDayHeader(dayStartMs, timeZone),
          slotStartIndex,
          slotCount,
        })
      }
    }

    if (dayKey >= endKey) break
    cur = nextDay
  }

  return {
    timeZone,
    scaleMinutes,
    rangeStartMs,
    rangeEndMs,
    startHour,
    endHour,
    days,
    slots,
  }
}

/**
 * Projects a UTC interval [startMs, endMs) onto percentage coordinates along
 * the timeline's slots. Splits across non-contiguous day gaps if needed.
 */
export function projectIntervalToSpans(
  startMs: number,
  endMs: number,
  timeline: CalendarTimeline,
): ProjectedSpan[] {
  const totalSlots = timeline.slots.length
  if (totalSlots === 0 || endMs <= startMs) return []

  const spans: ProjectedSpan[] = []
  let activeStartFloat: number | null = null
  let activeEndFloat = 0
  let activeStartIndex = 0
  let activeEndIndex = 0

  const flush = () => {
    if (activeStartFloat === null) return
    const size = activeEndFloat - activeStartFloat
    if (size > 0) {
      spans.push({
        startPercent: (activeStartFloat / totalSlots) * 100,
        sizePercent: (size / totalSlots) * 100,
        startSlotIndex: activeStartIndex,
        endSlotIndex: activeEndIndex,
      })
    }
    activeStartFloat = null
  }

  for (let i = 0; i < totalSlots; i++) {
    const slot = timeline.slots[i]
    const overlapStart = Math.max(startMs, slot.startMs)
    const overlapEnd = Math.min(endMs, slot.endMs)
    if (overlapEnd <= overlapStart) {
      flush()
      continue
    }
    const dur = Math.max(1, slot.endMs - slot.startMs)
    const fracStart = i + (overlapStart - slot.startMs) / dur
    const fracEnd = i + (overlapEnd - slot.startMs) / dur

    if (activeStartFloat === null) {
      activeStartFloat = fracStart
      activeEndFloat = fracEnd
      activeStartIndex = i
      activeEndIndex = i
    } else if (Math.abs(fracStart - activeEndFloat) < 1e-6) {
      activeEndFloat = fracEnd
      activeEndIndex = i
    } else {
      flush()
      activeStartFloat = fracStart
      activeEndFloat = fracEnd
      activeStartIndex = i
      activeEndIndex = i
    }
  }
  flush()

  return spans
}

/**
 * Packs overlapping events within a single resource lane into non-overlapping
 * sub-lanes (essential for resources with capacity > 1 or concurrent events).
 */
export function packLaneEvents(events: readonly CalendarEvent[]): PackedLaneResult {
  if (events.length === 0) {
    return { items: [], laneCount: 1 }
  }

  const parsed = events
    .map(event => ({
      event,
      startMs: Date.parse(event.startsAt),
      endMs: Date.parse(event.endsAt),
    }))
    .filter(item => !Number.isNaN(item.startMs) && !Number.isNaN(item.endMs) && item.endMs > item.startMs)
    .sort((a, b) => a.startMs - b.startMs || b.endMs - a.endMs || a.event.id.localeCompare(b.event.id))

  const laneEnds: number[] = []
  const placed: Array<{
    event: CalendarEvent
    startMs: number
    endMs: number
    subLane: number
  }> = []

  for (const item of parsed) {
    let assigned = -1
    for (let i = 0; i < laneEnds.length; i++) {
      if (laneEnds[i] <= item.startMs) {
        assigned = i
        laneEnds[i] = item.endMs
        break
      }
    }
    if (assigned === -1) {
      assigned = laneEnds.length
      laneEnds.push(item.endMs)
    }
    placed.push({ ...item, subLane: assigned })
  }

  const laneCount = Math.max(1, laneEnds.length)
  return {
    laneCount,
    items: placed.map(item => ({
      ...item,
      subLaneCount: laneCount,
    })),
  }
}

/**
 * Computes a snapped move proposal for an event, preserving exact duration and
 * clamping inside the timeline's bounds and ordered resource list.
 */
export function computeMoveProposal(
  event: CalendarEvent,
  resourceIds: readonly string[],
  timeline: CalendarTimeline,
  delta: { stepDelta: number; resourceDelta: number },
): CalendarEventChange | null {
  const startMs = Date.parse(event.startsAt)
  const endMs = Date.parse(event.endsAt)
  if (Number.isNaN(startMs) || Number.isNaN(endMs) || endMs <= startMs) return null

  const stepMs = timeline.scaleMinutes * 60_000
  const durationMs = endMs - startMs
  const minStart = timeline.rangeStartMs
  const maxStart = Math.max(minStart, timeline.rangeEndMs - durationMs)

  const nextStartMs = Math.min(maxStart, Math.max(minStart, startMs + delta.stepDelta * stepMs))
  const nextEndMs = nextStartMs + durationMs

  const currentResIdx = resourceIds.indexOf(event.resourceId)
  let nextResourceId = event.resourceId
  if (currentResIdx >= 0 && resourceIds.length > 0) {
    const nextIdx = Math.min(resourceIds.length - 1, Math.max(0, currentResIdx + delta.resourceDelta))
    nextResourceId = resourceIds[nextIdx]
  }

  const nextStartsAt = new Date(nextStartMs).toISOString()
  const nextEndsAt = new Date(nextEndMs).toISOString()

  if (
    nextResourceId === event.resourceId &&
    nextStartMs === startMs &&
    nextEndMs === endMs
  ) {
    return null
  }

  return {
    eventId: event.id,
    kind: "move",
    fromResourceId: event.resourceId,
    toResourceId: nextResourceId,
    previousStartsAt: event.startsAt,
    previousEndsAt: event.endsAt,
    startsAt: nextStartsAt,
    endsAt: nextEndsAt,
  }
}

/**
 * Computes a snapped resize proposal for either the start or end edge of an
 * event, enforcing a minimum duration of one scale step (or the original
 * duration if smaller) and staying within timeline bounds.
 */
export function computeResizeProposal(
  event: CalendarEvent,
  timeline: CalendarTimeline,
  edge: "start" | "end",
  stepDelta: number,
): CalendarEventChange | null {
  const startMs = Date.parse(event.startsAt)
  const endMs = Date.parse(event.endsAt)
  if (Number.isNaN(startMs) || Number.isNaN(endMs) || endMs <= startMs) return null

  const stepMs = timeline.scaleMinutes * 60_000
  const minDurationMs = Math.min(endMs - startMs, stepMs)

  let nextStartMs = startMs
  let nextEndMs = endMs

  if (edge === "start") {
    const raw = startMs + stepDelta * stepMs
    nextStartMs = Math.max(timeline.rangeStartMs, Math.min(endMs - minDurationMs, raw))
  } else {
    const raw = endMs + stepDelta * stepMs
    nextEndMs = Math.min(timeline.rangeEndMs, Math.max(startMs + minDurationMs, raw))
  }

  if (nextStartMs === startMs && nextEndMs === endMs) {
    return null
  }

  return {
    eventId: event.id,
    kind: edge === "start" ? "resize-start" : "resize-end",
    fromResourceId: event.resourceId,
    toResourceId: event.resourceId,
    previousStartsAt: event.startsAt,
    previousEndsAt: event.endsAt,
    startsAt: new Date(nextStartMs).toISOString(),
    endsAt: new Date(nextEndMs).toISOString(),
  }
}

/**
 * Applies a single active proposal (live drag/keyboard preview or in-flight
 * optimistic commit) onto the event list without mutating the source array.
 */
export function applyChangeToEvents(
  events: readonly CalendarEvent[],
  change: CalendarEventChange | null,
): CalendarEvent[] {
  if (!change) return [...events]
  return events.map(ev =>
    ev.id === change.eventId
      ? {
          ...ev,
          resourceId: change.toResourceId,
          startsAt: change.startsAt,
          endsAt: change.endsAt,
        }
      : ev,
  )
}

/**
 * Translates a keyboard command inside active edit mode into the next change
 * proposal, respecting orientation so arrow keys always match visual axes:
 * - Horizontal: Left/Right = time, Up/Down = resource
 * - Vertical: Up/Down = time, Left/Right = resource
 * - Shift + time arrow = resize end edge
 * - Alt + time arrow = resize start edge
 * - PageUp/PageDown = ±60 minutes
 */
export function applyKeyboardEditKey(params: {
  key: string
  shiftKey: boolean
  altKey: boolean
  orientation: CalendarOrientation
  baseEvent: CalendarEvent
  currentProposal: CalendarEventChange | null
  resourceIds: readonly string[]
  timeline: CalendarTimeline
}): { proposal: CalendarEventChange | null; handled: boolean } {
  const { key, shiftKey, altKey, orientation, baseEvent, currentProposal, resourceIds, timeline } = params
  const effectiveEvent: CalendarEvent = currentProposal
    ? {
        ...baseEvent,
        resourceId: currentProposal.toResourceId,
        startsAt: currentProposal.startsAt,
        endsAt: currentProposal.endsAt,
      }
    : baseEvent

  let timeSteps = 0
  let resourceDelta = 0

  if (key === "PageUp") {
    timeSteps = -Math.max(1, Math.round(60 / timeline.scaleMinutes))
  } else if (key === "PageDown") {
    timeSteps = Math.max(1, Math.round(60 / timeline.scaleMinutes))
  } else if (orientation === "horizontal") {
    if (key === "ArrowLeft") timeSteps = -1
    else if (key === "ArrowRight") timeSteps = 1
    else if (key === "ArrowUp") resourceDelta = -1
    else if (key === "ArrowDown") resourceDelta = 1
    else return { proposal: currentProposal, handled: false }
  } else {
    if (key === "ArrowUp") timeSteps = -1
    else if (key === "ArrowDown") timeSteps = 1
    else if (key === "ArrowLeft") resourceDelta = -1
    else if (key === "ArrowRight") resourceDelta = 1
    else return { proposal: currentProposal, handled: false }
  }

  let next: CalendarEventChange | null = null
  if (shiftKey && timeSteps !== 0) {
    next = computeResizeProposal(effectiveEvent, timeline, "end", timeSteps)
  } else if (altKey && timeSteps !== 0) {
    next = computeResizeProposal(effectiveEvent, timeline, "start", timeSteps)
  } else {
    next = computeMoveProposal(effectiveEvent, resourceIds, timeline, {
      stepDelta: timeSteps,
      resourceDelta,
    })
  }

  if (!next) {
    return { proposal: currentProposal, handled: true }
  }

  // Always preserve original baseline timestamps/resource so rollback and server diff stay exact.
  const merged: CalendarEventChange = {
    ...next,
    fromResourceId: baseEvent.resourceId,
    previousStartsAt: baseEvent.startsAt,
    previousEndsAt: baseEvent.endsAt,
  }

  if (
    merged.toResourceId === baseEvent.resourceId &&
    Date.parse(merged.startsAt) === Date.parse(baseEvent.startsAt) &&
    Date.parse(merged.endsAt) === Date.parse(baseEvent.endsAt)
  ) {
    return { proposal: null, handled: true }
  }

  return { proposal: merged, handled: true }
}

/** Parses and validates persisted view settings, never throwing on corrupt data. */
export function parseCalendarViewSettings(
  raw: string | null | undefined,
  fallback: CalendarViewSettings = DEFAULT_CALENDAR_VIEW_SETTINGS,
): CalendarViewSettings {
  if (!raw) return { ...fallback }
  try {
    const schema = z.object({
      scaleMinutes: z.union([z.literal(15), z.literal(30), z.literal(60)]).catch(fallback.scaleMinutes),
      orientation: z.enum(["horizontal", "vertical"]).catch(fallback.orientation),
      density: z.enum(["compact", "comfortable"]).catch(fallback.density),
      hoursMode: z.enum(["working", "full"]).catch(fallback.hoursMode),
      showLegend: z.boolean().catch(fallback.showLegend),
      groupByGroup: z.boolean().catch(fallback.groupByGroup),
    })
    const parsed = schema.safeParse(JSON.parse(raw))
    return parsed.success ? parsed.data : { ...fallback }
  } catch {
    return { ...fallback }
  }
}

export function readCalendarViewSettings(
  storageKey: string | undefined,
  fallback: CalendarViewSettings = DEFAULT_CALENDAR_VIEW_SETTINGS,
): CalendarViewSettings {
  if (!storageKey || typeof window === "undefined") return { ...fallback }
  try {
    return parseCalendarViewSettings(window.localStorage.getItem(storageKey), fallback)
  } catch {
    return { ...fallback }
  }
}

export function writeCalendarViewSettings(
  storageKey: string | undefined,
  settings: CalendarViewSettings,
): void {
  if (!storageKey || typeof window === "undefined") return
  try {
    window.localStorage.setItem(storageKey, JSON.stringify(settings))
  } catch {
    // View settings are purely local UI convenience; ignore storage quota errors.
  }
}

/** Default legend items describing calendar surface regions. */
export const DEFAULT_CALENDAR_LEGEND: readonly CalendarLegendItem[] = [
  { id: "working", label: "Рабочая смена", swatch: "working" },
  { id: "off-hours", label: "Нерабочее время / перерыв", swatch: "off-hours" },
  { id: "common-free", label: "Общее свободное окно", swatch: "common-free" },
  { id: "restricted", label: "Занято (ограничен доступ)", swatch: "restricted" },
]
