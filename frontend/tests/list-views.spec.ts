import { minorUnitsSchema } from "@/lib/money"
import { expect, test, type Page } from "@playwright/test"
import type { CustomerOrderListRow, CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { InterfacePrefs } from "@/types/user-prefs"
import type { EntityMetadataResponse, MetadataDocumentCapabilities } from "@/types/generated/http-contracts"
import { bouncingPress, commonAPIResponse, erpUser, ids, installSession, json, press } from "./helpers"

// A list's kanban and calendar read their own part of the list from the
// server, with the list's search and filters: a column counts every order in
// its status, a month shows every document of its days (review #38). The
// board only shows; a status is changed in the document (review #37).
const admin = { ...erpUser, isAdmin: true }
const capabilities: MetadataDocumentCapabilities = {
  list: true,
  read: true,
  create: true,
  update: true,
  delete: false,
  setDeletionMark: true,
  post: true,
  unpost: true,
  repost: true,
  copy: false,
  batchAction: false,
  batchActionByFilter: false,
  exportList: false,
  printForms: false,
  relatedDocuments: false,
  movements: false,
}
const orderMeta: EntityMetadataResponse = {
  key: "customer_order",
  name: "CustomerOrder",
  type: "document",
  routePrefix: "customer-order",
  capabilities,
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  fields: [
    { name: "number", type: "string", label: "Номер" },
    { name: "date", type: "datetime", label: "Дата" },
    { name: "status", type: "string", label: "Статус", readOnly: true },
  ],
  statuses: {
    field: "status",
    initial: "open",
    values: [
      { value: "open", label: "Открыт" },
      { value: "in_progress", label: "В работе" },
      { value: "completed", label: "Выполнен" },
    ],
  },
}
const order = (n: number, status: string, date = "2026-12-10T09:00:00Z"): CustomerOrderResponse => ({
  id: `20000000-0000-4000-8000-${String(n).padStart(12, "0")}`,
  version: 1,
  deletionMark: false,
  posted: true,
  postedVersion: 1,
  number: `ЗК-${String(n).padStart(3, "0")}`,
  date,
  customerId: ids.merchant,
  warehouseId: ids.wallet,
  currencyId: ids.network,
  vatMode: "none",
  totalAmount: minorUnitsSchema.parse("0"),
  status,
})

interface Setup {
  failPrefs?: () => boolean
  saved?: string
  filters?: Promise<void>
  prefs?: Promise<void>
  entity?: Promise<void>
  count?: (params: URLSearchParams) => Promise<number | null>
  meta?: Partial<EntityMetadataResponse>
}

interface ListRequest {
  filter: { field: string; operator: string; value?: string }[]
  search: string | null
  after: string | null
  before: string | null
  around: string | null
  limit: string | null
  fields: string | null
}

interface MockListAnswer {
  items: CustomerOrderListRow[]
  hasMore?: boolean
  hasPrev?: boolean
  nextCursor?: string
  prevCursor?: string
  targetIndex?: number
  totalCount?: number | null
}

async function open(
  page: Page,
  url: string,
  answer: string | ((request: ListRequest) => MockListAnswer),
  setup: Setup = {},
) {
  const requests: ListRequest[] = []
  const urls: URL[] = []
  const writes: string[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", async (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    if (process.env.METAPUS_META_DELAY && /^\/api\/v1\/meta\/(CustomerOrder|customer_order)(\/filters)?$/.test(pathname)) {
      await new Promise((resolve) => setTimeout(resolve, Number(process.env.METAPUS_META_DELAY)))
    }
    const effectiveMeta: EntityMetadataResponse = setup.meta ? { ...orderMeta, ...setup.meta } : orderMeta
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, statuses: _statuses, ...summary } = effectiveMeta
      return json(route, [summary])
    }
    if (["/api/v1/meta/customer_order", "/api/v1/meta/CustomerOrder"].includes(pathname)) {
      await setup.entity
      return json(route, effectiveMeta)
    }
    if (pathname === "/api/v1/meta/customer_order/filters") {
      await setup.filters
      return json(route, setup.saved ? [{ key: "status", label: "Статус", fieldType: "enum" }] : [])
    }
    if (pathname === "/api/v1/me/preferences" && (setup.saved || setup.prefs)) {
      await setup.prefs
      if (setup.failPrefs?.()) return json(route, { code: "INTERNAL_ERROR", message: "Недоступно" }, 500)
      return json(route, {
        ...commonAPIResponse(pathname, admin),
        listFilters: setup.saved
          ? {
              customer_order: { [setup.saved]: { operator: "eq", value: "open" } },
            }
          : {},
      })
    }
    if (pathname === "/api/v1/document/customer-order/count" && setup.count) {
      return json(route, { totalCount: await setup.count(searchParams) })
    }
    if (pathname.startsWith("/api/v1/document/customer-order") && route.request().method() !== "GET") writes.push(pathname)
    if (pathname === "/api/v1/document/customer-order") {
      urls.push(new URL(route.request().url()))
      const request: ListRequest = {
        filter: JSON.parse(searchParams.get("filter") ?? "[]"),
        search: searchParams.get("search"),
        after: searchParams.get("after"),
        before: searchParams.get("before"),
        around: searchParams.get("around"),
        limit: searchParams.get("limit"),
        fields: searchParams.get("fields"),
      }
      requests.push(request)
      if (typeof answer === "string") return route.fulfill({ path: answer, contentType: "application/json" })
      const { items, hasMore = false, hasPrev = false, nextCursor, prevCursor, targetIndex, totalCount = items.length } = answer(request)
      return json(route, {
        items,
        hasMore,
        hasPrev,
        totalCount,
        ...(nextCursor ? { nextCursor } : hasMore ? { nextCursor: `c${requests.length}` } : {}),
        ...(prevCursor ? { prevCursor } : {}),
        ...(targetIndex !== undefined ? { targetIndex } : {}),
      })
    }
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(url)
  return { requests, writes, urls }
}

const statusOf = (request: ListRequest) => request.filter.find((item) => item.field === "status")?.value

test("a table and a board wider than their area scroll sideways to the last column", async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 700 })
  await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
  await open(page, listPath, () => ({ items: [order(1, "in_progress")] }))
  await page.route("**/api/v1/meta/customer_order/filters", (route) => json(route, [{ key: "number", label: "Номер", fieldType: "string" }]))
  await page.reload()
  const filters = page.getByRole("button", { name: "Добавить фильтр" })
  await expect(filters).toBeVisible()
  const status = page.getByRole("columnheader", { name: "Статус" })
  const cell = page.locator("tr[data-row-id]").getByRole("cell").last()
  await expect(status).not.toBeInViewport({ ratio: 1 })
  await page.locator("tr[data-row-id]").hover()
  await page.mouse.wheel(2000, 0)
  await expect(status).toBeInViewport({ ratio: 1 })
  // The heads stay over their columns, and the filters where they were.
  await expect.poll(async () => Math.round((await cell.boundingBox())!.x - (await status.boundingBox())!.x)).toBe(0)
  await expect(filters).toBeInViewport({ ratio: 1 })

  await page.goto(`${listPath}?view=kanban`)
  const last = page.getByRole("list", { name: "Канбан по статусам" }).getByRole("listitem").last()
  await expect(last).not.toBeInViewport({ ratio: 1 })
  await page.getByText("ЗК-001").first().hover()
  await page.mouse.wheel(2000, 0)
  await expect(last).toBeInViewport({ ratio: 1 })
})

