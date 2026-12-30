import { expect, test, type Page } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { CreateItemRequest, GoodsIssueResponse, ItemResponse, UpdateGoodsIssueRequest } from "@/configuration/trade/types/generated/http-contracts"
import type { CounterpartyResponse, CreateCounterpartyRequest, EntityMetadataResponse, MetadataDocumentCapabilities } from "@/types/generated/http-contracts"
import { commonAPIResponse, counterpartyMeta, erpUser, ids, installSession, json } from "./helpers"

// «Создать» in a reference picker: the new record opens in a tab of its own
// and comes back to the very field it was asked from, with the draft kept.
const money = (value: string) => minorUnitsSchema.parse(value)
const item = (id: string, name: string): ItemResponse => ({ id, code: name, name, isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт", okeiCode: "", kind: "goods", timeNorm: 0, hourly: false, unmarkedRetail: false, useCharacteristics: false, useSeries: false, serialNumbers: false, markingGroup: "", gtin: "", markingCapacity: 0 })
const counterparty = (id: string, name: string): CounterpartyResponse => ({ id, code: name, name, isFolder: false, version: 1, deletionMark: false, type: "customer", legalForm: "company", fullName: null, inn: null })
const oil = item(ids.token, "Масло")
const bolt = item(ids.wallet, "Болт")
const newItemId = "20000000-0000-4000-8000-000000000001"
const newCustomerId = "20000000-0000-4000-8000-000000000002"
const line = (lineId: string, lineNo: number, of: ItemResponse) => ({
  markingCodes: "", lineId, lineNo, itemId: of.id, quantity: lineNo, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: money("0"), reserve: 0, price: money("100"), amount: money("100"), vatAmount: money("0"), total: money("100"), item: { id: of.id, name: of.name },
})
const issue: GoodsIssueResponse = {
  id: ids.outflow, number: "РН-007", date: "2026-12-20T10:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 3,
  customerId: ids.merchant, warehouseId: ids.address, currencyId: ids.adjustment, vatMode: "none", allocationMode: "auto", totalAmount: money("200"), basis: null,
  goods: [line("l1", 1, oil), line("l2", 2, bolt)],
}
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const issueMeta: EntityMetadataResponse = {
  key: "goods_issue", name: "GoodsIssue", type: "document", routePrefix: "goods-issue", capabilities,
  presentation: { singular: "Расходная накладная", plural: "Расходные накладные" },
  fields: [
    { name: "number", type: "string", label: "Номер" },
    { name: "customerId", type: "reference", referenceType: "counterparty", label: "Покупатель", required: true },
    { name: "description", type: "string", label: "Комментарий" },
  ],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
  ] }],
}
const itemMeta: EntityMetadataResponse = {
  key: "item", name: "Item", type: "catalog", routePrefix: "items", presentation: { singular: "Номенклатура", plural: "Номенклатура" },
  fields: [{ name: "code", type: "string", label: "Код" }, { name: "name", type: "string", label: "Наименование", required: true }],
}
const catalogs = [itemMeta, counterpartyMeta]

