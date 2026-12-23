import { test, expect } from "@playwright/test"
import {
  mapHeader, registerLoadParams, registerLoadProblems, registerLoadResult, registerLoadValues, registerSample, type LoadableRegister,
} from "../../lib/register-load"

const field = (column: string, required: boolean, dimension = false) => ({ column, label: column, dimension, required })
const register = (periodicity: string, ...columns: LoadableRegister["columns"]): LoadableRegister => ({ key: "offers", label: "Предложения", periodicity, columns })

test("a required field is filled by a column, the scope, or the period of all rows", () => {
  const rates = register("day", field("period", true), field("supplier_id", true, true), field("price", false))
  const problems = (columns: Record<string, string>, values: Parameters<typeof registerLoadValues>[0]) =>
    registerLoadProblems(rates, registerLoadValues(values), Object.entries(columns).map(([header, column]) => ({ header, column })))
  expect(problems({}, {})).toEqual(["Выберите колонки для обязательных полей: period, supplier_id."])
  expect(problems({ Дата: "period", Поставщик: "supplier_id" }, {})).toEqual([])
  expect(problems({}, { mode: "replace", scope: [{ column: "supplier_id", value: " SUP " }], period: "01.02.2026" })).toEqual([])
  // The scope counts only for a replacement, and a replacement needs its scope and period.
  expect(problems({ Дата: "period" }, { scope: [{ column: "supplier_id", value: "SUP" }] })).toEqual(["Выберите колонки для обязательных полей: supplier_id."])
  expect(problems({ Дата: "period", Поставщик: "supplier_id" }, { mode: "replace", scope: [{ column: "supplier_id", value: "  " }] })).toEqual([
    "Укажите хотя бы одно измерение области замещения.", "Укажите период замещения.",
  ])
})

test("a field is filled by one column of the file", () => {
  const columns = [{ header: "Цена", column: "price" }, { header: "Код", column: "article" }]
  expect(mapHeader(columns, "Стоимость", "price")).toEqual([{ header: "Код", column: "article" }, { header: "Стоимость", column: "price" }])
  expect(mapHeader(columns, "Цена", "")).toEqual([{ header: "Код", column: "article" }])
})

test("the server gets the scope of a replacement only, without blank fields", () => {
  const scope = [{ column: "supplier_id", value: " SUP " }, { column: "article", value: " " }]
  const params = (mode: string) => registerLoadParams(registerLoadValues({ register: "offers", file: "f", mode, scope, period: " 01.02.2026 " }), [])
  expect(params("replace")).toEqual({ register: "offers", file: "f", columns: [], mode: "replace", scope: [{ column: "supplier_id", value: "SUP" }], period: "01.02.2026" })
  expect(params("upsert")).toMatchObject({ mode: "upsert", scope: [] })
})

test("answers of the server are read with their omitted parts", () => {
  expect(registerSample({ headers: ["Код"], rows: null, columns: null })).toEqual({ headers: ["Код"], rows: [], columns: [] })
  expect(registerLoadResult({ wouldWrite: 3 })).toEqual({ written: 0, deleted: 0, wouldWrite: 3, wouldDelete: 0 })
})
