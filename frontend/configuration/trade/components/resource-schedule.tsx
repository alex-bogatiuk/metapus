"use client"

import { useCallback, useMemo, useState } from "react"
import { CalendarClock, CalendarPlus, CalendarRange, Clock, List, RefreshCw, Repeat2, Users } from "lucide-react"
import { ReferenceField } from "@/components/shared/reference-field"
import { ResourceCalendar } from "@/components/shared/resource-calendar"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { usePermissions } from "@/hooks/use-permissions"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import type { CalendarEvent, CalendarEventChange, CalendarSlotSelection } from "@/lib/resource-calendar"
import { cn } from "@/lib/utils"
import {
  BOOKING_STATUS_LABELS,
  COMMON_TIME_ZONES,
  RESOURCE_KIND_LABELS,
  RESOURCE_SCHEDULE_KEY,
  TRADE_BOOKING_LEGEND,
  createResourceBooking,
  formatDateTimeInZone,
  formatTimeInZone,
  isoToLocalInput,
  localInputToIso,
  mapAvailabilityToCalendar,
  rescheduleResourceBooking,
  useResourceSchedule,
  type BookingSlot,
  type ResourceAvailability,
} from "../lib/resource-schedule"

interface BookDraft {
  resourceIds: string[]
  startsLocal: string
  endsLocal: string
  subject: string
  qualificationId: string
  note: string
}

interface RescheduleDraft {
  bookingId: string
  number: string
  version: number
  resourceName: string
  originalStartsAt: string
  originalEndsAt: string
  startsLocal: string
  endsLocal: string
  note: string
}

const COLOR_DOT_CLASSES: Record<string, string> = {
  blue: "bg-primary",
  emerald: "bg-emerald-500",
  amber: "bg-amber-500",
  violet: "bg-violet-500",
  rose: "bg-rose-500",
  slate: "bg-muted-foreground",
}

