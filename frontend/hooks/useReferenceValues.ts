"use client"

import { useEffect, useRef } from "react"
import { apiFetch } from "@/lib/api"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { resolveRefEndpoint } from "@/lib/reference-endpoint"
import type { MetadataField } from "@/lib/schemas/metadata"

const empty = (value: JsonValue | undefined) => value === undefined || value === null || value === "" || Number(value) === 0

interface Wanted { column: string; reference: string; field: string; url: string; id: string }

/** The columns that show a field of a reference (meta:"from:packageId.ratio") and wait for it. */
function wanted(rows: readonly JsonObject[], columns: readonly MetadataField[]): Wanted[] {
    const found = new Map<string, Wanted>()
    for (const { name, from } of columns) {
        const [reference, field] = from?.split(".") ?? []
        const type = columns.find((column) => column.name === reference)?.referenceType
        const endpoint = type ? resolveRefEndpoint(type) : null
        if (!endpoint || !field) continue
        for (const row of rows) {
            const id = row[reference]
            if (typeof id === "string" && id && empty(row[name])) found.set(`${name}:${id}`, { column: name, reference, field, url: `${endpoint}/${id}`, id })
        }
    }
    return [...found.values()]
}

/**
 * Fills the columns that show a field of the reference chosen in the line. A
 * value the user may not read stays empty, and the server works the line out.
 */
export function useReferenceValues(rows: JsonObject[], columns: readonly MetadataField[], enabled: boolean, onFill: (rows: JsonObject[]) => void) {
    const latest = useRef({ rows, onFill })
    useEffect(() => { latest.current = { rows, onFill } })
    const records = useRef(new Map<string, Promise<JsonObject | null>>())
    const missing = enabled ? wanted(rows, columns) : []
    const key = missing.length ? JSON.stringify(missing) : ""
    useEffect(() => {
        if (!key) return
        let live = true
        const asked = JSON.parse(key) as Wanted[]
        void Promise.all(asked.map(async (cell) => {
            let record = records.current.get(cell.url)
            if (!record) {
                record = apiFetch<JsonObject>(cell.url).catch(() => null)
                records.current.set(cell.url, record)
            }
            return { cell, value: (await record)?.[cell.field] }
        })).then((cells) => {
            if (!live) return
            const known = cells.filter(({ value }) => !empty(value))
            if (!known.length) return
            latest.current.onFill(latest.current.rows.map((row) => known.reduce((line, { cell, value }) =>
                line[cell.reference] === cell.id && empty(line[cell.column]) ? { ...line, [cell.column]: value! } : line, row)))
        })
        return () => { live = false }
    }, [key])
}
