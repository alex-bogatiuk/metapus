import { expect, test, type Page, type Route } from "@playwright/test"
import { minorUnits } from "@/lib/money"
import type { CustomerOrderResponse, GoodsReceiptResponse, PriceTypeResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json, refreshForm } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const units = [
  { id: ids.network, code: "RUB", decimalPlaces: 2 },
  { id: ids.merchant, code: "JPY", decimalPlaces: 0 },
  { id: ids.token, code: "KWD", decimalPlaces: 3 },
].map(unit => ({ ...unit, name: unit.code, isoCode: unit.code, symbol: unit.code, isBase: unit.code === "RUB", version: 1, deletionMark: false }))
const desk = { id: ids.wallet, code: "K", name: "Главная касса", version: 1, deletionMark: false, ownerId: ids.user, currencyId: ids.merchant }
const rubDesk = { ...desk, id: ids.address, code: "R", name: "Рублёвая касса", currencyId: ids.network }
const item = { id: ids.token, name: "Товар", code: "T001", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт" }
const supplier = { id: ids.user, name: "Поставщик", code: "S", isFolder: false, version: 1, deletionMark: false,
  type: "supplier", legalForm: "company", fullName: null, inn: null }
const warehouse = { id: ids.wallet, name: "Склад", code: "W", version: 1, deletionMark: false, address: "" }
const currency = { name: "currencyId", label: "Валюта", type: "reference", referenceType: "currency", required: true }
const capabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: true, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const receipt: EntityMetadataResponse = {
  key: "cash_receipt", name: "CashReceipt", type: "document", capabilities: { ...capabilities, post: true }, routePrefix: "cash-receipt",
  presentation: { singular: "Приходный кассовый ордер", plural: "Приходные кассовые ордера" },
  fields: [
    { name: "number", type: "string", label: "Номер" },
    { name: "date", type: "datetime", label: "Дата" },
    { name: "operation", type: "enum", label: "Вид операции", enumValues: [{ value: "other", label: "Прочее поступление" }] },
    { name: "cashDeskId", type: "reference", referenceType: "cash_desk", label: "Касса", required: true },
    currency, { name: "amount", type: "money", label: "Сумма" },
  ],
}
const goods: EntityMetadataResponse = {
  key: "goods_receipt", name: "GoodsReceipt", type: "document", capabilities, routePrefix: "goods-receipt",
  presentation: { singular: "Приходная накладная", plural: "Приходные накладные" },
  fields: [
    { name: "date", type: "datetime", label: "Дата" },
    { name: "supplierId", type: "reference", referenceType: "counterparty", label: "Поставщик" },
    { name: "warehouseId", type: "reference", referenceType: "warehouse", label: "Склад" },
    currency,
  ],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "price", type: "money", label: "Цена", recalc: "amount/quantity", recalcOn: ["amount"] },
    { name: "quantity", type: "number", label: "Количество", valueScale: 10000 },
    { name: "amount", type: "money", label: "Сумма", recalc: "quantity*price" },
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура" },
    { name: "vatAmount", type: "money", label: "НДС", clearOn: ["amount"] },
  ] }],
}
const priceType: EntityMetadataResponse = {
  key: "price_type", name: "PriceType", type: "catalog", routePrefix: "price-types",
  presentation: { singular: "Вид цен", plural: "Виды цен" },
  fields: [
    { name: "code", type: "string", label: "Код" }, { name: "name", type: "string", label: "Наименование" }, currency,
    { name: "basePriceTypeId", type: "reference", referenceType: "price_type", label: "Базовый вид цен" },
    { name: "markup", type: "number", valueScale: 10000, label: "Наценка (%)" },
    { name: "roundingStep", type: "money", label: "Шаг округления" },
  ],
}
const closing: EntityMetadataResponse = {
  key: "month_closing", name: "MonthClosing", type: "document", capabilities, routePrefix: "month-closing",
  presentation: { singular: "Закрытие месяца", plural: "Закрытия месяца" },
  fields: [{ name: "date", type: "datetime", label: "Дата" }, { ...currency, readOnly: true }],
}
const path = "/documents/cash-receipts/"
const field = (page: Page, name: string) => page.locator(`[data-field="${name}"]`)
const amount = (page: Page) => field(page, "amount").locator("input")
const save = (page: Page) => page.getByRole("button", { name: "Записать", exact: true })
async function choose(page: Page, name: string, value: string) {
  await field(page, name).getByRole("combobox").click()
  // Reference pickers may initially show only recent values.
  if (name === "currencyId" || name === "cashDeskId") await page.getByPlaceholder("Поиск…", { exact: true }).last().fill(value)
  await page.getByRole("option", { name: new RegExp(value) }).first().click()
}

interface SetupOptions {
  resolve?: (route: Route) => Promise<void>
  cellMode?: boolean
  noBase?: boolean
  postDelay?: Promise<void>
  /** Signs in without administrator rights, holding only these. */
  permissions?: string[]
}

