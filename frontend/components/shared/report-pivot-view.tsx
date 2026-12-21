"use client"

import { useMemo } from "react"
import { AlertCircle, ArrowRightLeft, Inbox } from "lucide-react"

import { Button } from "@/components/ui/button"
import { ScrollArea, ScrollBar } from "@/components/ui/scroll-area"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import type { DrillDownTarget } from "@/components/shared/report-drilldown-sheet"
import type { JsonObject } from "@/lib/json-value"
import { MoneyDecimal, formatRawMinor } from "@/lib/money"
import { buildPivot, pivotDimensions, pivotMeasures, pivotValueKey, type PivotKey, type PivotLayout, type PivotValue } from "@/lib/report-pivot"
import { formatSummaryNumber } from "@/lib/selection-summary"
import { cn } from "@/lib/utils"
import type { DatasetQueryRequest } from "@/types/generated/http-contracts"
import type { MoneyTotal, ReportColumnDef, ReportMeta } from "@/types/report-meta"

interface ReportPivotViewProps {
  meta: ReportMeta
  /** Every row of the report. */
  items: JsonObject[]
  columns: ReportColumnDef[]
  /** The query the rows came from; a cell's movements are read by it. */
  query: DatasetQueryRequest | null
  layout: PivotLayout | null
  onLayoutChange: (layout: PivotLayout) => void
  onDrillDown: (target: DrillDownTarget) => void
}

const NONE = "__none__"

/** A total as the pivot shows it: a quantity exactly (to 4 places for an average), money per currency. */
function valueText(value: PivotValue | undefined): string {
  if (value === undefined) return ""
  if (typeof value === "string") return formatSummaryNumber(new MoneyDecimal(value).toDecimalPlaces(4, MoneyDecimal.ROUND_HALF_UP).toFixed())
  if (value.length === 0) return "—"
  return value.map((total) => `${formatRawMinor(total.amount, total.decimalPlaces)} ${total.currencyCode}`).join("; ")
}

/** The paths a query reads a column by: its value, the ID it refers to, and its currency. */
function columnPaths(column: ReportColumnDef): string[] {
  const keys = [column.key, column.refIdKey, column.money?.currencyId, column.money?.currencyCode, column.money?.decimalPlaces]
  return keys.flatMap((key) => (key ? [key.replace(/__/g, ".")] : []))
}

/**
 * The report as a pivot: rows by one column, split by another, a total in
 * each cell, row and column and of all. Every total is the report's own over
 * every row. A sum the report explains opens its movements, as a cell of the
 * table does: the report is read again with only the pivot's columns, so the
 * cell is one of its rows.
 */
