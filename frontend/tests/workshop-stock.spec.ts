import { expect, test, type Route } from "@playwright/test"
import type { WorkOrderResponse, WorkshopIssueListRow, WorkshopIssueResponse } from "@/configuration/trade/types/generated/http-contracts"
import { minorUnitsSchema } from "@/lib/money"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const zero = minorUnitsSchema.parse("0")
const supply = "/api/v1/processings/work_order_supply/commands/status/preview"
const issues = "/api/v1/document/workshop-issues"
const returns = "/api/v1/document/workshop-returns"
const capabilities: EntityMetadataResponse["capabilities"] = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: false, post: true, unpost: true, repost: true,
  copy: false, batchAction: false, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const heading: EntityMetadataResponse["fields"] = [{ name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" }]
const jobMeta: EntityMetadataResponse = {
  key: "work_order", name: "WorkOrder", type: "document", routePrefix: "work-order", capabilities,
  presentation: { singular: "Заказ-наряд", plural: "Заказ-наряды" }, fields: heading, tableParts: [],
}
const issueMeta: EntityMetadataResponse = {
  key: "workshop_issue", name: "WorkshopIssue", type: "document", routePrefix: "workshop-issues", capabilities, option: "workshop_stock",
  presentation: { singular: "Выдача в цех", plural: "Выдачи в цех" },
  fields: [...heading, { name: "workOrderId", type: "reference", referenceType: "work_order", label: "Заказ-наряд", required: true },
    { name: "warehouseId", type: "reference", referenceType: "warehouse", label: "Склад", required: true }],
  tableParts: [{ name: "goods", label: "Детали и материалы", fillLabel: "Заполнить по заказ-наряду", columns: [
    { name: "workOrderLine", type: "integer", label: "Строка наряда", noTotal: true },
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
  ] }],
}
const job: WorkOrderResponse = {
  id: ids.token, number: "ЗН-7", date: "2026-12-20T10:00:00Z", posted: true, postedVersion: 1, deletionMark: false, version: 1,
  customerId: ids.merchant, currencyId: ids.network, vatMode: "none", status: "in_progress", appliedAdvance: zero, totalAmount: zero, workshopStock: true,
}
// The add-on answers with its part of the work order.
const automotive = process.env.E2E_CONFIGURATION === "automotive"
const visit = automotive ? { mileage: 0, repairRequest: null } : {}
const place = automotive ? { workshop: { id: ids.merchant, name: "Ремзона" }, serviceBay: { id: ids.network, name: "Пост 1" } } : {}
const row = (id: string, number: string, day: number, more: Partial<WorkshopIssueListRow> = {}): WorkshopIssueListRow => ({
  id, number, date: `2026-12-${day}T10:00:00Z`, version: 1, deletionMark: false, posted: true, postedVersion: 1, workOrderId: job.id,
  warehouse: { id: ids.wallet, name: "Основной склад" }, ...more,
})
const draft: WorkshopIssueResponse = {
  id: ids.adjustment, number: "", date: "2026-12-21T10:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 0,
  organizationId: ids.network, workOrderId: job.id, warehouseId: ids.wallet,
  goods: [{ markingCodes: "", lineId: ids.address, lineNo: 1, workOrderLine: 5, itemId: ids.outflow, quantity: 2 }],
}
const options = (workshop: boolean) => ["work_orders", "workshop_stock", ...(automotive ? ["auto_service"] : [])].map(key =>
  ({ key, label: key, layer: key === "auto_service" ? "addon" : "base", enabled: key !== "workshop_stock" || workshop, enabledByDefault: false, dependsOn: key === "work_orders" ? [] : ["work_orders"] }))

function serve(call: Route, workshop = true) {
  const { pathname } = new URL(call.request().url())
  if (pathname === "/api/v1/options") return json(call, options(workshop))
  if (pathname === "/api/v1/meta/entities") return json(call, [jobMeta, issueMeta])
  if (pathname === "/api/v1/meta/WorkOrder" || pathname === "/api/v1/meta/work_order") return json(call, jobMeta)
  if (pathname === "/api/v1/meta/WorkshopIssue" || pathname === "/api/v1/meta/workshop_issue") return json(call, issueMeta)
  if (pathname === `/api/v1/document/work-order/${job.id}`) return json(call, { ...job, ...visit })
  return json(call, commonAPIResponse(pathname, admin) ?? [])
}

test("the work order shows what the workshop has and the documents that gave it", async ({ page }) => {
  const lists: URL[] = []
  const complaints: string[] = []
  page.on("console", message => { if (message.text().includes("same key")) complaints.push(message.text()) })
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const url = new URL(call.request().url())
    if (url.pathname === issues || url.pathname === returns) {
      lists.push(url)
      if (lists.length <= 2) return json(call, { code: "INTERNAL_ERROR", message: "Ошибка", details: {} }, 500)
      const items = url.pathname === issues
        ? [row(ids.adjustment, "ВЦ-2", 23, { posted: false }), row(ids.address, "ВЦ-1", 21, { recipient: { id: ids.outflow, name: "Петров" }, ...place })] : [row(ids.outflow, "ВИ-1", 22)]
      return json(call, { items, hasMore: false, hasPrev: false, totalCount: null })
    }
    return serve(call)
  })
  await page.goto(`/documents/work-orders/${job.id}`)
  const moved = page.locator("details", { hasText: "Выдача в цех и возврат" })
  expect(lists).toEqual([])
  await moved.locator("summary").click()
  await expect(moved.getByRole("status")).toHaveText("Не удалось загрузить документы")
  await moved.getByRole("button", { name: "Обновить" }).click()
  await expect(moved.getByRole("link")).toHaveText(["Выдача в цех ВЦ-1", "Возврат из цеха ВИ-1", "Выдача в цех ВЦ-2"])
  await expect(moved.getByRole("link", { name: "ВИ-1" })).toHaveAttribute("href", `/documents/workshop-returns/${ids.outflow}`)
  await expect(moved.getByRole("columnheader")).toHaveText(["Документ", "Дата", "Склад", ...(automotive ? ["Цех и пост"] : []), "Получил или сдал", "Состояние"])
  await expect(moved.getByRole("row", { name: /ВЦ-1/ }).getByRole("cell")).toHaveText(
    ["Выдача в цех ВЦ-1", "21.12.2026", "Основной склад", ...(automotive ? ["Ремзона, Пост 1"] : []), "Петров", "Проведён"])
  await expect(moved.getByRole("row", { name: /ВЦ-2/ }).getByRole("cell").last()).toHaveText("Не проведён")
  expect(JSON.parse(lists.at(-1)?.searchParams.get("filter") ?? "[]")).toMatchObject([{ field: "work_order_id", operator: "eq", value: job.id }])
  await expect(page.locator("details", { hasText: "Обеспечение товарами и материалами" })).toBeVisible()
  expect(complaints).toEqual([])
})

