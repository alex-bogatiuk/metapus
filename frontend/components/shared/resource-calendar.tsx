"use client"

import React, { useCallback, useEffect, useMemo, useRef } from "react"
import {
  AlertCircle,
  Columns3,
  Clock,
  Info,
  Keyboard,
  Layers,
  Loader2,
  Lock,
  Move,
  Rows3,
  SlidersHorizontal,
} from "lucide-react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Separator } from "@/components/ui/separator"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { useResourceCalendar } from "@/hooks/useResourceCalendar"
import {
  CALENDAR_SCALE_OPTIONS,
  DEFAULT_CALENDAR_LEGEND,
  formatIntervalSummary,
  formatSlotTime,
  packLaneEvents,
  projectIntervalToSpans,
  type CalendarDensity,
  type CalendarEvent,
  type CalendarEventChange,
  type CalendarHoursMode,
  type CalendarLegendItem,
  type CalendarOrientation,
  type CalendarResource,
  type CalendarScaleMinutes,
  type CalendarSlotSelection,
  type CalendarStatusCategory,
  type CalendarTone,
  type CalendarViewSettings,
  type CalendarWindow,
} from "@/lib/resource-calendar"
import { cn } from "@/lib/utils"

export interface ResourceCalendarProps {
  /** Period start (ISO UTC). */
  from: string
  /** Period end (ISO UTC). */
  to: string
  /** Display IANA timezone (e.g. "Europe/Moscow"). */
  timeZone: string
  /** Ordered list of resources to render as rows or columns. */
  resources: readonly CalendarResource[]
  /** Scheduled events across resources. */
  events: readonly CalendarEvent[]
  /** Highlighted common free windows (e.g. for currently selected resources). */
  commonFreeWindows?: readonly CalendarWindow[]
  /** Optional IDs of selected resources (renders checkboxes when onToggleResource is set). */
  selectedResourceIds?: readonly string[]
  /** Called when a resource selection checkbox is toggled. */
  onToggleResource?: (resourceId: string) => void
  /** Additional legend entries (e.g. domain status labels) merged with surface legend. */
  legendItems?: readonly CalendarLegendItem[]
  /** Disables drag, resize, keyboard move/resize, and slot creation. */
  readOnly?: boolean
  /** Loading overlay indicator. */
  loading?: boolean
  /** LocalStorage key for persisting client-only view settings. */
  storageKey?: string
  /** Optional initial view settings (used before any persisted preference exists). */
  initialSettings?: Partial<CalendarViewSettings>
  /**
   * Called when the user commits a move or resize (via pointer or keyboard).
   * Throwing or rejecting restores the event's previous position automatically.
   */
  onEventChange?: (change: CalendarEventChange) => Promise<void>
  /** Called on single click of an event (when not dragging). */
  onEventClick?: (event: CalendarEvent) => void
  /** Called on double click of an event. */
  onEventDoubleClick?: (event: CalendarEvent) => void
  /** Called when the user clicks or activates an empty time slot. */
  onSlotClick?: (slot: CalendarSlotSelection) => void
  /** Optional custom event body renderer (e.g. for configuration-specific badges). */
  renderEventContent?: (
    event: CalendarEvent,
    context: { compact: boolean; orientation: CalendarOrientation; timeZone: string },
  ) => React.ReactNode
  /** Optional sibling action buttons rendered inside the event card (never nested inside role="button"). */
  renderEventActions?: (event: CalendarEvent) => React.ReactNode
  /** Optional custom resource header content. */
  renderResourceHeader?: (
    resource: CalendarResource,
    context: { compact: boolean; orientation: CalendarOrientation },
  ) => React.ReactNode
  /** Empty state text when resources array is empty. */
  emptyMessage?: string
  className?: string
}

const TONE_DOT_CLASSES: Record<CalendarTone, string> = {
  blue: "bg-blue-500",
  emerald: "bg-emerald-500",
  amber: "bg-amber-500",
  violet: "bg-violet-500",
  rose: "bg-rose-500",
  slate: "bg-muted-foreground",
  info: "bg-info",
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
  neutral: "bg-muted-foreground",
}

const EVENT_TONE_CLASSES: Record<CalendarTone, string> = {
  blue: "border-blue-500/45 bg-blue-500/12 text-foreground hover:bg-blue-500/18",
  emerald: "border-emerald-500/45 bg-emerald-500/12 text-foreground hover:bg-emerald-500/18",
  amber: "border-amber-500/45 bg-amber-500/15 text-foreground hover:bg-amber-500/22",
  violet: "border-violet-500/45 bg-violet-500/12 text-foreground hover:bg-violet-500/18",
  rose: "border-rose-500/45 bg-rose-500/12 text-foreground hover:bg-rose-500/18",
  slate: "border-border bg-secondary text-secondary-foreground hover:bg-secondary/80",
  info: "border-info/45 bg-info/12 text-foreground hover:bg-info/18",
  success: "border-success/45 bg-success/12 text-foreground hover:bg-success/18",
  warning: "border-warning/45 bg-warning/15 text-foreground hover:bg-warning/22",
  destructive: "border-destructive/45 bg-destructive/12 text-foreground hover:bg-destructive/18",
  neutral: "border-border bg-secondary text-secondary-foreground hover:bg-secondary/80",
}

const STATUS_ACCENT_BAR_CLASSES: Record<CalendarStatusCategory, string> = {
  success: "bg-emerald-600 dark:bg-emerald-400",
  warning: "bg-amber-600 dark:bg-amber-400",
  danger: "bg-red-600 dark:bg-red-400",
  info: "bg-blue-600 dark:bg-blue-400",
  neutral: "bg-muted-foreground",
}

