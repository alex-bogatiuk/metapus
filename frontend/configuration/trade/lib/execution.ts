import { useEffect, useRef, useState } from "react"
import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"
import type { CalendarResource, CalendarEvent } from "@/lib/resource-calendar"
import { windowSchema, previewAvailability, isoToLocalInput } from "./resource-schedule"

export const executionKey = "work_execution"
const pay = z.object({
  currency: z.string(), basis: z.string(), amount: z.string(),
  percentBp: z.number(), targetMinutes: z.number(),
})
const state = z.enum(["ready", "working", "paused", "idle", "finished"])
const mark = z.object({ revision: z.number(), at: z.string(), state })
const task = z.object({
  workCode: z.number(), item: z.string(), performerId: z.string(), performer: z.string(),
  crew: z.boolean(), share: z.string(), norm: z.string(), revision: z.number(), state,
  totals: z.object({ workMs: z.number(), idleMs: z.number(), pauseMs: z.number() }),
  marks: z.array(mark), settlement: pay.optional(),
  history: z.array(z.object({
    revision: z.number(), actor: z.string(), recorded: z.string(), action: z.string(),
    reason: z.string(), target: z.number(), at: z.string(), terms: pay.optional(),
  })),
})
export const deskSchema = z.object({
  number: z.string(), status: z.string(), version: z.number(), asOf: z.string(),
  tasks: z.array(task),
  plan: z.array(z.object({ employee: z.string(), employeeId: z.string(), resourceIds: z.array(z.string()), durationMs: z.number(), windows: z.array(windowSchema) })),
})
export type Task = z.infer<typeof task>
type Desk = z.infer<typeof deskSchema>
type Command = "adjust" | "clock" | "agree"
export type Edit = { task: Task, action: string, mark?: z.infer<typeof mark> }

export function duration(ms: number) {
  const seconds = Math.floor(ms / 1000)
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(n => String(n).padStart(2, "0")).join(":")
}

export function useExecution(finance: boolean) {
  const [calendar, setCalendar] = useState<Awaited<ReturnType<typeof compareDay>>>()
  const [desk, setDesk] = useState<Desk>()
  const [edit, setEdit] = useState<Edit>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [elapsed, setElapsed] = useState(0)
  const pending = useRef(false)
  useEffect(() => {
    if (!desk?.tasks.some(t => t.state !== "finished" && t.state !== "ready")) return
    const start = performance.now()
    const timer = setInterval(() => setElapsed(performance.now() - start), 1000)
    return () => clearInterval(timer)
  }, [desk])

  async function load(number: string, mutation?: { command: Command, params: JsonObject }) {
    if (!number || pending.current) return
    pending.current = true
    setBusy(true)
    setError("")
    setCalendar(undefined)
    let saved = false
    try {
      if (mutation) {
        await processingsApi.run(executionKey, mutation.command, mutation.params)
        saved = true
        setEdit(undefined)
      }
      const result = await processingsApi.preview(executionKey, finance ? "settlement" : "tasks", { number })
      setDesk(deskSchema.parse(result.data))
      setElapsed(0)
    } catch (e) {
      if (!mutation || saved) setDesk(undefined)
      const message = e instanceof Error && !(e instanceof z.ZodError) ? e.message : "Не удалось получить задания"
      setError((saved ? "Изменение записано. Обновите задания. " : "") + message)
    } finally {
      pending.current = false
      setBusy(false)
    }
  }

  function send(t: Task, action: string, fields: JsonObject = {}) {
    if (!desk) return
    const command = action === "agree" ? "agree" : ["void", "restart", "correct"].includes(action) ? "adjust" : "clock"
    return load(desk.number, { command, params: {
      number: desk.number, version: desk.version, revision: t.revision, workCode: t.workCode,
      performerId: t.performerId, crew: t.crew, action, ...fields,
    } })
  }
  async function compare(date?: string) {
    if (!desk || pending.current) return
    pending.current = true
    setBusy(true)
    setError("")
    try {
      setCalendar(await compareDay(desk, date))
    } catch {
      setCalendar(undefined)
      setError("Не удалось получить смены. Обновите задания и проверьте доступ к расписанию.")
    } finally {
      pending.current = false
      setBusy(false)
    }
  }
  return { calendar, compare, desk, edit, setEdit, busy, error, load, send, elapsed }
}

// Only users with the scheduling permission request shifts. The clock
// remains a separate read-only layer and never changes the booking.
async function compareDay(desk: Desk, selected?: string) {
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const date = selected || isoToLocalInput(desk.plan[0].windows[0].startsAt, timeZone).slice(0, 10)
  const data = await previewAvailability({
    date, days: 1, timeZone, resourceIds: desk.plan.flatMap(p => p.resourceIds),
    kind: "employee", minDurationMinutes: 0, qualificationId: "",
  })
  const events: CalendarEvent[] = []
  const resources: CalendarResource[] = []
  for (const p of desk.plan) {
    const workingWindows = data.resources.filter(r => p.resourceIds.includes(r.id)).flatMap(r => r.workingWindows)
    const resourceId = p.employeeId
    resources.push({ id: resourceId, name: p.employee, workingWindows, capacity: 1 })
    for (const w of p.windows) {
      events.push({ ...w, resourceId, id: resourceId + w.startsAt, title: "Бронь", tone: "blue" })
    }
    for (const t of desk.tasks.filter(t => !t.crew && t.performerId === resourceId)) {
      t.marks.forEach((m, i) => {
        if (m.state === "finished") return
        const title = m.state === "working" ? "Работа" : m.state === "idle" ? "Простой" : "Пауза"
        events.push({
          id: [resourceId, t.workCode, m.revision].join("-"), resourceId, title, subtitle: t.item,
          startsAt: m.at, endsAt: t.marks[i + 1]?.at ?? desk.asOf,
          tone: m.state === "working" ? "emerald" : m.state === "idle" ? "amber" : "slate",
        })
      })
    }
  }
  return { date, props: { from: data.from, to: data.to, timeZone, resources,
    events: events.filter(e => Date.parse(e.endsAt) > Date.parse(data.from) && Date.parse(e.startsAt) < Date.parse(data.to)),
  } }
}
