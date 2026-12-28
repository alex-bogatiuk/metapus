import { expect, test, type Page } from "@playwright/test"
import type { CreateRepairRequestRequest, RepairRequestResponse } from "@/configuration/automotive/types/generated/http-contracts"
import { minorUnitsSchema } from "@/lib/money"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, counterpartyMeta, erpUser, ids, installSession, json } from "./helpers"

const meta: EntityMetadataResponse = {
  key: "repair_request", name: "RepairRequest", type: "document", routePrefix: "repair-request", option: "auto_service",
  presentation: { singular: "Заявка на ремонт", plural: "Заявки на ремонт" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: true, unpost: true, repost: true, copy: true, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [
    { name: "number", type: "string", label: "Номер" },
    { name: "date", type: "datetime", label: "Дата" },
    { name: "clientName", type: "string", label: "Имя клиента", required: true },
    { name: "phone", type: "string", label: "Телефон", required: true },
    { name: "model", type: "string", label: "Марка и модель", required: true },
    { name: "currencyId", type: "reference", referenceType: "currency", label: "Валюта" },
    { name: "vin", type: "string", label: "VIN или его часть" },
  ],
  tableParts: [
    { name: "reasons", label: "Причины обращения", columns: [
      { name: "reasonCode", type: "integer", label: "Код причины", noTotal: true },
      { name: "complaint", type: "string", label: "Со слов клиента" },
    ] },
    { name: "lines", label: "Работы и детали", columns: [
      { name: "reasonCode", type: "integer", label: "Код причины", noTotal: true },
      { name: "itemId", type: "reference", label: "Работа или деталь", referenceType: "item" },
      { name: "decision", type: "enum", label: "Решение клиента", noCopy: true, clearOn: ["itemId", "quantity", "price"], enumValues: [
        { value: "pending", label: "Ожидает решения" }, { value: "agreed", label: "Согласовано" }, { value: "declined", label: "Отказ" }, { value: "deferred", label: "Отложено" }] },
      { name: "quantity", type: "number", label: "Количество", valueScale: 10000 },
      { name: "coefficient", type: "number", label: "Коэффициент", valueScale: 10000 },
      { name: "tariffChoice", type: "string", label: "Основание тарифа" },
      { name: "price", type: "money", label: "Цена" },
      { name: "amount", type: "money", label: "Сумма", calc: "quantity*price", readOnly: true },
    ] },
  ],
}
const money = (s: string) => minorUnitsSchema.parse(s)
const saved: RepairRequestResponse = {
  id: ids.adjustment, date: "2026-12-01T10:00:00Z", version: 3, postedVersion: 0, posted: false, number: "ЗР-4",
  deletionMark: false, clientName: "Семён", phone: "9008120123", model: "Golf", vin: "000001",
  basis: null, currencyId: ids.token, vatMode: "none", estimateVersion: 2, totalAmount: money("55000"), agreedAmount: money("55000"),
  reasons: [{ lineId: ids.network, lineNo: 1, reasonCode: 1, complaint: "Стук", source: "client" }],
  lines: [{ lineId: ids.wallet, lineNo: 1, reasonCode: 1, itemId: ids.user, itemKind: "service", unit: "усл.", quantity: 1,
    tariffChoice: "", coefficient: 0, normSource: "", tariff: money("0"), timeNorm: 0, price: money("55000"), amount: money("55000"), total: money("55000"), vatAmount: money("0"), decision: "agreed" }],
}
const versions = [
  { version: 2, createdAt: "2026-12-02T10:00:00Z", author: "Мария Котова", total: "55000", agreed: "55000", lines: [
    { reason: "1. Стук", source: "Клиент", item: "Осмотр", quantity: 1, unit: "усл.", price: "55000", total: "55000", decision: "agreed", decidedAt: "2026-12-02T11:00:00Z" }] },
  { version: 1, createdAt: "2026-12-01T10:00:00Z", author: "", total: "0", agreed: "0", lines: [
    { reason: "1. Стук", source: "Клиент", item: "Осмотр", quantity: 1, unit: "усл.", price: "70000", total: "70000", decision: "declined" }] },
]
const list = "/documents/repair-requests"
const user = { ...erpUser, isAdmin: false }
const waiting = { linked: false, open: true, waiting: 1, waitingAmount: "55000" }
const linked = { orderId: ids.outflow, number: "ЗН-7", linked: true, open: true, waiting: 0, waitingAmount: "0",
  moved: [ids.wallet], lines: [{ reason: 1, source: 1, part: "works", target: 2 }] }
async function setup(page: Page, allowed = true, stored: RepairRequestResponse = saved, reception: object = waiting) {
  await installSession(page, user)
  const entities = [meta, counterpartyMeta, { key: "vehicle", name: "Vehicle", type: "catalog", routePrefix: "vehicles",
    presentation: { singular: "Автомобиль", plural: "Автомобили" }, fields: [] }]
  const searches: string[] = []
  const commands: object[] = []
  const previews: object[] = []
  const writes: CreateRepairRequestRequest[] = []
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname, searchParams } = new URL(req.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: [
      "document:repair_request:read", "document:repair_request:create", "document:repair_request:update",
      "document:work_order:read", "document:work_order:create", "catalog:vehicle:read", "catalog:counterparty:read",
      "processing:repair_reception:run", ...(allowed ? ["processing:repair_reception:accept", "processing:estimate_pick:run", "processing:estimate_versions:run", "catalog:item:read", "register:maintenance_components:read"] : []),
    ] })
    if (path === "/options") return json(route, [
      { key: "work_orders", label: "Заказ-наряды", enabled: true, enabledByDefault: false, layer: "base", dependsOn: [] },
      { key: "auto_service", label: "Автосервис", enabled: true, enabledByDefault: false, layer: "addon", dependsOn: ["work_orders"] },
    ])
    if (path === "/meta/entities") return json(route, entities.map(({ fields: _fields, ...summary }) => ({ ...summary, readPermission: `${summary.type}:${summary.key}:read` })))
    for (const entity of entities) {
      if (path === "/meta/" + entity.key || path === "/meta/" + entity.name) return json(route, entity)
    }
    if (path === "/document/repair-request" && req.method() === "POST") {
      writes.push(req.postDataJSON())
      return json(route, { ...stored, vin: "", reasons: [], lines: [] })
    }
    if (path === "/document/repair-request/" + saved.id) {
      if (req.method() === "PUT") writes.push(req.postDataJSON())
      return json(route, stored)
    }
    if (path === "/catalog/currencies") return json(route, { items: [{ id: ids.token, version: 1, deletionMark: false, name: "Рубль" }], hasMore: false, hasPrev: false, totalCount: 1 })
    if (path === "/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(route, refs.map(ref => ({ ...ref, presentation: "RUB", currencyCode: "RUB", decimalPlaces: 2, entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    if (path === "/catalog/work-packages/lookup" || path === "/catalog/items/lookup") {
      const item = path.includes("work-packages") ? { id: ids.network, name: "ТО-1" } : { id: ids.address, name: "Замена масла" }
      return json(route, { items: [item], hasMore: false })
    }
    if (path.endsWith("/composition/preview")) {
      previews.push(req.postDataJSON())
      return json(route, { message: "Подбор", data: { rows: [
        { itemId: ids.user, name: "Осмотр", source: "Причина · Стук", quantity: 1, unit: "усл.", timeNorm: 0, normSource: "", price: "55000" },
        { itemId: ids.address, name: "Замена масла", source: "Пакет · ТО-1", packageId: ids.network, quantity: 1, unit: "оп.", timeNorm: 1.25, normSource: "Комплектация", price: "0",
          rates: [{ basis: "Цех", tariff: "10001", price: "12501" }, { basis: "Вид ремонта", tariff: "9000", price: "11250" }] },
        { itemId: ids.merchant, name: "Фильтр TDI", source: "К работе · Замена масла", quantity: 1, unit: "шт.", timeNorm: 0, normSource: "", price: "1200" },
      ] } })
    }
    if (path.endsWith("/status/preview")) return json(route, { message: "Статус", data: commands.length ? linked : reception })
    if (path.endsWith("/estimate_versions/commands/list/preview")) return json(route, { message: "Версии", data: { versions } })
    if (path.endsWith("/accept/run")) {
      commands.push(req.postDataJSON())
      return json(route, { result: { message: "Готово", data: { orderId: ids.outflow } } })
    }
    if (path === "/catalog/refusal-reasons/lookup") return json(route, { items: [{ id: ids.token, name: "Дорого" }], hasMore: false })
    if (path === "/catalog/counterparties/lookup" || path === "/catalog/vehicles/lookup") {
      searches.push(searchParams.get("search") ?? "")
      const item = path.includes("vehicles") ? { id: ids.address, name: "Golf А123" } : { id: ids.merchant, name: "Иванов Семён" }
      return json(route, { items: [item], hasMore: false })
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  return { searches, commands, writes, previews }
}

