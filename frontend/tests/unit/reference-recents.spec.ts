import { test, expect } from "@playwright/test"
import { offeredRecents, recentsStorageKey, referenceRequestFilter, type ReferenceOption } from "../../lib/reference-recents"
import type { AdvancedFilterItem } from "../../types/common"

const folders: AdvancedFilterItem[] = [{ field: "is_folder", operator: "eq", value: true }]

test("a record's exclusion narrows the requests, not the key of recent selections", () => {
    expect(recentsStorageKey("/catalog/counterparties", folders)).toBe(`/catalog/counterparties::${JSON.stringify(folders)}`)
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
