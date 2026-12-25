/** What the page of a register shows of its records and sends to change one. */

import type { Column } from "@/components/shared/data-table"
import { FadeText } from "@/components/ui/fade-text"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { formatDecimal } from "@/lib/exchange-rates"
import { displayValue } from "@/lib/form-layout"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { formatCellValue, listKeyForField, mapFieldType } from "@/lib/metadata-columns"
import type { MetadataField } from "@/lib/schemas/metadata"
import { typedRefValue } from "@/lib/schemas/entity-values"
import { fieldSummaryExtractor } from "@/lib/selection-summary"
import type { RegisterRow } from "@/lib/api/registers"
import type { EntityMeta } from "@/types/metadata"

const NUMERIC = new Set(["integer", "number", "decimal", "money"])

/** The field that holds the unit of an amount, by the name metadata gives. */
function unitOf(field: MetadataField, fields: readonly MetadataField[]): MetadataField | undefined {
    return field.unitField ? fields.find((other) => other.name === field.unitField) : undefined
}

/** A stored value as text: a reference by its name, an amount in its currency. */
export function recordText(field: MetadataField, row: JsonObject, fields: readonly MetadataField[]): string {
    const value = row[field.name]
    if (value === undefined || value === null || value === "") return "—"
    if (mapFieldType(field.type) === "reference") {
        const display = row[listKeyForField(field)]
        return display && typeof display === "object" ? formatCellValue(display, "reference") : "Объект недоступен"
    }
    if (field.type === "money") {
        const unit = unitOf(field, fields)
        return formatCellValue(value, "money", { currency: unit && row[listKeyForField(unit)] })
    }
    if (NUMERIC.has(field.type)) return formatDecimal(String(value))
    return displayValue(field, value)
}

/** A document is told by the number at the end of its name; the short values leave it the room. */
function columnWidth(field: MetadataField): number | undefined {
    if (field.type === "typed_ref") return 360
    if (field.type === "enum" || field.type === "date" || NUMERIC.has(field.type)) return 120
    return undefined
}

/** Every field is a column; the register is ordered only by its period. */
export function registerColumns(fields: readonly MetadataField[]): Column<RegisterRow>[] {
    return fields.map((field) => {
        const key = listKeyForField(field)
        const unit = unitOf(field, fields)
        const summary = fieldSummaryExtractor(field, key)
        return {
            key,
            label: field.label || field.name,
            width: columnWidth(field),
            align: NUMERIC.has(field.type) ? "right" : undefined,
            sortable: field.name === "period",
            filterKey: field.name,
            kind: mapFieldType(field.type),
            summary: summary && ((row: RegisterRow) => summary(unit ? { ...row, currency: row[listKeyForField(unit)] } : row)),
            render: (row) => {
                const text = recordText(field, row, fields)
                return (
                    <FadeText
                        className="text-xs"
                        // The full text as a hint, only while the column cuts it.
                        onMouseEnter={(event) => {
                            const cell = event.currentTarget
                            cell.title = cell.dataset.overflow ? text : ""
                        }}
                    >
                        {text}
                    </FadeText>
                )
            },
        }
    })
}

/** The page of the document that wrote the record, when the reader may see that document. */
export function recorderUrl(row: JsonObject, byName: Record<string, EntityMeta>): string | undefined {
    const recorder = typedRefValue(row.recorder)
    const document = recorder && byName[recorder.refType]
    if (!document || document.type !== "document" || !row.recorderDisplay) return undefined
    return buildEntityUrlByRoute(document.routePrefix ?? document.key, "document", recorder.refId)
}

/** The stored values of a row, or the entered ones of a form, without the names shown beside them. */
export function recordPayload(values: JsonObject, fields: readonly MetadataField[]): Record<string, JsonValue> {
    return Object.fromEntries(fields.flatMap(({ name }) => {
        const value = values[name]
        return value === undefined || value === null || value === "" ? [] : [[name, value]]
    }))
}

/** The labels of the required fields that have no value. */
export function missingFields(values: JsonObject, fields: readonly MetadataField[]): string[] {
    const filled = recordPayload(values, fields)
    return fields.filter((field) => field.required && field.type !== "boolean" && !(field.name in filled))
        .map((field) => field.label || field.name)
}
