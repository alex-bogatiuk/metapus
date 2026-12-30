import { expect, test, type Page } from "@playwright/test"
import { jsonObjectSchema, type JsonObject } from "../lib/json-value"
import { commonAPIResponse, erpUser, ids, installSession, json, press } from "./helpers"

// The trade reports over registers: the «Отчёты» section lists only the
// reports the user may read; a report shows references by their
// presentation, quantities as exact decimals, and opens the referenced
// document from its number.
const reportKey = "trade-stock-balances"
const reportPath = `/api/v1/reports/${reportKey}`
const quantity = (key: string, label: string) => ({ key, name: key, label, type: "quantity", kind: "measure", sortable: true })
const metadata: JsonObject = {
  key: reportKey, name: "Остатки и обороты запасов",
  filters: [{ key: "from_date", type: "date", label: "Начало периода" }, { key: "to_date", type: "date", label: "Конец периода" }],
  columns: [
    { key: "item_id__name", label: "Номенклатура", type: "reference", refIdKey: "item_id", refRoute: "item", refCategory: "catalog" },
    { key: "customer_order_id__number", label: "Заказ покупателя", type: "reference", refIdKey: "customer_order_id", refRoute: "customer-order", refCategory: "document" },
    { key: "quantity_receipt", label: "Количество: приход", type: "quantity", align: "right", sortable: true },
    { key: "quantity_closing", label: "Количество: конечный остаток", type: "quantity", align: "right", sortable: true },
  ],
  groupBy: [{ key: "item_id", label: "Номенклатура" }, { key: "customer_order_id", label: "Заказ покупателя" }],
  totals: [{ column: "quantity_receipt", func: "sum" }, { column: "quantity_closing", func: "sum" }],
  exportFormats: ["csv", "xlsx"],
  drillDown: { columns: ["quantity_receipt", "quantity_closing"], dimensions: ["item_id", "customer_order_id"] },
  availableFields: [
    { key: "item_id", name: "item_id", label: "Номенклатура", type: "ref", kind: "dimension", refRoute: "item", refCategory: "catalog", refPresentation: "name" },
    { key: "customer_order_id", name: "customer_order_id", label: "Заказ покупателя", type: "ref", kind: "dimension", refRoute: "customer-order", refCategory: "document", refPresentation: "number" },
    quantity("quantity_receipt", "Количество: приход"),
    quantity("quantity_closing", "Количество: конечный остаток"),
  ],
}
async function openGrouping(page: Page) {
  await page.getByRole("button", { name: "Настроить", exact: true }).click()
  await page.getByRole("menuitem", { name: /^Группировка/ }).click()
}
const nilOrder = "00000000-0000-0000-0000-000000000000"
const rows = [
  { item_id: ids.token, item_id__name: "Масло 5W-30", customer_order_id: ids.adjustment, customer_order_id__number: "ЗК-020", quantity_receipt: "10", quantity_closing: "1.25" },
  { item_id: ids.wallet, item_id__name: "Колодки", customer_order_id: nilOrder, customer_order_id__number: "", quantity_receipt: "5", quantity_closing: "4.0001" },
]

let exported: JsonObject | undefined

