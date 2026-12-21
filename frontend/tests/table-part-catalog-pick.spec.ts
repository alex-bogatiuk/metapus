import { expect, test, type Page } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { GoodsIssueResponse, UpdateGoodsIssueRequest } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse, MetadataDocumentCapabilities } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

// «Каталог» of a table part picks in the form itself: the number typed in
// «В документе» is how much of the item the document holds, and its lines
// change at once. Two lines of one item, with their own prices and order
// lines, stay two lines (review #16).
const admin = { ...erpUser, isAdmin: true }
const oil = { id: ids.token, code: "M-1", name: "Масло 5W-30", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт" }
const bolt = { id: ids.wallet, code: "B-1", name: "Болт", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт" }
const nut = { id: ids.network, code: "N-1", name: "Гайка", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт" }
const money = (value: string) => minorUnitsSchema.parse(value)
const issue: GoodsIssueResponse = {
  id: ids.outflow, number: "РН-007", date: "2026-12-20T10:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 3,
  customerId: ids.merchant, warehouseId: ids.address, currencyId: ids.adjustment, basis: null,
  goods: [
    { lineId: "l1", lineNo: 1, itemId: oil.id, quantity: 2, reserve: 0, price: money("10000"), amount: money("20000"), item: { id: oil.id, name: oil.name } },
    { lineId: "l2", lineNo: 2, itemId: bolt.id, quantity: 1, reserve: 0, price: money("500"), amount: money("500"), item: { id: bolt.id, name: bolt.name } },
    { lineId: "l3", lineNo: 3, itemId: oil.id, quantity: 3, reserve: 0, price: money("9000"), amount: money("27000"), orderLine: 7, item: { id: oil.id, name: oil.name } },
  ],
}
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const issueMeta: EntityMetadataResponse = {
  key: "goods_issue", name: "GoodsIssue", type: "document", routePrefix: "goods-issue", capabilities,
  presentation: { singular: "Расходная накладная", plural: "Расходные накладные" },
  fields: [{ name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" }],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
    { name: "price", type: "money", label: "Цена" },
    { name: "orderLine", type: "integer", label: "Строка заказа" },
  ] }],
}
const itemMeta = {
  key: "item", name: "Item", type: "catalog", routePrefix: "items", presentation: { singular: "Номенклатура", plural: "Номенклатура" },
  fields: [{ name: "code", type: "string", label: "Код" }, { name: "name", type: "string", label: "Наименование" }],
}
const issuePath = `/api/v1/document/goods-issue/${issue.id}`

async function open(page: Page, writes: UpdateGoodsIssueRequest[]) {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, tableParts: _parts, ...summary } = issueMeta
      return json(route, [summary, { key: itemMeta.key, name: itemMeta.name, type: itemMeta.type, routePrefix: itemMeta.routePrefix, presentation: itemMeta.presentation }])
    }
    if (["/api/v1/meta/goods_issue", "/api/v1/meta/GoodsIssue"].includes(pathname)) return json(route, issueMeta)
    if (["/api/v1/meta/item", "/api/v1/meta/Item"].includes(pathname)) return json(route, itemMeta)
    if (pathname === "/api/v1/catalog/items") return json(route, { items: [bolt, nut, oil], hasMore: false, hasPrev: false, totalCount: 3 })
    if (pathname === issuePath && request.method() === "PUT") {
      const body: UpdateGoodsIssueRequest = request.postDataJSON()
      writes.push(body)
      return json(route, { ...issue, version: issue.version + 1 })
    }
    if (pathname === issuePath) return json(route, issue)
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/goods-issues/${issue.id}`)
  await expect(page.locator('td[data-field="goods.2.quantity"] input')).toHaveValue("3")
}

const held = (page: Page, item: { name: string }) => page.getByRole("textbox", { name: `Количество «${item.name}»` })

test("a quantity typed in the catalog sets what the document holds and keeps the item's lines apart", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  await page.getByRole("button", { name: "Каталог", exact: true }).click()
  await expect(held(page, oil)).toHaveValue("5")
  await expect(held(page, bolt)).toHaveValue("1")
  await expect(held(page, nut)).toHaveValue("")

  // 8 of oil: the three more go to its last line. Enter moves on.
  await held(page, oil).fill("8")
  await held(page, oil).press("Enter")
  await expect(held(page, oil)).toHaveValue("8")
  // A nut is new: a line at the end. − on the bolt takes its only line away.
  await held(page, nut).fill("2,5")
  await held(page, nut).press("Tab")
  await page.getByRole("button", { name: "Уменьшить «Болт»" }).click()
  await expect(held(page, bolt)).toHaveValue("")
  // Something it cannot take puts the cell back.
  await held(page, oil).fill("-4")
  await held(page, oil).press("Enter")
  await expect(held(page, oil)).toHaveValue("8")
  // Escape drops what was typed.
  await held(page, oil).fill("1")
  await held(page, oil).press("Escape")
  await expect(held(page, oil)).toHaveValue("8")

  await page.getByRole("button", { name: /^Строки/ }).click()
  await expect(page.getByRole("button", { name: "Строки (3)" })).toHaveAttribute("aria-pressed", "true")
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("2")
  await expect(page.locator('td[data-field="goods.1.quantity"] input')).toHaveValue("6")
  await expect(page.locator('td[data-field="goods.2.quantity"] input')).toHaveValue("2.5")

  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].goods).toMatchObject([
    { lineId: "l1", itemId: oil.id, quantity: 2, price: money("10000") },
    { lineId: "l3", itemId: oil.id, quantity: 6, price: money("9000"), orderLine: 7 },
    { itemId: nut.id, quantity: 2.5 },
  ])
})

test("taking back what was added gives the lines as they were", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  await page.getByRole("button", { name: "Каталог", exact: true }).click()
  await page.getByRole("button", { name: "Увеличить «Масло 5W-30»" }).click()
  await expect(held(page, oil)).toHaveValue("6")
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await expect(held(page, oil)).toHaveValue("2")
  await page.getByRole("button", { name: /^Строки/ }).click()
  // Less came off the last line until it was gone; the first one stays whole.
  await expect(page.getByRole("button", { name: "Строки (2)" })).toBeVisible()
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("2")
})

test("the «Подбор» window still moves its cart into the document", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Болт", { exact: true })).toBeVisible()
  // Enter adds the highlighted item (the first, «Болт») to the cart.
  await dialog.getByRole("textbox").first().press("Enter")
  await dialog.getByRole("button", { name: /Перенести в документ/ }).click()
  await expect(dialog).toBeHidden()
  // The bolt the document has grows its own line.
  await expect(page.locator('td[data-field="goods.1.quantity"] input')).toHaveValue("2")
  await expect(page.getByRole("button", { name: "Строки (3)" })).toBeVisible()
})
