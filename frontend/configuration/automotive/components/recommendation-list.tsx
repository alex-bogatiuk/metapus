"use client"

import Link from "next/link"
import { useId, useState, type ReactNode } from "react"
import useSWR from "swr"
import { toast } from "sonner"
import { LoadError } from "@/components/shared/load-error"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { showApiError } from "@/components/shared/show-api-error"
import { Badge, type BadgeProps } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { DatePicker } from "@/components/ui/date-picker"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { assertCurrentSession, getSessionGeneration } from "@/lib/auth-scope"
import { calendarDay, parseWireDate } from "@/lib/calendar-date"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { printPage } from "@/lib/print-page"
import {
  recommendationParams, RECOMMENDATIONS_KEY, recommendationText, useRecommendationHistory, useRecommendations,
  type Recommendation, type RecommendationLink,
} from "../lib/recommendations"
import { SERVICE_REMINDERS_KEY, setRecommendationRemindDate } from "../lib/service-reminders"

/** The colour repeats the words of the state, it never replaces them. */
const tones: Record<Recommendation["state"], BadgeProps["variant"]> = {
  actual: "warning", offered: "info", agreed: "info", done: "success", declined: "secondary",
}
const ANY = "__any"
const day = (value: string) => parseWireDate(value)?.toLocaleDateString("ru-RU") ?? value
const amount = (value: number) => value.toLocaleString("ru-RU", { maximumFractionDigits: 4 })

function Go({ to }: { to: RecommendationLink }) {
  return to.url ? <Link className="underline underline-offset-4" href={to.url}>{to.label}</Link> : <>{to.label}</>
}