test("save an initial repair request without a VIN or existing cards", async ({ page }) => {
  const { writes } = await setup(page)
  await page.goto(list + "/new")
  for (const field of ["clientName", "phone", "model"] as const) {
    await page.locator(`[data-field="${field}"] input`).fill(saved[field])
  }
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0]).toMatchObject({ clientName: saved.clientName, phone: saved.phone, model: saved.model })
  expect(writes[0].vin).toBeFalsy()
})

test("reception selects matches explicitly, submits the saved version and reopens its order", async ({ page }) => {
  const { searches, commands } = await setup(page)
  await page.goto(list + "/" + saved.id)
  const accept = page.getByRole("button", { name: "Принять автомобиль" })
  const phone = page.locator('[data-field="phone"] input')
  await phone.fill("1234")
  await expect(accept).toBeDisabled()
  await phone.fill(saved.phone)
  await accept.click()
  const create = page.getByRole("button", { name: "Оформить заказ-наряд" })
  await expect(create).toBeDisabled()
  await page.locator("#request-customer").click()
  await page.getByRole("option", { name: "Иванов Семён" }).click()
  await page.locator("#request-vehicle").click()
  await page.getByRole("option", { name: "Golf А123" }).click()
  expect(searches).toEqual([saved.phone, saved.vin])
  await create.click()
  const order = "/documents/work-orders/" + ids.outflow
  await expect(page).toHaveURL(new RegExp(order + "$"))
  expect(commands).toEqual([{ requestId: saved.id, version: 3, customerId: ids.merchant, vehicleId: ids.address }])
  await page.goto(list + "/" + saved.id)
  await expect(page.getByRole("link", { name: "Открыть заказ-наряд" })).toHaveAttribute("href", order)
  await expect(accept).toHaveCount(0)
  await page.getByRole("button", { name: "Перенесённые строки" }).click()
  await expect(page.getByRole("dialog")).toContainText("Работы и услуги · 2")
})

