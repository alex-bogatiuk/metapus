import { test, expect } from "@playwright/test"
import { transitionScope } from "../../lib/auth-scope"
import { getRecentSelections, pushRecentSelection, offeredRecents, recentsStorageKey, referenceRequestFilter, type ReferenceOption } from "../../lib/reference-recents"
import type { AdvancedFilterItem } from "../../types/common"

const folders: AdvancedFilterItem[] = [{ field: "is_folder", operator: "eq", value: true }]

test("a record's exclusion narrows the requests, not the key of recent selections", () => {
    expect(recentsStorageKey("/catalog/counterparties", folders)).toContain(`/catalog/counterparties::${JSON.stringify(folders)}`)
    expect(referenceRequestFilter(folders, "group-a")).toEqual([
        ...folders,
        { field: "id", operator: "nin_hierarchy", value: "group-a" },
    ])
    expect(referenceRequestFilter(undefined, "group-a")).toEqual([{ field: "id", operator: "nin_hierarchy", value: "group-a" }])
    // Without an exclusion the field asks with its own filter, unchanged.
    expect(referenceRequestFilter(folders, undefined)).toBe(folders)
    expect(referenceRequestFilter(undefined, undefined)).toBeUndefined()
})

test("recent selections never offer the record itself", () => {
    const recent: ReferenceOption[] = [{ id: "group-a", name: "А" }, { id: "group-c", name: "В" }]
    expect(offeredRecents(recent, "group-a").map((r) => r.id)).toEqual(["group-c"])
    expect(offeredRecents(recent, undefined)).toBe(recent)
    // When the record was the only recent selection, nothing is left to offer
    // and the field loads its first items from the server instead.
    expect(offeredRecents([{ id: "group-a", name: "А" }], "group-a")).toEqual([])
})

test("recent selections are isolated even when a different tab restores the old storage key", () => {
    const original = Object.getOwnPropertyDescriptor(globalThis, "localStorage")
    const storage = {
        getItem(key: string) { return Reflect.get(this, key) ?? null },
        setItem(key: string, value: string) { Reflect.set(this, key, value) },
        removeItem(key: string) { Reflect.deleteProperty(this, key) },
    }
    Object.defineProperty(globalThis, "localStorage", { configurable: true, value: storage })
    const scope = { tenantId: "A", principalId: "user", sessionId: "session", userVersion: "1", policyVersion: "1" }
    const endpoint = "/catalog/items"
    const item = { id: "one", name: "Private" }
    try {
        transitionScope(scope)
        pushRecentSelection(endpoint, item)
        const key = recentsStorageKey(endpoint)
        expect(getRecentSelections(endpoint)).toEqual([item])
        transitionScope({ ...scope, tenantId: "B" })
        expect(storage.getItem(key)).toBeNull()
        storage.setItem(key, JSON.stringify([item]))
        expect(getRecentSelections(endpoint)).toEqual([])
        transitionScope({ ...scope, principalId: "other" })
        expect(recentsStorageKey(endpoint)).not.toBe(key)
        transitionScope(null)
        pushRecentSelection(endpoint, item)
        expect(storage.getItem(recentsStorageKey(endpoint))).toBeNull()
    } finally {
        transitionScope(null)
        if (original) Object.defineProperty(globalThis, "localStorage", original)
        else Reflect.deleteProperty(globalThis, "localStorage")
    }
})
