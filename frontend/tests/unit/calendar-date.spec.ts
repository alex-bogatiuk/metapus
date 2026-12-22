import { expect, test } from "@playwright/test"
import { calendarDay, parseWireDate } from "../../lib/calendar-date"
import { formatReportCell } from "../../lib/report-cell"
import { formatCellValue } from "../../lib/metadata-columns"
import { convertCellText } from "../../lib/grid-paste"

const zone = process.env.TZ
test.afterEach(() => { if (zone === undefined) delete process.env.TZ; else process.env.TZ = zone })

for (const tz of ["America/New_York", "UTC", "Europe/Moscow", "Asia/Shanghai"]) {
    test(`a calendar day stays that day in ${tz}`, () => {
        process.env.TZ = tz
        const day = parseWireDate("2026-12-31")
        expect(day && calendarDay(day)).toBe("2026-12-31")
        expect(formatReportCell("2026-12-31", { key: "day", label: "День", type: "date" })).toBe("31.12.2026")
    })
}

// The list formatter is cached for the process, so its zone is the runner's.
test("a list shows a calendar day as that day", () => {
    expect(formatCellValue("2026-12-31", "date")).toBe("31.12.2026")
})

test("text that is no date is not one", () => {
    expect(parseWireDate("")).toBeUndefined()
    expect(parseWireDate("31.12.2026")).toBeUndefined()
})

test("a pasted day fills a day and a moment", () => {
    process.env.TZ = "Europe/Moscow"
    expect(convertCellText({ name: "due", type: "date" }, "31.12.2026", () => null)).toEqual({ value: "2026-12-31" })
    expect(convertCellText({ name: "at", type: "datetime" }, "31.12.2026", () => null)).toEqual({ value: "2026-12-30T21:00:00.000Z" })
})