test("read access alone does not grant reception", async ({ page }) => {
  await setup(page, false)
  await page.goto(list + "/" + saved.id)
  await expect(page.locator('[data-field="model"] input')).toHaveValue("Golf")
  await expect(page.getByRole("button", { name: "Принять автомобиль" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Подобрать работы и детали" })).toHaveCount(0)
})

test("editing an agreed quantity requires saving and confirming the line again", async ({ page }) => {
  const { writes } = await setup(page)
  await page.goto(list + "/" + saved.id)
  await page.getByRole("tab", { name: /Работы и детали/ }).click()
  const flag = page.locator('td[data-field="lines.0.decision"]')
  await expect(flag).toHaveText("Согласовано")
  const quantity = page.locator('td[data-field="lines.0.quantity"]')
  await quantity.dblclick()
  await quantity.locator("input").fill("2")
  await quantity.locator("input").press("Tab")
  await expect(flag).not.toHaveText("Согласовано")
  await expect(page.getByRole("button", { name: "Принять автомобиль" })).toBeDisabled()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].lines?.[0].quantity).toBe(2)
  expect(writes[0].lines?.[0].decision).toBeFalsy()
})

test("preview leaves matches unchecked, requires an explicit rate and appends adjusted rows to the draft", async ({ page }) => {
  const { writes, previews } = await setup(page)
  await page.goto(list + "/" + saved.id)
  const open = page.getByRole("button", { name: "Подобрать работы и детали" })
  await open.click()
  const modal = page.getByRole("dialog")
  await modal.getByRole("button", { name: "Показать состав" }).click()
  await expect(modal.getByText(/В смете · 1 усл/)).toBeVisible()
  expect(previews).toEqual([{ requestId: saved.id, version: 3, reasonCode: 1 }])
  await expect(modal.getByRole("checkbox", { name: "Добавить Осмотр" })).not.toBeChecked()
  await page.keyboard.press("Escape")
  await expect(modal).toHaveCount(0)
  expect(writes).toHaveLength(0)
  await open.click()
  await modal.getByRole("button", { name: "Показать состав" }).click()
  const apply = modal.getByRole("button", { name: "Добавить в смету (2)" })
  await expect(apply).toBeDisabled()
  await modal.getByRole("combobox", { name: "Тариф · Замена масла" }).click()
  await page.getByRole("option", { name: /Цех/ }).click()
  const qty = modal.getByLabel("Количество · Замена масла")
  await qty.fill("0")
  await expect(apply).toBeDisabled()
  await qty.fill("1,5")
  await modal.getByLabel("Коэффициент · Замена масла").fill("1,2")
  await expect(modal.getByText("225,03")).toBeVisible()
  await modal.getByLabel("Цена · Фильтр TDI").fill("13,95")
  await apply.click()
  await expect(open).toBeDisabled()
  await expect(page.getByRole("tab", { name: /Работы и детали/ })).toHaveAttribute("aria-selected", "true")
  expect(writes).toHaveLength(0)
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].lines).toMatchObject([
    { itemId: ids.user, decision: "agreed" },
    { itemId: ids.address, reasonCode: 1, packageId: ids.network, quantity: 1.5, coefficient: 1.2, tariffChoice: "Цех", price: "15002", decision: "pending" },
    { itemId: ids.merchant, price: "1395", decision: "pending" },
  ])
})

