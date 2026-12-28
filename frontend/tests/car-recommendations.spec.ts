import { expect, test, type Page } from "@playwright/test"
import type { CreateRepairRequestRequest, RepairRequestResponse } from "@/configuration/automotive/types/generated/http-contracts"
import type { JsonObject } from "@/lib/json-value"
import { minorUnitsSchema } from "@/lib/money"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, counterpartyMeta, erpUser, ids, installSession, json } from "./helpers"

const key = "car_recommendations"
const advice = { brakes: "01960000-0000-7000-8000-000000000901", belt: "01960000-0000-7000-8000-000000000902", refused: "01960000-0000-7000-8000-000000000903" }
const money = (s: string) => minorUnitsSchema.parse(s)
const source = { label: "Заказ клиента № ЗП-1 от 01.12.2026", url: "/documents/customer-order/" + ids.outflow }
const row = { quantity: 0, done: 0, urgent: false, since: "2026-12-01", source, taken: false, offerable: true, state: "actual", stateLabel: "Актуальна" }
const brakes = { ...row, id: advice.brakes, itemId: ids.address, item: "Замена колодок", quantity: 2, done: 0.5 }
const belt = { ...row, id: advice.belt, description: "Проверить ремень", urgent: true }
const refused = { ...row, id: advice.refused, itemId: ids.user, item: "Диагностика", quantity: 1, state: "declined", stateLabel: "Отказ клиента", refusalReason: "Дорого" }

const capabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: true, unpost: true, repost: true, copy: true, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const decision = { name: "decision", type: "enum", label: "Решение клиента", noCopy: true, enumValues: [
  { value: "pending", label: "Ожидает решения" }, { value: "agreed", label: "Согласовано" }, { value: "declined", label: "Отказ" }, { value: "deferred", label: "Отложено" }] }
const requestMeta: EntityMetadataResponse = {
  key: "repair_request", name: "RepairRequest", type: "document", routePrefix: "repair-request", option: "auto_service",
  presentation: { singular: "Заявка на ремонт", plural: "Заявки на ремонт" }, capabilities,
  fields: [{ name: "number", type: "string", label: "Номер" }, { name: "currencyId", type: "reference", referenceType: "currency", label: "Валюта" }],
  tableParts: [
    { name: "reasons", label: "Причины обращения", columns: [
      { name: "reasonCode", type: "integer", label: "Код причины" }, { name: "complaint", type: "string", label: "Описание" },
      { name: "recommendationId", type: "id", label: "Рекомендация" }] },
    { name: "lines", label: "Работы и детали", columns: [
      { name: "reasonCode", type: "integer", label: "Код причины" }, { name: "itemId", type: "reference", label: "Работа или деталь", referenceType: "item" },
      decision, { name: "quantity", type: "number", label: "Количество", valueScale: 10000 }, { name: "recommendationId", type: "id", label: "Рекомендация" }] },
  ],
}
const orderMeta: EntityMetadataResponse = {
  key: "work_order", name: "WorkOrder", type: "document", routePrefix: "work-order", option: "work_orders",
  presentation: { singular: "Заказ-наряд", plural: "Заказ-наряды" }, capabilities,
  fields: [{ name: "number", type: "string", label: "Номер" }, { name: "vehicleId", type: "reference", referenceType: "vehicle", label: "Автомобиль" }],
  tableParts: [
    { name: "works", label: "Работы и услуги", columns: [
      { name: "itemId", type: "reference", label: "Работа", referenceType: "item" }, { name: "quantity", type: "number", label: "Количество", valueScale: 10000 }] },
    { name: "recommendations", label: "Рекомендации", noCopy: true, columns: [
      { name: "itemId", type: "reference", label: "Номенклатура", referenceType: "item" }, { name: "quantity", type: "number", label: "Количество", valueScale: 10000 }] },
  ],
}
const vehicleMeta: EntityMetadataResponse = {
  key: "vehicle", name: "Vehicle", type: "catalog", routePrefix: "vehicles",
  presentation: { singular: "Автомобиль", plural: "Автомобили" }, fields: [{ name: "name", type: "string", label: "Наименование" }],
}
const line = { lineId: ids.wallet, lineNo: 1, reasonCode: 1, itemId: ids.user, item: { id: ids.user, name: "Осмотр" }, itemKind: "service", unit: "усл.", quantity: 1,
  tariffChoice: "", coefficient: 0, normSource: "", tariff: money("0"), timeNorm: 0, price: money("55000"), amount: money("55000"), total: money("55000"), vatAmount: money("0"), decision: "pending" }