async function setup(page: Page, url = path + "new", { resolve, cellMode, noBase, postDelay, permissions }: SetupOptions = {}) {
  await installSession(page, permissions ? erpUser : admin)
  const writes: { roundingStep?: string; markup?: number | string; amount?: string; currencyId?: string; goods?: { price: string; amount: string; quantity: number | string }[] }[] = []
  const saved = { id: ids.outflow, version: 1, deletionMark: false, posted: false, postedVersion: 0, number: "ПКО-1",
    date: "2026-11-25T10:00:00Z", operation: "other", basis: null, allocationMode: "auto", cashDeskId: desk.id, currencyId: ids.merchant, amount: "123" }
  const invoice: GoodsReceiptResponse = { ...saved, basis: null, number: "ПН-1", warehouseId: ids.wallet, supplierId: ids.user, currencyId: ids.network, vatMode: "none", inputVat: "cost", allocationMode: "auto", prepayment: [], totalAmount: minorUnits("12500"),
    goods: [{ markingCodes: "", lineId: ids.address, lineNo: 1, itemId: ids.token, quantity: 1, packages: 0, packageRatio: 0, price: minorUnits("12500"), amount: minorUnits("12500"), vatAmount: minorUnits("0"), total: minorUnits("12500") }] }
  const entries = { currency: units, cash_desk: [desk, rubDesk], item: [item], counterparty: [supplier], warehouse: [warehouse] }
  const catalogs = [
    { key: "item", name: "Item", routePrefix: "items", type: "catalog", presentation: { singular: "Товар", plural: "Товары" } },
    { key: "counterparty", name: "Counterparty", routePrefix: "counterparties", type: "catalog", presentation: { singular: "Контрагент", plural: "Контрагенты" } },
    { key: "warehouse", name: "Warehouse", routePrefix: "warehouses", type: "catalog", presentation: { singular: "Склад", plural: "Склады" } },
    { key: "currency", name: "Currency", routePrefix: "currencies", type: "catalog", presentation: { singular: "Валюта", plural: "Валюты" } },
    { key: "cash_desk", name: "CashDesk", routePrefix: "cash-desks", type: "catalog", presentation: { singular: "Касса", plural: "Кассы" } },
  ] as const
  await page.route("**/api/v1/**", async route => {
    const req = route.request()
    const { pathname, searchParams } = new URL(req.url())
    if (permissions && pathname === "/api/v1/auth/me") return json(route, erpUser)
    if (permissions && pathname === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
    if (cellMode && pathname === "/api/v1/me/preferences") {
      return json(route, { ...commonAPIResponse(pathname, admin), interface: { tablePartCellMode: true } })
    }
    if (pathname === "/api/v1/meta/entities") return json(route, [...catalogs, priceType, ...[receipt, goods, closing].map(({ fields: _fields, tableParts: _parts, ...summary }) => ({ ...summary, readPermission: `document:${summary.key}:read` }))])
    if (pathname === "/api/v1/catalog/price-types/" + ids.address) {
      const current: PriceTypeResponse = { id: ids.address, code: "PT", name: "Витрина", version: 1, deletionMark: false, currencyId: ids.network,
        isMain: false, basePriceTypeId: ids.wallet, markup: 10, roundingStep: minorUnits("125"), withoutVat: false }
      if (req.method() === "PUT") {
        writes.push(req.postDataJSON())
        return json(route, { ...current, ...req.postDataJSON() })
      }
      return json(route, current)
    }
    for (const meta of [receipt, goods, closing, priceType]) {
      if ([meta.name, meta.key].some(key => pathname === "/api/v1/meta/" + key)) return json(route, meta)
    }
    if (pathname === "/api/v1/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(route, refs.map(ref => {
        const unit = units.find(u => u.id === ref.refId)
        return { ...ref, presentation: unit?.code ?? desk.name, currencyCode: unit?.code, decimalPlaces: unit?.decimalPlaces,
          entityType: "catalog", number: "", date: "", posted: false, deletionMark: false }
      }))
    }
    for (const catalog of catalogs) {
      const prefix = "/api/v1/catalog/" + catalog.routePrefix
      const baseQuery = catalog.key === "currency" && searchParams.get("filter")?.includes('"is_base"')
      const items = noBase && baseQuery ? [] : entries[catalog.key]
      if (pathname === prefix + "/lookup") return json(route, { items: items.map(({ id, name, code }) => ({ id, name, code })), hasMore: false })
      if (pathname === prefix) return json(route, { items, hasMore: false, hasPrev: false, totalCount: items.length })
      if (pathname.startsWith(prefix + "/")) return json(route, items.find(item => pathname.endsWith(item.id)))
    }
    if (pathname.startsWith("/api/v1/document/") && ["POST", "PUT"].includes(req.method())) {
      const body = req.postData() ? req.postDataJSON() : {}
      writes.push(body)
      if (pathname === "/api/v1/document/cash-receipt") {
        await postDelay
        Object.assign(saved, body)
      }
      const original = pathname.includes("/goods-receipt") ? invoice : saved
      const response = { ...original, ...body }
      if (body.goods) response.goods = body.goods.map((row: object, index: number) => ({ lineId: ids.address, lineNo: index + 1, ...row }))
      return json(route, response, req.method() === "POST" ? 201 : 200)
    }
    if (pathname.endsWith("/goods-receipt/" + saved.id)) return json(route, invoice)
    if (pathname.endsWith("/cash-receipt/" + saved.id)) return json(route, saved)
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  if (resolve) await page.route("**/api/v1/resolve-refs", resolve)
  await page.goto(url)
  return writes
}

