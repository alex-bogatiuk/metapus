import { createElement } from "react"
import { expect, test } from "@playwright/test"
import type { Column } from "../../components/shared/data-table"
import type { JsonObject } from "../../lib/json-value"
import { listCard, nodeText, withCardKeys, type ListCardHints } from "../../lib/list-card"
import { registerStatusColors } from "../../lib/status-colors"

type Row = JsonObject & { id: string }
const column = (key: string, kind?: Column<Row>["kind"], label = key): Column<Row> => ({
    key, label, kind,
    render: (row) => createElement("span", null, row[key] === undefined || row[key] === "" ? "—" : String(row[key])),
})
const text = (row: Row, columns: Column<Row>[], hints?: ListCardHints<Row>) => {
    const card = listCard(row, columns, hints)
    const said = (field: { label?: string; content: React.ReactNode } | null) =>
        field && `${field.label ? `${field.label}: ` : ""}${nodeText(field.content)}`
    return { title: said(card.title), amount: said(card.amount), badge: said(card.badge), details: card.details.map(said), color: card.badge?.className }
}

const order = [
    column("number", "string"), column("date", "date"), column("customer", "reference"), column("total", "money"),
    column("state", "reference"), column("status", "string"),
]
const hints: ListCardHints<Row> = {
    title: ["customer", "payer", "number"], badge: "state", status: "status", statusLabel: (row) => String(row.status ?? ""),
}
const row: Row = { id: "1", number: "ЗП-1", date: "24.12.2026", customer: "Гараж 47", total: "100,00 ₽", state: "Ждёт оплату", status: "Проверочный" }

test("a document is named by its counterparty, then its number, and the badge takes the colour of the status", () => {
    registerStatusColors({ "Проверочный": "success" })
    const card = text(row, order, hints)
    expect(card).toMatchObject({ title: "Гараж 47", amount: "100,00 ₽", badge: "Ждёт оплату", details: ["ЗП-1", "24.12.2026"] })
    expect(card.color).toContain("emerald")
    // Without a state the badge is the status itself.
    expect(text({ ...row, state: "" }, order, hints)).toMatchObject({ badge: "Проверочный", details: ["ЗП-1", "24.12.2026"] })
    expect(text({ ...row, customer: "" }, order, hints)).toMatchObject({ title: "ЗП-1", details: ["24.12.2026"] })
})

test("a hidden column is not in the card, and another counterparty says who it is", () => {
    expect(text(row, order.filter(({ key }) => key !== "customer" && key !== "total"), hints)).toMatchObject({ title: "ЗП-1", amount: null })
    const columns = [column("payer", "reference", "Плательщик"), ...order]
    expect(text({ ...row, payer: "Банк" }, columns, hints).details).toEqual(["ЗП-1", "24.12.2026", "Плательщик: Банк"])
})

test("a catalog item is named by its name; values that say nothing alone are labelled, empty ones are left out", () => {
    const columns = [
        column("code", "string"), column("name", "string"), column("article", "string"), column("percent", "number", "Ставка"),
        column("isMain", "boolean", "Основная"), column("exempt", "boolean", "Без НДС"), column("validTo", "date", "Действует до"),
    ]
    expect(text({ id: "1", code: "IT-2", name: "Колодки", article: "", percent: 20, isMain: true, exempt: false, validTo: "31.12.2026" }, columns)).toEqual({
        title: "Колодки", amount: null, badge: null, color: undefined,
        details: ["IT-2", "Ставка: 20", "Основная", "Действует до: 31.12.2026"],
    })
})

test("a row without a name is told by its first text value", () => {
    const columns = [column("period", "date", "Период"), column("count", "number", "Количество"), column("item", "reference"), column("sum", "money", "Сумма")]
    expect(text({ id: "1", period: "24.12.2026", count: 5, item: "Масло", sum: "10,00 ₽" }, columns)).toMatchObject({
        title: "Масло", amount: "10,00 ₽", details: ["24.12.2026", "Количество: 5"],
    })
    expect(text({ id: "1" }, columns)).toMatchObject({ title: null, amount: null, details: [] })
})

test("a document's card starts with its counterparty, amount and status even when the table does not", () => {
    const columns = [
        { key: "number", type: "string" }, { key: "date", type: "date" }, { key: "payer", type: "reference" }, { key: "customer", type: "reference" },
        { key: "amount", type: "money" }, { key: "fee", type: "money" }, { key: "status", type: "string" },
    ]
    expect(withCardKeys(["number", "date"], columns, ["payer", "customer"], "status")).toEqual(["number", "date", "payer", "amount", "status"])
    expect(withCardKeys(["number", "customer", "fee", "status"], columns, ["payer", "customer"], "status")).toEqual(["number", "customer", "fee", "status"])
    expect(withCardKeys(["number", "date"], columns.slice(0, 2), [], "status")).toEqual(["number", "date"])
})
