"use client"

import Link from "next/link"
import { jsonObjectSnapshot } from "@/lib/json-value"
import { VisitPlanner } from "./appointment-planner"
import { VisitIntervals, WorkshopMonitor } from "./workshop-monitor"
import { useRouter, useSearchParams } from "next/navigation"
import { useCallback, useMemo, useState } from "react"
import {
  AlertTriangle,
  CalendarClock,
  CalendarPlus,
  CalendarRange,
  ChevronLeft,
  ChevronRight,
  ClipboardCheck,
  ClipboardList,
  Clock,
  List,
  RefreshCw,
  Repeat2,
  UserX,
  Users,
  XCircle,
} from "lucide-react"
import { toast } from "sonner"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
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
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { usePermissions } from "@/hooks/use-permissions"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import type { CalendarEvent, CalendarEventChange, CalendarSlotSelection } from "@/lib/resource-calendar"
import { cn } from "@/lib/utils"
import {
  BOOKING_STATUS_LABELS,
  COMMON_TIME_ZONES,
  SERVICE_APPOINTMENTS_KEY,
  SERVICE_VISIT_LEGEND,
  addMinutesIso,
  bookServiceVisit,
  cancelServiceVisit,
  fitServiceVisitNorm,
  formatDateTimeInZone,
  formatLoadPercent,
  formatMinutes,
  formatTimeInZone,
  isoToLocalInput,
  localInputToIso,
  mapServiceDayToCalendar,
  markServiceNoShow,
  openServiceEstimate,
  receiveServiceVisit,
  rescheduleServiceVisit,
  shiftDate,
  todayDateString,
  useServiceAppointments,
  type ServiceVisit,
  type ServiceVisitResult,
} from "../lib/service-appointments"
import { SERVICE_REMINDERS_KEY } from "../lib/service-reminders"

interface BookFormState {
  resourceIds: string[]
  startsLocal: string
  endsLocal: string
  phone: string
  model: string
  clientName: string
  vehicleId: string
  vehicleModelId: string
  advisorId: string
  subject: string
  repairRequestId: string
  repairRequestNumber: string
  workOrderId: string
  workOrderNumber: string
  customerId: string
  organizationId: string
  normMinutes: number
  fittedMinutes: number
}

interface RescheduleFormState {
  visit: ServiceVisit
  bookingId: string
  number: string
  version: number
  lineId?: string
  resourceId?: string
  startsLocal: string
  endsLocal: string
}

interface CancelFormState {
  bookingId: string
  number: string
  version: number
  reason: string
}

interface ReceiveFormState {
  visit: ServiceVisit
  customerId: string
  vehicleId: string
}

type ListFilter = "all" | "active" | "in_progress" | "closed"

const STATUS_BADGE_VARIANT: Record<string, "default" | "secondary" | "destructive" | "outline"> = {
  confirmed: "default",
  in_progress: "secondary",
  completed: "outline",
  cancelled: "destructive",
  no_show: "destructive",
  draft: "outline",
}

const workOrderUrl = (id: string) => buildEntityUrlByRoute("work-order", "document", id)
const repairRequestUrl = (id: string) => buildEntityUrlByRoute("repair-request", "document", id)
const bookingUrl = (id: string) => buildEntityUrlByRoute("resource-booking", "document", id)

