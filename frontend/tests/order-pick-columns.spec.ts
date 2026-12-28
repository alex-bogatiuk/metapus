import { expect, test, type Page } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { CustomerOrderGoodsPickRequest, CustomerOrderGoodsPickResponse, CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse, MetadataDocumentCapabilities } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

// «Каталог» of a customer order shows the free stock and the price beside each
// item, asked by the order's header as the form holds it.
const admin = { ...erpUser, isAdmin: true }
const oil = { id: ids.token, code: "M-1", name: "Масло 5W-30", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт", kind: "goods", timeNorm: 0, hourly: false }
const bolt = { id: ids.wallet, code: "B-1", name: "Болт", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт", kind: "goods", timeNorm: 0, hourly: false }
const money = (value: string) => minorUnitsSchema.parse(value)
const order: CustomerOrderResponse = {
  id: ids.outflow, number: "ЗП-001", date: "2026-12-20T10:00:00Z", description: "", posted: false, postedVersion: 0, deletionMark: false, version: 3,
  customerId: ids.merchant, warehouseId: ids.address, currencyId: ids.adjustment, vatMode: "none", status: "open", totalAmount: money("0"), goods: [],
  currency: { id: ids.adjustment, name: "Рубль" },
}
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const orderMeta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order", capabilities,
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  fields: [
    { name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
    { name: "description", type: "string", label: "Комментарий" },
    { name: "warehouseId", type: "reference", referenceType: "warehouse", label: "Склад" },
    { name: "currencyId", type: "reference", referenceType: "currency", label: "Валюта" },
    // The request takes neither the status the server keeps nor a field of an add-on.
    { name: "status", type: "enum", label: "Статус", readOnly: true, enumValues: [{ value: "open", label: "Открыт" }] },
    { name: "vatMode", type: "enum", label: "НДС", enumValues: [{ value: "none", label: "Без НДС" }, { value: "included", label: "В сумме" }] },
  ],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
    { name: "price", type: "money", label: "Цена" },
  ], pickColumns: [
    { name: "free", type: "number", valueScale: 10000, label: "Свободно" },
    { name: "price", type: "money", label: "Цена" },
  ] }],
}
const itemMeta = {
  key: "item", name: "Item", type: "catalog", routePrefix: "items", presentation: { singular: "Номенклатура", plural: "Номенклатура" },
  fields: [
    { name: "code", type: "string", label: "Код" }, { name: "name", type: "string", label: "Наименование" },
    { name: "article", type: "string", label: "Артикул" }, { name: "manufacturer", type: "string", label: "Производитель" },
  ],
}
const full: CustomerOrderGoodsPickResponse = {
  rows: { [oil.id]: { free: 1234.5, price: money("199900") }, [bolt.id]: { free: 0 } }, hidden: [], notes: [],
}

