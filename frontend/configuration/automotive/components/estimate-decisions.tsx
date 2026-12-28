"use client"

import { useState } from "react"
import useSWR from "swr"
import { z } from "zod"
import type { DocumentActionsContext } from "@/components/shared/auto-form"
import { LoadError } from "@/components/shared/load-error"
import { ReferenceField } from "@/components/shared/reference-field"
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { processingsApi } from "@/lib/api/processings"
import { getSessionGeneration } from "@/lib/auth-scope"
import { moneyText } from "@/lib/grid-paste"
import { isRow } from "@/lib/http-contracts"
import type { JsonObject } from "@/lib/json-value"
import { minorUnitsSchema, MoneyDecimal } from "@/lib/money"
import { referenceDisplayName } from "@/lib/table-part-rows"

const decisions = [["agreed", "Согласовано"], ["deferred", "Отложено"], ["declined", "Отказ"], ["pending", "Ожидает решения"]] as const
const decisionText = new Map<string, string>(decisions)
const rowsOf = (value: JsonObject[string] | undefined) => Array.isArray(value) ? value.filter(isRow) : []

/** One answer for all lines of a reason. The lines of the order are settled already. */
export function Decisions({ saved, dirty, busy, currency, updateRows, moved }: DocumentActionsContext & { moved: readonly string[] }) {
  const [open, setOpen] = useState(false)
  const [answers, setAnswers] = useState<Record<string, string>>({})
  const [refusals, setRefusals] = useState<Record<string, { id: string; name: string }>>({})
  const unsettled = rowsOf(saved.lines).filter(line => !moved.includes(String(line.lineId)))
  const reasons = rowsOf(saved.reasons).map(reason => {
    const lines = unsettled.filter(line => line.reasonCode === reason.reasonCode)
    const given = new Set(lines.map(line => String(line.decision)))
    return {
      code: String(reason.reasonCode), lines,
      title: [referenceDisplayName(reason, "reasonId"), reason.complaint].filter(Boolean).join(" · "),
      total: lines.reduce((sum, line) => sum.add(minorUnitsSchema.parse(line.total)), new MoneyDecimal(0)),
      current: given.size === 1 ? [...given][0] : "",
    }
  }).filter(reason => reason.lines.length > 0)
  if (!updateRows || !reasons.length) return null
  const unexplained = Object.entries(answers).some(([code, answer]) => answer === "declined" && !refusals[code]?.id)

  function apply() {
    updateRows?.("lines", line => {
      const answer = answers[String(line.reasonCode)]
      if (!answer || moved.includes(String(line.lineId))) return line
      const refusal = answer === "declined" ? refusals[String(line.reasonCode)] : undefined
      return { ...line, decision: answer, refusalReasonId: refusal?.id ?? null, refusalReason: refusal ? { ...refusal } : null }
    })
    setOpen(false)
  }

  return (
    <Dialog open={open} onOpenChange={next => { setOpen(next); setAnswers({}); setRefusals({}) }}>
      <DialogTrigger asChild><Button type="button" size="sm" variant="outline" disabled={dirty || busy}
        title={dirty ? "Запишите изменения, чтобы отметить ответ клиента" : undefined}>Решение клиента</Button></DialogTrigger>
      <DialogContent className="max-h-[90vh] max-w-3xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Решение клиента по заявке № {String(saved.number)}</DialogTitle>
          <DialogDescription>Ответ относится ко всем работам и деталям причины. Отдельную строку можно изменить в смете. Отложенное попадёт в рекомендации автомобилю.</DialogDescription>
        </DialogHeader>
        <ul className="divide-y">
          {reasons.map(reason => (
            <li key={reason.code} className="flex flex-wrap items-center justify-between gap-3 py-3 text-sm">
              <div className="min-w-0 flex-1 basis-56">
                <p className="font-medium">{reason.code}. {reason.title}</p>
                <p className="text-muted-foreground">
                  {reason.lines.map(line => referenceDisplayName(line, "itemId")).filter(Boolean).join(", ")}
                  {currency && ` · ${moneyText(minorUnitsSchema.parse(reason.total.toFixed(0)), currency.scale)} ${currency.code}`}
                </p>
              </div>
              <ToggleGroup type="single" variant="outline" size="sm" aria-label={"Решение по причине " + reason.code}
                value={answers[reason.code] ?? reason.current} onValueChange={value => { if (value) setAnswers({ ...answers, [reason.code]: value }) }}>
                {decisions.map(([value, label]) => <ToggleGroupItem key={value} value={value}>{label}</ToggleGroupItem>)}
              </ToggleGroup>
              {answers[reason.code] === "declined" && (
                <div className="grid w-full gap-1 sm:max-w-sm">
                  <Label htmlFor={"refusal-" + reason.code}>Причина отказа</Label>
                  <ReferenceField id={"refusal-" + reason.code} value={refusals[reason.code]?.id ?? ""} displayName={refusals[reason.code]?.name}
                    apiEndpoint="/catalog/refusal-reasons" placeholder="Выберите причину"
                    onChange={(id, name) => setRefusals({ ...refusals, [reason.code]: { id, name } })} />
                </div>
              )}
            </li>
          ))}
        </ul>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline">Отмена</Button></DialogClose>
          <Button type="button" disabled={!Object.keys(answers).length || unexplained} onClick={apply}>Отметить в смете</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

const versions = z.object({ versions: z.array(z.object({
  version: z.number(), createdAt: z.string().datetime({ offset: true }), author: z.string(), total: minorUnitsSchema, agreed: minorUnitsSchema,
  lines: z.array(z.object({
    reason: z.string(), source: z.string(), item: z.string(), quantity: z.number(), unit: z.string(),
    price: minorUnitsSchema, total: minorUnitsSchema, decision: z.string(), decidedAt: z.string().datetime({ offset: true }).optional(),
  })),
})) })

/** What the client was offered before and how they answered. */
export function EstimateVersions({ id, saved, currency }: DocumentActionsContext) {
  const [open, setOpen] = useState(false)
  const { data, error, mutate } = useSWR(open ? [getSessionGeneration(), "estimate_versions", id, saved.version] : null,
    async () => versions.parse((await processingsApi.preview("estimate_versions", "list", { requestId: id })).data), { shouldRetryOnError: false })
  const money = (value: z.infer<typeof minorUnitsSchema>) => currency ? moneyText(value, currency.scale) : "—"
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild><Button type="button" size="sm" variant="outline">Версии сметы ({String(saved.estimateVersion)})</Button></DialogTrigger>
      <DialogContent className="max-h-[90vh] w-[96vw] max-w-5xl grid-cols-[minmax(0,1fr)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Версии сметы по заявке № {String(saved.number)}</DialogTitle>
          <DialogDescription>Новая версия появляется, когда меняются состав, количество или цена. Ответ клиента хранится в той версии, на которую он дан.</DialogDescription>
        </DialogHeader>
        {error ? <LoadError message="Не удалось загрузить версии сметы." retry={async () => { await mutate() }} />
          : !data ? <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
          : data.versions.map((version, i) => (
            <details key={version.version} open={i === 0} className="rounded-md border p-3 text-sm">
              <summary className="cursor-pointer">
                <span className="font-medium">Версия {version.version}</span>
                <span className="text-muted-foreground"> · {[new Date(version.createdAt).toLocaleString("ru-RU"), version.author].filter(Boolean).join(" · ")} · </span>
                предложено {money(version.total)}, согласовано {money(version.agreed)} {currency?.code}
              </summary>
              <div className="mt-2 overflow-x-auto"><Table>
                <TableHeader><TableRow>
                  <TableHead>Причина</TableHead><TableHead>Работа или деталь</TableHead><TableHead>Количество</TableHead>
                  <TableHead className="text-right">Цена</TableHead><TableHead className="text-right">Сумма</TableHead><TableHead>Решение</TableHead>
                </TableRow></TableHeader>
                <TableBody>{version.lines.map((line, k) => (
                  <TableRow key={k}>
                    <TableCell>{line.reason}<div className="text-xs text-muted-foreground">{line.source}</div></TableCell>
                    <TableCell>{line.item || "Нет доступа"}</TableCell><TableCell>{line.quantity.toLocaleString("ru-RU")} {line.unit}</TableCell>
                    <TableCell className="text-right tabular-nums">{money(line.price)}</TableCell><TableCell className="text-right tabular-nums">{money(line.total)}</TableCell>
                    <TableCell>{decisionText.get(line.decision)}{line.decidedAt && <div className="text-xs text-muted-foreground">{new Date(line.decidedAt).toLocaleString("ru-RU")}</div>}</TableCell>
                  </TableRow>
                ))}</TableBody>
              </Table></div>
            </details>
          ))}
      </DialogContent>
    </Dialog>
  )
}