export function ResourceScheduleForm({ disabled }: ProcessingFormProps) {
  const { has } = usePermissions()
  const canBook = has(`processing:${RESOURCE_SCHEDULE_KEY}:book`)
  const canReschedule = has(`processing:${RESOURCE_SCHEDULE_KEY}:reschedule`)

  const schedule = useResourceSchedule()
  const displayTz = schedule.data?.timeZone || schedule.timeZone

  const [viewMode, setViewMode] = useState<"calendar" | "list">("calendar")
  const [notice, setNotice] = useState<string | null>(null)
  const [bookDraft, setBookDraft] = useState<BookDraft | null>(null)
  const [bookSubmitting, setBookSubmitting] = useState(false)
  const [bookError, setBookError] = useState<string | null>(null)

  const [rescheduleDraft, setRescheduleDraft] = useState<RescheduleDraft | null>(null)
  const [rescheduleSubmitting, setRescheduleSubmitting] = useState(false)
  const [rescheduleError, setRescheduleError] = useState<string | null>(null)

  const calendarModel = useMemo(
    () => mapAvailabilityToCalendar(schedule.data, canReschedule && !disabled),
    [schedule.data, canReschedule, disabled],
  )

  const openBookDialog = useCallback((resourceIds: string[], startsIso?: string, endsIso?: string) => {
    setBookError(null)
    const defaultStart = startsIso
      ? isoToLocalInput(startsIso, displayTz)
      : `${schedule.date}T10:00`
    const defaultEnd = endsIso
      ? isoToLocalInput(endsIso, displayTz)
      : `${schedule.date}T11:00`
    setBookDraft({
      resourceIds,
      startsLocal: defaultStart,
      endsLocal: defaultEnd,
      subject: "",
      qualificationId: schedule.qualificationId,
      note: "",
    })
  }, [displayTz, schedule.date, schedule.qualificationId])

  const openRescheduleDialog = useCallback((res: ResourceAvailability, slot: BookingSlot) => {
    if (!slot.bookingId || !slot.version) return
    setRescheduleError(null)
    setRescheduleDraft({
      bookingId: slot.bookingId,
      number: slot.number || slot.bookingId,
      version: slot.version,
      resourceName: res.name,
      originalStartsAt: slot.startsAt,
      originalEndsAt: slot.endsAt,
      startsLocal: isoToLocalInput(slot.startsAt, displayTz),
      endsLocal: isoToLocalInput(slot.endsAt, displayTz),
      note: slot.note || "",
    })
  }, [displayTz])

  const handleCalendarEventChange = useCallback(async (change: CalendarEventChange) => {
    const entry = calendarModel.slotLookup.get(change.eventId)
    if (!entry || !entry.slot.bookingId || !entry.slot.version) {
      throw new Error("Не удалось определить бронирование для переноса")
    }
    const crossResource = change.toResourceId !== change.fromResourceId
    const updated = await rescheduleResourceBooking({
      bookingId: entry.slot.bookingId,
      version: entry.slot.version,
      startsAt: change.startsAt,
      endsAt: change.endsAt,
      timeZone: displayTz,
      lineId: crossResource ? entry.slot.lineId : undefined,
      targetResourceId: crossResource ? change.toResourceId : undefined,
    })
    setNotice(
      `Бронирование ${updated.number || updated.bookingId} перенесено на ${formatDateTimeInZone(updated.startsAt, displayTz)}–${formatTimeInZone(updated.endsAt, displayTz)}`,
    )
    await schedule.load()
  }, [calendarModel.slotLookup, displayTz, schedule])

  const handleCalendarSlotClick = useCallback((slot: CalendarSlotSelection) => {
    if (!canBook || disabled) return
    openBookDialog([slot.resourceId], slot.startsAt, slot.endsAt)
  }, [canBook, disabled, openBookDialog])

  const handleCalendarEventDoubleClick = useCallback((event: CalendarEvent) => {
    if (!canReschedule || disabled || !event.editable) return
    const entry = calendarModel.slotLookup.get(event.id)
    if (entry) {
      openRescheduleDialog(entry.resource, entry.slot)
    }
  }, [calendarModel.slotLookup, canReschedule, disabled, openRescheduleDialog])

  const renderCalendarEventActions = useCallback((event: CalendarEvent) => {
    if (!canReschedule || disabled || !event.editable || event.restricted) return null
    const entry = calendarModel.slotLookup.get(event.id)
    if (!entry) return null
    return (
      <Button
        type="button"
        size="icon"
        variant="ghost"
        className="h-6 w-6 opacity-80 hover:opacity-100"
        aria-label="Перенести"
        title="Перенести / изменить интервал"
        onClick={() => openRescheduleDialog(entry.resource, entry.slot)}
      >
        <Repeat2 className="h-3.5 w-3.5" />
      </Button>
    )
  }, [calendarModel.slotLookup, canReschedule, disabled, openRescheduleDialog])

  const submitBook = async () => {
    if (!bookDraft) return
    const startsAt = localInputToIso(bookDraft.startsLocal, displayTz)
    const endsAt = localInputToIso(bookDraft.endsLocal, displayTz)
    if (!startsAt || !endsAt || Date.parse(endsAt) <= Date.parse(startsAt)) {
      setBookError("Окончание интервала должно быть позже начала")
      return
    }
    setBookSubmitting(true)
    setBookError(null)
    try {
      const created = await createResourceBooking({
        resourceIds: bookDraft.resourceIds,
        startsAt,
        endsAt,
        timeZone: displayTz,
        subject: bookDraft.subject.trim(),
        qualificationId: bookDraft.qualificationId || undefined,
        note: bookDraft.note.trim() || undefined,
      })
      setBookDraft(null)
      setNotice(
        `Бронирование ${created.number || created.bookingId} создано (${formatDateTimeInZone(created.startsAt, displayTz)}–${formatTimeInZone(created.endsAt, displayTz)}, ${displayTz})`,
      )
      await schedule.load()
    } catch (e) {
      setBookError(e instanceof Error ? e.message : "Не удалось создать бронирование")
    } finally {
      setBookSubmitting(false)
    }
  }

  const submitReschedule = async () => {
    if (!rescheduleDraft) return
    const startsAt = localInputToIso(rescheduleDraft.startsLocal, displayTz)
    const endsAt = localInputToIso(rescheduleDraft.endsLocal, displayTz)
    if (!startsAt || !endsAt || Date.parse(endsAt) <= Date.parse(startsAt)) {
      setRescheduleError("Окончание нового интервала должно быть позже начала")
      return
    }
    setRescheduleSubmitting(true)
    setRescheduleError(null)
    try {
      const updated = await rescheduleResourceBooking({
        bookingId: rescheduleDraft.bookingId,
        version: rescheduleDraft.version,
        startsAt,
        endsAt,
        timeZone: displayTz,
        note: rescheduleDraft.note.trim() || undefined,
      })
      setRescheduleDraft(null)
      setNotice(
        `Бронирование ${updated.number || updated.bookingId} перенесено на ${formatDateTimeInZone(updated.startsAt, displayTz)}–${formatTimeInZone(updated.endsAt, displayTz)}`,
      )
      await schedule.load()
    } catch (e) {
      setRescheduleError(e instanceof Error ? e.message : "Перенос отклонён, исходная бронь сохранена")
    } finally {
      setRescheduleSubmitting(false)
    }
  }

  const resourceNameById = new Map<string, string>(
    (schedule.data?.resources ?? []).map(r => [r.id, r.name]),
  )

  return (
    <div className="space-y-4">
      <Card>
        <CardContent className="pt-4">
          <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-6 items-end">
            <div className="space-y-1">
              <Label htmlFor="rs-date">Дата</Label>
              <Input
                id="rs-date"
                type="date"
                value={schedule.date}
                disabled={disabled || schedule.loading}
                onChange={e => schedule.setDate(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="rs-days">Горизонт</Label>
              <Select
                value={String(schedule.days)}
                disabled={disabled || schedule.loading}
                onValueChange={val => schedule.setDays(Number(val))}
              >
                <SelectTrigger id="rs-days">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="1">1 день</SelectItem>
                  <SelectItem value="3">3 дня</SelectItem>
                  <SelectItem value="7">7 дней</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label htmlFor="rs-tz">Часовой пояс (IANA)</Label>
              <Select
                value={schedule.timeZone}
                disabled={disabled || schedule.loading}
                onValueChange={schedule.setTimeZone}
              >
                <SelectTrigger id="rs-tz">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {COMMON_TIME_ZONES.map(tz => (
                    <SelectItem key={tz} value={tz}>
                      {tz}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label htmlFor="rs-kind">Вид ресурса</Label>
              <Select
                value={schedule.kind || "__all__"}
                disabled={disabled || schedule.loading}
                onValueChange={val => schedule.setKind(val === "__all__" ? "" : val)}
              >
                <SelectTrigger id="rs-kind">
                  <SelectValue placeholder="Все виды" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__all__">Все виды</SelectItem>
                  {Object.entries(RESOURCE_KIND_LABELS).map(([k, label]) => (
                    <SelectItem key={k} value={k}>
                      {label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label htmlFor="rs-qualification">Квалификация</Label>
              <ReferenceField
                id="rs-qualification"
                value={schedule.qualificationId}
                disabled={disabled || schedule.loading}
                apiEndpoint="/catalog/qualifications"
                placeholder="Любая квалификация"
                onChange={schedule.setQualificationId}
              />
            </div>

            <div className="flex items-end gap-2">
              <div className="min-w-20 flex-1 space-y-1">
                <Label htmlFor="rs-min-duration" className="whitespace-nowrap">Слот, мин</Label>
                <Input
                  id="rs-min-duration"
                  type="number"
                  min={0}
                  step={15}
                  className="px-2 tabular-nums"
                  value={schedule.minDurationMinutes}
                  disabled={disabled || schedule.loading}
                  onChange={e => schedule.setMinDurationMinutes(Math.max(0, Number(e.target.value) || 0))}
                />
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-9"
                disabled={disabled || schedule.loading}
                onClick={() => void schedule.load()}
              >
                <RefreshCw className={cn("mr-1.5 h-4 w-4", schedule.loading && "animate-spin")} />
                Обновить
              </Button>
            </div>
          </div>

          <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t pt-3">
            <div className="flex items-center gap-2">
              <span className="text-xs text-muted-foreground">Представление:</span>
              <ToggleGroup
                type="single"
                size="sm"
                variant="outline"
                value={viewMode}
                aria-label="Режим отображения расписания"
                onValueChange={val => {
                  if (val === "calendar" || val === "list") setViewMode(val)
                }}
              >
                <ToggleGroupItem value="calendar" className="h-7 gap-1.5 px-2.5 text-xs">
                  <CalendarRange className="h-3.5 w-3.5" />
                  Календарь
                </ToggleGroupItem>
                <ToggleGroupItem value="list" className="h-7 gap-1.5 px-2.5 text-xs">
                  <List className="h-3.5 w-3.5" />
                  Список
                </ToggleGroupItem>
              </ToggleGroup>
            </div>
            {canBook && (schedule.data?.resources.length ?? 0) > 0 && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 px-2.5 text-xs"
                disabled={disabled}
                onClick={() => {
                  const idsToBook =
                    schedule.selectedIds.length > 0
                      ? schedule.selectedIds
                      : [schedule.data!.resources[0].id]
                  const first =
                    schedule.selectedIds.length > 0
                      ? schedule.selectedCommonWindows[0]
                      : schedule.data!.resources[0].freeWindows[0]
                  openBookDialog(idsToBook, first?.startsAt, first?.endsAt)
                }}
              >
                <CalendarPlus className="mr-1 h-3.5 w-3.5" />
                Новое бронирование
              </Button>
            )}
          </div>
        </CardContent>
      </Card>

      {notice && (
        <Alert>
          <AlertDescription className="flex items-center justify-between gap-2">
            <span>{notice}</span>
            <Button type="button" variant="ghost" size="sm" onClick={() => setNotice(null)}>
              Скрыть
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {schedule.error && (
        <Alert variant="destructive">
          <AlertDescription>{schedule.error}</AlertDescription>
        </Alert>
      )}

      {schedule.selectedIds.length > 0 && (
        <Card className="border-primary/40 bg-muted/30">
          <CardHeader className="pb-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <CardTitle className="flex items-center gap-2 text-sm font-semibold">
                <Users className="h-4 w-4" />
                Выбрано ресурсов: {schedule.selectedIds.length}
                <span className="font-normal text-muted-foreground">
                  ({schedule.selectedResources.map(r => r.name).join(", ")})
                </span>
              </CardTitle>
              <div className="flex items-center gap-2">
                {canBook && (
                  <Button
                    type="button"
                    size="sm"
                    disabled={disabled}
                    onClick={() => {
                      const first = schedule.selectedCommonWindows[0]
                      openBookDialog(schedule.selectedIds, first?.startsAt, first?.endsAt)
                    }}
                  >
                    <CalendarPlus className="mr-1.5 h-4 w-4" />
                    Забронировать вместе
                  </Button>
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => schedule.setSelectedIds([])}
                >
                  Сбросить выбор
                </Button>
              </div>
            </div>
          </CardHeader>
          <CardContent className="pt-0">
            <div className="flex flex-wrap items-center gap-1.5 text-xs">
              <span className="text-muted-foreground">Общие свободные окна ({displayTz}):</span>
              {schedule.selectedCommonWindows.length === 0 ? (
                <span className="text-destructive">Нет общих свободных окон на выбранный период</span>
              ) : (
                schedule.selectedCommonWindows.map(win => (
                  <Button
                    key={`${win.startsAt}-${win.endsAt}`}
                    type="button"
                    variant="secondary"
                    size="sm"
                    className="h-7 px-2 text-xs"
                    disabled={!canBook || disabled}
                    onClick={() => openBookDialog(schedule.selectedIds, win.startsAt, win.endsAt)}
                  >
                    {formatDateTimeInZone(win.startsAt, displayTz)}–{formatTimeInZone(win.endsAt, displayTz)}
                  </Button>
                ))
              )}
            </div>
          </CardContent>
        </Card>
      )}

      {viewMode === "calendar" ? (
        <ResourceCalendar
          from={schedule.data?.from ?? `${schedule.date}T00:00:00Z`}
          to={schedule.data?.to ?? `${schedule.date}T23:59:59Z`}
          timeZone={displayTz}
          resources={calendarModel.resources}
          events={calendarModel.events}
          commonFreeWindows={schedule.selectedCommonWindows}
          selectedResourceIds={schedule.selectedIds}
          onToggleResource={schedule.toggleSelected}
          legendItems={TRADE_BOOKING_LEGEND}
          readOnly={disabled || (!canBook && !canReschedule)}
          loading={schedule.loading}
          storageKey="metapus-resource-calendar:trade-schedule"
          onEventChange={canReschedule && !disabled ? handleCalendarEventChange : undefined}
          onEventDoubleClick={canReschedule && !disabled ? handleCalendarEventDoubleClick : undefined}
          onSlotClick={canBook && !disabled ? handleCalendarSlotClick : undefined}
          renderEventActions={renderCalendarEventActions}
          emptyMessage="По заданным фильтрам активные ресурсы не найдены."
        />
      ) : (
        <>
          {!schedule.loading && schedule.data && schedule.data.resources.length === 0 && (
            <Card>
              <CardContent className="py-8 text-center text-sm text-muted-foreground">
                По заданным фильтрам активные ресурсы не найдены.
              </CardContent>
            </Card>
          )}

          <div className="grid gap-3 md:grid-cols-2">
            {(schedule.data?.resources ?? []).map(res => {
              const checked = schedule.selectedIds.includes(res.id)
              return (
                <Card key={res.id} className={cn(checked && "border-primary")}>
                  <CardHeader className="pb-2">
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex items-start gap-2.5">
                        <Checkbox
                          id={`res-select-${res.id}`}
                          checked={checked}
                          aria-label={`Выбрать ресурс ${res.name}`}
                          onCheckedChange={() => schedule.toggleSelected(res.id)}
                          className="mt-1"
                        />
                        <div className="space-y-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span
                              className={cn(
                                "inline-block h-2.5 w-2.5 rounded-full",
                                COLOR_DOT_CLASSES[res.color] || "bg-primary",
                              )}
                            />
                            <Label
                              htmlFor={`res-select-${res.id}`}
                              className="cursor-pointer text-sm font-semibold"
                            >
                              {res.name}
                            </Label>
                            {res.code && (
                              <span className="text-xs text-muted-foreground">{res.code}</span>
                            )}
                          </div>
                          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                            <Badge variant="outline">
                              {RESOURCE_KIND_LABELS[res.kind] || res.kind}
                            </Badge>
                            <Badge variant="outline">
                              <Clock className="mr-1 h-3 w-3" />
                              {res.timeZone}
                            </Badge>
                            {res.capacity > 1 && (
                              <Badge variant="secondary">Вместимость: {res.capacity}</Badge>
                            )}
                          </div>
                        </div>
                      </div>
                      {canBook && (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={disabled}
                          onClick={() => {
                            const first = res.freeWindows[0]
                            openBookDialog([res.id], first?.startsAt, first?.endsAt)
                          }}
                        >
                          <CalendarPlus className="mr-1 h-3.5 w-3.5" />
                          Забронировать
                        </Button>
                      )}
                    </div>
                  </CardHeader>

                  <CardContent className="space-y-3 text-xs">
                    {res.qualifications.length > 0 && (
                      <div className="flex flex-wrap items-center gap-1">
                        <span className="text-muted-foreground">Квалификации:</span>
                        {res.qualifications.map(q => (
                          <Badge key={q.qualificationId} variant="secondary" className="text-xs font-normal">
                            {q.name || q.qualificationId} · ур. {q.level}
                            {q.validUntil ? ` (до ${q.validUntil})` : ""}
                          </Badge>
                        ))}
                      </div>
                    )}

                    <div className="space-y-1">
                      <div className="font-medium text-muted-foreground">
                        Рабочие смены ({displayTz})
                      </div>
                      {res.workingWindows.length === 0 ? (
                        <div className="text-muted-foreground">Выходной / нет рабочих смен</div>
                      ) : (
                        <div className="flex flex-wrap gap-1.5">
                          {res.workingWindows.map(win => (
                            <Badge key={`${win.startsAt}-${win.endsAt}`} variant="outline" className="font-normal">
                              <CalendarClock className="mr-1 h-3 w-3" />
                              {formatDateTimeInZone(win.startsAt, displayTz)}–{formatTimeInZone(win.endsAt, displayTz)}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </div>

                    <div className="space-y-1">
                      <div className="font-medium text-muted-foreground">
                        Свободные окна ({displayTz})
                      </div>
                      {res.freeWindows.length === 0 ? (
                        <div className="text-muted-foreground">Свободных окон нет</div>
                      ) : (
                        <div className="flex flex-wrap gap-1.5">
                          {res.freeWindows.map(win => (
                            <Button
                              key={`${win.startsAt}-${win.endsAt}`}
                              type="button"
                              variant="secondary"
                              size="sm"
                              className="h-7 px-2 text-xs"
                              disabled={!canBook || disabled}
                              onClick={() => openBookDialog([res.id], win.startsAt, win.endsAt)}
                            >
                              {formatDateTimeInZone(win.startsAt, displayTz)}–{formatTimeInZone(win.endsAt, displayTz)}
                              {res.capacity > 1 ? ` (${win.availableUnits}/${res.capacity})` : ""}
                            </Button>
                          ))}
                        </div>
                      )}
                    </div>

                    <div className="space-y-1">
                      <div className="font-medium text-muted-foreground">Бронирования</div>
                      {res.bookings.length === 0 ? (
                        <div className="text-muted-foreground">Записей нет</div>
                      ) : (
                        <div className="space-y-1.5">
                          {res.bookings.map((slot, idx) => (
                            <div
                              key={slot.bookingId ? `${slot.bookingId}-${idx}` : `${slot.startsAt}-${idx}`}
                              className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/20 px-2.5 py-1.5"
                            >
                              <div className="space-y-0.5">
                                <div className="flex flex-wrap items-center gap-1.5 font-medium">
                                  <span>
                                    {formatDateTimeInZone(slot.startsAt, displayTz)}–{formatTimeInZone(slot.endsAt, displayTz)}
                                  </span>
                                  {slot.restricted ? (
                                    <Badge variant="outline">Занято</Badge>
                                  ) : (
                                    <>
                                      {slot.number && <span>{slot.number}</span>}
                                      {slot.status && (
                                        <Badge variant="outline">
                                          {BOOKING_STATUS_LABELS[slot.status] || slot.status}
                                        </Badge>
                                      )}
                                    </>
                                  )}
                                </div>
                                {!slot.restricted && slot.subject && (
                                  <div className="text-muted-foreground">{slot.subject}</div>
                                )}
                              </div>
                              {!slot.restricted &&
                                canReschedule &&
                                slot.bookingId &&
                                slot.version &&
                                slot.status !== "completed" &&
                                slot.status !== "cancelled" &&
                                slot.status !== "no_show" && (
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    className="h-7 px-2 text-xs"
                                    disabled={disabled}
                                    onClick={() => openRescheduleDialog(res, slot)}
                                  >
                                    <Repeat2 className="mr-1 h-3.5 w-3.5" />
                                    Перенести
                                  </Button>
                                )}
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  </CardContent>
                </Card>
              )
            })}
          </div>
        </>
      )}

      <Dialog open={bookDraft !== null} onOpenChange={open => !open && setBookDraft(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Бронирование ресурсов</DialogTitle>
            <DialogDescription>
              Часовой пояс: {displayTz}. Выбранные ресурсы:{" "}
              {(bookDraft?.resourceIds ?? []).map(id => resourceNameById.get(id) || id).join(", ")}.
            </DialogDescription>
          </DialogHeader>
          {bookDraft && (
            <div className="space-y-3">
              {bookError && (
                <Alert variant="destructive">
                  <AlertDescription>{bookError}</AlertDescription>
                </Alert>
              )}
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="book-starts">Начало</Label>
                  <Input
                    id="book-starts"
                    type="datetime-local"
                    value={bookDraft.startsLocal}
                    disabled={bookSubmitting}
                    onChange={e => setBookDraft({ ...bookDraft, startsLocal: e.target.value })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="book-ends">Окончание</Label>
                  <Input
                    id="book-ends"
                    type="datetime-local"
                    value={bookDraft.endsLocal}
                    disabled={bookSubmitting}
                    onChange={e => setBookDraft({ ...bookDraft, endsLocal: e.target.value })}
                  />
                </div>
              </div>
              <div className="space-y-1">
                <Label htmlFor="book-subject">Назначение брони</Label>
                <Input
                  id="book-subject"
                  placeholder="Например, диагностика и шиномонтаж"
                  value={bookDraft.subject}
                  disabled={bookSubmitting}
                  onChange={e => setBookDraft({ ...bookDraft, subject: e.target.value })}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="book-qualification">Требуемая квалификация (необязательно)</Label>
                <ReferenceField
                  id="book-qualification"
                  value={bookDraft.qualificationId}
                  disabled={bookSubmitting}
                  apiEndpoint="/catalog/qualifications"
                  placeholder="Без проверки квалификации"
                  onChange={qualificationId => setBookDraft({ ...bookDraft, qualificationId })}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="book-note">Комментарий</Label>
                <Input
                  id="book-note"
                  value={bookDraft.note}
                  disabled={bookSubmitting}
                  onChange={e => setBookDraft({ ...bookDraft, note: e.target.value })}
                />
              </div>
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={bookSubmitting} onClick={() => setBookDraft(null)}>
              Отмена
            </Button>
            <Button type="button" disabled={bookSubmitting} onClick={() => void submitBook()}>
              {bookSubmitting ? "Бронирование..." : "Подтвердить бронь"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={rescheduleDraft !== null} onOpenChange={open => !open && setRescheduleDraft(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Перенести бронирование {rescheduleDraft?.number}</DialogTitle>
            <DialogDescription>
              {rescheduleDraft && (
                <>
                  Ресурс: {rescheduleDraft.resourceName}. Текущий интервал:{" "}
                  {formatDateTimeInZone(rescheduleDraft.originalStartsAt, displayTz)}–
                  {formatTimeInZone(rescheduleDraft.originalEndsAt, displayTz)} ({displayTz}). При
                  конфликте исходная бронь сохранится.
                </>
              )}
            </DialogDescription>
          </DialogHeader>
          {rescheduleDraft && (
            <div className="space-y-3">
              {rescheduleError && (
                <Alert variant="destructive">
                  <AlertDescription>{rescheduleError}</AlertDescription>
                </Alert>
              )}
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="reschedule-starts">Новое начало</Label>
                  <Input
                    id="reschedule-starts"
                    type="datetime-local"
                    value={rescheduleDraft.startsLocal}
                    disabled={rescheduleSubmitting}
                    onChange={e =>
                      setRescheduleDraft({ ...rescheduleDraft, startsLocal: e.target.value })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="reschedule-ends">Новое окончание</Label>
                  <Input
                    id="reschedule-ends"
                    type="datetime-local"
                    value={rescheduleDraft.endsLocal}
                    disabled={rescheduleSubmitting}
                    onChange={e =>
                      setRescheduleDraft({ ...rescheduleDraft, endsLocal: e.target.value })
                    }
                  />
                </div>
              </div>
              <div className="space-y-1">
                <Label htmlFor="reschedule-note">Комментарий</Label>
                <Input
                  id="reschedule-note"
                  value={rescheduleDraft.note}
                  disabled={rescheduleSubmitting}
                  onChange={e => setRescheduleDraft({ ...rescheduleDraft, note: e.target.value })}
                />
              </div>
            </div>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={rescheduleSubmitting}
              onClick={() => setRescheduleDraft(null)}
            >
              Отмена
            </Button>
            <Button
              type="button"
              disabled={rescheduleSubmitting}
              onClick={() => void submitReschedule()}
            >
              {rescheduleSubmitting ? "Перенос..." : "Перенести"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