test("switching between a package and an individual work clears the previous selection", async ({ page }) => {
  const { previews, writes } = await setup(page)
  await page.goto(list + "/" + saved.id)
  await page.getByRole("button", { name: "Подобрать работы и детали" }).click()
  const modal = page.getByRole("dialog")
  const load = modal.getByRole("button", { name: "Показать состав" })
  for (const [mode, name] of [["Пакет ТО", "ТО-1"], ["Отдельную работу или деталь", "Замена масла"]]) {
    await modal.locator("#estimate-mode").click()
    await page.getByRole("option", { name: mode }).click()
    await expect(load).toBeDisabled()
    await expect(modal.getByRole("table")).toHaveCount(0)
    await modal.locator("#estimate-source").click()
    await page.getByRole("option", { name }).click()
    await load.click()
    await expect(modal.getByRole("table")).toBeVisible()
  }
  expect(previews).toEqual([
    { requestId: saved.id, version: 3, reasonCode: 1, packageId: ids.network },
    { requestId: saved.id, version: 3, reasonCode: 1, itemId: ids.address },
  ])
  expect(writes).toHaveLength(0)
})

const second = { ...saved.lines![0], lineId: ids.network, lineNo: 2, reasonCode: 2, itemId: ids.address, decision: "pending" }
const visit: RepairRequestResponse = {
  ...saved, agreedAmount: money("55000"), totalAmount: money("110000"),
  reasons: [...saved.reasons!, { lineId: ids.merchant, lineNo: 2, reasonCode: 2, complaint: "Колодки", source: "inspection" }],
  lines: [...saved.lines!, second],
}

