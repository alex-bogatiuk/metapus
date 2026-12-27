"use client"

import { useState } from "react"
import { z } from "zod"
import type { DocumentActionsContext } from "@/components/shared/auto-form"
import { ReferenceField } from "@/components/shared/reference-field"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { processingsApi } from "@/lib/api/processings"
import { moneyText } from "@/lib/grid-paste"
import { isRow } from "@/lib/http-contracts"
import type { JsonObject } from "@/lib/json-value"
import { majorToMinor, minorUnitsSchema, MoneyDecimal } from "@/lib/money"
import { newRowKey, referenceDisplayName, ROW_KEY } from "@/lib/table-part-rows"

const rate = z.object({ basis: z.string(), tariff: minorUnitsSchema, price: minorUnitsSchema })
const suggestion = z.object({
  itemId: z.string().uuid(), name: z.string(), source: z.string(), packageId: z.string().uuid().optional(),
  quantity: z.number().positive(), unit: z.string(), timeNorm: z.number(), normSource: z.string(),
  price: minorUnitsSchema, rates: z.array(rate).default([]),
})
const composition = z.object({ rows: z.array(suggestion).nullish() })
type Row = z.infer<typeof suggestion> & {
  checked: boolean, qty: string, factor: string, basis: string, manual: string, match: string,
}

function positive(value: string) {
  const clean = value.trim().replace(",", ".")
  return /^\d{1,12}([.]\d{1,4})?$/.test(clean) && Number(clean) > 0 ? clean : null
}

function calculated(row: Row, scale: number) {
  const qty = positive(row.qty)
  const factor = positive(row.factor)
  const chosen = row.rates.find(r => r.basis === row.basis)
  if (!qty || !factor || (row.rates.length && !chosen)) return null
  try {
    const price = chosen
      ? minorUnitsSchema.parse(new MoneyDecimal(chosen.tariff).mul(row.timeNorm).mul(factor).toFixed(0))
      : majorToMinor(row.manual, scale)
    if (price.startsWith("-") || (chosen && price === "0")) return null
    const amount = minorUnitsSchema.parse(new MoneyDecimal(price).mul(qty).toFixed(0))
    return { price, amount, tariff: chosen?.tariff ?? "0", quantity: Number(qty), coefficient: row.normSource ? Number(factor) : 0 }
  } catch {
    return null
  }
}

function initial(rows: z.infer<typeof suggestion>[], existing: JsonObject[], scale: number): Row[] {
  const seen = new Set<string>()
  return rows.map(row => {
    const matches = existing.filter(line => line.itemId === row.itemId)
    const repeat = seen.has(row.itemId)
    seen.add(row.itemId)
    const match = matches.length
      ? "В смете · " + matches.map(l => String(l.quantity) + " " + row.unit + " (причина " + l.reasonCode + ")").join(", ")
      : repeat ? "Повтор в подборе" : ""
    return { ...row, qty: String(row.quantity), factor: "1", manual: moneyText(row.price, scale), match,
      checked: !match, basis: row.rates.length === 1 ? row.rates[0].basis : "" }
  })
}