test("a kanban column counts every order in its status and reads more on demand", async ({ page }) => {
  const working = Array.from({ length: 31 }, (_, i) => order(i + 1, "in_progress"))
  const { requests, writes } = await open(page, "/documents/customer-orders?view=kanban", (request) => {
    const status = statusOf(request)
    if (status === "in_progress")
      return request.after
        ? { items: working.slice(30), totalCount: 31 }
        : { items: working.slice(0, 30), hasMore: true, totalCount: 31 }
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
  expect(
    requests
      .filter((r) => !r.after)
      .map(statusOf)
      .sort(),
  ).toEqual(["completed", "in_progress", "open"])
  // The next page is read by the cursor the column's last page gave.
  const working30 = requests.flatMap((request, index) =>
    statusOf(request) === "in_progress" && !request.after ? [`c${index + 1}`] : [],
  )
  expect(
    requests.filter((request) => statusOf(request) === "in_progress" && request.after).map((request) => request.after),
  ).toEqual([working30.at(-1)])

  // The list's search reaches every column.
  await page.getByPlaceholder(/Поиск/).first().fill("ЗК-00")
  await expect
    .poll(() =>
      requests
        .filter((request) => request.search === "ЗК-00" && statusOf(request))
        .map(statusOf)
        .sort(),
    )
    .toEqual(["completed", "in_progress", "open"])

  // A card opens its order; nothing is written from the board.
  await column("Выполнен")
    .getByRole("button", { name: /ЗК-090/ })
    .dblclick({ delay: 50 })
  await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${order(90, "completed").id}$`), { timeout: 30_000 })
  expect(writes).toEqual([])
})

test("a calendar month shows every document of its six weeks, or asks to narrow the list", async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-15T12:00:00"))
  let many = false
  const { requests } = await open(page, "/documents/customer-orders?view=calendar", (request) => {
    if (!request.filter.some((item) => item.field === "date"))
      return { items: [order(1, "open")], hasMore: true, totalCount: 600 }
    if (many) return { items: Array.from({ length: 500 }, (_, i) => order(i + 1, "open")), hasMore: true, totalCount: 1600 }
    // Two pages: the second is read too.
    return request.after
      ? { items: [order(3, "completed", "2026-12-24T15:00:00Z")], totalCount: 3 }
      : {
          items: [order(1, "open", "2026-12-10T09:00:00Z"), order(2, "in_progress", "2026-12-10T18:00:00Z")],
          hasMore: true,
          totalCount: 3,
        }
  })
  await expect(page.getByRole("heading", { name: "Декабрь 2026 г." })).toBeVisible()
  await expect(page.getByText("В месяце: 3")).toBeVisible()
  await expect(page.getByRole("button", { name: "ЗК-003" })).toBeVisible()
  expect(requests).toHaveLength(2)
  const month = requests.filter((request) => request.filter.some((item) => item.field === "date"))
  // From the Monday before the 1st to the last Sunday shown: days, whose bounds the server takes in the tenant's timezone.
  expect(month[0].filter).toEqual([
    { field: "date", operator: "gte", value: "2026-11-30" },
    { field: "date", operator: "lte", value: "2027-01-10" },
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
  await expect(
    page.getByText("За эти шесть недель больше 1000 документов. Уточните отбор, чтобы увидеть их по дням"),
  ).toBeVisible()
  await expect(page.getByRole("button", { name: /^ЗК-/ })).toHaveCount(0)
})

for (const view of ["table", "kanban", "calendar"] as const) {
  test(`a ${view} opens an order only when both clicks land on it`, async ({ page }) => {
    await page.clock.setFixedTime(new Date("2026-12-15T12:00:00"))
    const [neighbour, target] = [order(1, "open"), order(2, "open")]
    const opened: string[] = []
    page.on("request", (request) => {
      const { pathname } = new URL(request.url())
      if (pathname.startsWith("/documents/customer-orders/")) opened.push(pathname)
    })
    await open(page, `/documents/customer-orders${view === "table" ? "" : `?view=${view}`}`, (request) => {
      const status = statusOf(request)
      return { items: !status || status === "open" ? [neighbour, target] : [] }
    })
    const record = ({ id, number }: CustomerOrderResponse) =>
      view === "table" ? page.locator(`tr[data-row-id="${id}"]`) : page.getByRole("button", { name: number })
    const current = view === "table" ? /(^| )bg-accent( |$)/ : /(^| )ring-primary( |$)/

    // The list moved under a still pointer, or the pointer crossed the border of two rows.
    await press(page, record(neighbour), 1)
    await expect(record(neighbour)).toHaveClass(current)
    await press(page, record(target), 2)
    await expect(record(target)).toHaveClass(current)

    // The first click went to a control outside the records.
    await press(page, page.getByPlaceholder(/Поиск/).first(), 1)
    await press(page, record(neighbour), 2)
    await expect(record(neighbour)).toHaveClass(current)

    // The first click only activated the window, so the page has the second one alone.
    await page.evaluate(() => window.dispatchEvent(new Event("blur")))
    await press(page, record(neighbour), 2)

    if (view === "table") {
      const checkbox = record(neighbour).getByRole("checkbox")
      await press(page, checkbox, 1)
      await expect(checkbox).toBeChecked()
      await press(page, checkbox, 2)
      await expect(checkbox).not.toBeChecked()
    }

    await record(target).dblclick({ delay: 50 })
    await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${target.id}$`), { timeout: 30_000 })
    expect([...new Set(opened)]).toEqual([`/documents/customer-orders/${target.id}`])
  })
}

for (const view of ["table", "kanban", "calendar"] as const) {
  test(`a ${view} tells a bouncing mouse button from a double click`, async ({ page }) => {
    await page.clock.setFixedTime(new Date("2026-12-15T12:00:00"))
    const target = order(1, "open")
    await open(page, `/documents/customer-orders${view === "table" ? "" : `?view=${view}`}`, (request) => {
      const status = statusOf(request)
      return { items: !status || status === "open" ? [target] : [] }
    })
    const record = view === "table"
      ? page.locator(`tr[data-row-id="${target.id}"]`)
      : page.getByRole("button", { name: target.number })

    // One press that came as two only selects the record.
    await bouncingPress(page, record, 1)
    await expect(record).toHaveClass(view === "table" ? /(^| )bg-accent( |$)/ : /(^| )ring-primary( |$)/)
    await page.waitForTimeout(600)
    await expect(page).toHaveURL(/\/documents\/customer-orders(\?|$)/)

    // Two presses of the same button open it, though the system counts four.
    await bouncingPress(page, record, 1)
    await page.waitForTimeout(100)
    await bouncingPress(page, record, 3)
    await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${target.id}$`), { timeout: 30_000 })
  })
}

test("the profile turns the bounce guard off for a mouse with a double-click button", async ({ page }) => {
  const target = order(1, "open")
  await open(page, "/documents/customer-orders", () => ({ items: [target] }))
  const saved: InterfacePrefs[] = []
  await page.route("**/api/v1/me/preferences/interface", async (route) => {
    saved.push(route.request().postDataJSON())
    await route.fulfill({ status: 204 })
  })
  const record = page.locator(`tr[data-row-id="${target.id}"]`)
  await expect(record).toBeVisible()

  await page.getByText(admin.email).click()
  await page.getByRole("menuitem", { name: "Настройки профиля" }).click()
  const guard = page.getByRole("switch", { name: "Защита от случайного двойного клика" })
  await expect(guard).toBeChecked()
  await guard.click()
  await expect(guard).not.toBeChecked()
  await expect.poll(() => saved).toEqual([{ ignoreMouseBounce: false }])
  await page.keyboard.press("Escape")
  await expect(guard).toHaveCount(0)

  await page.waitForTimeout(600)
  await bouncingPress(page, record, 1)
  await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${target.id}$`), { timeout: 30_000 })
})

