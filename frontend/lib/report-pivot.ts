import type { JsonObject, JsonValue } from "@/lib/json-value"
import { exactTotal, presentationLabel, reportReferenceLabel } from "@/lib/report-grouping"
import type { MoneyTotal, ReportColumnDef, ReportTotalDef } from "@/types/report-meta"

/**
 * A pivot of a report ("Сводная таблица"): its rows by the values of one
 * column, split by the values of another, with a total of each cell, row,
 * column and of all. It is built from every row of the report (the page
 * shows a report only whole), and each total is the report's own
 * (`exactTotal`), so a pivot's sums are the table's group totals exactly.
 */
export interface PivotKey {
    /** Tells the value from the others: the reference's ID, or the value. */
    id: string
    label: string
    /** The value as the row holds it under the column's key (refIdKey for a reference). */
    value: JsonValue
}

export type PivotValue = string | MoneyTotal[]

/** What a pivot is laid out by: the keys of its row and split columns and of its total. */
export interface PivotLayout {
    rows: string
    columns: string | null
    measure: string
}

export interface Pivot {
    rows: PivotKey[]
    /** Null without a split: one column, the total. */
    columns: PivotKey[] | null
    /** A cell's total; undefined when no row of the report falls in it. */
    cell: (row: string, column: string) => PivotValue | undefined
    rowTotal: (row: string) => PivotValue
    columnTotal: (column: string) => PivotValue
    total: PivotValue
}

const NULL_ID = "\u0000null"

/** The key a pivot reads a column's value by: the reference's ID column, else the column. */
export function pivotValueKey(column: ReportColumnDef): string {
    return column.refIdKey ?? column.key
}

function keyOf(row: JsonObject, column: ReportColumnDef): PivotKey {
    const value = row[pivotValueKey(column)] ?? null
    const shown = column.type === "typed_ref" ? reportReferenceLabel(row, column.key)
        : (column.type === "string" ? presentationLabel(row, column.key) : undefined) ?? row[column.key]
    const label = shown === null || shown === undefined || shown === "" ? "—" : String(shown)
    const id = value === null || value === "" ? NULL_ID : typeof value === "object" ? JSON.stringify(value) : String(value)
    return { id, label, value }
}

/** Values in the order a reader looks for them: by label, an empty one last; dates by date. */
function ordered(keys: Iterable<PivotKey>, column: ReportColumnDef): PivotKey[] {
    return [...keys].sort((a, b) => {
        if (a.id === NULL_ID || b.id === NULL_ID) return a.id === NULL_ID ? (b.id === NULL_ID ? 0 : 1) : -1
        if (column.type === "date") return String(a.value).localeCompare(String(b.value))
        return a.label.localeCompare(b.label, "ru", { numeric: true }) || a.id.localeCompare(b.id)
    })
}

/** Builds the pivot of the report's rows by `row`, split by `column`, of the total `measure`. */
export function buildPivot(items: readonly JsonObject[], row: ReportColumnDef, column: ReportColumnDef | null, measure: ReportTotalDef): Pivot {
    const rowKeys = new Map<string, PivotKey>()
    const columnKeys = new Map<string, PivotKey>()
    const cells = new Map<string, JsonObject[]>()
    const byRow = new Map<string, JsonObject[]>()
    const byColumn = new Map<string, JsonObject[]>()
    const add = (map: Map<string, JsonObject[]>, key: string, item: JsonObject) => {
        const list = map.get(key)
        if (list) list.push(item)
        else map.set(key, [item])
    }
    for (const item of items) {
        const r = keyOf(item, row)
        rowKeys.set(r.id, rowKeys.get(r.id) ?? r)
        add(byRow, r.id, item)
        if (!column) continue
        const c = keyOf(item, column)
        columnKeys.set(c.id, columnKeys.get(c.id) ?? c)
        add(byColumn, c.id, item)
        add(cells, `${r.id}\u0001${c.id}`, item)
    }
    const totals = new Map<string, PivotValue>()
    const totalOf = (key: string, rows: readonly JsonObject[]) => {
        let value = totals.get(key)
        if (value === undefined) {
            value = exactTotal(rows, measure)
            totals.set(key, value)
        }
        return value
    }
    // Every total is worked out now, so a value the report cannot sum fails the pivot, not one cell later.
    for (const [key, rows] of byRow) totalOf(`r${key}`, rows)
    for (const [key, rows] of byColumn) totalOf(`c${key}`, rows)
    for (const [key, rows] of cells) totalOf(`x${key}`, rows)
    const total = totalOf("all", items)
    return {
        rows: ordered(rowKeys.values(), row),
        columns: column ? ordered(columnKeys.values(), column) : null,
        cell: (r, c) => {
            const rows = cells.get(`${r}\u0001${c}`)
            return rows ? totalOf(`x${r}\u0001${c}`, rows) : undefined
        },
        rowTotal: (r) => totalOf(`r${r}`, byRow.get(r) ?? []),
        columnTotal: (c) => totalOf(`c${c}`, byColumn.get(c) ?? []),
        total,
    }
}

/**
 * The columns a pivot can split by: what the report shows and does not
 * total, with a value to tell rows apart.
 */
export function pivotDimensions(columns: readonly ReportColumnDef[], totals: readonly ReportTotalDef[]): ReportColumnDef[] {
    const totalled = new Set(totals.map((total) => total.column))
    // A reference's ID column is the reference itself, shown by its presentation.
    const ids = new Set(columns.flatMap((column) => (column.refIdKey && column.refIdKey !== column.key ? [column.refIdKey] : [])))
    return columns.filter((column) => !column.defaultHidden && !totalled.has(column.key) && !ids.has(column.key)
        && column.type !== "money" && column.type !== "quantity")
}

/** The report's totals a pivot can show, with the label of their column. */
export function pivotMeasures(columns: readonly ReportColumnDef[], totals: readonly ReportTotalDef[]): { total: ReportTotalDef; column: ReportColumnDef }[] {
    return totals.flatMap((total) => {
        const column = columns.find((c) => c.key === total.column && !c.defaultHidden)
        return column ? [{ total, column }] : []
    })
}
