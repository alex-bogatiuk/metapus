import { expect, test } from "@playwright/test"
import { buildFilterItems, periodRange } from "../../lib/filter-utils"

test("the inclusive period carries calendar dates unchanged across DST", () => {
    const items = buildFilterItems({
        __period__: { operator: "between", value: { from: "2025-03-29", to: "2025-03-30" } },
    }, [], "issued_at")
    expect(items).toEqual([
        { field: "issued_at", fieldType: "date", operator: "gte", value: "2025-03-29" },
        { field: "issued_at", fieldType: "date", operator: "lte", value: "2025-03-30" },
    ])
})

test("a period told by its meaning has the dates of the day it is read", () => {
    const at = (iso: string) => new Date(iso)
    expect(periodRange("today", at("2026-12-31T23:59:00"))).toEqual({ from: "2026-12-31", to: "2026-12-31" })
    expect(periodRange("today", at("2027-01-01T00:01:00"))).toEqual({ from: "2027-01-01", to: "2027-01-01" })
    expect(periodRange("current_month", at("2028-02-10T12:00:00"))).toEqual({ from: "2028-02-01", to: "2028-02-29" })
    // A week is from Monday to Sunday.
    expect(periodRange("current_week", at("2027-01-03T12:00:00"))).toEqual({ from: "2026-12-28", to: "2027-01-03" })
    expect(periodRange("last_month", at("2027-01-31T12:00:00"))).toEqual({ from: "2026-12-01", to: "2026-12-31" })
    expect(periodRange("last_month", at("2027-03-31T12:00:00"))).toEqual({ from: "2027-02-01", to: "2027-02-28" })
    expect(periodRange("current_quarter", at("2026-12-25T12:00:00"))).toEqual({ from: "2026-10-01", to: "2026-12-31" })
    expect(periodRange("current_year", at("2026-12-25T12:00:00"))).toEqual({ from: "2026-01-01", to: "2026-12-31" })
    expect(periodRange({ from: "2026-12-01" })).toEqual({ from: "2026-12-01" })
    expect(periodRange("toString")).toBeUndefined()
})