test("profile 100 pages of orders", async ({ page }) => {
  test.skip(process.env.METAPUS_SCROLL_PROFILE !== "1", "Local performance profile")
  test.setTimeout(300_000)
  const rows = page.locator("tr[data-row-id]")
  let bytes = 0
  const responses: Promise<number>[] = []
  page.on("requestfinished", (request) => {
    if (new URL(request.url()).pathname === "/api/v1/document/customer-order") {
      responses.push(request.sizes().then((sizes) => sizes.responseBodySize))
    }
  })
  const started = performance.now()
  const { requests } = await open(page, "/documents/customer-orders", ({ after, before, limit }) => {
    let pageIndex = 0
    if (after?.startsWith("p:")) pageIndex = Number(after.slice(2)) + 1
    else if (before?.startsWith("p:")) pageIndex = Math.max(0, Number(before.slice(2)) - 1)
    expect(limit).toBe("100")
    const start = pageIndex * 100
    const items = Array.from({ length: 100 }, (_, i) => order(start + i + 1, "open"))
    bytes += Buffer.byteLength(JSON.stringify(items))
    return {
      items,
      hasPrev: pageIndex > 0,
      hasMore: pageIndex < 99,
      prevCursor: `p:${pageIndex}`,
      nextCursor: `p:${pageIndex}`,
      totalCount: null,
    }
  })
  const viewport = page.locator("[data-radix-scroll-area-viewport]").first()
  const finalRowId = order(10000, "open").id
  let lastLoggedPage = 0
  await expect.poll(async () => {
    await viewport.evaluate((el) => {
      el.scrollTop = el.scrollHeight
    })
    const loaded = requests.length
    if (loaded === 1 || (loaded % 10 === 0 && loaded > lastLoggedPage)) {
      lastLoggedPage = loaded
      const loadedText = await page.locator("text=/Показано \\d+/").first().textContent().catch(() => null)
      console.log({ pages: loaded, domRows: await rows.count(), loadedText, bytes, elapsed: performance.now() - started })
    }
    return page.locator(`tr[data-row-id="${finalRowId}"]`).count()
  }, { timeout: 60_000, intervals: [50] }).toBe(1)
  expect(requests).toHaveLength(100)
  const bodies = await Promise.all(responses)
  console.log({ responses: bodies.length, bodyBytes: bodies.reduce((sum, size) => sum + size, 0) })
  const record = order(10000, "open")
  await page.route(`**/api/v1/document/customer-order/${record.id}*`, (route) => json(route, record))
  await page.locator(`tr[data-row-id="${record.id}"]`).dblclick({ delay: 50 })
  await page.waitForURL(`**/${record.id}*`)
  const listTab = page.locator("[data-tab-id]").filter({ hasText: "Заказы покупателей" }).first()
  await listTab.click()
  await page.locator(`tr[data-row-id="${record.id}"]`).waitFor({ state: "visible", timeout: 10_000 })
  await page.waitForTimeout(250)
  console.log({ restoredDomRows: await rows.count(), requestsOnReturn: requests.length - 100 })
  expect(requests.length - 100).toBe(0)
})

test("profile the first page captured from the matching server", async ({ page }) => {
  const snapshot = process.env.METAPUS_LIST_PROFILE_PAGE
  test.skip(!snapshot, "Use the synthetic response exported by TestListProfile")
  if (!snapshot) return
  test.setTimeout(150_000)
  const rows = page.locator("tr[data-row-id]")
  // Playwright polls locators at increasing intervals. Timestamp insertion
  // inside the page to separate actual rendering from the polling overhead.
  await page.addInitScript(() => {
    const observer = new MutationObserver(() => {
      if (!document.querySelector("tr[data-row-id]")) return
      performance.mark("list-first-row")
      observer.disconnect()
    })
    observer.observe(document, { subtree: true, childList: true })
  })
  const sample = async () => {
    await rows.first().waitFor({ timeout: 10_000 })
    return page.evaluate(() => {
      const paths = performance.getEntriesByType("resource")
      const data = paths.find((entry) => new URL(entry.name).pathname === "/api/v1/document/customer-order")
      const meta = paths.filter((entry) => /\/meta\/(CustomerOrder|customer_order)(\/filters)?$/.test(new URL(entry.name).pathname))
      if (!data || meta.length !== 2) throw new Error("Missing list or metadata timings")
      return {
        gap: data.startTime - Math.min(...meta.map((entry) => entry.startTime)),
        data: data.startTime,
        row: performance.getEntriesByName("list-first-row")[0].startTime,
      }
    })
  }
  const { requests } = await open(page, "/documents/customer-orders", snapshot)
  console.log({ first: await sample(), rows: await rows.count() })
  const times: Awaited<ReturnType<typeof sample>>[] = []
  for (let i = 0; i < 55; i++) {
    await page.reload({ waitUntil: "domcontentloaded" })
    const timing = await sample()
    if (i >= 5) times.push(timing)
  }
  for (const field of ["gap", "data", "row"] as const) {
    const ms = times.map((timing) => timing[field]).sort((a, b) => a - b)
    console.log(field, { requests: requests.length, p50: ms[24], p95: ms[47] })
  }
  expect(requests).toHaveLength(56)
  await expect(rows).toHaveCount(100)
})

function gate() {
  let release!: () => void
  const promise = new Promise<void>((resolve) => {
    release = resolve
  })
  return { promise, release }
}

const listPath = "/documents/customer-orders"

test("independent metadata reads finish in either order and one unfiltered page needs only preferences", async ({ page }) => {
  const entity = gate(),
    filters = gate(),
    prefs = gate()
  const pending: string[] = []
  page.on("request", (r) => {
    const path = new URL(r.url()).pathname
    if (/\/meta\/(CustomerOrder|customer_order)(\/filters)?$/.test(path)) pending.push(path)
  })
  const { urls } = await open(page, listPath, () => ({ items: [order(1, "open")], totalCount: null }), {
    entity: entity.promise,
    prefs: prefs.promise,
    filters: filters.promise,
  })
  await expect.poll(() => pending.length).toBe(2)
  entity.release()
  expect(urls).toHaveLength(0)
  prefs.release()
  await expect(page.getByText("1 запись", { exact: true })).toBeVisible()
  expect(urls[0].searchParams.get("skipCount")).toBe("true")
  filters.release()
  await expect(page.locator("tr[data-row-id]")).toHaveCount(1)
  expect(urls).toHaveLength(1)
})

test("a saved filter must be restored before any view reads data", async ({ page }) => {
  const filters = gate()
  const { requests } = await open(page, listPath, () => ({ items: [order(1, "open")] }), {
    saved: "status",
    filters: filters.promise,
  })
  await expect(page.locator("[data-list-page]")).toBeVisible()
  expect(requests).toHaveLength(0)
  filters.release()
  await expect(page.locator("tr[data-row-id]")).toHaveCount(1)
  expect(requests.map((r) => r.filter)).toEqual([[{ field: "status", fieldType: "enum", operator: "eq", value: "open" }]])
  await page.getByRole("button", { name: "Канбан", exact: true }).click()
  await expect(page.getByRole("list", { name: "Канбан по статусам" })).toBeVisible()
  await expect.poll(() => requests.length).toBe(4)
  for (const request of requests.slice(1)) expect(request.filter[0]).toEqual(requests[0].filter[0])
  await page.getByRole("button", { name: "Таблица", exact: true }).click()
  await expect(page.locator("tr[data-row-id]")).toHaveCount(1)
  expect(requests).toHaveLength(5)
})

test("unrecoverable saved field blocks the page until reset", async ({ page }) => {
  const { requests } = await open(page, listPath, () => ({ items: [] }), { saved: "removed_field" })
  await expect(page.getByText(/Не удалось восстановить отбор/)).toBeVisible()
  expect(requests).toHaveLength(0)
  await page.getByRole("button", { name: "Сбросить отбор", exact: true }).first().click()
  await expect.poll(() => requests.length).toBe(1)
})

