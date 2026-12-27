"use client"

import Link from "next/link"
import { useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import { apiFetch } from "@/lib/api"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import type { JsonObject } from "@/lib/json-value"
import { optionState } from "@/lib/option-access"
import { formatReportCell } from "@/lib/report-cell"
import { useOptionAccess } from "@/stores/useOptionsStore"
import type { DatasetQueryRequest, DatasetQueryResponse } from "@/types/generated/http-contracts"

import { WorkOrderHistory } from "./order-state-history"
import { WorkshopDocuments } from "./workshop-documents"

const report = "trade-work-order-supply"
/** A work order has fewer lines; past this the report shows them all. */
const limit = 200

const quantities = [
  { key: "required", label: "Нужно" },
  { key: "in_workshop", label: "В цехе" },
  { key: "not_ordered", label: "Не заказано" },
  { key: "reserved", label: "В резерве" },
  { key: "placed", label: "Едет" },
  { key: "lacking", label: "Осталось закупить" },
] as const

function text(row: JsonObject, key: string): string {
  const value = row[key]
  return typeof value === "string" ? value : ""
}

function Supply({ id, workshop }: { id: string; workshop: boolean }) {
  // The report has the column only while the workshop keeps its goods.
  const columns = quantities.filter(column => workshop || column.key !== "in_workshop")
  const [data, setData] = useState<DatasetQueryResponse>()
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)
  const request = useRef(0)

  async function load() {
    const current = ++request.current
    setLoading(true)
    setFailed(false)
    try {
      const body: DatasetQueryRequest = {
        dataset: report,
        select: ["line_code", "work_code", "item_id", "item_id.name", "customer_order_id", "customer_order_id.number", ...columns.map(column => column.key)],
        filters: { work_order_id: [id] }, orderBy: "line_code", orderDir: "asc", limit,
      }
      const page = await apiFetch<DatasetQueryResponse>(`/reports/${report}`, { method: "POST", body: JSON.stringify(body) })
      if (current === request.current) setData(page)
    } catch {
      if (current === request.current) setFailed(true)
    } finally {
      if (current === request.current) setLoading(false)
    }
  }

  const rows = data?.items ?? []
  const order = rows.find(row => text(row, "customer_order_id"))
  return (
    <details className="rounded-md border p-3 text-sm" onToggle={event => {
      if (event.currentTarget.open) void load()
    }}>
      <summary className="cursor-pointer font-medium">Обеспечение товарами и материалами</summary>
      {order && (
        <p className="mt-2">
          Обеспечивает заказ{" "}
          <Link className="underline underline-offset-4" href={buildEntityUrlByRoute("customer-order", "document", text(order, "customer_order_id"))}>
            {text(order, "customer_order_id__number") || "покупателя"}
          </Link>
        </p>
      )}
      {rows.length > 0 && (
        <Table aria-busy={loading} className="mt-2">
          <TableHeader>
            <TableRow>
              <TableHead>Номенклатура</TableHead>
              <TableHead className="text-right">Код работы</TableHead>
              {columns.map(column => <TableHead key={column.key} className="text-right">{column.label}</TableHead>)}
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row, index) => (
              <TableRow key={`${row.line_code ?? "rest"}-${index}`}>
                <TableCell>
                  {text(row, "item_id__name") || "—"}
                  {row.line_code == null && <span className="text-muted-foreground"> — сверх потребности</span>}
                </TableCell>
                <TableCell className="text-right tabular-nums">{row.work_code == null ? "—" : String(row.work_code)}</TableCell>
                {columns.map(column => (
                  <TableCell key={column.key} className="text-right tabular-nums">
                    {formatReportCell(row[column.key], { key: column.key, label: column.label, type: "quantity" })}
                  </TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <div role="status" className="mt-2">
        {loading ? "Загрузка…" : failed ? "Не удалось загрузить обеспечение"
          : data && !rows.length ? "Обеспечивать нечего: в наряде нет товаров и материалов или он уже закрыт"
            : data?.truncated && `Показаны первые ${limit} строк`}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="ghost" size="sm" disabled={loading} onClick={() => void load()}>Обновить</Button>
        <Button asChild variant="ghost" size="sm">
          <Link href={`/reports/${report}?f.work_order_id=${id}`}>Открыть отчёт</Link>
        </Button>
      </div>
    </details>
  )
}

/** What a stored work order shows under its lines: how they are supplied, for
 * those who may read the report, what the workshop was given, and the history
 * of its states. */
export function WorkOrderDetails({ id }: { id: string }) {
  const { has } = usePermissions()
  const workshop = optionState("workshop_stock", useOptionAccess()) === "enabled"
  return (
    <div className="space-y-2">
      {has(`report:${report}:read`) && <Supply key={`${id}:${workshop}`} id={id} workshop={workshop} />}
      {workshop && <WorkshopDocuments key={id} id={id} />}
      <WorkOrderHistory id={id} />
    </div>
  )
}
