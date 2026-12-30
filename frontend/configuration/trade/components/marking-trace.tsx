"use client"

import Link from "next/link"
import { useRef, useState, type KeyboardEvent } from "react"
import { z } from "zod"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { ReferenceField } from "@/components/shared/reference-field"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { scannerKey } from "@/lib/barcode-scan"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import { isMatrix, validMatrix } from "../lib/marking"

const trace = z.object({
  item: z.string(), unit: z.string(), series: z.string(),
  packages: z.array(z.object({ suffix: z.string(), available: z.string() })),
  steps: z.array(z.object({
    at: z.string(), document: z.string(), url: z.string(), warehouse: z.string(), bin: z.string(),
    quantity: z.string(), available: z.string(), workshop: z.string(), opened: z.boolean(),
  })),
})

function quantity(value: string) {
  return (value.includes(".") ? value.replace(/0+$/, "").replace(/\.$/, "") : value).replace(".", ",")
}

export function MatrixInput({ disabled, submit }: { disabled: boolean; submit: (value: string) => void }) {
  const [code, setCode] = useState("")
  const field = useRef<HTMLInputElement>(null)
  function send() {
    if (!disabled && code) submit(code)
    setCode("")
    field.current?.focus()
  }
  function keyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === "Enter") {
      event.preventDefault()
      send()
      return
    }
    const key = scannerKey(event.nativeEvent, /^01\d{14}21/.test(code))
    if (key?.length === 1 && (key === "\x1d" || key !== event.key)) {
      event.preventDefault()
      const input = event.currentTarget
      const start = input.selectionStart ?? code.length
      setCode(code.slice(0, start) + key + code.slice(input.selectionEnd ?? start))
    }
  }
  return <Field className="max-w-xl">
    <FieldLabel htmlFor="matrix-code">Data Matrix</FieldLabel>
    <div className="flex items-center gap-2">
      <Input ref={field} id="matrix-code" type="password" autoComplete="off" disabled={disabled}
        placeholder="Отсканируйте код и нажмите Enter" value={code} onChange={event => setCode(event.target.value)} onKeyDown={keyDown} />
      <Button type="button" variant="outline" disabled={disabled || !code} onClick={send}>Проверить</Button>
    </div>
  </Field>
}

export function MarkingTraceForm({ disabled }: ProcessingFormProps) {
  const { has } = usePermissions()
  const generation = useRef(0)
  const [data, setData] = useState<z.infer<typeof trace>>()
  const [message, setMessage] = useState("")
  async function submit(code: string) {
    const current = ++generation.current
    setData(undefined)
    if (!isMatrix(code) || !validMatrix(code)) {
      setMessage("Проверьте GTIN и разделители GS в коде Data Matrix")
      return
    }
    setMessage("Загружаем историю…")
    try {
      const result = await processingsApi.preview("marking_trace", "trace", { code })
      if (current !== generation.current) return
      setData(trace.parse(result.data))
      setMessage("")
    } catch {
      if (current === generation.current) setMessage("История недоступна. Проверьте код и права доступа")
    }
  }
  return <section className="flex flex-col gap-4">
    <MatrixInput submit={submit} disabled={disabled} />
    {message && <Alert><AlertDescription>{message}</AlertDescription></Alert>}
    {data && <>
      <div className="flex items-baseline gap-2">
        <h2 className="font-medium">{data.item}</h2>
        <span className="text-sm text-muted-foreground">{[data.series, data.unit].filter(Boolean).join(" · ")}</span>
      </div>
      {data.packages.length > 0 && <div>
        <p className="text-sm font-medium">Вскрытая тара в том же месте хранения и партии</p>
        <p className="text-sm text-muted-foreground">До 25 вариантов. Сверьте окончание номера и отсканируйте весь код в документе расхода.</p>
        <ul className="mt-1 flex flex-wrap gap-4 text-sm tabular-nums">
          {data.packages.map((p, index) => <li key={index}>…{p.suffix} · {quantity(p.available)} {data.unit}</li>)}
        </ul>
      </div>}
      <Table>
        <TableHeader><TableRow>
          {["Дата", "Документ", "Склад и ячейка", "Количество", "На складе", "В цехе", "Вскрытие"].map(label => <TableHead key={label}>{label}</TableHead>)}
        </TableRow></TableHeader>
        <TableBody>{data.steps.map(step => <TableRow key={step.url}>
          <TableCell>{new Date(step.at).toLocaleDateString("ru-RU")}</TableCell>
          <TableCell><Link className="text-primary hover:underline" href={step.url}>{step.document}</Link></TableCell>
          <TableCell>{[step.warehouse, step.bin].filter(Boolean).join(" · ")}</TableCell>
          {[step.quantity, step.available, step.workshop].map((value, i) => <TableCell className="tabular-nums" key={i}>{quantity(value)}</TableCell>)}
          <TableCell>{step.opened ? "Вскрыта" : "—"}</TableCell>
        </TableRow>)}</TableBody>
      </Table>
    </>}
    {has("processing:marking_trace:match_delivery") && has("document:goods_receipt:post") && <DeliveryForm disabled={disabled} />}
  </section>
}

function DeliveryForm({ disabled }: { disabled: boolean }) {
  const [receiptId, setReceiptId] = useState("")
  const [file, setFile] = useState<File>()
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState("")
  async function check() {
    if (!receiptId || !file || busy || disabled) return
    if (!file.size || file.size > 750000) {
      setMessage("Выберите непустой XML до 750 КБ")
      return
    }
    setBusy(true)
    setMessage("")
    try {
      const xml = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result).split(",")[1])
        reader.onerror = reject
        reader.readAsDataURL(file)
      })
      const response = await processingsApi.run("marking_trace", "match_delivery", { receiptId, xml })
      if (!response.result) throw Error()
      const match = z.object({ fileId: z.string(), count: z.number() }).parse(response.result.data)
      setMessage(`${response.result.message}. Файл ${match.fileId}, кодов ${match.count}`)
    } catch {
      setMessage("Сверка не подтверждена. Проверьте ИНН сторон, строки, единицы и коды. При потере связи повторите с тем же файлом")
    } finally {
      setBusy(false)
    }
  }
  return <fieldset disabled={disabled || busy} className="flex max-w-xl flex-col gap-3 border-t pt-4">
    <legend className="font-medium">Входящий УПД</legend>
    <Field>
      <FieldLabel htmlFor="marking-delivery">Поступление</FieldLabel>
      <ReferenceField id="marking-delivery" apiEndpoint="/document/goods-receipt" value={receiptId}
        disabled={disabled || busy} placeholder="Выберите проведённое поступление"
        onChange={value => { setReceiptId(value ?? ""); setMessage("") }} />
    </Field>
    <Field>
      <FieldLabel htmlFor="marking-xml">УПД 5.03 в Windows-1251, до 750 КБ</FieldLabel>
      <Input id="marking-xml" type="file" accept=".xml" onChange={event => {
        setFile(event.target.files?.[0])
        setMessage("")
      }} />
    </Field>
    <p className="text-sm text-muted-foreground">При совпадении файл закрепится за поступлением и заблокирует его отмену. Подпись и отправка поставщику не выполняются.</p>
    <Button className="self-start" type="button" disabled={!receiptId || !file || busy} onClick={check}>
      {busy ? "Сверяем…" : "Сверить и закрепить УПД"}
    </Button>
    {message && <Alert><AlertDescription>{message}</AlertDescription></Alert>}
  </fieldset>
}