const request: RepairRequestResponse = {
  id: ids.adjustment, date: "2026-12-05T10:00:00Z", version: 3, postedVersion: 0, posted: false, number: "ЗР-4",
  deletionMark: false, clientName: "Семён", phone: "9008120123", model: "Golf", vin: "",
  basis: null, currencyId: ids.token, vatMode: "none", estimateVersion: 1, totalAmount: money("55000"), agreedAmount: money("0"),
  reasons: [{ lineId: ids.network, lineNo: 1, reasonCode: 1, complaint: "Стук", source: "client" }], lines: [line],
}
const all = ["document:repair_request:read", "document:repair_request:update", "document:work_order:read", "document:work_order:update", "document:work_order:post",
  "catalog:vehicle:read", "catalog:refusal_reason:read", "catalog:item:read", `processing:${key}:run`, `processing:${key}:decline`, `processing:${key}:restore`]

async function setup(page: Page, permissions = all) {
  const user = { ...erpUser, isAdmin: false }
  await installSession(page, user)
  const entities = [requestMeta, orderMeta, vehicleMeta, counterpartyMeta]
  const writes: (CreateRepairRequestRequest & { recommendations?: JsonObject[] })[] = []
  const calls: { command: string; params: JsonObject }[] = []
  const order = {
    id: ids.outflow, date: "2026-12-05T10:00:00Z", version: 5, postedVersion: 0, posted: false, number: "ЗН-7", deletionMark: false, status: "in_progress",
    vehicleId: ids.address, customerId: ids.merchant, currencyId: ids.token, vatMode: "none", workshopStock: false, appliedAdvance: "0", totalAmount: "0", repairRequest: null, mileage: 0,
    works: [{ ...line, workCode: 1, lineId: ids.wallet, lineNo: 1, itemId: ids.user, item: { id: ids.user, name: "Осмотр" }, quantity: 3 }], goods: [], recommendations: [],
  }
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: permissions })
    if (path === "/options") return json(route, [
      { key: "work_orders", label: "Заказ-наряды", enabled: true, enabledByDefault: false, layer: "base", dependsOn: [] },
      { key: "auto_service", label: "Автосервис", enabled: true, enabledByDefault: false, layer: "addon", dependsOn: ["work_orders"] },
    ])
    if (path === "/meta/entities") return json(route, entities.map(({ fields: _fields, ...summary }) => ({ ...summary, readPermission: `${summary.type}:${summary.key}:read` })))
    for (const entity of entities) {
      if (path === "/meta/" + entity.key || path === "/meta/" + entity.name) return json(route, entity)
    }
    if (path === "/document/repair-request/" + request.id) {
      if (req.method() === "PUT") writes.push(req.postDataJSON())
      return json(route, request)
    }
    if (path.startsWith("/document/work-order/" + order.id)) {
      if (req.method() === "PUT") writes.push(req.postDataJSON())
      if (path.endsWith(order.id) || req.method() === "PUT") return json(route, order)
    }
    if (path === "/catalog/vehicles/" + ids.address) return json(route, { id: ids.address, code: "V-1", version: 1, deletionMark: false, name: "Гольф", plate: "", vin: "",
      mileage: 0, year: 0, color: "", bodyNumber: "", chassisNumber: "", engineNumber: "" })
    if (path === "/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(route, refs.map(ref => ({ ...ref, presentation: "RUB", currencyCode: "RUB", decimalPlaces: 2, entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    if (path === "/catalog/refusal-reasons/lookup") return json(route, { items: [{ id: ids.merchant, name: "Дорого" }], hasMore: false })
    if (path === `/processings/${key}`) return json(route, {
      key, label: "Рекомендации автомобилям", description: "", subsystem: "Продажи", url: `/processings/${key}`, permission: `processing:${key}:run`, type: "processing", tableParts: [], commands: [],
      fields: [
        { name: "state", type: "enum", label: "Состояние", enumValues: [{ value: "open", label: "Не закрытые" }, { value: "declined", label: "С отказом клиента" }] },
        { name: "source", type: "enum", label: "Источник", enumValues: [{ value: "WorkOrder", label: "Заказ-наряд" }] },
      ],
    })
    const command = path.match(new RegExp(`^/processings/${key}/commands/(\\w+)/(preview|run)$`))?.[1]
    if (command) {
      const params: JsonObject = req.postDataJSON()
      calls.push({ command, params })
      if (command === "list") return json(route, { message: "", data: { more: false, carKnown: true, rows: params.state === "declined" ? [refused] : [belt, brakes] } })
      if (command === "history") return json(route, { message: "", data: { rows: [
        { at: "2026-12-03T10:00:00Z", actor: "Мария Котова", manual: false, state: "Актуальна", done: 0.5, document: { label: "Заказ-наряд № ЗН-2 от 03.12.2026", url: "/documents/work-order/" + ids.outflow } },
        { at: "2026-12-01T10:00:00Z", manual: false, state: "Актуальна", done: 0, document: source }] } })
      if (command === "print") return json(route, { message: "", page: "<p>Рекомендации</p>" })
      return json(route, { result: { message: "Отказ клиента записан" } })
    }
    if (path.endsWith("/status/preview")) return json(route, { message: "", data: { linked: false, open: true, waiting: 0, waitingAmount: "0", debt: "0" } })
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  return { writes, calls }
}
const save = (page: Page) => page.getByRole("button", { name: "Записать", exact: true }).click()

