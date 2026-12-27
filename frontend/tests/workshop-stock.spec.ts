import { expect, test, type Route } from "@playwright/test"
import type { WorkOrderResponse, WorkshopIssueListRow, WorkshopIssueResponse } from "@/configuration/trade/types/generated/http-contracts"
import { minorUnitsSchema } from "@/lib/money"
import type { DatasetQueryRequest, EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const zero = minorUnitsSchema.parse("0")
const report = "/api/v1/reports/trade-work-order-supply"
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
const visit = process.env.E2E_CONFIGURATION === "automotive" ? { mileage: 0, repairRequest: null } : {}
const row = (id: string, number: string, day: number, more: Partial<WorkshopIssueListRow> = {}): WorkshopIssueListRow => ({
  id, number, date: `2026-12-${day}T10:00:00Z`, version: 1, deletionMark: false, posted: true, postedVersion: 1, workOrderId: job.id,
  warehouse: { id: ids.wallet, name: "Основной склад" }, ...more,
})
const draft: WorkshopIssueResponse = {
  id: ids.adjustment, number: "", date: "2026-12-21T10:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 0,
  organizationId: ids.network, workOrderId: job.id, warehouseId: ids.wallet,
  goods: [{ lineId: ids.address, lineNo: 1, workOrderLine: 5, itemId: ids.outflow, quantity: 2 }],
}
const options = (workshop: boolean) => ["work_orders", "workshop_stock"].map(key =>
  ({ key, label: key, layer: "base", enabled: key === "work_orders" || workshop, enabledByDefault: false, dependsOn: key === "work_orders" ? [] : ["work_orders"] }))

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
  const queries: DatasetQueryRequest[] = []
  const lists: URL[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const request = call.request()
    const url = new URL(request.url())
    if (url.pathname === report) {
      queries.push(request.postDataJSON())
      return json(call, { totalItems: 1, truncated: false, items: [{ line_code: 5, work_code: null, item_id: ids.outflow, item_id__name: "Фильтр масляный",
        required: "4", in_workshop: "2", not_ordered: "0", reserved: "1", placed: "1", lacking: "0" }] })
    }
    if (url.pathname === issues || url.pathname === returns) {
      lists.push(url)
      if (lists.length <= 2) return json(call, { code: "INTERNAL_ERROR", message: "Ошибка", details: {} }, 500)
      const items = url.pathname === issues
        ? [row(ids.adjustment, "ВЦ-2", 23, { posted: false }), row(ids.address, "ВЦ-1", 21)] : [row(ids.outflow, "ВИ-1", 22)]
      return json(call, { items, hasMore: false, hasPrev: false, totalCount: null })
    }
    return serve(call)
  })
  await page.goto(`/documents/work-orders/${job.id}`)
  const supply = page.locator("details", { hasText: "Обеспечение товарами и материалами" })
  await supply.locator("summary").click()
  await expect(supply.getByRole("columnheader")).toHaveText(["Номенклатура", "Код работы", "Нужно", "В цехе", "Не заказано", "В резерве", "Едет", "Осталось закупить"])
  await expect(supply.getByRole("row", { name: /Фильтр масляный/ }).getByRole("cell")).toHaveText(["Фильтр масляный", "—", "4", "2", "0", "1", "1", "0"])
  expect(queries.at(-1)?.select).toContain("in_workshop")

  const moved = page.locator("details", { hasText: "Выдача в цех и возврат" })
  expect(lists).toEqual([])
  await moved.locator("summary").click()
  await expect(moved.getByRole("status")).toHaveText("Не удалось загрузить документы")
  await moved.getByRole("button", { name: "Обновить" }).click()
  await expect(moved.getByRole("link")).toHaveText(["Выдача в цех ВЦ-1", "Возврат из цеха ВИ-1", "Выдача в цех ВЦ-2"])
  await expect(moved.getByRole("link", { name: "ВИ-1" })).toHaveAttribute("href", `/documents/workshop-returns/${ids.outflow}`)
  await expect(moved.getByRole("row", { name: /ВЦ-1/ }).getByRole("cell").last()).toHaveText("Проведён")
  await expect(moved.getByRole("row", { name: /ВЦ-2/ }).getByRole("cell").last()).toHaveText("Не проведён")
  expect(JSON.parse(lists.at(-1)?.searchParams.get("filter") ?? "[]")).toMatchObject([{ field: "work_order_id", operator: "eq", value: job.id }])
})

test("without the option the work order asks for nothing of the workshop", async ({ page }) => {
  const queries: DatasetQueryRequest[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const request = call.request()
    if (new URL(request.url()).pathname !== report) return serve(call, false)
    queries.push(request.postDataJSON())
    return json(call, { totalItems: 0, truncated: false, items: [] })
  })
  await page.goto(`/documents/work-orders/${job.id}`)
  await page.locator("details", { hasText: "Обеспечение товарами и материалами" }).locator("summary").click()
  await expect.poll(() => queries.length).toBeGreaterThan(0)
  expect(queries.at(-1)?.select).not.toContain("in_workshop")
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
