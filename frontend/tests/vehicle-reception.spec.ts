import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, counterpartyMeta, erpUser, ids, installSession, json } from "./helpers"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import type { VehicleResponse } from "@/configuration/automotive/types/generated/http-contracts"

const car: VehicleResponse = {
  id: ids.address, code: "V-1", version: 1, deletionMark: false, name: "Гольф", plate: "Р123АТ", vin: "",
  mileage: 30400, proprietorId: ids.merchant, year: 2018, color: "", bodyNumber: "", chassisNumber: "", engineNumber: "",
  nextServiceMileage: 0, nextServiceNote: "",
}
const express = "01960000-0000-7000-8000-000000000201"
const working = "01960000-0000-7000-8000-000000000102"
const catalog = (key: string, name: string, routePrefix: string, label: string): EntityMetadataResponse => ({
  key, name, routePrefix, type: "catalog",
  presentation: { singular: label, plural: label },
  fields: [{ name: "name", label: "Наименование", type: "string" }],
})
const order: EntityMetadataResponse = {
  key: "work_order", name: "WorkOrder", type: "document", routePrefix: "work-order", option: "work_orders",
  presentation: { singular: "Заказ-наряд", plural: "Заказ-наряды" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: true, unpost: true, repost: true, copy: true, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  createBasedOn: [{ target: "cash_receipt", label: "Оплата в кассу", routePrefix: "cash-receipt", permission: "document:cash_receipt:create" }],
  fields: [
    { name: "status", type: "string", label: "Этап", readOnly: true },
    { name: "number", type: "string", label: "Номер" },
    { name: "date", type: "datetime", label: "Дата" },
    { name: "customerId", type: "reference", referenceType: "counterparty", label: "Покупатель", required: true },
    { name: "stateId", type: "reference", referenceType: "work_order_state", label: "Состояние" },
    { name: "vehicleId", type: "reference", referenceType: "vehicle", label: "Автомобиль", group: "Приёмка" },
    { name: "mileage", type: "integer", label: "Пробег при заезде (км)", group: "Приёмка" },
    { name: "repairKindId", type: "reference", referenceType: "repair_kind", label: "Вид ремонта", group: "Приёмка" },
  ],
}

async function setup(page: Page, enabled = true, permissions?: string[]) {
  const user = { ...erpUser, isAdmin: !permissions }
  await installSession(page, user)
  const entities = [
    catalog("vehicle", "Vehicle", "vehicles", "Автомобиль"), counterpartyMeta,
    catalog("repair_kind", "RepairKind", "repair-kinds", "Вид ремонта"),
    catalog("work_order_state", "WorkOrderState", "work-order-states", "Состояние"), order,
  ]
  const base = { version: 1, code: "1", deletionMark: false }
  const filters: string[] = []
  await page.route("**/api/v1/**", route => {
    const { pathname, searchParams } = new URL(route.request().url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: permissions ?? [] })
    if (path === "/options") return json(route, [
      { key: "work_orders", label: "Заказ-наряды", enabled: true, enabledByDefault: false, layer: "base", dependsOn: [] },
      { key: "auto_service", label: "Автосервис", enabled, enabledByDefault: false, layer: "addon", dependsOn: ["work_orders"] },
    ])
    if (path === "/meta/entities") return json(route, entities.map(({ fields: _fields, ...summary }) => ({ ...summary, readPermission: `${summary.type}:${summary.key}:read` })))
    for (const meta of entities) {
      if ([meta.key, meta.name].some(name => path === `/meta/${name}`)) return json(route, meta)
    }
    if (path.endsWith("/filters")) return json(route, [{ key: "vehicleId", label: "Автомобиль", fieldType: "reference" }])
    if (path === `/catalog/vehicles/${car.id}`) return json(route, car)
    if (path === `/catalog/repair-kinds/${express}`) return json(route, { ...base, id: express, name: "Экспресс-обслуживание", walkInCustomerId: ids.network })
    if (path === `/catalog/work-order-states/${working}`) return json(route, { ...base, id: working, name: "В работе", status: "in_progress" })
    if (path.startsWith("/catalog/counterparties/")) return json(route, {
      ...base, id: path.split("/").pop(), name: path.endsWith(ids.merchant) ? "Владелец" : "Разовый клиент",
      isFolder: false, type: "customer", legalForm: "individual", fullName: null, inn: null,
    })
    if (path === "/document/work-order") {
      filters.push(searchParams.get("filter") ?? "")
      return json(route, {
        items: [{ id: ids.outflow, version: 1, deletionMark: false, posted: true, postedVersion: 1, number: "ЗН-17",
          date: "2026-10-25T10:00:00Z", vehicleId: car.id, mileage: 29650, state: { id: working, name: "В работе" } }],
        totalCount: null, hasMore: false, hasPrev: false,
      })
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  return filters
}

test("a vehicle card opens only this vehicle's visits and seeds a fresh work order", async ({ page }) => {
  const filters = await setup(page)
  await page.goto(`/catalogs/vehicles/${car.id}`)
  await expect(page.getByRole("link", { name: "ЗН-17" })).toHaveAttribute("href", `/documents/work-orders/${ids.outflow}`)
  expect(JSON.parse(filters[0])).toEqual([{ field: "vehicle_id", operator: "eq", value: car.id }])
  await page.getByRole("link", { name: "Новый заезд" }).click()
  await expect(page.locator('[data-field="vehicleId"]')).toContainText(car.name)
  await expect(page.locator('[data-field="customerId"]')).toContainText("Владелец")
  await expect(page.locator('[data-field="stateId"]')).toContainText("В работе")
})

test("express service uses the repair kind's walk-in customer without requiring a vehicle", async ({ page }) => {
  await setup(page)
  await page.goto("/documents/work-orders/new?draft=express")
  await expect(page.locator('[data-field="repairKindId"]')).toContainText("Экспресс-обслуживание")
  await expect(page.locator('[data-field="customerId"]')).toContainText("Разовый клиент")
  await expect(page.locator('[data-field="vehicleId"]')).toContainText("Выберите")
})

test("vehicle history stays out of the store when service is off", async ({ page }) => {
  const history = await setup(page, false)
  await page.goto(`/catalogs/vehicles/${car.id}`)
  await expect(page.locator('[data-field="name"] input')).toHaveValue(car.name)
  await expect(page.getByRole("link", { name: "Новый заезд" })).toHaveCount(0)
  expect(history).toEqual([])
})

test("a reader can open a visit but cannot start one", async ({ page }) => {
  await setup(page, true, ["catalog:vehicle:read", "document:work_order:read"])
  await page.goto(`/catalogs/vehicles/${car.id}`)
  await expect(page.getByRole("link", { name: "ЗН-17" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Новый заезд" })).toHaveCount(0)
})

async function openVisit(page: Page, cashier = false) {
  await setup(page, true, cashier ? [
    "document:work_order:read", "document:cash_receipt:create", "processing:vehicle_handover:run",
  ] : [
    "document:work_order:read", "document:work_order:update", "document:work_order:post",
    "processing:vehicle_handover:run", "processing:vehicle_handover:deliver",
    "catalog:vehicle:read", "catalog:counterparty:read", "catalog:work_order_state:read",
  ])
  const completed = "01960000-0000-7000-8000-000000000103"
  const closed = "01960000-0000-7000-8000-000000000104"
  let version = 3
  let debt = "1000"
  let issued = false
  let stateId = cashier ? closed : working
  const path = `/api/v1/document/work-order/${ids.outflow}`
  await page.route("**/api/v1/catalog/work-order-states/*", route => {
    const id = route.request().url().split("/").pop()
    return json(route, { id, version: 1, deletionMark: false, code: "W",
      name: id === working ? "В работе" : id === completed ? "Завершён" : "Закрыт" })
  })
  await page.route(`**${path}**`, route => {
    if (route.request().url().endsWith("/repost")) {
      const body = route.request().postDataJSON()
      expect(body.version).toBe(version)
      expect(body.stateId).toBe(stateId === working ? completed : closed)
      stateId = body.stateId
      version++
    }
    return json(route, {
      id: ids.outflow, number: "ЗН-17", date: "2026-10-25T10:00:00Z", version, posted: true,
      postedVersion: version, deletionMark: false, repairRequest: null, customerId: ids.merchant, vehicleId: car.id, mileage: 29650,
      stateId, status: stateId === working ? "in_progress" : stateId === completed ? "completed" : "closed",
      currencyId: ids.network, vatMode: "none", totalAmount: "1000", appliedAdvance: "0", workshopStock: false,
    })
  })
  await page.route("**/api/v1/processings/vehicle_handover/commands/**", route => {
    expect(route.request().postDataJSON()).toEqual({ orderId: ids.outflow, version })
    const run = route.request().url().endsWith("/deliver/run")
    if (run) {
      expect(debt).toBe("0")
      expect(issued).toBe(false)
      issued = true
    }
    const result = { message: "OK", data: { debt, handedOverAt: issued ? "2026-10-26T14:00:00Z" : undefined } }
    return json(route, run ? { result } : result)
  })
  await page.goto(`/documents/work-orders/${ids.outflow}`)
  return { bar: page.getByRole("group", { name: "Приёмка и выдача" }), pay: () => { debt = "0" } }
}

test("an advisor completes, closes and hands over only a paid visit", async ({ page }) => {
  const { bar, pay } = await openVisit(page)
  await bar.getByRole("button", { name: "Завершить работы" }).click()
  await bar.getByRole("button", { name: "Закрыть наряд" }).click()
  const issue = bar.getByRole("button", { name: "Выдать автомобиль" })
  await expect(bar).toContainText(/Ожидается оплата|К оплате/)
  await expect(bar.getByRole("button", { name: "Оплата в кассу" })).toHaveCount(0)
  await expect(issue).toBeDisabled()
  pay()
  await bar.getByRole("button", { name: "Обновить расчёты" }).click()
  await expect(issue).toBeEnabled()
  const mileage = page.locator('[data-field="mileage"] input')
  await mileage.fill("29651")
  await expect(issue).toBeDisabled()
  await expect(bar.getByRole("button", { name: "Оплата в кассу" })).toHaveCount(0)
  await mileage.fill("29650")
  await expect(issue).toBeEnabled()
  await issue.click()
  await page.getByRole("button", { name: "Подтвердить выдачу" }).click()
  await expect(bar).toContainText("Автомобиль выдан")
  await expect(issue).toHaveCount(0)
})

test("a cashier can start a receipt but cannot hand over the car", async ({ page }) => {
  const { bar } = await openVisit(page, true)
  await expect(bar.getByRole("button", { name: "Оплата в кассу" })).toBeEnabled()
  await expect(bar.getByRole("button", { name: "Обновить расчёты" })).toBeVisible()
  await expect(bar.getByRole("button", { name: "Выдать автомобиль" })).toHaveCount(0)
  await bar.getByRole("button", { name: "Оплата в кассу" }).click()
  await expect(page).toHaveURL(new RegExp(`/documents/cash-receipts/new\\?basisType=work_order&basisId=${ids.outflow}$`))
})
