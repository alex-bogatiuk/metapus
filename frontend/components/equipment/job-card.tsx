"use client"

import Link from "next/link"
import {
  AlertCircle,
  CheckCircle2,
  Clock,
  Copy,
  ExternalLink,
  Loader2,
  RefreshCw,
  ShieldAlert,
  XCircle,
} from "lucide-react"
import { toast } from "sonner"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Separator } from "@/components/ui/separator"
import { Skeleton } from "@/components/ui/skeleton"
import { useEquipmentJob } from "@/hooks/useEquipmentJob"
import {
  describeDeviceStateLabel,
  describeJobStatus,
  describeResultCodeLabel,
  formatOperationLabel,
  isActiveJobStatus,
} from "@/lib/equipment"
import { copyToClipboard, formatDateTime } from "@/lib/format"
import type { EquipmentJob } from "@/types/generated/http-contracts"

export interface EquipmentJobCardProps {
  jobId: string
  canDiagnose: boolean
  workplaceName?: string
  organizationLabel?: string
  standalone?: boolean
  routePrefix?: string
  onUpdated?: (job: EquipmentJob) => void
  onTerminal?: (job: EquipmentJob) => void
}

function StatusIcon({ status, cancelRequested }: { status: string; cancelRequested?: boolean }) {
  if (status === "succeeded") return <CheckCircle2 className="size-4 shrink-0 text-primary" aria-hidden />
  if (status === "failed" || status === "expired" || status === "uncertain") {
    return <XCircle className="size-4 shrink-0 text-destructive" aria-hidden />
  }
  if (status === "cancelled") return <XCircle className="size-4 shrink-0 text-muted-foreground" aria-hidden />
  if (cancelRequested) return <Clock className="size-4 shrink-0 text-muted-foreground" aria-hidden />
  return <Loader2 className="size-4 shrink-0 animate-spin text-primary" aria-hidden />
}

