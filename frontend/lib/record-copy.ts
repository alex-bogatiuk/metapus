/**
 * The values of a copy that belong to its source only (meta:"copy:false"),
 * such as the state of an order or what a payment settles: the copy starts them as a new record does.
 */

import { withFieldDefaults } from "@/lib/field-defaults"
import { isRow } from "@/lib/http-contracts"
import type { JsonObject } from "@/lib/json-value"
import type { EntityMetadata, MetadataField } from "@/lib/schemas/metadata"
import { referenceDisplayKey } from "@/lib/table-part-rows"

/** Drops the values of the fields, with the names the server resolved for them, and gives them their defaults. */
function startAnew(values: JsonObject, fields: readonly MetadataField[]): JsonObject {
    const next = { ...values }
    for (const { name } of fields) {
        delete next[name]
        delete next[name + "Display"]
        const display = referenceDisplayKey(name)
        if (display) delete next[display]
    }
    return withFieldDefaults(next, fields)
}

export function withoutSourceValues(values: JsonObject, meta: Pick<EntityMetadata, "fields" | "tableParts">): JsonObject {
    const next = startAnew(values, meta.fields.filter((field) => field.noCopy))
    for (const part of meta.tableParts ?? []) {
        if (part.noCopy) {
            delete next[part.name]
            continue
        }
        const columns = part.columns.filter((column) => column.noCopy)
        const rows = next[part.name]
        if (columns.length === 0 || !Array.isArray(rows)) continue
        next[part.name] = rows.map((row) => (isRow(row) ? startAnew(row, columns) : row))
    }
    return next
}
