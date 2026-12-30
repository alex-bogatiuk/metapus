"use client"

import { ChevronDown, ChevronRight } from "lucide-react"
import Link from "next/link"
import { Fragment, useId, useState } from "react"
import useSWR from "swr"
import { z } from "zod"
import { Badge, type BadgeProps } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { getSessionGeneration } from "@/lib/auth-scope"
import { basedOnUrl } from "@/lib/basis-choice"
import { parseWireDate } from "@/lib/calendar-date"
import { formatReportCell } from "@/lib/report-cell"

export const SUPPLY_KEY = "work_order_supply"
const stockReport = "trade-stock-balances"

const quantity = z.number()
const place = z.object({ id: z.string(), name: z.string() })
const stateSchema = z.enum(["issued", "ready", "partly", "elsewhere", "coming", "lacking"])
const lineSchema = z.object({
  code: z.number(), work: z.number().optional(), item: z.string(), characteristic: z.string().optional(),
  required: quantity, inWorkshop: quantity, reserved: quantity, coming: quantity, free: quantity, lacking: quantity,
  unordered: quantity, unplaced: quantity, available: quantity, state: stateSchema, label: z.string(),
})
const statusSchema = z.object({
  active: z.boolean(), workshop: z.boolean(), issuable: z.boolean(), reason: z.string().optional(),
  warehouse: place.optional(), warehouses: z.array(place),
  order: z.object({ id: z.string(), name: z.string(), url: z.string(), moves: z.boolean() }).optional(),
  lines: z.array(lineSchema), surplus: z.array(z.object({ item: z.string(), characteristic: z.string().optional(), reserved: quantity, coming: quantity })),
})
const sourceSchema = z.object({
  quantity, total: quantity,
  documents: z.array(z.object({
    name: z.string(), url: z.string().optional(), date: z.string().optional(), expected: z.string().optional(), warehouse: z.string(), quantity,
  })),
  places: z.array(z.object({ id: z.string().optional(), name: z.string(), quantity })),
})
const traceSchema = z.object({
  code: z.number(), item: z.string(), itemId: z.string().optional(),
  workshop: sourceSchema, reserved: sourceSchema, coming: sourceSchema, free: sourceSchema,
})
type Line = z.infer<typeof lineSchema>
type Source = z.infer<typeof sourceSchema>

/** The colour repeats the words of the state, it never replaces them. */
const tones: Record<Line["state"], BadgeProps["variant"]> = {
  issued: "secondary", ready: "success", partly: "warning", elsewhere: "info", coming: "info", lacking: "destructive",
}

function amount(value: number): string {
  return formatReportCell(value, { key: "quantity", label: "", type: "quantity" })
}

function message(error: Error, fallback: string): string {
  return error.message || fallback
}

function SourceDetails({ title, source, children }: { title: string; source: Source; children?: React.ReactNode }) {
  if (!source.quantity && !source.total && !source.documents.length) return null
  return (
    <section className="space-y-1">
      <h4 className="font-medium">
        {title}: <span className="tabular-nums">{amount(source.quantity)}</span>
        {source.total !== source.quantity && (
          <span className="font-normal text-muted-foreground"> — для этой строки, всего по номенклатуре {amount(source.total)}</span>
        )}
      </h4>
      <ul className="space-y-0.5">
        {source.places.map((at, index) => (
          <li key={at.id ?? index} className="tabular-nums">{at.name || "Недоступный склад"}: {amount(at.quantity)}</li>
        ))}
        {source.documents.map((document, index) => (
          <li key={`${document.url ?? ""}-${index}`} className="tabular-nums">
            {document.url ? <Link className="underline underline-offset-4" href={document.url}>{document.name}</Link> : document.name || "Недоступные документы"}
            {": "}{document.quantity > 0 && title !== "Едет" ? "+" : ""}{amount(document.quantity)}
            {document.name && `, ${document.warehouse || "недоступный склад"}`}
            {document.expected && `, ожидается ${parseWireDate(document.expected)?.toLocaleDateString("ru-RU")}`}
          </li>
        ))}
      </ul>
      {children}
    </section>
  )
}