async function chooseDate(page: Page) {
  await field(page, "date").locator("button").first().click()
  await page.locator('[data-slot="calendar"] button').filter({ hasText: /^15$/ }).first().click()
  await page.keyboard.press("Escape")
}

async function openReceipt(page: Page, options?: SetupOptions) {
  const writes = await setup(page, path + "new", options)
  await chooseDate(page)
  await choose(page, "operation", "Прочее поступление")
  await expect(field(page, "amount")).toContainText("RUB")
  return writes
}

for (const [from, input, to, expected, minor] of [
  ["RUB", "100", "JPY", "100", "100"],
  ["JPY", "100", "RUB", "100,00", "10000"],
  ["KWD", "100,120", "RUB", "100,12", "10012"],
]) {
  test(`${from} → ${to} preserves the amount on save`, async ({ page }) => {
    const writes = await openReceipt(page)
    if (from !== "RUB") await choose(page, "currencyId", from)
    await expect(field(page, "amount")).toContainText(from)
    await amount(page).fill(input)
    await choose(page, "cashDeskId", to === "JPY" ? desk.name : rubDesk.name)
    await choose(page, "currencyId", to)
    await expect(field(page, "amount")).toContainText(to)
    await expect(amount(page)).toHaveValue(expected)
    await save(page).click()
    await expect.poll(() => writes).toHaveLength(1)
    expect(writes[0]).toMatchObject({ amount: minor, currencyId: units.find(u => u.code === to)?.id })
  })
}

test("fractional yen must be re-entered", async ({ page }) => {
  const writes = await openReceipt(page)
  await amount(page).fill("100,50")
  await choose(page, "cashDeskId", desk.name)
  await choose(page, "currencyId", "JPY")
  await expect(amount(page)).toHaveValue("")
  await expect(field(page, "amount")).toContainText("Введите сумму в JPY")
  await save(page).click()
  await expect(amount(page)).toHaveValue("")
  expect(writes).toHaveLength(0)
  await amount(page).fill("101")
  await save(page).click()
  await expect.poll(() => writes.map(w => w.amount)).toEqual(["101"])
})

test("restoring a JPY draft preserves minor units", async ({ page }) => {
  const writes = await openReceipt(page)
  await choose(page, "cashDeskId", desk.name)
  await choose(page, "currencyId", "JPY")
  await expect(field(page, "amount")).toContainText("JPY")
  await amount(page).fill("321")
  await page.locator('[data-tab-id="/"]').click()
  await expect(page).toHaveURL(/\/$/)
  await page.locator(`[data-tab-id="${path}new"]`).click()
  await expect(field(page, "amount")).toContainText("JPY")
  await expect(amount(page)).toHaveValue("321")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, amount: "321" }])
})

test("opening a stored receipt keeps its own currency", async ({ page }) => {
  const writes = await setup(page, path + ids.outflow)
  await expect(field(page, "amount")).toContainText("JPY")
  await expect(amount(page)).toHaveValue("123")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, amount: "123" }])
})

test("a goods receipt line keeps its unit price", async ({ page }) => {
  const writes = await setup(page, "/documents/goods-receipts/new")
  await chooseDate(page)
  await choose(page, "supplierId", supplier.name)
  await choose(page, "warehouseId", warehouse.name)
  await expect(page.locator('[data-table-part="goods"]')).toContainText("RUB")
  await page.getByRole("button", { name: "Добавить строку" }).click()
  const price = field(page, "goods.0.price").locator("input")
  await choose(page, "goods.0.itemId", item.name)
  await field(page, "goods.0.quantity").locator("input").fill("2")
  await field(page, "goods.0.amount").locator("input").fill("250")
  await price.fill("125")
  await price.blur()
  await expect(price).toHaveValue("125,00")
  await choose(page, "currencyId", "JPY")
  await expect(page.locator('[data-table-part="goods"]')).toContainText("JPY")
  await expect(price).toHaveValue("125")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, goods: [{ price: "125", amount: "250" }] }])
})

test("a line's VAT is typed over, emptied by hand and by a new amount", async ({ page }) => {
  const writes = await setup(page, invoicePath)
  const cell = (name: string) => field(page, `goods.0.${name}`).locator("input")
  await cell("vatAmount").fill("22,54")
  await cell("vatAmount").blur()
  await expect(cell("vatAmount")).toHaveValue("22,54")
  await cell("vatAmount").fill("")
  await cell("vatAmount").blur()
  await expect(cell("vatAmount")).toHaveValue("")
  await cell("price").fill("")
  await cell("price").blur()
  await expect(cell("price"), "an ordinary number takes its value back").toHaveValue("125,00")
  await cell("vatAmount").fill("22,53")
  await cell("quantity").fill("3")
  await cell("quantity").blur()
  await expect(cell("amount")).toHaveValue("375,00")
  await expect(cell("vatAmount")).toHaveValue("")
  await save(page).click()
  await expect.poll(() => writes.length).toBe(1)
  expect((writes[0] as { goods: object[] }).goods[0]).not.toHaveProperty("vatAmount")
})

