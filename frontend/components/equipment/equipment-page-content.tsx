"use client"

import Link from "next/link"
import { useState } from "react"
import {
  Activity,
  AlertCircle,
  Ban,
  Building2,
  CheckCircle2,
  Copy,
  Cpu,
  History,
  KeyRound,
  Loader2,
  Pencil,
  Plus,
  Radio,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
  Wifi,
  WifiOff,
} from "lucide-react"
import { toast } from "sonner"

import { CheckConfirmDialog } from "@/components/equipment/check-confirm-dialog"
import { EquipmentJobCard } from "@/components/equipment/job-card"
import { PairingWizardDialog } from "@/components/equipment/pairing-wizard-dialog"
import { WorkplaceEditorDialog } from "@/components/equipment/workplace-editor-dialog"
import { OptionsLoadError, functionalOptionsSection } from "@/components/shared/option-create-gate"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Separator } from "@/components/ui/separator"
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { useEquipmentPage } from "@/hooks/useEquipmentPage"
import {
  canCheckDeviceStatus,
  describeAgentConnectivity,
  describeDeviceBindingState,
  describeJobStatus,
  formatAdapterLabel,
  formatCapabilityLabel,
  formatOperationLabel,
  formatPhysicalKeyPreview,
  type ClassifiedEquipmentError,
} from "@/lib/equipment"
import { copyToClipboard, formatDateTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { EquipmentDevice } from "@/types/generated/http-contracts"

export function EquipmentPageContent() {
  const eq = useEquipmentPage()

  const [editorState, setEditorState] = useState<{ open: boolean; mode: "create" | "edit" }>({
    open: false,
    mode: "create",
  })
  const [pairingOpen, setPairingOpen] = useState(false)
  const [revokeConfirmOpen, setRevokeConfirmOpen] = useState(false)
  const [disableDeviceTarget, setDisableDeviceTarget] = useState<EquipmentDevice | null>(null)

  // Check confirmation dialog state
  const [checkDeviceTarget, setCheckDeviceTarget] = useState<EquipmentDevice | null>(null)
  const [checkError, setCheckError] = useState<ClassifiedEquipmentError | null>(null)
  const [checkConflict, setCheckConflict] = useState(false)

  const selected = eq.selectedWorkplace
  const connectivity = selected ? describeAgentConnectivity(selected, eq.canManage) : null

  const activeDevices = eq.devices.filter((d) => d.state === "active")
  const candidateDevices = eq.devices.filter((d) => d.state === "candidate")

  // Keep check target synced with latest device revision when reloaded after 409
  const matchedCheckDevice = checkDeviceTarget
    ? eq.devices.find((d) => d.id === checkDeviceTarget.id && d.state === "active") ?? null
    : null
  const liveCheckDevice = matchedCheckDevice ?? checkDeviceTarget
  const checkDeviceUnavailable = Boolean(checkDeviceTarget && !matchedCheckDevice)

  const openCheckDialog = (device: EquipmentDevice) => {
    setCheckError(null)
    setCheckConflict(false)
    setCheckDeviceTarget(device)
  }

  const closeCheckDialog = (open: boolean) => {
    if (!open) {
      setCheckDeviceTarget(null)
      setCheckError(null)
      setCheckConflict(false)
    }
  }

  const handleConfirmCheck = async () => {
    if (!selected || !liveCheckDevice) return
    setCheckError(null)
    setCheckConflict(false)
    const outcome = await eq.launchDeviceCheck(selected, liveCheckDevice)
    if (outcome.jobId) {
      setCheckDeviceTarget(null)
      setCheckError(null)
      setCheckConflict(false)
      return
    }
    if (outcome.versionConflict) {
      setCheckConflict(true)
    }
    if (outcome.error) {
      setCheckError(outcome.error)
    }
  }

  const handleConfirmRevoke = async () => {
    if (!selected?.agentId) return
    setRevokeConfirmOpen(false)
    await eq.revokeInstallation(selected.agentId)
  }

  const handleConfirmDisableDevice = async () => {
    if (!disableDeviceTarget) return
    const target = disableDeviceTarget
    setDisableDeviceTarget(null)
    await eq.decideDevice(target, false)
  }

  return (
    <div className="flex h-full min-w-0 flex-col overflow-hidden">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3 sm:px-6">
        <div className="flex min-w-0 items-center gap-2.5">
          <Cpu className="size-5 shrink-0 text-primary" aria-hidden />
          <div className="min-w-0">
            <h1 className="truncate text-base font-semibold tracking-tight">
              Подключаемое оборудование
            </h1>
            <p className="truncate text-xs text-muted-foreground">
              Рабочие места, привязка Metapus Agent, подтверждение устройств и диагностика связи
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="min-h-10 sm:min-h-9"
            onClick={() => void eq.refreshAll()}
            disabled={eq.workplacesLoading}
          >
            <RefreshCw data-icon="inline-start" className={eq.workplacesLoading ? "animate-spin" : undefined} />
            Обновить
          </Button>
          {eq.canManage && (
            <Button
              type="button"
              size="sm"
              className="min-h-10 sm:min-h-9"
              disabled={!eq.optionEnabled}
              onClick={() => setEditorState({ open: true, mode: "create" })}
              data-testid="create-workplace-button"
            >
              <Plus data-icon="inline-start" />
              Новое рабочее место
            </Button>
          )}
        </div>
      </div>

      {/* Scrollable Body */}
      <ScrollArea fitWidth className="flex-1 min-h-0">
        <div className="mx-auto flex w-full max-w-7xl min-w-0 flex-col gap-4 p-4 sm:p-6">
          {/* Functional option banners */}
          {eq.optionError && <OptionsLoadError />}

          {eq.optionDisabled && (
            <Alert data-testid="equipment-option-disabled-banner">
              <AlertCircle className="size-4" />
              <AlertTitle>Опция «Подключаемое оборудование» выключена</AlertTitle>
              <AlertDescription className="flex flex-col gap-2">
                <p>
                  Создание и изменение рабочих мест, привязка агентов, подтверждение устройств и запуск проверок недоступны.
                  {eq.canManage
                    ? " Просмотр существующих мест, истории и экстренный отзыв действующих установок остаются доступны."
                    : " Обратитесь к администратору для включения опции."}
                </p>
                {eq.isSystemAdmin && (
                  <div>
                    <Button variant="outline" size="sm" asChild>
                      <Link href={`/settings?section=${functionalOptionsSection}`}>
                        Открыть «Функциональные опции»
                      </Link>
                    </Button>
                  </div>
                )}
              </AlertDescription>
            </Alert>
          )}

          {eq.selectionNotice && (
            <Alert data-testid="equipment-selection-notice">
              <AlertCircle className="size-4" />
              <AlertDescription>{eq.selectionNotice}</AlertDescription>
            </Alert>
          )}

          {eq.workplacesError && (
            <Alert
              variant={eq.workplacesError.kind === "forbidden" ? "destructive" : "default"}
              data-testid="equipment-workplaces-error"
            >
              <ShieldAlert className="size-4" />
              <AlertTitle>{eq.workplacesError.message}</AlertTitle>
              <AlertDescription className="flex flex-col gap-2">
                {eq.workplacesError.hint && <p>{eq.workplacesError.hint}</p>}
                {eq.workplacesError.kind !== "forbidden" && eq.workplacesError.kind !== "unauthorized" && (
                  <div>
                    <Button type="button" size="sm" variant="outline" onClick={() => void eq.refreshAll()}>
                      <RefreshCw data-icon="inline-start" />
                      Повторить загрузку
                    </Button>
                  </div>
                )}
              </AlertDescription>
            </Alert>
          )}

          {/* Main grid: Workplaces selector + Details */}
          <div className="grid min-w-0 grid-cols-1 gap-4 lg:grid-cols-[20rem_minmax(0,1fr)]">
            {/* Left panel: Workplaces */}
            <section aria-label="Рабочие места" className="min-w-0">
              <Card>
                <CardHeader className="pb-3">
                  <div className="flex items-center justify-between gap-2">
                    <CardTitle className="text-sm font-semibold">Рабочие места</CardTitle>
                    <Badge variant="outline" className="tabular-nums text-xs">
                      {eq.workplaces.length}
                    </Badge>
                  </div>
                  <CardDescription className="text-xs">
                    {eq.canManage
                      ? "Доступные рабочие места по вашим организациям"
                      : "Включённые места, на которые вы назначены"}
                  </CardDescription>
                </CardHeader>
                <CardContent className="pt-0">
                  {eq.workplacesLoading && eq.workplaces.length === 0 ? (
                    <div role="status" aria-label="Загрузка рабочих мест" className="flex flex-col gap-2">
                      <Skeleton className="h-16 w-full" />
                      <Skeleton className="h-16 w-full" />
                    </div>
                  ) : eq.workplaces.length === 0 ? (
                    <Empty className="px-2 py-6" data-testid="equipment-empty-workplaces">
                      <EmptyHeader>
                        <EmptyTitle className="text-sm">
                          {eq.canManage ? "Рабочих мест пока нет" : "Нет доступных рабочих мест"}
                        </EmptyTitle>
                        <EmptyDescription className="text-xs">
                          {eq.canManage
                            ? eq.optionEnabled
                              ? "Создайте рабочее место в доступной организации, назначьте операторов и привяжите агент."
                              : "Включите опцию «Подключаемое оборудование», чтобы создать первое рабочее место."
                            : "Вы не назначены ни на одно включённое рабочее место в доступных организациях. Обратитесь к администратору."}
                        </EmptyDescription>
                      </EmptyHeader>
                      {eq.canManage && eq.optionEnabled && (
                        <Button
                          type="button"
                          size="sm"
                          onClick={() => setEditorState({ open: true, mode: "create" })}
                        >
                          <Plus data-icon="inline-start" />
                          Создать место
                        </Button>
                      )}
                    </Empty>
                  ) : (
                    <ul className="flex flex-col gap-1.5" role="listbox" aria-label="Выбор рабочего места">
                      {eq.workplaces.map((wp) => {
                        const isSelected = wp.id === eq.selectedWorkplaceId
                        const wpConn = describeAgentConnectivity(wp, eq.canManage)
                        return (
                          <li key={wp.id}>
                            <button
                              type="button"
                              role="option"
                              aria-selected={isSelected}
                              aria-current={isSelected ? "true" : undefined}
                              onClick={() => eq.selectWorkplace(wp.id)}
                              data-testid={`workplace-item-${wp.code}`}
                              className={cn(
                                "flex min-h-11 w-full flex-col gap-1.5 rounded-lg border p-3 text-left transition-colors outline-none",
                                "focus-visible:ring-[3px] focus-visible:ring-ring/40",
                                isSelected
                                  ? "border-primary bg-primary/5"
                                  : "border-border hover:bg-muted/60",
                              )}
                            >
                              <div className="flex items-start justify-between gap-2">
                                <div className="min-w-0">
                                  <span className="block truncate text-sm font-medium text-foreground">
                                    {wp.name}
                                  </span>
                                  <span className="block truncate font-mono text-xs text-muted-foreground">
                                    {wp.code}
                                  </span>
                                </div>
                                {!wp.enabled && (
                                  <Badge variant="outline" className="shrink-0 text-[11px]">
                                    Отключено
                                  </Badge>
                                )}
                              </div>

                              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                                <Building2 className="size-3.5 shrink-0" aria-hidden />
                                <span className="truncate">{eq.formatOrganization(wp.organizationId)}</span>
                              </div>

                              <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                                <Badge variant={wpConn.tone} className="text-[11px]">
                                  {wpConn.label}
                                </Badge>
                                {wp.agentVersion && (
                                  <span className="font-mono text-[11px] text-muted-foreground">
                                    v{wp.agentVersion}
                                  </span>
                                )}
                              </div>
                            </button>
                          </li>
                        )
                      })}
                    </ul>
                  )}
                </CardContent>
              </Card>
            </section>

            {/* Right panel: Selected workplace details */}
            <section aria-label="Карточка рабочего места" className="flex min-w-0 flex-col gap-4">
              {!selected ? (
                <Card>
                  <CardContent className="p-6">
                    <Empty>
                      <EmptyHeader>
                        <EmptyTitle>
                          {eq.workplaces.length > 0 ? "Выберите рабочее место" : "Рабочее место не выбрано"}
                        </EmptyTitle>
                        <EmptyDescription>
                          {eq.workplaces.length > 0
                            ? "Выберите рабочее место из списка, чтобы увидеть статус агента, устройства и историю проверок."
                            : "После появления доступного рабочего места здесь откроются статус связи агента, устройства и диагностика."}
                        </EmptyDescription>
                      </EmptyHeader>
                    </Empty>
                  </CardContent>
                </Card>
              ) : (
                <>
                  {/* Workplace summary + Agent connectivity */}
                  <Card data-testid="selected-workplace-card">
                    <CardHeader className="gap-3">
                      <div className="flex flex-wrap items-start justify-between gap-3">
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-2">
                            <CardTitle className="text-base">{selected.name}</CardTitle>
                            <Badge variant="outline" className="font-mono text-xs">
                              {selected.code}
                            </Badge>
                            <Badge variant={selected.enabled ? "secondary" : "destructive"}>
                              {selected.enabled ? "Включено" : "Отключено"}
                            </Badge>
                          </div>
                          <CardDescription className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
                            <span className="inline-flex items-center gap-1">
                              <Building2 className="size-3.5" aria-hidden />
                              {eq.formatOrganization(selected.organizationId)}
                            </span>
                            <span className="tabular-nums">Версия привязки: v{selected.version}</span>
                            {eq.canManage && selected.userIds !== undefined && (
                              <span className="tabular-nums">Назначено пользователей: {selected.userIds.length}</span>
                            )}
                          </CardDescription>
                        </div>

                        {eq.canManage && (
                          <div className="flex flex-wrap items-center gap-2">
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              className="min-h-10 sm:min-h-9"
                              disabled={!eq.optionEnabled}
                              onClick={() => setEditorState({ open: true, mode: "edit" })}
                              data-testid="edit-workplace-button"
                            >
                              <Pencil data-icon="inline-start" />
                              Изменить
                            </Button>

                            {!selected.agentId && (
                              <Button
                                type="button"
                                size="sm"
                                className="min-h-10 sm:min-h-9"
                                disabled={!eq.optionEnabled || !selected.enabled}
                                onClick={() => setPairingOpen(true)}
                                data-testid="open-pairing-wizard-button"
                              >
                                <KeyRound data-icon="inline-start" />
                                {selected.pending ? "Подтвердить заявку" : "Привязать агент"}
                              </Button>
                            )}

                            {selected.agentId && (
                              <Button
                                type="button"
                                variant="destructive"
                                size="sm"
                                className="min-h-10 sm:min-h-9"
                                disabled={eq.revokingAgentId === selected.agentId}
                                onClick={() => setRevokeConfirmOpen(true)}
                                data-testid="revoke-agent-button"
                              >
                                {eq.revokingAgentId === selected.agentId ? (
                                  <Loader2 data-icon="inline-start" className="animate-spin" />
                                ) : (
                                  <ShieldOff data-icon="inline-start" />
                                )}
                                Отозвать установку
                              </Button>
                            )}
                          </div>
                        )}
                      </div>
                    </CardHeader>

                    <CardContent className="flex flex-col gap-3">
                      {/* Agent connectivity block (explicitly separate from device state) */}
                      {connectivity && (
                        <div
                          className="flex flex-col gap-3 rounded-lg border bg-muted/30 p-3.5"
                          data-testid="agent-connectivity-panel"
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex items-center gap-2 text-sm font-medium">
                              {connectivity.kind === "online" ? (
                                <Wifi className="size-4 text-primary" aria-hidden />
                              ) : connectivity.kind === "offline" ? (
                                <WifiOff className="size-4 text-destructive" aria-hidden />
                              ) : (
                                <Radio className="size-4 text-muted-foreground" aria-hidden />
                              )}
                              <span>Связь с агентом</span>
                            </div>
                            <Badge variant={connectivity.tone} data-testid="agent-status-badge">
                              {connectivity.label}
                            </Badge>
                          </div>

                          <p className="text-xs text-muted-foreground">{connectivity.description}</p>

                          <dl className="grid grid-cols-1 gap-3 text-xs sm:grid-cols-3">
                            <div className="flex flex-col gap-0.5">
                              <dt className="text-muted-foreground">Последний контакт</dt>
                              <dd className="tabular-nums font-medium text-foreground" data-testid="agent-last-seen">
                                {selected.lastSeen ? formatDateTime(selected.lastSeen) : "Контакта ещё не было"}
                              </dd>
                            </div>
                            <div className="flex flex-col gap-0.5">
                              <dt className="text-muted-foreground">Версия агента</dt>
                              <dd className="font-mono font-medium text-foreground" data-testid="agent-version">
                                {selected.agentVersion || "—"}
                              </dd>
                            </div>
                            <div className="flex flex-col gap-0.5">
                              <dt className="text-muted-foreground">Статус установки</dt>
                              <dd className="font-medium text-foreground">
                                {eq.canManage
                                  ? selected.agentId
                                    ? `Активна (${selected.agentId.slice(0, 8)}…)`
                                    : selected.pending
                                      ? `Ожидает сверки (${selected.pending.checkId})`
                                      : "Не привязана"
                                  : selected.online
                                    ? "Доступна для проверки"
                                    : "Не на связи"}
                              </dd>
                            </div>
                          </dl>

                          {eq.canManage && selected.pending && !selected.agentId && (
                            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-background px-3 py-2">
                              <span className="text-xs">
                                Ожидает подтверждения заявка с <strong className="font-mono">checkId: {selected.pending.checkId}</strong>
                              </span>
                              <Button
                                type="button"
                                size="sm"
                                disabled={!eq.optionEnabled || !selected.enabled}
                                onClick={() => setPairingOpen(true)}
                              >
                                <ShieldCheck data-icon="inline-start" />
                                Сверить и подтвердить
                              </Button>
                            </div>
                          )}
                        </div>
                      )}
                    </CardContent>
                  </Card>

                  {/* Devices card */}
                  <Card data-testid="equipment-devices-card">
                    <CardHeader className="pb-3">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <CardTitle className="text-sm font-semibold">Устройства рабочего места</CardTitle>
                          <CardDescription className="text-xs">
                            Состояние конкретного устройства проверяется отдельной командой и не равно статусу связи агента
                          </CardDescription>
                        </div>
                        <Badge variant="outline" className="tabular-nums text-xs">
                          Подтверждено: {activeDevices.length}
                          {eq.canManage && candidateDevices.length > 0 ? ` · Кандидатов: ${candidateDevices.length}` : ""}
                        </Badge>
                      </div>
                    </CardHeader>

                    <CardContent className="flex flex-col gap-4">
                      {eq.devicesError && (
                        <Alert variant="destructive">
                          <AlertCircle className="size-4" />
                          <AlertTitle>{eq.devicesError.message}</AlertTitle>
                          {eq.devicesError.hint && <AlertDescription>{eq.devicesError.hint}</AlertDescription>}
                        </Alert>
                      )}

                      {eq.devicesLoading && eq.devices.length === 0 ? (
                        <div className="flex flex-col gap-2">
                          <Skeleton className="h-16 w-full" />
                          <Skeleton className="h-16 w-full" />
                        </div>
                      ) : activeDevices.length === 0 && (!eq.canManage || candidateDevices.length === 0) ? (
                        <Empty className="py-6" data-testid="equipment-empty-devices">
                          <EmptyHeader>
                            <EmptyTitle className="text-sm">
                              {eq.canManage ? "Устройства ещё не обнаружены" : "Нет подтверждённых устройств"}
                            </EmptyTitle>
                            <EmptyDescription className="text-xs">
                              {eq.canManage
                                ? !selected.agentId
                                  ? "Сначала привяжите и подтвердите установку Metapus Agent на этом рабочем месте."
                                  : !selected.lastSeen
                                    ? "Запустите Metapus Agent на рабочем месте, чтобы он передал список обнаруженных устройств."
                                    : "Агент передал пустой список устройств. Проверьте подключение оборудования и адаптер агента."
                                : "На этом рабочем месте пока нет подтверждённых администратором устройств для диагностики."}
                            </EmptyDescription>
                          </EmptyHeader>
                        </Empty>
                      ) : (
                        <>
                          {/* Confirmed / Active devices */}
                          <div className="flex flex-col gap-2">
                            <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                              Подтверждённые устройства
                            </h3>
                            {activeDevices.length === 0 ? (
                              <p className="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">
                                {eq.canManage
                                  ? "Подтверждённых устройств пока нет — подтвердите кандидата ниже, чтобы разрешить диагностику."
                                  : "Нет подтверждённых устройств."}
                              </p>
                            ) : (
                              <div className="flex flex-col gap-2">
                                {activeDevices.map((device) => {
                                  const stateBadge = describeDeviceBindingState(device.state)
                                  const busy = eq.deviceActionId === device.id || eq.checkingDeviceId === device.id
                                  const canRunCheck =
                                    eq.canDiagnose &&
                                    eq.optionEnabled &&
                                    selected.enabled &&
                                    canCheckDeviceStatus(device)
                                  return (
                                    <div
                                      key={device.id}
                                      data-testid={`active-device-${device.id}`}
                                      className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3"
                                    >
                                      <div className="flex min-w-0 flex-1 flex-col gap-1">
                                        <div className="flex flex-wrap items-center gap-2">
                                          <span className="text-sm font-medium text-foreground">
                                            {formatAdapterLabel(device.adapter)}
                                          </span>
                                          <Badge variant={stateBadge.tone} className="text-[11px]">
                                            {stateBadge.label}
                                          </Badge>
                                          <span className="tabular-nums text-xs text-muted-foreground">
                                            v{device.version}
                                          </span>
                                        </div>

                                        <div className="flex flex-wrap items-center gap-1.5">
                                          {device.capabilities.map((cap) => (
                                            <Badge key={cap} variant="outline" className="text-[11px] font-normal">
                                              {formatCapabilityLabel(cap)}
                                            </Badge>
                                          ))}
                                        </div>

                                        {eq.canManage && device.physicalKey && (
                                          <div className="flex items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
                                            <span>Ключ: {formatPhysicalKeyPreview(device.physicalKey)}</span>
                                            <Button
                                              type="button"
                                              variant="ghost"
                                              size="icon"
                                              className="size-6"
                                              onClick={() => {
                                                copyToClipboard(device.physicalKey!)
                                                toast.success("Отпечаток физического ключа скопирован")
                                              }}
                                              aria-label="Скопировать отпечаток физического ключа"
                                            >
                                              <Copy className="size-3" />
                                            </Button>
                                          </div>
                                        )}
                                      </div>

                                      <div className="flex flex-wrap items-center gap-2">
                                        {eq.canDiagnose && (
                                          <Button
                                            type="button"
                                            size="sm"
                                            className="min-h-10 sm:min-h-9"
                                            disabled={!canRunCheck || busy}
                                            onClick={() => openCheckDialog(device)}
                                            data-testid={`check-device-button-${device.id}`}
                                          >
                                            {eq.checkingDeviceId === device.id ? (
                                              <Loader2 data-icon="inline-start" className="animate-spin" />
                                            ) : (
                                              <Activity data-icon="inline-start" />
                                            )}
                                            Проверить состояние
                                          </Button>
                                        )}
                                        {eq.canManage && (
                                          <Button
                                            type="button"
                                            variant="outline"
                                            size="sm"
                                            className="min-h-10 sm:min-h-9"
                                            disabled={busy}
                                            onClick={() => setDisableDeviceTarget(device)}
                                            data-testid={`disable-device-button-${device.id}`}
                                          >
                                            <Ban data-icon="inline-start" />
                                            Отключить
                                          </Button>
                                        )}
                                      </div>
                                    </div>
                                  )
                                })}
                              </div>
                            )}
                          </div>

                          {/* Candidate devices (manager only — distinct step from pairing approval) */}
                          {eq.canManage && candidateDevices.length > 0 && (
                            <>
                              <Separator />
                              <div className="flex flex-col gap-2" data-testid="candidate-devices-section">
                                <div>
                                  <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                                    Обнаруженные кандидаты (требуют подтверждения)
                                  </h3>
                                  <p className="text-xs text-muted-foreground">
                                    Подтверждение устройства выполняется отдельно от привязки агента. При замене устройства или смене версии драйвера прежнее подтверждение сбрасывается.
                                  </p>
                                </div>
                                <div className="flex flex-col gap-2">
                                  {candidateDevices.map((device) => {
                                    const busy = eq.deviceActionId === device.id
                                    const canApprove = eq.optionEnabled && selected.enabled && Boolean(selected.agentId)
                                    return (
                                      <div
                                        key={device.id}
                                        data-testid={`candidate-device-${device.id}`}
                                        className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-dashed bg-muted/20 p-3"
                                      >
                                        <div className="flex min-w-0 flex-1 flex-col gap-1">
                                          <div className="flex flex-wrap items-center gap-2">
                                            <span className="text-sm font-medium text-foreground">
                                              {formatAdapterLabel(device.adapter)}
                                            </span>
                                            <Badge variant="secondary" className="text-[11px]">
                                              Кандидат
                                            </Badge>
                                            <span className="tabular-nums text-xs text-muted-foreground">
                                              v{device.version}
                                            </span>
                                          </div>
                                          <div className="flex flex-wrap items-center gap-1.5">
                                            {device.capabilities.map((cap) => (
                                              <Badge key={cap} variant="outline" className="text-[11px] font-normal">
                                                {formatCapabilityLabel(cap)}
                                              </Badge>
                                            ))}
                                          </div>
                                          {device.physicalKey && (
                                            <div className="flex items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
                                              <span>Ключ (SHA-256): {formatPhysicalKeyPreview(device.physicalKey)}</span>
                                              <Button
                                                type="button"
                                                variant="ghost"
                                                size="icon"
                                                className="size-6"
                                                onClick={() => {
                                                  copyToClipboard(device.physicalKey!)
                                                  toast.success("Отпечаток физического ключа скопирован")
                                                }}
                                                aria-label="Скопировать отпечаток физического ключа"
                                              >
                                                <Copy className="size-3" />
                                              </Button>
                                            </div>
                                          )}
                                        </div>

                                        <div className="flex flex-wrap items-center gap-2">
                                          <Button
                                            type="button"
                                            size="sm"
                                            className="min-h-10 sm:min-h-9"
                                            disabled={!canApprove || busy}
                                            onClick={() => void eq.decideDevice(device, true)}
                                            data-testid={`approve-device-button-${device.id}`}
                                          >
                                            {busy ? (
                                              <Loader2 data-icon="inline-start" className="animate-spin" />
                                            ) : (
                                              <CheckCircle2 data-icon="inline-start" />
                                            )}
                                            Разрешить устройство
                                          </Button>
                                          <Button
                                            type="button"
                                            variant="outline"
                                            size="sm"
                                            className="min-h-10 sm:min-h-9"
                                            disabled={busy}
                                            onClick={() => setDisableDeviceTarget(device)}
                                            data-testid={`disable-candidate-button-${device.id}`}
                                          >
                                            <Ban data-icon="inline-start" />
                                            Отклонить
                                          </Button>
                                        </div>
                                      </div>
                                    )
                                  })}
                                </div>
                              </div>
                            </>
                          )}
                        </>
                      )}
                    </CardContent>
                  </Card>

                  {/* Jobs History card */}
                  <Card data-testid="equipment-history-card">
                    <CardHeader className="pb-3">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          <History className="size-4 text-muted-foreground" aria-hidden />
                          <div>
                            <CardTitle className="text-sm font-semibold">История проверок</CardTitle>
                            <CardDescription className="text-xs">
                              Сохранённые задания диагностики на сервере — открываются после повторного входа и с других устройств
                            </CardDescription>
                          </div>
                        </div>
                        <Badge variant="outline" className="tabular-nums text-xs">
                          Загружено: {eq.jobs.length}
                        </Badge>
                      </div>
                    </CardHeader>

                    <CardContent className="flex flex-col gap-3">
                      {eq.jobsError && (
                        <Alert variant="destructive">
                          <AlertCircle className="size-4" />
                          <AlertTitle>{eq.jobsError.message}</AlertTitle>
                          {eq.jobsError.hint && <AlertDescription>{eq.jobsError.hint}</AlertDescription>}
                        </Alert>
                      )}

                      {eq.jobsLoading && eq.jobs.length === 0 ? (
                        <div className="flex flex-col gap-2">
                          <Skeleton className="h-12 w-full" />
                          <Skeleton className="h-12 w-full" />
                        </div>
                      ) : eq.jobs.length === 0 ? (
                        <Empty className="py-6" data-testid="equipment-empty-history">
                          <EmptyHeader>
                            <EmptyTitle className="text-sm">История проверок пуста</EmptyTitle>
                            <EmptyDescription className="text-xs">
                              Запустите проверку подтверждённого устройства — созданное задание появится здесь и сохранится на сервере.
                            </EmptyDescription>
                          </EmptyHeader>
                        </Empty>
                      ) : (
                        <>
                          <div className="flex flex-col divide-y rounded-lg border">
                            {eq.jobs.map((job) => {
                              const statusView = describeJobStatus(job)
                              return (
                                <button
                                  key={job.id}
                                  type="button"
                                  onClick={() => eq.setOpenJobId(job.id)}
                                  data-testid={`job-history-row-${job.id}`}
                                  className="flex min-h-12 w-full flex-wrap items-center justify-between gap-2 px-3 py-2.5 text-left text-sm transition-colors hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40"
                                >
                                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                                    <div className="flex flex-wrap items-center gap-2">
                                      <span className="font-medium text-foreground">
                                        {formatOperationLabel(job.operation)}
                                      </span>
                                      <Badge variant={statusView.tone} className="text-[11px]">
                                        {statusView.label}
                                      </Badge>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
                                      <span className="tabular-nums">{formatDateTime(job.createdAt)}</span>
                                      <span className="font-mono">{job.id.slice(0, 8)}…</span>
                                      <span className="tabular-nums">v{job.version}</span>
                                    </div>
                                  </div>
                                  <span className="shrink-0 text-xs font-medium text-primary">
                                    Открыть карточку
                                  </span>
                                </button>
                              )
                            })}
                          </div>

                          {eq.jobsCursor && (
                            <div className="flex justify-center pt-1">
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                className="min-h-10 sm:min-h-9"
                                onClick={() => void eq.loadMoreJobs()}
                                disabled={eq.jobsLoadingMore}
                                data-testid="load-more-jobs-button"
                              >
                                {eq.jobsLoadingMore && <Loader2 data-icon="inline-start" className="animate-spin" />}
                                Загрузить ещё
                              </Button>
                            </div>
                          )}
                        </>
                      )}
                    </CardContent>
                  </Card>
                </>
              )}
            </section>
          </div>
        </div>
      </ScrollArea>

      {/* Create / Edit Workplace Dialog */}
      {eq.canManage && (
        <WorkplaceEditorDialog
          open={editorState.open}
          onOpenChange={(open) => setEditorState((prev) => ({ ...prev, open }))}
          mode={editorState.mode}
          workplace={editorState.mode === "edit" ? selected : null}
          organizations={eq.organizations}
          formatOrganization={eq.formatOrganization}
          onCreate={eq.createWorkplace}
          onUpdate={eq.updateWorkplace}
          onReloadWorkplace={eq.reloadSingleWorkplace}
        />
      )}

      {/* Agent Pairing Wizard Dialog */}
      {eq.canManage && (
        <PairingWizardDialog
          open={pairingOpen}
          onOpenChange={setPairingOpen}
          workplace={selected}
          organizationLabel={selected ? eq.formatOrganization(selected.organizationId) : ""}
          tenantId={eq.tenantId}
          onCompleted={eq.refreshAll}
        />
      )}

      {/* Explicit Device Check Confirmation Dialog */}
      <CheckConfirmDialog
        open={checkDeviceTarget !== null}
        onOpenChange={closeCheckDialog}
        workplace={selected}
        organizationLabel={selected ? eq.formatOrganization(selected.organizationId) : ""}
        device={liveCheckDevice}
        submitting={eq.checkingDeviceId !== null}
        hasPendingKey={Boolean(selected && liveCheckDevice && eq.hasPendingCheckFor(selected, liveCheckDevice))}
        deviceUnavailable={checkDeviceUnavailable}
        error={checkError}
        versionConflict={checkConflict}
        onConfirm={handleConfirmCheck}
      />

      {/* Job Card Sheet */}
      <Sheet open={eq.openJobId !== null} onOpenChange={(open) => !open && eq.setOpenJobId(null)}>
        <SheetContent side="right" className="flex w-full flex-col gap-4 overflow-y-auto sm:max-w-xl">
          <SheetHeader>
            <SheetTitle>Карточка задания оборудования</SheetTitle>
            <SheetDescription>
              Состояние обновляется с сервера, пока страница открыта и видима. Закрытие вкладки не отменяет задание.
            </SheetDescription>
          </SheetHeader>
          {eq.openJobId && (
            <EquipmentJobCard
              jobId={eq.openJobId}
              canDiagnose={eq.canDiagnose}
              workplaceName={selected ? `${selected.name} (${selected.code})` : undefined}
              organizationLabel={selected ? eq.formatOrganization(selected.organizationId) : undefined}
              onUpdated={eq.syncJobInList}
            />
          )}
        </SheetContent>
      </Sheet>

      {/* Separate Confirmation for Revoking Active Agent Installation (step-up equipment.revoke) */}
      <AlertDialog open={revokeConfirmOpen} onOpenChange={setRevokeConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Отозвать действующую установку агента?</AlertDialogTitle>
            <AlertDialogDescription>
              Действующая установка рабочего места «{selected?.name}» потеряет доступ на всех репликах, все привязанные устройства будут отключены, а версия привязки увеличится. История проверок сохранится. Потребуется повторное подтверждение входа (MFA step-up).
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Отмена</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleConfirmRevoke()} data-testid="confirm-revoke-agent-button">
              Отозвать установку
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Separate Confirmation for Disabling a Device */}
      <AlertDialog
        open={disableDeviceTarget !== null}
        onOpenChange={(open) => !open && setDisableDeviceTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Отключить устройство?</AlertDialogTitle>
            <AlertDialogDescription>
              Устройство «{disableDeviceTarget ? formatAdapterLabel(disableDeviceTarget.adapter) : ""}» будет отключено от рабочего места. При повторном обнаружении агентом потребуется новое подтверждение.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Отмена</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleConfirmDisableDevice()} data-testid="confirm-disable-device-button">
              Отключить устройство
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