async function setup(page: Page, permissions: string[], onQuery: (body: JsonObject) => void = () => {}) {
  exported = undefined
  await installSession(page)
  await page.route("**/api/v1/**", async route => {
    const url = new URL(route.request().url())
    if (url.pathname === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
    const common = commonAPIResponse(url.pathname)
    if (common !== undefined) return json(route, common)
    if (url.pathname === `${reportPath}/metadata`) return json(route, metadata)
    if (url.pathname.includes("variants")) return json(route, [])
    if (url.pathname === reportPath && route.request().method() === "POST") {
      onQuery(jsonObjectSchema.parse(route.request().postDataJSON()))
      return json(route, { items: rows, totalItems: rows.length, truncated: false })
    }
    if (url.pathname === `${reportPath}/export`) {
      exported = jsonObjectSchema.parse(route.request().postDataJSON())
      return route.fulfill({ contentType: "text/csv", headers: { "Content-Disposition": 'attachment; filename="report.csv"' }, body: "item\n" })
    }
    if (url.pathname.startsWith("/api/v1/document/customer-order/")) return route.fulfill({ status: 404, json: { code: "NOT_FOUND", message: "not found" } })
    return json(route, {})
  })
}

test("the areas of work list the trade reports the user may read", async ({ page }) => {
  await setup(page, [`report:${reportKey}:read`, "report:trade-customer-settlements:read"])
  await page.goto("/")
  await page.getByRole("button", { name: "Деньги", exact: true }).click()
  await expect(page.getByRole("link", { name: "Расчёты с покупателями" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Продажи", exact: true })).toHaveCount(0)
  await page.getByRole("button", { name: "Закупки и склад", exact: true }).click()
  await expect(page.getByRole("link", { name: "Продажи", exact: true })).toHaveCount(0)
  await page.getByRole("link", { name: "Остатки и обороты запасов" }).click()
  await expect(page).toHaveURL(new RegExp(`/reports/${reportKey}$`))
  await expect(page.getByRole("heading", { name: "Остатки и обороты запасов" })).toBeVisible()
})

test("a register report shows presentations and exact quantities and opens the order", async ({ page }) => {
  test.setTimeout(60_000)
  let query: JsonObject | undefined
  await setup(page, [`report:${reportKey}:read`], body => { query = body })
  await page.goto(`/reports/${reportKey}`)
  await expect(page.getByRole("heading", { name: "Остатки и обороты запасов" })).toBeVisible()
  await expect(page.getByRole("textbox", { name: "Начало периода" })).toBeVisible()
  await expect(page.getByRole("textbox", { name: "Конец периода" })).toBeVisible()
  await page.getByRole("button", { name: "Сформировать", exact: true }).click()
  await expect.poll(() => query?.select).toEqual(["item_id.name", "item_id", "customer_order_id.number", "customer_order_id", "quantity_receipt", "quantity_closing"])

  const oil = page.getByRole("row").filter({ hasText: "Масло 5W-30" })
  await expect(oil).toContainText("ЗК-020")
  await expect(oil).toContainText("1,25")
  await expect(page.getByRole("row").filter({ hasText: "Колодки" })).toContainText("4,0001")
  const footer = page.getByRole("row").filter({ hasText: "Итого" }).last()
  await expect(footer).toContainText("15")
  await expect(footer).toContainText("5,2501")

  await page.getByRole("row").filter({ hasText: "Колодки" }).getByRole("cell").nth(1).dblclick({ delay: 50 })
  await expect(page).toHaveURL(new RegExp(`/reports/${reportKey}\\?`), { timeout: 1000 })
  await openGrouping(page)
  await page.getByRole("menuitemcheckbox", { name: "Заказ покупателя" }).click()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("menu")).toHaveCount(0)
  await expect(page.getByRole("row").filter({ hasText: "ЗК-020" }).first()).toBeVisible()
  const download = page.waitForEvent("download")
  await page.getByRole("button", { name: "Экспорт", exact: true }).click()
  await download
  expect(exported?.exportGroupBy).toEqual(["customer_order_id"])

  await oil.getByRole("cell", { name: "ЗК-020" }).dblclick({ delay: 50 })
  // The development server compiles the document page on first use.
  await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${ids.adjustment}$`), { timeout: 30_000 })
})

// The server's answer to a drill-down: 250 movements in two pages.
const movementColumns = jsonObjectSchema.array().parse([
  { key: "period", label: "Период", type: "date" },
  { key: "recorder", label: "Регистратор", type: "typed_ref", allowedRefTypes: [{ name: "GoodsReceipt", label: "Поступление товаров", category: "document", route: "goods-receipt" }] },
  { key: "warehouse_id__name", label: "Склад", type: "reference", refIdKey: "warehouse_id", refRoute: "warehouse", refCategory: "catalog" },
  { key: "quantity_receipt", label: "Количество: приход", type: "quantity", align: "right" },
])
const movement = (number: number) => ({
  period: "2026-02-10T09:00:00Z", warehouse_id: ids.network, warehouse_id__name: "Основной склад", quantity_receipt: "0.04",
  recorder: { refType: "GoodsReceipt", refId: ids.adjustment }, recorderDisplay: { id: ids.adjustment, typeLabel: "Поступление товаров", name: `Поступление товаров ПТ-${number}` },
})

async function setupDrillDown(page: Page, answer: (offset: number) => JsonObject = offset => ({
  columns: movementColumns, items: Array.from({ length: Math.min(200, 250 - offset) }, (_, i) => movement(offset + i + 1)), totalItems: 250, total: "10", version: "1",
}), routes: () => Promise<void> = async () => {}) {
  const queries: JsonObject[] = []
  const drills: JsonObject[] = []
  await setup(page, [`report:${reportKey}:read`], body => { queries.push(body) })
  await page.route(`**${reportPath}/drilldown`, async route => {
    const body = jsonObjectSchema.parse(route.request().postDataJSON())
    drills.push(body)
    return json(route, answer(Number(body.offset)))
  })
  await routes()
  await page.goto(`/reports/${reportKey}?f.from_date=2026-02-01&f.to_date=2026-02-28`)
  const receipt = page.getByRole("row").filter({ hasText: "Масло 5W-30" }).getByRole("button", { name: "10", exact: true })
  await expect(receipt).toBeVisible()
  return { queries, drills, receipt }
}

const periodStart = (page: Page) => page.getByRole("textbox", { name: "Начало периода" })

test("a new report starts on the current month, a link keeps its own period", async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-02-10T09:00:00"))
  const queries: JsonObject[] = []
  await setup(page, [`report:${reportKey}:read`], body => { queries.push(body) })
  await page.goto(`/reports/${reportKey}`)
  await expect(periodStart(page)).toHaveValue("01.02.2026")
  await expect(page.getByRole("textbox", { name: "Конец периода" })).toHaveValue("28.02.2026")
  await page.getByRole("button", { name: "Сформировать", exact: true }).click()
  await expect.poll(() => queries.map(query => query.filters)).toEqual([{ from_date: "2026-02-01", to_date: "2026-02-28" }])

  // An open end means all time on that side.
  await page.goto(`/reports/${reportKey}?f.from_date=2025-01-01`)
  await expect(periodStart(page)).toHaveValue("01.01.2025")
  await expect(page.getByRole("textbox", { name: "Конец периода" })).toHaveValue("")
  await expect.poll(() => queries.at(-1)?.filters).toEqual({ from_date: "2025-01-01" })
})

test("the setup menu stays open while several columns are chosen", async ({ page }) => {
  await setup(page, [`report:${reportKey}:read`])
  await page.goto(`/reports/${reportKey}?f.from_date=2026-02-01&f.to_date=2026-02-28`)
  await expect(page.getByRole("columnheader", { name: "Заказ покупателя" })).toBeVisible()
  await page.getByRole("button", { name: "Настроить", exact: true }).click()
  await expect(page.getByRole("menuitem", { name: /^Поля/ })).toBeVisible()
  await page.getByRole("menuitem", { name: /^Колонки/ }).click()
  await page.getByRole("menuitemcheckbox", { name: "Заказ покупателя" }).click()
  await page.getByRole("menuitemcheckbox", { name: "Количество: приход" }).click()
  await expect(page.getByRole("menuitemcheckbox", { name: "Количество: приход" })).not.toBeChecked()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("menu")).toHaveCount(0)
  await expect(page.getByRole("columnheader", { name: "Заказ покупателя" })).toHaveCount(0)
  await expect(page.getByRole("columnheader", { name: "Количество: приход" })).toHaveCount(0)
})

test("a date being typed stays when the report arrives", async ({ page }) => {
  await setup(page, [`report:${reportKey}:read`])
  let answer!: () => void
  const answered = new Promise<void>(resolve => { answer = resolve })
  await page.route(`**${reportPath}`, async route => { await answered; await route.fallback() })
  await page.goto(`/reports/${reportKey}?f.from_date=2026-02-01&f.to_date=2026-02-28`)
  const from = periodStart(page)
  await expect(from).toHaveValue("01.02.2026")
  await from.fill("15.02.2026")
  answer()
  await expect(page.getByRole("row").filter({ hasText: "Масло 5W-30" })).toBeVisible()
  await expect(from).toHaveValue("15.02.2026")
  await from.press("Tab")
  await expect(from).toHaveValue("15.02.2026")
})

test.describe("west of Greenwich", () => {
  test.use({ timezoneId: "America/New_York" })
  test("a report shows the day it was asked for", async ({ page }) => {
    const queries: JsonObject[] = []
    await setup(page, [`report:${reportKey}:read`], body => { queries.push(body) })
    await page.goto(`/reports/${reportKey}?f.from_date=2026-02-01&f.to_date=2026-02-28`)
    const from = periodStart(page)
    await expect(from).toHaveValue("01.02.2026")
    // Leaving the field unchanged must not move the day either.
    await from.focus()
    await from.press("Tab")
    await expect(from).toHaveValue("01.02.2026")
    await expect(page.getByRole("row").filter({ hasText: "Масло 5W-30" })).toBeVisible()
    await page.getByRole("button", { name: "Сформировать" }).click()
    await expect.poll(() => queries.length).toBe(2)
    expect(queries[1].filters).toEqual({ from_date: "2026-02-01", to_date: "2026-02-28" })
  })
})

test("a sum opens the movements of the report as it was formed, page by page", async ({ page }) => {
  const { queries, drills, receipt } = await setupDrillDown(page)
  // The filters are edited, but the report is not formed again.
  const from = page.getByRole("textbox", { name: "Начало периода" })
  await from.fill("15.02.2026")
  await from.press("Tab")
  await expect(from).toHaveValue("15.02.2026")

  await receipt.click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await receipt.dblclick({ delay: 50 })
  const sheet = page.getByRole("dialog", { name: "Количество: приход" })
  await expect(sheet).toContainText("Номенклатура: Масло 5W-30 · Заказ покупателя: ЗК-020 · Начало периода: 01.02.2026 · Конец периода: 28.02.2026")
  await expect(sheet.getByText("Показано 200 из 250")).toBeVisible()
  await expect(sheet.getByText("Итого: 10")).toBeVisible()
  expect(drills).toEqual([{ query: queries[0], column: "quantity_receipt", row: { item_id: ids.token, customer_order_id: ids.adjustment }, offset: 0 }])
  expect(jsonObjectSchema.parse(drills[0].query).filters).toEqual({ from_date: "2026-02-01", to_date: "2026-02-28" })

  const first = sheet.getByRole("row").nth(1)
  await expect(first).toContainText("Поступление товаров ПТ-1")
  await expect(first).toContainText("0,04")
  await expect(first.getByRole("link", { name: "Основной склад" })).toHaveAttribute("href", new RegExp(`${ids.network}$`))
  await expect(first.getByRole("link", { name: "Поступление товаров ПТ-1" })).toHaveAttribute("href", `/documents/goods-receipts/${ids.adjustment}`)
  await expect(first).toBeInViewport({ ratio: 1 })

  await sheet.getByRole("button", { name: "Показать ещё" }).click()
  await expect(sheet.getByText("Показано 250 из 250")).toBeVisible()
  await expect(sheet.getByRole("row")).toHaveCount(251)
  await expect(sheet.getByRole("button", { name: "Показать ещё" })).toHaveCount(0)
  expect(drills.map(body => body.offset)).toEqual([0, 200])
  await expect(sheet.getByRole("alert")).toHaveCount(0)
})

test("a report cell opens only when both clicks land on it", async ({ page }) => {
  const { drills, receipt } = await setupDrillDown(page)
  const oil = page.getByRole("row").filter({ hasText: "Масло 5W-30" })
  await press(page, page.getByRole("heading", { name: "Остатки и обороты запасов" }), 1)
  await press(page, oil.getByRole("cell", { name: "ЗК-020" }), 2)
  await press(page, oil.getByRole("cell", { name: "ЗК-020" }), 1)
  await press(page, receipt, 2)
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await receipt.dblclick({ delay: 50 })
  await expect(page.getByRole("dialog", { name: "Количество: приход" })).toBeVisible()
  expect(new URL(page.url()).pathname).toBe(`/reports/${reportKey}`)
  expect(drills).toHaveLength(1)
})

test("movements open and close from the keyboard", async ({ page }) => {
  const { receipt } = await setupDrillDown(page)
  await receipt.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("dialog", { name: "Количество: приход" })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(receipt).toBeFocused()
})

test("movements written after the report was formed are told", async ({ page }) => {
  let total = "10", version = "1"
  const { drills, receipt } = await setupDrillDown(page, offset => ({
    columns: movementColumns, items: Array.from({ length: Math.min(200, 250 - offset) }, (_, i) => movement(offset + i + 1)), totalItems: 250, total, version,
  }))
  await receipt.dblclick({ delay: 50 })
  const sheet = page.getByRole("dialog")
  await expect(sheet.getByText("Показано 200 из 250")).toBeVisible()
  await expect(sheet.getByRole("alert")).toHaveCount(0)
  total = "12"
  version = "2"
  await sheet.getByRole("button", { name: "Показать ещё" }).click()
  await expect(sheet.getByRole("alert")).toContainText("В отчёте 10: движения изменились")
  await expect(sheet.getByText("Итого: 12")).toBeVisible()
  await expect(sheet.getByText("Показано 200 из 250")).toBeVisible()
  expect(drills.map(body => body.offset)).toEqual([0, 200, 0])
})

test("a refused drill-down shows the reason", async ({ page }) => {
  const { receipt } = await setupDrillDown(page)
  const reason = "Добавьте в отчёт колонку «Организация»: без неё эту строку не отличить от других"
  await page.route(`**${reportPath}/drilldown`, route => route.fulfill({ status: 400, json: { code: "VALIDATION_ERROR", message: reason } }))
  await receipt.dblclick({ delay: 50 })
  await expect(page.getByRole("dialog").getByRole("alert")).toHaveText(reason)
})

test("a sum of a report grouped by the server tells its group", async ({ page }) => {
  const item = { ...rows[0], warehouse_id: ids.network, warehouse_id__name: "Основной склад" }
  const { drills } = await setupDrillDown(page, undefined, async () => {
    await page.route(`**${reportPath}/metadata`, route => json(route, {
      ...metadata,
      groupBy: [{ key: "warehouse_id", label: "Склад", defaultActive: true }],
      drillDown: { columns: ["quantity_receipt", "quantity_closing"], dimensions: ["item_id", "customer_order_id", "warehouse_id"] },
    }))
    await page.route(`**${reportPath}`, route => json(route, { items: Array.from({ length: 5001 }, () => rows[0]), totalItems: 5001, truncated: false }))
    await page.route(`**${reportPath}/grouped?**`, route => json(route, { rows: [{ kind: "group", label: "Основной склад", count: 1, totals: {} }, { kind: "data", item }], totalItems: 1 }))
  })
  const sum = page.getByRole("button", { name: "10", exact: true })
  await expect(sum).toBeVisible()
  // The rows on the page stay those of the first grouping until the next answer.
  let regroup = () => {}
  await page.route(`**${reportPath}/grouped`, async route => {
    await new Promise<void>(resolve => { regroup = resolve })
    await json(route, { rows: [{ kind: "data", item: rows[0] }], totalItems: 1 })
  })
  await openGrouping(page)
  await page.getByRole("menuitemcheckbox", { name: "Склад" }).click()
  await page.keyboard.press("Escape")
  await sum.dblclick({ delay: 50 })
  await expect(page.getByRole("dialog").getByText("Показано 200 из 250")).toBeVisible()
  expect(jsonObjectSchema.parse(drills[0].query).select).toEqual(["item_id.name", "item_id", "customer_order_id.number", "customer_order_id", "quantity_receipt", "quantity_closing", "warehouse_id"])
  expect(drills[0].row).toEqual({ item_id: ids.token, customer_order_id: ids.adjustment, warehouse_id: ids.network })
  const group = page.locator("tr.cursor-pointer").filter({ hasText: "Основной склад" })
  await expect(group).toHaveCount(1)
  regroup()
  await expect(group).toHaveCount(0)
  await page.getByRole("dialog").getByRole("button", { name: "Показать ещё" }).click()
  await expect(page.getByRole("dialog").getByText("Показано 250 из 250")).toBeVisible()
  expect(drills).toEqual([drills[0], { ...drills[0], offset: 200 }])
})

test("only a sum the report was formed with opens movements", async ({ page }) => {
  const { receipt } = await setupDrillDown(page, undefined, async () => { await page.route(`**${reportPath}`, route => json(route, {
    items: rows.map(({ item_id, item_id__name, quantity_receipt }) => ({ item_id, item_id__name, quantity_receipt })), totalItems: 2, truncated: false,
  })) })
  await expect(page.getByRole("row").filter({ hasText: "Масло 5W-30" }).getByRole("button")).toHaveCount(1)
  await expect(receipt).toBeVisible()
})

// A pivot of the report: rows by one column, split by another, the report's
// totals over every row. A total it explains opens the movements of the
// report read with only the pivot's columns, so the total is one of its rows.
test("a pivot totals every row and opens the movements of a cell and of a row", async ({ page }) => {
  const { queries, drills } = await setupDrillDown(page)
  await page.getByRole("button", { name: "Сводная таблица", exact: true }).click()
  const pivot = page.getByRole("table", { name: "Сводная таблица" })
  await expect(pivot.getByRole("columnheader", { name: "Номенклатура \\ Заказ покупателя" })).toBeVisible()
  const oil = pivot.getByRole("row").filter({ has: page.getByRole("rowheader", { name: "Масло 5W-30" }) })
  await expect(oil.getByRole("cell").nth(0)).toHaveText("—")
  await expect(oil.getByRole("cell").nth(1)).toHaveText("10")
  const footer = pivot.getByRole("row").filter({ has: page.getByRole("rowheader", { name: "Итого" }) })
  await expect(footer.getByRole("cell").last()).toHaveText("15")

  await oil.getByRole("button", { name: "Расшифровать Количество: приход: 10 (Масло 5W-30, ЗК-020)" }).click()
  const sheet = page.getByRole("dialog", { name: "Количество: приход" })
  await expect(sheet).toContainText("Номенклатура: Масло 5W-30 · Заказ покупателя: ЗК-020")
  expect(drills[0]).toEqual({
    // Without the page's limit and sort: the report as the pivot's columns tell its rows apart.
    query: { ...queries[0], limit: undefined, orderDir: undefined, select: ["item_id.name", "item_id", "customer_order_id.number", "customer_order_id", "quantity_receipt"] },
    column: "quantity_receipt", row: { item_id: ids.token, customer_order_id: ids.adjustment }, offset: 0,
  })
  await page.keyboard.press("Escape")
  // The row's total, with the split shown: the report read by the item alone.
  await oil.getByRole("button", { name: "Расшифровать Количество: приход: 10 (Масло 5W-30)" }).click()
  await expect(page.getByRole("dialog", { name: "Количество: приход" })).toBeVisible()
  expect(drills[1]).toEqual({
    query: { ...queries[0], limit: undefined, orderDir: undefined, select: ["item_id.name", "item_id", "quantity_receipt"] },
    column: "quantity_receipt", row: { item_id: ids.token }, offset: 0,
  })
  await page.keyboard.press("Escape")

  // The other total; without a split, the row's total reads the report by the item alone.
  await page.getByRole("combobox", { name: "Значение сводной таблицы" }).click()
  await page.getByRole("option", { name: "Количество: конечный остаток" }).click()
  await page.getByRole("combobox", { name: "Колонки сводной таблицы" }).click()
  await page.getByRole("option", { name: "Без разбиения" }).click()
  await expect(pivot.getByRole("row").filter({ has: page.getByRole("rowheader", { name: "Колодки" }) }).getByRole("cell").last()).toHaveText("4,0001")
  await expect(footer.getByRole("cell").last()).toHaveText("5,2501")
  await oil.getByRole("button", { name: /^Расшифровать Количество: конечный остаток: 1,25/ }).click()
  await expect(page.getByRole("dialog", { name: "Количество: конечный остаток" })).toBeVisible()
  expect(drills[2]).toEqual({
    query: { ...queries[0], limit: undefined, orderDir: undefined, select: ["item_id.name", "item_id", "quantity_closing"] },
    column: "quantity_closing", row: { item_id: ids.token }, offset: 0,
  })
  // The layout stays with the tab.
  await page.keyboard.press("Escape")
  await page.getByRole("button", { name: "Таблица", exact: true }).click()
  await page.getByRole("button", { name: "Сводная таблица", exact: true }).click()
  await expect(page.getByRole("combobox", { name: "Колонки сводной таблицы" })).toHaveText("Без разбиения")
})

test("a variant keeps the pivot and its layout", async ({ page }) => {
  const at = "2026-12-01T10:00:00Z"
  const config = {
    selectedFields: ["item_id", "customer_order_id", "quantity_receipt", "quantity_closing"], visibleColumns: [], groupBy: [], sortColumn: null, sortDirection: "asc",
    filters: {}, advancedFilters: [], view: "pivot", pivot: { rows: "item_id__name", measure: "quantity_closing" },
  }
  const saved = { id: ids.wallet, datasetKey: reportKey, name: "Остаток по номенклатуре", authorId: ids.user, visibility: "personal", isDefault: false, version: 1, createdAt: at, updatedAt: at, config }
  const created: JsonObject[] = []
  await setupDrillDown(page, undefined, async () => {
    await page.route("**/api/v1/reports/**variants**", async route => {
      if (route.request().method() === "POST") {
        const body = jsonObjectSchema.parse(route.request().postDataJSON())
        created.push(body)
        return json(route, { ...saved, ...body, id: ids.network })
      }
      return json(route, [saved])
    })
  })
  await page.getByRole("button", { name: /Варианты/ }).click()
  await page.getByRole("menuitem", { name: "Остаток по номенклатуре" }).click()
  await expect(page.getByRole("button", { name: "Сводная таблица", exact: true })).toHaveAttribute("aria-pressed", "true")
  await expect(page.getByRole("combobox", { name: "Колонки сводной таблицы" })).toHaveText("Без разбиения")
  await expect(page.getByRole("combobox", { name: "Значение сводной таблицы" })).toHaveText("Количество: конечный остаток")

  await page.getByRole("combobox", { name: "Колонки сводной таблицы" }).click()
  await page.getByRole("option", { name: "Заказ покупателя" }).click()
  await page.getByRole("button", { name: /Варианты/ }).click()
  await page.getByRole("menuitem", { name: "Сохранить текущий…" }).click()
  await page.getByPlaceholder("Мой вариант").fill("Свод по заказам")
  await page.getByRole("button", { name: "Сохранить", exact: true }).click()
  await expect.poll(() => created.length).toBe(1)
  expect(jsonObjectSchema.parse(created[0].config)).toMatchObject({
    view: "pivot", pivot: { rows: "item_id__name", columns: "customer_order_id__number", measure: "quantity_closing" },
  })
})

test("a variant saved on the current month opens on the month of the day, another keeps its dates", async ({ page }) => {
  const at = "2026-01-10T10:00:00Z"
  const base = { selectedFields: ["item_id", "quantity_receipt"], visibleColumns: [], groupBy: [], sortColumn: null, sortDirection: "asc", advancedFilters: [] }
  const january = { from_date: "2026-01-01", to_date: "2026-01-31" }
  const variant = (id: string, name: string, config: JsonObject) => ({
    id, datasetKey: reportKey, name, authorId: ids.user, visibility: "personal", isDefault: false, version: 1, createdAt: at, updatedAt: at, config: { ...base, ...config },
  })
  const saved = [
    variant(ids.wallet, "Помесячно", { filters: january, period: "current_month" }),
    variant(ids.network, "Январь", { filters: january }),
  ]
  const created: JsonObject[] = []
  await page.clock.setFixedTime(new Date("2026-02-10T09:00:00"))
  await setup(page, [`report:${reportKey}:read`])
  await page.route("**/api/v1/reports/**variants**", route => {
    if (route.request().method() !== "POST") return json(route, saved)
    const body = jsonObjectSchema.parse(route.request().postDataJSON())
    created.push(body)
    return json(route, { ...saved[0], ...body, id: [ids.token, ids.address, ids.outflow][created.length - 1] })
  })
  await page.goto(`/reports/${reportKey}`)
  const open = async (name: string) => {
    await page.getByRole("button", { name: /^Варианты/ }).click()
    await page.getByRole("menuitem", { name }).click()
  }
  const follow = page.getByRole("checkbox", { name: "Открывать за текущий месяц" })
  const save = async (name: string) => {
    await page.getByPlaceholder("Мой вариант").fill(name)
    await page.getByRole("button", { name: "Сохранить", exact: true }).click()
  }

  // Dates of another month are saved as they are.
  await open("Январь")
  await expect(periodStart(page)).toHaveValue("01.01.2026")
  await open("Сохранить текущий…")
  await expect(page.getByPlaceholder("Мой вариант")).toBeVisible()
  await expect(follow).toHaveCount(0)
  await save("Январь ещё раз")
  await expect.poll(() => created.length).toBe(1)
  expect(created[0].config).not.toHaveProperty("period")

  await open("Помесячно")
  await expect(periodStart(page)).toHaveValue("01.02.2026")
  await expect(page.getByRole("textbox", { name: "Конец периода" })).toHaveValue("28.02.2026")
  await open("Сохранить текущий…")
  await expect(follow).toBeChecked()
  await save("Каждый месяц")
  await expect.poll(() => created.length).toBe(2)
  expect(created[1].config).toMatchObject({ period: "current_month" })

  await open("Сохранить текущий…")
  await follow.click()
  await save("Только февраль")
  await expect.poll(() => created.length).toBe(3)
  expect(created[2].config).not.toHaveProperty("period")
  expect(created[2].config).toMatchObject({ filters: { from_date: "2026-02-01", to_date: "2026-02-28" } })
})

test("clicking a footer total cell opens aggregate drill-down to documents", async ({ page }) => {
  const { queries, drills } = await setupDrillDown(page, offset => ({
    columns: movementColumns,
    items: Array.from({ length: Math.min(200, 250 - offset) }, (_, i) => movement(offset + i + 1)),
    totalItems: 250,
    total: "15",
    version: "1",
  }))
  const footer = page.getByRole("row").filter({ hasText: "ИТОГО" })
  await footer.getByRole("button", { name: /^Расшифровать ИТОГО — Количество: приход: 15/ }).click()
  const sheet = page.getByRole("dialog", { name: "Количество: приход" })
  await expect(sheet).toBeVisible()
  await expect(sheet).toContainText("ИТОГО")
  await expect(sheet.getByText("Итого: 15")).toBeVisible()
  await expect(sheet.getByRole("link", { name: "Поступление товаров ПТ-1" }).first()).toHaveAttribute("href", `/documents/goods-receipts/${ids.adjustment}`)
  expect(drills).toEqual([{ query: queries[0], column: "quantity_receipt", row: {}, aggregate: true, offset: 0 }])
})
