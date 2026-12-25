import { expect, test, type Page } from "@playwright/test"
import type { EntityMetadataResponse, ListViewResponse } from "@/types/generated/http-contracts"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const statuses = [
  { value: "open", label: "Открыт" }, { value: "in_progress", label: "В работе" },
  { value: "completed", label: "Выполнен" }, { value: "cancelled", label: "Отменён" },
]
const orderMeta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order",
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true, post: true, unpost: true, repost: true,
    copy: true, batchAction: true, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  fields: [
    { name: "number", type: "string", label: "Номер" },
    { name: "date", type: "datetime", label: "Дата" },
    { name: "status", type: "string", label: "Статус", readOnly: true, enumValues: statuses },
  ],
  statuses: { field: "status", initial: "open", values: statuses },
}
const day = "2026-12-10T09:00:00Z"
const view = (n: number, name: string, status: string, extra: Partial<ListViewResponse> = {}): ListViewResponse => ({
  id: `30000000-0000-4000-8000-00000000000${n}`, entityType: "customer_order", name, authorId: null, visibility: "system", isDefault: false,
  sortOrder: n, config: { filters: { status: { operator: "eq", value: status } } }, builtIn: true, version: 0, createdAt: day, updatedAt: day, ...extra,
})
const shipped = [view(1, "Открытые", "open"), view(2, "В работе", "in_progress"), view(3, "Выполненные", "completed"), view(4, "Отменённые", "cancelled")]
const mine = view(5, "Мой порядок", "open", {
  visibility: "personal", authorId: ids.user, builtIn: false, version: 1,
  config: { filters: { number: { operator: "contains", value: "ЗП" } }, sortColumn: "number", sortDir: "desc" },
})
const order = {
  id: "20000000-0000-4000-8000-000000000001", version: 1, deletionMark: false, posted: true, postedVersion: 1, number: "ЗП-1", date: day,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", totalAmount: "0", status: "open",
}