test("around consumes one page without a recount, a stale count cannot overwrite zero", async ({ page }) => {
  const delayed = gate()
  const counts: URLSearchParams[] = []
  const item = order(1, "open")
  const firstPage = Array.from({ length: 100 }, (_, i) => order(i + 1, "open"))
  const { urls } = await open(
    page,
    listPath + "?view=kanban&around=" + item.id,
    (req) => (req.search ? { items: [], totalCount: null } : { items: firstPage, hasMore: true, totalCount: null }),
    {
      count: async (params) => {
        counts.push(params)
        if (!params.has("search")) {
          await delayed.promise
          return 812
        }
        return 0
      },
    },
  )
  await expect(page.locator(`tr[data-row-id="${item.id}"]`)).toBeVisible()
  await expect(page).toHaveURL(new RegExp(listPath + "$"))
  expect(urls).toHaveLength(1)
  expect(counts).toHaveLength(0)
  await page.getByRole("button", { name: "Посчитать все", exact: true }).click()
  await expect.poll(() => counts.length).toBe(1)
  await page.getByPlaceholder(/Поиск/).first().fill("no rows")
  await expect.poll(() => urls.length).toBe(2)
  // An empty result has no further pages: it needs no count and shows no status line.
  await expect(page.getByText("По этим условиям ничего не найдено")).toBeVisible()
  await expect(page.locator("[data-list-status]")).toHaveCount(0)
  delayed.release()
  await page.waitForTimeout(100)
  expect(counts.map((q) => q.toString())).toEqual([""])
  await expect(page.locator("[data-list-status]")).toHaveCount(0)
  await expect(page.getByText(/812/)).toHaveCount(0)
})

test("empty CEL window continues using the cursor and unknown counts stay explicit", async ({ page }) => {
  const { requests } = await open(
    page,
    listPath,
    (req) => ({
      items: req.after ? Array.from({ length: 100 }, (_, i) => order(i + 1, "open")) : [],
      hasMore: true,
      totalCount: null,
    }),
    { count: async () => null },
  )
  await expect(page.locator(`tr[data-row-id="${order(1, "open").id}"]`)).toBeVisible()
  expect(requests.map((r) => r.after)).toEqual([null, "c1"])
  await page.getByRole("button", { name: "Посчитать все", exact: true }).click()
  await expect(page.getByText(/Точный итог недоступен/)).toBeVisible()
})

test("failed preferences block the list until retry restores the saved filter", async ({ page }) => {
  let failed = true
  const { requests } = await open(page, listPath, () => ({ items: [] }), { saved: "status", failPrefs: () => failed })
  await expect(page.getByText(/Не удалось загрузить настройки списка/)).toBeVisible()
  expect(requests).toHaveLength(0)
  failed = false
  await page.getByRole("button", { name: "Повторить", exact: true }).click()
  await expect.poll(() => requests.length).toBe(1)
  expect(requests[0].filter).toEqual([{ field: "status", fieldType: "enum", operator: "eq", value: "open" }])
})

test("sorting a counted list preserves the total without a second count", async ({ page }) => {
  let counts = 0
  const firstPage = Array.from({ length: 100 }, (_, i) => order(i + 1, "open"))
  const { urls } = await open(page, listPath, () => ({ items: firstPage, hasMore: true, totalCount: null }), {
    count: async () => {
      counts++
      return 193
    },
  })
  await expect(page.locator(`tr[data-row-id="${firstPage[0].id}"]`)).toBeVisible()
  await page.getByRole("button", { name: "Посчитать все", exact: true }).click()
  await expect(page.getByText("Показано 100 из 193", { exact: true })).toBeVisible()
  await page.getByRole("columnheader", { name: /Номер/ }).first().click()
  await expect.poll(() => urls.length).toBe(2)
  await expect(page.getByText("Показано 100 из 193", { exact: true })).toBeVisible()
  expect(counts).toBe(1)
})

test("rows stay on screen while the list reloads and after a failed refresh", async ({ page }) => {
  const rows = Array.from({ length: 80 }, (_, i) => order(i + 1, "open"))
  const { urls } = await open(page, listPath, (request) => ({ items: request.search ? rows.slice(0, 2) : rows }))
  const drawn = page.locator("tr[data-row-id]")
  const viewport = page.locator("[data-radix-scroll-area-viewport]", { has: page.locator("table") })
  await expect(page.getByText("80 записей", { exact: true })).toBeVisible()

  let mode: "hold" | "fail" | "pass" = "pass"
  const held: (() => void)[] = []
  await page.route("**/api/v1/document/customer-order?*", async (route) => {
    if (mode === "fail") return json(route, { code: "INTERNAL_ERROR", message: "Сбой списка" }, 500)
    if (mode === "hold") await new Promise<void>((resolve) => held.push(resolve))
    return route.fallback()
  })
  const reload = async (act: () => Promise<void>) => {
    const before = urls.length
    mode = "hold"
    await act()
    await expect.poll(() => held.length).toBe(1)
    await expect(drawn.first()).toBeVisible()
    await expect(page.getByText("80 записей", { exact: true })).toBeVisible()
    mode = "pass"
    held.pop()?.()
    await expect.poll(() => urls.length).toBe(before + 1)
  }
  const refresh = page.getByRole("button", { name: "Обновить", exact: true })

  // The same query keeps the place, another one starts from the top.
  await viewport.evaluate((element) => { element.scrollTop = 900 })
  await reload(() => refresh.click())
  await expect(page.locator("[aria-busy]").filter({ has: page.locator("table") })).toHaveCount(0)
  expect(await viewport.evaluate((element) => element.scrollTop)).toBe(900)
  await reload(() => page.getByRole("columnheader", { name: /Номер/ }).first().click())
  await expect.poll(() => viewport.evaluate((element) => element.scrollTop)).toBe(0)

  mode = "fail"
  await refresh.click()
  await expect(page.getByText("Не удалось обновить список. Показаны прежние строки.", { exact: true })).toBeVisible()
  await expect(drawn.first()).toBeVisible()

  // Rows of another query must not pass for the result of a failed search.
  await page.getByPlaceholder(/Поиск/).first().fill("ЗК-00")
  await expect(page.getByText("Сбой списка", { exact: true })).toBeVisible()
  await expect(drawn).toHaveCount(0)
  mode = "pass"
  await page.getByRole("button", { name: "Повторить", exact: true }).click()
  await expect(drawn).toHaveCount(2)
})

test("returning from an unchanged document restores the same tab without a new list request", async ({ page }) => {
  const item = order(1, "open")
  const { requests } = await open(page, listPath, () => ({ items: [item] }))
  await page.route(`**/api/v1/document/customer-order/${item.id}*`, (route) => json(route, item))
  const row = page.locator("tr[data-row-id]").first()
  await row.dblclick({ delay: 50 })
  await page.waitForURL(`**/${item.id}*`)
  await page.locator("[data-tab-id]").filter({ hasText: "Заказы покупателей" }).first().click()
  await expect(row).toBeVisible()
  expect(requests).toHaveLength(1)
})

test("ticked rows survive a visit to another tab and clear when the rows change", async ({ page }) => {
  const rows = [order(1, "open"), order(2, "open"), order(3, "open")]
  const { requests } = await open(page, listPath, (req) => ({ items: req.search ? [rows[0]] : rows }))
  await page.route(`**/api/v1/document/customer-order/${rows[2].id}*`, (route) => json(route, rows[2]))
  const tick = (id: string) => page.locator(`tr[data-row-id="${id}"]`).getByRole("checkbox")
  await tick(rows[0].id).click()
  await tick(rows[1].id).click()
  await expect(page.getByText(/^Выбрано 2$/)).toBeVisible()

  await page.locator(`tr[data-row-id="${rows[2].id}"]`).dblclick({ delay: 50 })
  await page.waitForURL(`**/${rows[2].id}*`)
  await page.locator("[data-tab-id]").filter({ hasText: "Заказы покупателей" }).first().click()
  await expect(page.getByText(/^Выбрано 2$/)).toBeVisible()
  await expect(tick(rows[0].id)).toBeChecked()
  await expect(tick(rows[1].id)).toBeChecked()
  await expect(tick(rows[2].id)).not.toBeChecked()
  expect(requests).toHaveLength(1)

  await page.getByPlaceholder(/Поиск/).first().fill("first")
  await expect.poll(() => requests.length).toBe(2)
  await expect(tick(rows[0].id)).not.toBeChecked()
  await expect(page.getByText(/^Выбрано/)).toHaveCount(0)
})