/** Opens «Каталог» or the «Подбор» window of the order; answer gives each request its response, null for a failure. */
async function open(page: Page, answer: (request: CustomerOrderGoodsPickRequest, call: number) => CustomerOrderGoodsPickResponse | null, place: "catalog" | "window" = "catalog", groups: typeof bolt[] = []) {
  const asked: CustomerOrderGoodsPickRequest[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, tableParts: _parts, ...summary } = orderMeta
      return json(route, [summary, { key: "vat_rate", name: "VATRate", type: "catalog", routePrefix: "vat-rates", presentation: { singular: "Ставка НДС", plural: "Ставки НДС" } }, { key: itemMeta.key, name: itemMeta.name, type: itemMeta.type, routePrefix: itemMeta.routePrefix, presentation: itemMeta.presentation,
        hierarchy: groups.length ? { type: "groups_and_items", folderParentOnly: true } : undefined }])
    }
    if (["/api/v1/meta/customer_order", "/api/v1/meta/CustomerOrder"].includes(pathname)) return json(route, orderMeta)
    if (["/api/v1/meta/item", "/api/v1/meta/Item"].includes(pathname)) return json(route, itemMeta)
    const tree = groups.length > 0 && new URL(request.url()).searchParams.get("limit") === "500"
    if (pathname === "/api/v1/catalog/items") return json(route, { items: tree ? groups : [bolt, oil], hasMore: false, hasPrev: false, totalCount: 2 })
    if (pathname === "/api/v1/document/customer-order/pick-columns/goods") {
      const body: CustomerOrderGoodsPickRequest = request.postDataJSON()
      asked.push(body)
      const response = answer(body, asked.length)
      return response ? json(route, response) : json(route, { code: "INTERNAL_ERROR", message: "failed" }, 500)
    }
    if (pathname === `/api/v1/document/customer-order/${order.id}`) return json(route, order)
    if (pathname === "/api/v1/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = request.postDataJSON()
      return json(route, refs.map((ref) => ({ ...ref, presentation: "RUB", currencyCode: "RUB", decimalPlaces: 2, entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/customer-orders/${order.id}`)
  if (place === "window") {
    await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
    await expect(page.getByRole("dialog").getByRole("option", { name: "Болт" })).toBeVisible()
    return asked
  }
  await page.getByRole("button", { name: "Каталог", exact: true }).click()
  await expect(page.getByRole("textbox", { name: "Количество «Болт»" })).toBeVisible()
  return asked
}

const cell = (page: Page, item: { name: string }, column: string) =>
  page.getByRole("row").filter({ has: page.getByRole("textbox", { name: `Количество «${item.name}»` }) }).locator(`[data-pick="${column}"]`)

test("the catalog of an order shows the free stock and the price of its items", async ({ page }) => {
  const asked = await open(page, () => full)
  await expect(cell(page, oil, "free")).toHaveText(/^1\s234,5$/)
  await expect(cell(page, oil, "price")).toHaveText(/^1\s999(,00)?$/)
  // Nothing free is a zero, no price is a dash.
  await expect(cell(page, bolt, "free")).toHaveText("0")
  await expect(cell(page, bolt, "price")).toHaveText("—")
  await expect(page.getByRole("columnheader", { name: /^Цена\s*RUB$/ })).toBeVisible()

  expect(asked[0]).toEqual({
    new: false, itemIds: [bolt.id, oil.id],
    document: { date: order.date, warehouseId: ids.address, currencyId: ids.adjustment, vatMode: "none" },
  })
  // Picking and typing a comment change nothing the columns depend on.
  const calls = asked.length
  await page.getByRole("button", { name: "Увеличить «Болт»" }).click()
  await page.getByRole("textbox", { name: "Комментарий" }).fill("Позвонить")
  await expect(page.getByRole("textbox", { name: "Количество «Болт»" })).toHaveValue("1")
  expect(asked.length).toBe(calls)
})

test("a change of the order's header asks for the columns again", async ({ page }) => {
  const asked = await open(page, (request) => request.document?.vatMode === "included"
    ? { ...full, rows: { ...full.rows, [oil.id]: { free: 7, price: money("240000") } } } : full)
  await expect(cell(page, oil, "price")).toHaveText(/^1\s999(,00)?$/)
  await page.getByRole("combobox", { name: "НДС" }).click()
  await page.getByRole("option", { name: "В сумме" }).click()
  await expect(cell(page, oil, "price")).toHaveText(/^2\s400(,00)?$/)
  expect(asked.at(-1)?.document?.vatMode).toBe("included")
})

test("what the user may not see has no column, and a note says what to choose", async ({ page }) => {
  await open(page, () => ({ rows: { [oil.id]: {}, [bolt.id]: {} }, hidden: ["free"], notes: ["Выберите вид цен, чтобы увидеть цены"] }))
  await expect(page.getByText("Выберите вид цен, чтобы увидеть цены")).toBeVisible()
  await expect(page.getByRole("columnheader", { name: "Свободно" })).toHaveCount(0)
  await expect(cell(page, oil, "price")).toHaveText("—")
})

test("the catalog still picks when the columns fail, and they can be asked again", async ({ page }) => {
  let broken = true
  await open(page, () => broken ? null : full)
  await expect(page.getByText("Не удалось загрузить: «Свободно», «Цена»")).toBeVisible()
  await page.getByRole("button", { name: "Увеличить «Болт»" }).click()
  await expect(page.getByRole("textbox", { name: "Количество «Болт»" })).toHaveValue("1")
  broken = false
  await page.getByRole("status").getByRole("button", { name: "Повторить" }).click()
  await expect(cell(page, oil, "free")).toHaveText(/^1\s234,5$/)
  await expect(page.getByText("Не удалось загрузить")).toHaveCount(0)
})

const optionCell = (page: Page, item: { name: string }, column: string) =>
  page.getByRole("dialog").getByRole("option", { name: item.name }).locator(`[data-pick="${column}"]`)

test("the «Подбор» window shows the same columns and still moves its cart into the order", async ({ page }) => {
  const asked = await open(page, () => full, "window")
  const dialog = page.getByRole("dialog")
  await expect(optionCell(page, oil, "free")).toHaveText(/^1\s234,5$/)
  await expect(optionCell(page, oil, "price")).toHaveText(/^1\s999(,00)?$/)
  await expect(optionCell(page, bolt, "free")).toHaveText("0")
  await expect(optionCell(page, bolt, "price")).toHaveText("—")
  await expect(dialog.getByText("RUB", { exact: true })).toBeVisible()
  expect(asked[0]).toEqual({
    new: false, itemIds: [bolt.id, oil.id],
    document: { date: order.date, warehouseId: ids.address, currencyId: ids.adjustment, vatMode: "none" },
  })
  const calls = asked.length
  await dialog.getByRole("textbox", { name: "Поиск в справочнике" }).press("Enter")
  await dialog.getByRole("button", { name: /Перенести в документ/ }).click()
  await expect(dialog).toBeHidden()
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("1")
  expect(asked.length).toBe(calls)
})

test("a narrow «Подбор» window shows the name, the stock and the price without scrolling", async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 700 })
  await open(page, () => full, "window")
  await expect(optionCell(page, oil, "price")).toHaveText(/^1\s999(,00)?$/)
  const list = page.getByRole("listbox", { name: "Номенклатура" })
  const geometry = await list.evaluate((box) => {
    const cells = [...box.querySelectorAll('[role="option"]')[1].querySelectorAll("td")]
    const priced = cells.findIndex((cell) => cell.dataset.pick === "price")
    return {
      scrolls: box.scrollWidth > box.clientWidth, order: cells.slice(1, priced + 1).map((cell) => cell.dataset.pick ?? cell.textContent),
      name: cells[1].getBoundingClientRect().width, room: box.getBoundingClientRect().right - cells[priced].getBoundingClientRect().right,
    }
  })
  expect(geometry.scrolls).toBe(true)
  expect(geometry.order).toEqual([oil.name, "free", "price"])
  expect(geometry.name).toBeGreaterThan(130)
  expect(geometry.room).toBeGreaterThanOrEqual(0)
})

for (const width of [1280, 1366, 1600]) {
  test(`beside the groups the «Подбор» window keeps what decides a pick in view at ${width}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 768 })
    await open(page, () => full, "window", [{ ...oil, id: ids.address, name: "Масла", isFolder: true }])
    await expect(page.getByRole("dialog").getByRole("treeitem", { name: "Масла" })).toBeVisible()
    await expect(optionCell(page, oil, "price")).toHaveText(/^1\s999(,00)?$/)
    // The window takes its width with the groups, so the geometry is asked until it settles.
    await expect.poll(() => page.getByRole("listbox", { name: "Номенклатура" }).evaluate((box) => {
      const cells = [...box.querySelectorAll('[role="option"]')[1].querySelectorAll("td")]
      const [held, add] = cells.slice(-2).map((cell) => cell.getBoundingClientRect())
      const price = cells.find((cell) => cell.dataset.pick === "price")!.getBoundingClientRect()
      return { heldAfterPrice: held.left >= price.right, addInList: add.right <= box.getBoundingClientRect().right + 1, name: cells[1].clientWidth > 130 }
    })).toEqual({ heldAfterPrice: true, addInList: true, name: true })
  })
}

