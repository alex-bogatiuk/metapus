import { expect, test, type Page } from "@playwright/test"
import type { SupplierOrderResponse, UpdateSupplierOrderRequest } from "@/configuration/trade/types/generated/http-contracts"
import type { ChangeRegisterRecordRequest, EntityMetadataResponse } from "@/types/generated/http-contracts"
import { minorUnits } from "@/lib/money"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const register = { key: "supplier_prices", name: "supplier_prices", type: "register", registerKind: "information",
  readPermission: "register:supplier_prices:read", presentation: { singular: "Закупочная цена", plural: "Закупочные цены" } }
const currency = { name: "currencyId", type: "reference", label: "Валюта", referenceType: "currency", required: true }
const fields = [
  { name: "period", label: "Период", type: "date", required: true },
  { name: "supplierId", label: "Поставщик", type: "reference", referenceType: "counterparty", required: true },
  { name: "itemId", label: "Товар", type: "reference", referenceType: "item", required: true },
  { name: "unit", label: "Единица товара", type: "string", required: true }, currency,
  { name: "validUntil", label: "Действует по", type: "date" },
  { name: "price", label: "Цена за единицу", type: "money", unitField: "currencyId" },
  { name: "withoutVat", label: "Без НДС", type: "boolean" },
]
const row = { id: "p1", period: "2026-11-03", validUntil: "2026-11-05", unit: "комплект", price: "12345", withoutVat: false,
  supplierId: ids.user, itemId: ids.token, currencyId: ids.network, currency: { id: ids.network, name: "Рубль", currencyCode: "RUB", decimalPlaces: 2 },
  item: { id: ids.token, name: "Колодки" }, supplier: { id: ids.user, name: "Поставщик" } }
const order: EntityMetadataResponse = {
  key: "supplier_order", name: "SupplierOrder", type: "document", routePrefix: "supplier-order",
  presentation: { singular: "Заказ поставщику", plural: "Заказы поставщикам" },
  capabilities: { list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true, post: false, unpost: false,
    repost: false, copy: true, batchAction: false, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false },
  fields: [{ name: "date", type: "datetime", label: "Дата" }, fields[1], currency, { ...currency, name: "priceCurrencyId", label: "Валюта прайса", required: false }],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    fields[2], { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
    { name: "price", type: "money", label: "Цена", recalc: "amount/quantity", recalcOn: ["amount"], clearOn: ["itemId"], noCopy: true },
    { name: "priceOrigin", type: "string", label: "Источник цены", readOnly: true },
    { name: "refreshPrice", type: "boolean", label: "Обновить цену при записи" },
    { name: "amount", type: "money", label: "Сумма", recalc: "quantity*price" },
  ] }],
}
const saved: SupplierOrderResponse = { id: ids.outflow, version: 1, deletionMark: false, posted: false, postedVersion: 0, number: "ЗС-1",
  date: "2026-11-03T10:00:00Z", basis: null, warehouseId: ids.wallet, supplierId: ids.user, currencyId: ids.network, vatMode: "none", status: "in_progress",
  totalAmount: minorUnits("24690"), goods: [{ lineId: ids.address, lineNo: 1, itemId: ids.token, quantity: 2, packages: 0, packageRatio: 0, code: 1,
    price: minorUnits("12345"), amount: minorUnits("24690"), priceOrigin: "Прайс", refreshPrice: false, vatAmount: minorUnits("0"), total: minorUnits("24690"), refused: 0, cancelled: 0 }] }