export function EstimatePicker({ id, saved, dirty, busy, appendRows, currency }: DocumentActionsContext) {
  const reasons = Array.isArray(saved.reasons) ? saved.reasons.filter(isRow) : []
  const [open, setOpen] = useState(false)
  const [reason, setReason] = useState(reasons.length === 1 ? String(reasons[0].reasonCode) : "")
  const [mode, setMode] = useState("reason")
  const [target, setTarget] = useState("")
  const [loading, setLoading] = useState(false)
  const [rows, setRows] = useState<Row[] | null>(null)
  const scale = currency?.scale
  const hint = dirty ? "Запишите изменения для подбора." : !reasons.length ? "Запишите причину обращения для подбора." : ""
  const locked = !!hint || busy || scale === undefined
  const chosen = rows?.filter(row => row.checked) ?? []
  const ready = scale !== undefined && chosen.length > 0 && chosen.every(row => calculated(row, scale))

  async function load() {
    if (locked || !reason || loading) return
    setLoading(true)
    setRows(null)
    try {
      const result = await processingsApi.preview("estimate_pick", "composition", {
        requestId: id, version: saved.version, reasonCode: Number(reason), ...(mode === "reason" ? {} : { [mode]: target }),
      })
      const current = Array.isArray(saved.lines) ? saved.lines.filter(isRow) : []
      setRows(initial(composition.parse(result.data).rows ?? [], current, scale))
    } catch (error) {
      showApiError(error instanceof Error ? error : null, "Не удалось подобрать состав")
    } finally {
      setLoading(false)
    }
  }

  function apply() {
    if (!ready || locked || !appendRows) return
    const lines: JsonObject[] = chosen.map(row => ({
      [ROW_KEY]: newRowKey(), itemId: row.itemId, item: { id: row.itemId, name: row.name },
      reasonCode: Number(reason), decision: "pending", ...(row.packageId ? { packageId: row.packageId } : {}),
      timeNorm: row.timeNorm, unit: row.unit, normSource: row.normSource, tariffChoice: row.basis, ...calculated(row, scale),
    }))
    appendRows("lines", lines)
    setRows(null)
    setOpen(false)
  }

  return <>
    <Dialog open={open} onOpenChange={next => { if (!loading) { setOpen(next); setRows(null) } }}>
      <DialogTrigger asChild><Button type="button" size="sm" variant="outline" disabled={locked}>Подобрать работы и детали</Button></DialogTrigger>
      <DialogContent className="max-h-[90vh] w-[96vw] max-w-6xl grid-cols-[minmax(0,1fr)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Подбор работ и деталей</DialogTitle>
          <DialogDescription>
            {[saved.model, referenceDisplayName(saved, "trimId"), referenceDisplayName(saved, "workshopId"), currency?.code].filter(Boolean).join(" · ")}
            {" · "}Цены на дату заявки. Выбранные строки добавятся без согласования.
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-wrap items-end gap-3">
          <div className="grid min-w-48 flex-1 gap-1">
            <Label htmlFor="estimate-reason">Причина обращения</Label>
            <Select value={reason} disabled={loading} onValueChange={v => { setReason(v); setRows(null) }}>
              <SelectTrigger id="estimate-reason"><SelectValue placeholder="Выберите причину" /></SelectTrigger>
              <SelectContent>{reasons.map(r => <SelectItem key={String(r.reasonCode)} value={String(r.reasonCode)}>
                {String(r.reasonCode)} · {referenceDisplayName(r, "reasonId") || String(r.complaint || "Типовая причина")}
              </SelectItem>)}</SelectContent>
            </Select>
          </div>
          <div className="grid gap-1">
            <Label htmlFor="estimate-mode">Подобрать</Label>
            <Select value={mode} disabled={loading} onValueChange={v => { setMode(v); setTarget(""); setRows(null) }}>
              <SelectTrigger id="estimate-mode"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="reason">По причине и работам сметы</SelectItem>
                <SelectItem value="packageId">Пакет ТО</SelectItem>
                <SelectItem value="itemId">Отдельную работу или деталь</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {mode !== "reason" && <div className="grid min-w-48 flex-1 gap-1">
            <Label htmlFor="estimate-source">{mode === "packageId" ? "Пакет ТО" : "Работа или деталь"}</Label>
            <ReferenceField key={mode} id="estimate-source" disabled={loading} value={target} onChange={v => { setTarget(v); setRows(null) }}
              apiEndpoint={mode === "packageId" ? "/catalog/work-packages" : "/catalog/items"} />
          </div>}
          <Button type="button" variant="outline" disabled={locked || loading || !reason || (mode !== "reason" && !target)} onClick={load}>
            {loading ? "Подбираем…" : "Показать состав"}
          </Button>
        </div>
        {rows?.length === 0 && <p role="status" className="text-sm text-muted-foreground">Подходящих позиций нет. Проверьте модель и комплектацию или выберите пакет ТО либо работу вручную.</p>}
        {rows && rows.length > 0 && scale !== undefined && <>
          <div className="max-h-[48vh] overflow-auto">
            <Table>
              <TableHeader><TableRow>
                <TableHead>Взять</TableHead><TableHead>Позиция и источник</TableHead><TableHead>Количество</TableHead>
                <TableHead>Норма и тариф за час</TableHead><TableHead>Коэфф.</TableHead><TableHead>Цена</TableHead><TableHead className="text-right">Сумма</TableHead>
              </TableRow></TableHeader>
              <TableBody>{rows.map((row, i) => {
                const change = (patch: Partial<Row>) => setRows(rows.map((other, k) => k === i ? { ...other, ...patch } : other))
                const result = calculated(row, scale)
                return <TableRow key={i}>
                  <TableCell><Checkbox aria-label={"Добавить " + row.name} checked={row.checked} onCheckedChange={v => change({ checked: v === true })} /></TableCell>
                  <TableCell className="min-w-44">
                    <div className="font-medium">{row.name}</div>
                    <div className="text-xs text-muted-foreground">{row.source}</div>
                    {row.match && <div className="text-xs font-medium text-info">{row.match}</div>}
                  </TableCell>
                  <TableCell><div className="flex items-center gap-1">
                    <Input className="w-24" aria-label={"Количество · " + row.name} inputMode="decimal" value={row.qty}
                      aria-invalid={!positive(row.qty)} onChange={e => change({ qty: e.target.value })} />{row.unit}
                  </div></TableCell>
                  <TableCell>
                    {row.normSource && <div>{row.timeNorm} ч · {row.normSource}</div>}
                    {row.rates.length > 1 ? <Select value={row.basis} onValueChange={basis => change({ basis })}>
                      <SelectTrigger aria-label={"Тариф · " + row.name}><SelectValue placeholder="Выберите тариф" /></SelectTrigger>
                      <SelectContent>{row.rates.map(r => <SelectItem key={r.basis} value={r.basis}>{moneyText(r.tariff, scale)} · {r.basis}</SelectItem>)}</SelectContent>
                    </Select> : row.rates.length === 1 ? <div className="text-xs text-muted-foreground">{moneyText(row.rates[0].tariff, scale)} · {row.basis}</div> : "—"}
                  </TableCell>
                  <TableCell>{row.rates.length ? <Input className="w-20" aria-label={"Коэффициент · " + row.name} inputMode="decimal"
                    value={row.factor} aria-invalid={!positive(row.factor)} onChange={e => change({ factor: e.target.value })} /> : "—"}</TableCell>
                  <TableCell>{row.rates.length ? moneyText(result?.price, scale) : <Input className="w-28" aria-label={"Цена · " + row.name}
                    inputMode="decimal" value={row.manual} onChange={e => change({ manual: e.target.value })} />}</TableCell>
                  <TableCell className="text-right tabular-nums">{result ? moneyText(result.amount, scale) : "—"}</TableCell>
                </TableRow>
              })}</TableBody>
            </Table>
          </div>
          <p role="status" className="text-sm text-muted-foreground">
            {chosen.length && !ready ? "Выберите тариф и проверьте количество, коэффициент и цену." : "Совпадения не выбраны. Количество сопутствующих позиций можно изменить отдельно."}
          </p>
        </>}
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={loading}>Отмена</Button></DialogClose>
          <Button type="button" disabled={!ready || locked} onClick={apply}>Добавить в смету ({chosen.length})</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
    {hint && <span className="text-muted-foreground">{hint}</span>}
  </>
}
