import { expect, test } from "@playwright/test"
import type { CreateCustomerOrderRequest, CustomerOrderResponse, WorkOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import { minorUnitsSchema } from "@/lib/money"
import type { DatasetQueryRequest, EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const zero = minorUnitsSchema.parse("0")
const report = "/api/v1/reports/trade-work-order-supply"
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

test("the work order shows how its lines are supplied", async ({ page }) => {
  const queries: DatasetQueryRequest[] = []
  let answers = 0
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const request = call.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") return json(call, [jobMeta])
    if (pathname === "/api/v1/meta/WorkOrder" || pathname === "/api/v1/meta/work_order") return json(call, jobMeta)
    if (pathname === `/api/v1/document/work-order/${job.id}`) return json(call, job)
    if (pathname === report) {
      queries.push(request.postDataJSON())
      if (++answers === 1) return json(call, { code: "INTERNAL_ERROR", message: "Ошибка", details: {} }, 500)
      const row = { item_id: ids.outflow, item_id__name: "Фильтр масляный", customer_order_id: ids.adjustment, customer_order_id__number: "ЗП-12" }
      return json(call, { totalItems: 2, truncated: false, items: [
        { ...row, line_code: 5, work_code: 2, required: "2", not_ordered: "0", reserved: "1.5", placed: "0.5", lacking: "0" },
        { ...row, line_code: null, work_code: null, required: "0", not_ordered: "0", reserved: "3", placed: "0", lacking: "0" },
      ] })
    }
    return json(call, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/work-orders/${job.id}`)
  const panel = page.locator("details", { hasText: "Обеспечение товарами и материалами" })
  await expect(panel).toBeVisible()
  expect(queries).toEqual([])
  await panel.locator("summary").click()
  await expect(panel.getByRole("status")).toHaveText("Не удалось загрузить обеспечение")
  await panel.getByRole("button", { name: "Обновить" }).click()
  const row = panel.getByRole("row", { name: /Фильтр масляный/ })
  await expect(row.first().getByRole("cell")).toHaveText(["Фильтр масляный", "2", "2", "0", "1,5", "0,5", "0"])
  await expect(row.last()).toContainText("сверх потребности")
  await expect(panel.getByRole("link", { name: "ЗП-12" })).toHaveAttribute("href", `/documents/customer-orders/${ids.adjustment}`)
  await expect(panel.getByRole("link", { name: "Открыть отчёт" })).toHaveAttribute("href", `/reports/trade-work-order-supply?f.work_order_id=${job.id}`)
  expect(queries.at(-1)).toMatchObject({ dataset: "trade-work-order-supply", filters: { work_order_id: [job.id] }, orderBy: "line_code" })
})

test("a reader without the report sees only the history", async ({ page }) => {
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
