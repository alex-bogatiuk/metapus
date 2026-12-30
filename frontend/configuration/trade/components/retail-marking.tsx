"use client"

import { useEffect, useRef, useState } from "react"
import { usePermissions } from "@/hooks/use-permissions"
import { apiFetch, idempotencyHeaders } from "@/lib/api/core"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldLabel } from "@/components/ui/field"
import type { EquipmentAccepted, EquipmentDeviceList, EquipmentJob, EquipmentProbeRequest, EquipmentWorkplaceList } from "@/types/generated/http-contracts"
import type { ItemResponse } from "../types/generated/http-contracts"
import { scaledQuantity, validMatrix } from "../lib/marking"
import { MatrixInput } from "./marking-trace"

type Line = { itemId: string; quantity: string }
const blocked = "Продажа заблокирована. Для чека требуется подтверждённая проверка на кассе"

// An explicit bench diagnostic, never a fiscal permission. The parent
// remounts this component on a change of shift, cart revision or payments.
export function RetailMarking({ disabled, organization, lines }: { disabled: boolean; organization?: string; lines: Line[] }) {
  const { has } = usePermissions()
  const [bench, setBench] = useState(false)
  const [message, setMessage] = useState("")
  const latest = useRef<AbortController | null>(null)
  useEffect(() => () => latest.current?.abort(), [])
  const canProbe = has("equipment:diagnose")
  async function check(code: string) {
    latest.current?.abort()
    if (!validMatrix(code)) return setMessage("Проверьте GTIN и разделители GS в коде Data Matrix")
    if (!canProbe || !bench || !organization) return setMessage(blocked)
    const cart = lines.filter(line => line.itemId)
    if (cart.length !== 1) return setMessage("Для диагностики оставьте в чеке одну позицию")
    const quantityScaled = scaledQuantity(cart[0].quantity)
    if (!quantityScaled) return setMessage("Укажите положительное количество с точностью до 4 знаков")
    const controller = new AbortController()
    latest.current = controller
    const signal = controller.signal
    const timeout = setTimeout(() => {
      controller.abort()
      setMessage("Нет ответа эмулятора. " + blocked)
    }, 15000)
    setMessage("Ожидаем ответ эмулятора…")
    try {
      const item = await apiFetch<ItemResponse>(`/catalog/items/${cart[0].itemId}`, { signal })
      if (item.gtin !== code.slice(2, 16) || !item.markingGroup) return setMessage("GTIN не совпадает с позицией чека")
      const places = (await apiFetch<EquipmentWorkplaceList>("/equipment/workplaces", { signal }))
        .filter(p => p.organizationId === organization && p.enabled && p.online && p.agentId)
      if (places.length !== 1) return setMessage("Для диагностики нужно одно доступное рабочее место организации. " + blocked)
      const place = places[0]
      const devices = (await apiFetch<EquipmentDeviceList>(`/equipment/workplaces/${place.id}/devices`, { signal }))
        .filter(d => d.state === "active" && d.adapter === "emulator.register@1" && d.capabilities.includes("marking.check@1"))
      if (devices.length !== 1) return setMessage("Нет однозначной привязки эмулятора. " + blocked)
      const device = devices[0]
      const request: EquipmentProbeRequest = {
        workplaceId: place.id, bindingVersion: place.version, settingsVersion: device.version,
        marking: { checkout: crypto.randomUUID(), revision: crypto.randomUUID(), code, quantityScaled, unit: item.okeiCode },
      }
      const accepted = await apiFetch<EquipmentAccepted>(`/equipment/devices/${device.id}/check`, {
        method: "POST", body: JSON.stringify(request), headers: idempotencyHeaders(), signal,
      })
      while (!signal.aborted) {
        const job = await apiFetch<EquipmentJob>(`/equipment/jobs/${accepted.jobId}`, { signal })
        if (signal.aborted || job.id !== accepted.jobId || job.workplaceId !== place.id || job.operation !== "marking.check") break
        if (!["queued", "claimed", "running"].includes(job.status)) {
          const m = job.marking
          if (!m || job.resultCode !== "marking_checked" || job.status !== "succeeded") break
          const mode = m.source === "emulator.local" ? "локальный модуль" : "онлайн"
          const result = m.decision === "allow" ? "тестовое разрешение" : "отказ"
          return setMessage(`Эмулятор, ${mode} · ${result} · ${new Date(m.checkedAt).toLocaleTimeString("ru-RU")} · ${m.reference}. ${blocked}`)
        }
        await new Promise(resolve => setTimeout(resolve, 600))
      }
      if (!signal.aborted) setMessage("Нет подтверждения эмулятора. " + blocked)
    } catch {
      if (!signal.aborted) setMessage("Диагностика недоступна. " + blocked)
    } finally {
      clearTimeout(timeout)
    }
  }
  return <div className="flex flex-col gap-2">
    <MatrixInput disabled={disabled} submit={check} />
    {canProbe && <Field orientation="horizontal">
      <Checkbox id="bench-only" checked={bench} disabled={disabled} onCheckedChange={v => {
        latest.current?.abort()
        setMessage("")
        setBench(v === true)
      }} />
      <FieldLabel htmlFor="bench-only">Отправить тестовый код эмулятору без формирования чека</FieldLabel>
    </Field>}
    {message && <p role="status" className="text-sm text-destructive">{message}</p>}
  </div>
}
