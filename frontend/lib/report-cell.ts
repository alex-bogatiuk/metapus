import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { parseWireDate } from "@/lib/calendar-date"
import type { JsonObject } from "@/lib/json-value"
import { presentationLabel } from "@/lib/report-grouping"
import { formatReportMoney } from "@/lib/report-money"
import { refPagePath } from "@/lib/report-ref"
import { pairSchema } from "@/lib/schemas/filters"
import type { ReportColumnDef } from "@/types/report-meta"

const quantityFormat = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 4 })

/** The text of a report cell; an amount reads its currency from the row. */
export function formatReportCell<T>(value: T, col: ReportColumnDef, row?: object): string {
    if (value === undefined || value === null) return "—"

    switch (col.type) {
        case "money": return row ? formatReportMoney(row, col) : "—"
        case "quantity": {
            // Quantities arrive as exact decimal text ("1.25") and stay exact.
            const text = String(value)
            return /^-?\d+(\.\d+)?$/.test(text) ? quantityFormat.format(text as `${number}`) : text
        }
        case "boolean":
            return value ? "✓" : "—"
        case "date":
            if (typeof value === "string") {
                return parseWireDate(value)?.toLocaleDateString("ru-RU") ?? value
            }
            return String(value)
        case "string":
            // An enumeration value comes with its label.
            return (row && presentationLabel(row as JsonObject, col.key)) ?? String(value)
        default:
            return String(value)
    }
}

/** The page of the object a reference cell names, if it has one. */
export function reportCellPage(row: JsonObject, col: ReportColumnDef): string | undefined {
    if (col.type === "typed_ref") {
        const pair = pairSchema.safeParse(row[col.key]).data
        const target = col.allowedRefTypes?.find(option => option.name === pair?.refType)
        return pair && target && (target.category === "catalog" || target.category === "document")
            ? buildEntityUrlByRoute(target.route, target.category, pair.refId) : undefined
    }
    if (col.type !== "reference") return undefined
    const id = row[col.refIdKey ?? ""]
    return refPagePath(col.refRoute, typeof id === "string" ? id : undefined, col.refCategory)
}
