import { minorUnitsSchema } from "@/lib/money"
import { expect, test } from "@playwright/test"
import type { CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { DocumentStatusHistoryResponse, EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const order: CustomerOrderResponse = {
  id: ids.adjustment, number: "ЗК-021", date: "2026-09-20T12:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 5,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, status: "completed", vatMode: "none", totalAmount: minorUnitsSchema.parse("0"), description: "Закрытый заказ",
}
const meta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order",
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [{ name: "description", type: "string", label: "Комментарий" }, { name: "number", type: "string" }],
  statuses: { field: "status", initial: "open", values: [{ value: "in_progress", label: "В работе" }, { value: "completed", label: "Выполнен" }] },
}
const work = { status: "in_progress", statusLabel: "В работе" }
const done = { status: "completed", statusLabel: "Выполнен" }
const closed: DocumentStatusHistoryResponse = {
  items: [
    { ...work, changedAt: "2026-09-20T12:00:00Z", durationSeconds: 8100 },
    { ...done, previousStatus: "in_progress", previousStatusLabel: "В работе", changedAt: "2026-09-20T14:15:00Z", durationSeconds: 93600 },
    { ...work, previousStatus: "completed", previousStatusLabel: "Выполнен", changedAt: "2026-09-21T16:15:00Z", durationSeconds: 2700 },
    { ...done, previousStatus: "in_progress", previousStatusLabel: "В работе", changedAt: "2026-09-21T17:00:00Z" },
  ],
  summary: [
    { ...work, totalSeconds: 10800, visits: 2, ongoing: false },
    { ...done, totalSeconds: 93600, visits: 2, ongoing: false },
  ],
  workSeconds: 10800,
}
const open: DocumentStatusHistoryResponse = {
  items: [{ ...work, changedAt: "2026-09-20T12:00:00Z", durationSeconds: 45 }],
  summary: [{ ...work, totalSeconds: 45, visits: 1, ongoing: true }],
  workSeconds: 45,
}

test("the status history shows the time in each status and stops at a closed document", async ({ page }) => {
  let history = closed
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, statuses: _statuses, ...summary } = meta
      return json(route, [summary])
    }
    if ([meta.key, meta.name].some((name) => pathname === `/api/v1/meta/${name}`)) return json(route, meta)
    if (pathname === `/api/v1/document/customer-order/${order.id}`) return json(route, order)
    if (pathname === `/api/v1/document/customer-order/${order.id}/status-history`) return json(route, history)
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/customer-orders/${order.id}`)
  await page.getByRole("button", { name: "История статусов" }).click()
  const dialog = page.getByRole("dialog", { name: "История статусов" })
  await expect(dialog.getByText("Всего в незакрытых: 3 ч", { exact: true })).toBeVisible()
  await expect(dialog.getByRole("listitem")).toHaveCount(4)
  await expect(dialog.getByRole("listitem").nth(1)).toContainText("1 д 2 ч")
  await expect(dialog.getByRole("listitem").last()).toHaveText(/В работе → ВыполненСистема$/)
  await expect(dialog.getByText("сейчас")).toHaveCount(0)

  await page.keyboard.press("Escape")
  history = open
  await page.getByRole("button", { name: "История статусов" }).click()
  await expect(dialog.getByText("45 с · сейчас")).toBeVisible()
})
