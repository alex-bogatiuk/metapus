import { expect, test, type Page } from "@playwright/test"
import { jsonObjectSchema, type JsonObject } from "../lib/json-value"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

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
  availableFields: [
    { key: "item_id", name: "item_id", label: "Номенклатура", type: "ref", kind: "dimension", refRoute: "item", refCategory: "catalog", refPresentation: "name" },
    { key: "customer_order_id", name: "customer_order_id", label: "Заказ покупателя", type: "ref", kind: "dimension", refRoute: "customer-order", refCategory: "document", refPresentation: "number" },
    quantity("quantity_receipt", "Количество: приход"),
    quantity("quantity_closing", "Количество: конечный остаток"),
  ],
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

test("the reports section lists the trade reports the user may read", async ({ page }) => {
  await setup(page, [`report:${reportKey}:read`, "report:trade-customer-settlements:read"])
  await page.goto("/")
  await page.getByRole("button", { name: "Отчёты", exact: true }).click()
  await expect(page.getByRole("link", { name: "Расчёты с покупателями" })).toBeVisible()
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
  await expect(page.getByText("Начало периода")).toBeVisible()
  await expect(page.getByText("Конец периода")).toBeVisible()
  await page.getByRole("button", { name: "Сформировать", exact: true }).click()
  await expect.poll(() => query?.select).toEqual(["item_id.name", "item_id", "customer_order_id.number", "customer_order_id", "quantity_receipt", "quantity_closing"])

  const oil = page.getByRole("row").filter({ hasText: "Масло 5W-30" })
  await expect(oil).toContainText("ЗК-020")
  await expect(oil).toContainText("1,25")
  await expect(page.getByRole("row").filter({ hasText: "Колодки" })).toContainText("4,0001")
  const footer = page.getByRole("row").filter({ hasText: "Итого" }).last()
  await expect(footer).toContainText("15")
  await expect(footer).toContainText("5,2501")

  await page.getByRole("row").filter({ hasText: "Колодки" }).getByRole("cell").nth(1).dblclick()
  await expect(page).toHaveURL(new RegExp(`/reports/${reportKey}$`), { timeout: 1000 })
  await page.getByRole("button", { name: "Группировка" }).click()
  await page.getByRole("menuitemcheckbox", { name: "Заказ покупателя" }).click()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("menu")).toBeHidden()
  await expect(page.getByRole("row").filter({ hasText: "ЗК-020" }).first()).toBeVisible()
  const download = page.waitForEvent("download")
  await page.getByRole("button", { name: "Экспорт", exact: true }).click()
  await download
  expect(exported?.exportGroupBy).toEqual(["customer_order_id"])

  await oil.getByRole("cell", { name: "ЗК-020" }).dblclick()
  // The development server compiles the document page on first use.
  await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${ids.adjustment}$`), { timeout: 30_000 })
})