/** What the quantities of a line are made of; read when it is opened. */
function Trace({ id, code }: { id: string; code: number }) {
  const { has } = usePermissions()
  const { data, error, mutate } = useSWR<z.infer<typeof traceSchema>, Error>(
    [getSessionGeneration(), SUPPLY_KEY, "trace", id, code],
    async () => traceSchema.parse((await processingsApi.preview(SUPPLY_KEY, "trace", { workOrderId: id, code })).data),
    { shouldRetryOnError: false },
  )
  if (error) {
    return (
      <p role="alert">
        {message(error, "Не удалось загрузить документы строки")}{" "}
        <Button type="button" variant="link" size="sm" className="h-auto p-0" onClick={() => void mutate().catch(() => undefined)}>Повторить</Button>
      </p>
    )
  }
  if (!data) return <p role="status">Загрузка…</p>
  const sources = [data.workshop, data.reserved, data.coming, data.free]
  if (sources.every(source => !source.quantity && !source.total && !source.documents.length)) {
    return <p>По этой строке ничего не выдано, не зарезервировано и не заказано. На складах свободного остатка нет.</p>
  }
  return (
    <div className="grid gap-4 md:grid-cols-2">
      <SourceDetails title="В цехе" source={data.workshop} />
      <SourceDetails title="В резерве" source={data.reserved} />
      <SourceDetails title="Едет" source={data.coming} />
      <SourceDetails title="Свободно" source={data.free}>
        {data.itemId && has(`report:${stockReport}:read`) && (
          <Link className="underline underline-offset-4" href={`/reports/${stockReport}?f.item_id=${data.itemId}`}>Остатки номенклатуры</Link>
        )}
      </SourceDetails>
    </div>
  )
}

/** How a work order is supplied and what the chosen warehouse can give it. The
 * server counts; the panel shows, and opens the documents that follow. */
