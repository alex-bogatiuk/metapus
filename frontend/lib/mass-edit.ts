import { z } from "zod"
import type { MetadataField } from "@/lib/schemas/metadata"
import { jsonValueSchema, type JsonObject, type JsonValue } from "@/lib/json-value"
import { mapFieldType, formatCellValue } from "@/lib/metadata-columns"
import { processingValuesKey } from "@/lib/processing-forms"
import { useTabStateStore } from "@/stores/useTabStateStore"

/** The bulk change of catalog items: the platform's processing behind «Изменить реквизиты…». */
export const MASS_EDIT_KEY = "change_catalog"
export const MASS_EDIT_URL = `/processings/${MASS_EDIT_KEY}`
export const MASS_EDIT_PERMISSION = `processing:${MASS_EDIT_KEY}:run`
/** The server keeps the outcome of every item, so it takes no more than this. */
export const MASS_EDIT_LIMIT = 1000

const itemSchema = z.object({ id: z.string(), name: z.string().default(""), version: z.number().default(0) })
const valueSchema = z.object({ field: z.string(), value: jsonValueSchema.optional() })
const paramsSchema = z.object({ catalog: z.string(), items: z.array(itemSchema), fields: z.array(valueSchema) })
export type MassEditParams = z.infer<typeof paramsSchema>
export type MassEditItem = MassEditParams["items"][number]

const cellSchema = z.object({ value: jsonValueSchema, display: z.string().optional() })
export type MassEditCell = z.infer<typeof cellSchema>
const previewSchema = z.object({
    fields: z.array(cellSchema.extend({ field: z.string(), label: z.string() })),
    rows: z.array(z.object({
        id: z.string(), version: z.number(), code: z.string(), name: z.string(), old: z.array(cellSchema),
        state: z.enum(["change", "unchanged", "problem"]), problem: z.string().optional(),
    })),
})
export type MassEditPreview = z.infer<typeof previewSchema>

export function massEditParams(values: JsonValue | undefined): MassEditParams {
    return paramsSchema.safeParse(values).data ?? { catalog: "", items: [], fields: [] }
}

export function massEditPreview(data: JsonValue | undefined): MassEditPreview | undefined {
    return previewSchema.safeParse(data).data
}

/** Puts the selection of a list into the processing's tab, in place of what it had. */
export function selectForMassEdit(catalog: string, items: { id: string; name: string }[]) {
    const tabs = useTabStateStore.getState()
    tabs.clearTab(MASS_EDIT_URL)
    tabs.set(MASS_EDIT_URL, processingValuesKey, { catalog, items: items.map(({ id, name }) => ({ id, name, version: 0 })), fields: [] })
}

/** The run takes what the preview has shown as changing, with the versions it fixed. */
export function previewedItems(preview: MassEditPreview): MassEditItem[] {
    return preview.rows.filter(row => row.state === "change").map(({ id, name, version }) => ({ id, name, version }))
}

/** A new value starts as a cleared one where that can be written, otherwise it has to be entered. */
export function initialMassEditValue(field: MetadataField): JsonObject {
    if (field.type === "boolean") return { field: field.name, value: false }
    const clearable = !field.required && (field.type === "reference" || field.type === "date" || field.type === "datetime")
    return clearable ? { field: field.name, value: null } : { field: field.name }
}

export function massEditCellText(cell: MassEditCell | undefined, field: MetadataField | undefined): string {
    if (!cell || cell.value === null || cell.value === "") return "не заполнено"
    if (cell.display) return cell.display
    if (typeof cell.value === "boolean") return cell.value ? "Да" : "Нет"
    const label = field?.enumValues?.find(option => option.value === cell.value)?.label
    if (label) return label
    // Without the item's currency a sum reads in the smallest units, as the form enters it.
    if (!field || field.type === "money" || field.type === "reference") return String(cell.value)
    return formatCellValue(cell.value, mapFieldType(field.type))
}

export type MassEditOutcome = { item: MassEditItem; state: "changed" | "skipped" | "waiting" | "untouched"; message: string }

/**
 * The outcome of every item: the journal holds the skipped ones by their
 * position, the checkpoint tells how far the run has got.
 */
export function massEditOutcomes(items: MassEditItem[], checkpoint: number, active: boolean, errors: { line: number; message: string }[]): MassEditOutcome[] {
    const skipped = new Map(errors.map(error => [error.line, error.message]))
    return items.map((item, index) => {
        const message = skipped.get(index + 1)
        if (message !== undefined) return { item, state: "skipped", message }
        if (index < checkpoint) return { item, state: "changed", message: "Изменён" }
        return active ? { item, state: "waiting", message: "Ожидает" } : { item, state: "untouched", message: "Не обработан" }
    })
}
