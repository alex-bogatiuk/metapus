import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, ids, installSession, json } from "./helpers"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"

const path = "/processings/part_pick"
const catalogs = ["organization", "warehouse", "counterparty", "currency", "vehicle", "part_brand", "item", "price_type"]
const menu: ProcessingMetadataResponse = {
  key: "part_pick", label: "Подбор автозапчастей", description: "", type: "processing", subsystem: "Продажи", url: path,
  fields: [], tableParts: [], permission: "processing:part_pick:run",
  commands: ["offers", "transfer"].map(key => ({ key, label: key, mode: key === "offers" ? "view" : "atomic",
    sensitive: false, permission: "processing:part_pick:" + key, preview: key === "offers" })),
}
const part = {
  fromBrand: ids.network, fromArticle: "OC90", origin: "Bosch", brandId: ids.token, brand: "Mann", article: "W71275",
  name: "Фильтр", kind: "Эконом", priority: 2, fitment: { status: "check", note: "Сверьте резьбу" },
  supplierId: ids.merchant, supplier: "Мотор", delivery: 2, multiple: 2, stock: 8, price: "15400", inOrder: 0,
}
async function shop(page: Page, buyer: boolean) {
  const calls: JsonObject[] = []
  const errors: string[] = []
  page.on("pageerror", e => errors.push(e.message))
  page.on("console", e => { if (e.type() === "error") errors.push(e.text()) })
  const permissions = [menu.permission, "processing:part_pick:offers", "document:customer_order:read", ...catalogs.map(k => "catalog:" + k + ":read"),
    ...buyer ? ["register:supplier_offers:read", "register:supplier_prices:read"] : ["document:customer_order:create", "processing:part_pick:transfer", "catalog:item:create"]]
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const url = pathname.slice("/api/v1".length)
    if (url === "/auth/me/permissions") return json(route, { items: permissions })
    if (url === "/options" || url === "/meta/entities") return json(route, [])
    if (url === "/processings") return json(route, [menu])
    if (url === path) return json(route, menu)
    if (url.endsWith("/lookup")) return json(route, { items: [{ id: ids.wallet, name: "Golf", code: "WVWZZZ1JZXW000001" }], hasMore: false })
    if (url === "/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(route, refs.map(ref => ({ ...ref, presentation: "Golf", currencyCode: "RUB", decimalPlaces: 2,
        entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    if (url.endsWith("/preview")) {
      calls.push(req.postDataJSON())
      return json(route, { message: "Подбор", data: [buyer ? { ...part, purchase: "12345" } : part,
        { ...part, article: "K12", fitment: { status: "excluded", note: "" } }] })
    }
    if (url.endsWith("/run")) {
      calls.push(req.postDataJSON())
      return json(route, { result: { message: "Готово", data: { id: ids.address } } })
    }
    return json(route, commonAPIResponse(pathname) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(path)
  for (const label of ["Организация", "Склад", "Покупатель", "Валюта", "Автомобиль по VIN"]) {
    const combo = page.getByRole("combobox", { name: label, exact: true })
    await combo.click()
    if (label === "Автомобиль по VIN") await page.keyboard.type("WVWZZZ1JZXW000001")
    await page.getByRole("option", { name: /Golf/ }).first().click()
  }
  await page.getByLabel("Бренд или синоним").fill("Bosch")
  const input = page.getByLabel("Артикул, штрихкод или наименование")
  await input.fill("OC-90")
  await input.press("Enter")
  await expect(page.getByText("Сверьте резьбу")).toBeVisible()
  expect(calls[0]).toMatchObject({ query: "OC-90", brand: "Bosch", vehicleId: ids.wallet })
  return { calls, errors }
}

test("seller checks fitment, cancels and transfers a basket without purchase costs", async ({ page }) => {
  const { calls, errors } = await shop(page, false)
  const buttons = page.getByRole("button", { name: "В корзину" })
  await expect(buttons.last()).toBeDisabled()
  await expect(page.getByRole("columnheader", { name: "Закупка" })).toHaveCount(0)
  await buttons.first().click()
  await page.getByText("Очистить корзину").click()
  expect(calls).toHaveLength(1)
  await buttons.first().click()
  await expect(page.getByText("Создать заказ", { exact: true })).toBeDisabled()
  await page.getByLabel("Применяемость проверена").click()
  await page.getByLabel("Количество W71275").fill("4")
  await page.getByText("Создать заказ", { exact: true }).click()
  await expect.poll(() => calls.length).toBe(2)
  expect(calls[1].cart).toEqual([{ fromBrand: ids.network, fromArticle: "OC90", query: "OC-90", brandId: ids.token, article: "W71275", quantity: "4", price: "15400", supplierId: ids.merchant, checked: true }])
  expect(errors).toEqual([])
})

test("purchaser compares prices without creating orders", async ({ page }) => {
  await page.setViewportSize({ width: 820, height: 900 })
  const { errors } = await shop(page, true)
  await expect(page.getByText("123,45 RUB")).toBeVisible()
  await expect(page.getByRole("button", { name: "В корзину" })).toHaveCount(0)
  expect(errors).toEqual([])
})

test("the order opens selection on its saved version and reloads after appending", async ({ page }) => {
  const id = ids.outflow
  const url = "/document/customer-order/" + id
  const order = {
    id, version: 3, number: "ЗП-001", date: "2026-12-20T10:00:00Z", description: "", posted: false, postedVersion: 0,
    deletionMark: false, customerId: ids.merchant, warehouseId: ids.address, currencyId: ids.adjustment, organizationId: ids.network,
    vatMode: "none", status: "open", totalAmount: "0", goods: [], vin: "", mileage: 0, recommendations: [],
    currency: { id: ids.adjustment, name: "Рубль", decimalPlaces: 2 },
  }
  const meta = {
    key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order",
    presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
    fields: [{ name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
      { name: "description", type: "string", label: "Комментарий" }],
    tableParts: [], capabilities: { list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
      post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
      exportList: false, printForms: false, relatedDocuments: false, movements: false },
  }
  const calls: JsonObject[] = []
  let reloaded = false
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const key = pathname.slice("/api/v1".length)
    if (key === "/auth/me/permissions") return json(route, { items: [menu.permission, "processing:part_pick:offers",
      "processing:part_pick:transfer", "document:customer_order:read", "document:customer_order:update", "catalog:item:create"] })
    if (key === "/meta/entities") return json(route, [meta])
    if (key.startsWith("/meta/")) return json(route, meta)
    if (key === "/options") return json(route, [])
    if (key === "/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(route, refs.map(ref => ({ ...ref, presentation: "Golf", currencyCode: "RUB", decimalPlaces: 2,
        entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    if (key === url) {
      if (calls.length === 2) reloaded = true
      return json(route, order)
    }
    if (key.endsWith("/preview")) {
      calls.push(req.postDataJSON())
      return json(route, { message: "Подбор", data: [{ ...part, inOrder: 2, fitment: { status: "fits", note: "" } }] })
    }
    if (key.endsWith("/run")) {
      calls.push(req.postDataJSON())
      order.version++
      return json(route, { result: { message: "Готово", data: { id } } })
    }
    return json(route, commonAPIResponse(pathname) ?? [])
  })
  await page.goto("/documents/customer-orders/" + id)
  await page.getByRole("button", { name: "Подбор автозапчастей" }).click()
  await page.getByLabel("Артикул, штрихкод или наименование").fill("OC-90")
  await page.getByText("Найти запчасти").click()
  await expect(page.getByText("В заказе 2")).toBeVisible()
  await page.getByRole("button", { name: "В корзину" }).click()
  await page.getByRole("button", { name: "Добавить в заказ" }).click()
  await expect.poll(() => reloaded).toBe(true)
  for (const call of calls) expect(call).toMatchObject({ orderId: id, version: 3 })
})

test("the buyer edits a markup band in the currency of the price type", async ({ page }) => {
  const title = "Матрица наценок на запчасти"
  const register = { key: "part_markups", name: "part_markups", type: "register", registerKind: "information",
    readPermission: "register:part_markups:read", presentation: { singular: title, plural: title } }
  const fields = [
    { name: "priceTypeId", type: "reference", label: "Вид цен", referenceType: "price_type", required: true },
    { name: "priceGroupId", type: "reference", label: "Ценовая группа", referenceType: "price_group" },
    { name: "brandId", type: "reference", label: "Бренд", referenceType: "part_brand" },
    { name: "band", type: "string", label: "Название диапазона", required: true },
    { name: "currencyId", type: "reference", label: "Валюта вида цен", referenceType: "currency" },
    { name: "lowerPrice", type: "money", label: "От включительно", unitField: "currencyId" },
    { name: "upperPrice", type: "money", label: "До исключительно", unitField: "currencyId" },
    { name: "markup", type: "number", label: "Наценка (%)", valueScale: 10000 },
    { name: "roundingStep", type: "money", label: "Шаг округления", unitField: "currencyId" },
  ]
  const row = { id: "m1", band: "Масляные фильтры", priceTypeId: ids.token, priceType: { id: ids.token, name: "Розница" },
    currencyId: ids.network, currency: { id: ids.network, name: "Рубль", currencyCode: "RUB", decimalPlaces: 2 },
    lowerPrice: "0", upperPrice: "10000", markup: 25, roundingStep: "100" }
  const writes: JsonObject[] = []
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const key = pathname.slice("/api/v1".length)
    if (key === "/auth/me/permissions") return json(route, { items: [register.readPermission, "register:part_markups:update",
      "catalog:price_type:read", "catalog:currency:read", "catalog:part_brand:read", "catalog:price_group:read"] })
    if (key === "/meta/entities") return json(route, [register])
    if (key === "/meta/part_markups") return json(route, { ...register, editable: true, fields })
    if (key === "/registers/part_markups/records") return json(route, { items: [row], hasMore: false, hasPrev: false, totalCount: null })
    if (key.endsWith("/records/count")) return json(route, { totalCount: 1 })
    if (key.endsWith("/records/changes")) {
      writes.push(req.postDataJSON())
      return route.fulfill({ status: 204 })
    }
    if (key === "/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(route, refs.map(ref => ({ ...ref, presentation: ref.refId === ids.network ? "RUB" : "Розница", currencyCode: "RUB",
        decimalPlaces: 2, entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    return json(route, commonAPIResponse(pathname) ?? [])
  })
  await page.goto("/")
  await page.getByRole("button", { name: "Продажи", exact: true }).click()
  await page.getByRole("link", { name: title, exact: true }).press("Enter")
  await page.locator("#main-content").getByText("Масляные фильтры", { exact: true }).last().dblclick({ delay: 75 })
  const dialog = page.getByRole("dialog", { name: "Изменение записи" })
  const step = dialog.getByLabel("Шаг округления")
  await expect(step).toHaveValue("1,00")
  await step.fill("0,25")
  await step.press("Tab")
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog).toBeHidden()
  expect(writes).toMatchObject([{ original: { roundingStep: "100" }, record: { markup: 25, roundingStep: "25" } }])
})