test("returning after unposting refreshes the loaded page once", async ({ page }) => {
  let item = order(1, "open")
  const { requests } = await open(page, listPath, () => ({ items: [item] }))
  const path = `**/api/v1/document/customer-order/${item.id}`
  await page.route(path, (route) => json(route, item))
  await page.route(path + "/unpost", (route) => {
    item = { ...item, version: 2, posted: false }
    return json(route, item)
  })
  await page.locator("tr[data-row-id]").first().dblclick({ delay: 50 })
  await page.getByRole("button", { name: "Отменить проведение", exact: true }).click({ timeout: 8000 })
  await expect(page.getByText("Проведение отменено", { exact: true })).toBeVisible()
  await page.locator("[data-tab-id]").filter({ hasText: "Заказы покупателей" }).first().click()
  await expect(page.locator("tr[data-row-id]")).toHaveCount(1)
  // The kept row is on screen before the refresh is sent; a second refresh would follow at once.
  await expect.poll(() => requests.length).toBe(2)
  await page.waitForTimeout(250)
  expect(requests).toHaveLength(2)
})

test("virtualized table bounds DOM rows and preserves keyboard navigation, Shift range, copy, context menu and dialog isolation", async ({ page }) => {
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"])
  const dataset = Array.from({ length: 500 }, (_, i) => order(i + 1, "open"))
  const lastRecord = dataset[dataset.length - 1]
  await open(page, listPath, () => ({ items: dataset, hasMore: false, totalCount: dataset.length }))
  await page.route(`**/api/v1/document/customer-order/${lastRecord.id}*`, (route) => json(route, lastRecord))

  const rows = page.locator("tr[data-row-id]")
  await expect(rows.first()).toBeVisible()

  // Live DOM rows must stay bounded by viewport + 2*overscan(10) + 1 focused row (well under 500).
  const initialCount = await rows.count()
  expect(initialCount).toBeGreaterThan(10)
  expect(initialCount).toBeLessThan(80)
  await expect(page.locator("tr[data-virtual-spacer]")).toHaveAttribute("aria-hidden", "true")

  // Click cell on row 1, test Cmd/Ctrl+C copy on virtualized cell.
  const firstNumberCell = page.locator(`tr[data-row-id="${dataset[0].id}"] td[data-column-key="number"]`)
  await firstNumberCell.click()
  await page.evaluate(() => navigator.clipboard.writeText(""))
  await page.keyboard.press("ControlOrMeta+c")
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe("ЗК-001")

  // ArrowDown + Shift+ArrowDown range selection.
  await page.keyboard.press("ArrowDown")
  await expect(page.locator(`tr[data-row-id="${dataset[1].id}"]`)).toHaveAttribute("data-focused", "true")
  await page.keyboard.press("Shift+ArrowDown")
  await page.keyboard.press("Shift+ArrowDown")
  await expect(page.locator(`tr[data-row-id="${dataset[1].id}"]`)).toHaveAttribute("data-selected", "true")
  await expect(page.locator(`tr[data-row-id="${dataset[2].id}"]`)).toHaveAttribute("data-selected", "true")
  await expect(page.locator(`tr[data-row-id="${dataset[3].id}"]`)).toHaveAttribute("data-selected", "true")

  // PageDown moves multiple rows and keeps focus on the active row.
  await page.keyboard.press("PageDown")
  const afterPageDownId = await page.locator('tr[data-focused="true"]').getAttribute("data-row-id")
  expect(afterPageDownId).not.toBe(dataset[3].id)

  // End jumps to row 500 (previously unmounted), mounts it, focuses it, and keeps DOM bounded.
  await page.keyboard.press("End")
  const lastRow = page.locator(`tr[data-row-id="${lastRecord.id}"]`)
  await expect(lastRow).toBeVisible()
  await expect(lastRow).toHaveAttribute("data-focused", "true")
  await expect.poll(() => page.evaluate(() => document.activeElement?.getAttribute("data-row-id"))).toBe(lastRecord.id)
  expect(await rows.count()).toBeLessThan(80)

  // Search input keeps keyboard control (Home inside input does not move table focus).
  const search = page.getByPlaceholder(/^Поиск \(/)
  await search.focus()
  await search.fill("abc")
  await page.keyboard.press("Home")
  await expect(lastRow).toHaveAttribute("data-focused", "true")
  await search.fill("")

  // Open command dialog (Ctrl+K): dialog keeps keyboard control while open.
  await page.getByRole("button", { name: "Поиск и команды" }).click()
  await expect(page.getByRole("dialog")).toBeVisible()
  await page.keyboard.press("Home")
  await expect(lastRow).toHaveAttribute("data-focused", "true")
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)

  // Context menu opens on the virtualized row.
  await lastRow.click({ button: "right" })
  await expect(page.getByRole("menu")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("menu")).toHaveCount(0)

  // Enter opens the focused virtualized row.
  await lastRow.focus()
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(new RegExp(`/documents/customer-orders/${lastRecord.id}$`))
})

test("around centers and focuses a virtualized target row without extra requests", async ({ page }) => {
  const dataset = Array.from({ length: 100 }, (_, i) => order(i + 1, "open"))
  const target = dataset[64]
  const { requests } = await open(page, `${listPath}?around=${target.id}`, () => ({
    items: dataset,
    hasPrev: true,
    hasMore: true,
    prevCursor: "p:5",
    nextCursor: "p:5",
    targetIndex: 64,
    totalCount: null,
  }))
  const targetRow = page.locator(`tr[data-row-id="${target.id}"]`)
  await expect(targetRow).toBeVisible()
  await expect(targetRow).toHaveAttribute("data-focused", "true")
  await page.waitForTimeout(200)
  // Must not trigger spurious loadPrev or second list request on initial around jump.
  expect(requests).toHaveLength(1)
})

test("bounded 5-page tab window evicts front pages, re-reads backwards, and restores tab without refetch", async ({ page }) => {
  const totalPages = 8
  const pageSize = 100
  const { requests } = await open(page, listPath, ({ after, before }) => {
    let pageIndex = 0
    if (after?.startsWith("p:")) pageIndex = Number(after.slice(2)) + 1
    else if (before?.startsWith("p:")) pageIndex = Math.max(0, Number(before.slice(2)) - 1)
    const start = pageIndex * pageSize
    return {
      items: Array.from({ length: pageSize }, (_, i) => order(start + i + 1, "open")),
      hasPrev: pageIndex > 0,
      hasMore: pageIndex < totalPages - 1,
      prevCursor: `p:${pageIndex}`,
      nextCursor: `p:${pageIndex}`,
      totalCount: null,
    }
  })

  const viewport = page.locator("[data-radix-scroll-area-viewport]").first()
  await expect(page.getByText("Показано 100", { exact: true })).toBeVisible()

  // Scroll down through all 8 pages: window stays capped at 5 pages (500 rows).
  const finalId = order(totalPages * pageSize, "open").id
  await expect.poll(async () => {
    await viewport.evaluate((el) => {
      el.scrollTop = el.scrollHeight
    })
    return page.locator(`tr[data-row-id="${finalId}"]`).count()
  }, { timeout: 15_000 }).toBe(1)
  expect(requests.length).toBeGreaterThanOrEqual(totalPages)
  await expect(page.getByText("Показано 500", { exact: true })).toBeVisible()
  expect(await page.locator("tr[data-row-id]").count()).toBeLessThan(80)

  // Open row 800 and return to list tab: zero extra requests even though hasPrev=true.
  const row800 = order(800, "open")
  await page.route(`**/api/v1/document/customer-order/${row800.id}*`, (route) => json(route, row800))
  const reqCountBeforeLeave = requests.length
  await page.locator(`tr[data-row-id="${row800.id}"]`).dblclick({ delay: 50 })
  await page.waitForURL(`**/${row800.id}*`)
  await page.locator("[data-tab-id]").filter({ hasText: "Заказы покупателей" }).first().click()
  await expect(page.locator(`tr[data-row-id="${row800.id}"]`)).toBeVisible()
  await page.waitForTimeout(250)
  expect(requests.length).toBe(reqCountBeforeLeave)

  // Now scroll back up to the top: backward cursor (`before`) re-reads evicted pages down to row 1.
  for (let step = 0; step < 6; step++) {
    await viewport.evaluate((el) => {
      el.scrollTop = 0
    })
    await page.waitForTimeout(120)
    if (await page.locator(`tr[data-row-id="${order(1, "open").id}"]`).isVisible().catch(() => false)) break
  }
  await expect(page.locator(`tr[data-row-id="${order(1, "open").id}"]`)).toBeVisible()
  expect(requests.some((r) => r.before !== null)).toBe(true)
  await expect(page.getByText("Показано 500", { exact: true })).toBeVisible()
})

