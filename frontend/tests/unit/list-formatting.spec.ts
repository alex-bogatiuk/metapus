import { expect, test } from "@playwright/test"
import { formatCellValue } from "../../lib/metadata-columns"

test("cached cell formatters preserve locale and currency behavior", () => {
    const moment = "2026-12-21T00:00:00Z"
    expect(formatCellValue(moment, "date")).toBe(new Date(moment).toLocaleDateString("ru-RU"))
    expect(formatCellValue("2020-02-29", "date")).toBe("29.02.2020")
    expect(formatCellValue("invalid", "date")).toBe("invalid")
    for (const number of [0, -1234.5, 1234567.89, Number.NaN]) {
        expect(formatCellValue(number, "number")).toBe(number.toLocaleString("ru-RU"))
    }
    expect(formatCellValue("12345", "money", { currency: { decimalPlaces: 2, symbol: "₽" } })).toBe("123,45 ₽")
    expect(formatCellValue("-5", "money", { currency: { decimalPlaces: 2, symbol: "₽" } })).toBe("-0,05 ₽")
    expect(formatCellValue("12345", "money", { currency: { decimalPlaces: 19 } })).toBe("—")
    expect(formatCellValue("12345", "money", {})).toBe("—")
})
