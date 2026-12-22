import { expect, test } from "@playwright/test"
import { isCurrentMonth, onCurrentMonth, withCurrentMonth } from "../../lib/report-period"

const period = [{ key: "from_date", type: "date" }, { key: "to_date", type: "date" }]
const now = new Date(2028, 1, 29, 23, 30)

test("a report over a period starts on the whole current month", () => {
  expect(withCurrentMonth({ item_id: "1" }, period, now)).toEqual({ item_id: "1", from_date: "2028-02-01", to_date: "2028-02-29" })
})

test("a variant of the current month moves to the month it is opened in", () => {
  const saved = { item_id: "1", from_date: "2027-12-01", to_date: "2027-12-31" }
  expect(isCurrentMonth(saved, period, new Date(2027, 11, 5))).toBe(true)
  expect(isCurrentMonth(saved, period, now)).toBe(false)
  expect(isCurrentMonth({ ...saved, to_date: "2027-12-30" }, period, new Date(2027, 11, 5))).toBe(false)
  expect(onCurrentMonth(saved, now)).toEqual({ item_id: "1", from_date: "2028-02-01", to_date: "2028-02-29" })
})

test("a period given even in part and a report without a period stay as they are", () => {
  expect(withCurrentMonth({ to_date: "2026-01-31" }, period, now)).toEqual({ to_date: "2026-01-31" })
  expect(withCurrentMonth({}, [{ key: "as_of_date", type: "date" }], now)).toEqual({})
  expect(withCurrentMonth({}, [period[0]], now)).toEqual({})
})
