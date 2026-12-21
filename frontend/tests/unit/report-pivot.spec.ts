import { test, expect } from "@playwright/test"
import type { JsonObject } from "../../lib/json-value"
import { buildPivot, pivotDimensions, pivotMeasures } from "../../lib/report-pivot"
import type { ReportColumnDef, ReportTotalDef } from "../../types/report-meta"

const item: ReportColumnDef = { key: "item_id__name", label: "Номенклатура", type: "reference", refIdKey: "item_id" }
const warehouse: ReportColumnDef = { key: "warehouse_id__name", label: "Склад", type: "reference", refIdKey: "warehouse_id" }
const quantity: ReportColumnDef = { key: "quantity_closing", label: "Количество", type: "quantity" }
const amount: ReportColumnDef = {
    key: "amount_closing", label: "Сумма", type: "money",
    money: { currencyId: "currency_id", currencyCode: "currency_id__iso_code", decimalPlaces: "currency_id__decimal_places" },
}
const sum: ReportTotalDef = { column: "quantity_closing", func: "sum" }
const money: ReportTotalDef = { column: "amount_closing", func: "sum", money: amount.money }

const row = (itemId: string, name: string, warehouseId: string | null, place: string, qty: string, extra: JsonObject = {}): JsonObject => ({
    item_id: itemId, item_id__name: name, warehouse_id: warehouseId, warehouse_id__name: place, quantity_closing: qty, ...extra,
})

test("a pivot adds up every row exactly, by cell, row, column and all", () => {
    const rows = [
        row("oil", "Масло", "w1", "Основной", "12345678901234.5678"),
        row("oil", "Масло", "w1", "Основной", "0.0001"),
        row("oil", "Масло", "w2", "Дальний", "1.25"),
        row("bolt", "Болт", "w2", "Дальний", "3"),
        row("bolt", "Болт", null, "", "2"),
    ]
    const pivot = buildPivot(rows, item, warehouse, sum)
    expect(pivot.rows.map((key) => key.label)).toEqual(["Болт", "Масло"])
    // An empty value goes last, as «—».
    expect(pivot.columns?.map((key) => key.label)).toEqual(["Дальний", "Основной", "—"])
    // Beyond what a float holds, to the last place.
    expect(pivot.cell("oil", "w1")).toBe("12345678901234.5679")
    expect(pivot.cell("oil", "w2")).toBe("1.25")
    expect(pivot.cell("oil", "\u0000null")).toBeUndefined()
    expect(pivot.rowTotal("oil")).toBe("12345678901235.8179")
    expect(pivot.columnTotal("w2")).toBe("4.25")
    expect(pivot.total).toBe("12345678901240.8179")
    expect(pivot.rows.map((key) => key.value)).toEqual(["bolt", "oil"])
})

test("without a split a pivot is its rows' totals", () => {
    const pivot = buildPivot([row("oil", "Масло", "w1", "Основной", "2"), row("oil", "Масло", "w2", "Дальний", "3")], item, null, sum)
    expect(pivot.columns).toBeNull()
    expect(pivot.rowTotal("oil")).toBe("5")
    expect(pivot.total).toBe("5")
})

test("money adds up per currency, never across them", () => {
    const usd = { currency_id: "usd", currency_id__iso_code: "USD", currency_id__decimal_places: 2 }
    const jpy = { currency_id: "jpy", currency_id__iso_code: "JPY", currency_id__decimal_places: 0 }
    const rows = [
        row("oil", "Масло", "w1", "Основной", "1", { amount_closing: "1050", ...usd }),
        row("oil", "Масло", "w1", "Основной", "1", { amount_closing: "700", ...jpy }),
        row("oil", "Масло", "w2", "Дальний", "1", { amount_closing: "25", ...usd }),
    ]
    const pivot = buildPivot(rows, item, warehouse, money)
    expect(pivot.cell("oil", "w1")).toEqual([
        { currencyId: "usd", currencyCode: "USD", decimalPlaces: 2, amount: "1050" },
        { currencyId: "jpy", currencyCode: "JPY", decimalPlaces: 0, amount: "700" },
    ])
    expect(pivot.rowTotal("oil")).toEqual([
        { currencyId: "usd", currencyCode: "USD", decimalPlaces: 2, amount: "1075" },
        { currencyId: "jpy", currencyCode: "JPY", decimalPlaces: 0, amount: "700" },
    ])
})

test("a value the report cannot sum fails the pivot instead of being left out", () => {
    expect(() => buildPivot([row("oil", "Масло", "w1", "Основной", "2"), row("oil", "Масло", "w1", "Основной", "abc")], item, warehouse, sum)).toThrow()
    expect(() => buildPivot([row("oil", "Масло", "w1", "Основной", "2", { quantity_closing: true })], item, warehouse, sum)).toThrow()
})

test("an average or a count is the report's own over the rows of the cell", () => {
    const rows = [row("oil", "Масло", "w1", "Основной", "1"), row("oil", "Масло", "w1", "Основной", "2"), row("oil", "Масло", "w2", "Дальний", "6")]
    expect(buildPivot(rows, item, warehouse, { column: "quantity_closing", func: "avg" }).rowTotal("oil")).toBe("3")
    expect(buildPivot(rows, item, warehouse, { column: "quantity_closing", func: "avg" }).cell("oil", "w1")).toBe("1.5")
    expect(buildPivot(rows, item, warehouse, { column: "quantity_closing", func: "count" }).total).toBe("3")
    expect(buildPivot(rows, item, warehouse, { column: "quantity_closing", func: "max" }).columnTotal("w1")).toBe("2")
})

test("a pivot splits by what the report shows and does not total, and shows its totals", () => {
    const hidden: ReportColumnDef = { key: "lot", label: "Партия", type: "string", defaultHidden: true }
    const columns = [item, warehouse, quantity, amount, hidden]
    expect(pivotDimensions(columns, [sum, money]).map((c) => c.key)).toEqual(["item_id__name", "warehouse_id__name"])
    // The ID a reference is shown by is not a column of its own.
    const itemId: ReportColumnDef = { key: "item_id", label: "Номенклатура", type: "reference", refIdKey: "item_id" }
    expect(pivotDimensions([itemId, ...columns], [sum]).map((c) => c.key)).toEqual(["item_id__name", "warehouse_id__name"])
    expect(pivotDimensions([itemId, quantity], [sum]).map((c) => c.key)).toEqual(["item_id"])
    expect(pivotMeasures(columns, [sum, money, { column: "lot", func: "count" }]).map((m) => m.column.label)).toEqual(["Количество", "Сумма"])
})