const url = "/registers/supplier_prices"
async function setup(page: Page, buyer = true) {
  const permissions = ["document:supplier_order:read", "document:supplier_order:create", "document:supplier_order:update", "catalog:currency:read", "catalog:item:read", "catalog:counterparty:read"]
  if (buyer) permissions.push(register.readPermission, "register:supplier_prices:update")
  const changes: ChangeRegisterRecordRequest[] = []
  const writes: UpdateSupplierOrderRequest[] = []
  const errors: string[] = []
  page.on("pageerror", e => errors.push(e.message))
  await installSession(page)
  const catalogs = ["item", "currency", "counterparty"].map((key, index) => ({ key, name: ["Item", "Currency", "Counterparty"][index],
    type: "catalog", routePrefix: ["items", "currencies", "counterparties"][index], presentation: { singular: key, plural: key } }))
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: permissions })
    if (path === "/meta/entities") return json(route, [register, { ...order, readPermission: "document:supplier_order:read" }, ...catalogs])
    if (path === "/meta/supplier_prices") return json(route, { ...register, editable: true, fields })
    if (path === "/meta/supplier_order" || path === "/meta/SupplierOrder") return json(route, order)
    if (path.includes("list-views") || path.endsWith("/filters") || path === "/options" || path === "/processings") return json(route, [])
    if (path === "/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(route, refs.map(ref => ({ ...ref, presentation: ref.refId === ids.network ? "RUB" : "Товар", currencyCode: "RUB",
        decimalPlaces: 2, entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    if (path === url + "/records") return json(route, { items: [row], hasMore: false, hasPrev: false, totalCount: null })
    if (path === url + "/records/count") return json(route, { totalCount: 1 })
    if (path === url + "/records/changes") {
      changes.push(req.postDataJSON())
      return route.fulfill({ status: 204 })
    }
    if (path === "/document/supplier-order/" + saved.id) {
      if (req.method() === "PUT") writes.push(req.postDataJSON())
      return json(route, saved)
    }
    return json(route, commonAPIResponse(pathname, erpUser) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  return { changes, writes, errors }
}

test("purchaser edits the price in its currency from the purchasing menu", async ({ page }) => {
  const { changes, errors } = await setup(page)
  await page.goto("/")
  await page.getByRole("button", { name: "Закупки и склад", exact: true }).click()
  await page.getByRole("link", { name: "Закупочные цены", exact: true }).press("Enter")
  await expect(page).toHaveURL(url)
  await page.locator("#main-content").getByText("комплект", { exact: true }).dblclick({ delay: 75 })
  const dialog = page.getByRole("dialog", { name: "Изменение записи" })
  const price = dialog.getByLabel("Цена за единицу")
  await expect(price).toHaveValue("123,45")
  await price.fill("125,75")
  await price.press("Tab")
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog).toBeHidden()
  expect(changes).toMatchObject([{ original: { price: "12345" }, record: { unit: "комплект", price: "12575", validUntil: row.validUntil } }])
  expect(errors).toEqual([])
})

test("order access alone does not open the purchase list", async ({ page }) => {
  await setup(page, false)
  await page.goto("/")
  await page.getByRole("button", { name: "Закупки и склад", exact: true }).click()
  await expect(page.getByRole("link", { name: "Закупочные цены" })).toHaveCount(0)
  await page.goto(url)
  await expect(page.locator("#main-content").getByRole("alert")).toContainText("Нет права на чтение")
})

test("copying an order keeps the quantity and leaves its price blank", async ({ page }) => {
  const { errors } = await setup(page)
  await page.goto("/documents/supplier-orders/new?copyFrom=" + saved.id)
  const cell = (name: string) => page.locator('[data-field="goods.0.' + name + '"]')
  await expect(cell("quantity").locator("input")).toHaveValue("2")
  await expect(cell("price").locator("input")).toHaveValue("")
  await expect(cell("refreshPrice").getByRole("switch")).not.toBeChecked()
  expect(errors).toEqual([])
})

for (const refresh of [false, true]) {
  test("order sends " + (refresh ? "explicit refresh" : "manual price"), async ({ page }) => {
    const { writes, errors } = await setup(page)
    await page.goto("/documents/supplier-orders/" + saved.id)
    const cell = (name: string) => page.locator('[data-field="goods.0.' + name + '"]')
    const price = cell("price").locator("input")
    await expect(price).toHaveValue("123,45")
    if (refresh) await cell("refreshPrice").getByRole("switch").click()
    else {
      await price.fill("115,50")
      await price.press("Tab")
      await expect(cell("amount").locator("input")).toHaveValue("231,00")
    }
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].goods?.[0]).toMatchObject(refresh ? { refreshPrice: true } : { price: "11550", amount: "23100" })
    expect(writes[0].goods?.[0]).not.toHaveProperty("priceOrigin")
    expect(errors).toEqual([])
  })
}
