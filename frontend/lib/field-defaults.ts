/**
 * Default values of fields (meta:"default:<value>"): what the form puts into
 * a new record or a new table part line before the user types. The server
 * publishes them as text and checks them against the field's type.
 */

import { applyFormulas, hasFormulas } from "@/lib/formula"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import type { MetadataField } from "@/lib/schemas/metadata"

function fieldDefault(field: MetadataField): JsonValue | undefined {
    if (field.default === undefined) return undefined
    switch (field.type) {
        case "boolean": return field.default === "true"
        case "integer":
        case "number": return Number(field.default)
        // Decimals travel as text, to keep their digits.
        default: return field.default
    }
}

const blank = (value: JsonValue | undefined) => value === undefined || value === null || value === ""

/**
 * Fills the blank fields of a new record with their defaults; values already
 * there win. Calculated fields follow. Returns the same object when there is
 * nothing to fill.
 */
export function withFieldDefaults(data: JsonObject, fields: readonly MetadataField[]): JsonObject {
    const next = { ...data }
    let filled = false
    for (const field of fields) {
        const value = fieldDefault(field)
        if (value === undefined || !blank(data[field.name])) continue
        next[field.name] = value
        filled = true
    }
    if (!filled) return data
    return hasFormulas(fields) ? applyFormulas(next, fields) : next
}

/** Dates a new document by this moment (a document date has a time), unless it already has a date. */
export function withDocumentDate(data: JsonObject, fields: readonly MetadataField[]): JsonObject {
    if (!blank(data.date) || !fields.some((field) => field.name === "date")) return data
    return { ...data, date: new Date().toISOString() }
}