test("chosen recommendations go into a reason of the request, the state is told in words", async ({ page }) => {
  const { writes } = await setup(page)
  await page.goto("/documents/repair-requests/" + request.id)
  await expect(page.getByText("Актуальных: 2, срочных: 1")).toBeVisible()
  await page.getByRole("button", { name: "Рекомендации (2)" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("row", { name: /Замена колодок/ })).toContainText("Актуальна")
  await expect(dialog.getByRole("row", { name: /Замена колодок/ })).toContainText("выполнено 0,5")
  await expect(dialog.getByRole("row", { name: /Проверить ремень/ })).toContainText("Срочно")
  await dialog.getByRole("checkbox", { name: "Взять: Замена колодок" }).click()
  await dialog.getByRole("checkbox", { name: "Взять: Проверить ремень" }).click()
  await dialog.locator("#recommendation-target").click()
  await page.getByRole("option", { name: "1 · Стук" }).click()
  await expect(dialog.getByText("Рекомендация без номенклатуры станет отдельной причиной.")).toBeVisible()
  await dialog.getByRole("button", { name: "Добавить в заявку (2)" }).click()
  await expect(page.getByRole("columnheader", { name: "Рекомендация" })).toHaveCount(0)
  await page.getByRole("button", { name: "Рекомендации (2)" }).click()
  await expect(dialog.getByText("В заявке", { exact: true })).toHaveCount(2)
  await page.keyboard.press("Escape")
  await save(page)
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].reasons).toMatchObject([{ complaint: "Стук" }, { reasonCode: 2, complaint: "Проверить ремень", source: "recommendation", recommendationId: advice.belt }])
  expect(writes[0].lines).toMatchObject([{ lineId: ids.wallet }, { reasonCode: 1, itemId: ids.address, quantity: 1.5, decision: "pending", recommendationId: advice.brakes }])
})

async function removeLine(page: Page, tab: string, part: string) {
  await page.getByRole("tab", { name: new RegExp(tab) }).click()
  await page.locator(`td[data-field="${part}.0.quantity"]`).click()
  await page.getByRole("button", { name: "Удалить строку" }).click()
}

test("a line removed from the estimate can be put off in place", async ({ page }) => {
  const { writes } = await setup(page)
  await page.goto("/documents/repair-requests/" + request.id)
  await expect(page.getByText("Удалено из сметы")).toHaveCount(0)
  await removeLine(page, "Работы и детали", "lines")
  await page.getByRole("button", { name: "Отложить: Осмотр" }).click()
  await expect(page.getByText("Удалено из сметы")).toHaveCount(0)
  await save(page)
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].lines).toMatchObject([{ lineId: ids.wallet, itemId: ids.user, decision: "deferred" }])
})

