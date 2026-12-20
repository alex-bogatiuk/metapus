import { expect, test } from "@playwright/test"
import { formatReportCell } from "../../lib/report-cell"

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
