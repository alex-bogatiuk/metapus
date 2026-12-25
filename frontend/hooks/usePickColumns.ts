"use client"

import { useEffect, useState } from "react"
import { apiFetch } from "@/lib/api"
import { requestObjectFields, requireHTTPContract } from "@/lib/http-contracts"
import type { JsonObject } from "@/lib/json-value"
import type { MetadataField } from "@/lib/metadata-columns"

/** What the server is asked for the pick columns of a table part. */
export interface PickColumnsSource {
    columns: MetadataField[]
    /** POST <document>/pick-columns/<part>. */
    path: string
    isNew: boolean
    /** The version of the document: a save can change what the columns show. */
    version: number
    /** Header fields that have a value: references, dates and enumerations. */
    document: JsonObject
}

interface PickAnswer {
    rows: Record<string, JsonObject>
    hidden: string[]
    notes: string[]
}

/** Items of one request; the server takes up to 200. */
const BATCH = 200
const HEADER_TYPES = new Set(["reference", "date", "datetime", "enum"])

/**
 * The header fields the columns may depend on. Text is left out, so typing it
 * asks nothing; so is what the request does not take: a read-only status, the
 * fields of an add-on.
 */
export function pickDocument(path: string, fields: readonly MetadataField[], draft: JsonObject): JsonObject {
    const accepted = requestObjectFields("POST", path, "document")
    return Object.fromEntries(fields
        .filter((field) => HEADER_TYPES.has(field.type) && accepted.includes(field.name) && draft[field.name])
        .map((field) => [field.name, draft[field.name]]))
}

/**
 * The values of a part's pick columns (AutoDocument.PickColumns) for the items
 * on the screen. A change of the header asks for all of them again, another
 * page of the catalog only for its own.
 */
export function usePickColumns(source: PickColumnsSource | undefined, itemIds: string[]) {
    const key = source ? JSON.stringify([source.path, source.isNew, source.version, source.document]) : ""
    const [loaded, setLoaded] = useState<{ key: string; asked: ReadonlySet<string> } & PickAnswer>()
    const [failed, setFailed] = useState("")
    const current = source && loaded?.key === key ? loaded : undefined
    const missing = source ? itemIds.filter((id) => !current?.asked.has(id)).slice(0, BATCH) : []
    const request = missing.length ? JSON.stringify([key, missing]) : ""

    useEffect(() => {
        if (!request || failed === request) return
        const controller = new AbortController()
        const { signal } = controller
        const [forKey, ids] = JSON.parse(request) as [string, string[]]
        const [path, isNew, , document] = JSON.parse(forKey) as [string, boolean, number, JsonObject]
        const load = async () => {
            const body = requireHTTPContract("api", "POST", path).request?.parse({ new: isNew, document, itemIds: ids })
            return apiFetch<PickAnswer>(path, { method: "POST", body: JSON.stringify(body), signal })
        }
        load()
            .then((answer) => {
                if (signal.aborted) return
                setFailed("")
                setLoaded((previous) => {
                    const kept = previous?.key === forKey ? previous : undefined
                    return { ...answer, key: forKey, rows: { ...kept?.rows, ...answer.rows }, asked: new Set([...(kept?.asked ?? []), ...ids]) }
                })
            })
            .catch(() => { if (!signal.aborted) setFailed(request) })
        return () => controller.abort()
    }, [request, failed])

    return {
        columns: source?.columns.filter((column) => !current?.hidden.includes(column.name)) ?? [],
        /** The item's values; undefined until they are known. */
        rowOf: (id: string): JsonObject | undefined => current?.asked.has(id) ? current.rows[id] ?? {} : undefined,
        notes: current?.notes ?? [],
        failed: !!request && failed === request,
        retry: () => setFailed(""),
    }
}