test("without the workshop the supply tells what is there, not what to issue", async ({ page }) => {
  let lacking = 0
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    if (new URL(call.request().url()).pathname !== supply) return serve(call, false)
    return json(call, { message: "", data: {
      active: true, workshop: false, issuable: false, warehouse: { id: ids.wallet, name: "Основной склад" }, warehouses: [{ id: ids.wallet, name: "Основной склад" }], surplus: [],
      lines: [{ code: 5, item: "Фильтр масляный", required: 2 + lacking, inWorkshop: 0, reserved: 0, coming: 0, free: 2, lacking, unordered: 2 + lacking, unplaced: 0,
        available: 2, state: lacking ? "partly" : "ready", label: lacking ? "Есть на складе частично" : "Есть на складе" }],
    } })
  })
  await page.goto(`/documents/work-orders/${job.id}`)
  const panel = page.locator("details", { hasText: "Обеспечение товарами и материалами" })
  await panel.locator("summary").click()
  await expect(panel.getByRole("columnheader")).toHaveText(["Номенклатура", "Состояние", "Нужно", "В резерве", "Едет", "Свободно", "Не хватает", "Есть на складе"])
  await expect(panel.getByRole("cell", { name: "Есть на складе" })).toBeVisible()
  await expect(panel.getByRole("link", { name: "Выдать в цех" })).toHaveCount(0)
  await expect(panel.getByRole("link", { name: "Заказать недостающее" })).toHaveCount(0)
  lacking = 1
  await panel.getByRole("button", { name: "Обновить" }).click()
  await expect(panel.getByRole("link", { name: "Заказать недостающее" })).toBeVisible()
  await expect(page.getByText("Выдача в цех и возврат")).toHaveCount(0)
})

test("an issue is entered on the work order, and a refusal leads to the documents in the way", async ({ page }) => {
  const writes: object[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const request = call.request()
    const { pathname } = new URL(request.url())
    if (pathname === `${issues}/based-on/work_order/${job.id}`) return json(call, draft)
    if (pathname === issues && request.method() === "POST") {
      writes.push(request.postDataJSON())
      return json(call, { code: "WORKSHOP_OVER_ISSUED", message: "Выдаётся больше, чем нужно наряду. Уже выдано: ВЦ-1",
        details: { objects: [{ name: "ВЦ-1", url: `/documents/workshop-issues/${ids.address}` }] } }, 422)
    }
    return serve(call)
  })
  await page.goto(`/documents/workshop-issues/new?basisType=work_order&basisId=${job.id}`)
  await expect(page.locator('td[data-field="goods.0.workOrderLine"] input')).toHaveValue("5")
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("2")
  await expect(page.getByRole("button", { name: "Заполнить по заказ-наряду" })).toBeVisible()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  const notice = page.locator("[data-sonner-toast]")
  await expect(notice.getByRole("link", { name: "ВЦ-1" })).toHaveAttribute("href", `/documents/workshop-issues/${ids.address}`)
  expect(writes).toMatchObject([{ workOrderId: job.id, warehouseId: ids.wallet, goods: [{ workOrderLine: 5, itemId: ids.outflow, quantity: 2 }] }])
  // What was entered is still there to correct.
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("2")
})
