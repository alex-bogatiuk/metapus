/**
 * Loading information registers from a file, the platform's processing
 * "load_register" (docs/systems/data-import.md): what its commands answer and
 * the parameters its form sends.
 */

import { z } from "zod"
import type { JsonObject, JsonValue } from "@/lib/json-value"

export const REGISTER_LOAD_KEY = "load_register"

const fieldSchema = z.object({
    column: z.string(), label: z.string(), dimension: z.boolean(), required: z.boolean(), refKey: z.string().optional(),
})
export type RegisterField = z.infer<typeof fieldSchema>

const registerSchema = z.object({ key: z.string(), label: z.string(), periodicity: z.string(), columns: z.array(fieldSchema) })
export type LoadableRegister = z.infer<typeof registerSchema>

export function loadableRegisters(data: JsonValue | undefined): LoadableRegister[] | undefined {
    return z.array(registerSchema).safeParse(data).data
}

const fileColumnSchema = z.object({ header: z.string(), column: z.string() })
export type FileColumn = z.infer<typeof fileColumnSchema>

const nullableList = <T extends z.ZodType>(item: T) => z.array(item).nullable().transform(rows => rows ?? [])
const sampleSchema = z.object({ headers: z.array(z.string()), rows: nullableList(z.array(z.string())), columns: nullableList(fileColumnSchema) })
export type RegisterSample = z.infer<typeof sampleSchema>

export function registerSample(data: JsonValue | undefined): RegisterSample | undefined {
    return sampleSchema.safeParse(data).data
}

const valuesSchema = z.object({
    register: z.string().catch(""),
    file: z.string().catch(""),
    /** Absent until the user corrects what the headers suggest. */
    columns: z.array(fileColumnSchema).optional().catch(undefined),
    mode: z.enum(["upsert", "replace"]).catch("upsert"),
    scope: z.array(z.object({ column: z.string(), value: z.string() })).catch([]),
    period: z.string().catch(""),
})
export type RegisterLoadValues = z.infer<typeof valuesSchema>

export function registerLoadValues(values: JsonObject): RegisterLoadValues {
    return valuesSchema.parse(values)
}

/** Another field for the header; a field is filled by one column, an empty one leaves the header out. */
export function mapHeader(columns: FileColumn[], header: string, column: string): FileColumn[] {
    const rest = columns.filter(item => item.header !== header && item.column !== column)
    return column ? [...rest, { header, column }] : rest
}

/** The parameters as the server takes them: the scope only of a replacement, without its blank fields. */
export function registerLoadParams(values: RegisterLoadValues, columns: FileColumn[]): JsonObject {
    const scope = values.scope.map(item => ({ column: item.column, value: item.value.trim() })).filter(item => item.value)
    return {
        register: values.register, file: values.file, columns, mode: values.mode,
        scope: values.mode === "replace" ? scope : [], period: values.period.trim(),
    }
}

/**
 * What the form still lacks. A required field is filled by a column of the
 * file, by the replaced scope or, for the period, by the period of all rows.
 */
export function registerLoadProblems(register: LoadableRegister, values: RegisterLoadValues, columns: FileColumn[]): string[] {
    const filled = new Set(columns.map(item => item.column))
    const scope = values.mode === "replace" ? values.scope.filter(item => item.value.trim()) : []
    for (const item of scope) filled.add(item.column)
    if (values.period.trim()) filled.add("period")
    const missing = register.columns.filter(field => field.required && !filled.has(field.column)).map(field => field.label)
    const problems: string[] = []
    if (missing.length > 0) problems.push(`Выберите колонки для обязательных полей: ${missing.join(", ")}.`)
    if (values.mode === "replace" && scope.length === 0) problems.push("Укажите хотя бы одно измерение области замещения.")
    if (values.mode === "replace" && register.periodicity !== "none" && !values.period.trim()) problems.push("Укажите период замещения.")
    return problems
}

const count = z.number().int().default(0)
const resultSchema = z.object({ written: count, deleted: count, wouldWrite: count, wouldDelete: count })
export type RegisterLoadResult = z.infer<typeof resultSchema>

export function registerLoadResult(data: JsonValue | undefined): RegisterLoadResult | undefined {
    return resultSchema.safeParse(data).data
}