/** The filter of the list. Its choices come from the server with their names. */
function Filters({ filter, onChange }: { filter: JsonObject; onChange: (filter: JsonObject) => void }) {
  const scope = useId()
  const { data: meta } = useSWR([getSessionGeneration(), "processing", RECOMMENDATIONS_KEY], () => processingsApi.metadata(RECOMMENDATIONS_KEY))
  const set = (name: string, value: JsonValue) => onChange({ ...filter, [name]: value })
  const choice = (name: string, any?: string) => {
    const field = meta?.fields.find(item => item.name === name)
    if (!field?.enumValues) return null
    return (
      <ToolbarField label={field.label ?? name} htmlFor={scope + name} className="w-40">
        <Select value={String(filter[name] || ANY)} onValueChange={value => set(name, value === ANY ? null : value)}>
          <SelectTrigger id={scope + name} className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>
            {any && <SelectItem value={ANY}>{any}</SelectItem>}
            {field.enumValues.map(item => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}
          </SelectContent>
        </Select>
      </ToolbarField>
    )
  }
  const date = (name: string, label: string) => (
    <ToolbarField label={label} htmlFor={scope + name} className="w-36">
      <DatePicker id={scope + name} value={typeof filter[name] === "string" ? parseWireDate(filter[name]) : undefined}
        onChange={value => { const next = value ? calendarDay(value) : null; if (next !== (filter[name] ?? null)) set(name, next) }} />
    </ToolbarField>
  )
  return <>
    {choice("state")}
    {choice("source", "Все источники")}
    {date("from", "С даты")}
    {date("to", "По дату")}
    <div className="flex h-9 items-center gap-2">
      <Checkbox id={scope + "urgent"} checked={filter.urgent === true} onCheckedChange={value => set("urgent", value === true)} />
      <Label htmlFor={scope + "urgent"}>Только срочные</Label>
    </div>
  </>
}

export interface RecommendationPick {
  chosen: ReadonlyMap<string, Recommendation>
  /** In the draft already. */
  taken: ReadonlySet<string>
  toggle: (row: Recommendation) => void
}

/**
 * The recommendations of a car, of the car of a request or, with neither in the
 * context, of all the cars. The server tells the states and what the user may
 * see; the list shows them, their history and takes a refusal of the client.
 */
export function RecommendationList({ context, filter, onFilter, revision, pick, lead }: {
  context: JsonObject
  filter: JsonObject
  onFilter: (filter: JsonObject) => void
  revision?: JsonValue
  pick?: RecommendationPick
  /** What the page of the processing puts before the filter. */
  lead?: ReactNode
}) {
  const { has } = usePermissions()
  const params = { ...filter, ...context }
  const { data, error, isValidating, mutate } = useRecommendations(params, revision)
  const [declining, setDeclining] = useState<Recommendation>()
  const [reminding, setReminding] = useState<Recommendation>()
  const [reading, setReading] = useState<Recommendation>()
  const [busy, setBusy] = useState(false)
  const can = (command: string) => has(`processing:${RECOMMENDATIONS_KEY}:${command}`)
  const canSetRemind = has(`processing:${SERVICE_REMINDERS_KEY}:set_recommendation_remind`)
  const canOpenReminders = has(`processing:${SERVICE_REMINDERS_KEY}:run`)
  const cars = !context.vehicleId && !context.requestId

  async function act(work: () => Promise<void>, fallback: string) {
    setBusy(true)
    try {
      await work()
    } catch (reason) {
      showApiError(reason instanceof Error ? reason : null, fallback)
    } finally {
      setBusy(false)
    }
  }
  const print = () => act(async () => {
    const generation = getSessionGeneration()
    const { page } = await processingsApi.preview(RECOMMENDATIONS_KEY, "print", recommendationParams(params))
    assertCurrentSession(generation)
    if (page) printPage(page)
  }, "Не удалось напечатать рекомендации")
  const decide = (command: string, values: JsonObject) => act(async () => {
    const { result } = await processingsApi.run(RECOMMENDATIONS_KEY, command, values)
    setDeclining(undefined)
    if (result?.message) toast.success(result.message)
    await mutate()
  }, "Не удалось изменить рекомендацию")

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <ProcessingToolbar actions={
        <Button type="button" size="sm" variant="outline" disabled={busy || !data?.rows.length} onClick={() => void print()}>Печать</Button>
      }>
        {lead}
        <Filters filter={filter} onChange={onFilter} />
      </ProcessingToolbar>
      {error ? <LoadError message={error instanceof Error && error.message || "Не удалось загрузить рекомендации."} retry={async () => { await mutate() }} />
        : !data ? <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
        : !data.carKnown ? <p className="text-sm text-muted-foreground">Укажите в заявке автомобиль или полный VIN и запишите её, чтобы увидеть рекомендации.</p>
        : !data.rows.length ? <p role="status" className="text-sm text-muted-foreground">По этому отбору рекомендаций нет</p>
        : <div className="overflow-x-auto" aria-busy={isValidating}>
          <Table>
            <TableHeader><TableRow>
              {pick && <TableHead><span className="sr-only">Взять</span></TableHead>}
              <TableHead>Рекомендация</TableHead>
              {cars && <TableHead>Автомобиль</TableHead>}
              <TableHead className="text-right">Количество</TableHead><TableHead>Состояние</TableHead><TableHead>Источник</TableHead>
              <TableHead><span className="sr-only">Действия</span></TableHead>
            </TableRow></TableHeader>
            <TableBody>{data.rows.map(row => {
              const text = recommendationText(row)
              const inDraft = pick?.taken.has(row.id)
              return (
                <TableRow key={row.id}>
                  {pick && <TableCell>
                    {inDraft ? <span className="text-xs text-muted-foreground">В заявке</span>
                      : <Checkbox aria-label={"Взять: " + text} disabled={!row.offerable && !row.taken}
                        checked={pick.chosen.has(row.id)} onCheckedChange={() => pick.toggle(row)} />}
                  </TableCell>}
                  <TableCell className="min-w-52">
                    {row.urgent && <Badge variant="destructive" className="mr-1.5">Срочно</Badge>}{text}
                  </TableCell>
                  {cars && <TableCell>{row.vehicle ? <Go to={row.vehicle} /> : "—"}</TableCell>}
                  <TableCell className="text-right tabular-nums">
                    {row.quantity > 0 ? amount(row.quantity) : "—"}
                    {row.done > 0 && row.state !== "done" && <div className="whitespace-nowrap text-xs text-muted-foreground">выполнено {amount(row.done)}</div>}
                  </TableCell>
                  <TableCell className="min-w-40">
                    <Badge variant={tones[row.state]}>{row.stateLabel}</Badge>
                    {row.remindOn && row.state === "actual" && (
                      <div className="mt-1 text-xs text-muted-foreground">Напомнить: {day(row.remindOn)}</div>
                    )}
                    {row.document && <div className="mt-1 text-xs"><Go to={row.document} /></div>}
                    {(row.refusalReason || row.comment) && <div className="mt-1 text-xs text-muted-foreground">{[row.refusalReason, row.comment].filter(Boolean).join(" · ")}</div>}
                  </TableCell>
                  <TableCell className="min-w-40"><Go to={row.source} /></TableCell>
                  <TableCell>
                    <div className="flex flex-wrap justify-end gap-1">
                      <Button type="button" size="sm" variant="ghost" aria-label={"История: " + text} onClick={() => setReading(row)}>История</Button>
                      {row.state === "actual" && canSetRemind && (
                        <Button type="button" size="sm" variant="ghost" disabled={busy}
                          aria-label={"Напомнить: " + text} onClick={() => setReminding(row)}>
                          {row.remindOn ? "Дата напоминания" : "Напомнить"}
                        </Button>
                      )}
                      {canOpenReminders && (
                        <Button asChild size="sm" variant="ghost">
                          <Link href={`/processings/${SERVICE_REMINDERS_KEY}?recommendationId=${row.id}`}>Напоминания</Link>
                        </Button>
                      )}
                      {row.state === "actual" && can("decline") && <Button type="button" size="sm" variant="ghost" disabled={busy}
                        aria-label={"Отказ клиента: " + text} onClick={() => setDeclining(row)}>Отказ клиента</Button>}
                      {row.state === "declined" && can("restore") && <Button type="button" size="sm" variant="ghost" disabled={busy}
                        aria-label={"Вернуть в актуальные: " + text} onClick={() => void decide("restore", { recommendationId: row.id })}>Вернуть в актуальные</Button>}
                    </div>
                  </TableCell>
                </TableRow>
              )
            })}</TableBody>
          </Table>
        </div>}
      {data?.more && <p role="status" className="text-sm text-muted-foreground">Показаны не все рекомендации. Уточните отбор.</p>}
      {declining && <Refusal row={declining} busy={busy} onClose={() => setDeclining(undefined)}
        onSubmit={values => void decide("decline", { recommendationId: declining.id, ...values })} />}
      {reminding && (
        <RemindDateDialog
          row={reminding}
          busy={busy}
          onClose={() => setReminding(undefined)}
          onSubmit={(remindOn, note) =>
            void act(async () => {
              await setRecommendationRemindDate(reminding.id, remindOn, note)
              setReminding(undefined)
              toast.success(remindOn ? "Дата напоминания сохранена" : "Явная дата напоминания сброшена")
              await mutate()
            }, "Не удалось сохранить дату напоминания")
          }
        />
      )}
      {reading && <History row={reading} onClose={() => setReading(undefined)} />}
    </div>
  )
}