test("a refusal in the estimate asks for its reason", async ({ page }) => {
  const { writes } = await setup(page)
  await page.goto("/documents/repair-requests/" + request.id)
  await page.getByRole("button", { name: "Решение клиента" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("radio", { name: "Отказ" }).click()
  const apply = dialog.getByRole("button", { name: "Отметить в смете" })
  await expect(apply).toBeDisabled()
  await dialog.getByLabel("Причина отказа").click()
  await page.getByRole("option", { name: "Дорого" }).click()
  await apply.click()
  await save(page)
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].lines).toMatchObject([{ decision: "declined", refusalReasonId: ids.merchant }])
})

test("the card of a car filters, prints and explains its recommendations", async ({ page }) => {
  const { calls } = await setup(page)
  await page.goto("/catalogs/vehicles/" + ids.address)
  const section = page.getByRole("region", { name: "Рекомендации" })
  await expect(section.getByRole("link", { name: source.label }).first()).toHaveAttribute("href", source.url)
  await section.getByRole("button", { name: "История: Замена колодок" }).click()
  await expect(page.getByRole("dialog")).toContainText("выполнено 0,5")
  await expect(page.getByRole("dialog").getByRole("link", { name: /ЗН-2/ })).toBeVisible()
  await page.keyboard.press("Escape")

  await section.getByRole("button", { name: "Отказ клиента: Замена колодок" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("button", { name: "Записать отказ" })).toBeDisabled()
  await dialog.getByLabel("Причина отказа").click()
  await page.getByRole("option", { name: "Дорого" }).click()
  await dialog.getByLabel("Комментарий").fill("Продаёт")
  await dialog.getByRole("button", { name: "Записать отказ" }).click()
  await expect(dialog).toHaveCount(0)
  expect(calls.find(call => call.command === "decline")?.params).toEqual({ recommendationId: advice.brakes, refusalReasonId: ids.merchant, comment: "Продаёт" })

  await section.getByLabel("Состояние").click()
  await page.getByRole("option", { name: "С отказом клиента" }).click()
  await expect(section.getByRole("row", { name: /Диагностика/ })).toContainText("Дорого")
  await section.getByLabel("Только срочные").click()
  await section.getByRole("button", { name: "Печать" }).click()
  await expect.poll(() => calls.filter(call => call.command === "print").map(call => call.params))
    .toEqual([{ state: "declined", urgent: true, vehicleId: ids.address }])
  await section.getByRole("button", { name: "Вернуть в актуальные: Диагностика" }).click()
  await expect.poll(() => calls.some(call => call.command === "restore")).toBe(true)
})

test("work removed from an order becomes its recommendation", async ({ page }) => {
  const { writes } = await setup(page)
  await page.goto("/documents/work-orders/" + ids.outflow)
  await expect(page.getByRole("button", { name: "Рекомендации (2)" })).toBeVisible()
  await removeLine(page, "Работы и услуги", "works")
  await page.getByRole("button", { name: "Отложить: Осмотр" }).click()
  await expect(page.getByRole("tab", { name: /Рекомендации/ })).toHaveAttribute("aria-selected", "true")
  await expect(page.getByText("Удалено из наряда")).toHaveCount(0)
  await save(page)
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].recommendations).toMatchObject([{ itemId: ids.user, quantity: 3 }])
})

test("the page of all the cars and a reader without the rights to decide", async ({ page }) => {
  const { calls } = await setup(page, [`processing:${key}:run`, "catalog:vehicle:read"])
  await page.goto(`/processings/${key}`)
  await expect(page.getByRole("row", { name: /Проверить ремень/ })).toBeVisible()
  expect(calls[0].params).toEqual({ state: "open" })
  await expect(page.getByRole("button", { name: /Отказ клиента/ })).toHaveCount(0)
})

test("nothing is asked of the server without the right to see recommendations", async ({ page }) => {
  const { calls } = await setup(page, all.filter(name => !name.includes(key)))
  await page.goto("/documents/repair-requests/" + request.id)
  await expect(page.getByRole("button", { name: "Решение клиента" })).toBeVisible()
  await expect(page.getByRole("button", { name: /Рекомендации/ })).toHaveCount(0)
  expect(calls).toEqual([])
})
