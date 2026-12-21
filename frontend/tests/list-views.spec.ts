import { expect, test, type Page } from "@playwright/test"
import type { CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse, MetadataDocumentCapabilities } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

// A list's kanban and calendar read their own part of the list from the
// server, with the list's search and filters: a column counts every order in
// its status, a month shows every document of its days (review #38). The
// board only shows; a status is changed in the document (review #37).
const admin = { ...erpUser, isAdmin: true }
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: true, unpost: true, repost: true, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const orderMeta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order", capabilities,
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  fields: [
    { name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
    { name: "status", type: "string", label: "Статус", readOnly: true },
  ],
  statuses: { field: "status", initial: "open", values: [{ value: "open", label: "Открыт" }, { value: "in_progress", label: "В работе" }, { value: "completed", label: "Выполнен" }] },
}
const order = (n: number, status: string, date = "2026-12-10T09:00:00Z"): CustomerOrderResponse => ({
  id: `20000000-0000-4000-8000-${String(n).padStart(12, "0")}`, version: 1, deletionMark: false, posted: true, postedVersion: 1,
  number: `ЗК-${String(n).padStart(3, "0")}`, date, customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, status,
})

interface ListRequest { filter: { field: string; operator: string; value?: string }[]; search: string | null; after: string | null; limit: string | null }

async function open(page: Page, url: string, answer: (request: ListRequest) => { items: CustomerOrderResponse[]; hasMore?: boolean; totalCount?: number }) {
  const requests: ListRequest[] = []
  const writes: string[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, statuses: _statuses, ...summary } = orderMeta
      return json(route, [summary])
    }
    if (["/api/v1/meta/customer_order", "/api/v1/meta/CustomerOrder"].includes(pathname)) return json(route, orderMeta)
    if (pathname.startsWith("/api/v1/document/customer-order") && route.request().method() !== "GET") writes.push(pathname)
    if (pathname === "/api/v1/document/customer-order") {
      const request: ListRequest = {
        filter: JSON.parse(searchParams.get("filter") ?? "[]"), search: searchParams.get("search"), after: searchParams.get("after"), limit: searchParams.get("limit"),
      }
      requests.push(request)
      const { items, hasMore = false, totalCount = items.length } = answer(request)
      return json(route, { items, hasMore, hasPrev: false, totalCount, ...(hasMore ? { nextCursor: `c${requests.length}` } : {}) })
    }
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(url)
  return { requests, writes }
}

const statusOf = (request: ListRequest) => request.filter.find((item) => item.field === "status")?.value

test("a kanban column counts every order in its status and reads more on demand", async ({ page }) => {
  const working = Array.from({ length: 31 }, (_, i) => order(i + 1, "in_progress"))
  const { requests, writes } = await open(page, "/documents/customer-orders?view=kanban", (request) => {
    const status = statusOf(request)
    if (status === "in_progress") return request.after ? { items: working.slice(30), totalCount: 31 } : { items: working.slice(0, 30), hasMore: true, totalCount: 31 }
    if (status === "completed") return { items: [order(90, "completed")] }
    if (status === "open") return { items: [] }
    // The table's own page: a part of the orders, which the board does not count.
    return { items: working.slice(0, 5), hasMore: true, totalCount: 32 }
  })
  const board = page.getByRole("list", { name: "Канбан по статусам" })
  const column = (name: string) => board.getByRole("listitem", { name })
  await expect(column("В работе").getByLabel("Документов: 31")).toBeVisible()
  await expect(column("Выполнен").getByLabel("Документов: 1")).toBeVisible()
  await expect(column("Открыт")).toContainText("Нет документов")
  await expect(column("В работе").getByRole("button", { name: /^ЗК-/ })).toHaveCount(30)
  await column("В работе").getByRole("button", { name: "Показать ещё (1)" }).click()
  await expect(column("В работе").getByRole("button", { name: /^ЗК-/ })).toHaveCount(31)
  await expect(column("В работе").getByRole("button", { name: /Показать ещё/ })).toHaveCount(0)
  // The next page is read by the cursor the column's last page gave.
  const working30 = requests.flatMap((request, index) => (statusOf(request) === "in_progress" && !request.after ? [`c${index + 1}`] : []))
  expect(requests.filter((request) => statusOf(request) === "in_progress" && request.after).map((request) => request.after)).toEqual([working30.at(-1)])

  // The list's search reaches every column.
  await page.getByPlaceholder(/Поиск/).first().fill("ЗК-00")
  await expect.poll(() => requests.filter((request) => request.search === "ЗК-00" && statusOf(request)).map(statusOf).sort()).toEqual(["completed", "in_progress", "open"])

  // A card opens its order; nothing is written from the board.
  await column("Выполнен").getByRole("button", { name: /ЗК-090/ }).dblclick()
  await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${order(90, "completed").id}$`), { timeout: 30_000 })
  expect(writes).toEqual([])
})

test("a calendar month shows every document of its six weeks, or asks to narrow the list", async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-15T12:00:00"))
  let many = false
  const { requests } = await open(page, "/documents/customer-orders?view=calendar", (request) => {
    if (!request.filter.some((item) => item.field === "date")) return { items: [order(1, "open")], hasMore: true, totalCount: 600 }
    if (many) return { items: Array.from({ length: 500 }, (_, i) => order(i + 1, "open")), hasMore: true, totalCount: 1600 }
    // Two pages: the second is read too.
    return request.after
      ? { items: [order(3, "completed", "2026-12-24T15:00:00Z")], totalCount: 3 }
      : { items: [order(1, "open", "2026-12-10T09:00:00Z"), order(2, "in_progress", "2026-12-10T18:00:00Z")], hasMore: true, totalCount: 3 }
  })
  await expect(page.getByRole("heading", { name: "Декабрь 2026 г." })).toBeVisible()
  await expect(page.getByText("В месяце: 3")).toBeVisible()
  await expect(page.getByRole("button", { name: "ЗК-003" })).toBeVisible()
  const month = requests.filter((request) => request.filter.some((item) => item.field === "date"))
  // From the Monday before the 1st to the day after the last Sunday shown, at local midnight.
  expect(month[0].filter).toEqual([
    { field: "date", operator: "gte", value: new Date(2026, 10, 30).toISOString() },
    { field: "date", operator: "lt", value: new Date(2027, 0, 11).toISOString() },
  ])
  expect(month[0].limit).toBe("500")
  // The month's second page is read without asking, by the first one's cursor.
  const next = month.filter((request) => request.after)
  expect(next.length).toBeGreaterThan(0)
  // A cursor names the request it answered (cN for the Nth): the month's first page.
  for (const request of next) expect(month).toContain(requests[Number(request.after!.slice(1)) - 1])
  for (const request of next) expect(requests[Number(request.after!.slice(1)) - 1].after).toBeNull()

  many = true
  await page.getByRole("button", { name: "Следующий месяц" }).click()
  await expect(page.getByText("За эти шесть недель больше 1000 документов. Уточните отбор, чтобы увидеть их по дням")).toBeVisible()
  await expect(page.getByRole("button", { name: /^ЗК-/ })).toHaveCount(0)
})
