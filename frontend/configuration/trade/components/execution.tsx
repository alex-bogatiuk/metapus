"use client"

import { useSearchParams } from "next/navigation"
import { Clock, Play, Pause, Check, TimerOff } from "lucide-react"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ResourceCalendar } from "@/components/shared/resource-calendar"
import { usePermissions } from "@/hooks/use-permissions"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogFooter } from "@/components/ui/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Field, FieldLabel, FieldGroup } from "@/components/ui/field"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import type { JsonObject } from "@/lib/json-value"
import { duration, useExecution, executionKey, type Edit } from "../lib/execution"

const states = { ready: "К выполнению", working: "В работе", idle: "Простой", paused: "Пауза", finished: "Завершено" }
const actions: Record<string, string> = {
  start: "Начало", resume: "Возобновление", finish: "Завершение", pause: "Пауза",
  idle: "Простой", agree: "Условия начисления", correct: "Исправление времени",
  void: "Отмена всех отметок", restart: "Дополнительная работа",
}
const stages: Record<string, string> = { draft: "Заявка", in_progress: "В работе", completed: "Выполнен", closed: "Закрыт", cancelled: "Отменён" }
const stamp = (value: string) => new Date(value).toLocaleString("ru-RU")
const quantity = (value: string) => value.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "").replace(".", ",")
const hours = (value: string) => quantity(value) + " ч"

function editFields(edit: Edit, data: FormData) {
  const fields: JsonObject = { reason: String(data.get("reason")).trim() }
  if (edit.mark) {
    fields.target = edit.mark.revision
    fields.at = new Date(String(data.get("at")) + "Z").toISOString()
  }
  if (edit.action === "agree") {
    const [whole, fraction = ""] = String(data.get("percent")).split(/[.,]/)
    fields.percentBp = Number(whole + fraction.padEnd(2, "0"))
    fields.targetMinutes = Number(data.get("minutes"))
  }
  return fields
}

