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
    const read = { scope: "api", method: "GET", request: null, requestFields: null, optionalRequest: false } as const
    const routes: HTTPRouteContract[] = [
        { ...read, path: `/catalog/${makeRoute}`, response: list(make) },
        { ...read, path: `/catalog/${makeRoute}/:id`, response: make },
        { ...read, path: `/catalog/${modelRoute}`, response: list(model) },
        { ...read, path: `/catalog/${modelRoute}/:id`, response: model },
        { scope: "api", method: "POST", path: `/catalog/${modelRoute}`, request: modelDraft,
            requestFields: ["code", "name", "ownerId"], response: model, optionalRequest: false },
    ]
    registerHTTPRoutes(routes)
}