test("selection survives page eviction, preserves totals, and re-reads evicted IDs with current permissions before batch action", async ({ page }) => {
  const totalPages = 7
  const pageSize = 100
  const batchMeta: EntityMetadataResponse = {
    ...orderMeta,
    capabilities: { ...capabilities, batchAction: true, batchActionByFilter: true },
    fields: [
      ...orderMeta.fields,
      { name: "totalAmount", type: "decimal", label: "Сумма" },
    ],
  }
  const orderWithAmount = (n: number): CustomerOrderResponse & { totalAmount: string } => ({
    ...order(n, "open"),
    posted: false,
    totalAmount: minorUnitsSchema.parse(String(n * 10)),
  })
  const allById = new Map(
    Array.from({ length: totalPages * pageSize }, (_, i) => {
      const rec = orderWithAmount(i + 1)
      return [rec.id, rec] as const
    }),
  )
  const refetchQueries: { field: string; operator: string; value?: string | string[] }[][] = []
  const batchPayloads: { ids: string[]; action: string }[] = []

  await installSession(page, admin)
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request()
    const { pathname, searchParams } = new URL(req.url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _f, statuses: _s, ...summary } = batchMeta
      return json(route, [summary])
    }
    if (["/api/v1/meta/customer_order", "/api/v1/meta/CustomerOrder"].includes(pathname)) return json(route, batchMeta)
    if (pathname === "/api/v1/meta/customer_order/filters") return json(route, [])
    if (pathname === "/api/v1/me/preferences") {
      return json(route, {
        ...commonAPIResponse(pathname, admin),
        listColumns: { customer_order: ["number", "date", "totalAmount"] },
      })
    }
    if (pathname === "/api/v1/document/customer-order/batch-action" && req.method() === "POST") {
      const body = req.postDataJSON() as { ids: string[]; action: string }
      batchPayloads.push(body)
      return json(route, {
        results: body.ids.map((id) => ({ id, success: true })),
        total: body.ids.length,
        success: body.ids.length,
        failed: 0,
      })
    }
    if (pathname === "/api/v1/document/customer-order") {
      const filter = JSON.parse(searchParams.get("filter") ?? "[]") as { field: string; operator: string; value?: string | string[] }[]
      const idIn = filter.find((f) => f.field === "id" && f.operator === "in")
      if (idIn && Array.isArray(idIn.value)) {
        refetchQueries.push(filter)
        const found = (idIn.value as string[]).map((id) => allById.get(id)).filter(Boolean)
        return json(route, { items: found, hasPrev: false, hasMore: false, totalCount: null })
      }
      const after = searchParams.get("after")
      const before = searchParams.get("before")
      let pageIndex = 0
      if (after?.startsWith("p:")) pageIndex = Number(after.slice(2)) + 1
      else if (before?.startsWith("p:")) pageIndex = Math.max(0, Number(before.slice(2)) - 1)
      const start = pageIndex * pageSize
      const items = Array.from({ length: pageSize }, (_, i) => allById.get(order(start + i + 1, "open").id)!)
      return json(route, {
        items,
        hasPrev: pageIndex > 0,
        hasMore: pageIndex < totalPages - 1,
        prevCursor: `p:${pageIndex}`,
        nextCursor: `p:${pageIndex}`,
        totalCount: null,
      })
    }
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })

  await page.goto(listPath)
  const row1 = orderWithAmount(1)
  const row2 = orderWithAmount(2)
  await expect(page.locator(`tr[data-row-id="${row1.id}"]`)).toBeVisible()

  // Select row 1 (amount 10) and row 2 (amount 20) via checkbox on page 1.
  await page.locator(`tr[data-row-id="${row1.id}"]`).getByRole("checkbox").click()
  await page.locator(`tr[data-row-id="${row2.id}"]`).getByRole("checkbox").click()
  await expect(page.getByText(/^Выбрано 2$/)).toBeVisible()

  // Scroll through 7 pages so page 1 is evicted from the 5-page window.
  const viewport = page.locator("[data-radix-scroll-area-viewport]").first()
  const row700 = orderWithAmount(700)
  await expect.poll(async () => {
    await viewport.evaluate((el) => {
      el.scrollTop = el.scrollHeight
    })
    return page.locator(`tr[data-row-id="${row700.id}"]`).count()
  }, { timeout: 15_000 }).toBe(1)
  await expect(page.getByText("Показано 500", { exact: true })).toBeVisible()
  // Selection survived eviction of page 1!
  await expect(page.getByText(/^Выбрано 2$/)).toBeVisible()

  // Ctrl/Cmd+click amount cell of row 700 (amount 7000) -> 3 selected rows, exact total 7030!
  const row700Amount = page.locator(`tr[data-row-id="${row700.id}"] td[data-column-key="totalAmount"]`)
  await row700Amount.click({ modifiers: ["ControlOrMeta"] })
  await expect(page.getByText(/^Выбрано 3$/)).toBeVisible()
  await expect(page.getByText("7\u00a0030")).toBeVisible()

  // Context menu on row 700 offers "Провести (3)" and re-reads evicted rows 1 & 2 before batch-action!
  await row700Amount.click({ button: "right" })
  const postItem = page.getByRole("menuitem", { name: "Провести (3)" })
  await expect(postItem).toBeVisible()
  await postItem.click()

  await expect.poll(() => batchPayloads.length).toBe(1)
  expect(refetchQueries.length).toBeGreaterThanOrEqual(1)
  const refetchedIds = refetchQueries[0][0].value as string[]
  expect(refetchedIds.sort()).toEqual([row1.id, row2.id].sort())
  expect(batchPayloads[0].action).toBe("post")
  expect(batchPayloads[0].ids.sort()).toEqual([row1.id, row2.id, row700.id].sort())
})