test("a line's amount follows its quantity and price, and the price follows the amount", async ({ page }) => {
  const writes = await setup(page, invoicePath)
  const cell = (name: string) => field(page, `goods.0.${name}`).locator("input")
  await expect(cell("amount")).toHaveValue("125,00")
  await cell("quantity").fill("3")
  await cell("quantity").blur()
  await expect(cell("amount")).toHaveValue("375,00")
  await cell("price").fill("200")
  await cell("price").blur()
  await expect(cell("amount")).toHaveValue("600,00")
  // The supplier's amount stands as typed; only the price is worked out.
  await cell("amount").fill("1000")
  await cell("amount").blur()
  await expect(cell("price")).toHaveValue("333,33")
  await expect(cell("amount")).toHaveValue("1000,00")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ goods: [{ price: "33333", amount: "100000" }] }])
})

test("a new goods receipt starts in the base currency its columns show", async ({ page }) => {
  const writes = await setup(page, "/documents/goods-receipts/new")
  await expect(field(page, "currencyId").getByRole("combobox")).toContainText("RUB")
  await expect(page.locator('[data-table-part="goods"]')).toContainText("RUB")
  await chooseDate(page)
  await choose(page, "supplierId", supplier.name)
  await choose(page, "warehouseId", warehouse.name)
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.network }])
})

const invoicePath = "/documents/goods-receipts/" + ids.outflow
const currencyError = "Не удалось загрузить точность валюты"

test("returning to saved JPY rejects fractional RUB even when minor units match", async ({ page }) => {
  const writes = await setup(page, path + ids.outflow)
  await expect(amount(page)).toHaveValue("123")
  await choose(page, "currencyId", "RUB")
  await expect(amount(page)).toHaveValue("123,00")
  await amount(page).fill("1,23")
  await choose(page, "currencyId", "JPY")
  await expect(amount(page)).toHaveValue("")
  await expect(field(page, "amount")).toContainText("Введите сумму в JPY")
  await save(page).click()
  await expect(page.locator("[data-sonner-toast]").filter({ hasText: "Введите сумму в JPY" })).toBeVisible()
  expect(writes).toHaveLength(0)
  await amount(page).fill("124")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, amount: "124" }])
})

test("reload discards a pending conversion with the draft", async ({ page }) => {
  const writes = await setup(page, path + ids.outflow, { resolve: route =>
    route.request().postData()?.includes(ids.token) ? json(route, []) : route.fallback() })
  await expect(field(page, "amount")).toContainText("JPY")
  await choose(page, "currencyId", "RUB")
  await expect(amount(page)).toHaveValue("123,00")
  await choose(page, "currencyId", "KWD")
  await expect(field(page, "currencyId")).toContainText(currencyError)
  await refreshForm(page)
  await page.getByRole("alertdialog").getByRole("button", { name: "Обновить" }).click()
  await expect(field(page, "amount")).toContainText("JPY")
  await expect(amount(page)).toHaveValue("123")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, amount: "123" }])
})

test("editing quantity before RUB resolves preserves the stored price", async ({ page }) => {
  let release!: () => void
  const ready = new Promise<void>(resolve => { release = resolve })
  const writes = await setup(page, invoicePath, { resolve: async route => {
    await ready
    await route.fallback()
  } })
  const quantity = field(page, "goods.0.quantity").locator("input")
  try {
    await expect(field(page, "currencyId").getByRole("combobox")).toBeDisabled()
    await quantity.fill("2")
    await quantity.blur()
  } finally {
    release()
  }
  await expect(field(page, "goods.0.price").locator("input")).toHaveValue("125,00")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.network, goods: [{ price: "12500", amount: "25000" }] }])
  expect(Number(writes[0].goods?.[0].quantity)).toBe(2)
})

test("undo cannot restore RUB rows after switching to JPY", async ({ page }) => {
  const writes = await setup(page, invoicePath, { cellMode: true })
  const grid = page.locator('[data-table-part="goods"] [data-cell-mode="true"]')
  const price = field(page, "goods.0.price")
  await expect(grid).toBeVisible()
  await expect(price).toHaveText("125,00")
  await grid.getByRole("button", { name: "Добавить строку" }).click()
  const undo = grid.getByRole("button", { name: /^Отменить(:|$)/ })
  await expect(undo).toBeEnabled()
  await choose(page, "currencyId", "JPY")
  await expect(price).toHaveText("125")
  await expect(undo).toBeDisabled()
  await grid.press("Control+z")
  await expect(price).toHaveText("125")
  await field(page, "goods.1.quantity").click()
  await page.getByRole("button", { name: "Удалить строку", exact: true }).click()
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, goods: [{ price: "125", amount: "125" }] }])
})

test("month closing saves without a currency, which the server fills in", async ({ page }) => {
  const writes = await setup(page, "/documents/month-closings/new", { resolve: route => json(route, []) })
  await chooseDate(page)
  await save(page).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0]).not.toHaveProperty("currencyId")
})

