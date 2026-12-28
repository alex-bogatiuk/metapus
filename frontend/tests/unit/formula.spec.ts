import { test, expect } from "@playwright/test"
import type { JsonObject } from "../../lib/json-value"
import type { MetadataField } from "../../lib/schemas/metadata"
import { MoneyDecimal } from "../../lib/money"
import { applyFormulas, formulaLabel, formulaScale, parseFormula, recalculateRows } from "../../lib/formula"

const evaluate = (source: string, values: Record<string, string>) =>
    parseFormula(source)!.evaluate({
        value: (name) => new MoneyDecimal(values[name]),
        sum: ({ part, field }) => new MoneyDecimal(values[`${part}.${field}`]),
    }).toString()

test("formulas compute exactly, with precedence, as the server does", () => {
    // The same cases as internal/core/formula/formula_test.go.
    const values = { quantity: "1.5", price: "1999", discount: "10", vatRate: "20" }
    expect(evaluate("quantity*price", values)).toBe("2998.5")
    expect(evaluate("quantity * price - discount", values)).toBe("2988.5")
    expect(evaluate("quantity*(price-discount)", values)).toBe("2983.5")
    expect(evaluate("-quantity + 2", values)).toBe("0.5")
    expect(evaluate("price*vatRate/100", values)).toBe("399.8")
    expect(evaluate("0.1+0.2", values)).toBe("0.3")
    expect(evaluate("price/0", values)).toBe("0")
    expect(evaluate("price/3", values)).toBe("666.3333333333333333")
    expect(evaluate("(quantity*price)*(1+vatRate/100)", values)).toBe("3598.2")
    expect(parseFormula("quantity*price + quantity")?.vars).toEqual(["quantity", "price"])
    for (const bad of ["", "quantity*", "(price", "price)", "price $ 2", "1..2",
        "avg(items.amount)", "sum(items)", "sum(items.amount", "sum(items.amount*2)", "sum(.amount)"]) expect(parseFormula(bad)).toBeNull()
})

