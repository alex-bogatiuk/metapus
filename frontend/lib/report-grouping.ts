import { pairSchema } from "@/lib/schemas/filters"
import type { JsonObject } from "@/lib/json-value"
/**
 * report-grouping.ts — Pure functions for frontend grouping & totals.
 *
 * The backend returns a flat items array. This module transforms it
 * into DisplayRow[] with group headers, subtotals, and a grand total footer.
 *
 * Key design decision: grouping is done entirely on the frontend.
 * This allows users to change grouping without re-fetching data.
 * Safe for ≤5000 rows (see architecture decision #3).
 */

import { moneyTotals } from "@/lib/report-money"
import { MoneyDecimal } from "@/lib/money"
import type { DisplayRow, MoneyTotal, ReportTotalDef, ReportTotalValue } from "@/types/report-meta"

// ── Build Display Rows ──────────────────────────────────────────────────

/**
 * Transform flat items into grouped DisplayRow[] with subtotals and footer.
 *
 * @param items       - Flat array of report data rows
 * @param groupByKeys - Active grouping keys (e.g. ["counterpartyName"])
 * @param totalDefs   - Which columns to aggregate and how
 * @returns DisplayRow[] ready for ReportTable
 */
export function buildDisplayRows(
    items: JsonObject[],
    groupByKeys: string[],
    totalDefs: ReportTotalDef[],
): DisplayRow[] {
    if (items.length === 0) return []

    // No grouping — flat data rows + footer
    if (groupByKeys.length === 0) {
        const rows: DisplayRow[] = items.map((item) => ({
            kind: "data" as const,
            depth: 0,
            item,
        }))
        rows.push({
            kind: "footer",
            totals: computeTotals(items, totalDefs),
        })
        return rows
    }

    // Recursive grouping
    const rows = buildGroupLevel(items, groupByKeys, 0, totalDefs)

    // Grand total footer
    rows.push({
        kind: "footer",
        totals: computeTotals(items, totalDefs),
    })

    return rows
}

// ── Internal Helpers ────────────────────────────────────────────────────

function buildGroupLevel(
    items: JsonObject[],
    groupByKeys: string[],
    depth: number,
    totalDefs: ReportTotalDef[],
): DisplayRow[] {
    if (depth >= groupByKeys.length) {
        // Leaf level — emit data rows
        return items.map((item) => ({
            kind: "data" as const,
            depth,
            item,
        }))
    }

    const key = groupByKeys[depth]
    const groups = groupBy(items, key)
    const rows: DisplayRow[] = []

    for (const [label, groupItems] of groups) {
        const subtotals = computeTotals(groupItems, totalDefs)

        // Group header
        rows.push({
            kind: "group",
            depth,
            label: reportReferenceLabel(groupItems[0], key) ?? presentationLabel(groupItems[0], key) ?? String(label),
            count: groupItems.length,
            totals: subtotals,
        })

        // Recurse into next grouping level
        rows.push(...buildGroupLevel(groupItems, groupByKeys, depth + 1, totalDefs))

        // Subtotal row (only if there's a next group at the same level to separate)
        if (totalDefs.length > 0) {
            const groupValues: JsonObject = {}
            const sample = groupItems[0]
            for (let i = 0; i <= depth; i++) {
                const gk = groupByKeys[i]
                if (sample[gk] !== undefined) groupValues[gk] = sample[gk]
                for (const suffix of ["__name", "__number", "Display"]) {
                    if (sample[gk + suffix] !== undefined) groupValues[gk + suffix] = sample[gk + suffix]
                }
            }
            rows.push({
                kind: "subtotal",
                depth,
                totals: subtotals,
                groupValues,
            })
        }
    }

    return rows
}

/**
 * Group items by a key, preserving insertion order.
 */
function groupBy(
    items: JsonObject[],
    key: string,
): Map<string, JsonObject[]> {
    const map = new Map<string, JsonObject[]>()
    for (const item of items) {
        const pair = pairSchema.safeParse(item[key]).data
        const val = pair ? pair.refType + ":" + pair.refId : String(item[key] ?? "—")
        let group = map.get(val)
        if (!group) {
            group = []
            map.set(val, group)
        }
        group.push(item)
    }
    return map
}

/**
 * Compute aggregate totals for a set of items.
 */
function computeTotals(
    items: JsonObject[],
    totalDefs: ReportTotalDef[],
): Record<string, ReportTotalValue> {
    const result: Record<string, ReportTotalValue> = {}
    for (const def of totalDefs) {
        const total = exactTotal(items, def)
        result[def.column] = typeof total === "string" ? Number(total) : total
    }
    return result
}

/**
 * A total of the rows as the report defines it, exactly: a decimal string
 * (a count too), or for money one amount per currency. A value that is not
 * a number fails the whole report rather than being left out of the sum.
 */
export function exactTotal(items: readonly JsonObject[], def: ReportTotalDef): string | MoneyTotal[] {
    if (def.money) {
        const total = moneyTotals([...items], def)
        return typeof total === "number" ? String(total) : total
    }
    const values = items.flatMap((item) => {
        const value = item[def.column]
        if (value == null) return []
        if ((typeof value !== "string" && typeof value !== "number") || value === "") throw new Error("Некорректное числовое значение отчёта")
        const number = new MoneyDecimal(value)
        if (!number.isFinite()) throw new Error("Некорректное числовое значение отчёта")
        return [number]
    })
    const sum = () => values.reduce((a, b) => a.plus(b), new MoneyDecimal(0))
    switch (def.func) {
        case "sum":
            return sum().toFixed()
        case "count":
            return String(values.length)
        case "avg":
            return values.length > 0 ? sum().div(values.length).toDecimalPlaces(16, MoneyDecimal.ROUND_HALF_UP).toFixed() : "0"
        case "min":
            return values.length > 0 ? MoneyDecimal.min(...values).toFixed() : "0"
        case "max":
            return values.length > 0 ? MoneyDecimal.max(...values).toFixed() : "0"
    }
}

// ── Utilities ───────────────────────────────────────────────────────────

/** Extract default active groupBy keys from metadata. */
export function getDefaultGroupByKeys(
    groupByDefs: { key: string; defaultActive?: boolean }[],
): string[] {
    return groupByDefs.filter((g) => g.defaultActive).map((g) => g.key)
}

/** Sort items by column key and direction (client-side). */
export function sortItems(
    items: JsonObject[],
    column: string,
    direction: "asc" | "desc",
): JsonObject[] {
    return [...items].sort((a, b) => {
        const va = a[column]
        const vb = b[column]
        let cmp = 0
        if (typeof va === "string" && typeof vb === "string" && /^-?\d+(\.\d+)?$/.test(va) && /^-?\d+(\.\d+)?$/.test(vb)) {
            cmp = new MoneyDecimal(va).cmp(vb)
        } else if (typeof va === "number" && typeof vb === "number") {
            cmp = va - vb
        } else {
            cmp = String(va ?? "").localeCompare(String(vb ?? ""))
        }
        return direction === "desc" ? -cmp : cmp
    })
}

/**
 * A reference is grouped by its ID and labelled by its presentation: a
 * catalog's name, a document's number. An enumeration value is labelled alike.
 */
export function presentationLabel(item: JsonObject, key: string) {
    for (const suffix of ["__name", "__number"]) {
        const value = item[key + suffix]
        if (typeof value === "string" && value !== "") return value
    }
}

export function reportReferenceLabel(item: JsonObject, key: string) {
    if (!pairSchema.safeParse(item[key]).success) return
    const display = item[key + "Display"]
    if (typeof display === "object" && display && "name" in display && typeof display.name === "string") return display.name
}
