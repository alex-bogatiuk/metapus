import { expect, test } from "@playwright/test"
import { formatCellValue } from "../../lib/metadata-columns"

test("cached cell formatters preserve locale and currency behavior", () => {
    for (const date of ["2026-12-21T00:00:00Z", "2020-02-29", "invalid"]) {
        expect(formatCellValue(date, "date")).toBe(new Date(date).toLocaleDateString("ru-RU"))
    }
    for (const number of [0, -1234.5, 1234567.89, Number.NaN]) {
        expect(formatCellValue(number, "number")).toBe(number.toLocaleString("ru-RU"))
    }
    expect(formatCellValue("12345", "money", { currency: { decimalPlaces: 2, symbol: "₽" } })).toBe("123,45 ₽")
    expect(formatCellValue("-5", "money", { currency: { decimalPlaces: 2, symbol: "₽" } })).toBe("-0,05 ₽")
    expect(formatCellValue("12345", "money", { currency: { decimalPlaces: 19 } })).toBe("—")
    expect(formatCellValue("12345", "money", {})).toBe("—")
})