test("unavailable scale explains blocked save and post and can be retried", async ({ page }) => {
  let unavailable = true
  const writes = await setup(page, path + ids.outflow, { resolve: route =>
    unavailable && route.request().postData()?.includes(ids.token) ? json(route, []) : route.fallback() })
  await expect(field(page, "amount")).toContainText("JPY")
  await choose(page, "currencyId", "KWD")
  const picker = field(page, "currencyId")
  await expect(picker.getByRole("alert")).toHaveText(currencyError)
  const notices = page.locator("[data-sonner-toast]").filter({ hasText: currencyError })
  await save(page).click()
  await expect(notices).toBeVisible()
  // An error stays for six seconds; the next one is told apart from it.
  await expect(notices).toHaveCount(0, { timeout: 9000 })
  await page.getByRole("button", { name: "Провести", exact: true }).click()
  await expect(notices).toBeVisible()
  expect(writes).toHaveLength(0)
  unavailable = false
  await picker.getByRole("button", { name: "Повторить" }).click()
  await expect(amount(page)).toHaveValue("123,000")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.token, amount: "123000" }])
})

test("deleting the last line then choosing a pending currency invalidates every undo path", async ({ page }) => {
  const jpy = Promise.withResolvers<void>()
  let resolving = false
  const writes = await setup(page, invoicePath, { cellMode: true, resolve: async route => {
    if (route.request().postData()?.includes(ids.merchant)) {
      resolving = true
      await jpy.promise
    }
    await route.fallback()
  } })
  const grid = page.locator('[data-table-part="goods"] [data-cell-mode="true"]')
  const undo = grid.getByRole("button", { name: /^Отменить(:|$)/ })
  await expect(grid).toContainText("RUB")
  await field(page, "goods.0.price").click()
  await grid.getByRole("button", { name: "Удалить строку", exact: true }).click()
  await expect(undo).toBeEnabled()
  try {
    await choose(page, "currencyId", "JPY")
    await page.locator("[data-sonner-toast]").getByRole("button", { name: "Вернуть" }).click()
    await expect.poll(() => resolving).toBe(true)
    await expect(undo).toBeDisabled()
    await grid.press("Control+z")
    // Only the empty entry line remains.
    await expect(field(page, "goods.1.price")).toHaveCount(0)
    await expect(field(page, "goods.0.price")).toBeEmpty()
  } finally {
    jpy.resolve()
  }
  await expect(grid).toContainText("JPY")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, goods: [] }])
})

async function returnToTab(page: Page, url: string) {
  await page.locator('[data-tab-id="/"]').click()
  await expect(page).toHaveURL(/\/$/)
  await page.locator(`[data-tab-id="${url}"]`).click()
  await expect(page).toHaveURL(new RegExp(url + "$"))
}

async function checkFirstSave(page: Page, switchTabs: boolean) {
  const post = Promise.withResolvers<void>()
  const writes = await openReceipt(page, { postDelay: post.promise })
  await choose(page, "cashDeskId", rubDesk.name)
  await choose(page, "currencyId", "RUB")
  await amount(page).fill("100")
  try {
    await save(page).click()
    await expect.poll(() => writes).toMatchObject([{ currencyId: ids.network, amount: "10000" }])
    await expect(field(page, "currencyId").getByRole("combobox")).toBeDisabled()
    if (switchTabs) {
      await returnToTab(page, path + "new")
      await expect(amount(page)).toHaveValue("100,00")
      await expect(field(page, "currencyId").getByRole("combobox")).toBeDisabled()
    }
  } finally {
    post.resolve()
  }
  await expect(page).toHaveURL(new RegExp(path + ids.outflow + "$"))
  await expect(amount(page)).toHaveValue("100,00")
  await choose(page, "cashDeskId", desk.name)
  await choose(page, "currencyId", "JPY")
  await expect(amount(page)).toHaveValue("100")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([
    { currencyId: ids.network, amount: "10000" },
    { currencyId: ids.merchant, amount: "100", version: 1 },
  ])
}

test("first save locks currency until the receipt moves to its saved tab", async ({ page }) => {
  await checkFirstSave(page, false)
})

test("first save keeps currency locked after switching tabs during POST", async ({ page }) => {
  await checkFirstSave(page, true)
})

test("a delayed scan cannot restore RUB amounts after reopening the tab in JPY", async ({ page }) => {
  const writes = await setup(page, invoicePath)
  const lookup = Promise.withResolvers<void>()
  const isScan = (url: URL) => url.pathname === "/api/v1/catalog/items" && url.searchParams.get("search") === item.code
  await page.route(isScan, async route => {
    await lookup.promise
    await route.fallback()
  })
  const price = field(page, "goods.0.price").locator("input")
  const total = field(page, "goods.0.amount").locator("input")
  const quantity = field(page, "goods.0.quantity").locator("input")
  await expect(price).toHaveValue("125,00")
  await expect(page.locator('[data-table-part="goods"][data-scan-target]')).toBeVisible()
  const requested = page.waitForRequest(request => isScan(new URL(request.url())))
  try {
    // Deliver the entire scanner burst in a single browser task.
    await page.evaluate(code => {
      for (const key of [...code, "Enter"]) {
        document.body.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }))
      }
    }, item.code)
    await requested
    await returnToTab(page, invoicePath)
    await expect(price).toHaveValue("125,00")
    await choose(page, "currencyId", "JPY")
    await expect(price).toHaveValue("125")
    await expect(total).toHaveValue("125")
  } finally {
    lookup.resolve()
  }
  const result = await (await requested).response()
  expect(await result?.json()).toMatchObject({ items: [{ id: item.id, code: item.code }] })
  await expect(quantity).toHaveValue("1")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{
    currencyId: ids.merchant, goods: [{ itemId: item.id, price: "125", amount: "125", quantity: 1 }],
  }])
})

