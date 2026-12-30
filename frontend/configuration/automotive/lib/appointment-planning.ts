import { useState } from "react"
import useSWR from "swr"
import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import { getSessionGeneration } from "@/lib/auth-scope"
import { jsonObjectSnapshot, type JsonObject } from "@/lib/json-value"
import { SERVICE_APPOINTMENTS_KEY, isoToLocalInput, localInputToIso, visitResultSchema, type ServiceVisit, type ServiceVisitResult } from "./service-appointments"

const proposals = z.object({
  normMinutes: z.number(),
  durationMinutes: z.number(),
  options: z.array(z.object({
    key: z.string(),
    intervals: z.array(z.object({
      startsAt: z.string(),
      endsAt: z.string(),
      team: z.array(z.object({
        resourceId: z.string(), qualificationId: z.string(), name: z.string(),
        kind: z.enum(["workplace", "employee", "equipment"]), employeeId: z.string().optional(),
      })),
    })).nonempty(),
  })),
})

export interface PlannerProps {
  source: JsonObject
  timeZone: string
  startsLocal: string
  minutes: number
  visit?: ServiceVisit
  busy: boolean
  setBusy: (busy: boolean) => void
  onSaved: (result: ServiceVisitResult) => void
}

export function usePlanner({ source, timeZone, startsLocal, minutes, visit, setBusy, onSaved }: PlannerProps) {
  const [form, set] = useState({
    startsLocal, durationMinutes: minutes, specializationId: visit?.specializationId || "",
    organizationId: String(source.organizationId || ""), days: 7, mechanics: visit?.mechanics || 1,
    equipment: visit?.equipment || 0, equipmentSkillId: visit?.equipmentSkillId || "", split: false,
  })
  const [result, setResult] = useState<{ query: string, data: z.infer<typeof proposals> }>()
  const [error, setError] = useState("")
  const startsAt = localInputToIso(form.startsLocal, timeZone)
  const params = jsonObjectSnapshot({
    ...source, startsAt, timeZone, days: form.days, durationMinutes: form.durationMinutes,
    organizationId: form.organizationId || undefined, specializationId: form.specializationId || undefined,
    mechanics: form.mechanics, equipment: form.equipment, split: form.split,
    equipmentSkillId: form.equipment && form.equipmentSkillId || undefined,
  })
  const query = JSON.stringify(params)
  async function send(proposal?: string) {
    if (!startsAt || isoToLocalInput(startsAt, timeZone) !== form.startsLocal) {
      setError("Проверьте начало поиска в выбранном часовом поясе")
      return
    }
    if (![form.days, form.durationMinutes, form.mechanics, form.equipment].every(Number.isInteger) ||
        form.days < 1 || form.days > 30 || form.durationMinutes < 1 || form.durationMinutes > 43200 ||
        form.mechanics < 1 || form.mechanics > 10 || form.equipment < 0 || form.equipment > 10) {
      setError("Укажите целое число дней от 1 до 30, минут от 1 до 43 200, механиков от 1 до 10 и оборудования от 0 до 10.")
      return
    }
    setBusy(true)
    setError("")
    setResult(undefined)
    try {
      if (proposal) {
        const response = await processingsApi.run(SERVICE_APPOINTMENTS_KEY, "confirm", { ...params, proposal })
        onSaved(visitResultSchema.parse(response.result?.data))
      } else {
        const response = await processingsApi.preview(SERVICE_APPOINTMENTS_KEY, "suggest", params)
        setResult({ query, data: proposals.parse(response.data) })
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Не удалось проверить доступность. Повторите подбор.")
    } finally {
      setBusy(false)
    }
  }
  return { form, set, startsAt, send, error, data: result?.query === query ? result.data : undefined }
}

const card = z.object({
  asOf: z.string(), status: z.string(), tracking: z.boolean(),
  works: z.array(z.object({
    code: z.number(), work: z.string(), performer: z.string().optional(), share: z.string().optional(),
    state: z.enum(["ready", "working", "idle", "paused", "finished"]).optional(),
    since: z.string().optional(), reason: z.string().optional(),
    totals: z.object({ workMs: z.number(), idleMs: z.number(), pauseMs: z.number() }),
  })).nullable(),
  supply: z.object({
    active: z.boolean(), workshop: z.boolean(), reason: z.string().optional(),
    lines: z.array(z.object({
      code: z.number(), work: z.number().optional(), item: z.string(), required: z.number(),
      inWorkshop: z.number(), reserved: z.number(), free: z.number(), coming: z.number(),
      available: z.number(), lacking: z.number(), label: z.string(),
      unordered: z.number(), unplaced: z.number(), state: z.string(),
    })).nullable(),
  }).optional(),
})

export type WorkshopCardTarget =
  | { bookingId: string; version: number; workOrderId?: string }
  | { bookingId?: undefined; workOrderId: string; version: number }

export function useWorkshopCard(target: WorkshopCardTarget) {
  const key = target.bookingId
    ? target.workOrderId
      ? ["workshop", getSessionGeneration(), "booking", target.bookingId, target.version]
      : null
    : target.workOrderId
      ? ["workshop", getSessionGeneration(), "order", target.workOrderId, target.version]
      : null
  return useSWR(key, async () => {
    const params: JsonObject = target.bookingId
      ? { bookingId: target.bookingId, version: target.version }
      : { workOrderId: target.workOrderId ?? "", version: target.version }
    const response = await processingsApi.preview(SERVICE_APPOINTMENTS_KEY, "monitor", params)
    return card.parse(response.data)
  }, { shouldRetryOnError: false, refreshInterval: 30000, dedupingInterval: 0 })
}
