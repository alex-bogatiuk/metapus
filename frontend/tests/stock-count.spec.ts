import { expect, test, type Page } from "@playwright/test"
import type { StockCountGoodsFillRequest, StockCountResponse, UpdateStockCountRequest } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse, MetadataDocumentCapabilities } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

// A stock count takes its lines from the server («Заполнить по остаткам»),
// and a line nobody has counted stays empty: zero is what was counted.
const admin = { ...erpUser, isAdmin: true }
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const line = (lineId: string, itemId: string, name: string, book: number, actual?: number) => ({
  lineId, lineNo: 1, itemId, item: { id: itemId, name }, book, ...(actual === undefined ? {} : { actual, difference: actual - book }),
})
const count: StockCountResponse = {
  id: ids.outflow, number: "ИН-001", date: "2026-12-20T10:00:00Z", description: "", posted: false, postedVersion: 0, deletionMark: false, version: 3,
  warehouseId: ids.address, byBins: false, byCharacteristics: false, bySeries: false, goods: [line(ids.token, ids.token, "Масло 5W-30", 10, 7)],
}
const quantity = { type: "number", valueScale: 10000 } as const
const meta: EntityMetadataResponse = {
  key: "stock_count", name: "StockCount", type: "document", routePrefix: "stock-counts", capabilities,
  presentation: { singular: "Инвентаризация", plural: "Инвентаризации" },
  fields: [
    { name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
    { name: "description", type: "string", label: "Комментарий" },
    { name: "warehouseId", type: "reference", referenceType: "warehouse", label: "Склад" },
  ],
  tableParts: [{ name: "goods", label: "Товары", fillLabel: "Заполнить по остаткам", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "book", ...quantity, label: "По учёту", readOnly: true },
    { name: "actual", ...quantity, label: "Факт", blank: true },
    { name: "difference", ...quantity, label: "Отклонение", readOnly: true, blank: true, calc: "actual-book" },
  ] }],
}

async function open(page: Page, goods: object[]) {
  const asked: StockCountGoodsFillRequest[] = []
  const saved: UpdateStockCountRequest[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, tableParts: _parts, ...summary } = meta
      return json(route, [summary])
    }
    if (["/api/v1/meta/stock_count", "/api/v1/meta/StockCount"].includes(pathname)) return json(route, meta)
    if (pathname === "/api/v1/document/stock-counts/fill/goods") {
      asked.push(request.postDataJSON())
      return json(route, { ...count, goods })
    }
    if (pathname === `/api/v1/document/stock-counts/${count.id}`) {
      if (request.method() === "PUT") saved.push(request.postDataJSON())
      return json(route, count)
    }
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/stock-counts/${count.id}`)
  await expect(cell(page, 0, "book")).toHaveText("10")
  return { asked, saved }
}

const columns = ["number", "itemId", "book", "actual", "difference"]
const cell = (page: Page, row: number, column: string) => page.locator("tbody tr").nth(row).locator("td").nth(columns.indexOf(column))
const fill = (page: Page) => page.getByRole("button", { name: "Заполнить по остаткам" })

test("filling a counted part asks first, takes the server's lines and can be undone", async ({ page }) => {
  const { asked } = await open(page, [line(ids.wallet, ids.wallet, "Болт", 4), line(ids.merchant, ids.token, "Масло 5W-30", 9)])
  await fill(page).click()
  const question = page.getByRole("alertdialog")
  await expect(question).toContainText("Сейчас в таблице 1 строка")
  await question.getByRole("button", { name: "Отмена" }).click()
  await expect(cell(page, 0, "book")).toHaveText("10")
  expect(asked).toHaveLength(0)

  await fill(page).click()
  await question.getByRole("button", { name: "Заполнить", exact: true }).click()
  await expect(cell(page, 0, "book")).toHaveText("4")
  await expect(cell(page, 1, "book")).toHaveText("9")
  await expect(cell(page, 1, "difference")).toHaveText("")
  expect(asked).toEqual([{ document: { date: count.date, warehouseId: ids.address } }])

  await page.getByRole("button", { name: "Вернуть", exact: true }).click()
  await expect(cell(page, 0, "book")).toHaveText("10")
  await expect(cell(page, 1, "book")).not.toHaveText("9")
})

test("a warehouse with nothing on the books leaves the lines as they are", async ({ page }) => {
  await open(page, [])
  await fill(page).click()
  await page.getByRole("alertdialog").getByRole("button", { name: "Заполнить", exact: true }).click()
  await expect(page.getByText("Заполнить нечем: подходящих строк нет")).toBeVisible()
  await expect(cell(page, 0, "book")).toHaveText("10")
})

test("a count is taken back to empty, and zero is a count", async ({ page }) => {
  const { saved } = await open(page, [])
  const actual = cell(page, 0, "actual").getByRole("textbox")
  await expect(cell(page, 0, "difference")).toHaveText("-3")
  await actual.fill("0")
  await expect(cell(page, 0, "difference")).toHaveText("-10")
  await actual.fill("")
  await actual.press("Tab")
  await expect(actual).toHaveValue("")
  await expect(cell(page, 0, "difference")).toHaveText("")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => saved.length).toBe(1)
  expect(saved[0].goods?.[0].actual ?? null).toBeNull()
  expect(saved[0].goods?.[0]).not.toHaveProperty("difference")
})