async function open(page: Page, views: ListViewResponse[], stored?: string) {
  await installSession(page, admin)
  const requests: { filter: { field: string; operator: string; value: string }[]; orderBy: string | null }[] = []
  let saved: JsonObject = stored ? { status: { operator: "eq", value: stored } } : {}
  const writes: JsonObject[] = []
  await page.route("**/api/v1/**", (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/meta/entities") return json(route, [orderMeta])
    if (/^\/meta\/.+\/filters$/.test(path)) return json(route, [
      { key: "number", label: "Номер", fieldType: "string" }, { key: "status", label: "Статус", fieldType: "enum", enumValues: statuses },
    ])
    if (/^\/meta\/(customer_order|CustomerOrder)$/.test(path)) return json(route, orderMeta)
    if (path === "/me/preferences" && route.request().method() === "GET") return json(route, { ...commonAPIResponse(pathname, admin), listFilters: { customer_order: saved } })
    if (path === "/me/preferences/list-filters/customer_order") {
      saved = jsonObjectSchema.parse(route.request().postDataJSON())
      writes.push(saved)
      return json(route, {})
    }
    if (path === "/me/list-views" && route.request().method() === "POST") {
      const { name, config } = route.request().postDataJSON()
      if (config.sortColumn === null) delete config.sortColumn // The server omits what is empty.
      views.push(view(9, name, "", { ...mine, id: "30000000-0000-4000-8000-000000000009", name, config }))
      return json(route, views.at(-1), 201)
    }
    if (path.startsWith("/me/list-views/")) return json(route, views)
    if (path === "/document/customer-order") {
      requests.push({ filter: JSON.parse(searchParams.get("filter") ?? "[]"), orderBy: searchParams.get("orderBy") })
      return json(route, { items: [order], hasMore: false, hasPrev: false, totalCount: 1 })
    }
    if (path === "/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto("/documents/customer-orders")
  await expect(page.locator("[data-row-id]").first()).toBeVisible()
  const asked = () => requests.at(-1)?.filter.map(({ field, value }) => `${field}=${value}`).join()
  return { requests, asked, writes }
}
const button = (page: Page) => page.getByRole("button", { name: /^Вид списка:/ })
const pick = async (page: Page, name: string | RegExp) => {
  await button(page).click()
  await page.getByRole("menuitemradio", { name }).click()
}

test("a view is chosen beside «Создать», one at a time, and «Все» drops the conditions", async ({ page }) => {
  const { asked, requests } = await open(page, [...shipped, mine])
  await expect(button(page)).toHaveText("Все")
  const create = await page.getByRole("link", { name: "Создать", exact: true }).boundingBox()
  const at = await button(page).boundingBox()
  expect(at!.y).toBe(create!.y)
  expect(at!.x - create!.x - create!.width).toBeLessThan(12)

  await button(page).click()
  await expect(page.getByRole("menuitemradio")).toHaveText(["Все", "Открытые", "В работе", "Выполненные", "Отменённые", "Мой порядок"])
  await expect(page.getByRole("menuitemradio", { name: "Все", exact: true })).toBeChecked()
  await expect(page.getByRole("menu").getByText("Мои виды")).toBeVisible()
  await page.getByRole("menuitemradio", { name: "Открытые" }).click()
  await expect(button(page)).toHaveText("Открытые")
  await expect.poll(asked).toBe("status=open")
  await pick(page, "В работе")
  await expect.poll(asked).toBe("status=in_progress")

  // A saved view brings its order, however many times it is chosen.
  for (let i = 0; i < 2; i++) {
    await pick(page, "Мой порядок")
    await expect.poll(asked).toBe("number=ЗП")
    await expect.poll(() => requests.at(-1)?.orderBy).toBe("-number")
    await expect(page).toHaveURL(/dir=desc/)
  }

  await pick(page, "Все")
  await expect.poll(asked).toBe("")
  await expect(button(page)).toHaveText("Все")
})

test("conditions changed by hand are marked, and the view chosen again brings its own back", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
  const { asked } = await open(page, shipped)
  await pick(page, "Открытые")
  await expect.poll(asked).toBe("status=open")
  // Nobody changes a view of the configuration, an administrator either.
  await page.getByRole("button", { name: "Действия с видом" }).click()
  await expect(page.getByRole("menuitem")).toHaveText(["Сохранить как новый вид"])
  await page.keyboard.press("Escape")

  await page.getByRole("combobox").filter({ hasText: /^Открыт$/ }).click()
  await page.getByRole("option", { name: "Выполнен", exact: true }).click()
  await page.getByRole("button", { name: "Применить фильтры" }).click()
  await expect.poll(asked).toBe("status=completed")
  await expect(button(page)).toHaveAccessibleName("Вид списка: Открытые, изменён")
  await expect(button(page)).toHaveText("Открытые*")
  await pick(page, "Открытые (изменён)")
  await expect.poll(asked).toBe("status=open")
  await expect(button(page)).toHaveText("Открытые")
})

test("filters kept from the last visit are named by their view", async ({ page }) => {
  const { asked } = await open(page, shipped, "completed")
  expect(asked()).toBe("status=completed")
  await expect(button(page)).toHaveText("Выполненные")
})

test("the panel changes the view the toolbar shows and offers no second choice", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
  // The conditions are those of the last visit: the view was not chosen in this tab.
  await open(page, [shipped[0], { ...mine, isDefault: false, config: { filters: { status: { operator: "eq", value: "completed" } } } }], "completed")
  await expect(button(page)).toHaveText("Мой порядок")
  const actions = page.getByRole("button", { name: "Действия с видом" })
  await expect(actions).toBeVisible()
  await expect(page.getByText("Сохранённые виды")).toHaveCount(0)
  await expect(page.getByRole("combobox").filter({ hasText: /Без вида|Мой порядок/ })).toHaveCount(0)
  await actions.click()
  await expect(page.getByRole("menu").getByText("Мой порядок")).toBeVisible()
  await expect(page.getByRole("menuitem")).toHaveText(["Сохранить как новый вид", "Обновить текущий вид", "Переименовать", "Сделать по умолчанию", "Удалить"])
  await page.getByRole("menuitem", { name: "Удалить" }).click()
  const deleted = page.waitForRequest((request) => request.method() === "DELETE" && request.url().endsWith(`/me/list-views/${mine.id}`))
  await page.getByRole("alertdialog", { name: "Удалить вид «Мой порядок»?" }).getByRole("button", { name: "Удалить" }).click()
  await deleted
  await expect(button(page)).toHaveText("Свой отбор")
})

test("the default view is marked in the list", async ({ page }) => {
  await open(page, [shipped[0], { ...mine, isDefault: true }])
  await expect(button(page)).toHaveText("Мой порядок")
  await button(page).click()
  await expect(page.getByRole("menuitemradio", { name: "Мой порядок (по умолчанию)" })).toBeChecked()
})

test("a quick period follows the calendar, and so does the view saved on it", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
  await page.clock.setFixedTime(new Date("2026-12-25T12:00:00"))
  const { asked, writes } = await open(page, [...shipped])
  const choose = async (period: string) => {
    await page.getByRole("button", { name: period, exact: true }).click()
    await page.getByRole("button", { name: "Применить фильтры" }).click()
  }
  const thisWeek = { __period__: { operator: "eq", value: "current_week" } }
  await page.getByRole("button", { name: "Выбрать период" }).click()
  await choose("Эта неделя")
  await expect(page.getByRole("button", { name: "Эта неделя: 21.12 – 27.12" })).toBeVisible()
  await expect.poll(asked).toBe("date=2026-12-21,date=2026-12-27")
  await expect.poll(() => writes.at(-1)).toEqual(thisWeek)

  await page.getByRole("button", { name: "Действия с видом" }).click()
  await page.getByRole("menuitem", { name: "Сохранить как новый вид" }).click()
  await page.getByRole("dialog").getByRole("textbox").first().fill("Моя неделя")
  await page.getByRole("dialog").getByRole("button", { name: "Сохранить" }).click()
  await expect(button(page)).toHaveText("Моя неделя")

  // The next week the same view is of the new week.
  await page.clock.setFixedTime(new Date("2026-12-28T09:00:00"))
  await page.reload()
  await expect(button(page)).toHaveText("Моя неделя")
  await expect.poll(asked).toBe("date=2026-12-28,date=2027-01-03")
  await pick(page, "Все")
  await expect.poll(asked).toBe("")
  await pick(page, "Моя неделя")
  await expect.poll(asked).toBe("date=2026-12-28,date=2027-01-03")

  // Confirmed as it is, the period keeps its meaning.
  await page.getByRole("button", { name: "Эта неделя: 28.12 – 03.01" }).click()
  await expect(page.getByRole("button", { name: "Эта неделя", exact: true })).toHaveAttribute("aria-pressed", "true")
  await page.getByRole("button", { name: "Выбрать", exact: true }).click()
  await expect(page.getByRole("button", { name: "Эта неделя: 28.12 – 03.01" })).toBeVisible()

  // A date changed by hand makes it plain dates, which stay as they are.
  await page.getByRole("button", { name: "Эта неделя: 28.12 – 03.01" }).click()
  const last = page.locator("[data-radix-popper-content-wrapper] input").last()
  await last.fill("31.12.2026")
  await last.press("Enter")
  await expect(page.getByRole("button", { name: "Эта неделя", exact: true })).toHaveAttribute("aria-pressed", "false")
  await choose("Выбрать")
  await expect(page.getByRole("button", { name: "28.12.2026 – 31.12.2026" })).toBeVisible()
  await expect.poll(asked).toBe("date=2026-12-28,date=2026-12-31")
  await expect.poll(() => writes.at(-1)).toEqual({ __period__: { operator: "gte", value: { from: "2026-12-28", to: "2026-12-31" } } })
  await expect(button(page)).toHaveText("Моя неделя*")
})

