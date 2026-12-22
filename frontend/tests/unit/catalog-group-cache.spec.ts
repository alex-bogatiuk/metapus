import { expect, test } from "@playwright/test"
import { transitionScope } from "../../lib/auth-scope"
import { cachedGroups, cacheGroups, groupGeneration, invalidateCatalogGroups } from "../../lib/catalog-group-cache"

test("changed identity, policy or catalog rejects completed and pending trees", () => {
    const scope = { tenantId: "A", principalId: "user", sessionId: "one", userVersion: "1", policyVersion: "1" }
    const page = { folders: [{ id: "1", name: "Private", parentId: null }], after: "more" }
    transitionScope(scope)
    try {
        for (const reset of [
            () => transitionScope({ ...scope, principalId: "other" }),
            () => transitionScope({ ...scope, principalId: "other", policyVersion: "2" }),
            invalidateCatalogGroups,
        ]) {
            const generation = groupGeneration()
            cacheGroups("items", generation, page)
            expect(cachedGroups("items")).toBe(page)
            reset()
            cacheGroups("items", generation, page)
            expect(cachedGroups("items")).toBeUndefined()
        }
    } finally { transitionScope(null) }
})