function RemindDateDialog({
  row,
  busy,
  onClose,
  onSubmit,
}: {
  row: Recommendation
  busy: boolean
  onClose: () => void
  onSubmit: (remindOn: string | null, note: string) => void
}) {
  const [date, setDate] = useState<Date | undefined>(() => (row.remindOn ? parseWireDate(row.remindOn) : undefined))
  const [note, setNote] = useState("")
  return (
    <Dialog open onOpenChange={open => { if (!open && !busy) onClose() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Дата напоминания по отложенной работе</DialogTitle>
          <DialogDescription>
            {recommendationText(row)}. Если дата не указана, напоминание планируется по интервалу правила.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="rec-remind-date">Напомнить с даты</Label>
            <DatePicker id="rec-remind-date" value={date} onChange={setDate} disabled={busy} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="rec-remind-note">Примечание</Label>
            <Textarea id="rec-remind-note" maxLength={500} value={note} disabled={busy} onChange={e => setNote(e.target.value)} rows={2} placeholder="Например, клиент просил связаться после отпуска" />
          </div>
        </div>
        <DialogFooter className="flex-wrap gap-2">
          {row.remindOn && (
            <Button type="button" variant="outline" disabled={busy} onClick={() => onSubmit(null, note.trim())}>
              Сбросить дату
            </Button>
          )}
          <DialogClose asChild><Button type="button" variant="outline" disabled={busy}>Отмена</Button></DialogClose>
          <Button type="button" disabled={busy || !date} onClick={() => onSubmit(date ? calendarDay(date) : null, note.trim())}>
            Сохранить дату
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function Refusal({ row, busy, onClose, onSubmit }: { row: Recommendation; busy: boolean; onClose: () => void; onSubmit: (values: JsonObject) => void }) {
  const [reason, setReason] = useState("")
  const [comment, setComment] = useState("")
  return (
    <Dialog open onOpenChange={open => { if (!open && !busy) onClose() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Записать отказ клиента</DialogTitle>
          <DialogDescription>{recommendationText(row)}. Отказ останется в истории автомобиля, вернуть рекомендацию в актуальные можно позже.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-2">
          <Label htmlFor="refusal-reason">Причина отказа</Label>
          <ReferenceField id="refusal-reason" value={reason} onChange={setReason} disabled={busy} apiEndpoint="/catalog/refusal-reasons" placeholder="Выберите причину" />
          <Label className="mt-2" htmlFor="refusal-comment">Комментарий</Label>
          <Textarea id="refusal-comment" maxLength={500} value={comment} disabled={busy} onChange={event => setComment(event.target.value)} />
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={busy}>Отмена</Button></DialogClose>
          <Button type="button" disabled={busy || !reason} onClick={() => onSubmit({ refusalReasonId: reason, comment: comment.trim() })}>Записать отказ</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function History({ row, onClose }: { row: Recommendation; onClose: () => void }) {
  const { data, error, mutate } = useRecommendationHistory(row.id)
  return (
    <Dialog open onOpenChange={open => { if (!open) onClose() }}>
      <DialogContent className="max-h-[90vh] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>История рекомендации</DialogTitle>
          <DialogDescription>{recommendationText(row)}. Рекомендовано {day(row.since)}.</DialogDescription>
        </DialogHeader>
        {error ? <LoadError message="Не удалось загрузить историю." retry={async () => { await mutate() }} />
          : !data ? <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
          : <ol className="divide-y text-sm">{data.rows.map((change, i) => (
            <li key={i} className="py-2">
              <span className="font-medium">{change.state}</span>
              {change.done > 0 && `, выполнено ${amount(change.done)}`}
              {change.document && <> · <Go to={change.document} /></>}
              {(change.refusalReason || change.comment) && <div>{[change.refusalReason, change.comment].filter(Boolean).join(" · ")}</div>}
              <div className="text-xs text-muted-foreground">{[new Date(change.at).toLocaleString("ru-RU"), change.actor].filter(Boolean).join(" · ")}</div>
            </li>
          ))}</ol>}
      </DialogContent>
    </Dialog>
  )
}