export function ExecutionForm({ values, onChange, disabled }: ProcessingFormProps) {
  const { has, loading } = usePermissions()
  const can = (command: string) => has("processing:" + executionKey + ":" + command)
  const { calendar, compare, desk, edit, setEdit, send, load, busy, elapsed, error } = useExecution(can("settlement"))
  const query = useSearchParams()
  const number = typeof values.number === "string" ? values.number : query.get("number") ?? ""
  const blocked = disabled || busy || loading
  const working = desk?.status === "in_progress"
  const problem = error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>

  return <section className="flex min-w-0 flex-col gap-4">
    <ProcessingToolbar><form className="flex flex-wrap items-end gap-3" onSubmit={event => {
      event.preventDefault()
      void load(number.trim())
    }}>
      <ToolbarField label="Номер заказ-наряда" htmlFor="execution-number" className="w-64">
        <Input id="execution-number" autoComplete="off" disabled={blocked} value={number}
          onChange={event => onChange({ number: event.target.value })} />
      </ToolbarField>
      <Button disabled={blocked || !number.trim()}>{busy ? "Подождите…" : desk?.number === number.trim() ? "Обновить задания" : "Открыть задания"}</Button>
    </form></ProcessingToolbar>
    {!edit && problem}
    {desk && desk.number === number.trim() && <>
      <div className="flex flex-wrap items-center gap-2" aria-live="polite">
        <h2 className="font-semibold">Наряд № {desk.number}</h2>
        <Badge variant="outline">{stages[desk.status]}</Badge>
        <span className="text-sm text-muted-foreground">На {stamp(desk.asOf)} · {Intl.DateTimeFormat().resolvedOptions().timeZone}</span>
      </div>
      <section className="flex flex-col gap-1 border-l-2 border-primary pl-3 text-sm">
        <h3 className="font-medium">План по наряду</h3>
        {!desk.plan.length && <span className="text-muted-foreground">Нет доступных броней назначенных сотрудников</span>}
        {desk.plan.map((p, index) => <div key={index} className="flex flex-wrap gap-x-3 tabular-nums">
          <span>{p.employee} · {duration(p.durationMs)}</span>
          {p.windows.map(w => <span className="text-muted-foreground" key={w.startsAt}>{stamp(w.startsAt)} — {stamp(w.endsAt)}</span>)}
        </div>)}
      </section>
      {desk.plan.length > 0 && has("processing:resource_schedule:run") && <div className="flex flex-wrap items-center gap-2">
        <Button type="button" disabled={blocked} variant="outline" onClick={() => compare(calendar?.date)}>Сверить со сменами</Button>
        {calendar && <Input className="w-44" aria-label="День сверки" type="date" disabled={blocked} value={calendar.date}
          onChange={e => { if (e.target.value) void compare(e.target.value) }} />}
      </div>}
      {calendar && <ResourceCalendar {...calendar.props} readOnly storageKey="trade.execution.day" />}
      {!desk.tasks.length && <Empty><EmptyHeader><EmptyTitle>Заданий пока нет</EmptyTitle>
        <EmptyDescription>В наряде нужно назначить исполнителей работ.</EmptyDescription></EmptyHeader></Empty>}
      {desk.tasks.map(t => {
        const active = t.state === "working"
        const stopped = t.state === "paused" || t.state === "idle"
        const pay = can("settlement") && t.settlement
        return <article key={[t.workCode, t.crew, t.performerId].join("-")} className="flex min-w-0 flex-col gap-3 rounded-lg border bg-card p-3 text-sm">
          <header className="flex flex-wrap items-center gap-2">
            <h3 className="font-semibold">{t.workCode} · {t.item}</h3>
            <Badge variant={active ? "default" : "secondary"}>{states[t.state]}</Badge>
            <span>{t.crew ? "Бригада " : ""}{t.performer} · {quantity(t.share)} %</span>
          </header>
          <dl className="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-4">
            <div><dt className="text-muted-foreground">Норма по доле</dt><dd>{hours(t.norm)}</dd></div>
            <div><dt className="text-muted-foreground">Факт работы</dt><dd className="font-semibold">{duration(t.totals.workMs + (active ? elapsed : 0))}</dd></div>
            <div><dt className="text-muted-foreground">Простой</dt><dd>{duration(t.totals.idleMs + (t.state === "idle" ? elapsed : 0))}</dd></div>
            <div><dt className="text-muted-foreground">Пауза</dt><dd>{duration(t.totals.pauseMs + (t.state === "paused" ? elapsed : 0))}</dd></div>
          </dl>
          {pay && <div className="flex flex-wrap items-center gap-3 tabular-nums">
            <span>Выработка {pay.basis} {pay.currency}</span>
            {pay.percentBp > 0 ? <strong>Начислено {pay.amount} {pay.currency} · {pay.percentBp / 100} % за {pay.targetMinutes} мин</strong> : <span>Условия не согласованы</span>}
            {can("agree") && <Button disabled={blocked} variant="outline" onClick={() => setEdit({ task: t, action: "agree" })}>Согласовать условия</Button>}
          </div>}
          {working && <div className="flex flex-wrap gap-2">
            {can("clock") && <>
              {t.state === "ready" && <Button disabled={blocked} onClick={() => send(t, "start")}><Play />Начать работу</Button>}
              {active && <>
                <Button disabled={blocked} variant="outline" onClick={() => send(t, "pause")}><Pause />Пауза</Button>
                <Button disabled={blocked} variant="outline" onClick={() => setEdit({ task: t, action: "idle" })}><TimerOff />Отметить простой</Button>
              </>}
              {stopped && <Button disabled={blocked} onClick={() => send(t, "resume")}><Play />Продолжить</Button>}
              {(active || stopped) && <Button variant={active ? "default" : "outline"} disabled={blocked} onClick={() => send(t, "finish")}><Check />Завершить</Button>}
            </>}
            {can("adjust") && t.state === "finished" && <Button disabled={blocked} variant="outline" onClick={() => setEdit({ task: t, action: "restart" })}>Начать дополнительную работу</Button>}
          </div>}
          {t.history.length > 0 && <details>
            <summary className="cursor-pointer text-muted-foreground">Отметки и история изменений</summary>
            {can("adjust") && t.marks.length > 0 && <div className="my-2 flex flex-wrap gap-2">
              {t.marks.map(mark => <Button key={mark.revision} variant="outline" size="sm" disabled={blocked}
                onClick={() => setEdit({ task: t, action: "correct", mark })}><Clock />Исправить № {mark.revision} · {stamp(mark.at)}</Button>)}
              <Button variant="destructive" size="sm" disabled={blocked} onClick={() => setEdit({ task: t, action: "void" })}>Отменить все отметки</Button>
            </div>}
            <Table>
              <TableHeader><TableRow><TableHead>№</TableHead><TableHead>Действие</TableHead><TableHead>Время</TableHead><TableHead>Основание</TableHead><TableHead>Записал</TableHead></TableRow></TableHeader>
              <TableBody>{t.history.map(h => <TableRow key={h.revision}>
                <TableCell>{h.revision}</TableCell><TableCell>{actions[h.action]} {h.target > 0 && "№ " + h.target}</TableCell>
                <TableCell className="tabular-nums">{stamp(h.at)}</TableCell>
                <TableCell className="whitespace-normal">{h.reason}{can("settlement") && h.terms && <div>{h.terms.basis} × {h.terms.percentBp / 100} % · цель {h.terms.targetMinutes} мин · {h.terms.amount} {h.terms.currency}</div>}</TableCell>
                <TableCell>{stamp(h.recorded)}<br />{h.actor}</TableCell>
              </TableRow>)}</TableBody>
            </Table>
          </details>}
        </article>
      })}
    </>}
    {edit && <Dialog open onOpenChange={open => { if (!open && !busy) setEdit(undefined) }}>
      <DialogContent>
        <DialogHeader><DialogTitle>{actions[edit.action]}</DialogTitle>
          <DialogDescription>{edit.task.item} · {edit.task.performer}</DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-4" onSubmit={event => {
          event.preventDefault()
          void send(edit.task, edit.action, editFields(edit, new FormData(event.currentTarget)))
        }}>
          <FieldGroup>
            {edit.mark && <Field><FieldLabel htmlFor="correct-at">Время отметки № {edit.mark.revision} (UTC)</FieldLabel>
              <Input id="correct-at" name="at" type="datetime-local" step="0.001" required defaultValue={new Date(edit.mark.at).toISOString().slice(0, -1)} /></Field>}
            {edit.action === "void" && <p>Время задания и его начисление будут обнулены. История сохранится.</p>}
            {edit.action === "agree" && <>
              <p>Сумма равна проценту от выработки по доле. До цели сумма пропорциональна времени работы. После достижения цели она не растёт. Простой и пауза исключены.</p>
              <Field><FieldLabel htmlFor="percent">Процент от выработки</FieldLabel>
                <Input id="percent" name="percent" inputMode="decimal" pattern="[0-9]{1,3}([.,][0-9]{1,2})?" required /></Field>
              <Field><FieldLabel htmlFor="minutes">Цель, минут работы</FieldLabel>
                <Input id="minutes" name="minutes" type="number" min={1} max={525600} required /></Field>
            </>}
            <Field><FieldLabel htmlFor="reason">{edit.action === "agree" ? "Основание согласования" : "Причина"}</FieldLabel>
              <Input id="reason" name="reason" required maxLength={300} pattern=".*\S.*" /></Field>
          </FieldGroup>
          {problem}
          <DialogFooter><Button type="button" disabled={busy} variant="outline" onClick={() => setEdit(undefined)}>Назад</Button>
            <Button disabled={blocked} variant={edit.action === "void" ? "destructive" : "default"}>{edit.action === "agree" ? "Зафиксировать условия" : "Подтвердить"}</Button></DialogFooter>
        </form>
      </DialogContent>
    </Dialog>}
  </section>
}