test("a delayed scan applies to lines edited during its lookup", async ({ page }) => {
  const writes = await setup(page, invoicePath)
  const lookup = Promise.withResolvers<void>()
  const isScan = (url: URL) => url.pathname === "/api/v1/catalog/items" && url.searchParams.get("search") === item.code
  await page.route(isScan, async route => {
    await lookup.promise
    await route.fallback()
  })
  const quantity = field(page, "goods.0.quantity").locator("input")
  await expect(field(page, "goods.0.price").locator("input")).toHaveValue("125,00")
  await expect(page.locator('[data-table-part="goods"][data-scan-target]')).toBeVisible()
  const requested = page.waitForRequest(request => isScan(new URL(request.url())))
  try {
    await page.evaluate(code => {
      for (const key of [...code, "Enter"]) {
        document.body.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }))
      }
    }, item.code)
    await requested
    await quantity.fill("5")
    await quantity.blur()
  } finally {
    lookup.resolve()
  }
  await expect(quantity).toHaveValue("6")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{
    currencyId: ids.network, goods: [{ itemId: item.id, price: "12500", amount: "75000", quantity: 6 }],
  }])
})

for (const change of ["currency", "rows"]) {
  test(`paste cancels when ${change} change during item lookup`, async ({ page }) => {
    const writes = await setup(page, invoicePath)
    const lookup = Promise.withResolvers<void>()
    let searching = false
    await page.route(/\/api\/v1\/catalog\/items\?/, async route => {
      if (new URL(route.request().url()).searchParams.get("search") === item.name) {
        searching = true
        await lookup.promise
      }
      await route.fallback()
    })
    await expect(field(page, "goods.0.price").locator("input")).toHaveValue("125,00")
    try {
      await field(page, "goods.1.price").evaluate((cell, name) => {
        const data = new DataTransfer()
        data.setData("text/plain", `250\t1\t250\t${name}`)
        cell.dispatchEvent(new ClipboardEvent("paste", { bubbles: true, cancelable: true, clipboardData: data }))
      }, item.name)
      await expect.poll(() => searching).toBe(true)
      if (change === "currency") {
        await choose(page, "currencyId", "JPY")
        await expect(field(page, "goods.0.amount").locator("input")).toHaveValue("125")
      } else {
        const price = field(page, "goods.0.price").locator("input")
        await price.fill("130")
        await price.blur()
        await field(page, "goods.0.amount").locator("input").fill("130")
      }
    } finally {
      lookup.resolve()
    }
    await expect(page.locator("[data-sonner-toast]").filter({ hasText: "Вставка отменена" })).toBeVisible()
    await save(page).click()
    const minor = change === "currency" ? "125" : "13000"
    await expect.poll(() => writes).toMatchObject([{
      currencyId: change === "currency" ? ids.merchant : ids.network,
      goods: [{ itemId: item.id, price: minor, amount: minor }],
    }])
  })
}

test("choosing the cash desk fills in its currency", async ({ page }) => {
  const writes = await openReceipt(page)
  await amount(page).fill("100")
  await choose(page, "cashDeskId", desk.name)
  await expect(field(page, "currencyId").getByRole("combobox")).toContainText("JPY")
  await expect(field(page, "amount")).toContainText("JPY")
  await expect(amount(page)).toHaveValue("100")
  await choose(page, "cashDeskId", rubDesk.name)
  await expect(field(page, "currencyId").getByRole("combobox")).toContainText("RUB")
  await expect(amount(page)).toHaveValue("100,00")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ cashDeskId: rubDesk.id, currencyId: ids.network, amount: "10000" }])
})

test("a new document is dated now, says who numbers it and is posted at once", async ({ page }) => {
  const opened = Date.now()
  const writes = await setup(page)
  await expect(field(page, "number").locator("input")).toHaveAttribute("placeholder", "Присвоится при записи")
  await expect(field(page, "date").getByRole("button").first()).toHaveAttribute("data-empty", "false")
  await expect(page.locator(`[data-tab-id="${path}new"]`)).not.toHaveAttribute("data-dirty", "true")
  await choose(page, "operation", "Прочее поступление")
  await choose(page, "cashDeskId", rubDesk.name)
  await expect(field(page, "currencyId").getByRole("combobox")).toContainText("RUB")
  await amount(page).fill("100")
  await page.getByRole("button", { name: "Провести и закрыть", exact: true }).click()
  await expect(page.locator(`[data-tab-id="${path}new"]`)).toHaveCount(0)
  await expect(page.locator("[data-sonner-toast]").filter({ hasText: "Проведено" })).toBeVisible()
  expect(writes).toMatchObject([{ postImmediately: true, cashDeskId: rubDesk.id, amount: "10000" }])
  const date = Date.parse(String((writes[0] as { date?: string }).date))
  expect(date).toBeGreaterThanOrEqual(opened - 1000)
  expect(date).toBeLessThanOrEqual(Date.now())
})

