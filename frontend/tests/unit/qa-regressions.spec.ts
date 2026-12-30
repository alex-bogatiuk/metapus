import { expect, test } from "@playwright/test"
import { defaultImportMatchByCode } from "@/components/shared/catalog-import-dialog"
import { ApiError } from "@/lib/api/core"
import { buildDisplayRows } from "@/lib/report-grouping"
import { userProfileInfoChanged } from "@/lib/security-profile-assignment"
import { settingsSections } from "@/lib/settings-registry"
import { formatDateTimeInZone, fromZonedParts, zonedParts } from "@/lib/timezones"

test("defaultImportMatchByCode disables code matching when preview has no code column unless updateOnly", () => {
  expect(defaultImportMatchByCode([{ field: "name" }, { field: "article" }], false)).toBe(false)
  expect(defaultImportMatchByCode([{ field: "code" }, { field: "name" }], false)).toBe(true)
  expect(defaultImportMatchByCode([{ field: "name" }], true)).toBe(true)
})

test("userProfileInfoChanged returns false when only roles or security profile change", () => {
  expect(
    userProfileInfoChanged(
      { firstName: "Иван", lastName: "Менеджеров", isAdmin: false },
      { firstName: "Иван", lastName: "Менеджеров", isAdmin: false },
    ),
  ).toBe(false)
  expect(
    userProfileInfoChanged(
      { firstName: undefined, lastName: null, isAdmin: false },
      { firstName: "", lastName: "", isAdmin: false },
    ),
  ).toBe(false)
  expect(
    userProfileInfoChanged(
      { firstName: "Иван", lastName: "Менеджеров", isAdmin: false },
      { firstName: "Иван", lastName: "Менеджеров", isAdmin: true },
    ),
  ).toBe(true)
  expect(
    userProfileInfoChanged(
      { firstName: "Иван", lastName: "Менеджеров", isAdmin: false },
      { firstName: "Пётр", lastName: "Менеджеров", isAdmin: false },
    ),
  ).toBe(true)
})

test("exchangeRates CoinGecko setting filters rate-sources by source_type=coingecko", () => {
  const section = settingsSections.find((s) => s.id === "exchangeRates")
  const sourceField = section?.groups.flatMap((g) => g.fields).find((f) => f.key === "sourceId")
  expect(sourceField?.apiEndpoint).toBe("/catalog/rate-sources")
  expect(sourceField?.filter).toEqual([
    { field: "source_type", fieldType: "string", operator: "eq", value: "coingecko" },
  ])
})

test("ApiError normalizes unlocalized 403 forbidden strings to Russian copy", () => {
  const err = new ApiError(403, "Forbidden", JSON.stringify({ code: "FORBIDDEN", message: "insufficient permissions" }))
  expect(err.message).toBe("Недостаточно прав для этого действия")
  expect(err.parsedBody?.message).toBe("Недостаточно прав для этого действия")

  const roleErr = new ApiError(403, "Forbidden", JSON.stringify({ code: "FORBIDDEN", message: "insufficient role" }))
  expect(roleErr.message).toBe("Недостаточно прав для этого действия")

  const customErr = new ApiError(403, "Forbidden", JSON.stringify({ code: "FORBIDDEN", message: "Нет прав на просмотр склада" }))
  expect(customErr.message).toBe("Нет прав на просмотр склада")
})

test("fromZonedParts and zonedParts keep midnight in the tenant timezone without shifting dates", () => {
  // Tenant in UTC: 01.10.2026 00:00 must always serialize to 2026-10-01T00:00:00.000Z
  // regardless of positive/negative browser timezone offset.
  const utcMidnight = fromZonedParts({ year: 2026, month: 10, day: 1, hour: 0, minute: 0 }, "UTC")
  expect(utcMidnight.toISOString()).toBe("2026-10-01T00:00:00.000Z")
  expect(zonedParts(utcMidnight, "UTC")).toEqual({ year: 2026, month: 10, day: 1, hour: 0, minute: 0, second: 0 })
  expect(formatDateTimeInZone(utcMidnight, "UTC", { shortYear: true, separator: " " })).toBe("01.10.26 00:00")

  // Tenant in Europe/Moscow (UTC+3): 01.10.2026 00:00 is 2026-09-30T21:00:00.000Z.
  const mskMidnight = fromZonedParts({ year: 2026, month: 10, day: 1, hour: 0, minute: 0 }, "Europe/Moscow")
  expect(mskMidnight.toISOString()).toBe("2026-09-30T21:00:00.000Z")
  expect(zonedParts(mskMidnight, "Europe/Moscow")).toEqual({ year: 2026, month: 10, day: 1, hour: 0, minute: 0, second: 0 })
  expect(formatDateTimeInZone(mskMidnight, "Europe/Moscow", { shortYear: true, separator: " " })).toBe("01.10.26 00:00")

  // Tenant in America/New_York (DST EDT = UTC-4 in October): 01.10.2026 00:00 is 2026-10-01T04:00:00.000Z.
  const nyMidnight = fromZonedParts({ year: 2026, month: 10, day: 1, hour: 0, minute: 0 }, "America/New_York")
  expect(nyMidnight.toISOString()).toBe("2026-10-01T04:00:00.000Z")
  expect(zonedParts(nyMidnight, "America/New_York")).toEqual({ year: 2026, month: 10, day: 1, hour: 0, minute: 0, second: 0 })
})

test("buildDisplayRows attaches groupValues to subtotal rows for subtotal drill-down", () => {
  const rows = buildDisplayRows(
    [
      { warehouse_id: "wh-1", warehouse_id__name: "Основной склад", quantity_closing: "10" },
      { warehouse_id: "wh-1", warehouse_id__name: "Основной склад", quantity_closing: "5" },
    ],
    ["warehouse_id"],
    [{ column: "quantity_closing", func: "sum" }],
  )
  const subtotal = rows.find((r) => r.kind === "subtotal")
  expect(subtotal).toBeDefined()
  if (subtotal?.kind === "subtotal") {
    expect(subtotal.groupValues).toEqual({
      warehouse_id: "wh-1",
      warehouse_id__name: "Основной склад",
    })
  }
})