export function EquipmentJobCard({
  jobId,
  canDiagnose,
  workplaceName,
  organizationLabel,
  standalone = false,
  routePrefix = "/admin/equipment",
  onUpdated,
  onTerminal,
}: EquipmentJobCardProps) {
  const state = useEquipmentJob(jobId, {
    enabled: Boolean(jobId),
    routePrefix,
    onUpdated,
    onTerminal,
  })

  const { job, loading, refreshing, polling, error, cancelling, cancelNotice, refresh, cancel } = state

  if (loading && !job) {
    return (
      <div role="status" aria-label="Загрузка карточки задания" className="flex flex-col gap-3">
        <Skeleton className="h-6 w-48" />
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-20 w-full" />
      </div>
    )
  }

  if (error && !job) {
    return (
      <Alert variant={error.kind === "forbidden" || error.kind === "not_found" ? "destructive" : "default"}>
        <ShieldAlert className="size-4" />
        <AlertTitle>
          {error.kind === "forbidden"
            ? "Доступ к заданию запрещён"
            : error.kind === "not_found"
              ? "Задание недоступно или не найдено"
              : "Не удалось загрузить задание"}
        </AlertTitle>
        <AlertDescription className="flex flex-col gap-3">
          <p>{error.message}</p>
          {error.hint && <p className="text-xs text-muted-foreground">{error.hint}</p>}
          {error.kind !== "forbidden" && error.kind !== "not_found" && (
            <div>
              <Button type="button" size="sm" variant="outline" onClick={() => void refresh()}>
                <RefreshCw data-icon="inline-start" />
                Повторить
              </Button>
            </div>
          )}
        </AlertDescription>
      </Alert>
    )
  }

  if (!job) return null

  const statusView = describeJobStatus(job)
  const deviceStateLabel = describeDeviceStateLabel(job.deviceState)
  const resultCodeLabel = describeResultCodeLabel(job.resultCode)
  const canCancel = canDiagnose && isActiveJobStatus(job.status) && !job.cancelRequested
  const directPath = `/admin/equipment/jobs/${job.id}`

  const handleCopyId = () => {
    copyToClipboard(job.id)
    toast.success("Идентификатор задания скопирован")
  }

  const handleCopyLink = () => {
    const url = typeof window !== "undefined" ? `${window.location.origin}${directPath}` : directPath
    copyToClipboard(url)
    toast.success("Ссылка на карточку задания скопирована")
  }

  return (
    <div className="flex flex-col gap-4" data-testid="equipment-job-card" data-job-id={job.id} data-job-status={job.status}>
      <Card>
        <CardHeader className="gap-2">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div className="flex min-w-0 flex-col gap-1">
              <CardTitle className="flex items-center gap-2 text-base">
                <StatusIcon status={job.status} cancelRequested={job.cancelRequested} />
                <span className="truncate">{formatOperationLabel(job.operation)}</span>
              </CardTitle>
              <CardDescription className="flex flex-wrap items-center gap-2 font-mono text-xs">
                <span className="break-all">{job.id}</span>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="size-7"
                  onClick={handleCopyId}
                  aria-label="Скопировать идентификатор задания"
                  title="Скопировать ID задания"
                >
                  <Copy className="size-3.5" />
                </Button>
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={statusView.tone} data-testid="equipment-job-status-badge">
                {statusView.label}
              </Badge>
              {polling && (
                <Badge variant="outline" className="gap-1 text-xs font-normal">
                  <Loader2 className="size-3 animate-spin" aria-hidden />
                  Обновляется
                </Badge>
              )}
            </div>
          </div>
        </CardHeader>

        <CardContent className="flex flex-col gap-4">
          <div className="rounded-md border bg-muted/40 p-3 text-sm">
            <p className="font-medium text-foreground">{statusView.summary}</p>
            {statusView.nextStep && (
              <p className="mt-1 text-xs text-muted-foreground">{statusView.nextStep}</p>
            )}
          </div>

          {job.cancelRequested && job.status === "running" && (
            <Alert>
              <Clock className="size-4" />
              <AlertTitle>Запрошена отмена</AlertTitle>
              <AlertDescription>
                Команда уже выполняется на агенте. Запрос отмены зафиксирован сервером, но окончательный итог зависит от ответа драйвера.
              </AlertDescription>
            </Alert>
          )}

          {cancelNotice && (
            <Alert>
              <AlertCircle className="size-4" />
              <AlertDescription>{cancelNotice}</AlertDescription>
            </Alert>
          )}

          {error && (
            <Alert variant="destructive">
              <AlertCircle className="size-4" />
              <AlertTitle>{error.message}</AlertTitle>
              {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
            </Alert>
          )}

          <dl className="grid grid-cols-1 gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
            {organizationLabel && (
              <div className="flex flex-col gap-0.5">
                <dt className="text-xs text-muted-foreground">Организация</dt>
                <dd className="font-medium">{organizationLabel}</dd>
              </div>
            )}
            {workplaceName && (
              <div className="flex flex-col gap-0.5">
                <dt className="text-xs text-muted-foreground">Рабочее место</dt>
                <dd className="font-medium">{workplaceName}</dd>
              </div>
            )}
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Создано</dt>
              <dd className="tabular-nums font-medium">{formatDateTime(job.createdAt)}</dd>
            </div>
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Версия состояния</dt>
              <dd className="tabular-nums font-medium">{job.version}</dd>
            </div>
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Код результата</dt>
              <dd className="font-medium" data-testid="equipment-job-result-code">
                {resultCodeLabel ?? "Ожидается"}
              </dd>
            </div>
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Состояние устройства</dt>
              <dd className="font-medium" data-testid="equipment-job-device-state">
                {deviceStateLabel ?? (job.status === "succeeded" ? "Не применимо" : "Нет подтверждённого состояния")}
              </dd>
            </div>
          </dl>

          {job.marking && (
            <>
              <Separator />
              <div className="flex flex-col gap-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  Стендовая проверка маркировки (D01)
                </h3>
                <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
                  <div className="flex flex-col gap-0.5">
                    <dt className="text-xs text-muted-foreground">Решение эмулятора</dt>
                    <dd className="font-medium">
                      {job.marking.decision === "allow" ? "Тестовое разрешение (allow)" : "Отказ (deny)"}
                    </dd>
                  </div>
                  <div className="flex flex-col gap-0.5">
                    <dt className="text-xs text-muted-foreground">Источник</dt>
                    <dd className="font-medium">
                      {job.marking.source === "emulator.local" ? "Локальный модуль эмулятора" : "Онлайн-эмулятор"}
                    </dd>
                  </div>
                  <div className="flex flex-col gap-0.5">
                    <dt className="text-xs text-muted-foreground">Время проверки</dt>
                    <dd className="tabular-nums font-medium">{formatDateTime(job.marking.checkedAt)}</dd>
                  </div>
                  <div className="flex flex-col gap-0.5">
                    <dt className="text-xs text-muted-foreground">Идентификатор проверки</dt>
                    <dd className="break-all font-mono text-xs">{job.marking.reference}</dd>
                  </div>
                </dl>
              </div>
            </>
          )}

          <Separator />

          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="min-h-10 sm:min-h-9"
              onClick={() => void refresh()}
              disabled={refreshing}
            >
              <RefreshCw data-icon="inline-start" className={refreshing ? "animate-spin" : undefined} />
              Обновить
            </Button>

            {canCancel && (
              <Button
                type="button"
                variant="destructive"
                size="sm"
                className="min-h-10 sm:min-h-9"
                onClick={() => void cancel()}
                disabled={cancelling}
              >
                {cancelling ? (
                  <Loader2 data-icon="inline-start" className="animate-spin" />
                ) : (
                  <XCircle data-icon="inline-start" />
                )}
                Отменить задание
              </Button>
            )}

            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="min-h-10 sm:min-h-9"
              onClick={handleCopyLink}
            >
              <Copy data-icon="inline-start" />
              Скопировать ссылку
            </Button>

            {!standalone && (
              <Button type="button" variant="ghost" size="sm" className="min-h-10 sm:min-h-9" asChild>
                <Link href={directPath}>
                  <ExternalLink data-icon="inline-start" />
                  Открыть отдельно
                </Link>
              </Button>
            )}
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