test("profile data-table at 100, 1000, 10000 rows and 20-page normal vs explicit selection", async ({ page }) => {
  test.skip(process.env.METAPUS_STAGE5_PROFILE !== "1", "Local Stage 5 performance profile")
  test.setTimeout(180_000)
  const cdp = await page.context().newCDPSession(page)
  await cdp.send("Performance.enable")
  const cdpMetrics = async () => {
    const { metrics } = await cdp.send("Performance.getMetrics")
    const get = (name: string) => metrics.find((m) => m.name === name)?.value ?? 0
    return {
      cdpNodes: Math.round(get("Nodes")),
      jsHeapMB: Number((get("JSHeapUsedSize") / (1024 * 1024)).toFixed(2)),
    }
  }

  for (const count of [100, 1000, 10000] as const) {
    const dataset = Array.from({ length: count }, (_, i) => order(i + 1, "open"))
    const started = performance.now()
    await open(page, listPath, () => ({ items: dataset, hasMore: false, totalCount: count }))
    const rows = page.locator("tr[data-row-id]")
    await rows.first().waitFor({ state: "visible", timeout: 30_000 })
    const renderMs = Number((performance.now() - started).toFixed(1))

    await rows.first().click()
    const arrowTimes: number[] = []
    for (let i = 0; i < 20; i++) {
      const t0 = performance.now()
      await page.keyboard.press("ArrowDown")
      await page.evaluate(() => new Promise<void>((r) => requestAnimationFrame(() => r())))
      arrowTimes.push(performance.now() - t0)
    }
    arrowTimes.sort((a, b) => a - b)

    const domStats = await page.evaluate(() => ({
      domRows: document.querySelectorAll("tr[data-row-id]").length,
      domNodes: document.querySelectorAll("*").length,
    }))
    const perf = await cdpMetrics()
    console.log("STAGE5_TABLE_SIZE", {
      count,
      renderMs,
      ...domStats,
      ...perf,
      arrowP50Ms: Number(arrowTimes[9].toFixed(2)),
      arrowP95Ms: Number(arrowTimes[18].toFixed(2)),
    })
    await page.unrouteAll({ behavior: "ignoreErrors" })
  }

  // Compare 20-page normal scroll vs explicit selection of 200 rows + scrolling 20 pages
  for (const mode of ["normal-scroll", "explicit-selection"] as const) {
    const totalPages = 20
    const pageSize = 100
    const started = performance.now()
    const { requests } = await open(page, listPath, ({ after, before }) => {
      let pageIndex = 0
      if (after?.startsWith("p:")) pageIndex = Number(after.slice(2)) + 1
      else if (before?.startsWith("p:")) pageIndex = Math.max(0, Number(before.slice(2)) - 1)
      const start = pageIndex * pageSize
      const items = Array.from({ length: pageSize }, (_, i) => order(start + i + 1, "open"))
      return {
        items,
        hasPrev: pageIndex > 0,
        hasMore: pageIndex < totalPages - 1,
        prevCursor: `p:${pageIndex}`,
        nextCursor: `p:${pageIndex}`,
        totalCount: null,
      }
    })
    const rows = page.locator("tr[data-row-id]")
    await rows.first().waitFor({ state: "visible", timeout: 20_000 })

    if (mode === "explicit-selection") {
      // Select all 100 rows on page 1 explicitly
      await page.getByRole("checkbox", { name: "Выбрать все строки" }).click()
    }

    const viewport = page.locator("[data-radix-scroll-area-viewport]").first()
    for (let step = 0; step < 60 && requests.length < totalPages; step++) {
      await viewport.evaluate((el) => {
        el.scrollTop = el.scrollHeight
      })
      await page.waitForTimeout(80)
    }
    const elapsedMs = Number((performance.now() - started).toFixed(1))
    const domStats = await page.evaluate(() => ({
      domRows: document.querySelectorAll("tr[data-row-id]").length,
      domNodes: document.querySelectorAll("*").length,
    }))
    const loadedText = await page.locator("text=/Показано \\d+/").first().textContent().catch(() => null)
    const perf = await cdpMetrics()
    console.log("STAGE5_SCROLL_MODE", {
      mode,
      requests: requests.length,
      loadedText,
      elapsedMs,
      ...domStats,
      ...perf,
    })
    await page.unrouteAll({ behavior: "ignoreErrors" })
  }
})

