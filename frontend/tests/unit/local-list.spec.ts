import { expect, test } from "@playwright/test"
import { localListPage, type LocalListValues } from "../../lib/local-list"

interface Row { name: string; status: string; createdAt: number }
const rows: Row[] = [
  { name: "Правило 10", status: "Активно", createdAt: 3 },
  { name: "правило 2", status: "Отключено", createdAt: 1 },
  { name: "Отчёт", status: "Активно", createdAt: 20 },
]
const values: LocalListValues<Row> = { name: (r) => r.name, status: (r) => r.status, createdAt: (r) => r.createdAt }
const names = (params?: Parameters<typeof localListPage>[1]) => localListPage(rows, params, values).items.map((r) => r.name)

test("an empty query keeps the server's order", () => {
  expect(names()).toEqual(["Правило 10", "правило 2", "Отчёт"])
  expect(names({ search: "  " })).toEqual(["Правило 10", "правило 2", "Отчёт"])
  expect(names({ orderBy: "unknown" })).toEqual(["Правило 10", "правило 2", "Отчёт"])
})

test("the search looks through every text column, not through numbers", () => {
  expect(names({ search: "ПРАВИЛО" })).toEqual(["Правило 10", "правило 2"])
  expect(names({ search: "отключ" })).toEqual(["правило 2"])
  expect(names({ search: "20" })).toEqual([])
  expect(localListPage(rows, { search: "нет такого" }, values)).toEqual({ items: [], totalCount: 0, hasMore: false, hasPrev: false })
})

test("rows are sorted by the column of orderBy and the source is left alone", () => {
  expect(names({ orderBy: "name" })).toEqual(["Отчёт", "правило 2", "Правило 10"])
  expect(names({ orderBy: "-name" })).toEqual(["Правило 10", "правило 2", "Отчёт"])
  expect(names({ orderBy: "-created_at" })).toEqual(["Отчёт", "Правило 10", "правило 2"])
  expect(rows[0].name).toBe("Правило 10")
})