test("the answer to a reason marks its lines and leaves what is in the order", async ({ page }) => {
  const { writes } = await setup(page, true, visit, linked)
  await page.goto(list + "/" + saved.id)
  await page.getByRole("button", { name: "Решение клиента" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("group")).toHaveCount(1)
  await dialog.getByRole("group", { name: "Решение по причине 2" }).getByRole("radio", { name: "Отказ" }).click()
  await dialog.getByLabel("Причина отказа").click()
  await page.getByRole("option", { name: "Дорого" }).click()
  await dialog.getByRole("button", { name: "Отметить в смете" }).click()
  await expect(page.locator('td[data-field="lines.1.decision"]')).toHaveText("Отказ")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].lines).toMatchObject([{ decision: "agreed" }, { decision: "declined", refusalReasonId: ids.token }])
})

test("an answer saved for a later work offers to move it to the order", async ({ page }) => {
  let stored: RepairRequestResponse = visit
  const { writes } = await setup(page, true, visit, linked)
  await page.route("**/api/v1/document/repair-request/" + saved.id, route => {
    if (route.request().method() !== "PUT") return json(route, stored)
    writes.push(route.request().postDataJSON())
    stored = { ...visit, version: 4, lines: [saved.lines![0], { ...second, decision: "agreed" }] }
    return json(route, stored)
  })
  await page.route("**/repair_reception/commands/status/preview", route =>
    json(route, { message: "Статус", data: stored.version === 4 ? { ...linked, waiting: 1, waitingAmount: "55000" } : linked }))
  await page.goto(list + "/" + saved.id)
  await page.getByRole("button", { name: "Решение клиента" }).click()
  await page.getByRole("radio", { name: "Согласовано" }).click()
  await page.getByRole("button", { name: "Отметить в смете" }).click()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect(page.getByRole("button", { name: "Перенести в наряд (1)" })).toBeEnabled()
})

test("work agreed later goes to the order of the visit", async ({ page }) => {
  const { commands } = await setup(page, true, { ...visit, lines: [saved.lines![0], { ...second, decision: "agreed" }] }, { ...linked, waiting: 1, waitingAmount: "55000" })
  await page.goto(list + "/" + saved.id)
  await expect(page.getByText("Согласовано и не перенесено: 550,00 RUB")).toBeVisible()
  await page.getByRole("button", { name: "Перенести в наряд (1)" }).click()
  await expect(page.getByText("Согласованное перенесено в заказ-наряд № ЗН-7")).toBeVisible()
  expect(commands).toEqual([{ requestId: saved.id, version: 3 }])
  await expect(page.getByRole("button", { name: /Перенести в наряд/ })).toHaveCount(0)
})

test("findings of a signed inspection become reasons once, the car comes from the act", async ({ page }) => {
  const { writes } = await setup(page, true, saved, { ...waiting, vehicleId: ids.address, findings: [{ recommendationId: ids.outflow, reason: "", complaint: "Изношены колодки", act: "АО-1" }] })
  await page.goto(list + "/" + saved.id)
  await page.getByRole("button", { name: "Принять автомобиль" }).click()
  await expect(page.getByText("Автомобиль и пробег взяты из подписанного акта осмотра.")).toBeVisible()
  await expect(page.locator("#request-vehicle")).toBeDisabled()
  await page.keyboard.press("Escape")
  const add = page.getByRole("button", { name: "Добавить выявленное при осмотре (1)" })
  await add.click()
  await expect(add).toHaveCount(0)
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].reasons?.[1]).toMatchObject({ reasonCode: 2, complaint: "Изношены колодки", source: "inspection", recommendationId: ids.outflow })
})

test("a finished order closes the request, its versions stay open", async ({ page }) => {
  await setup(page, true, visit, { ...linked, open: false })
  await page.goto(list + "/" + saved.id)
  await expect(page.getByRole("link", { name: "Открыть заказ-наряд" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Решение клиента" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Записать", exact: true })).toBeDisabled()
  await page.getByRole("button", { name: "Версии сметы (2)" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("предложено 550,00, согласовано 550,00 RUB")).toBeVisible()
  await dialog.getByText("Версия 1").click()
  await expect(dialog.getByRole("row", { name: /700,00.*Отказ/ })).toBeVisible()
})
