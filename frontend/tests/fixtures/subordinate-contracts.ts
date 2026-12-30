import { z } from "zod"
import { registerHTTPRoutes } from "@/lib/http-contracts"
import type { HTTPRouteContract } from "@/lib/http-contract-types"

export const makeRoute = "subordinate-test-makes"
export const modelRoute = "subordinate-test-models"
const draft = z.strictObject({ code: z.string().optional(), name: z.string().min(1) })
const make = draft.extend({ id: z.uuid(), version: z.int(), deletionMark: z.boolean() })
const modelDraft = draft.extend({ ownerId: z.uuid() })
const model = make.extend({
    ownerId: z.uuid(),
    owner: z.object({ id: z.uuid(), name: z.string(), code: z.string() }).optional(),
})
const list = (item: typeof make | typeof model) => z.object({
    items: z.array(item), totalCount: z.int().nullable(), hasMore: z.boolean(), hasPrev: z.boolean(),
})

export function registerSubordinateTestContracts() {
    const read = { scope: "api", method: "GET", request: null, requestFields: null } as const
    const pair = z.object({ refType: z.string(), refId: z.uuid() }).nullable()
    const pairDraft = draft.extend({ target: pair, single: pair, refId: z.uuid().nullable().optional(), version: z.int() })
    const pairRow = pairDraft.extend({ id: z.uuid(), deletionMark: z.boolean() })
    const display = z.object({ id: z.uuid(), name: z.string(), typeLabel: z.string() }).optional()
    const line = z.object({ lineId: z.uuid().optional(), target: pair.optional(), quantity: z.number().optional() })
    const orderDraft = z.object({ version: z.int(), description: z.string(), target: pair, lines: z.array(line) })
    const order = orderDraft.extend({ id: z.uuid(), number: z.string(), date: z.string(), posted: z.boolean(), deletionMark: z.boolean(),
        targetDisplay: display, lines: z.array(line.extend({ lineNo: z.int(), targetDisplay: display })) })
    const orderPath = "/document/typed-order"
    const routes: HTTPRouteContract[] = [
        { ...read, path: orderPath, response: z.object({ items: z.array(order), totalCount: z.int(), hasMore: z.boolean(), hasPrev: z.boolean() }) },
        { ...read, path: orderPath + "/:id", response: order },
        { ...read, path: orderPath + "/:id/movements", response: z.object({ count: z.int(), movements: z.array(z.json()) }) },
        { ...read, method: "PUT", path: orderPath + "/:id", request: orderDraft, response: order,
            requestFields: ["version", "description", "target", "lines"], requestParts: { lines: ["lineId", "target", "quantity"] },
            nullablePartFields: { lines: ["target"] } },
        { ...read, path: "/catalog/typed-pairs", response: z.object({items:z.array(pairRow.extend({targetDisplay:display})), totalCount:z.int(), hasMore:z.boolean(), hasPrev:z.boolean()}) },
        { ...read, path: "/catalog/typed-pairs/:id", response: pairRow },
        { ...read, method: "PUT", path: "/catalog/typed-pairs/:id", request: pairDraft,
            requestFields: ["name", "code", "target", "single", "version"], response: pairRow },
        { ...read, path: `/catalog/${makeRoute}`, response: list(make) },
        { ...read, path: `/catalog/${makeRoute}/:id`, response: make },
        { ...read, path: `/catalog/${modelRoute}`, response: list(model) },
        { ...read, path: `/catalog/${modelRoute}/:id`, response: model },
        { scope: "api", method: "POST", path: `/catalog/${modelRoute}`, request: modelDraft,
            requestFields: ["code", "name", "ownerId"], response: model },
    ]
    registerHTTPRoutes(routes)
}