test("conditions of no view are not called «Все»", async ({ page }) => {
  const { asked } = await open(page, shipped.slice(0, 2), "completed")
  await expect(button(page)).toHaveText("Свой отбор")
  await button(page).click()
  await expect(page.getByRole("menuitemradio", { checked: true })).toHaveCount(0)
  await page.getByRole("menuitemradio", { name: "Все", exact: true }).click()
  await expect.poll(asked).toBe("")
  await expect(button(page)).toHaveText("Все")
})

test("a list without views has no button", async ({ page }) => {
  await open(page, [])
  await expect(page.getByRole("link", { name: "Создать", exact: true })).toBeVisible()
  await expect(button(page)).toHaveCount(0)
})

for (const width of [780, 900, 1000, 1140, 1280]) {
  test(`the name of a view moves neither the list nor the search at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 700 })
    await open(page, [...shipped, { ...mine, name: "Заказы, которые ждут отгрузки со склада" }])
    const top = async () => (await page.locator("tr[data-row-id]").boundingBox())!.y
    const before = await top()
    for (const name of ["Выполненные", /Заказы, которые/]) {
      await pick(page, name)
      await expect(button(page)).toHaveText(name)
      await expect(page.getByPlaceholder(/^Поиск \(/)).toBeInViewport({ ratio: 1 })
      await expect(page.getByRole("button", { name: "Календарь", exact: true })).toBeVisible()
      const search = (await page.getByPlaceholder(/^Поиск \(/).boundingBox())!
      const more = (await page.getByRole("button", { name: "Еще" }).boundingBox())!
      const calendar = (await page.getByRole("button", { name: "Календарь", exact: true }).boundingBox())!
      // «Еще» is the last on the right, on the line of the search even when that is the second one.
      expect(Math.abs(more.y + more.height / 2 - search.y - search.height / 2)).toBeLessThan(2)
      expect(more.x).toBeGreaterThan(search.x + search.width)
      if (search.y < calendar.y + calendar.height) expect(search.x).toBeGreaterThan(calendar.x + calendar.width)
      else expect(search.width).toBeGreaterThan(300)
      expect(await top()).toBe(before)
    }
    await page.getByRole("checkbox", { name: "Выбрать строку" }).click()
    await expect(page.getByRole("button", { name: /Очистить выбор/ })).toBeVisible()
    expect(await top()).toBe(before)
  })
}

test.describe("on a phone", () => {
  test.use({ viewport: { width: 375, height: 760 } })

  test("the view stands in the row of the buttons", async ({ page }) => {
    const { asked } = await open(page, [...shipped, { ...mine, name: "Заказы, которые ждут отгрузки со склада" }])
    const filters = page.getByRole("button", { name: /^Фильтры/ })
    const row = async () => {
      const boxes = await Promise.all([page.getByRole("link", { name: "Создать", exact: true }), button(page), filters].map((l) => l.boundingBox()))
      expect(new Set(boxes.map((box) => box!.y)).size).toBe(1)
      expect(Math.max(...boxes.map((box) => box!.x + box!.width))).toBeLessThanOrEqual(375)
    }
    await row()
    await button(page).click()
    const item = page.getByRole("menuitemradio", { name: "Выполненные" })
    // Measured when the menu has grown to its size.
    await expect.poll(async () => (await item.boundingBox())!.height).toBeGreaterThanOrEqual(44)
    await item.click()
    await expect.poll(asked).toBe("status=completed")
    await row()
    // The longest of the ready names is read whole.
    expect(await button(page).locator("span").first().evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0)
    await pick(page, /Заказы, которые/)
    await expect.poll(asked).toBe("number=ЗП")
    await row()
    await filters.click()
    await expect(page.getByRole("dialog", { name: "Фильтры", exact: true })).toBeVisible()
  })
})
