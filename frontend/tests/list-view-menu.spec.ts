import { expect, test, type Locator, type Page } from "@playwright/test"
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
const view = (n: number, name: string, config: ListViewResponse["config"], extra: Partial<ListViewResponse> = {}): ListViewResponse => ({
  id: `30000000-0000-4000-8000-00000000000${n}`, entityType: "customer_order", name, authorId: ids.user, visibility: "personal", isDefault: false,
  sortOrder: n, config, version: 1, createdAt: day, updatedAt: day, ...extra,
})
const mine = view(1, "Мой порядок", { filters: { number: { operator: "contains", value: "ЗП" } }, sortColumn: "number", sortDir: "desc" })
const today = view(2, "За сегодня", { filters: { __period__: { operator: "eq", value: "today" } } })
const done = view(3, "Выполненные ЗП", { filters: { number: { operator: "contains", value: "ЗП" }, status: { operator: "eq", value: "completed" } } })
const order = {
  id: "20000000-0000-4000-8000-000000000001", version: 1, deletionMark: false, posted: true, postedVersion: 1, number: "ЗП-1", date: day,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", totalAmount: "0", status: "open",
}

async function open(page: Page, views: ListViewResponse[], stored: JsonObject = {}, user = admin) {
  await installSession(page, user)
  const requests: { filter: { field: string; operator: string; value: string }[]; orderBy: string | null }[] = []
  let saved = stored
  const writes: JsonObject[] = []
  await page.route("**/api/v1/**", (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/meta/entities") return json(route, [orderMeta])
    if (/^\/meta\/.+\/filters$/.test(path)) return json(route, [
      { key: "number", label: "Номер", fieldType: "string" }, { key: "status", label: "Статус", fieldType: "enum", enumValues: statuses },
    ])
    if (/^\/meta\/(customer_order|CustomerOrder)$/.test(path)) return json(route, orderMeta)
    if (path === "/me/preferences" && route.request().method() === "GET") return json(route, { ...commonAPIResponse(pathname, user), listFilters: { customer_order: saved } })
    if (path === "/me/preferences/list-filters/customer_order") {
      saved = jsonObjectSchema.parse(route.request().postDataJSON())
      writes.push(saved)
      return json(route, {})
    }
    if (path === "/me/list-views" && route.request().method() === "POST") {
      const { name, config } = route.request().postDataJSON()
      if (config.sortColumn === null) delete config.sortColumn // The server omits what is empty.
      views.push(view(9, name, config))
      return json(route, views.at(-1), 201)
    }
    if (path.startsWith("/me/list-views/") && route.request().method() === "PUT") {
      const i = views.findIndex(({ id }) => path.includes(id))
      if (path.endsWith("/default")) {
        // The former default gets a new version too.
        views.forEach((item, at) => { if (at === i || item.isDefault) views[at] = { ...item, isDefault: at === i, version: item.version + 1 } })
        return json(route, {})
      }
      const { name, config, isDefault, version } = route.request().postDataJSON()
      if (version !== views[i].version) return json(route, { error: "conflict" }, 409)
      if (config.sortColumn === null) delete config.sortColumn
      views[i] = { ...views[i], name, config, isDefault, version: version + 1 }
      return json(route, views[i])
    }
    if (path.startsWith("/me/list-views/") && route.request().method() === "DELETE") {
      views.splice(views.findIndex(({ id }) => path.endsWith(id)), 1)
      return json(route, {})
    }
    if (path.startsWith("/me/list-views/")) return json(route, views)
    if (path === "/document/customer-order") {
      requests.push({ filter: JSON.parse(searchParams.get("filter") ?? "[]"), orderBy: searchParams.get("orderBy") })
      return json(route, { items: [order], hasMore: false, hasPrev: false, totalCount: 1 })
    }
    if (path === "/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  await page.goto("/documents/customer-orders")
  await expect(page.locator("[data-row-id]").first()).toBeVisible()
  const asked = () => requests.at(-1)?.filter.map(({ field, value }) => `${field}=${value}`).join()
  return { requests, asked, writes }
}
const button = (page: Page) => page.getByRole("button", { name: /^Отбор:/ })
const unsaved = (page: Page) => page.getByRole("button", { name: "Сохранить изменения отбора" })
const saveNew = async (page: Page) => {
  await button(page).click()
  await page.getByRole("menuitem", { name: /^Сохранить (как новый )?отбор…$/ }).click()
}
const pick = async (page: Page, name: string | RegExp) => {
  await button(page).click()
  await page.getByRole("menuitemradio", { name, exact: typeof name === "string" }).click()
}
/** A command of the «…» beside a saved one. */
const edit = async (page: Page, name: string, command: string) => {
  await button(page).click()
  await page.getByRole("menuitem", { name: `Правка отбора «${name}»` }).click()
  await page.getByRole("menuitem", { name: command }).click()
}
const unfoldFilters = (page: Page) => page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
const setStatus = async (page: Page, from: string, to: string) => {
  await page.getByRole("combobox").filter({ hasText: new RegExp(`^${from}$`) }).click()
  await page.getByRole("option", { name: to, exact: true }).click()
  await page.getByRole("button", { name: "Применить фильтры" }).click()
}
const sorted = (asked: () => string | undefined) => () => asked()?.split(",").sort().join()

test("a saved one is chosen after the modes of the list, and «Без отбора» drops its conditions", async ({ page }) => {
  await unfoldFilters(page)
  const { asked, requests } = await open(page, [mine, done])
  await expect(button(page)).toHaveAccessibleName("Отбор: не выбран")
  await expect(button(page)).toHaveText("Отбор")
  const modes = await page.getByRole("group", { name: "Режим отображения" }).boundingBox()
  const at = await button(page).boundingBox()
  expect(at!.x - modes!.x - modes!.width).toBeGreaterThan(0)
  expect(at!.x - modes!.x - modes!.width).toBeLessThan(12)
  // One place for all of it: the filter panel has only the conditions.
  await expect(page.getByRole("button", { name: "Добавить фильтр" })).toBeVisible()
  await expect(page.getByRole("button", { name: /видом/ })).toHaveCount(0)

  await button(page).click()
  await expect(page.getByRole("menuitemradio")).toHaveText(["Без отбора", "Мой порядок", "Выполненные ЗП"])
  await expect(page.getByRole("menuitemradio", { name: "Без отбора" })).toBeChecked()
  await page.getByRole("menuitemradio", { name: "Выполненные ЗП" }).click()
  await expect(button(page)).toHaveText("Отбор: Выполненные ЗП")
  await expect.poll(sorted(asked)).toBe("number=ЗП,status=completed")
  await expect(unsaved(page)).toHaveCount(0)

  // It brings its order, however many times it is chosen.
  for (let i = 0; i < 2; i++) {
    await pick(page, "Мой порядок")
    await expect.poll(asked).toBe("number=ЗП")
    await expect.poll(() => requests.at(-1)?.orderBy).toBe("-number")
    await expect(page).toHaveURL(/dir=desc/)
  }

  await pick(page, "Без отбора")
  await expect.poll(asked).toBe("")
  await expect(button(page)).toHaveAccessibleName("Отбор: не выбран")
})

test("conditions changed over a saved one are put back or saved into it", async ({ page }) => {
  await unfoldFilters(page)
  const views = [done]
  const { asked } = await open(page, views)
  await pick(page, "Выполненные ЗП")
  await setStatus(page, "Выполнен", "Открыт")
  await expect.poll(sorted(asked)).toBe("number=ЗП,status=open")
  await page.locator("tr[data-row-id]").getByText("ЗП-1").click()
  await expect(button(page)).toHaveAccessibleName("Отбор: Выполненные ЗП, изменён")
  await unsaved(page).click()
  await expect(page.getByRole("menuitem")).toHaveText(["Обновить «Выполненные ЗП»", "Сохранить как новый отбор…", "Вернуть как было"])
  await page.getByRole("menuitem", { name: "Вернуть как было" }).click()
  await expect.poll(sorted(asked)).toBe("number=ЗП,status=completed")
  await expect(unsaved(page)).toHaveCount(0)
  // The button that was pressed is gone, and the focus is on the row all the same.
  await expect(page.locator("tr[data-row-id]")).toBeFocused()

  await setStatus(page, "Выполнен", "Открыт")
  await unsaved(page).click()
  await page.getByRole("menuitem", { name: "Обновить «Выполненные ЗП»" }).click()
  await expect(unsaved(page)).toHaveCount(0)
  await expect(page.getByText("Отбор «Выполненные ЗП» обновлён")).toBeVisible()
  expect(jsonObjectSchema.parse(views[0].config.filters)).toMatchObject({ status: { operator: "eq", value: "open" } })
})

test("the first one is saved from the button that was there before it", async ({ page }) => {
  await unfoldFilters(page)
  const views: ListViewResponse[] = []
  await open(page, views)
  await expect(button(page)).toHaveText("Отбор")
  const buttons = page.locator("[data-list-page] > div").first().getByRole("button")
  const before = await buttons.count()
  await button(page).click()
  await expect(page.getByRole("menu")).toContainText("Сохранённых отборов пока нет.")
  await expect(page.getByRole("menuitemradio")).toHaveCount(0)
  await page.keyboard.press("Escape")
  await page.getByRole("button", { name: "Выбрать период" }).click()
  await page.getByRole("button", { name: "Сегодня", exact: true }).click()
  await page.getByRole("button", { name: "Применить фильтры" }).click()
  await expect(page.getByRole("button", { name: "Сегодня: ", exact: false })).toBeVisible()
  // The conditions bring no button of their own.
  await expect(button(page)).toHaveText("Отбор")
  expect(await buttons.count()).toBe(before)
  await saveNew(page)
  const dialog = page.getByRole("dialog", { name: "Сохранить отбор" })
  await expect(dialog.getByRole("textbox", { name: "Наименование" })).toBeFocused()
  await page.keyboard.type("За сегодня")
  await page.keyboard.press("Enter")
  await expect(dialog).toHaveCount(0)
  await expect(button(page)).toHaveText("Отбор: За сегодня")
  await expect(unsaved(page)).toHaveCount(0)
  expect(views[0].config.filters).toEqual({ __period__: { operator: "eq", value: "today" } })
  // Dropped in the panel, the conditions leave nothing of it chosen.
  await page.getByRole("button", { name: "Сбросить все" }).click()
  await expect(button(page)).toHaveAccessibleName("Отбор: не выбран")
  await expect(unsaved(page)).toHaveCount(0)
})

test("a saved one is renamed, opened by default and deleted from the same menu", async ({ page }) => {
  const views = [mine, { ...today, isDefault: true }, { ...done, authorId: ids.merchant, visibility: "shared" }]
  await open(page, views, { number: { operator: "contains", value: "ЗП" } })
  await expect(button(page)).toHaveText("Отбор: За сегодня")
  await edit(page, "Мой порядок", "Переименовать…")
  const dialog = page.getByRole("dialog", { name: "Переименовать отбор" })
  await expect(dialog.getByRole("textbox", { name: "Наименование" })).toHaveValue("Мой порядок")
  await dialog.getByRole("textbox").fill("По номеру")
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog).toHaveCount(0)

  await edit(page, "По номеру", "Открывать по умолчанию")
  await button(page).click()
  await expect(page.getByRole("menuitemradio")).toHaveText(["Без отбора", "По номеру (по умолчанию)", "За сегодня", "Выполненные ЗП (общий)"])
  await page.keyboard.press("Escape")
  // The versions the change gave to both are known: no conflict after it.
  await edit(page, "За сегодня", "Переименовать…")
  await page.getByRole("dialog").getByRole("textbox").fill("Сегодня")
  await page.keyboard.press("Enter")
  await expect(page.getByText("Отбор переименован: «Сегодня»")).toBeVisible()
  await edit(page, "По номеру", "Не открывать по умолчанию")
  await expect.poll(() => views.some(({ isDefault }) => isDefault)).toBe(false)

  await edit(page, "По номеру", "Удалить…")
  await page.getByRole("alertdialog", { name: "Удалить отбор «По номеру»?" }).getByRole("button", { name: "Удалить" }).click()
  await button(page).click()
  await expect(page.getByRole("menuitemradio")).toHaveText(["Без отбора", "Сегодня", "Выполненные ЗП (общий)"])
})

test("another's shared one is chosen but not edited", async ({ page }) => {
  await unfoldFilters(page)
  await open(page, [{ ...done, authorId: ids.merchant, visibility: "shared" }], {}, erpUser)
  await button(page).click()
  await expect(page.getByRole("menuitem")).toHaveText(["Сохранить как новый отбор…"])
  await page.getByRole("menuitemradio", { name: "Выполненные ЗП (общий)" }).click()
  await setStatus(page, "Выполнен", "Открыт")
  await unsaved(page).click()
  await expect(page.getByRole("menuitem")).toHaveText(["Сохранить как новый отбор…", "Вернуть как было"])
})

test("filters kept from the last visit are named by the saved one", async ({ page }) => {
  const { asked } = await open(page, [mine, done], { status: { operator: "eq", value: "completed" }, number: { operator: "contains", value: "ЗП" } })
  expect(sorted(asked)()).toBe("number=ЗП,status=completed")
  await expect(button(page)).toHaveText("Отбор: Выполненные ЗП")
})

test("the menu is worked from the keyboard", async ({ page }) => {
  await open(page, [mine, today])
  await button(page).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("menuitemradio", { name: "Без отбора" })).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(page.getByRole("menuitemradio", { name: "Мой порядок" })).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(page.getByRole("menuitem", { name: "Правка отбора «Мой порядок»" })).toBeFocused()
  await page.keyboard.press("ArrowRight")
  await expect(page.getByRole("menuitem", { name: "Переименовать…" })).toBeFocused()
  await page.keyboard.press("ArrowLeft")
  await expect(page.getByRole("menuitem", { name: "Правка отбора «Мой порядок»" })).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(page.getByRole("menuitemradio", { name: "За сегодня" })).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(button(page)).toHaveText("Отбор: За сегодня")
})

test("a quick period follows the calendar, and so does what is saved on it", async ({ page }) => {
  await unfoldFilters(page)
  await page.clock.setFixedTime(new Date("2026-12-25T12:00:00"))
  const { asked, writes } = await open(page, [])
  const setPeriod = async (period: string) => {
    await page.getByRole("button", { name: period, exact: true }).click()
    await page.getByRole("button", { name: "Применить фильтры" }).click()
  }
  const thisWeek = { __period__: { operator: "eq", value: "current_week" } }
  await page.getByRole("button", { name: "Выбрать период" }).click()
  await setPeriod("Эта неделя")
  await expect(page.getByRole("button", { name: "Эта неделя: 21.12 – 27.12" })).toBeVisible()
  await expect.poll(asked).toBe("date=2026-12-21,date=2026-12-27")
  await expect.poll(() => writes.at(-1)).toEqual(thisWeek)

  await saveNew(page)
  await page.getByRole("dialog").getByRole("textbox").first().fill("Моя неделя")
  await page.getByRole("dialog").getByRole("button", { name: "Сохранить" }).click()
  await expect(button(page)).toHaveText("Отбор: Моя неделя")

  // The next week the same view is of the new week.
  await page.clock.setFixedTime(new Date("2026-12-28T09:00:00"))
  await page.reload()
  await expect(button(page)).toHaveText("Отбор: Моя неделя")
  await expect.poll(asked).toBe("date=2026-12-28,date=2027-01-03")
  await pick(page, "Без отбора")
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
  await setPeriod("Выбрать")
  await expect(page.getByRole("button", { name: "28.12.2026 – 31.12.2026" })).toBeVisible()
  await expect.poll(asked).toBe("date=2026-12-28,date=2026-12-31")
  await expect.poll(() => writes.at(-1)).toEqual({ __period__: { operator: "gte", value: { from: "2026-12-28", to: "2026-12-31" } } })
  await expect(unsaved(page)).toBeVisible()
})

for (const width of [780, 900, 1000, 1140, 1280]) {
  test(`the name of a view moves neither the list nor the search at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 700 })
    await open(page, [today, { ...mine, name: "Заказы, которые ждут отгрузки со склада" }])
    await expect(button(page)).toBeVisible()
    const top = async () => (await page.locator("tr[data-row-id]").boundingBox())!.y
    const before = await top()
    for (const name of ["За сегодня", /Заказы, которые/, "changed"]) {
      if (name === "changed") {
        // The offer to save is the widest the buttons get.
        await page.locator("tr[data-row-id]").getByText("open", { exact: true }).click({ button: "right" })
        await page.getByRole("menuitem", { name: /^Отобрать: Статус/ }).click()
        await expect(unsaved(page)).toBeInViewport({ ratio: 1 })
        await page.getByRole("button", { name: "Свернуть панель" }).click()
      } else await pick(page, name)
      if (name !== "changed") await expect(button(page)).toHaveText(typeof name === "string" ? `Отбор: ${name}` : name)
      await expect(page.getByPlaceholder(/^Поиск \(/)).toBeInViewport({ ratio: 1 })
      await expect(page.getByRole("button", { name: "Календарь", exact: true })).toBeVisible()
      const search = (await page.getByPlaceholder(/^Поиск \(/).boundingBox())!
      const more = (await page.getByRole("button", { name: "Еще" }).boundingBox())!
      const calendar = (await page.getByRole("button", { name: "Календарь", exact: true }).boundingBox())!
      // «Еще» is the last on the right, on the line of the search even when that is the second one.
      expect(Math.abs(more.y + more.height / 2 - search.y - search.height / 2)).toBeLessThan(2)
      expect(more.x).toBeGreaterThan(search.x + search.width)
      const last = (await (name === "changed" ? unsaved(page) : button(page)).boundingBox())!
      if (search.y < calendar.y + calendar.height) expect(search.x).toBeGreaterThan(last.x + last.width)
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

  test("before the first saved one the filters keep their name in the same row", async ({ page }) => {
    await open(page, [], { number: { operator: "contains", value: "ЗП" } })
    const row = [page.getByRole("link", { name: "Создать", exact: true }), page.getByRole("button", { name: /^Фильтры/ }), button(page)]
    await expect(row[1]).toContainText("Фильтры")
    const boxes = await Promise.all(row.map((l) => l.boundingBox()))
    expect(new Set(boxes.map((box) => box!.y)).size).toBe(1)
  })

  test("the saved one and the offer to save stand in the row of the buttons", async ({ page }) => {
    const { asked } = await open(page, [today, { ...mine, name: "Заказы, которые ждут отгрузки со склада" }])
    const filters = page.getByRole("button", { name: /^Фильтры/ })
    const row = async (...more: Locator[]) => {
      const boxes = await Promise.all([page.getByRole("link", { name: "Создать", exact: true }), button(page), filters, ...more].map((l) => l.boundingBox()))
      expect(new Set(boxes.map((box) => box!.y)).size).toBe(1)
      expect(Math.max(...boxes.map((box) => box!.x + box!.width))).toBeLessThanOrEqual(375)
    }
    await row()
    await button(page).click()
    const item = page.getByRole("menuitemradio", { name: "За сегодня" })
    // Measured when the menu has grown to its size.
    await expect.poll(async () => (await item.boundingBox())!.height).toBeGreaterThanOrEqual(44)
    await item.click()
    await expect(button(page)).toHaveAccessibleName("Отбор: За сегодня")
    await row()
    // A short name is read whole.
    expect(await button(page).locator("span").first().evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0)
    await pick(page, /Заказы, которые/)
    await expect.poll(asked).toBe("number=ЗП")
    await row()
    await filters.click()
    const sheet = page.getByRole("dialog", { name: "Фильтры", exact: true })
    await sheet.locator('input[value="ЗП"]').fill("ЗП-7")
    await sheet.getByRole("button", { name: /^(Применить|Показать)/ }).click()
    await expect.poll(asked).toBe("number=ЗП-7")
    await expect(sheet).toHaveCount(0)
    await row(unsaved(page))
  })
})