async function open(page: Page, options: { url?: string; cellMode?: boolean; mayCreate?: boolean } = {}) {
  const documents: UpdateGoodsIssueRequest[] = []
  const items: ItemResponse[] = [oil, bolt]
  const customers = [counterparty(ids.merchant, "Старый клиент")]
  await installSession(page)
  const permissions = ["document:goods_issue:read", "document:goods_issue:create", "document:goods_issue:update", "catalog:item:read", "catalog:counterparty:read",
    ...(options.mayCreate === false ? [] : ["catalog:item:create", "catalog:counterparty:create"])]
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: permissions })
    if (path === "/me/preferences") return json(route, { ...commonAPIResponse(pathname) as object, interface: { tablePartCellMode: !!options.cellMode } })
    if (path === "/meta/entities") return json(route, [
      { key: "goods_issue", name: "GoodsIssue", type: "document", routePrefix: "goods-issue", presentation: issueMeta.presentation, capabilities, readPermission: "document:goods_issue:read" },
      ...catalogs.map(({ key, name, type, routePrefix, presentation }) => ({ key, name, type, routePrefix, presentation, readPermission: `catalog:${key}:read` })),
    ])
    const meta = [issueMeta, ...catalogs].find(({ key, name }) => path === `/meta/${key}` || path === `/meta/${name}`)
    if (meta) return json(route, meta)
    for (const [prefix, rows, id] of [["/catalog/items", items, newItemId], ["/catalog/counterparties", customers, newCustomerId]] as const) {
      if (path === prefix && request.method() === "POST") {
        const { name }: CreateItemRequest | CreateCounterpartyRequest = request.postDataJSON()
        if (rows === items) items.push(item(id, name))
        else customers.push(counterparty(id, name))
        return json(route, rows.find((row) => row.id === id), 201)
      }
      if (path === prefix || path === `${prefix}/lookup`) {
        const found = rows.filter(({ name }) => name.toLowerCase().includes((searchParams.get("search") ?? "").toLowerCase()))
        return json(route, { items: found.map((row) => path === prefix ? row : { id: row.id, name: row.name }), hasMore: false, hasPrev: false, totalCount: found.length })
      }
      const row = rows.find((entry) => path === `${prefix}/${entry.id}`)
      if (row && request.method() === "PUT") return json(route, { ...row, version: 2 })
      if (row) return json(route, row)
    }
    if (path === `/document/goods-issue/${issue.id}`) {
      if (request.method() === "PUT") documents.push(request.postDataJSON() as UpdateGoodsIssueRequest)
      return json(route, issue)
    }
    if (path === "/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, erpUser) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(options.url ?? `/documents/goods-issues/${issue.id}`)
  return { documents }
}

const customer = (page: Page) => page.locator('[data-field="customerId"]').getByRole("combobox")
const comment = (page: Page) => page.locator('[data-field="description"]').locator("input, textarea")
const cell = (page: Page, index: number) => page.locator(`td[data-field="goods.${index}.itemId"]`)
const createTab = (page: Page) => page.locator('[data-tab-id*="/new?for="]')
const nameField = (page: Page) => page.locator('[data-field="name"] input')
const writeAndPick = (page: Page) => page.getByRole("button", { name: "Записать и выбрать", exact: true })

async function searchFor(page: Page, text: string) {
  await page.getByPlaceholder("Поиск…").last().fill(text)
}
async function fillCustomer(page: Page) {
  await page.locator('[data-field="type"]').getByRole("combobox").click()
  await page.getByRole("option", { name: "Покупатель", exact: true }).click()
}

test("a customer missing from the picker is created and comes back to the field with the draft kept", async ({ page }) => {
  await open(page, { url: "/documents/goods-issues/new" })
  await comment(page).fill("Не потеряй")
  await customer(page).click()
  await searchFor(page, "Ромашка")
  await expect(page.getByText("Ничего не найдено")).toBeVisible()
  // Nothing found: «Создать» is the chosen line, so Enter takes it.
  await expect(page.getByRole("option", { name: "Создать «Ромашка»" })).toHaveAttribute("data-selected", "true")
  await page.keyboard.press("Enter")

  await expect(page).toHaveURL(/\/catalogs\/counterparties\/new\?for=/)
  await expect(nameField(page)).toHaveValue("Ромашка")
  await fillCustomer(page)
  await writeAndPick(page).click()

  await expect(page).toHaveURL(/\/documents\/goods-issues\/new$/)
  await expect(customer(page)).toContainText("Ромашка")
  await expect(customer(page)).toBeFocused()
  await expect(comment(page)).toHaveValue("Не потеряй")
  await expect(createTab(page)).toHaveCount(0)
})