test("a copy of a document is dated now, not by its source", async ({ page }) => {
  const opened = Date.now()
  const writes = await setup(page, `${path}new?copyFrom=${ids.outflow}`)
  await expect(amount(page)).toHaveValue("123")
  await expect(page.locator(`[data-tab-id="${path}new"]`)).toContainText("(копия)")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ cashDeskId: desk.id, amount: "123" }])
  expect(Date.parse(String((writes[0] as { date?: string }).date))).toBeGreaterThanOrEqual(opened - 1000)
})

test("a new document that fails to post stays in the form and can be saved as a draft", async ({ page }) => {
  const writes = await openReceipt(page)
  await choose(page, "cashDeskId", rubDesk.name)
  await amount(page).fill("100")
  await page.route("**/api/v1/document/cash-receipt", (route) => route.request().postDataJSON()?.postImmediately
    ? json(route, { code: "BUSINESS_RULE", message: "Период закрыт" }, 422) : route.fallback())
  await page.getByRole("button", { name: "Провести", exact: true }).click()
  await expect(page.locator("[data-sonner-toast]").filter({ hasText: "Период закрыт" })).toBeVisible()
  await expect(page).toHaveURL(new RegExp(path + "new$"))
  await expect(amount(page)).toHaveValue("100,00")
  expect(writes).toHaveLength(0)
  await save(page).click()
  await expect.poll(() => writes).toHaveLength(1)
  expect(writes[0]).not.toHaveProperty("postImmediately")
})

test("without the right to post a new document is only saved", async ({ page }) => {
  await setup(page, path + "new", { permissions: ["document:cash_receipt:read", "document:cash_receipt:create"] })
  await expect(page.getByRole("button", { name: "Записать и закрыть", exact: true })).toBeEnabled()
  await expect(page.getByRole("button", { name: /^Провести/ })).toHaveCount(0)
})

test("a new receipt can select JPY without a base currency", async ({ page }) => {
  const writes = await setup(page, path + "new", { noBase: true })
  await expect(field(page, "currencyId")).toContainText(currencyError)
  await expect(amount(page)).toBeDisabled()
  await chooseDate(page)
  await choose(page, "operation", "Прочее поступление")
  await choose(page, "cashDeskId", desk.name)
  await choose(page, "currencyId", "JPY")
  await expect(field(page, "amount")).toContainText("JPY")
  await amount(page).fill("100")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, amount: "100" }])
})

test("replacing unavailable KWD with RUB keeps the original JPY scale", async ({ page }) => {
  const writes = await setup(page, path + ids.outflow, { resolve: route =>
    route.request().postData()?.includes(ids.token) ? json(route, []) : route.fallback() })
  await expect(field(page, "amount")).toContainText("JPY")
  await expect(amount(page)).toHaveValue("123")
  await choose(page, "currencyId", "KWD")
  await expect(field(page, "currencyId")).toContainText(currencyError)
  await expect(amount(page)).toBeDisabled()
  await choose(page, "currencyId", "RUB")
  await expect(amount(page)).toHaveValue("123,00")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.network, amount: "12300" }])
})

test("a fractional line amount blocks JPY save until corrected", async ({ page }) => {
  const writes = await setup(page, invoicePath)
  const total = field(page, "goods.0.amount").locator("input")
  await expect(total).toHaveValue("125,00")
  await total.fill("125,50")
  await total.blur()
  await choose(page, "currencyId", "JPY")
  await expect(total).toHaveValue("")
  // The price followed the amount, so it has no JPY value either; the new amount gives both.
  await expect(page.getByRole("alert").filter({ hasText: "Строка 1, Цена" })).toContainText("Введите сумму в JPY")
  await save(page).click()
  await expect(page.locator("[data-sonner-toast]").filter({ hasText: "Введите сумму в JPY" })).toBeVisible()
  expect(writes).toHaveLength(0)
  await total.fill("126")
  await save(page).click()
  await expect.poll(() => writes).toMatchObject([{ currencyId: ids.merchant, goods: [{ price: "126", amount: "126" }] }])
})

const order: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", capabilities, routePrefix: "customer-order",
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  fields: [
    { name: "number", type: "string", label: "Номер" },
    { name: "date", type: "datetime", label: "Дата" },
    { name: "warehouseId", type: "reference", referenceType: "warehouse", label: "Склад", required: true },
    currency,
    { name: "status", type: "enum", label: "Статус", readOnly: true, enumValues: [{ value: "in_progress", label: "В работе" }] },
    { name: "totalAmount", type: "money", label: "Сумма", readOnly: true },
    { name: "description", type: "string", label: "Комментарий" },
  ],
  statuses: { field: "status", initial: "in_progress", values: [{ value: "in_progress", label: "В работе" }] },
  tableParts: [{ name: "goods", label: "Товары", columns: [{ name: "quantity", type: "number", label: "Количество", valueScale: 10000 }] }],
}
async function openOrder(page: Page, record: string, state: Partial<CustomerOrderResponse> = {}) {
  await setup(page)
  const saved: CustomerOrderResponse = {
    id: ids.outflow, version: 1, deletionMark: false, posted: false, postedVersion: 0, number: "ЗП-1", date: "2026-12-10T09:00:00Z", description: "Позвонить",
    customerId: ids.user, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", status: "in_progress", totalAmount: minorUnits("450000"), goods: [], ...state,
  }
  const { fields: _fields, tableParts: _parts, statuses: _statuses, ...summary } = order
  await page.route("**/api/v1/meta/entities", (route) => json(route, [summary]))
  await page.route(/\/api\/v1\/meta\/(customer_order|CustomerOrder)$/, (route) => json(route, order))
  await page.route(`**/api/v1/document/customer-order/${ids.outflow}**`, (route) =>
    json(route, route.request().method() === "GET" ? saved : { ...saved, ...route.request().postDataJSON(), totalAmount: "500000", version: 2 }))
  await page.goto(`/documents/customer-orders/${record}`)
}
const total = (page: Page) => page.locator('[data-form-zone="totals"] [data-field="totalAmount"]')