test("list projection sends sorted fields, skips reload on reorder, reloads around focus, and keeps kanban/calendar fields", async ({
  page,
}) => {
  await page.clock.setFixedTime(new Date("2026-12-15T12:00:00"))
  const fullOrders: CustomerOrderResponse[] = [
    { ...order(1, "open", "2026-12-10T09:00:00Z"), description: "Первый заказ" },
    { ...order(2, "in_progress", "2026-12-11T10:00:00Z"), description: "Второй заказ" },
    { ...order(3, "completed", "2026-12-12T11:00:00Z"), description: "Третий заказ" },
  ]
  const projectRow = (row: CustomerOrderResponse, fieldsParam: string | null): CustomerOrderListRow => {
    if (!fieldsParam) return row
    const allowed = new Set(fieldsParam.split(",").filter(Boolean))
    const out: CustomerOrderListRow = {
      id: row.id,
      version: row.version,
      deletionMark: row.deletionMark,
      posted: row.posted,
      postedVersion: row.postedVersion,
    }
    if (allowed.has("number")) out.number = row.number
    if (allowed.has("date")) out.date = row.date
    if (allowed.has("status")) out.status = row.status
    if (allowed.has("description")) out.description = row.description
    return out
  }

  const { requests } = await open(
    page,
    "/documents/customer-orders",
    (request) => {
      const status = statusOf(request)
      const filtered = status ? fullOrders.filter((o) => o.status === status) : fullOrders
      const items = filtered.map((o) => projectRow(o, request.fields))
      const targetIndex = request.around ? items.findIndex((o) => o.id === request.around) : undefined
      return {
        items,
        totalCount: items.length,
        ...(targetIndex !== undefined && targetIndex >= 0 ? { targetIndex } : {}),
      }
    },
    {
      meta: {
        listProjection: true,
        fields: [
          ...orderMeta.fields,
          { name: "description", type: "string", label: "Комментарий" },
        ],
      },
    },
  )

  await expect(page.locator("tr[data-row-id]")).toHaveCount(3)
  await expect(page.getByText("ЗК-001")).toBeVisible()
  // The trade configuration shows the status in the order list (entity-overlays.ts).
  expect(requests.at(-1)?.fields).toBe("date,number,status")

  // Focus row 2 so subsequent projection change reloads around focusedId.
  await page.locator(`tr[data-row-id="${fullOrders[1].id}"]`).click()

  // Open column chooser via "Еще" -> "Настройка списка".
  await page.getByRole("button", { name: "Еще" }).click()
  await page.getByRole("menuitem", { name: "Настройка списка" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Настройка колонок")).toBeVisible()

  // Reorder the first two columns via keyboard DnD: must NOT trigger a new list request.
  const countBeforeReorder = requests.length
  const firstDragHandle = dialog.locator("button[aria-roledescription='sortable']").first()
  await firstDragHandle.focus()
  await page.keyboard.press("Space")
  // The library listens for keys a tick after the drag starts and says when a key moved the column.
  const announcement = page.locator('[id^="DndLiveRegion"]')
  await expect(async () => {
    await page.keyboard.press("ArrowDown")
    await expect(announcement.filter({ hasText: /item (\S+) was moved over droppable area (?!\1\.)/ })).toHaveCount(1, { timeout: 500 })
  }).toPass()
  await page.keyboard.press("Space")
  await expect(announcement.filter({ hasText: "was dropped" })).toHaveCount(1)
  await page.waitForTimeout(200)
  expect(requests.length).toBe(countBeforeReorder)

  // Hide "Статус" and enable hidden "Комментарий": triggers a projected reload around the focused row with "description".
  await dialog.locator("label", { hasText: "Статус" }).click()
  await dialog.locator("label", { hasText: "Комментарий" }).click()
  await expect.poll(() => requests.at(-1)?.fields).toBe("date,description,number")
  expect(requests.at(-1)?.around).toBe(fullOrders[1].id)
  await page.keyboard.press("Escape")
  await expect(dialog).toBeHidden()
  await expect(page.getByText("Первый заказ")).toBeVisible()

  // Switch to Kanban: even though "Статус" is hidden in Table, Kanban requests "status" plus card fields.
  const beforeKanban = requests.length
  await page.getByRole("button", { name: "Канбан", exact: true }).click()
  await expect(page.getByRole("list", { name: "Канбан по статусам" })).toBeVisible()
  await expect.poll(() => requests.slice(beforeKanban).length).toBeGreaterThanOrEqual(3)
  const kanbanFields = new Set(requests.slice(beforeKanban).map((r) => r.fields))
  expect([...kanbanFields]).toEqual(["date,description,number,status"])

  // Switch to Calendar: keeps date, subtitle, number, and status regardless of table hidden columns.
  const beforeCalendar = requests.length
  await page.getByRole("button", { name: "Календарь", exact: true }).click()
  await expect(page.getByRole("heading", { name: "Декабрь 2026 г." })).toBeVisible()
  await expect.poll(() => requests.slice(beforeCalendar).length).toBeGreaterThanOrEqual(1)
  expect(requests.at(-1)?.fields).toBe("date,description,number,status")

  // Switch back to Table and enable "Статус": refetches with status included and renders status badge.
  await page.getByRole("button", { name: "Таблица", exact: true }).click()
  await expect(page.locator("tr[data-row-id]")).toHaveCount(3)
  await page.getByRole("button", { name: "Еще" }).click()
  await page.getByRole("menuitem", { name: "Настройка списка" }).click()
  await expect(dialog.getByText("Настройка колонок")).toBeVisible()
  await dialog.locator("label", { hasText: "Статус" }).click()
  await expect.poll(() => requests.at(-1)?.fields).toBe("date,description,number,status")
  await page.keyboard.press("Escape")
  await expect(page.getByRole("cell", { name: "in_progress" })).toBeVisible()
})

test("a document list colours only the status, as the board does, other enum values are plain text", async ({ page }) => {
  await open(page, listPath, () => ({ items: [{ ...order(1, "in_progress"), description: "urgent" }] }), {
    meta: {
      fields: [
        { name: "number", type: "string", label: "Номер" },
        { name: "status", type: "enum", label: "Статус", enumValues: [{ value: "in_progress", label: "В работе" }] },
        { name: "description", type: "enum", label: "Срочность", enumValues: [{ value: "urgent", label: "Срочно" }] },
      ],
    },
  })
  await page.route("**/api/v1/me/preferences", (route) => json(route, {
    ...commonAPIResponse("/api/v1/me/preferences", admin),
    listColumns: { customer_order: ["number", "status", "description"] },
  }))
  await page.route("**/api/v1/meta/customer_order/filters", (route) => json(route, [
    { key: "status", label: "Статус", fieldType: "enum", enumValues: [{ value: "in_progress", label: "В работе" }] },
    { key: "description", label: "Срочность", fieldType: "enum", enumValues: [{ value: "urgent", label: "Срочно" }] },
  ]))
  await page.reload()
  const row = page.locator(`tr[data-row-id="${order(1, "open").id}"]`)
  const status = row.getByText("В работе", { exact: true })
  await expect(status).toBeVisible()
  await expect(row.getByText("Срочно", { exact: true })).toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
  const look = (cell: typeof status) => cell.evaluate((el) => [getComputedStyle(el).backgroundColor, getComputedStyle(el).color])
  const inTable = await look(status)
  expect(inTable[0]).not.toBe("rgba(0, 0, 0, 0)")
  await page.goto(`${listPath}?view=kanban`)
  const board = page.getByRole("list", { name: "Канбан по статусам" })
  expect(await look(board.getByText("В работе", { exact: true }))).toEqual(inTable)
  // Its tone is not the grey of a status without a colour.
  expect(await look(board.getByText("Выполнен", { exact: true }))).not.toEqual(inTable)
})

test("the header checkbox drops any selection and takes the loaded rows only from an empty one", async ({ page }) => {
  const rows = [order(1, "open"), order(2, "open"), order(3, "open")]
  await open(page, listPath, () => ({ items: rows, hasMore: true, totalCount: 600 }), {
    meta: { capabilities: { ...capabilities, batchAction: true, batchActionByFilter: true } },
  })
  const tick = (id: string) => page.locator(`tr[data-row-id="${id}"]`).getByRole("checkbox")
  const all = page.getByRole("checkbox", { name: "Выбрать все строки" })
  const clear = page.getByRole("checkbox", { name: "Очистить выбор" })
  const selected = page.getByText(/^Выбран/)

  await tick(rows[1].id).click()
  await expect(clear).toHaveAttribute("aria-checked", "mixed")
  await clear.press("Space")
  await expect(selected).toHaveCount(0)
  await expect(tick(rows[1].id)).not.toBeChecked()

  await all.click()
  await expect(page.getByText(/^Выбрано 3$/)).toBeVisible()
  await clear.click()
  await expect(selected).toHaveCount(0)

  // The rows of the filter that are not loaded stay selected when every loaded one is excluded.
  await all.click()
  await page.getByRole("button", { name: "Выбрать все по отбору", exact: true }).click()
  for (const row of rows) await tick(row.id).click()
  await expect(clear).toHaveAttribute("aria-checked", "mixed")
  await clear.click()
  await expect(selected).toHaveCount(0)
  await expect(all).toHaveAttribute("aria-checked", "false")
})

test("an empty list tells nothing found from nothing yet and drops the search", async ({ page }) => {
  let any = true
  const { requests } = await open(page, listPath, (req) => ({ items: any && !req.search ? [order(1, "open")] : [] }))
  await expect(page.locator(`tr[data-row-id="${order(1, "open").id}"]`)).toBeVisible()
  const search = page.getByPlaceholder(/Поиск/).first()
  await search.fill("нет такого")
  await expect(page.getByText("По этим условиям ничего не найдено")).toBeVisible()
  await page.getByRole("button", { name: "Сбросить поиск и отбор", exact: true }).click()
  await expect(search).toHaveValue("")
  await expect(page.locator(`tr[data-row-id="${order(1, "open").id}"]`)).toBeVisible()

  any = false
  const before = requests.length
  await page.getByRole("button", { name: "Обновить", exact: true }).click()
  await expect.poll(() => requests.length).toBeGreaterThan(before)
  await expect(page.getByText(/^Здесь пока нет записей/)).toBeVisible()
  await expect(page.getByRole("button", { name: "Сбросить поиск и отбор" })).toHaveCount(0)
})

test("a document keeps its columns after an action from the list", async ({ page }) => {
  // The server sends only what is asked for and the service fields, as list_plan.go does.
  const always = ["id", "version", "deletionMark", "posted", "postedVersion"]
  const rows = [1, 2].map((n) => ({ ...order(n, "in_progress"), posted: false }))
  const { requests } = await open(page, listPath, (request) => {
    const ids = request.filter.find((f) => f.field === "id")?.value
    const asked = request.fields ? [...always, ...request.fields.split(",")] : null
    return {
      items: rows.filter((row) => !ids || ids.includes(row.id)).map((row) => (asked
        ? Object.fromEntries(Object.entries(row).filter(([key]) => asked.includes(key))) as CustomerOrderListRow
        : row)),
    }
  }, { meta: { listProjection: true, capabilities: { ...capabilities, batchAction: true } } })
  await page.route("**/api/v1/document/customer-order/batch-action", (route) => {
    const { ids: changed, action } = route.request().postDataJSON() as { ids: string[]; action: string }
    for (const row of rows) {
      if (!changed.includes(row.id)) continue
      if (action === "post") row.posted = true
      if (action === "unpost") row.posted = false
      if (action === "setDeletionMark") row.deletionMark = true
    }
    return json(route, { results: changed.map((id) => ({ id, success: true })), total: changed.length, success: changed.length, failed: 0 })
  })
  const row = page.locator(`tr[data-row-id="${rows[0].id}"]`)
  await expect(row).toContainText("in_progress")
  const shown = await row.innerText()
  const listFields = requests.at(-1)?.fields

  for (const [command, done] of [["Провести", "Проведено: 1"], ["Отменить проведение", "Отменено проведение: 1"], ["Пометить на удаление", "Помечено на удаление: 1"]]) {
    await row.click({ button: "right" })
    await page.getByRole("menuitem", { name: command }).click()
    await expect(page.getByText(done, { exact: true })).toBeVisible()
    expect(await row.innerText(), command).toBe(shown)
    const reread = requests.at(-1)
    expect(reread?.filter[0]?.field, command).toBe("id")
    expect(reread?.fields, command).toBe(listFields)
  }
})