const LEGEND_SWATCH_CLASSES: Record<CalendarLegendItem["swatch"], string> = {
  working: "border border-border bg-background",
  "off-hours": "border border-border bg-muted/60",
  "common-free": "border border-emerald-500/50 bg-emerald-500/15",
  restricted: "border border-dashed border-muted-foreground/50 bg-muted/80",
  success: "border border-emerald-500/50 bg-emerald-500/20",
  warning: "border border-amber-500/50 bg-amber-500/20",
  danger: "border border-red-500/50 bg-red-500/20",
  info: "border border-blue-500/50 bg-blue-500/20",
  neutral: "border border-border bg-secondary",
}

const OFF_HOURS_HATCH_STYLE: React.CSSProperties = {
  backgroundImage:
    "repeating-linear-gradient(-45deg, transparent, transparent 5px, hsl(var(--muted-foreground) / 0.08) 5px, hsl(var(--muted-foreground) / 0.08) 10px)",
}

function getSlotSizePx(
  scaleMinutes: CalendarScaleMinutes,
  orientation: CalendarOrientation,
  density: CalendarDensity,
): number {
  if (orientation === "horizontal") {
    if (scaleMinutes === 15) return density === "compact" ? 36 : 48
    if (scaleMinutes === 30) return density === "compact" ? 54 : 72
    return density === "compact" ? 76 : 104
  }
  if (scaleMinutes === 15) return density === "compact" ? 26 : 34
  if (scaleMinutes === 30) return density === "compact" ? 34 : 46
  return density === "compact" ? 48 : 64
}

function findResourceLaneUnderPoint(clientX: number, clientY: number): string | undefined {
  if (typeof document === "undefined" || typeof document.elementsFromPoint !== "function") {
    return undefined
  }
  const els = document.elementsFromPoint(clientX, clientY)
  for (const el of els) {
    const lane = el.closest?.("[data-resource-lane-id]")
    const id = lane?.getAttribute("data-resource-lane-id")
    if (id) return id
  }
  return undefined
}

interface PointerSession {
  event: CalendarEvent
  mode: "move" | "resize-start" | "resize-end"
  startX: number
  startY: number
  slotPx: number
  lanePx: number
  activated: boolean
}

/**
 * Reusable platform ResourceCalendar component (P02).
 *
 * Supports time-scale switching (15/30/60 min), horizontal and vertical
 * orientation, density and visible-hours toggles, legend, pointer drag/resize,
 * full keyboard alternative controls, and automatic rollback on server error.
 * View settings are strictly local and never mutate schedule data.
 */