for (const cellMode of [false, true]) {
  test(`an item created from a line goes to that line only${cellMode ? ", cells as in 1C" : ""}`, async ({ page }) => {
    const { documents } = await open(page, { cellMode })
    await expect(cell(page, 1)).toContainText("Болт")
    if (cellMode) await cell(page, 1).dblclick({ delay: 50 })
    else await cell(page, 1).getByRole("combobox").click()
    await searchFor(page, "Шайба")
    await page.getByRole("option", { name: "Создать «Шайба»" }).click()
    await expect(nameField(page)).toHaveValue("Шайба")
    await writeAndPick(page).click()

    await expect(cell(page, 1)).toContainText("Шайба")
    await expect(cell(page, 0)).toContainText("Масло")
    await expect(cell(page, 1)).toHaveAttribute("data-current-cell", "true")
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => documents.length).toBe(1)
    expect(documents[0].goods).toMatchObject([{ lineId: "l1", itemId: oil.id, quantity: 1 }, { lineId: "l2", itemId: newItemId, quantity: 2 }])
  })
}

test("an item created from the entry line becomes a new line", async ({ page }) => {
  await open(page)
  await cell(page, 2).getByRole("combobox").click()
  await searchFor(page, "Шайба")
  await page.getByRole("option", { name: "Создать «Шайба»" }).click()
  await writeAndPick(page).click()
  await expect(cell(page, 2)).toContainText("Шайба")
  await expect(cell(page, 1)).toContainText("Болт")
  await expect(cell(page, 3)).toBeVisible()
})

test("«Записать» keeps the new record open and it can still be picked", async ({ page }) => {
  await open(page)
  await customer(page).click()
  await page.getByRole("button", { name: "Показать все…" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByPlaceholder("Поиск…").fill("Ромашка")
  await dialog.getByRole("button", { name: "Создать «Ромашка»" }).click()
  await expect(nameField(page)).toHaveValue("Ромашка")
  await fillCustomer(page)
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/catalogs/counterparties/${newCustomerId}$`))
  await writeAndPick(page).click()
  await expect(page).toHaveURL(new RegExp(`/documents/goods-issues/${issue.id}$`))
  await expect(customer(page)).toContainText("Ромашка")
})

test("without the right to create the picker only selects", async ({ page }) => {
  await open(page, { mayCreate: false })
  await customer(page).click()
  await searchFor(page, "Ромашка")
  await expect(page.getByText("Ничего не найдено")).toBeVisible()
  await expect(page.getByText(/^Создать/)).toHaveCount(0)
  await page.getByRole("button", { name: "Показать все…" }).click()
  await expect(page.getByRole("dialog").getByRole("button", { name: "Выбрать" })).toBeVisible()
  await expect(page.getByRole("dialog").getByRole("button", { name: /^Создать/ })).toHaveCount(0)
})

test("Enter before the search answers creates nothing", async ({ page }) => {
  await open(page)
  await customer(page).click()
  const answer = Promise.withResolvers<void>()
  await page.route("**/api/v1/catalog/counterparties**", async (route) => { await answer.promise; await route.fallback() })
  await searchFor(page, "Старый")
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(new RegExp(`/documents/goods-issues/${issue.id}$`))
  answer.resolve()
  const found = page.getByRole("option", { name: "Старый клиент" })
  await expect(found).toHaveAttribute("data-selected", "true")
  await expect(createTab(page)).toHaveCount(0)
})

test("with the document closed the new record is written as usual", async ({ page }) => {
  await open(page)
  await customer(page).click()
  await searchFor(page, "Ромашка")
  await page.getByRole("option", { name: "Создать «Ромашка»" }).click()
  await expect(writeAndPick(page)).toBeVisible()
  const documentTab = page.locator(`[data-tab-id="/documents/goods-issues/${issue.id}"]`)
  await documentTab.click({ button: "middle" })
  await expect(documentTab).toHaveCount(0)
  await fillCustomer(page)
  await page.getByRole("button", { name: "Записать и закрыть", exact: true }).click()
  await expect(page).toHaveURL(/\/catalogs\/counterparties(\?|$)/, { timeout: 30_000 })
})
