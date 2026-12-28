import { expect, test } from "@playwright/test"
import type { CreateCustomerOrderRequest, CustomerOrderResponse, WorkOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import { minorUnitsSchema } from "@/lib/money"
import type { EntityMetadataResponse, ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const zero = minorUnitsSchema.parse("0")
const supplyMeta: ProcessingMetadataResponse = {
  key: "work_order_supply", label: "Наличие по заказ-наряду", subsystem: "Закупки и склад", description: "", url: "/processings/work_order_supply", tableParts: [],
  permission: "processing:work_order_supply:run", type: "processing",
  fields: [{ name: "workOrderId", type: "reference", referenceType: "work_order", label: "Заказ-наряд", required: true }],
  commands: [{ key: "status", label: "Показать обеспечение", mode: "view", preview: true, permission: "processing:work_order_supply:run", sensitive: false }],
}
const capabilities: EntityMetadataResponse["capabilities"] = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: false, post: false, unpost: false, repost: false,
  copy: true, batchAction: false, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const jobMeta: EntityMetadataResponse = {
  key: "work_order", name: "WorkOrder", type: "document", routePrefix: "work-order", capabilities,
  presentation: { singular: "Заказ-наряд", plural: "Заказ-наряды" },
  fields: [{ name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" }],
  tableParts: [],
}
const orderMeta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order", capabilities,
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  fields: [
    { name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
    { name: "workOrderId", type: "reference", referenceType: "work_order", label: "Заказ-наряд", noCopy: true },
  ],
  tableParts: [{ name: "goods", label: "Товары и услуги", fillLabel: "Заполнить по заказ-наряду", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
    { name: "reserve", type: "number", valueScale: 10000, label: "Резерв" },
    { name: "workOrderLine", type: "integer", label: "Строка наряда", noTotal: true, noCopy: true },
  ] }],
}
const job: WorkOrderResponse = {
  id: ids.token, number: "ЗН-7", date: "2026-12-20T10:00:00Z", posted: true, postedVersion: 1, deletionMark: false, version: 1,
  customerId: ids.merchant, currencyId: ids.network, vatMode: "none", status: "in_progress", appliedAdvance: zero, totalAmount: zero, workshopStock: false,
}
const line = (code: number, quantity: number, reserve: number): NonNullable<CustomerOrderResponse["goods"]>[number] => ({
  lineId: code === 5 ? ids.address : ids.wallet, lineNo: code - 4, code: 0, itemId: ids.outflow, itemKind: "goods", unit: "шт", timeNorm: 0,
  tariff: zero, quantity, reserve, price: zero, amount: zero, vatAmount: zero, total: zero, cancelled: 0, released: 0, workOrderLine: code,
})
const draft: CustomerOrderResponse = {
  id: ids.adjustment, number: "", date: "2026-12-20T10:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 0,
  organizationId: ids.network, customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", status: "open", totalAmount: zero,
  workOrderId: job.id, goods: [line(5, 2, 2)],
}

const command = (name: string) => `/api/v1/processings/work_order_supply/commands/${name}/preview`
const other = ids.wallet
const line0 = { code: 5, work: 11, item: "Фильтр масляный", required: 4, inWorkshop: 1, reserved: 1, coming: 1, free: 1.5, lacking: 0, unordered: 0, unplaced: 1 }
const line1 = { code: 6, item: "Масло 5W-30", required: 2, inWorkshop: 0, reserved: 0, coming: 0, free: 0, lacking: 2, unordered: 2, unplaced: 0, available: 0, state: "lacking", label: "Не хватает" }
const main = { id: ids.network, name: "Основной склад" }
const hall = { id: other, name: "Зал" }
const status = (warehouse: typeof main) => ({
  active: true, workshop: true, issuable: true, warehouse, warehouses: [hall, main],
  order: { id: ids.adjustment, name: "Заказ покупателя ЗП-12", url: `/documents/customer-order/${ids.adjustment}`, moves: true },
  lines: [
    { ...line0, ...(warehouse === main ? { available: 1.5, state: "partly", label: "Можно выдать частично" } : { available: 3, state: "ready", label: "Можно выдать" }) },
    line1,
  ],
  surplus: [{ item: "Прокладка", reserved: 2, coming: 0 }],
})
const none = { quantity: 0, total: 0, documents: [], places: [] }
const trace = {
  code: 5, item: "Фильтр масляный", itemId: ids.outflow,
  workshop: { quantity: 1, total: 1, places: [], documents: [
    { name: "Выдача в цех ВЦ-1", url: `/documents/workshop-issues/${ids.address}`, date: "2026-12-21T10:00:00Z", warehouse: "Основной склад", quantity: 2 },
    { name: "", warehouse: "", quantity: -1 },
  ] },
  reserved: { quantity: 1, total: 3, documents: [], places: [{ id: ids.network, name: "Основной склад", quantity: 1 }, { name: "", quantity: 2 }] },
  coming: { ...none, quantity: 1, total: 1, documents: [
    { name: "Заказ поставщику ЗС-3", url: `/documents/supplier-orders/${ids.merchant}`, expected: "2026-12-30", warehouse: "Зал", quantity: 1 },
  ] },
  free: { ...none, quantity: 1.5, total: 1.5, places: [{ id: other, name: "Зал", quantity: 1.5 }] },
}

test("the work order tells in words what each warehouse can give and leads to what follows", async ({ page }) => {
  const asked: object[] = []
  let answers = 0
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const request = call.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") return json(call, [jobMeta])
    if (pathname === "/api/v1/meta/WorkOrder" || pathname === "/api/v1/meta/work_order") return json(call, jobMeta)
    if (pathname === `/api/v1/document/work-order/${job.id}`) return json(call, job)
    if (pathname === command("status")) {
      const body = request.postDataJSON()
      asked.push(body)
      if (++answers === 1) return json(call, { code: "INTERNAL_ERROR", message: "Ошибка сервера", details: {} }, 500)
      return json(call, { message: "", data: status(body.warehouseId === other ? hall : main) })
    }
    if (pathname === command("trace")) return json(call, { message: "", data: trace })
    return json(call, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/work-orders/${job.id}`)
  const panel = page.locator("details", { hasText: "Обеспечение товарами и материалами" })
  await expect(panel).toBeVisible()
  expect(asked).toEqual([])
  await panel.locator("summary").click()
  await expect(panel.getByRole("alert")).toBeVisible()
  await panel.getByRole("button", { name: "Обновить" }).click()
  await expect(panel.getByRole("columnheader")).toHaveText(["Номенклатура", "Состояние", "Нужно", "В цехе", "В резерве", "Едет", "Свободно", "Не хватает", "Можно выдать"])
  const row = panel.getByRole("row", { name: /Фильтр масляный/ })
  await expect(row.getByRole("cell")).toHaveText(["Фильтр масляный · работа 11", "Можно выдать частично", "4", "1", "1", "1", "1,5", "0", "1,5"])
  await expect(panel.getByRole("row", { name: /Масло/ }).getByRole("cell").nth(1)).toHaveText("Не хватает")
  await expect(panel.getByText("Прокладка: в резерве 2")).toBeVisible()
  await expect(panel.getByRole("link", { name: "Заказ покупателя ЗП-12" })).toBeVisible()
  await expect(panel.getByText("Часть деталей не вошла в заказ покупателя")).toBeVisible()
  await expect(panel.getByRole("link", { name: "Заказать недостающее" })).toHaveCount(0)

  // Another warehouse, chosen from the keyboard: the issue changes, the supply does not.
  const warehouse = panel.getByRole("combobox", { name: "Склад выдачи" })
  await warehouse.press("Enter")
  await page.getByRole("option", { name: "Зал" }).press("Enter")
  await expect(row.getByRole("cell")).toHaveText(["Фильтр масляный · работа 11", "Можно выдать", "4", "1", "1", "1", "1,5", "0", "3"])
  expect(asked.at(-1)).toEqual({ workOrderId: job.id, warehouseId: other })
  for (const [name, path, query] of [
    ["Выдать в цех", "/documents/workshop-issues/new", { basisType: "work_order", basisId: job.id, "basis.warehouseId": other }],
    ["Вернуть из цеха", "/documents/workshop-returns/new", { basisType: "work_order", basisId: job.id, "basis.warehouseId": other }],
    ["Заказать поставщику", "/documents/supplier-orders/new", { basisType: "customer_order", basisId: ids.adjustment }],
  ] as const) {
    const url = new URL(await panel.getByRole("link", { name }).getAttribute("href") ?? "", "http://localhost")
    expect(url.pathname).toBe(path)
    expect(Object.fromEntries(url.searchParams)).toMatchObject(query)
  }

  const toggle = row.getByRole("button", { name: /Документы: Фильтр масляный/ })
  await toggle.press("Enter")
  await expect(toggle).toHaveAttribute("aria-expanded", "true")
  const details = page.locator(`[id="${await toggle.getAttribute("aria-controls")}"]`)
  await expect(details.getByRole("listitem")).toHaveText([
    "Выдача в цех ВЦ-1: +2, Основной склад", "Недоступные документы: -1", "Основной склад: 1", "Недоступный склад: 2",
    "Заказ поставщику ЗС-3: 1, Зал, ожидается 30.12.2026", "Зал: 1,5",
  ])
  await expect(details.getByText("всего по номенклатуре 3")).toBeVisible()
  await expect(details.getByRole("link", { name: "Остатки номенклатуры" })).toHaveAttribute("href", `/reports/trade-stock-balances?f.item_id=${ids.outflow}`)
  await toggle.press("Space")
  await expect(toggle).toHaveAttribute("aria-expanded", "false")
})

test("on a narrow screen the page does not scroll sideways and the state stays in sight", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const { pathname } = new URL(call.request().url())
    if (pathname === "/api/v1/processings/work_order_supply") return json(call, supplyMeta)
    if (pathname === command("status")) return json(call, { message: "", data: status(main) })
    if (pathname === `/api/v1/document/work-order/${job.id}`) return json(call, job)
    if (pathname === "/api/v1/document/work-order/lookup") return json(call, { items: [{ id: job.id, number: "ЗН-7" }], hasMore: false })
    return json(call, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto("/processings/work_order_supply")
  await expect(page.getByRole("heading", { name: "Наличие по заказ-наряду" })).toBeVisible()
  await page.locator("#supply-work-order").click()
  await page.getByRole("option", { name: /ЗН-7/ }).click()
  const state = page.getByText("Можно выдать частично", { exact: true })
  await expect(state).toBeInViewport({ ratio: 1 })
  await expect(page.getByRole("link", { name: "Выдать в цех" })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  const box = await state.boundingBox()
  expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(390)
})

test("the new document is asked for the chosen warehouse, each in a tab of its own", async ({ page }) => {
  const asked: string[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const url = new URL(call.request().url())
    if (url.pathname === "/api/v1/meta/entities") return json(call, [orderMeta, jobMeta])
    if (url.pathname === "/api/v1/meta/CustomerOrder" || url.pathname === "/api/v1/meta/customer_order") return json(call, orderMeta)
    if (url.pathname === `/api/v1/document/customer-order/based-on/work_order/${job.id}`) {
      asked.push(url.search)
      return json(call, draft)
    }
    return json(call, commonAPIResponse(url.pathname, admin) ?? [])
  })
  for (const warehouse of [ids.wallet, ids.network]) {
    await page.goto(`/documents/customer-orders/new?basisType=work_order&basisId=${job.id}&basis.warehouseId=${warehouse}&draft=${job.id}.${warehouse}`)
    await expect(page.locator('td[data-field="goods.0.workOrderLine"] input')).toHaveValue("5")
  }
  expect([...new Set(asked)]).toEqual([`?warehouseId=${ids.wallet}`, `?warehouseId=${ids.network}`])
})

test("a reader who may not see the supply sees only the history", async ({ page }) => {
  await installSession(page, erpUser)
  await page.route("**/api/v1/**", (call) => {
    const { pathname } = new URL(call.request().url())
    if (pathname === "/api/v1/auth/me/permissions" || pathname.endsWith("/permissions")) return json(call, { items: ["document:work_order:read"] })
    if (pathname === "/api/v1/meta/entities") return json(call, [jobMeta])
    if (pathname === "/api/v1/meta/WorkOrder" || pathname === "/api/v1/meta/work_order") return json(call, jobMeta)
    if (pathname === `/api/v1/document/work-order/${job.id}`) return json(call, job)
    return json(call, commonAPIResponse(pathname, erpUser) ?? [])
  })
  await page.goto(`/documents/work-orders/${job.id}`)
  await expect(page.getByText("История состояний", { exact: true })).toBeVisible()
  await expect(page.getByText("Обеспечение товарами и материалами")).toHaveCount(0)
})

test("an order for a work order is entered on it, filled again and saved with its lines", async ({ page }) => {
  const writes: CreateCustomerOrderRequest[] = []
  const fills: { document: { workOrderId?: string } }[] = []
  const api = "/api/v1/document/customer-order"
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const request = call.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") return json(call, [orderMeta, jobMeta])
    if (pathname === "/api/v1/meta/CustomerOrder" || pathname === "/api/v1/meta/customer_order") return json(call, orderMeta)
    if (pathname === `${api}/based-on/work_order/${job.id}`) return json(call, draft)
    if (pathname === `${api}/fill/goods`) {
      fills.push(request.postDataJSON())
      return json(call, { ...draft, goods: [line(5, 2, 2), line(6, 4, 0)] })
    }
    if (pathname === api && request.method() === "POST") {
      writes.push(request.postDataJSON())
      return json(call, { ...draft, number: "ЗП-13", version: 1 }, 201)
    }
    return json(call, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/customer-orders/new?basisType=work_order&basisId=${job.id}`)
  await expect(page.locator('td[data-field="goods.0.workOrderLine"] input')).toHaveValue("5")
  await page.getByRole("button", { name: "Заполнить по заказ-наряду" }).click()
  const replace = page.getByRole("alertdialog").getByRole("button", { name: /Заполнить|Заменить/ })
  if (await replace.isVisible()) await replace.click()
  await expect(page.locator('td[data-field="goods.1.quantity"] input')).toHaveValue("4")
  expect(fills).toMatchObject([{ document: { workOrderId: job.id } }])
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0]).toMatchObject({ workOrderId: job.id, goods: [{ workOrderLine: 5, quantity: 2, reserve: 2 }, { workOrderLine: 6, quantity: 4 }] })
})