export function SupplyPanel({ id }: { id: string }) {
  const { has } = usePermissions()
  const field = useId()
  const [warehouse, setWarehouse] = useState<string>()
  const [opened, setOpened] = useState<ReadonlySet<number>>(new Set())
  const { data, error, isValidating, mutate } = useSWR<z.infer<typeof statusSchema>, Error>(
    [getSessionGeneration(), SUPPLY_KEY, "status", id, warehouse],
    async () => statusSchema.parse((await processingsApi.preview(SUPPLY_KEY, "status", { workOrderId: id, ...(warehouse && { warehouseId: warehouse }) })).data),
    { shouldRetryOnError: false, keepPreviousData: true },
  )
  const reload = (
    <Button type="button" variant="ghost" size="sm" disabled={isValidating} onClick={() => void mutate().catch(() => undefined)}>Обновить</Button>
  )
  if (error) {
    return (
      <div className="space-y-2 text-sm">
        <p role="alert">{message(error, "Не удалось загрузить обеспечение")}</p>
        <div className="flex flex-wrap gap-2">
          {reload}
          {warehouse && <Button type="button" variant="ghost" size="sm" onClick={() => setWarehouse(undefined)}>Склад наряда</Button>}
        </div>
      </div>
    )
  }
  if (!data) return <p role="status" className="text-sm">Загрузка…</p>
  if (!data.active || !data.lines.length) {
    return (
      <div className="space-y-2 text-sm">
        <p role="status">{!data.active && data.reason ? data.reason : "Обеспечивать нечего: в наряде нет товаров и материалов"}</p>
        {reload}
      </div>
    )
  }

  // While another warehouse is asked about, the answer on the screen is not its.
  const settled = !isValidating || !warehouse || data.warehouse?.id === warehouse
  const some = (key: "available" | "inWorkshop" | "lacking" | "unordered" | "unplaced") => data.lines.some(line => line[key] > 0)
  const create = (entity: string) => has(`document:${entity}:create`)
  const from = data.warehouse && { warehouseId: data.warehouse.id }
  const lastColumn = data.issuable ? "Можно выдать" : "Есть на складе"
  const columns = [
    { label: "Нужно", value: (line: Line) => line.required },
    ...(data.workshop ? [{ label: "В цехе", value: (line: Line) => line.inWorkshop }] : []),
    { label: "В резерве", value: (line: Line) => line.reserved },
    { label: "Едет", value: (line: Line) => line.coming },
    { label: "Свободно", value: (line: Line) => line.free },
    { label: "Не хватает", value: (line: Line) => line.lacking },
    { label: lastColumn, value: (line: Line) => line.available },
  ]
  const actions = [
    data.issuable && some("available") && create("workshop_issue") && { label: "Выдать в цех", href: basedOnUrl("workshop-issues", "work_order", id, from), main: true },
    data.issuable && some("inWorkshop") && create("workshop_return") && { label: "Вернуть из цеха", href: basedOnUrl("workshop-returns", "work_order", id, from) },
    !data.order && some("lacking") && create("customer_order") && { label: "Заказать недостающее", href: basedOnUrl("customer-order", "work_order", id) },
    data.order?.moves && some("unplaced") && create("supplier_order") && { label: "Заказать поставщику", href: basedOnUrl("supplier-order", "customer_order", data.order.id) },
  ].filter(action => !!action)
  const toggle = (code: number) => setOpened(before => {
    const next = new Set(before)
    if (!next.delete(code)) next.add(code)
    return next
  })

  return (
    <div className="space-y-3 text-sm">
      <div className="flex flex-wrap items-end gap-x-6 gap-y-2">
        <div className="w-64 max-w-full space-y-1">
          <Label htmlFor={field}>Склад выдачи</Label>
          <Select value={warehouse ?? data.warehouse?.id ?? ""} onValueChange={setWarehouse} disabled={!data.warehouses.length}>
            <SelectTrigger id={field}><SelectValue placeholder="Нет доступных складов" /></SelectTrigger>
            <SelectContent>{data.warehouses.map(at => <SelectItem key={at.id} value={at.id}>{at.name}</SelectItem>)}</SelectContent>
          </Select>
        </div>
        {data.order && (
          <p>
            Обеспечивает{" "}
            <Link className="underline underline-offset-4" href={data.order.url}>{data.order.name}</Link>
            {!data.order.moves && " — не проведён или закрыт, поэтому ничего не резервирует"}
          </p>
        )}
      </div>
      {data.reason && <p>{data.reason}</p>}
      {data.order?.moves && some("unordered") && <p>Часть деталей не вошла в заказ покупателя. Откройте его и заполните товары по заказ-наряду.</p>}
      <Table aria-busy={isValidating}>
        <TableHeader>
          <TableRow>
            <TableHead>Номенклатура</TableHead>
            <TableHead>Состояние</TableHead>
            {columns.map(column => <TableHead key={column.label} className="text-right">{column.label}</TableHead>)}
          </TableRow>
        </TableHeader>
        <TableBody>
          {data.lines.map(line => {
            const open = opened.has(line.code)
            const name = line.item || "Недоступная номенклатура"
            const details = `${field}-${line.code}`
            return (
              <Fragment key={line.code}>
                <TableRow>
                  <TableCell className="min-w-40">
                    <button type="button" aria-expanded={open} aria-controls={open ? details : undefined} aria-label={`Документы: ${name}, строка ${line.code}`}
                      className="flex min-h-6 items-center gap-1 rounded-sm text-left hover:underline focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/25"
                      onClick={() => toggle(line.code)}>
                      {open ? <ChevronDown aria-hidden className="size-4 shrink-0" /> : <ChevronRight aria-hidden className="size-4 shrink-0" />}
                      <span>
                        {name}
                        {line.characteristic && <span className="text-muted-foreground"> · {line.characteristic}</span>}
                        {line.work !== undefined && <span className="text-muted-foreground"> · работа {line.work}</span>}
                      </span>
                    </button>
                  </TableCell>
                  <TableCell><Badge variant={tones[line.state]} className="whitespace-nowrap">{line.label}</Badge></TableCell>
                  {columns.map(column => <TableCell key={column.label} className="text-right tabular-nums">{amount(column.value(line))}</TableCell>)}
                </TableRow>
                {open && (
                  <TableRow id={details} className="hover:bg-transparent">
                    <TableCell colSpan={columns.length + 2} className="whitespace-normal bg-muted/30 p-3"><Trace id={id} code={line.code} /></TableCell>
                  </TableRow>
                )}
              </Fragment>
            )
          })}
        </TableBody>
      </Table>
      {data.surplus.length > 0 && (
        <div>
          <p className="font-medium">В заказе больше, чем нужно наряду</p>
          <ul>
            {data.surplus.map((rest, index) => (
              <li key={index} className="tabular-nums">
                {rest.item || "Недоступная номенклатура"}
                {rest.characteristic ? ` · ${rest.characteristic}` : ""}: {[rest.reserved > 0 && `в резерве ${amount(rest.reserved)}`, rest.coming > 0 && `едет ${amount(rest.coming)}`].filter(Boolean).join(", ")}
              </li>
            ))}
          </ul>
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        {actions.map(action => settled
          ? <Button key={action.label} asChild size="sm" variant={"main" in action ? "default" : "outline"}><Link href={action.href}>{action.label}</Link></Button>
          : <Button key={action.label} type="button" disabled size="sm" variant={"main" in action ? "default" : "outline"}>{action.label}</Button>)}
        {reload}
      </div>
    </div>
  )
}
