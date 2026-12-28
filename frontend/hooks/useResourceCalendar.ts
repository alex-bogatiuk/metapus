"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  DEFAULT_CALENDAR_VIEW_SETTINGS,
  applyChangeToEvents,
  applyKeyboardEditKey,
  buildCalendarTimeline,
  computeMoveProposal,
  computeResizeProposal,
  formatIntervalSummary,
  readCalendarViewSettings,
  writeCalendarViewSettings,
  type CalendarEvent,
  type CalendarEventChange,
  type CalendarResource,
  type CalendarViewSettings,
} from "@/lib/resource-calendar"

export interface UseResourceCalendarOptions {
  from: string
  to: string
  timeZone: string
  resources: readonly CalendarResource[]
  events: readonly CalendarEvent[]
  readOnly?: boolean
  storageKey?: string
  initialSettings?: Partial<CalendarViewSettings>
  onEventChange?: (change: CalendarEventChange) => Promise<void>
}

export interface PointerInteractionState {
  eventId: string
  mode: "move" | "resize-start" | "resize-end"
  startClientX: number
  startClientY: number
  baseEvent: CalendarEvent
  proposal: CalendarEventChange | null
}

export interface KeyboardEditState {
  eventId: string
  baseEvent: CalendarEvent
  proposal: CalendarEventChange | null
}

/**
 * Manages client-only calendar view settings, pointer drag/resize interactions,
 * alternative keyboard move/resize mode, and optimistic commit with automatic
 * rollback on server error.
 */
