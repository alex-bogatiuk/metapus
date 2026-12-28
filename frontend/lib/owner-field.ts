import type { JsonObject, JsonValue } from "@/lib/json-value"
import type { MetadataField } from "@/lib/schemas/metadata"
import { setCell } from "@/lib/table-part-rows"
import type { AdvancedFilterItem } from "@/types/common"

/**
 * References to a subordinate catalog whose owner another field of the header
 * holds (meta:"ref:storage_bin,ownedBy:warehouseId"), such as the bins of the
 * document's warehouse. The owner may also be a column of the same line: the
 * packages of the line's item. The picker offers the records of that owner only.
 */

/** The owner chosen in the header; an empty id while none is. */
export interface FieldOwner {
  id: string
  label: string
}

export function fieldOwner(field: Pick<MetadataField, "ownerField">, header: readonly MetadataField[], values: JsonObject): FieldOwner | undefined {
  const { ownerField } = field
  if (!ownerField) return undefined
  const value = values[ownerField]
  return { id: typeof value === "string" ? value : "", label: header.find(({ name }) => name === ownerField)?.label ?? ownerField }
}

/** Whether a column's owner is in its own line rather than in the header. */
export function ownedByLine(field: Pick<MetadataField, "ownerField">, columns: readonly { name: string }[]): boolean {
  return !!field.ownerField && columns.some(({ name }) => name === field.ownerField)
}

export function ownerFilter(owner: FieldOwner | undefined): AdvancedFilterItem[] | undefined {
  return owner?.id ? [{ field: "ownerId", operator: "eq", value: owner.id }] : undefined
}

/** Why the picker is closed: its owner is not chosen yet. */
export function ownerHint(owner: FieldOwner | undefined): string | undefined {
  return owner && !owner.id ? `Сначала заполните «${owner.label}»` : undefined
}

/** The values that belonged to the owner that has just changed, emptied: header fields and whole table parts. */
export function withoutOwned(ownerField: string, fields: readonly MetadataField[], parts: readonly { name: string; columns: readonly MetadataField[] }[], values: JsonObject): Record<string, JsonValue> {
  const emptied: Record<string, JsonValue> = {}
  // A dependent field can own other selections. Follow the whole chain
  // even when a middle field is empty or the header is in a different order.
  const owners = new Set([ownerField])
  for (const owner of owners) {
    for (const field of fields) {
      if (field.ownerField !== owner || owners.has(field.name)) continue
      owners.add(field.name)
      if (values[field.name]) emptied[field.name] = null
    }
  }
  for (const part of parts) {
    const owned = part.columns.filter((column) => column.ownerField && owners.has(column.ownerField) && !ownedByLine(column, part.columns))
    const rows = values[part.name]
    if (!owned.length || !Array.isArray(rows)) continue
    let changed = false
    const next = (rows as JsonObject[]).map((row) => owned.reduce((cells, { name }) => {
      if (!cells[name]) return cells
      changed = true
      return setCell([cells], 0, name, null, "")[0]
    }, row))
    if (changed) emptied[part.name] = next
  }
  return emptied
}
