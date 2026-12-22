import { expect, test } from "@playwright/test"
import { buildFilterItems } from "../../lib/filter-utils"

test("the inclusive period carries calendar dates unchanged across DST", () => {
    const items = buildFilterItems({
        __period__: { operator: "between", value: { from: "2025-03-29", to: "2025-03-30" } },
    }, [], "issued_at")
    expect(items).toEqual([
        { field: "issued_at", fieldType: "date", operator: "gte", value: "2025-03-29" },
        { field: "issued_at", fieldType: "date", operator: "lte", value: "2025-03-30" },
    ])
})