export function useResourceCalendar({
  from,
  to,
  timeZone,
  resources,
  events,
  readOnly = false,
  storageKey,
  initialSettings,
  onEventChange,
}: UseResourceCalendarOptions) {
  const defaultSettings = useMemo<CalendarViewSettings>(
    () => ({ ...DEFAULT_CALENDAR_VIEW_SETTINGS, ...initialSettings }),
    [initialSettings],
  )

  const [settings, setSettingsState] = useState<CalendarViewSettings>(() =>
    readCalendarViewSettings(storageKey, defaultSettings),
  )

  const updateSettings = useCallback(
    (patch: Partial<CalendarViewSettings>) => {
      setSettingsState(prev => {
        const next: CalendarViewSettings = { ...prev, ...patch }
        writeCalendarViewSettings(storageKey, next)
        return next
      })
    },
    [storageKey],
  )

  const resetSettings = useCallback(() => {
    setSettingsState(defaultSettings)
    writeCalendarViewSettings(storageKey, defaultSettings)
  }, [defaultSettings, storageKey])

  // Optimistic in-flight change: cleared immediately on success (when parent
  // reloads fresh data) OR on error (strict rollback to server state).
  const [pendingChange, setPendingChange] = useState<CalendarEventChange | null>(null)
  const [changeError, setChangeError] = useState<string | null>(null)
  const [announcement, setAnnouncement] = useState<string>("")

  // Active keyboard move/resize session (ref mirrors state so commit/cancel never runs side effects inside state updaters).
  const [keyboardEdit, setKeyboardEdit] = useState<KeyboardEditState | null>(null)
  const keyboardEditRef = useRef<KeyboardEditState | null>(null)
  // Active pointer drag/resize session.
  const [pointerDrag, setPointerDrag] = useState<PointerInteractionState | null>(null)
  const pointerDragRef = useRef<PointerInteractionState | null>(null)

  const setKeyboardEditSynced = useCallback((next: KeyboardEditState | null) => {
    keyboardEditRef.current = next
    setKeyboardEdit(next)
  }, [])

  const setPointerDragSynced = useCallback((next: PointerInteractionState | null) => {
    pointerDragRef.current = next
    setPointerDrag(next)
  }, [])

  const resourceIds = useMemo(() => resources.map(r => r.id), [resources])
  const resourceNameById = useMemo(
    () => new Map(resources.map(r => [r.id, r.name])),
    [resources],
  )

  // Clear stale keyboard/pointer sessions if readOnly flips on.
  useEffect(() => {
    if (readOnly) {
      setKeyboardEditSynced(null)
      setPointerDragSynced(null)
    }
  }, [readOnly, setKeyboardEditSynced, setPointerDragSynced])

  const activeProposal: CalendarEventChange | null =
    pointerDrag?.proposal ?? keyboardEdit?.proposal ?? pendingChange

  const displayedEvents = useMemo(
    () => applyChangeToEvents(events, activeProposal),
    [events, activeProposal],
  )

  const timeline = useMemo(
    () =>
      buildCalendarTimeline({
        from,
        to,
        timeZone,
        scaleMinutes: settings.scaleMinutes,
        hoursMode: settings.hoursMode,
        resources,
        events: displayedEvents,
      }),
    [from, to, timeZone, settings.scaleMinutes, settings.hoursMode, resources, displayedEvents],
  )

  const commitInFlightRef = useRef(false)

  const commitChange = useCallback(
    async (change: CalendarEventChange | null) => {
      if (!change || readOnly || !onEventChange) return
      if (commitInFlightRef.current) return
      commitInFlightRef.current = true
      setPendingChange(change)
      setChangeError(null)
      const targetName = resourceNameById.get(change.toResourceId) ?? change.toResourceId
      setAnnouncement(
        `Сохранение изменения: ${targetName}, ${formatIntervalSummary(change.startsAt, change.endsAt, timeZone)}`,
      )
      try {
        await onEventChange(change)
        setAnnouncement(
          `Интервал обновлён: ${targetName}, ${formatIntervalSummary(change.startsAt, change.endsAt, timeZone)}`,
        )
      } catch (err) {
        const message =
          err instanceof Error && err.message
            ? err.message
            : "Сервер отклонил изменение, прежнее положение восстановлено"
        setChangeError(message)
        const prevName = resourceNameById.get(change.fromResourceId) ?? change.fromResourceId
        setAnnouncement(
          `Изменение отклонено: ${message}. Восстановлено прежнее положение: ${prevName}, ${formatIntervalSummary(change.previousStartsAt, change.previousEndsAt, timeZone)}`,
        )
      } finally {
        commitInFlightRef.current = false
        setPendingChange(null)
      }
    },
    [onEventChange, readOnly, resourceNameById, timeZone],
  )

  const canEditEvent = useCallback(
    (event: CalendarEvent): boolean => {
      if (readOnly || !onEventChange || pendingChange !== null) return false
      if (event.restricted) return false
      return event.editable !== false
    },
    [onEventChange, pendingChange, readOnly],
  )

  // ── Keyboard edit mode ────────────────────────────────────────────────────

  const startKeyboardEdit = useCallback(
    (event: CalendarEvent) => {
      if (!canEditEvent(event)) return
      setChangeError(null)
      setPointerDragSynced(null)
      setKeyboardEditSynced({ eventId: event.id, baseEvent: event, proposal: null })
      const resName = resourceNameById.get(event.resourceId) ?? event.resourceId
      setAnnouncement(
        `Режим перемещения для «${event.title}» (${resName}, ${formatIntervalSummary(event.startsAt, event.endsAt, timeZone)}). Стрелки — перенос, Shift+стрелка — длительность, Alt+стрелка — начало, Enter — применить, Esc — отмена.`,
      )
    },
    [canEditEvent, resourceNameById, setKeyboardEditSynced, setPointerDragSynced, timeZone],
  )

  const cancelKeyboardEdit = useCallback(() => {
    const prev = keyboardEditRef.current
    if (!prev) return
    setKeyboardEditSynced(null)
    setAnnouncement(`Перемещение «${prev.baseEvent.title}» отменено, прежнее положение сохранено.`)
  }, [setKeyboardEditSynced])

  const handleEventKeyDown = useCallback(
    (event: CalendarEvent, e: React.KeyboardEvent<HTMLElement>) => {
      const currentEdit = keyboardEditRef.current
      const isEditingThis = currentEdit?.eventId === event.id

      if (!isEditingThis) {
        if ((e.key === "Enter" || e.key === " " || e.key === "m" || e.key === "M") && canEditEvent(event)) {
          e.preventDefault()
          e.stopPropagation()
          startKeyboardEdit(event)
        }
        return
      }

      if (e.key === "Escape") {
        e.preventDefault()
        e.stopPropagation()
        cancelKeyboardEdit()
        return
      }

      if (e.key === "Enter") {
        e.preventDefault()
        e.stopPropagation()
        const toCommit = currentEdit.proposal
        setKeyboardEditSynced(null)
        if (toCommit) {
          void commitChange(toCommit)
        } else {
          setAnnouncement(`Положение «${event.title}» не изменилось.`)
        }
        return
      }

      const result = applyKeyboardEditKey({
        key: e.key,
        shiftKey: e.shiftKey,
        altKey: e.altKey,
        orientation: settings.orientation,
        baseEvent: currentEdit.baseEvent,
        currentProposal: currentEdit.proposal,
        resourceIds,
        timeline,
      })

      if (result.handled) {
        e.preventDefault()
        e.stopPropagation()
        setKeyboardEditSynced({ ...currentEdit, proposal: result.proposal })
        const targetRes = result.proposal?.toResourceId ?? currentEdit.baseEvent.resourceId
        const targetStart = result.proposal?.startsAt ?? currentEdit.baseEvent.startsAt
        const targetEnd = result.proposal?.endsAt ?? currentEdit.baseEvent.endsAt
        const targetName = resourceNameById.get(targetRes) ?? targetRes
        setAnnouncement(
          `${targetName}, ${formatIntervalSummary(targetStart, targetEnd, timeZone)}`,
        )
      }
    },
    [
      canEditEvent,
      cancelKeyboardEdit,
      commitChange,
      resourceIds,
      resourceNameById,
      setKeyboardEditSynced,
      settings.orientation,
      startKeyboardEdit,
      timeline,
      timeZone,
    ],
  )

  // ── Pointer drag / resize ─────────────────────────────────────────────────

  const startPointerInteraction = useCallback(
    (
      event: CalendarEvent,
      mode: "move" | "resize-start" | "resize-end",
      clientX: number,
      clientY: number,
    ) => {
      if (!canEditEvent(event)) return
      setChangeError(null)
      setKeyboardEditSynced(null)
      setPointerDragSynced({
        eventId: event.id,
        mode,
        startClientX: clientX,
        startClientY: clientY,
        baseEvent: event,
        proposal: null,
      })
    },
    [canEditEvent, setKeyboardEditSynced, setPointerDragSynced],
  )

  const updatePointerInteraction = useCallback(
    (
      clientX: number,
      clientY: number,
      slotPx: number,
      lanePx: number,
      explicitTargetResourceId?: string,
    ) => {
      const prev = pointerDragRef.current
      if (!prev) return
      const dx = clientX - prev.startClientX
      const dy = clientY - prev.startClientY
      const timeDeltaPx = settings.orientation === "horizontal" ? dx : dy
      const laneDeltaPx = settings.orientation === "horizontal" ? dy : dx
      const stepDelta = slotPx > 0 ? Math.round(timeDeltaPx / slotPx) : 0

      let resourceDelta = 0
      if (prev.mode === "move") {
        if (explicitTargetResourceId && resourceIds.includes(explicitTargetResourceId)) {
          const fromIdx = resourceIds.indexOf(prev.baseEvent.resourceId)
          const toIdx = resourceIds.indexOf(explicitTargetResourceId)
          if (fromIdx >= 0 && toIdx >= 0) {
            resourceDelta = toIdx - fromIdx
          }
        } else if (lanePx > 0) {
          resourceDelta = Math.round(laneDeltaPx / lanePx)
        }
      }

      let proposal: CalendarEventChange | null = null
      if (prev.mode === "move") {
        proposal = computeMoveProposal(prev.baseEvent, resourceIds, timeline, {
          stepDelta,
          resourceDelta,
        })
      } else if (prev.mode === "resize-start") {
        proposal = computeResizeProposal(prev.baseEvent, timeline, "start", stepDelta)
      } else {
        proposal = computeResizeProposal(prev.baseEvent, timeline, "end", stepDelta)
      }
      setPointerDragSynced({ ...prev, proposal })
    },
    [resourceIds, setPointerDragSynced, settings.orientation, timeline],
  )

  const finishPointerInteraction = useCallback(() => {
    const prev = pointerDragRef.current
    if (!prev) return
    setPointerDragSynced(null)
    if (prev.proposal) {
      void commitChange(prev.proposal)
    }
  }, [commitChange, setPointerDragSynced])

  const cancelPointerInteraction = useCallback(() => {
    setPointerDragSynced(null)
  }, [setPointerDragSynced])

  return {
    settings,
    updateSettings,
    resetSettings,
    timeline,
    displayedEvents,
    activeProposal,
    pendingChange,
    changeError,
    setChangeError,
    announcement,
    keyboardEdit,
    pointerDrag,
    canEditEvent,
    startKeyboardEdit,
    cancelKeyboardEdit,
    handleEventKeyDown,
    startPointerInteraction,
    updatePointerInteraction,
    finishPointerInteraction,
    cancelPointerInteraction,
    commitChange,
  }
}