const lineFields = [
    { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
    { name: "price", label: "Цена", type: "money" },
    { name: "discount", label: "Скидка", type: "integer" },
    { name: "amount", label: "Сумма", type: "money", readOnly: true, calc: "gross-discount" },
    { name: "gross", label: "Без скидки", type: "money", readOnly: true, calc: "quantity*price" },
    { name: "share", label: "Доля", type: "decimal", scale: 4, readOnly: true, calc: "amount/3" },
] as MetadataField[]

test("a row's calculated fields follow its inputs, in dependency order, rounded like the server", () => {
    // Mirrors TestAutoCalculatedFieldsAreTheServersAndComputedInOrder.
    // Money travels as a string of minor units, as on the wire; a result keeps that type.
    const row: JsonObject = { quantity: 1.5, price: "1999", discount: 150 }
    const next = applyFormulas(row, lineFields)
    expect(next).toEqual({ quantity: 1.5, price: "1999", discount: 150, gross: "2999", amount: "2849", share: "949.6667" })
    expect(applyFormulas(next, lineFields)).toBe(next)
    expect(applyFormulas({ quantity: 2, price: "500" }, lineFields)).toMatchObject({ amount: "1000" })
    expect(applyFormulas({ quantity: 2, price: "500", amount: 7 }, lineFields), "a number stays a number").toMatchObject({ amount: 1000 })
    expect(formulaScale(lineFields[0])).toBe(4)
    expect(formulaScale(lineFields[1])).toBe(0)
    expect(formulaLabel("quantity*price", lineFields)).toBe("Количество × Цена")
    expect(formulaLabel("gross - discount", lineFields)).toBe("Без скидки - Скидка")
})

test("a result that may be empty stays empty while a value it reads is", () => {
    // Mirrors TestAutoCalculatedPointerIsEmptyWithoutItsOperand.
    const fields = [
        { name: "book", label: "По учёту", type: "number", valueScale: 10000 },
        { name: "actual", label: "Факт", type: "number", valueScale: 10000, blank: true },
        { name: "difference", label: "Отклонение", type: "number", valueScale: 10000, blank: true, calc: "actual-book" },
    ] as MetadataField[]
    expect(applyFormulas({ book: 5, actual: 3 }, fields)).toEqual({ book: 5, actual: 3, difference: -2 })
    expect(applyFormulas({ book: 5, actual: 0 }, fields), "zero is a value").toMatchObject({ difference: -5 })
    const uncounted: JsonObject = { book: 5 }
    expect(applyFormulas(uncounted, fields)).toBe(uncounted)
    expect(applyFormulas({ book: 5, actual: null, difference: -2 }, fields), "the count is taken back").toEqual({ book: 5, actual: null, difference: null })
})

test("editable columns follow the one the user changed", () => {
    const columns = [
        { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
        { name: "price", label: "Цена", type: "money", recalc: "amount/quantity", recalcOn: ["amount"] },
        { name: "amount", label: "Сумма", type: "money", recalc: "quantity*price" },
    ] as MetadataField[]
    const line = (quantity: number | null, price: string | null, amount: string | null): JsonObject => ({ lineId: "a", quantity, price, amount })
    const recalculate = (before: JsonObject[], after: JsonObject[], accepts = (_: MetadataField) => true) =>
        recalculateRows(before, after, columns, (row, index) => String(row.lineId ?? index), accepts)
    const before = line(10, "12200", "122000")
    expect(recalculate([before], [{ ...before, quantity: 5 }])).toEqual([line(5, "12200", "61000")])
    expect(recalculate([before], [{ ...before, price: "100" }])).toEqual([line(10, "100", "1000")])
    expect(recalculate([before], [{ ...before, price: null }]), "given away").toEqual([line(10, null, "0")])
    expect(recalculate([line(3, "1", "3")], [line(3, "1", "100000")]), "the typed amount stands").toEqual([line(3, "33333", "100000")])
    // An amount typed first waits for the quantity, and the quantity does not wipe it.
    expect(recalculate([line(null, null, null)], [line(null, null, "100000")])).toEqual([line(null, null, "100000")])
    expect(recalculate([line(null, null, "100000")], [line(3, null, "100000")])).toEqual([line(3, null, "100000")])
    // A new line: pasted without an amount it gets one, pasted or copied with one it keeps it.
    expect(recalculate([], [line(2, "500", null)])).toEqual([line(2, "500", "1000")])
    expect(recalculate([], [line(3, "33333", "100000")])).toEqual([line(3, "33333", "100000")])
    // Lines without ids are known by position: a removal above must not touch the ones that stay.
    const kept: JsonObject = { quantity: 3, price: "33333", amount: "100000" }
    expect(recalculate([{ quantity: 1, price: "5", amount: "5" }, kept], [kept])[0]).toBe(kept)
    expect(recalculate([before], [{ ...before, quantity: 5 }], (column) => column.name !== "amount"), "a column the user may not write").toEqual([line(5, "12200", "122000")])
})

test("a value that belonged to the old amount or rate is cleared", () => {
    const columns = [
        { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
        { name: "price", label: "Цена", type: "money" },
        { name: "amount", label: "Сумма", type: "money", recalc: "quantity*price" },
        { name: "vatRateId", label: "Ставка", type: "reference" },
        { name: "vatAmount", label: "НДС", type: "money", clearOn: ["amount", "vatRateId"] },
    ] as MetadataField[]
    const change = (before: JsonObject[], after: JsonObject[], accepts = (_: MetadataField) => true) =>
        recalculateRows(before, after, columns, (row, index) => String(row.lineId ?? index), accepts)[0]
    const line: JsonObject = { lineId: "a", quantity: 3, price: "1000", amount: "3000", vatRateId: "r22", vatAmount: "540" }
    expect(change([line], [{ ...line, quantity: 4 }]), "through the amount").toEqual({ ...line, quantity: 4, amount: "4000", vatAmount: null })
    expect(change([line], [{ ...line, vatRateId: "r10" }])).toMatchObject({ vatAmount: null })
    expect(change([line], [{ ...line, vatAmount: "541" }]), "typed over").toMatchObject({ vatAmount: "541" })
    expect(change([line], [{ ...line, amount: "6000", vatAmount: "1081" }]), "pasted together").toMatchObject({ vatAmount: "1081" })
    expect(change([line], [{ ...line, note: "x" }]), "another column").toMatchObject({ vatAmount: "540" })
    expect(change([], [{ ...line, lineId: "b" }]), "a copied line").toMatchObject({ vatAmount: "540" })
    expect(change([line], [{ ...line, amount: "6000" }], (column) => column.name !== "vatAmount"), "not writable").toMatchObject({ vatAmount: "540" })
})

test("another item takes away the price and the VAT rate of the old one, and the amount with them", () => {
    const columns = [
        { name: "itemId", label: "Номенклатура", type: "reference" },
        { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
        { name: "price", label: "Цена", type: "money", recalc: "amount/quantity", recalcOn: ["amount"], clearOn: ["itemId"] },
        { name: "amount", label: "Сумма", type: "money", recalc: "quantity*price" },
        { name: "vatRateId", label: "Ставка", type: "reference", clearOn: ["itemId"] },
        { name: "vatAmount", label: "НДС", type: "money", clearOn: ["amount"] },
    ] as MetadataField[]
    const change = (before: JsonObject[], after: JsonObject[]) =>
        recalculateRows(before, after, columns, (row, index) => String(row.lineId ?? index), () => true)[0]
    const line: JsonObject = { lineId: "a", itemId: "filter", quantity: 2, price: "50000", amount: "100000",
        vatRateId: "r22", vatRate: { id: "r22", name: "22%" }, vatAmount: "18033" }
    // A price left out of the amount would come back: the server divides the amount by the quantity.
    expect(change([line], [{ ...line, itemId: "oil" }])).toEqual({ ...line, itemId: "oil", price: null, amount: "0", vatRateId: null, vatRate: null, vatAmount: null })
    expect(change([line], [{ ...line, itemId: "oil", quantity: 1 }]), "pasted with a quantity").toMatchObject({ price: null, amount: "0" })
    expect(change([line], [{ ...line, itemId: "oil", price: "90000" }]), "pasted with a price").toMatchObject({ price: "90000", amount: "180000" })
    expect(change([line], [{ ...line, itemId: "oil", amount: "90000" }]), "pasted with an amount").toMatchObject({ price: "45000", amount: "90000" })
    const r10 = { vatRateId: "r10", vatRate: { id: "r10", name: "10%" } }
    expect(change([line], [{ ...line, itemId: "oil", ...r10 }]), "pasted with a rate").toMatchObject({ price: null, ...r10 })
    expect(change([line], [{ ...line, itemId: "filter", quantity: 3 }]), "the same item").toMatchObject({ price: "50000", amount: "150000", vatRateId: "r22" })
    expect(change([], [{ ...line, lineId: "b" }]), "a copied line").toMatchObject({ price: "50000", amount: "100000" })
})

test("another item in an invoice takes away the VAT of the old one, and the price stays", () => {
    const columns = [
        { name: "itemId", label: "Номенклатура", type: "reference" },
        { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
        { name: "price", label: "Цена", type: "money", recalc: "amount/quantity", recalcOn: ["amount"] },
        { name: "amount", label: "Сумма", type: "money", recalc: "quantity*price" },
        { name: "vatRateId", label: "Ставка", type: "reference", clearOn: ["itemId"] },
        { name: "vatAmount", label: "НДС", type: "money", clearOn: ["amount", "vatRateId"] },
    ] as MetadataField[]
    const line: JsonObject = { lineId: "a", itemId: "filter", quantity: 2, price: "50000", amount: "100000",
        vatRateId: "r22", vatRate: { id: "r22", name: "22%" }, vatAmount: "18030" }
    const change = (after: JsonObject) => recalculateRows([line], [after], columns, (row) => String(row.lineId), () => true)[0]
    // The supplier's tax was counted by the old rate, so it goes with the rate.
    expect(change({ ...line, itemId: "oil" })).toEqual({ ...line, itemId: "oil", vatRateId: null, vatRate: null, vatAmount: null })
    expect(change({ ...line, quantity: 3 })).toMatchObject({ vatRateId: "r22", amount: "150000", vatAmount: null })
})

test("a header totals a table-part column, as the server does", () => {
    // Mirrors TestHeaderFormulasTotalTablePartColumns.
    expect(evaluate("sum(items.amount) + sum( services . amount ) - discount", { "items.amount": "5997", "services.amount": "1500", discount: "97" })).toBe("7400")
    const formula = parseFormula("sum(items.amount) + sum(items.amount) + sum(services.amount)")!
    expect(formula.sums).toEqual([{ part: "items", field: "amount" }, { part: "services", field: "amount" }])
    expect(formula.vars).toEqual([])
    expect(evaluate("sum * 2", { sum: "4" }), "a field named sum still reads as a field").toBe("8")

    const header = [
        { name: "discount", label: "Скидка", type: "money" },
        { name: "total", label: "Итого", type: "money", readOnly: true, calc: "sum(items.amount)-discount" },
    ] as MetadataField[]
    const document: JsonObject = { discount: "97", items: [{ amount: "5997" }, { amount: "1000" }, { amount: null }] }
    expect(applyFormulas(document, header)).toMatchObject({ total: "6900" })
    expect(applyFormulas({ discount: "0" }, header), "no lines yet: zero").toMatchObject({ total: "0" })
    const parts = [{ name: "items", label: "Товары", columns: lineFields }]
    expect(formulaLabel("sum(items.amount)-discount", header, parts)).toBe("Σ «Товары: Сумма» - Скидка")
})

test("packages, units and the amount follow one another", () => {
    const quantity = { type: "number", valueScale: 10000 } as const
    const columns = [
        { name: "itemId", label: "Номенклатура", type: "reference" },
        { name: "quantity", label: "Количество", ...quantity, recalc: "packages*packageRatio", recalcOn: ["packages", "packageRatio"] },
        { name: "packageId", label: "Упаковка", type: "reference", ownerField: "itemId" },
        { name: "packages", label: "Упаковок", ...quantity, recalc: "quantity/packageRatio", recalcOn: ["quantity", "packageRatio"], clearOn: ["packageId"] },
        { name: "packageRatio", label: "В упаковке", ...quantity, readOnly: true, from: "packageId.ratio" },
        { name: "price", label: "Цена", type: "money", recalc: "amount/quantity", recalcOn: ["amount"] },
        { name: "amount", label: "Сумма", type: "money", recalc: "quantity*price" },
    ] as MetadataField[]
    const change = (before: JsonObject, after: JsonObject) =>
        recalculateRows([before], [after], columns, (row) => String(row.lineId), (column) => column.name !== "packageRatio")[0]
    const boxed: JsonObject = { lineId: "a", itemId: "oil", quantity: 24, packageId: "box", package: { id: "box", name: "Коробка" }, packages: 2, packageRatio: 12, price: "100", amount: "2400" }

    expect(change(boxed, { ...boxed, packages: 3 })).toEqual({ ...boxed, packages: 3, quantity: 36, amount: "3600" })
    expect(change(boxed, { ...boxed, quantity: 18 })).toEqual({ ...boxed, quantity: 18, packages: 1.5, amount: "1800" })
    expect(change(boxed, { ...boxed, amount: "4800" }), "the amount changes the price only").toEqual({ ...boxed, amount: "4800", price: "200" })
    expect(change(boxed, { ...boxed, packages: 3, quantity: 30 }), "both typed").toMatchObject({ packages: 3, quantity: 30, amount: "3000" })

    // Another package: how many it holds is not known yet, so the quantity stays until it is.
    const waiting = change(boxed, { ...boxed, packageId: "barrel", package: { id: "barrel", name: "Бочка" } })
    expect(waiting).toMatchObject({ packageId: "barrel", quantity: 24, packages: null, packageRatio: null, amount: "2400" })
    expect(change(waiting, { ...waiting, packageRatio: 48 })).toMatchObject({ quantity: 24, packages: 0.5, amount: "2400" })
    // Packages typed before the ratio has come.
    const early = change(waiting, { ...waiting, packages: 2 })
    expect(early).toMatchObject({ packages: 2, quantity: 24 })
    expect(change(early, { ...early, packageRatio: 48 })).toMatchObject({ packages: 2, quantity: 96, amount: "9600" })
    // No package, or another item: the quantity is kept in the item's unit.
    expect(change(boxed, { ...boxed, packageId: null, package: null })).toMatchObject({ quantity: 24, packages: null, packageRatio: null, amount: "2400" })
    expect(change(boxed, { ...boxed, itemId: "bolt" })).toMatchObject({ itemId: "bolt", packageId: null, package: null, packages: null, packageRatio: null, quantity: 24 })
})
