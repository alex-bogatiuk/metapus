"use client"

import { AlertCircle, Activity, Loader2, RefreshCw } from "lucide-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  formatAdapterLabel,
  formatCapabilityLabel,
  type ClassifiedEquipmentError,
} from "@/lib/equipment"
import type { EquipmentDevice, EquipmentWorkplace } from "@/types/generated/http-contracts"

export interface CheckConfirmDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workplace: EquipmentWorkplace | null
  organizationLabel: string
  device: EquipmentDevice | null
  submitting: boolean
  hasPendingKey: boolean
  deviceUnavailable?: boolean
  error: ClassifiedEquipmentError | null
  versionConflict: boolean
  onConfirm: () => Promise<void>
}

export function CheckConfirmDialog({
  open,
  onOpenChange,
  workplace,
  organizationLabel,
  device,
  submitting,
  hasPendingKey,
  deviceUnavailable = false,
  error,
  versionConflict,
  onConfirm,
}: CheckConfirmDialogProps) {
  if (!workplace || !device) return null

  return (
    <Dialog open={open} onOpenChange={(next) => !submitting && onOpenChange(next)}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Подтверждение проверки устройства</DialogTitle>
          <DialogDescription>
            Сверьте организацию, рабочее место и устройство перед запуском безопасного чтения состояния.
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-4">
          <dl className="grid grid-cols-1 gap-3 rounded-lg border bg-muted/30 p-3 text-sm sm:grid-cols-2">
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Организация</dt>
              <dd className="font-medium">{organizationLabel}</dd>
            </div>
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Рабочее место</dt>
              <dd className="font-medium">
                {workplace.name} ({workplace.code})
              </dd>
            </div>
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Устройство</dt>
              <dd className="font-medium">{formatAdapterLabel(device.adapter)}</dd>
            </div>
            <div className="flex flex-col gap-0.5">
              <dt className="text-xs text-muted-foreground">Действие</dt>
              <dd className="font-medium">Проверка состояния (device.status@1)</dd>
            </div>
            <div className="flex flex-col gap-1 sm:col-span-2">
              <dt className="text-xs text-muted-foreground">Поддерживаемые возможности</dt>
              <dd className="flex flex-wrap gap-1.5">
                {device.capabilities.map((cap) => (
                  <Badge key={cap} variant="outline" className="text-xs">
                    {formatCapabilityLabel(cap)}
                  </Badge>
                ))}
              </dd>
            </div>
            <div className="flex flex-col gap-0.5 sm:col-span-2">
              <dt className="text-xs text-muted-foreground">Версии привязки и устройства</dt>
              <dd className="tabular-nums text-xs text-muted-foreground">
                Рабочее место v{workplace.version} · Устройство v{device.version}
              </dd>
            </div>
          </dl>

          {!workplace.online && (
            <Alert>
              <AlertCircle className="size-4" />
              <AlertTitle>Агент сейчас не на связи</AlertTitle>
              <AlertDescription>
                Задание будет поставлено в очередь. Если агент не подключится в течение 30 секунд, срок запуска истечёт без выполнения.
              </AlertDescription>
            </Alert>
          )}

          {hasPendingKey && !versionConflict && (
            <Alert>
              <RefreshCw className="size-4" />
              <AlertTitle>Повтор той же операции</AlertTitle>
              <AlertDescription>
                Ответ на предыдущую попытку не получен. Повторный запуск отправит запрос с тем же ключом идемпотентности и не создаст дубль задания.
              </AlertDescription>
            </Alert>
          )}

          {deviceUnavailable && (
            <Alert variant="destructive">
              <AlertCircle className="size-4" />
              <AlertTitle>Устройство больше недоступно</AlertTitle>
              <AlertDescription>
                После обновления данных устройство исчезло или было отключено. Закройте окно и выберите актуальное подтверждённое устройство.
              </AlertDescription>
            </Alert>
          )}

          {versionConflict && !deviceUnavailable && (
            <Alert variant="destructive">
              <AlertCircle className="size-4" />
              <AlertTitle>Параметры цели обновились</AlertTitle>
              <AlertDescription>
                Данные рабочего места или устройства изменились на сервере и уже перечитаны. Проверьте актуальные версии выше и подтвердите запуск заново.
              </AlertDescription>
            </Alert>
          )}

          {error && !versionConflict && (
            <Alert variant="destructive">
              <AlertCircle className="size-4" />
              <AlertTitle>{error.message}</AlertTitle>
              {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
            </Alert>
          )}
        </div>

        <DialogFooter className="gap-2">
          <Button
            type="button"
            variant="outline"
            className="min-h-10 sm:min-h-9"
            onClick={() => onOpenChange(false)}
            disabled={submitting}
          >
            Отмена
          </Button>
          <Button
            type="button"
            className="min-h-10 sm:min-h-9"
            onClick={() => void onConfirm()}
            disabled={submitting || deviceUnavailable}
            data-testid="confirm-device-check-button"
          >
            {submitting ? (
              <Loader2 data-icon="inline-start" className="animate-spin" />
            ) : (
              <Activity data-icon="inline-start" />
            )}
            {hasPendingKey ? "Повторить отправку" : "Запустить проверку"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
