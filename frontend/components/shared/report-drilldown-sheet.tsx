"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import Link from "next/link"
import { AlertCircle, Loader2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { ScrollArea, ScrollBar } from "@/components/ui/scroll-area"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { formatDateTime } from "@/lib/format"
import type { JsonObject } from "@/lib/json-value"
import { MoneyDecimal } from "@/lib/money"
import { formatReportCell, reportCellPage } from "@/lib/report-cell"
import { reportReferenceLabel } from "@/lib/report-grouping"
import { validateReportMoney } from "@/lib/report-money"
import { reportDrillDownSchema, type ReportDrillDown } from "@/lib/schemas/report-metadata"
import type { DatasetQueryRequest, ReportDrillDownRequest } from "@/types/generated/http-contracts"
import type { ReportColumnDef, ReportFilterDef } from "@/types/report-meta"

/** A sum of the report: its column and its row (or subtotal / grand total). */
export interface DrillDownTarget {
  /** The report as it was formed when the row was shown. */
  query: DatasetQueryRequest
  column: ReportColumnDef
  row: JsonObject
  /** True when opening movements behind a subtotal or grand-total cell. */
  aggregate?: boolean
  /** Expected total in raw column units (quantity decimal or money minor units). */
  expectedTotal?: string
  /** Optional scope label shown in the sheet description (e.g. "Итого по отчёту"). */
  scopeLabel?: string
}

interface ReportDrillDownSheetProps {
  /** The keys that tell a row of the report from the others. */
  dimensions: string[]
  /** The report's parameters, its period among them. */
  filters: ReportFilterDef[]
  /** The columns the report shows. */
  columns: ReportColumnDef[]
  target: DrillDownTarget | null
  onClose: () => void
}

/** The movements behind a sum of a register report. */
export function ReportDrillDownSheet({ dimensions, filters, columns, target, onClose }: ReportDrillDownSheetProps) {
  // The sheet has no trigger of its own to give the focus back to.
  const opener = useRef<Element | null>(null)
  return (
    <Sheet open={target !== null} onOpenChange={(open) => { if (!open) onClose() }}>
      <SheetContent
        side="right"
        className="flex w-full flex-col gap-4 sm:max-w-4xl"
        onOpenAutoFocus={() => { opener.current = document.activeElement }}
        onCloseAutoFocus={(event) => {
          event.preventDefault()
          if (opener.current instanceof HTMLElement) opener.current.focus()
        }}
      >
        {target && (
          <>
            <SheetHeader>
              <SheetTitle className="text-base">{target.column.label}</SheetTitle>
              <SheetDescription className="text-xs">
                {[
                  "Движения регистра",
                  ...(target.scopeLabel ? [target.scopeLabel] : []),
                  ...columns
                    .filter((col) => {
                      const dimKey = col.refIdKey ?? col.key
                      if (!dimensions.includes(dimKey)) return false
                      return !target.aggregate || target.row[dimKey] !== undefined
                    })
                    .map((col) => `${col.label}: ${cellText(target.row, col) || "—"}`),
                  ...filters.flatMap((filter) => {
                    const value = target.query.filters?.[filter.key]
                    return filter.type === "date" && typeof value === "string" ? [`${filter.label}: ${periodText(value)}`] : []
                  }),
                ].join(" · ")}
              </SheetDescription>
            </SheetHeader>
            <DrillDownBody dimensions={dimensions} target={target} />
          </>
        )}
      </SheetContent>
    </Sheet>
  )
}

/** A bound of the period: a day of the tenant as it is, or a moment. */
function periodText(value: string): string {
  return /^\d{4}-\d{2}-\d{2}$/.test(value) ? value.split("-").reverse().join(".") : formatDateTime(value)
}

function cellText(row: JsonObject, col: ReportColumnDef): string {
  const value = row[col.key]
  if (col.type === "typed_ref") return reportReferenceLabel(row, col.key) ?? ""
  // The moment of a movement matters, not only its day.
  if (col.type === "date" && typeof value === "string") return periodText(value)
  return formatReportCell(value, col, row)
}

function totalsEqual(actual: string, expected: string): boolean {
  try {
    return new MoneyDecimal(actual).eq(expected)
  } catch {
    return actual === expected
  }
}

function DrillDownBody({ dimensions, target }: { dimensions: string[]; target: DrillDownTarget }) {
  const [movements, setMovements] = useState<ReportDrillDown | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const execution = useRef<AbortController | null>(null)

  const load = useCallback(async (loaded: ReportDrillDown | null) => {
    execution.current?.abort()
    const controller = new AbortController()
    execution.current = controller
    const read = async (offset: number) => {
      const allowedKeys = new Set(dimensions)
      if (target.column.money?.currencyId) allowedKeys.add(target.column.money.currencyId)
      const body: ReportDrillDownRequest = {
        query: target.query,
        column: target.column.key,
        row: Object.fromEntries([...allowedKeys].filter((key) => target.row[key] !== undefined).map((key) => [key, target.row[key]])),
        ...(target.aggregate ? { aggregate: true } : {}),
        offset,
      }
      const page = reportDrillDownSchema.parse(await apiFetch<JsonObject>(
        `/reports/${target.query.dataset}/drilldown`,
        { method: "POST", body: JSON.stringify(body), signal: controller.signal },
      ))
      validateReportMoney(page.items, page.columns)
      return page
    }
    try {
      let page = await read(loaded?.items.length ?? 0)
      if (loaded) {
        // Movements written since the first page shift the rest: start over.
        page = page.version === loaded.version
          ? { ...page, items: [...loaded.items, ...page.items] }
          : await read(0)
      }
      if (controller.signal.aborted) return
      setMovements(page)
      setError(null)
    } catch (e) {
      if (controller.signal.aborted) return
      setError(e instanceof Error ? e.message : "Не удалось загрузить движения.")
    }
    setLoading(false)
  }, [dimensions, target])

  useEffect(() => {
    let cancelled = false
    queueMicrotask(() => { if (!cancelled) void load(null) })
    return () => {
      cancelled = true
      execution.current?.abort()
    }
  }, [load])

  const loadMore = () => {
    setLoading(true)
    void load(movements)
  }

  const { column, row } = target
  const sum = (value: string) => formatReportCell(value, column, { ...row, [column.key]: value })
  const expectedRaw = target.expectedTotal ?? (typeof row[column.key] === "string" || typeof row[column.key] === "number" ? String(row[column.key]) : undefined)
  const totalChanged = Boolean(movements && expectedRaw !== undefined && !totalsEqual(movements.total, expectedRaw))

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 text-sm">
      {movements && movements.items.length > 0 && (
        <ScrollArea className="min-h-0 flex-1 rounded-md border">
          <Table>
            <TableHeader>
              <TableRow>
                {movements.columns.map((col) => (
                  <TableHead key={col.key} className={`whitespace-nowrap ${col.align === "right" ? "text-right" : ""}`}>{col.label}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {movements.items.map((item, index) => (
                <TableRow key={index}>
                  {movements.columns.map((col) => {
                    const page = reportCellPage(item, col)
                    const text = cellText(item, col)
                    return (
                      <TableCell key={col.key} className={`whitespace-nowrap ${col.align === "right" ? "text-right tabular-nums" : ""}`}>
                        {page ? <Link href={page} className="text-primary hover:underline">{text}</Link> : text || "—"}
                      </TableCell>
                    )
                  })}
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <ScrollBar orientation="horizontal" />
        </ScrollArea>
      )}
      {movements?.items.length === 0 && <p className="py-8 text-center text-muted-foreground">Движений нет</p>}
      {error && (
        <p role="alert" className="flex items-center gap-2 text-destructive">
          <AlertCircle className="h-4 w-4 shrink-0" />
          {error}
        </p>
      )}
      {totalChanged && expectedRaw !== undefined && (
        <p role="alert" className="flex items-center gap-2 text-warning">
          <AlertCircle className="h-4 w-4 shrink-0" />
          В отчёте {sum(expectedRaw)}: движения изменились после его формирования. Сформируйте отчёт заново.
        </p>
      )}
      <div className="flex min-h-8 flex-wrap items-center gap-x-6 gap-y-2">
        {movements && (
          <>
            <span className="font-medium">Итого: <span className="tabular-nums">{sum(movements.total)}</span></span>
            <span className="text-muted-foreground">Показано {movements.items.length} из {movements.totalItems}</span>
          </>
        )}
        {movements && movements.items.length < movements.totalItems && (
          <Button variant="outline" size="sm" onClick={loadMore} disabled={loading}>
            {loading && <Loader2 className="h-4 w-4 animate-spin" />}
            Показать ещё
          </Button>
        )}
        {!movements && loading && (
          <span role="status" className="flex items-center gap-2 text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" />
            Загрузка движений
          </span>
        )}
      </div>
    </div>
  )
}
