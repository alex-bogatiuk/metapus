"use client"

import Link from "next/link"
import { useState } from "react"
import useSWR from "swr"
import { toast } from "sonner"
import { z } from "zod"
import type { DocumentActionsContext } from "@/components/shared/auto-form"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger,
} from "@/components/ui/alert-dialog"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { getSessionGeneration } from "@/lib/auth-scope"
import { moneyText } from "@/lib/grid-paste"
import { minorUnitsSchema } from "@/lib/money"
import { optionState } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"
import { SERVICE_APPOINTMENTS_KEY } from "../lib/service-appointments"

const handover = "vehicle_handover"
const receipt = z.object({ debt: minorUnitsSchema, handedOverAt: z.string().datetime({ offset: true }).optional() })
const transitions = new Map([
  ["draft", { label: "Начать работы", stateId: "01960000-0000-7000-8000-000000000102" }],
  ["in_progress", { label: "Завершить работы", stateId: "01960000-0000-7000-8000-000000000103" }],
  ["completed", { label: "Закрыть наряд", stateId: "01960000-0000-7000-8000-000000000104" }],
])

export function ServiceActions({ saved, ...context }: DocumentActionsContext) {
  if ((!saved.vehicleId && !saved.repairKindId) || saved.deletionMark || saved.status === "cancelled") return null
  return <VisitActions {...context} saved={saved} key={String(saved.version)} />
}

function VisitActions({ id, saved, draft, busy, dirty, postWith, basedOn, currency }: DocumentActionsContext) {
  const { has } = usePermissions()
  const optionAccess = useOptionAccess()
  const canSchedule =
    (saved.status === "draft" || saved.status === "in_progress") &&
    optionState("resource_scheduling", optionAccess) === "enabled" &&
    has(`processing:${SERVICE_APPOINTMENTS_KEY}:run`)
  const [delivering, setDelivering] = useState(false)
  const version = saved.version
  const closed = saved.status === "closed" && saved.posted === true
  const check = closed && has("processing:vehicle_handover:run") && typeof version === "number"
  const { data, error, mutate, isValidating } = useSWR(
    check ? [getSessionGeneration(), handover, id, version] : null,
    async () => receipt.parse((await processingsApi.preview(handover, "status", { orderId: id, version })).data),
    { shouldRetryOnError: false, revalidateOnFocus: true },
  )
  const next = transitions.get(String(saved.status))
  const canAdvance = postWith && has("document:work_order:update") && has("document:work_order:post")
  const payments = saved.posted && saved.status !== "draft" && data?.debt !== "0"
    ? basedOn.filter(item => ["cash-receipt", "bank-receipt"].includes(item.routePrefix)) : []
  const locked = busy || delivering
  const issued = data?.handedOverAt
  const amount = data && currency ? moneyText(data.debt, currency.scale) + " " + currency.code : undefined

  async function deliver() {
    if (dirty || locked || isValidating || error || issued || data?.debt !== "0") return
    setDelivering(true)
    try {
      const result = await processingsApi.run(handover, "deliver", { orderId: id, version })
      await mutate(receipt.parse(result.result?.data), { revalidate: false })
      toast.success("Автомобиль выдан")
    } catch (reason) {
      showApiError(reason instanceof Error ? reason : null, "Не удалось подтвердить выдачу автомобиля")
      await mutate().catch(() => undefined)
    } finally {
      setDelivering(false)
    }
  }

  if (!check && !payments.length && !(canAdvance && next) && !canSchedule) return null
  return (
    <div role="group" aria-label="Приёмка и выдача" className="flex shrink-0 flex-wrap items-center gap-2 border-b bg-muted/30 px-6 py-2 text-sm">
      {canAdvance && next && (
        <Button type="button" size="sm" disabled={locked || saved.stateId !== draft.stateId}
          onClick={() => postWith({ stateId: next.stateId })}>{next.label}</Button>
      )}
      {canSchedule && (
        <Button asChild size="sm" variant="outline">
          <Link href={`/processings/${SERVICE_APPOINTMENTS_KEY}?workOrderId=${id}`}>Записать в сервис</Link>
        </Button>
      )}
      {check && (
        <span role="status" className="tabular-nums">
          {error ? "Не удалось проверить расчёты" : !data ? "Проверка расчётов…"
            : issued ? `Автомобиль выдан ${new Date(issued).toLocaleString("ru-RU")}${data.debt !== "0" ? " · Есть долг" : ""}`
            : data.debt === "0" ? "Оплачено полностью" : amount ? `К оплате ${amount}` : "Ожидается оплата"}
        </span>
      )}
      {check && <Button type="button" size="sm" variant="ghost" disabled={locked || isValidating}
        onClick={() => void mutate().catch(() => undefined)}>Обновить расчёты</Button>}
      {payments.map(target => (
        <Button type="button" size="sm" variant="outline" key={target.routePrefix} onClick={target.open}
          disabled={locked || dirty}>{target.label}</Button>
      ))}
      {check && has("processing:vehicle_handover:deliver") && !issued && (
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button type="button" size="sm" disabled={locked || dirty || isValidating || !!error || data?.debt !== "0"}>Выдать автомобиль</Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Подтвердить выдачу по наряду № {String(saved.number)}?</AlertDialogTitle>
              <AlertDialogDescription>Подтвердите передачу автомобиля клиенту. После выдачи вернуть этот наряд в работу нельзя.</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Отмена</AlertDialogCancel>
              <AlertDialogAction disabled={locked || dirty || isValidating || !!error || data?.debt !== "0"} onClick={() => void deliver()}>Подтвердить выдачу</AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
      {dirty && <span className="text-muted-foreground">Запишите изменения перед расчётом и выдачей.</span>}
    </div>
  )
}
