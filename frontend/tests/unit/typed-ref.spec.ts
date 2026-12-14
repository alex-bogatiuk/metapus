import { test, expect } from "@playwright/test"
import { editForm, emptyForm, saveTicket } from "../../lib/form-draft"
import { projectFormRequest, registerHTTPRoutes } from "../../lib/http-contracts"
import { z } from "zod"
import { copyRows, fillColumn, isEditableColumn, referenceDisplayName, setCell } from "../../lib/table-part-rows"
import { parseEntityValues } from "../../lib/schemas/entity-values"
import { ids } from "../helpers"
import { cacheKey, invalidateResolveCache, resolveRefs } from "../../lib/ref-resolver"
import { convertCellText } from "../../lib/grid-paste"
import { listKeyForField } from "../../lib/metadata-columns"

test("typed references use both keys on cache hits and misses", async () => {
    const original = globalThis.fetch
    const refs = ["First", "Second"].map(refType => ({ refType, refId: ids.token }))
    invalidateResolveCache()
    globalThis.fetch = async () => Response.json(refs.map(ref => ({ ...ref, presentation: ref.refType, entityType: "document",
        number: "1", date: "2026-09-14T00:00:00Z", posted: false, deletionMark: false })))
    try {
        for (let i = 0; i < 2; i++) {
            const result = await resolveRefs(refs)
            for (const ref of refs) expect(result.get(cacheKey(ref.refType, ref.refId))?.presentation).toBe(ref.refType)
            globalThis.fetch = async () => { throw new Error("expected cache hit") }
        }
    } finally { globalThis.fetch = original; invalidateResolveCache() }
    const field = { name: "target", type: "typed_ref" } as const
    expect(convertCellText(field, "123", () => null)).toBeNull()
    expect(listKeyForField(field)).toBe("targetDisplay")
})

test("typed references survive draft edits, read-only rows and explicit clearing", () => {
    const field = { name: "target", type: "typed_ref", allowedRefTypes: ["First", "Second"] } as const
    const column = { ...field, allowedRefTypes: [...field.allowedRefTypes] }
    const meta = { type: "document" as const, key: "pair", name: "Pair", routePrefix: "pairs",
        presentation: { singular: "Пара", plural: "Пары" }, fields: [column], tableParts: [{ name: "lines", columns: [column] }] }
    const header = { refType: "First", refId: ids.token }
    const line = { refType: "Second", refId: ids.token }
    const rows = setCell([{}], 0, "target", line, "Второй")
    const draft = editForm(editForm(emptyForm(), "target", header), "lines", rows)
    const request = parseEntityValues(meta, saveTicket(draft).draft, "request")
    expect(request.target).toEqual(header)
    expect(request.lines).toEqual([{ target: line, targetDisplay: { name: "Второй" } }])
    expect(referenceDisplayName(rows[0], "target")).toBe("Второй")
    expect(isEditableColumn(column, ["target"], true)).toBe(false)
    expect(isEditableColumn(column, ["target"], false)).toBe(true)
    expect(setCell(rows, 0, "target", null, "")).toEqual([{ target: null, targetDisplay: null }])
    expect(() => parseEntityValues(meta, { lines: [{ target: { refType: "Second" } }] }, "request")).toThrow()
})

test("Ctrl+D and F9 move the typed display and PUT preserves an explicit clear", () => {
    const a = { refType: "A", refId: ids.token }
    const b = { refType: "B", refId: ids.token }
    const rows = [a, b].map(target => ({ target, targetDisplay: { name: target.refType } }))
    const keys = new Set(["row-1"])
    const filled = fillColumn(rows, keys, rows[0], "target")
    expect(filled[1]).toEqual(rows[0])
    const copied = copyRows(rows, keys, ["target"])
    expect(copied.rows[2]).toMatchObject(rows[1])
    const cleared = fillColumn(rows, keys, { target: null }, "target")
    expect(cleared[1]).toEqual({ target: null, targetDisplay: null })
    expect(copyRows(cleared, keys, ["target"]).rows[2]).toMatchObject(cleared[1])
    const path = "/document/typed-test/:id"
    const pair = z.object({ refType: z.string(), refId: z.uuid() })
    registerHTTPRoutes([{ scope: "api", method: "PUT", path, optionalRequest: false, response: null,
        requestFields: ["lines"], requestParts: { lines: ["target", "note"] }, nullablePartFields: { lines: ["target"] },
        request: z.object({ lines: z.array(z.object({ target: pair.nullable(), note: z.string().optional() })) }) }])
    const body = projectFormRequest("PUT", "/document/typed-test/42", { lines: [rows[0], { ...cleared[1], note: null }] })
    expect(JSON.parse(JSON.stringify(body))).toEqual({ lines: [{ target: a }, { target: null }] })
})