for (const [name, state, icon] of [
  ["Черновик", {}, "circle"], ["Проведён", { posted: true, postedVersion: 1 }, "circle-check"], ["Помечен на удаление", { deletionMark: true }, "ban"],
] as const) {
  test(`«${name}» is the icon of the list beside the title, with its name in a hint`, async ({ page }) => {
    await openOrder(page, ids.outflow, state)
    const mark = page.locator("[data-document-state]")
    await expect(mark).toHaveAccessibleName(name)
    await expect(mark).toHaveAttribute("title", name)
    await expect(mark).toHaveText("")
    await expect(mark.locator(`svg.lucide-${icon}`)).toBeVisible()
    const [title, sign, stage] = await Promise.all([page.locator("h1"), mark, page.locator("[data-stage]")].map((l) => l.boundingBox()))
    expect(sign!.x).toBeGreaterThan(title!.x + title!.width)
    expect(sign!.x + sign!.width).toBeLessThan(stage!.x)
  })
}

test("an order tells its status beside the title and its total beside the comment", async ({ page }) => {
  await openOrder(page, ids.outflow)
  await expect(page.locator("[data-stage]")).toHaveText("В работе")
  await expect(page.locator("[data-stage]")).toHaveCSS("border-top-color", "rgba(0, 0, 0, 0)")
  await expect(page.locator("[data-stage]")).toHaveCSS("text-transform", "none")
  await expect(total(page)).toContainText("4 500,00 RUB")
  await expect(field(page, "status")).toHaveCount(0)
  await expect(page.getByText("Сведения", { exact: true })).toHaveCount(0)
  const comment = field(page, "description").locator("input")
  const [left, right] = [(await comment.boundingBox())!, (await total(page).boundingBox())!]
  expect(right.x).toBeGreaterThan(left.x + left.width)
  expect(right.y).toBeLessThan(left.y + left.height)

  // The comment changes no amount; a line or a term does, until it is saved.
  await comment.fill("Позвонить завтра")
  await expect(total(page)).not.toHaveAttribute("data-stale")
  await page.getByRole("button", { name: "Добавить строку", exact: true }).click()
  await expect(total(page)).toHaveAttribute("title", "Пересчитается при записи")
  await expect(total(page)).toContainText("4 500,00 RUB")

  await page.setViewportSize({ width: 375, height: 700 })
  await expect(total(page).getByText("Пересчитается при записи")).toBeVisible()
  expect((await total(page).boundingBox())!.y).toBeGreaterThan((await comment.boundingBox())!.y)
})

test("a new order has no status yet, and its total waits for saving", async ({ page }) => {
  await openOrder(page, "new")
  await expect(total(page)).toContainText("—")
  await expect(total(page)).toHaveAttribute("title", "Рассчитается при записи")
  await expect(page.locator("[data-stage]")).toHaveCount(0)
})

test("what only the server fills is in an open section among the requisites", async ({ page }) => {
  await setup(page)
  await page.route(/\/api\/v1\/meta\/(month_closing|MonthClosing)$/, (route) => json(route, { ...closing, fields: closing.fields.map((field) => ({ ...field, required: false })) }))
  await page.route(`**/api/v1/document/month-closing/${ids.outflow}`, (route) => json(route, {
    id: ids.outflow, version: 1, deletionMark: false, posted: false, postedVersion: 0, number: "ЗМ-1", date: "2026-12-31T00:00:00Z", currencyId: ids.network,
  }))
  await page.goto(`/documents/month-closings/${ids.outflow}`)
  const details = page.getByRole("region", { name: "Сведения" })
  await expect(details.locator('[data-field="currencyId"]')).toContainText("RUB")
})

test("the rounding step of a derived price follows the catalog currency", async ({ page }) => {
  const writes = await setup(page, "/catalogs/price-types/" + ids.address)
  const step = field(page, "roundingStep").locator("input")
  await expect(step).toHaveValue("1,25")
  await choose(page, "currencyId", "KWD")
  await expect(field(page, "roundingStep")).toContainText("KWD")
  await step.fill("1,125")
  await step.press("Tab")
  await save(page).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0]).toMatchObject({ roundingStep: "1125", currencyId: ids.token, basePriceTypeId: ids.wallet })
})