export function ServiceAppointmentsPage({ disabled }: ProcessingFormProps) {
  const router = useRouter()
  const searchParams = useSearchParams()
  const { has } = usePermissions()

  const canPlan = has(`processing:${SERVICE_APPOINTMENTS_KEY}:suggest`) && has(`processing:${SERVICE_APPOINTMENTS_KEY}:confirm`)
  const canMonitor = has(`processing:${SERVICE_APPOINTMENTS_KEY}:monitor`)
  const [planning, setPlanning] = useState(false)
  const canBook = has(`processing:${SERVICE_APPOINTMENTS_KEY}:book`)
  const canReschedule = has(`processing:${SERVICE_APPOINTMENTS_KEY}:reschedule`)
  const canFitNorm = has(`processing:${SERVICE_APPOINTMENTS_KEY}:fit_norm`)
  const canCancel = has(`processing:${SERVICE_APPOINTMENTS_KEY}:cancel`)
  const canNoShow = has(`processing:${SERVICE_APPOINTMENTS_KEY}:no_show`)
  const canReceive = has(`processing:${SERVICE_APPOINTMENTS_KEY}:receive`)
  const canEstimate = has(`processing:${SERVICE_APPOINTMENTS_KEY}:estimate`)
  const canReminders = has(`processing:${SERVICE_REMINDERS_KEY}:run`)

  const queryRequestId = searchParams.get("repairRequestId") || undefined
  const queryWorkOrderId = searchParams.get("workOrderId") || undefined
  const queryDate = searchParams.get("date") || undefined

  const appointments = useServiceAppointments({
    date: queryDate,
    repairRequestId: queryRequestId,
    workOrderId: queryWorkOrderId,
  })
  const displayTz = appointments.data?.timeZone || appointments.timeZone

  const [viewMode, setViewMode] = useState<"calendar" | "list" | "monitor">("calendar")
  const [listFilter, setListFilter] = useState<ListFilter>("all")
  const [notice, setNotice] = useState<string | null>(null)
  const [actionBusy, setActionBusy] = useState(false)

  const [bookForm, setBookForm] = useState<BookFormState | null>(null)
  const [bookSubmitting, setBookSubmitting] = useState(false)
  const [bookError, setBookError] = useState<string | null>(null)

  const [activeVisitId, setActiveVisitId] = useState<string | null>(null)

  const [rescheduleForm, setRescheduleForm] = useState<RescheduleFormState | null>(null)
  const [rescheduleSubmitting, setRescheduleSubmitting] = useState(false)
  const [rescheduleError, setRescheduleError] = useState<string | null>(null)

  const [cancelForm, setCancelForm] = useState<CancelFormState | null>(null)
  const [cancelSubmitting, setCancelSubmitting] = useState(false)
  const [cancelError, setCancelError] = useState<string | null>(null)

  const [receiveForm, setReceiveForm] = useState<ReceiveFormState | null>(null)
  const [receiveSubmitting, setReceiveSubmitting] = useState(false)
  const [receiveError, setReceiveError] = useState<string | null>(null)

  const calendarModel = useMemo(
    () => mapServiceDayToCalendar(appointments.data, canReschedule && !disabled),
    [appointments.data, canReschedule, disabled],
  )

  const activeVisit = useMemo(() => {
    if (!activeVisitId) return null
    return calendarModel.visitById.get(activeVisitId) ?? null
  }, [activeVisitId, calendarModel.visitById])

  const openBookDialog = useCallback((resourceIds: string[], startsIso?: string, endsIso?: string) => {
    setPlanning(false)
    setBookError(null)
    const prefill = appointments.prefill
    const durationMin = prefill && prefill.fittedMinutes > 0 ? prefill.fittedMinutes : 60
    const defaultStartIso = startsIso ?? localInputToIso(`${appointments.date}T10:00`, displayTz) ?? undefined
    const computedEndIso =
      prefill && prefill.fittedMinutes > 0 && defaultStartIso
        ? addMinutesIso(defaultStartIso, durationMin)
        : endsIso || (defaultStartIso ? addMinutesIso(defaultStartIso, durationMin) : undefined)

    setBookForm({
      resourceIds,
      startsLocal: defaultStartIso ? isoToLocalInput(defaultStartIso, displayTz) : `${appointments.date}T10:00`,
      endsLocal: computedEndIso ? isoToLocalInput(computedEndIso, displayTz) : `${appointments.date}T11:00`,
      phone: prefill?.phone || "",
      model: prefill?.model || "",
      clientName: prefill?.clientName || "",
      vehicleId: prefill?.vehicleId || "",
      vehicleModelId: prefill?.vehicleModelId || "",
      advisorId: prefill?.advisorId || "",
      subject: prefill?.subject || "",
      repairRequestId: prefill?.repairRequestId || "",
      repairRequestNumber: prefill?.repairRequest || "",
      workOrderId: prefill?.workOrderId || "",
      workOrderNumber: prefill?.workOrder || "",
      customerId: prefill?.customerId || "",
      organizationId: prefill?.organizationId || "",
      normMinutes: prefill?.normMinutes ?? 0,
      fittedMinutes: prefill?.fittedMinutes ?? 0,
    })
  }, [appointments.date, appointments.prefill, displayTz])

  const openRescheduleDialog = useCallback((visit: ServiceVisit) => {
    setRescheduleError(null)
    const primaryLine = visit.lines[0]
    setPlanning(visit.planned)
    setRescheduleForm({
      visit,
      bookingId: visit.bookingId,
      number: visit.number,
      version: visit.version,
      lineId: primaryLine?.lineId,
      resourceId: primaryLine?.resourceId,
      startsLocal: isoToLocalInput(visit.startsAt, displayTz),
      endsLocal: isoToLocalInput(visit.endsAt, displayTz),
    })
  }, [displayTz])

  const openCancelDialog = useCallback((visit: ServiceVisit) => {
    setCancelError(null)
    setCancelForm({
      bookingId: visit.bookingId,
      number: visit.number,
      version: visit.version,
      reason: "",
    })
  }, [])

  const openReceiveDialog = useCallback((visit: ServiceVisit) => {
    setReceiveError(null)
    setReceiveForm({
      visit,
      customerId: visit.customerId || "",
      vehicleId: visit.vehicleId || "",
    })
  }, [])

  const handleCalendarSlotClick = useCallback((slot: CalendarSlotSelection) => {
    if (!canBook || disabled) return
    const ids =
      appointments.selectedIds.length > 0 && appointments.selectedIds.includes(slot.resourceId)
        ? appointments.selectedIds
        : [slot.resourceId]
    openBookDialog(ids, slot.startsAt, slot.endsAt)
  }, [appointments.selectedIds, canBook, disabled, openBookDialog])

  const handleCalendarEventClick = useCallback((event: CalendarEvent) => {
    if (event.restricted) return
    const entry = calendarModel.eventLookup.get(event.id)
    if (entry?.visit) {
      setActiveVisitId(entry.visit.bookingId)
    }
  }, [calendarModel.eventLookup])

  const handleCalendarEventChange = useCallback(async (change: CalendarEventChange) => {
    const entry = calendarModel.eventLookup.get(change.eventId)
    if (!entry || !entry.slot.bookingId || !entry.slot.version) {
      throw new Error("Не удалось определить запись для переноса")
    }
    const crossResource = change.toResourceId !== change.fromResourceId
    const updated = await rescheduleServiceVisit({
      bookingId: entry.slot.bookingId,
      version: entry.slot.version,
      startsAt: change.startsAt,
      endsAt: change.endsAt,
      lineId: crossResource ? entry.slot.lineId : undefined,
      targetResourceId: crossResource ? change.toResourceId : undefined,
    })
    setNotice(
      `Запись ${updated.number} перенесена на ${formatDateTimeInZone(updated.startsAt, displayTz)}–${formatTimeInZone(updated.endsAt, displayTz)}`,
    )
    await appointments.loadDay()
  }, [appointments, calendarModel.eventLookup, displayTz])

  const renderEventActions = useCallback((event: CalendarEvent) => {
    if (event.restricted) return null
    const entry = calendarModel.eventLookup.get(event.id)
    if (!entry?.visit) return null
    const visit = entry.visit
    return (
      <Button
        type="button"
        size="icon"
        variant="ghost"
        className="h-6 w-6 opacity-80 hover:opacity-100"
        aria-label={`Открыть запись ${visit.number}`}
        title="Карточка записи и действия"
        onClick={() => setActiveVisitId(visit.bookingId)}
      >
        <ClipboardList className="h-3.5 w-3.5" />
      </Button>
    )
  }, [calendarModel.eventLookup])

  const savedPlan = (result: ServiceVisitResult) => {
    setBookForm(null)
    setRescheduleForm(null)
    setActiveVisitId(null)
    setNotice(`Запись ${result.number} · ${formatDateTimeInZone(result.startsAt, displayTz)} – ${formatDateTimeInZone(result.endsAt, displayTz)}`)
    const date = isoToLocalInput(result.startsAt, displayTz).slice(0, 10)
    if (date === appointments.date) void appointments.loadDay()
    else appointments.setDate(date)
    void appointments.loadPrefill()
  }
  const filters = { departmentId: appointments.departmentId || undefined, workshopId: appointments.workshopId || undefined }
  const planMode = canPlan && (
    <ToggleGroup type="single" variant="outline" aria-label="Способ записи" disabled={bookSubmitting || rescheduleSubmitting}
      value={planning ? "auto" : "manual"} onValueChange={v => { if (v) setPlanning(v === "auto") }}>
      <ToggleGroupItem value="manual">Вручную</ToggleGroupItem>
      <ToggleGroupItem value="auto">Автоподбор</ToggleGroupItem>
    </ToggleGroup>
  )

  const submitBook = async () => {
    if (!bookForm) return
    if (bookForm.resourceIds.length === 0) {
      setBookError("Выберите хотя бы один пост или оборудование")
      return
    }
    const startsAt = localInputToIso(bookForm.startsLocal, displayTz)
    const endsAt = localInputToIso(bookForm.endsLocal, displayTz)
    if (!startsAt || !endsAt || Date.parse(endsAt) <= Date.parse(startsAt)) {
      setBookError("Окончание записи должно быть позже начала")
      return
    }
    setBookSubmitting(true)
    setBookError(null)
    try {
      const created = await bookServiceVisit({
        resourceIds: bookForm.resourceIds,
        startsAt,
        endsAt,
        timeZone: displayTz,
        repairRequestId: bookForm.repairRequestId || undefined,
        workOrderId: bookForm.workOrderId || undefined,
        organizationId: bookForm.organizationId || undefined,
        customerId: bookForm.customerId || undefined,
        clientName: bookForm.clientName,
        phone: bookForm.phone,
        model: bookForm.model,
        vehicleId: bookForm.vehicleId || undefined,
        vehicleModelId: bookForm.vehicleModelId || undefined,
        advisorId: bookForm.advisorId || undefined,
        subject: bookForm.subject,
      })
      setBookForm(null)
      setNotice(
        `Запись ${created.number} оформлена на ${formatDateTimeInZone(created.startsAt, displayTz)}–${formatTimeInZone(created.endsAt, displayTz)}`,
      )
      toast.success(`Автомобиль записан (${created.number})`)
      await Promise.all([appointments.loadDay(), appointments.loadPrefill()])
    } catch (e) {
      setBookError(e instanceof Error ? e.message : "Не удалось оформить запись")
    } finally {
      setBookSubmitting(false)
    }
  }

  const submitReschedule = async () => {
    if (!rescheduleForm) return
    const startsAt = localInputToIso(rescheduleForm.startsLocal, displayTz)
    const endsAt = localInputToIso(rescheduleForm.endsLocal, displayTz)
    if (!startsAt || !endsAt || Date.parse(endsAt) <= Date.parse(startsAt)) {
      setRescheduleError("Окончание нового интервала должно быть позже начала")
      return
    }
    setRescheduleSubmitting(true)
    setRescheduleError(null)
    try {
      const updated = await rescheduleServiceVisit({
        bookingId: rescheduleForm.bookingId,
        version: rescheduleForm.version,
        startsAt,
        endsAt,
        lineId: rescheduleForm.lineId,
        targetResourceId: rescheduleForm.resourceId,
      })
      setRescheduleForm(null)
      setNotice(
        `Запись ${updated.number} перенесена на ${formatDateTimeInZone(updated.startsAt, displayTz)}–${formatTimeInZone(updated.endsAt, displayTz)}`,
      )
      toast.success(`Запись ${updated.number} перенесена`)
      await appointments.loadDay()
    } catch (e) {
      setRescheduleError(e instanceof Error ? e.message : "Перенос отклонён, исходная запись сохранена")
    } finally {
      setRescheduleSubmitting(false)
    }
  }

  const submitCancel = async () => {
    if (!cancelForm) return
    if (!cancelForm.reason.trim()) {
      setCancelError("Укажите причину отмены")
      return
    }
    setCancelSubmitting(true)
    setCancelError(null)
    try {
      const updated = await cancelServiceVisit({
        bookingId: cancelForm.bookingId,
        version: cancelForm.version,
        reason: cancelForm.reason,
      })
      setCancelForm(null)
      setNotice(`Запись ${updated.number} отменена`)
      toast.success(`Запись ${updated.number} отменена`)
      await Promise.all([appointments.loadDay(), appointments.loadPrefill()])
    } catch (e) {
      setCancelError(e instanceof Error ? e.message : "Не удалось отменить запись")
    } finally {
      setCancelSubmitting(false)
    }
  }

  const handleFitNorm = async (visit: ServiceVisit) => {
    setActionBusy(true)
    try {
      const updated = await fitServiceVisitNorm({
        bookingId: visit.bookingId,
        version: visit.version,
      })
      setNotice(
        `Длительность записи ${updated.number} приведена к нормативу (${formatTimeInZone(updated.startsAt, displayTz)}–${formatTimeInZone(updated.endsAt, displayTz)})`,
      )
      toast.success("Длительность приведена к нормативу")
      await appointments.loadDay()
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "Не удалось изменить длительность записи")
    } finally {
      setActionBusy(false)
    }
  }

  const handleNoShow = async (visit: ServiceVisit) => {
    setActionBusy(true)
    try {
      const updated = await markServiceNoShow({
        bookingId: visit.bookingId,
        version: visit.version,
      })
      setNotice(`По записи ${updated.number} отмечена неявка`)
      toast.success(`Отмечена неявка по записи ${updated.number}`)
      await Promise.all([appointments.loadDay(), appointments.loadPrefill()])
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "Не удалось отметить неявку")
    } finally {
      setActionBusy(false)
    }
  }

  const handleOpenEstimate = async (visit: ServiceVisit) => {
    setActionBusy(true)
    try {
      const updated = await openServiceEstimate({
        bookingId: visit.bookingId,
        version: visit.version,
      })
      toast.success("Заявка на ремонт оформлена")
      await appointments.loadDay()
      if (updated.repairRequestId) {
        router.push(repairRequestUrl(updated.repairRequestId))
      }
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "Не удалось оформить заявку на ремонт")
    } finally {
      setActionBusy(false)
    }
  }

  const submitReceive = async () => {
    if (!receiveForm) return
    setReceiveSubmitting(true)
    setReceiveError(null)
    try {
      const updated = await receiveServiceVisit({
        bookingId: receiveForm.visit.bookingId,
        version: receiveForm.visit.version,
        customerId: receiveForm.customerId || undefined,
        vehicleId: receiveForm.vehicleId || undefined,
      })
      setReceiveForm(null)
      setActiveVisitId(null)
      toast.success(`Автомобиль принят по записи ${updated.number}`)
      await appointments.loadDay()
      if (updated.workOrderId) {
        router.push(workOrderUrl(updated.workOrderId))
      }
    } catch (e) {
      setReceiveError(e instanceof Error ? e.message : "Не удалось оформить приёмку")
    } finally {
      setReceiveSubmitting(false)
    }
  }

  const dayStats = useMemo(() => {
    const visits = appointments.data?.visits ?? []
    let confirmed = 0
    let inProgress = 0
    let closed = 0
    let normMismatches = 0
    for (const v of visits) {
      if (v.status === "confirmed") confirmed++
      else if (v.status === "in_progress") inProgress++
      else if (v.status === "cancelled" || v.status === "no_show" || v.status === "completed") closed++
      if (v.normDiffers && (v.status === "confirmed" || v.status === "in_progress")) normMismatches++
    }
    const resources = appointments.data?.resources ?? []
    const totalWork = resources.reduce((sum, r) => sum + r.workMinutes, 0)
    const totalBusy = resources.reduce((sum, r) => sum + r.busyMinutes, 0)
    const loadPct = totalWork > 0 ? Math.min(100, Math.round((totalBusy / totalWork) * 100)) : 0
    return { total: visits.length, confirmed, inProgress, closed, normMismatches, loadPct, totalWork, totalBusy }
  }, [appointments.data])

  const filteredVisits = useMemo(() => {
    const visits = appointments.data?.visits ?? []
    return visits.filter(v => {
      if (listFilter === "active") return v.status === "confirmed" || v.status === "draft"
      if (listFilter === "in_progress") return v.status === "in_progress"
      if (listFilter === "closed") return v.status === "cancelled" || v.status === "no_show" || v.status === "completed"
      return true
    })
  }, [appointments.data, listFilter])

  const workshopFilter = useMemo(
    () =>
      appointments.departmentId
        ? [{ field: "ownerId", operator: "eq" as const, value: appointments.departmentId }]
        : undefined,
    [appointments.departmentId],
  )

  return (
    <div className="space-y-4">
      <ProcessingToolbar actions={<>
        {canBook && (appointments.data?.resources.length ?? 0) > 0 && (
          <Button
            type="button"
            size="sm"
            disabled={disabled}
            onClick={() => {
              const ids =
                appointments.selectedIds.length > 0
                  ? appointments.selectedIds
                  : [appointments.data!.resources[0].resource.id]
              const firstWin =
                appointments.selectedIds.length > 0
                  ? appointments.selectedCommonWindows[0]
                  : appointments.data!.resources[0].resource.freeWindows[0]
              openBookDialog(ids, firstWin?.startsAt, firstWin?.endsAt)
            }}
          >
            <CalendarPlus className="mr-1.5 h-4 w-4" />
            Новая запись
          </Button>
        )}
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={disabled || appointments.loading}
          onClick={() => void appointments.loadDay()}
        >
          <RefreshCw className={cn("mr-1.5 h-4 w-4", appointments.loading && "animate-spin")} />
          Обновить
        </Button>
      </>}>
        <ToolbarField label="Дата записи" htmlFor="sa-date" className="w-60">
          <div className="flex items-center gap-1">
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="h-9 w-9 shrink-0"
              aria-label="Предыдущий день"
              disabled={disabled || appointments.loading}
              onClick={() => appointments.setDate(shiftDate(appointments.date, -1))}
            >
              <ChevronLeft className="h-4 w-4" />
            </Button>
            <Input
              id="sa-date"
              className="min-w-0"
              type="date"
              value={appointments.date}
              disabled={disabled || appointments.loading}
              onChange={e => appointments.setDate(e.target.value)}
            />
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="h-9 w-9 shrink-0"
              aria-label="Следующий день"
              disabled={disabled || appointments.loading}
              onClick={() => appointments.setDate(shiftDate(appointments.date, 1))}
            >
              <ChevronRight className="h-4 w-4" />
            </Button>
          </div>
        </ToolbarField>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-9"
          disabled={disabled || appointments.loading}
          onClick={() => appointments.setDate(todayDateString(displayTz))}
        >
          Сегодня
        </Button>
        <ToolbarField label="Подразделение" htmlFor="sa-department">
          <ReferenceField
            id="sa-department"
            value={appointments.departmentId}
            disabled={disabled || appointments.loading}
            apiEndpoint="/catalog/departments"
            placeholder="Все подразделения"
            onChange={appointments.setDepartmentId}
          />
        </ToolbarField>
        <ToolbarField label="Цех" htmlFor="sa-workshop">
          <ReferenceField
            id="sa-workshop"
            value={appointments.workshopId}
            disabled={disabled || appointments.loading}
            apiEndpoint="/catalog/workshops"
            filter={workshopFilter}
            placeholder="Все цеха"
            onChange={appointments.setWorkshopId}
          />
        </ToolbarField>
        <ToolbarField label="Часовой пояс" htmlFor="sa-tz" className="w-44">
          <Select
            value={appointments.timeZone}
            disabled={disabled || appointments.loading}
            onValueChange={appointments.setTimeZone}
          >
            <SelectTrigger id="sa-tz">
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
        </ToolbarField>
      </ProcessingToolbar>

      <div className="flex flex-wrap items-center gap-2">
        <ToggleGroup
          type="single"
          size="sm"
          variant="outline"
          value={viewMode}
          aria-label="Режим отображения записи в сервис"
          onValueChange={val => {
            if (val === "calendar" || val === "list" || (val === "monitor" && canMonitor)) setViewMode(val)
          }}
        >
          <ToggleGroupItem value="calendar" className="h-7 gap-1.5 px-2.5 text-xs">
            <CalendarRange className="h-3.5 w-3.5" />
            Календарь постов
          </ToggleGroupItem>
          <ToggleGroupItem value="list" className="h-7 gap-1.5 px-2.5 text-xs">
            <List className="h-3.5 w-3.5" />
            Список на день ({dayStats.total})
          </ToggleGroupItem>
          {canMonitor && <ToggleGroupItem value="monitor">Монитор цеха</ToggleGroupItem>}
        </ToggleGroup>
        <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          <Badge variant="outline" className="font-normal">
            Загрузка: {dayStats.loadPct}%
          </Badge>
          <Badge variant="outline" className="font-normal">
            Записано: {dayStats.confirmed}
          </Badge>
          <Badge variant="outline" className="font-normal">
            В приёмке: {dayStats.inProgress}
          </Badge>
          {dayStats.normMismatches > 0 && (
            <Badge variant="secondary" className="gap-1 font-normal">
              <AlertTriangle className="h-3 w-3" />
              Уточнить бронь: {dayStats.normMismatches}
            </Badge>
          )}
          {(appointments.data?.hidden ?? 0) > 0 && (
            <Badge variant="outline" className="font-normal">
              Скрыто по правам: {appointments.data?.hidden}
            </Badge>
          )}
        </div>
      </div>

      {appointments.prefill && (
        <Alert className="border-primary/40 bg-muted/40">
          <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
            <div className="space-y-0.5 text-sm">
              <div className="font-medium">
                {appointments.prefill.workOrder
                  ? `Запись по заказ-наряду № ${appointments.prefill.workOrder}`
                  : `Запись по заявке на ремонт № ${appointments.prefill.repairRequest}`}
                {appointments.prefill.model ? ` · ${appointments.prefill.model}` : ""}
                {appointments.prefill.phone ? ` · ${appointments.prefill.phone}` : ""}
              </div>
              <div className="text-xs text-muted-foreground">
                {appointments.prefill.normMinutes > 0
                  ? `Норматив работ: ${formatMinutes(appointments.prefill.normMinutes)} (рекомендуемый слот ${formatMinutes(appointments.prefill.fittedMinutes)}). Нажмите на свободную ячейку календаря или «Новая запись».`
                  : "Работы без норматива времени — можно записать без расчёта. Выберите свободную ячейку календаря."}
              </div>
              {appointments.prefill.booked && (
                <div className="text-xs font-medium text-destructive">
                  По этому документу уже есть активная запись № {appointments.prefill.booked}. Перенесите её или отмените перед новой записью.
                </div>
              )}
            </div>
            <div className="flex items-center gap-2">
              {canBook && !appointments.prefill.booked && (appointments.data?.resources.length ?? 0) > 0 && (
                <Button
                  type="button"
                  size="sm"
                  disabled={disabled}
                  onClick={() => {
                    const ids =
                      appointments.selectedIds.length > 0
                        ? appointments.selectedIds
                        : [appointments.data!.resources[0].resource.id]
                    const firstWin =
                      appointments.selectedIds.length > 0
                        ? appointments.selectedCommonWindows[0]
                        : appointments.data!.resources[0].resource.freeWindows[0]
                    openBookDialog(ids, firstWin?.startsAt, firstWin?.endsAt)
                  }}
                >
                  <CalendarPlus className="mr-1.5 h-4 w-4" />
                  Записать
                </Button>
              )}
              <Button type="button" variant="ghost" size="sm" onClick={appointments.clearPrefill}>
                Снять привязку
              </Button>
            </div>
          </AlertDescription>
        </Alert>
      )}

      {appointments.prefillError && (
        <Alert variant="destructive">
          <AlertDescription>{appointments.prefillError}</AlertDescription>
        </Alert>
      )}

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

      {appointments.error && (
        <Alert variant="destructive">
          <AlertDescription>{appointments.error}</AlertDescription>
        </Alert>
      )}

      {appointments.selectedIds.length > 0 && (
        <Card className="border-primary/40 bg-muted/30">
          <CardHeader className="pb-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <CardTitle className="flex items-center gap-2 text-sm font-semibold">
                <Users className="h-4 w-4" />
                Выбрано постов и оборудования: {appointments.selectedIds.length}
                <span className="font-normal text-muted-foreground">
                  ({appointments.selectedResources.map(r => r.resource.name).join(", ")})
                </span>
              </CardTitle>
              <div className="flex items-center gap-2">
                {canBook && (
                  <Button
                    type="button"
                    size="sm"
                    disabled={disabled}
                    onClick={() => {
                      const first = appointments.selectedCommonWindows[0]
                      openBookDialog(appointments.selectedIds, first?.startsAt, first?.endsAt)
                    }}
                  >
                    <CalendarPlus className="mr-1.5 h-4 w-4" />
                    Записать вместе
                  </Button>
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => appointments.setSelectedIds([])}
                >
                  Сбросить выбор
                </Button>
              </div>
            </div>
          </CardHeader>
          <CardContent className="pt-0">
            <div className="flex flex-wrap items-center gap-1.5 text-xs">
              <span className="text-muted-foreground">Общие свободные окна ({displayTz}):</span>
              {appointments.selectedCommonWindows.length === 0 ? (
                <span className="text-destructive">Нет общих свободных окон на выбранную дату</span>
              ) : (
                appointments.selectedCommonWindows.map(win => (
                  <Button
                    key={`${win.startsAt}-${win.endsAt}`}
                    type="button"
                    variant="secondary"
                    size="sm"
                    className="h-7 px-2 text-xs"
                    disabled={!canBook || disabled}
                    onClick={() => openBookDialog(appointments.selectedIds, win.startsAt, win.endsAt)}
                  >
                    {formatTimeInZone(win.startsAt, displayTz)}–{formatTimeInZone(win.endsAt, displayTz)}
                  </Button>
                ))
              )}
            </div>
          </CardContent>
        </Card>
      )}

      {viewMode === "monitor" && canMonitor ? (
        <WorkshopMonitor
          visits={appointments.data?.visits ?? []}
          expressOrders={appointments.data?.expressOrders ?? []}
          zone={displayTz}
          open={setActiveVisitId}
        />
      ) : viewMode === "calendar" ? (
        <ResourceCalendar
          from={appointments.data?.from ?? `${appointments.date}T00:00:00Z`}
          to={appointments.data?.to ?? `${appointments.date}T23:59:59Z`}
          timeZone={displayTz}
          resources={calendarModel.resources}
          events={calendarModel.events}
          commonFreeWindows={appointments.selectedCommonWindows}
          selectedResourceIds={appointments.selectedIds}
          onToggleResource={appointments.toggleSelected}
          legendItems={SERVICE_VISIT_LEGEND}
          readOnly={disabled || (!canBook && !canReschedule)}
          loading={appointments.loading}
          storageKey="metapus-resource-calendar:automotive-service-appointments"
          onEventChange={canReschedule && !disabled ? handleCalendarEventChange : undefined}
          onEventClick={handleCalendarEventClick}
          onEventDoubleClick={handleCalendarEventClick}
          onSlotClick={canBook && !disabled ? handleCalendarSlotClick : undefined}
          renderEventActions={renderEventActions}
          emptyMessage="Активные посты и оборудование не найдены. Создайте ресурсы с видом «Рабочее место / пост» или «Оборудование»."
        />
      ) : (
        <Card>
          <CardHeader className="pb-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <CardTitle className="text-base">
                Список записей на {appointments.date} ({displayTz})
              </CardTitle>
              <ToggleGroup
                type="single"
                size="sm"
                variant="outline"
                value={listFilter}
                aria-label="Фильтр списка записей по статусу"
                onValueChange={val => {
                  if (val === "all" || val === "active" || val === "in_progress" || val === "closed") {
                    setListFilter(val)
                  }
                }}
              >
                <ToggleGroupItem value="all" className="h-7 px-2.5 text-xs">Все</ToggleGroupItem>
                <ToggleGroupItem value="active" className="h-7 px-2.5 text-xs">Записаны</ToggleGroupItem>
                <ToggleGroupItem value="in_progress" className="h-7 px-2.5 text-xs">В приёмке</ToggleGroupItem>
                <ToggleGroupItem value="closed" className="h-7 px-2.5 text-xs">Отменены / неявки</ToggleGroupItem>
              </ToggleGroup>
            </div>
          </CardHeader>
          <CardContent className="p-0">
            {filteredVisits.length === 0 ? (
              <div className="py-10 text-center text-sm text-muted-foreground">
                На выбранную дату записей нет.
              </div>
            ) : (
              <div className="overflow-x-auto">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Время</TableHead>
                      <TableHead>Запись и статус</TableHead>
                      <TableHead>Автомобиль и клиент</TableHead>
                      <TableHead>Ресурсы записи</TableHead>
                      <TableHead>Документы и норматив</TableHead>
                      <TableHead className="text-right">Действия</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredVisits.map(visit => {
                      const isOpen = visit.status === "confirmed" || visit.status === "in_progress" || visit.status === "draft"
                      const canMarkNoShowNow = canNoShow && visit.status === "confirmed" && Date.parse(visit.startsAt) <= Date.now()
                      return (
                        <TableRow key={visit.bookingId}>
                          <TableCell className="whitespace-nowrap align-top">
                            <div className="font-medium tabular-nums">
                              {visit.planned ? <>{formatDateTimeInZone(visit.startsAt, displayTz)}<br />{formatDateTimeInZone(visit.endsAt, displayTz)}</>
                                : <>{formatTimeInZone(visit.startsAt, displayTz)}–{formatTimeInZone(visit.endsAt, displayTz)}</>}
                            </div>
                            <div className="text-xs text-muted-foreground">
                              {formatMinutes(visit.bookedMinutes)}
                            </div>
                          </TableCell>
                          <TableCell className="align-top">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <button
                                type="button"
                                className="font-medium text-primary hover:underline"
                                onClick={() => setActiveVisitId(visit.bookingId)}
                              >
                                {visit.number}
                              </button>
                              <Badge variant={STATUS_BADGE_VARIANT[visit.status] || "outline"}>
                                {BOOKING_STATUS_LABELS[visit.status] || visit.status}
                              </Badge>
                            </div>
                            {visit.subject && (
                              <div className="mt-0.5 text-xs text-muted-foreground">{visit.subject}</div>
                            )}
                            {visit.cancelReason && (
                              <div className="mt-0.5 text-xs text-destructive">Причина: {visit.cancelReason}</div>
                            )}
                          </TableCell>
                          <TableCell className="align-top">
                            <div className="font-medium">
                              {[visit.plate, visit.model || visit.vehicle].filter(Boolean).join(" · ") || "—"}
                            </div>
                            <div className="text-xs text-muted-foreground">
                              {[visit.clientName || visit.customer, visit.phone].filter(Boolean).join(" · ") || "—"}
                            </div>
                            {visit.advisor && (
                              <div className="text-xs text-muted-foreground">Мастер: {visit.advisor}</div>
                            )}
                          </TableCell>
                          <TableCell className="align-top">
                            <div className="flex flex-wrap gap-1">
                              {visit.planned ? <VisitIntervals visit={visit} zone={displayTz} /> : visit.lines.map(l => (
                                <Badge key={l.lineId} variant="outline" className="text-xs font-normal">
                                  {l.resource || l.resourceId}
                                </Badge>
                              ))}
                            </div>
                          </TableCell>
                          <TableCell className="align-top">
                            <div className="flex flex-wrap items-center gap-2 text-xs">
                              {visit.repairRequestId && (
                                <Link href={repairRequestUrl(visit.repairRequestId)} className="text-primary hover:underline">
                                  Заявка {visit.repairRequest || "открыть"}
                                </Link>
                              )}
                              {visit.workOrderId && (
                                <Link href={workOrderUrl(visit.workOrderId)} className="text-primary hover:underline">
                                  Наряд {visit.workOrder || "открыть"}
                                </Link>
                              )}
                            </div>
                            {visit.normSource && (
                              <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs">
                                <span className="text-muted-foreground">
                                  Норма: {formatMinutes(visit.normMinutes)}
                                </span>
                                {visit.normDiffers && isOpen && (
                                  <>
                                    <Badge variant="secondary" className="gap-1 text-xs">
                                      <AlertTriangle className="h-3 w-3" />
                                      Отличается от брони
                                    </Badge>
                                    {!visit.planned && canFitNorm && !disabled && (
                                      <Button
                                        type="button"
                                        size="sm"
                                        variant="outline"
                                        className="h-6 px-2 text-xs"
                                        disabled={actionBusy}
                                        onClick={() => void handleFitNorm(visit)}
                                      >
                                        Привести к нормативу ({formatMinutes(visit.fittedMinutes)})
                                      </Button>
                                    )}
                                  </>
                                )}
                              </div>
                            )}
                          </TableCell>
                          <TableCell className="align-top text-right">
                            <div className="flex flex-wrap justify-end gap-1">
                              {canReceive && !disabled && (visit.status === "confirmed" || visit.status === "in_progress") && (
                                visit.workOrderId ? (
                                  <Button asChild size="sm" variant="outline" className="h-7 px-2 text-xs">
                                    <Link href={workOrderUrl(visit.workOrderId)}>В наряд</Link>
                                  </Button>
                                ) : (
                                  <Button
                                    type="button"
                                    size="sm"
                                    className="h-7 px-2 text-xs"
                                    disabled={actionBusy}
                                    onClick={() => openReceiveDialog(visit)}
                                  >
                                    <ClipboardCheck className="mr-1 h-3.5 w-3.5" />
                                    Принять
                                  </Button>
                                )
                              )}
                              {canEstimate && !disabled && isOpen && !visit.repairRequestId && !visit.workOrderId && (
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="outline"
                                  className="h-7 px-2 text-xs"
                                  disabled={actionBusy}
                                  onClick={() => void handleOpenEstimate(visit)}
                                >
                                  Заявка
                                </Button>
                              )}
                              {canReschedule && !disabled && isOpen && (!visit.planned || (canPlan && visit.status === "confirmed")) && (
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="ghost"
                                  className="h-7 px-2 text-xs"
                                  disabled={actionBusy}
                                  onClick={() => openRescheduleDialog(visit)}
                                >
                                  <Repeat2 className="mr-1 h-3.5 w-3.5" />
                                  Перенести
                                </Button>
                              )}
                              {canMarkNoShowNow && !disabled && (
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="ghost"
                                  className="h-7 px-2 text-xs"
                                  disabled={actionBusy}
                                  onClick={() => void handleNoShow(visit)}
                                >
                                  <UserX className="mr-1 h-3.5 w-3.5" />
                                  Неявка
                                </Button>
                              )}
                              {canCancel && !disabled && isOpen && (
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="ghost"
                                  className="h-7 px-2 text-xs text-destructive hover:text-destructive"
                                  disabled={actionBusy}
                                  onClick={() => openCancelDialog(visit)}
                                >
                                  <XCircle className="mr-1 h-3.5 w-3.5" />
                                  Отменить
                                </Button>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      )
                    })}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {/* Booking dialog */}
      <Dialog open={bookForm !== null} onOpenChange={open => !open && !bookSubmitting && setBookForm(null)}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Запись автомобиля в сервис</DialogTitle>
            <DialogDescription>
              Часовой пояс: {displayTz}. Можно записать без предварительного расчёта — достаточно телефона и модели автомобиля.
            </DialogDescription>
          </DialogHeader>
          {bookForm && (
            <div className="space-y-3">
              {bookError && (
                <Alert variant="destructive">
                  <AlertDescription>{bookError}</AlertDescription>
                </Alert>
              )}

              {(bookForm.repairRequestId || bookForm.workOrderId) && (
                <div className="rounded-md border bg-muted/40 px-3 py-2 text-xs">
                  {bookForm.workOrderId
                    ? `Основание: заказ-наряд № ${bookForm.workOrderNumber || bookForm.workOrderId}`
                    : `Основание: заявка на ремонт № ${bookForm.repairRequestNumber || bookForm.repairRequestId}`}
                  {bookForm.normMinutes > 0 && (
                    <span className="ml-2 text-muted-foreground">
                      · Норматив: {formatMinutes(bookForm.normMinutes)} (слот {formatMinutes(bookForm.fittedMinutes)})
                    </span>
                  )}
                </div>
              )}

              {planMode}
              {!planning && <>
              <div className="space-y-1.5">
                <Label>Ресурсы записи</Label>
                <div className="max-h-32 space-y-1.5 overflow-y-auto rounded-md border p-2">
                  {(appointments.data?.resources ?? []).map(entry => {
                    const checked = bookForm.resourceIds.includes(entry.resource.id)
                    return (
                      <label key={entry.resource.id} className="flex cursor-pointer items-center justify-between gap-2 text-sm">
                        <span className="flex items-center gap-2">
                          <Checkbox
                            checked={checked}
                            disabled={bookSubmitting}
                            onCheckedChange={() =>
                              setBookForm(prev => {
                                if (!prev) return prev
                                const next = prev.resourceIds.includes(entry.resource.id)
                                  ? prev.resourceIds.filter(id => id !== entry.resource.id)
                                  : [...prev.resourceIds, entry.resource.id]
                                return { ...prev, resourceIds: next }
                              })
                            }
                          />
                          <span>{entry.resource.name}</span>
                        </span>
                        <span className="text-xs text-muted-foreground">
                          {entry.serviceBay || (entry.resource.kind === "equipment" ? "Оборудование" : entry.resource.kind === "employee" ? "Механик" : "Пост")} ·{" "}
                          {formatLoadPercent(entry.busyMinutes, entry.workMinutes)}
                        </span>
                      </label>
                    )
                  })}
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="sa-book-starts">Начало</Label>
                  <Input
                    id="sa-book-starts"
                    type="datetime-local"
                    value={bookForm.startsLocal}
                    disabled={bookSubmitting}
                    onChange={e => setBookForm({ ...bookForm, startsLocal: e.target.value })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="sa-book-ends">Окончание</Label>
                  <Input
                    id="sa-book-ends"
                    type="datetime-local"
                    value={bookForm.endsLocal}
                    disabled={bookSubmitting}
                    onChange={e => setBookForm({ ...bookForm, endsLocal: e.target.value })}
                  />
                </div>
              </div>

              </>}
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="sa-book-phone">Телефон клиента</Label>
                  <Input
                    id="sa-book-phone"
                    placeholder="+7 900 123-45-67"
                    value={bookForm.phone}
                    disabled={bookSubmitting}
                    onChange={e => setBookForm({ ...bookForm, phone: e.target.value })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="sa-book-model">Марка и модель</Label>
                  <Input
                    id="sa-book-model"
                    placeholder="Например, Kia Rio"
                    value={bookForm.model}
                    disabled={bookSubmitting}
                    onChange={e => setBookForm({ ...bookForm, model: e.target.value })}
                  />
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="sa-book-client-name">Имя клиента (необязательно)</Label>
                  <Input
                    id="sa-book-client-name"
                    placeholder="Иван"
                    value={bookForm.clientName}
                    disabled={bookSubmitting}
                    onChange={e => setBookForm({ ...bookForm, clientName: e.target.value })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="sa-book-vehicle">Карточка автомобиля (необязательно)</Label>
                  <ReferenceField
                    id="sa-book-vehicle"
                    value={bookForm.vehicleId}
                    disabled={bookSubmitting}
                    apiEndpoint="/catalog/vehicles"
                    placeholder="По VIN, госномеру или владельцу"
                    onChange={vehicleId => setBookForm({ ...bookForm, vehicleId })}
                  />
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="sa-book-advisor">Мастер-приёмщик (необязательно)</Label>
                  <ReferenceField
                    id="sa-book-advisor"
                    value={bookForm.advisorId}
                    disabled={bookSubmitting}
                    apiEndpoint="/catalog/employees"
                    placeholder="Выберите мастера"
                    onChange={advisorId => setBookForm({ ...bookForm, advisorId })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="sa-book-subject">Причина визита</Label>
                  <Input
                    id="sa-book-subject"
                    placeholder="Например, стук в подвеске / ТО"
                    value={bookForm.subject}
                    disabled={bookSubmitting}
                    onChange={e => setBookForm({ ...bookForm, subject: e.target.value })}
                  />
                </div>
              </div>
              {planning && canPlan && <VisitPlanner
                source={jsonObjectSnapshot({
                  ...filters, organizationId: bookForm.organizationId || undefined, customerId: bookForm.customerId || undefined,
                  repairRequestId: bookForm.repairRequestId || undefined, workOrderId: bookForm.workOrderId || undefined,
                  phone: bookForm.phone, model: bookForm.model, clientName: bookForm.clientName, subject: bookForm.subject,
                  vehicleId: bookForm.vehicleId || undefined, vehicleModelId: bookForm.vehicleModelId || undefined,
                  advisorId: bookForm.advisorId || undefined,
                })}
                timeZone={displayTz} startsLocal={bookForm.startsLocal} minutes={bookForm.fittedMinutes || 60}
                busy={bookSubmitting} setBusy={setBookSubmitting} onSaved={savedPlan} />}
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={bookSubmitting} onClick={() => setBookForm(null)}>
              Отмена
            </Button>
            {!planning && <Button type="button" disabled={bookSubmitting} onClick={() => void submitBook()}>
              {bookSubmitting ? "Записываем…" : "Записать автомобиль"}
            </Button>}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Visit detail & actions dialog */}
      <Dialog open={activeVisit !== null} onOpenChange={open => !open && setActiveVisitId(null)}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          {activeVisit && (
            <>
              <DialogHeader>
                <DialogTitle className="flex flex-wrap items-center gap-2">
                  <span>Запись {activeVisit.number}</span>
                  <Badge variant={STATUS_BADGE_VARIANT[activeVisit.status] || "outline"}>
                    {BOOKING_STATUS_LABELS[activeVisit.status] || activeVisit.status}
                  </Badge>
                </DialogTitle>
                <DialogDescription>
                  {formatDateTimeInZone(activeVisit.startsAt, displayTz)}–{formatDateTimeInZone(activeVisit.endsAt, displayTz)}{" "}
                  ({formatMinutes(activeVisit.bookedMinutes)}, {displayTz})
                </DialogDescription>
              </DialogHeader>

              <div className="space-y-3 text-sm">
                <div className="grid gap-2 rounded-md border bg-muted/20 p-3 sm:grid-cols-2">
                  <div>
                    <div className="text-xs text-muted-foreground">Автомобиль</div>
                    <div className="font-medium">
                      {[activeVisit.plate, activeVisit.model || activeVisit.vehicle].filter(Boolean).join(" · ") || "—"}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-muted-foreground">Клиент и телефон</div>
                    <div className="font-medium">
                      {[activeVisit.clientName || activeVisit.customer, activeVisit.phone].filter(Boolean).join(" · ") || "—"}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-muted-foreground">Ресурсы записи</div>
                    <div className="flex flex-wrap gap-1 pt-0.5">
                      {activeVisit.planned ? <VisitIntervals visit={activeVisit} zone={displayTz} /> : activeVisit.lines.map(l => (
                        <Badge key={l.lineId} variant="outline" className="text-xs font-normal">
                          {l.resource || l.resourceId}
                        </Badge>
                      ))}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-muted-foreground">Мастер-приёмщик</div>
                    <div className="font-medium">{activeVisit.advisor || "—"}</div>
                  </div>
                </div>

                {activeVisit.subject && (
                  <div>
                    <div className="text-xs text-muted-foreground">Причина визита</div>
                    <div>{activeVisit.subject}</div>
                  </div>
                )}

                {activeVisit.cancelReason && (
                  <Alert variant="destructive">
                    <AlertDescription>Причина отмены: {activeVisit.cancelReason}</AlertDescription>
                  </Alert>
                )}

                <div className="flex flex-wrap items-center gap-3 text-xs">
                  <Link href={bookingUrl(activeVisit.bookingId)} className="text-primary hover:underline">
                    Документ бронирования
                  </Link>
                  {activeVisit.repairRequestId && (
                    <Link href={repairRequestUrl(activeVisit.repairRequestId)} className="text-primary hover:underline">
                      Заявка на ремонт {activeVisit.repairRequest || ""}
                    </Link>
                  )}
                  {activeVisit.workOrderId && (
                    <Link href={workOrderUrl(activeVisit.workOrderId)} className="text-primary hover:underline">
                      Заказ-наряд {activeVisit.workOrder || ""}
                    </Link>
                  )}
                  {canReminders && (
                    <Link
                      href={`/processings/${SERVICE_REMINDERS_KEY}?bookingId=${activeVisit.bookingId}`}
                      className="text-primary hover:underline"
                    >
                      Напоминания визита
                    </Link>
                  )}
                </div>

                {activeVisit.normSource && (
                  <div className="rounded-md border p-3">
                    <div className="flex items-center gap-1.5 font-medium">
                      <Clock className="h-4 w-4 text-muted-foreground" />
                      <span>
                        Норматив работ ({activeVisit.normSource === "work_order" ? "из наряда" : "из заявки"}):{" "}
                        {formatMinutes(activeVisit.normMinutes)}
                      </span>
                    </div>
                    {activeVisit.normDiffers && (activeVisit.status === "confirmed" || activeVisit.status === "in_progress") && (
                      <div className="mt-2 space-y-2">
                        <p className="text-xs text-muted-foreground">
                          Забронировано {formatMinutes(activeVisit.bookedMinutes)}, рекомендуемая длительность по нормативу —{" "}
                          {formatMinutes(activeVisit.fittedMinutes)}. Бронь не менялась автоматически.
                        </p>
                        {!activeVisit.planned && canFitNorm && !disabled && (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            disabled={actionBusy}
                            onClick={() => void handleFitNorm(activeVisit)}
                          >
                            <CalendarClock className="mr-1.5 h-4 w-4" />
                            Привести бронь к нормативу ({formatMinutes(activeVisit.fittedMinutes)})
                          </Button>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>

              <DialogFooter className="flex-wrap gap-2 sm:justify-between">
                <div className="flex flex-wrap gap-1.5">
                  {canCancel && !disabled && (activeVisit.status === "confirmed" || activeVisit.status === "in_progress" || activeVisit.status === "draft") && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="text-destructive hover:text-destructive"
                      disabled={actionBusy}
                      onClick={() => openCancelDialog(activeVisit)}
                    >
                      <XCircle className="mr-1 h-3.5 w-3.5" />
                      Отменить запись
                    </Button>
                  )}
                  {canNoShow && !disabled && activeVisit.status === "confirmed" && Date.parse(activeVisit.startsAt) <= Date.now() && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={actionBusy}
                      onClick={() => void handleNoShow(activeVisit)}
                    >
                      <UserX className="mr-1 h-3.5 w-3.5" />
                      Неявка
                    </Button>
                  )}
                </div>

                <div className="flex flex-wrap gap-1.5">
                  {canReschedule && !disabled && (!activeVisit.planned || (canPlan && activeVisit.status === "confirmed")) && (activeVisit.status === "confirmed" || activeVisit.status === "in_progress" || activeVisit.status === "draft") && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={actionBusy}
                      onClick={() => openRescheduleDialog(activeVisit)}
                    >
                      <Repeat2 className="mr-1 h-3.5 w-3.5" />
                      Перенести
                    </Button>
                  )}
                  {canEstimate && !disabled && (activeVisit.status === "confirmed" || activeVisit.status === "in_progress") && !activeVisit.repairRequestId && !activeVisit.workOrderId && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={actionBusy}
                      onClick={() => void handleOpenEstimate(activeVisit)}
                    >
                      Оформить заявку
                    </Button>
                  )}
                  {canReceive && !disabled && (activeVisit.status === "confirmed" || activeVisit.status === "in_progress") && (
                    activeVisit.workOrderId ? (
                      <Button asChild size="sm">
                        <Link href={workOrderUrl(activeVisit.workOrderId)}>Открыть заказ-наряд</Link>
                      </Button>
                    ) : (
                      <Button
                        type="button"
                        size="sm"
                        disabled={actionBusy}
                        onClick={() => openReceiveDialog(activeVisit)}
                      >
                        <ClipboardCheck className="mr-1 h-3.5 w-3.5" />
                        Принять автомобиль
                      </Button>
                    )
                  )}
                </div>
              </DialogFooter>
            </>
          )}
        </DialogContent>
      </Dialog>

      {/* Reschedule dialog */}
      <Dialog open={rescheduleForm !== null} onOpenChange={open => !open && !rescheduleSubmitting && setRescheduleForm(null)}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Перенести запись {rescheduleForm?.number}</DialogTitle>
            <DialogDescription>
              Часовой пояс: {displayTz}. При конфликте или выходе за смену исходная запись сохранится.
            </DialogDescription>
          </DialogHeader>
          {rescheduleForm && (
            <div className="space-y-3">
              {rescheduleError && (
                <Alert variant="destructive">
                  <AlertDescription>{rescheduleError}</AlertDescription>
                </Alert>
              )}
              {!rescheduleForm.visit.planned && rescheduleForm.visit.status === "confirmed" && planMode}
              {planning && canPlan ? <VisitPlanner
                visit={rescheduleForm.visit} timeZone={displayTz}
                source={jsonObjectSnapshot({ ...filters, bookingId: rescheduleForm.bookingId, version: rescheduleForm.version })}
                minutes={rescheduleForm.visit.fittedMinutes || rescheduleForm.visit.bookedMinutes}
                startsLocal={rescheduleForm.startsLocal} busy={rescheduleSubmitting} setBusy={setRescheduleSubmitting}
                onSaved={savedPlan} /> : <>
              <div className="space-y-1">
                <Label htmlFor="sa-reschedule-resource">Пост или оборудование</Label>
                <Select
                  value={rescheduleForm.resourceId || ""}
                  disabled={rescheduleSubmitting}
                  onValueChange={resourceId => setRescheduleForm({ ...rescheduleForm, resourceId })}
                >
                  <SelectTrigger id="sa-reschedule-resource">
                    <SelectValue placeholder="Оставить текущий ресурс" />
                  </SelectTrigger>
                  <SelectContent>
                    {(appointments.data?.resources ?? []).map(entry => (
                      <SelectItem key={entry.resource.id} value={entry.resource.id}>
                        {entry.resource.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="sa-reschedule-starts">Новое начало</Label>
                  <Input
                    id="sa-reschedule-starts"
                    type="datetime-local"
                    value={rescheduleForm.startsLocal}
                    disabled={rescheduleSubmitting}
                    onChange={e => setRescheduleForm({ ...rescheduleForm, startsLocal: e.target.value })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="sa-reschedule-ends">Новое окончание</Label>
                  <Input
                    id="sa-reschedule-ends"
                    type="datetime-local"
                    value={rescheduleForm.endsLocal}
                    disabled={rescheduleSubmitting}
                    onChange={e => setRescheduleForm({ ...rescheduleForm, endsLocal: e.target.value })}
                  />
                </div>
              </div>
              </>}
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={rescheduleSubmitting} onClick={() => setRescheduleForm(null)}>
              Отмена
            </Button>
            {!planning && <Button type="button" disabled={rescheduleSubmitting} onClick={() => void submitReschedule()}>
              {rescheduleSubmitting ? "Переносим…" : "Сохранить перенос"}
            </Button>}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Cancel dialog */}
      <Dialog open={cancelForm !== null} onOpenChange={open => !open && !cancelSubmitting && setCancelForm(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Отменить запись {cancelForm?.number}</DialogTitle>
            <DialogDescription>
              Слот освободится сразу после отмены. Укажите причину отмены для истории.
            </DialogDescription>
          </DialogHeader>
          {cancelForm && (
            <div className="space-y-3">
              {cancelError && (
                <Alert variant="destructive">
                  <AlertDescription>{cancelError}</AlertDescription>
                </Alert>
              )}
              <div className="space-y-1">
                <Label htmlFor="sa-cancel-reason">Причина отмены</Label>
                <Input
                  id="sa-cancel-reason"
                  placeholder="Например, клиент перенёс визит или отказался"
                  value={cancelForm.reason}
                  disabled={cancelSubmitting}
                  onChange={e => setCancelForm({ ...cancelForm, reason: e.target.value })}
                />
              </div>
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={cancelSubmitting} onClick={() => setCancelForm(null)}>
              Назад
            </Button>
            <Button type="button" variant="destructive" disabled={cancelSubmitting} onClick={() => void submitCancel()}>
              {cancelSubmitting ? "Отменяем…" : "Подтвердить отмену"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Receive (handover to reception / work order) dialog */}
      <Dialog open={receiveForm !== null} onOpenChange={open => !open && !receiveSubmitting && setReceiveForm(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Приёмка автомобиля по записи {receiveForm?.visit.number}</DialogTitle>
            <DialogDescription>
              {receiveForm &&
                [receiveForm.visit.clientName, receiveForm.visit.phone, receiveForm.visit.model]
                  .filter(Boolean)
                  .join(" · ")}
            </DialogDescription>
          </DialogHeader>
          {receiveForm && (
            <div className="space-y-3">
              {receiveError && (
                <Alert variant="destructive">
                  <AlertDescription>{receiveError}</AlertDescription>
                </Alert>
              )}
              <div className="space-y-1">
                <Label htmlFor="sa-receive-customer">Клиент (контрагент)</Label>
                <ReferenceField
                  id="sa-receive-customer"
                  value={receiveForm.customerId}
                  disabled={receiveSubmitting}
                  apiEndpoint="/catalog/counterparties"
                  initialSearch={receiveForm.visit.phone || receiveForm.visit.clientName || ""}
                  placeholder="Поиск по телефону или имени"
                  onChange={customerId => setReceiveForm({ ...receiveForm, customerId })}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="sa-receive-vehicle">
                  Автомобиль {receiveForm.visit.repairRequestId ? "(обязательно для заявки)" : "(необязательно)"}
                </Label>
                <ReferenceField
                  id="sa-receive-vehicle"
                  value={receiveForm.vehicleId}
                  disabled={receiveSubmitting}
                  apiEndpoint="/catalog/vehicles"
                  initialSearch={receiveForm.visit.plate || receiveForm.visit.phone || receiveForm.visit.model || ""}
                  placeholder="VIN, госномер или телефон владельца"
                  onChange={vehicleId => setReceiveForm({ ...receiveForm, vehicleId })}
                />
              </div>
              <p className="text-xs text-muted-foreground">
                {receiveForm.visit.repairRequestId
                  ? "Согласованные позиции связанной заявки перейдут в черновик заказ-наряда, а запись перейдёт в статус «В работе»."
                  : "Будет создан черновик заказ-наряда с выбранным клиентом, автомобилем, мастером и постом из записи."}
              </p>
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={receiveSubmitting} onClick={() => setReceiveForm(null)}>
              Отмена
            </Button>
            <Button
              type="button"
              disabled={receiveSubmitting || !receiveForm?.customerId || (Boolean(receiveForm?.visit.repairRequestId) && !receiveForm?.vehicleId)}
              onClick={() => void submitReceive()}
            >
              {receiveSubmitting ? "Оформляем приёмку…" : "Оформить заказ-наряд"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