export function ResourceCalendar({
  from,
  to,
  timeZone,
  resources,
  events,
  commonFreeWindows = [],
  selectedResourceIds = [],
  onToggleResource,
  legendItems,
  readOnly = false,
  loading = false,
  storageKey,
  initialSettings,
  onEventChange,
  onEventClick,
  onEventDoubleClick,
  onSlotClick,
  renderEventContent,
  renderEventActions,
  renderResourceHeader,
  emptyMessage = "Нет доступных ресурсов за выбранный период.",
  className,
}: ResourceCalendarProps) {
  const cal = useResourceCalendar({
    from,
    to,
    timeZone,
    resources,
    events,
    readOnly,
    storageKey,
    initialSettings,
    onEventChange,
  })

  const { settings, timeline, displayedEvents, keyboardEdit, pointerDrag, pendingChange } = cal
  const compact = settings.density === "compact"
  const slotSizePx = getSlotSizePx(settings.scaleMinutes, settings.orientation, settings.density)
  const totalSlots = timeline.slots.length
  const trackTotalPx = Math.max(1, totalSlots * slotSizePx)

  const selectedSet = useMemo(() => new Set(selectedResourceIds), [selectedResourceIds])
  const resourceNameById = useMemo(
    () => new Map(resources.map(r => [r.id, r.name])),
    [resources],
  )

  const hasGroups = useMemo(() => {
    const groups = new Set(resources.map(r => r.group).filter(Boolean))
    return groups.size > 1
  }, [resources])

  const orderedSections = useMemo(() => {
    if (!settings.groupByGroup || !hasGroups) {
      return [{ group: null as string | null, items: resources }]
    }
    const map = new Map<string, CalendarResource[]>()
    for (const r of resources) {
      const key = r.group || "Прочие"
      const list = map.get(key)
      if (list) list.push(r)
      else map.set(key, [r])
    }
    return Array.from(map.entries()).map(([group, items]) => ({ group, items }))
  }, [hasGroups, resources, settings.groupByGroup])

  const packedByResource = useMemo(() => {
    const byRes = new Map<string, CalendarEvent[]>()
    for (const ev of displayedEvents) {
      const list = byRes.get(ev.resourceId)
      if (list) list.push(ev)
      else byRes.set(ev.resourceId, [ev])
    }
    const result = new Map<string, ReturnType<typeof packLaneEvents>>()
    for (const r of resources) {
      result.set(r.id, packLaneEvents(byRes.get(r.id) ?? []))
    }
    return result
  }, [displayedEvents, resources])

  const mergedLegend = useMemo(() => {
    if (!legendItems || legendItems.length === 0) return DEFAULT_CALENDAR_LEGEND
    const seen = new Set(DEFAULT_CALENDAR_LEGEND.map(item => item.id))
    return [
      ...DEFAULT_CALENDAR_LEGEND,
      ...legendItems.filter(item => !seen.has(item.id)),
    ]
  }, [legendItems])

  const commonSpans = useMemo(() => {
    if (selectedSet.size === 0 || commonFreeWindows.length === 0) return []
    return commonFreeWindows.flatMap(w => {
      const s = Date.parse(w.startsAt)
      const e = Date.parse(w.endsAt)
      return Number.isNaN(s) || Number.isNaN(e) ? [] : projectIntervalToSpans(s, e, timeline)
    })
  }, [commonFreeWindows, selectedSet.size, timeline])

  // ── Pointer drag & resize handling ────────────────────────────────────────
  const calendarRootRef = useRef<HTMLDivElement | null>(null)
  const pointerSessionRef = useRef<PointerSession | null>(null)
  const suppressNextClickRef = useRef(false)
  const lastKeyboardEventIdRef = useRef<string | null>(null)

  const keyboardTargetResourceId =
    keyboardEdit?.proposal?.toResourceId ?? keyboardEdit?.baseEvent.resourceId ?? null

  // Preserve keyboard focus when moving an event across resource lanes (which
  // remounts the event element inside the target lane) and after commit/rollback.
  useEffect(() => {
    if (keyboardEdit) {
      lastKeyboardEventIdRef.current = keyboardEdit.eventId
    }
    const targetId = keyboardEdit?.eventId ?? (pendingChange === null ? lastKeyboardEventIdRef.current : null)
    if (!targetId) return
    if (!keyboardEdit && pendingChange === null) {
      lastKeyboardEventIdRef.current = null
    }
    const root = calendarRootRef.current
    if (!root) return
    const safeId = targetId.replace(/\\/g, "\\\\").replace(/"/g, '\\"')
    const el = root.querySelector<HTMLElement>(`[data-calendar-event-id="${safeId}"]`)
    if (el && document.activeElement !== el) {
      el.focus({ preventScroll: false })
    }
  }, [keyboardEdit, keyboardTargetResourceId, pendingChange, settings.orientation])

  const beginPointerDrag = useCallback(
    (
      e: React.PointerEvent<HTMLElement>,
      event: CalendarEvent,
      mode: "move" | "resize-start" | "resize-end",
    ) => {
      if (e.button !== 0 || !cal.canEditEvent(event)) return
      e.stopPropagation()

      const laneEl = e.currentTarget.closest("[data-resource-lane-id]") as HTMLElement | null
      const laneRect = laneEl?.getBoundingClientRect()
      const measuredSlotPx =
        laneRect && totalSlots > 0
          ? (settings.orientation === "horizontal" ? laneRect.width : laneRect.height) / totalSlots
          : slotSizePx
      const measuredLanePx = laneRect
        ? settings.orientation === "horizontal"
          ? laneRect.height
          : laneRect.width
        : 64

      pointerSessionRef.current = {
        event,
        mode,
        startX: e.clientX,
        startY: e.clientY,
        slotPx: measuredSlotPx,
        lanePx: measuredLanePx,
        activated: mode !== "move",
      }

      if (mode !== "move") {
        e.preventDefault()
        cal.startPointerInteraction(event, mode, e.clientX, e.clientY)
      }
    },
    [cal, settings.orientation, slotSizePx, totalSlots],
  )

  useEffect(() => {
    const onPointerMove = (e: PointerEvent) => {
      const session = pointerSessionRef.current
      if (!session) return
      const dx = e.clientX - session.startX
      const dy = e.clientY - session.startY
      if (!session.activated) {
        if (Math.hypot(dx, dy) < 5) return
        session.activated = true
        cal.startPointerInteraction(session.event, session.mode, session.startX, session.startY)
      }
      const targetLane =
        session.mode === "move" ? findResourceLaneUnderPoint(e.clientX, e.clientY) : undefined
      cal.updatePointerInteraction(
        e.clientX,
        e.clientY,
        session.slotPx,
        session.lanePx,
        targetLane,
      )
    }

    const onPointerUp = () => {
      const session = pointerSessionRef.current
      if (!session) return
      pointerSessionRef.current = null
      if (session.activated) {
        suppressNextClickRef.current = true
        window.setTimeout(() => {
          suppressNextClickRef.current = false
        }, 0)
        cal.finishPointerInteraction()
      }
    }

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && pointerSessionRef.current) {
        pointerSessionRef.current = null
        cal.cancelPointerInteraction()
      }
    }

    window.addEventListener("pointermove", onPointerMove)
    window.addEventListener("pointerup", onPointerUp)
    window.addEventListener("pointercancel", onPointerUp)
    window.addEventListener("keydown", onKeyDown)
    return () => {
      window.removeEventListener("pointermove", onPointerMove)
      window.removeEventListener("pointerup", onPointerUp)
      window.removeEventListener("pointercancel", onPointerUp)
      window.removeEventListener("keydown", onKeyDown)
    }
  }, [cal])

  const handleEventClickInternal = useCallback(
    (event: CalendarEvent) => {
      if (suppressNextClickRef.current) return
      onEventClick?.(event)
    },
    [onEventClick],
  )

  const handleSlotActivate = useCallback(
    (resourceId: string, startMs: number, endMs: number) => {
      if (readOnly || !onSlotClick) return
      onSlotClick({
        resourceId,
        startsAt: new Date(startMs).toISOString(),
        endsAt: new Date(endMs).toISOString(),
      })
    },
    [onSlotClick, readOnly],
  )

  // Live preview label for active keyboard edit or pointer drag.
  const activeInteractionProposal = pointerDrag?.proposal ?? keyboardEdit?.proposal ?? null
  const activeInteractionEvent = pointerDrag?.baseEvent ?? keyboardEdit?.baseEvent ?? null

  const renderEventBlock = (
    event: CalendarEvent,
    startPercent: number,
    sizePercent: number,
    subLane: number,
    subLaneCount: number,
    orientation: CalendarOrientation,
  ) => {
    const editable = cal.canEditEvent(event)
    const isKeyboardEditing = keyboardEdit?.eventId === event.id
    const isDragging = pointerDrag?.eventId === event.id
    const isPending = pendingChange?.eventId === event.id
    const tone: CalendarTone = event.tone ?? "blue"

    const crossStart = (subLane / subLaneCount) * 100
    const crossSize = (1 / subLaneCount) * 100

    const posStyle: React.CSSProperties =
      orientation === "horizontal"
        ? {
            left: `calc(${startPercent}% + 1px)`,
            width: `calc(${sizePercent}% - 2px)`,
            top: `calc(${crossStart}% + 2px)`,
            height: `calc(${crossSize}% - 4px)`,
          }
        : {
            top: `calc(${startPercent}% + 1px)`,
            height: `calc(${sizePercent}% - 2px)`,
            left: `calc(${crossStart}% + 2px)`,
            width: `calc(${crossSize}% - 4px)`,
          }

    const resName = resourceNameById.get(event.resourceId) ?? event.resourceId
    const timeRangeText = `${formatSlotTime(Date.parse(event.startsAt), timeZone)}–${formatSlotTime(Date.parse(event.endsAt), timeZone)}`
    const ariaLabel = [
      event.title,
      resName,
      formatIntervalSummary(event.startsAt, event.endsAt, timeZone),
      event.statusLabel,
      event.restricted ? "Ограниченный доступ" : null,
      editable ? "Нажмите Enter для переноса и изменения интервала с клавиатуры" : "Только чтение",
    ]
      .filter(Boolean)
      .join(", ")

    const actions = renderEventActions ? renderEventActions(event) : null

    return (
      <div
        key={event.id}
        data-calendar-event-wrapper={event.id}
        data-event-resource-id={event.resourceId}
        data-event-starts-at={event.startsAt}
        data-event-ends-at={event.endsAt}
        data-editing={isKeyboardEditing || isDragging ? "true" : undefined}
        data-pending={isPending ? "true" : undefined}
        style={posStyle}
        className={cn(
          "group absolute z-10 flex select-none overflow-hidden rounded-md border text-left shadow-sm transition-colors",
          orientation === "horizontal" ? "flex-row items-center" : "flex-col",
          event.restricted
            ? "border-dashed border-muted-foreground/50 bg-muted/80 text-muted-foreground"
            : EVENT_TONE_CLASSES[tone],
          (isKeyboardEditing || isDragging) && "z-20 ring-2 ring-ring shadow-md",
          isPending && "z-20 opacity-80 ring-2 ring-primary/60",
        )}
      >
        {/* Status accent stripe */}
        {event.statusCategory && !event.restricted && (
          <span
            aria-hidden="true"
            className={cn(
              "pointer-events-none absolute",
              orientation === "horizontal"
                ? "inset-y-0 left-0 w-1"
                : "inset-x-0 top-0 h-1",
              STATUS_ACCENT_BAR_CLASSES[event.statusCategory],
            )}
          />
        )}

        {/* Start resize handle */}
        {editable && (
          <div
            data-resize-handle="start"
            data-resize-event-id={event.id}
            aria-hidden="true"
            onPointerDown={e => beginPointerDrag(e, event, "resize-start")}
            className={cn(
              "absolute z-20 transition-colors hover:bg-primary/40",
              orientation === "horizontal"
                ? "inset-y-0 left-0 w-2 cursor-ew-resize"
                : "inset-x-0 top-0 h-2 cursor-ns-resize",
            )}
          />
        )}

        {/* Primary interactive event surface (drag + keyboard move/resize) */}
        <div
          role="button"
          tabIndex={0}
          aria-label={ariaLabel}
          aria-pressed={isKeyboardEditing || undefined}
          aria-busy={isPending || undefined}
          data-calendar-event-id={event.id}
          data-event-resource-id={event.resourceId}
          data-event-starts-at={event.startsAt}
          data-event-ends-at={event.endsAt}
          data-editing={isKeyboardEditing || isDragging ? "true" : undefined}
          data-pending={isPending ? "true" : undefined}
          onPointerDown={e => beginPointerDrag(e, event, "move")}
          onClick={() => handleEventClickInternal(event)}
          onDoubleClick={() => onEventDoubleClick?.(event)}
          onKeyDown={e => cal.handleEventKeyDown(event, e)}
          className={cn(
            "min-w-0 flex-1 overflow-hidden focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
            orientation === "horizontal" ? "flex h-full flex-col justify-center px-2 py-0.5" : "flex w-full flex-col px-2 py-1",
            orientation === "horizontal" && event.statusCategory && !event.restricted && "pl-2.5",
            orientation === "vertical" && event.statusCategory && !event.restricted && "pt-1.5",
            editable ? "cursor-grab active:cursor-grabbing" : "cursor-default",
          )}
        >
          {renderEventContent ? (
            renderEventContent(event, { compact, orientation, timeZone })
          ) : (
            <>
              <div className="flex items-center gap-1 truncate text-xs font-medium leading-tight">
                {isPending && <Loader2 className="h-3 w-3 shrink-0 animate-spin" />}
                {event.restricted && <Lock className="h-3 w-3 shrink-0" />}
                <span className="truncate">{event.title}</span>
              </div>
              <div className="flex items-center gap-1.5 truncate text-[11px] leading-tight text-muted-foreground tabular-nums">
                <span>{timeRangeText}</span>
                {event.statusLabel && !event.restricted && (
                  <span className="truncate">· {event.statusLabel}</span>
                )}
                {event.units && event.units > 1 && <span>· ×{event.units}</span>}
              </div>
              {!compact && event.subtitle && !event.restricted && (
                <div className="truncate text-[11px] leading-tight text-muted-foreground">
                  {event.subtitle}
                </div>
              )}
            </>
          )}
        </div>

        {/* Sibling action slot (never nested inside role="button") */}
        {actions && (
          <div
            className={cn(
              "relative z-20 shrink-0",
              orientation === "horizontal" ? "pr-2.5" : "flex justify-end px-1.5 pb-1.5",
            )}
            onPointerDown={e => e.stopPropagation()}
          >
            {actions}
          </div>
        )}

        {/* End resize handle */}
        {editable && (
          <div
            data-resize-handle="end"
            data-resize-event-id={event.id}
            aria-hidden="true"
            onPointerDown={e => beginPointerDrag(e, event, "resize-end")}
            className={cn(
              "absolute z-20 transition-colors hover:bg-primary/40",
              orientation === "horizontal"
                ? "inset-y-0 right-0 w-2 cursor-ew-resize"
                : "inset-x-0 bottom-0 h-2 cursor-ns-resize",
            )}
          />
        )}
      </div>
    )
  }

  const renderResourceTitleCell = (res: CalendarResource, orientation: CalendarOrientation) => {
    const checked = selectedSet.has(res.id)
    const tone: CalendarTone = res.tone ?? "blue"

    if (renderResourceHeader) {
      return renderResourceHeader(res, { compact, orientation })
    }

    return (
      <div className="flex items-start gap-2 min-w-0">
        {onToggleResource && (
          <Checkbox
            id={`rc-select-${res.id}`}
            checked={checked}
            aria-label={`Выбрать ресурс ${res.name}`}
            onCheckedChange={() => onToggleResource(res.id)}
            className="mt-0.5 shrink-0"
          />
        )}
        <div className="min-w-0 flex-1 space-y-0.5">
          <div className="flex items-center gap-1.5 min-w-0">
            <span
              aria-hidden="true"
              className={cn("h-2.5 w-2.5 shrink-0 rounded-full", TONE_DOT_CLASSES[tone])}
            />
            <span className="truncate text-xs font-semibold text-foreground" title={res.name}>
              {res.name}
            </span>
          </div>
          {(res.subtitle || res.code || res.capacity > 1) && (
            <div className="flex flex-wrap items-center gap-1 text-[11px] text-muted-foreground">
              {res.subtitle && <span className="truncate">{res.subtitle}</span>}
              {res.capacity > 1 && (
                <Badge variant="secondary" className="h-4 px-1 text-[10px] font-normal">
                  ×{res.capacity}
                </Badge>
              )}
            </div>
          )}
          {!compact && res.badges && res.badges.length > 0 && (
            <div className="flex flex-wrap gap-1 pt-0.5">
              {res.badges.slice(0, 3).map(b => (
                <Badge key={b} variant="outline" className="h-4 px-1 text-[10px] font-normal">
                  {b}
                </Badge>
              ))}
              {res.badges.length > 3 && (
                <span className="text-[10px] text-muted-foreground">+{res.badges.length - 3}</span>
              )}
            </div>
          )}
        </div>
      </div>
    )
  }

  const renderLaneTrackContent = (res: CalendarResource, orientation: CalendarOrientation) => {
    const packed = packedByResource.get(res.id) ?? { items: [], laneCount: 1 }
    const workingSpans = res.workingWindows.flatMap(w => {
      const s = Date.parse(w.startsAt)
      const e = Date.parse(w.endsAt)
      return Number.isNaN(s) || Number.isNaN(e) ? [] : projectIntervalToSpans(s, e, timeline)
    })
    const showCommon = selectedSet.has(res.id) && commonSpans.length > 0

    return (
      <>
        {/* Working shift regions over off-hours hatch */}
        {workingSpans.map((span, idx) => (
          <div
            key={`work-${idx}`}
            aria-hidden="true"
            data-working-window="true"
            style={
              orientation === "horizontal"
                ? { left: `${span.startPercent}%`, width: `${span.sizePercent}%`, top: 0, bottom: 0 }
                : { top: `${span.startPercent}%`, height: `${span.sizePercent}%`, left: 0, right: 0 }
            }
            className="pointer-events-none absolute bg-background"
          />
        ))}

        {/* Common free windows highlight for selected resources */}
        {showCommon &&
          commonSpans.map((span, idx) => (
            <div
              key={`common-${idx}`}
              aria-hidden="true"
              data-common-free="true"
              style={
                orientation === "horizontal"
                  ? { left: `${span.startPercent}%`, width: `${span.sizePercent}%`, top: 0, bottom: 0 }
                  : { top: `${span.startPercent}%`, height: `${span.sizePercent}%`, left: 0, right: 0 }
              }
              className={cn(
                "pointer-events-none absolute bg-emerald-500/12",
                orientation === "horizontal"
                  ? "border-y border-emerald-500/35"
                  : "border-x border-emerald-500/35",
              )}
            />
          ))}

        {/* Interactive slot grid lines & click targets */}
        <div
          className={cn(
            "absolute inset-0 flex",
            orientation === "horizontal" ? "flex-row" : "flex-col",
          )}
        >
          {timeline.slots.map(slot => (
            <button
              key={slot.index}
              type="button"
              tabIndex={-1}
              disabled={readOnly || !onSlotClick}
              data-calendar-slot={`${res.id}:${slot.index}`}
              aria-label={`Слот ${res.name}, ${slot.dayKey} ${slot.label}`}
              onClick={() => handleSlotActivate(res.id, slot.startMs, slot.endMs)}
              style={
                orientation === "horizontal"
                  ? { width: `${slotSizePx}px`, minWidth: `${slotSizePx}px` }
                  : { height: `${slotSizePx}px`, minHeight: `${slotSizePx}px` }
              }
              className={cn(
                "shrink-0 bg-transparent transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring",
                orientation === "horizontal"
                  ? cn(
                      "h-full border-r",
                      slot.isDayStart && slot.index > 0
                        ? "border-l-2 border-l-border border-r-border/40"
                        : slot.isHourStart
                          ? "border-r-border/40"
                          : "border-r-border/25",
                    )
                  : cn(
                      "w-full border-b",
                      slot.isDayStart && slot.index > 0
                        ? "border-t-2 border-t-border border-b-border/40"
                        : slot.isHourStart
                          ? "border-b-border/40"
                          : "border-b-border/25",
                    ),
                !readOnly && onSlotClick && "cursor-pointer hover:bg-primary/5",
              )}
            />
          ))}
        </div>

        {/* Event blocks */}
        {packed.items.map(item => {
          const spans = projectIntervalToSpans(item.startMs, item.endMs, timeline)
          if (spans.length === 0) return null
          const primary = spans[0]
          const last = spans[spans.length - 1]
          const totalSize = last.startPercent + last.sizePercent - primary.startPercent
          return renderEventBlock(
            item.event,
            primary.startPercent,
            Math.max(totalSize, (1 / Math.max(1, totalSlots)) * 100 * 0.4),
            item.subLane,
            item.subLaneCount,
            orientation,
          )
        })}
      </>
    )
  }

  return (
    <div
      ref={calendarRootRef}
      data-testid="resource-calendar"
      data-orientation={settings.orientation}
      data-scale-minutes={settings.scaleMinutes}
      data-hours-mode={settings.hoursMode}
      data-density={settings.density}
      className={cn("flex flex-col gap-2.5", className)}
    >
      {/* Screen reader live announcements */}
      <div role="status" aria-live="polite" aria-atomic="true" className="sr-only">
        {cal.announcement}
      </div>

      {/* View toolbar: display settings only (never mutates schedule) */}
      <div
        role="toolbar"
        aria-label="Настройки отображения календаря"
        className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2"
      >
        <div className="flex flex-wrap items-center gap-2">
          {/* Scale */}
          <div className="flex items-center gap-1.5">
            <span className="text-xs text-muted-foreground">Масштаб:</span>
            <ToggleGroup
              type="single"
              size="sm"
              variant="outline"
              value={String(settings.scaleMinutes)}
              aria-label="Масштаб сетки"
              onValueChange={val => {
                if (val === "15" || val === "30" || val === "60") {
                  cal.updateSettings({ scaleMinutes: Number(val) as CalendarScaleMinutes })
                }
              }}
            >
              {CALENDAR_SCALE_OPTIONS.map(mins => (
                <ToggleGroupItem
                  key={mins}
                  value={String(mins)}
                  className="h-7 px-2 text-xs tabular-nums"
                  aria-label={`${mins} минут`}
                >
                  {mins} мин
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
          </div>

          <Separator orientation="vertical" className="hidden h-5 sm:block" />

          {/* Orientation */}
          <div className="flex items-center gap-1.5">
            <span className="text-xs text-muted-foreground">Ориентация:</span>
            <ToggleGroup
              type="single"
              size="sm"
              variant="outline"
              value={settings.orientation}
              aria-label="Ориентация календаря"
              onValueChange={val => {
                if (val === "horizontal" || val === "vertical") {
                  cal.updateSettings({ orientation: val as CalendarOrientation })
                }
              }}
            >
              <ToggleGroupItem
                value="horizontal"
                className="h-7 gap-1 px-2 text-xs"
                aria-label="Ресурсы по строкам"
              >
                <Rows3 className="h-3.5 w-3.5" />
                По строкам
              </ToggleGroupItem>
              <ToggleGroupItem
                value="vertical"
                className="h-7 gap-1 px-2 text-xs"
                aria-label="Ресурсы по колонкам"
              >
                <Columns3 className="h-3.5 w-3.5" />
                По колонкам
              </ToggleGroupItem>
            </ToggleGroup>
          </div>

          <Separator orientation="vertical" className="hidden h-5 md:block" />

          {/* Visible hours */}
          <ToggleGroup
            type="single"
            size="sm"
            variant="outline"
            value={settings.hoursMode}
            aria-label="Отображаемые часы"
            onValueChange={val => {
              if (val === "working" || val === "full") {
                cal.updateSettings({ hoursMode: val as CalendarHoursMode })
              }
            }}
          >
            <ToggleGroupItem value="working" className="h-7 px-2 text-xs">
              Рабочие часы
            </ToggleGroupItem>
            <ToggleGroupItem value="full" className="h-7 px-2 text-xs">
              24 ч
            </ToggleGroupItem>
          </ToggleGroup>

          {/* Density */}
          <ToggleGroup
            type="single"
            size="sm"
            variant="outline"
            value={settings.density}
            aria-label="Плотность отображения"
            onValueChange={val => {
              if (val === "compact" || val === "comfortable") {
                cal.updateSettings({ density: val as CalendarDensity })
              }
            }}
          >
            <ToggleGroupItem value="comfortable" className="h-7 px-2 text-xs">
              Обычный
            </ToggleGroupItem>
            <ToggleGroupItem value="compact" className="h-7 px-2 text-xs">
              Компактный
            </ToggleGroupItem>
          </ToggleGroup>

          {hasGroups && (
            <Button
              type="button"
              variant={settings.groupByGroup ? "secondary" : "outline"}
              size="sm"
              aria-pressed={settings.groupByGroup}
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => cal.updateSettings({ groupByGroup: !settings.groupByGroup })}
            >
              <Layers className="h-3.5 w-3.5" />
              Группы
            </Button>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          <Badge variant="outline" className="h-7 gap-1 font-normal text-xs tabular-nums">
            <Clock className="h-3 w-3" />
            {timeZone}
          </Badge>

          <Button
            type="button"
            variant={settings.showLegend ? "secondary" : "outline"}
            size="sm"
            aria-pressed={settings.showLegend}
            className="h-7 gap-1 px-2 text-xs"
            onClick={() => cal.updateSettings({ showLegend: !settings.showLegend })}
          >
            <SlidersHorizontal className="h-3.5 w-3.5" />
            Легенда
          </Button>

          {!readOnly && onEventChange && (
            <Popover>
              <PopoverTrigger asChild>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 gap-1 px-2 text-xs text-muted-foreground"
                  aria-label="Управление с клавиатуры"
                >
                  <Keyboard className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">Клавиатура</span>
                </Button>
              </PopoverTrigger>
              <PopoverContent align="end" className="w-80 text-xs space-y-2">
                <div className="font-semibold text-foreground">Управление календарём с клавиатуры</div>
                <ul className="space-y-1 text-muted-foreground">
                  <li>
                    <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">Tab</kbd> — переход между событиями
                  </li>
                  <li>
                    <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">Enter</kbd> / <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">Пробел</kbd> — начать перенос
                  </li>
                  <li>
                    <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">← ↑ ↓ →</kbd> — сдвиг по времени или на другой ресурс
                  </li>
                  <li>
                    <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">Shift + стрелка</kbd> — изменить окончание интервала
                  </li>
                  <li>
                    <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">Alt + стрелка</kbd> — изменить начало интервала
                  </li>
                  <li>
                    <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">Enter</kbd> — применить · <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[11px]">Esc</kbd> — отменить
                  </li>
                </ul>
              </PopoverContent>
            </Popover>
          )}
        </div>
      </div>

      {/* Legend */}
      {settings.showLegend && (
        <div
          data-testid="calendar-legend"
          aria-label="Легенда календаря"
          className="flex flex-wrap items-center gap-x-4 gap-y-1.5 rounded-lg border bg-card/60 px-3 py-1.5 text-xs text-muted-foreground"
        >
          <span className="flex items-center gap-1 font-medium text-foreground">
            <Info className="h-3.5 w-3.5" />
            Легенда:
          </span>
          {mergedLegend.map(item => (
            <span key={item.id} className="inline-flex items-center gap-1.5" title={item.description}>
              <span
                aria-hidden="true"
                style={item.swatch === "off-hours" ? OFF_HOURS_HATCH_STYLE : undefined}
                className={cn("inline-block h-3 w-4 rounded-sm", LEGEND_SWATCH_CLASSES[item.swatch])}
              />
              <span>{item.label}</span>
            </span>
          ))}
        </div>
      )}

      {/* Keyboard edit mode status bar */}
      {keyboardEdit && (
        <div
          data-testid="calendar-keyboard-bar"
          className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/50 bg-primary/5 px-3 py-2 text-xs"
        >
          <div className="flex flex-wrap items-center gap-2">
            <Move className="h-3.5 w-3.5 text-primary" />
            <span className="font-medium text-foreground">
              Перемещение «{keyboardEdit.baseEvent.title}»:
            </span>
            <Badge variant="secondary" className="tabular-nums">
              {resourceNameById.get(
                keyboardEdit.proposal?.toResourceId ?? keyboardEdit.baseEvent.resourceId,
              ) ?? keyboardEdit.baseEvent.resourceId}
              {" · "}
              {formatIntervalSummary(
                keyboardEdit.proposal?.startsAt ?? keyboardEdit.baseEvent.startsAt,
                keyboardEdit.proposal?.endsAt ?? keyboardEdit.baseEvent.endsAt,
                timeZone,
              )}
            </Badge>
            <span className="text-muted-foreground">
              Стрелки — перенос, Shift+стрелка — конец, Alt+стрелка — начало
            </span>
          </div>
          <div className="flex items-center gap-1.5">
            <Button
              type="button"
              size="sm"
              className="h-7 px-2.5 text-xs"
              disabled={!keyboardEdit.proposal}
              onClick={() => {
                const prop = keyboardEdit.proposal
                cal.cancelKeyboardEdit()
                if (prop) void cal.commitChange(prop)
              }}
            >
              Применить
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 px-2.5 text-xs"
              onClick={cal.cancelKeyboardEdit}
            >
              Отмена (Esc)
            </Button>
          </div>
        </div>
      )}

      {/* Pointer drag live indicator */}
      {pointerDrag && activeInteractionProposal && activeInteractionEvent && !keyboardEdit && (
        <div
          data-testid="calendar-drag-preview"
          className="flex items-center gap-2 rounded-lg border border-primary/40 bg-primary/5 px-3 py-1.5 text-xs"
        >
          <Move className="h-3.5 w-3.5 text-primary" />
          <span className="font-medium">{activeInteractionEvent.title}</span>
          <span className="text-muted-foreground">→</span>
          <Badge variant="secondary" className="tabular-nums">
            {resourceNameById.get(activeInteractionProposal.toResourceId) ??
              activeInteractionProposal.toResourceId}
            {" · "}
            {formatIntervalSummary(
              activeInteractionProposal.startsAt,
              activeInteractionProposal.endsAt,
              timeZone,
            )}
          </Badge>
        </div>
      )}

      {/* Server rollback / rejection error */}
      {cal.changeError && (
        <Alert variant="destructive" data-testid="calendar-change-error">
          <AlertCircle className="h-4 w-4" />
          <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
            <span>
              {cal.changeError} — прежнее положение восстановлено.
            </span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-6 px-2 text-xs"
              onClick={() => cal.setChangeError(null)}
            >
              Скрыть
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {/* Calendar surface */}
      {resources.length === 0 ? (
        <div className="rounded-lg border bg-card py-10 text-center text-sm text-muted-foreground">
          {loading ? "Загрузка расписания…" : emptyMessage}
        </div>
      ) : settings.orientation === "horizontal" ? (
        /* ── HORIZONTAL ORIENTATION (Resources as rows, time across columns) ── */
        <div className="relative overflow-auto rounded-lg border bg-card">
          {loading && (
            <div className="pointer-events-none absolute right-3 top-2 z-30 flex items-center gap-1.5 rounded-md border bg-background/90 px-2 py-1 text-xs text-muted-foreground shadow-sm">
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              Обновление…
            </div>
          )}

          <div style={{ minWidth: `${224 + trackTotalPx}px` }}>
            {/* Sticky time header */}
            <div className="sticky top-0 z-20 flex border-b bg-card">
              <div className="sticky left-0 z-30 flex w-56 shrink-0 items-center border-r bg-card px-3 py-2 text-xs font-semibold text-muted-foreground">
                Ресурсы ({resources.length})
              </div>
              <div className="flex flex-col" style={{ width: `${trackTotalPx}px` }}>
                {/* Day bands */}
                <div className="flex border-b bg-muted/40">
                  {timeline.days.map(day => (
                    <div
                      key={day.dateKey}
                      style={{ width: `${day.slotCount * slotSizePx}px` }}
                      className="shrink-0 truncate border-r px-2 py-1 text-xs font-semibold text-foreground"
                    >
                      {day.label}
                    </div>
                  ))}
                </div>
                {/* Slot ticks */}
                <div className="flex bg-muted/20">
                  {timeline.slots.map(slot => (
                    <div
                      key={slot.index}
                      style={{ width: `${slotSizePx}px`, minWidth: `${slotSizePx}px` }}
                      className={cn(
                        "shrink-0 border-r px-1 py-1 text-[11px] tabular-nums",
                        slot.isHourStart
                          ? "font-medium text-foreground"
                          : "text-muted-foreground/80",
                      )}
                    >
                      {slot.isHourStart || settings.scaleMinutes === 60
                        ? slot.label
                        : slot.shortLabel}
                    </div>
                  ))}
                </div>
              </div>
            </div>

            {/* Resource rows */}
            {orderedSections.map(section => (
              <React.Fragment key={section.group ?? "__all__"}>
                {section.group && (
                  <div className="flex border-b bg-muted/40">
                    <div className="sticky left-0 z-20 w-56 shrink-0 border-r bg-muted/60 px-3 py-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                      {section.group}
                    </div>
                    <div style={{ width: `${trackTotalPx}px` }} className="bg-muted/30" />
                  </div>
                )}

                {section.items.map(res => {
                  const packed = packedByResource.get(res.id) ?? { items: [], laneCount: 1 }
                  const subLaneHeight = compact ? 40 : 52
                  const rowHeight = Math.max(compact ? 48 : 62, packed.laneCount * subLaneHeight)
                  const selected = selectedSet.has(res.id)

                  return (
                    <div
                      key={res.id}
                      data-resource-row={res.id}
                      className={cn(
                        "flex border-b last:border-b-0",
                        selected && "bg-primary/[0.02]",
                      )}
                    >
                      {/* Sticky resource header */}
                      <div
                        className={cn(
                          "sticky left-0 z-20 flex w-56 shrink-0 flex-col justify-center border-r bg-card px-3 py-2",
                          selected && "border-l-2 border-l-primary",
                        )}
                      >
                        {renderResourceTitleCell(res, "horizontal")}
                      </div>

                      {/* Timeline track */}
                      <div
                        data-resource-lane-id={res.id}
                        style={{
                          width: `${trackTotalPx}px`,
                          height: `${rowHeight}px`,
                          ...OFF_HOURS_HATCH_STYLE,
                        }}
                        className="relative shrink-0 bg-muted/40"
                      >
                        {renderLaneTrackContent(res, "horizontal")}
                      </div>
                    </div>
                  )
                })}
              </React.Fragment>
            ))}
          </div>
        </div>
      ) : (
        /* ── VERTICAL ORIENTATION (Resources as columns, time down rows) ── */
        <div className="relative max-h-[70vh] overflow-auto rounded-lg border bg-card">
          {loading && (
            <div className="pointer-events-none absolute right-3 top-2 z-30 flex items-center gap-1.5 rounded-md border bg-background/90 px-2 py-1 text-xs text-muted-foreground shadow-sm">
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              Обновление…
            </div>
          )}

          <div
            className="flex flex-col"
            style={{ minWidth: `${76 + resources.length * (compact ? 180 : 220)}px` }}
          >
            {/* Sticky resource columns header */}
            <div className="sticky top-0 z-20 flex border-b bg-card">
              <div className="sticky left-0 z-30 flex w-[76px] shrink-0 items-center justify-center border-r bg-card px-2 py-2 text-[11px] font-semibold text-muted-foreground">
                Время
              </div>
              {orderedSections.map(section =>
                section.items.map(res => {
                  const selected = selectedSet.has(res.id)
                  return (
                    <div
                      key={res.id}
                      style={{ minWidth: `${compact ? 180 : 220}px` }}
                      className={cn(
                        "flex-1 border-r bg-card px-2.5 py-2 last:border-r-0",
                        selected && "border-t-2 border-t-primary",
                      )}
                    >
                      {section.group && (
                        <div className="mb-0.5 truncate text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
                          {section.group}
                        </div>
                      )}
                      {renderResourceTitleCell(res, "vertical")}
                    </div>
                  )
                }),
              )}
            </div>

            {/* Body: sticky time gutter + resource columns */}
            <div className="flex" style={{ height: `${trackTotalPx}px` }}>
              {/* Sticky left time gutter */}
              <div className="sticky left-0 z-20 flex w-[76px] shrink-0 flex-col border-r bg-card">
                {timeline.slots.map(slot => (
                  <div
                    key={slot.index}
                    style={{ height: `${slotSizePx}px`, minHeight: `${slotSizePx}px` }}
                    className={cn(
                      "flex shrink-0 flex-col justify-start border-b px-1.5 pt-0.5 text-right text-[11px] leading-tight tabular-nums",
                      slot.isDayStart && slot.index > 0 && "border-t-2 border-t-border",
                      slot.isHourStart
                        ? "font-medium text-foreground"
                        : "text-muted-foreground/75",
                    )}
                  >
                    {slot.isDayStart && timeline.days.length > 1 && (
                      <span className="truncate text-[10px] font-semibold text-primary">
                        {slot.dayKey.slice(5)}
                      </span>
                    )}
                    <span>{slot.label}</span>
                  </div>
                ))}
              </div>

              {/* Resource columns */}
              {orderedSections.map(section =>
                section.items.map(res => (
                  <div
                    key={res.id}
                    data-resource-lane-id={res.id}
                    style={{
                      minWidth: `${compact ? 180 : 220}px`,
                      height: `${trackTotalPx}px`,
                      ...OFF_HOURS_HATCH_STYLE,
                    }}
                    className="relative flex-1 border-r bg-muted/40 last:border-r-0"
                  >
                    {renderLaneTrackContent(res, "vertical")}
                  </div>
                )),
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
