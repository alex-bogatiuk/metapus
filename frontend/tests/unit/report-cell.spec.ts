import { expect, test } from "@playwright/test"
import { formatReportCell } from "../../lib/report-cell"
import { buildDisplayRows } from "../../lib/report-grouping"
import { buildPivot } from "../../lib/report-pivot"

const column = { key: "quantity", label: "Количество", type: "quantity" as const }
const plain = (value: string | number | null) => formatReportCell(value, column).replace(/\s/g, " ")

test("a quantity keeps every digit of its decimal text", () => {
  expect(plain("900000000000000.0001")).toBe("900 000 000 000 000,0001")
  expect(plain("900000000000000")).toBe("900 000 000 000 000")
  expect(plain("-1.25")).toBe("-1,25")
  expect(plain(0)).toBe("0")
  expect(plain("—")).toBe("—")
  expect(plain(null)).toBe("—")
})

test("an enumeration value is shown by its label in a cell, a group and a pivot", () => {
  const operation = { key: "operation", label: "Операция", type: "string" as const }
  const sale = { operation: "sale", operation__name: "Продажа", quantity: "1" }
  expect(formatReportCell(sale.operation, operation, sale)).toBe("Продажа")
  expect(formatReportCell("sale", operation, { operation: "sale" })).toBe("sale")
  expect(formatReportCell(null, operation, { operation: null })).toBe("—")

  const groups = buildDisplayRows([sale, { ...sale, quantity: "2" }], ["operation"], []).filter((row) => row.kind === "group")
  expect(groups.map((row) => [row.label, row.count])).toEqual([["Продажа", 2]])

  const pivot = buildPivot([sale], operation, null, { column: "quantity", func: "sum" })
  expect(pivot.rows).toMatchObject([{ value: "sale", label: "Продажа" }])
})