export function ReportPivotView({ meta, items, columns, query, layout, onLayoutChange, onDrillDown }: ReportPivotViewProps) {
  const totals = useMemo(() => meta.totals ?? [], [meta.totals])
  const dimensions = useMemo(() => pivotDimensions(columns, totals), [columns, totals])
  const measures = useMemo(() => pivotMeasures(columns, totals), [columns, totals])

  const rowCol = dimensions.find((c) => c.key === layout?.rows) ?? dimensions[0] ?? null
  const splitKey = layout ? layout.columns : dimensions[1]?.key ?? null
  const colCol = splitKey && splitKey !== rowCol?.key ? dimensions.find((c) => c.key === splitKey) ?? null : null
  const measure = measures.find((m) => m.column.key === layout?.measure) ?? measures[0] ?? null
  const set = (next: Partial<PivotLayout>) => {
    if (!rowCol || !measure) return
    onLayoutChange({ rows: rowCol.key, columns: colCol?.key ?? null, measure: measure.column.key, ...next })
  }

  const built = useMemo(() => {
    if (!rowCol || !measure) return null
    try {
      return { pivot: buildPivot(items, rowCol, colCol, measure.total), error: null }
    } catch (error) {
      return { pivot: null, error: error instanceof Error ? error.message : "Не удалось построить сводную таблицу" }
    }
  }, [items, rowCol, colCol, measure])

  const drill = meta.drillDown
  const canDrill = !!drill && !!query && !!measure && measure.total.func === "sum" && drill.columns.includes(measure.column.key)
    && [rowCol, colCol].every((c) => !c || drill.dimensions.includes(pivotValueKey(c)))
  const open = (keys: { column: ReportColumnDef; key: PivotKey }[], money?: MoneyTotal) => {
    if (!canDrill || !query || !measure) return
    const row: JsonObject = {}
    for (const { column, key } of keys) {
      row[pivotValueKey(column)] = key.value
      row[column.key] = key.label
    }
    const sources = measure.column.money
    if (money && sources) {
      row[sources.currencyId] = money.currencyId
      row[sources.currencyCode] = money.currencyCode
      row[sources.decimalPlaces] = money.decimalPlaces
    }
    // Only the columns of this total: the report then has the total as one of its rows.
    const select = [...new Set([...keys.map((k) => k.column), measure.column].flatMap(columnPaths))]
    onDrillDown({ query: { ...query, select, groupBy: undefined, orderBy: undefined, orderDir: undefined, limit: undefined, offset: undefined }, column: measure.column, row })
  }

  if (dimensions.length === 0 || measures.length === 0) {
    return (
      <div className="flex h-64 flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
        <Inbox className="h-8 w-8 opacity-30" />
        <p>Для сводной таблицы нужны колонка, по которой разбить строки, и итог отчёта.</p>
      </div>
    )
  }

  /** A total, as a button that opens its movements when the report explains it. */
  const total = (value: PivotValue | undefined, keys: { column: ReportColumnDef; key: PivotKey }[], strong = false) => {
    if (value === undefined) return <span className="text-muted-foreground/50">—</span>
    const label = (part: string) => `${measure!.column.label}: ${part}${keys.length ? ` (${keys.map((k) => k.key.label).join(", ")})` : ""}`
    if (!canDrill) return <span className={cn(strong && "font-semibold")}>{valueText(value)}</span>
    const parts = typeof value === "string" ? [{ text: valueText(value), money: undefined }] : value.map((money) => ({ text: valueText([money]), money }))
    return parts.map(({ text, money }, index) => (
      <span key={money?.currencyId ?? "value"}>
        {index > 0 && "; "}
        <button type="button" aria-label={`Расшифровать ${label(text)}`}
          className={cn("rounded underline decoration-primary/40 decoration-dotted underline-offset-2 hover:decoration-primary focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring", strong && "font-semibold")}
          onClick={() => open(keys, money)}>
          {text}
        </button>
      </span>
    ))
  }

  return (
    <div className="flex h-full flex-col">
      <div className="flex flex-wrap items-center gap-3 border-b border-border bg-muted/20 px-4 py-2 text-xs">
        <label className="flex items-center gap-1.5">
          <span className="text-muted-foreground">Строки:</span>
          <Select value={rowCol?.key ?? ""} onValueChange={(rows) => set({ rows, columns: colCol?.key === rows ? null : colCol?.key ?? null })}>
            <SelectTrigger className="h-7 w-44 text-xs" aria-label="Строки сводной таблицы"><SelectValue /></SelectTrigger>
            <SelectContent>
              {dimensions.map((c) => <SelectItem key={c.key} value={c.key}>{c.label}</SelectItem>)}
            </SelectContent>
          </Select>
        </label>
        <Button size="icon" variant="ghost" className="h-7 w-7" disabled={!colCol} aria-label="Поменять строки и колонки"
          title="Поменять строки и колонки" onClick={() => colCol && rowCol && set({ rows: colCol.key, columns: rowCol.key })}>
          <ArrowRightLeft className="h-3.5 w-3.5" />
        </Button>
        <label className="flex items-center gap-1.5">
          <span className="text-muted-foreground">Колонки:</span>
          <Select value={colCol?.key ?? NONE} onValueChange={(value) => set({ columns: value === NONE ? null : value })}>
            <SelectTrigger className="h-7 w-44 text-xs" aria-label="Колонки сводной таблицы"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={NONE}>Без разбиения</SelectItem>
              {dimensions.filter((c) => c.key !== rowCol?.key).map((c) => <SelectItem key={c.key} value={c.key}>{c.label}</SelectItem>)}
            </SelectContent>
          </Select>
        </label>
        <label className="flex items-center gap-1.5">
          <span className="text-muted-foreground">Значение:</span>
          <Select value={measure?.column.key ?? ""} onValueChange={(value) => set({ measure: value })}>
            <SelectTrigger className="h-7 w-52 text-xs" aria-label="Значение сводной таблицы"><SelectValue /></SelectTrigger>
            <SelectContent>
              {measures.map((m) => <SelectItem key={m.column.key} value={m.column.key}>{m.column.label}</SelectItem>)}
            </SelectContent>
          </Select>
        </label>
      </div>

      {built?.error && (
        <div className="m-4 flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive" role="alert">
          <AlertCircle className="h-4 w-4 shrink-0" />{built.error}
        </div>
      )}
      {built?.pivot && rowCol && measure && (
        <ScrollArea className="flex-1">
          <table className="w-full border-collapse text-xs" aria-label="Сводная таблица">
            <thead className="sticky top-0 z-10 bg-muted/70 backdrop-blur-xs">
              <tr className="border-b border-border">
                <th scope="col" className="sticky left-0 z-20 border-r border-border bg-muted/90 px-3 py-2 text-left font-medium text-muted-foreground whitespace-nowrap">
                  {rowCol.label}{colCol ? ` \\ ${colCol.label}` : ""}
                </th>
                {(built.pivot.columns ?? []).map((ck) => (
                  <th key={ck.id} scope="col" className="px-3 py-2 text-right font-medium text-muted-foreground whitespace-nowrap">{ck.label}</th>
                ))}
                <th scope="col" className={cn("px-3 py-2 text-right font-semibold text-foreground whitespace-nowrap", colCol && "border-l border-border bg-muted/80")}>
                  {colCol ? "Итого" : measure.column.label}
                </th>
              </tr>
            </thead>
            <tbody>
              {built.pivot.rows.map((rk) => (
                <tr key={rk.id} className="border-b border-border hover:bg-muted/30">
                  <th scope="row" className="sticky left-0 border-r border-border bg-background px-3 py-1.5 text-left font-medium whitespace-nowrap">{rk.label}</th>
                  {(built.pivot!.columns ?? []).map((ck) => (
                    <td key={ck.id} className="px-3 py-1.5 text-right font-mono tabular-nums whitespace-nowrap">
                      {total(built.pivot!.cell(rk.id, ck.id), [{ column: rowCol, key: rk }, { column: colCol!, key: ck }])}
                    </td>
                  ))}
                  <td className={cn("px-3 py-1.5 text-right font-mono tabular-nums whitespace-nowrap", colCol && "border-l border-border bg-muted/20")}>
                    {total(built.pivot!.rowTotal(rk.id), [{ column: rowCol, key: rk }], !!colCol)}
                  </td>
                </tr>
              ))}
            </tbody>
            <tfoot className="sticky bottom-0 bg-muted/70 font-semibold backdrop-blur-xs">
              <tr className="border-t-2 border-border">
                <th scope="row" className="sticky left-0 border-r border-border bg-muted/90 px-3 py-2 text-left whitespace-nowrap">Итого</th>
                {(built.pivot.columns ?? []).map((ck) => (
                  <td key={ck.id} className="px-3 py-2 text-right font-mono tabular-nums whitespace-nowrap">
                    {total(built.pivot!.columnTotal(ck.id), [{ column: colCol!, key: ck }], true)}
                  </td>
                ))}
                <td className={cn("px-3 py-2 text-right font-mono tabular-nums whitespace-nowrap", colCol && "border-l border-border bg-muted/80")}>
                  {total(built.pivot.total, [], true)}
                </td>
              </tr>
            </tfoot>
          </table>
          <ScrollBar orientation="horizontal" />
        </ScrollArea>
      )}
    </div>
  )
}