test("the «Подбор» window leaves out what the user may not see and recovers from a failure", async ({ page }) => {
  let broken = true
  await open(page, () => broken ? null : { ...full, hidden: ["price"], notes: ["Выберите склад, чтобы увидеть свободный остаток"] }, "window")
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("status")).toContainText("Не удалось загрузить: «Свободно», «Цена»")
  broken = false
  await dialog.getByRole("button", { name: "Повторить" }).click()
  await expect(dialog.getByRole("status")).toHaveText("Выберите склад, чтобы увидеть свободный остаток")
  await expect(optionCell(page, oil, "free")).toHaveText(/^1\s234,5$/)
  await expect(optionCell(page, oil, "price")).toHaveCount(0)
  // The keyboard stays in the search.
  await expect(dialog.getByRole("textbox", { name: "Поиск в справочнике" })).toBeFocused()
})

test("another item in a line takes away the price and the VAT rate of the old one, chosen or pasted", async ({ page }) => {
  await open(page, () => full)
  const [goods] = orderMeta.tableParts!
  const line: NonNullable<CustomerOrderResponse["goods"]>[number] = {
    lineId: ids.outflow, lineNo: 1, code: 1, itemId: oil.id, item: { id: oil.id, name: oil.name }, quantity: 2, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: money("0"), reserve: 0,
    price: money("50000"), amount: money("100000"), vatRateId: ids.merchant, vatRate: { id: ids.merchant, name: "22%" }, vatAmount: money("18033"), total: money("100000"), cancelled: 0, released: 0,
  }
  const writes: { goods: { itemId: string; quantity: number; price?: string; amount?: string; vatRateId?: string | null }[] }[] = []
  await page.route(/\/api\/v1\/meta\/(customer_order|CustomerOrder)$/, (route) => json(route, { ...orderMeta,
    fields: [...orderMeta.fields!, { name: "customerId", type: "reference", referenceType: "counterparty", label: "Покупатель" }],
    tableParts: [{ ...goods, columns: [goods.columns[0], goods.columns[1],
      { ...goods.columns[2], recalc: "amount/quantity", recalcOn: ["amount"], clearOn: ["itemId"] },
      { name: "amount", type: "money", label: "Сумма", recalc: "quantity*price" },
      { name: "vatRateId", type: "reference", referenceType: "vat_rate", label: "Ставка НДС", clearOn: ["itemId"] }] }] }))
  await page.route(`**/api/v1/document/customer-order/${order.id}`, (route) => {
    if (route.request().method() === "PUT") writes.push(route.request().postDataJSON())
    return json(route, { ...order, goods: [line] })
  })
  await page.route("**/api/v1/catalog/items/lookup?**", (route) => json(route, {
    items: [bolt, oil].map(({ id, name }) => ({ id, name })), hasMore: false, hasPrev: false, totalCount: 2 }))
  await page.reload()
  const value = (column: string) => page.locator(`td[data-field="goods.0.${column}"]`)
  await expect(value("price").locator("input")).toHaveValue("500,00")
  await expect(value("vatRateId")).toContainText("22%")

  await value("itemId").getByRole("combobox").click()
  await page.getByRole("option", { name: bolt.name }).click()
  await expect(value("price").locator("input")).toHaveValue("")
  await expect(value("amount").locator("input")).toHaveValue("0,00")
  await expect(value("vatRateId")).not.toContainText("22%")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  // The server prices a line that has neither and gives it the item's rate.
  expect(writes[0].goods).toMatchObject([{ lineId: line.lineId, itemId: bolt.id, quantity: 2, amount: "0" }])
  expect([writes[0].goods[0].price ?? null, writes[0].goods[0].vatRateId ?? null]).toEqual([null, null])

  await expect(value("price").locator("input")).toHaveValue("500,00")
  await value("itemId").evaluate((cell, name) => {
    const clipboardData = new DataTransfer()
    clipboardData.setData("text/plain", `${name}\t3\t700`)
    cell.dispatchEvent(new ClipboardEvent("paste", { bubbles: true, cancelable: true, clipboardData }))
  }, bolt.name)
  await expect(value("price").locator("input"), "a price pasted with the item stands").toHaveValue("700,00")
  await expect(value("amount").locator("input")).toHaveValue("2100,00")
  await expect(value("vatRateId")).not.toContainText("22%")
})
