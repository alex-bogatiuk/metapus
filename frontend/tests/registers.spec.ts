import { expect, test, type Page } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type { ChangeRegisterRecordRequest } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const order = "20000000-0000-4000-8000-000000000002"
const register = (key: string, label: string, registerKind: string) => ({
  key, name: key, type: "register", registerKind, presentation: { singular: label, plural: label }, readPermission: `register:${key}:read`,
})
const stock = register("stock", "Запасы", "accumulation")
const rates = register("rates", "Ставки", "information")
const hidden = register("costs", "Себестоимость", "accumulation")
const document = {
  key: "order", name: "Order", type: "document", routePrefix: "order",
  presentation: { singular: "Заказ", plural: "Заказы" }, readPermission: "document:order:read",
}
const stockFields = [
  { name: "period", label: "Период", type: "datetime" },
  { name: "recorder", label: "Регистратор", type: "typed_ref", allowedRefTypes: ["Order"] },
  { name: "quantity", label: "Количество", type: "number" },
]
const rateFields = [
  { name: "period", label: "Период", type: "date", required: true },
  { name: "name", label: "Название", type: "string", required: true },
  { name: "note", label: "Заметка", type: "string" },
]
const rate = { id: "k1", period: "2026-10-12", name: "Базовая", note: "старая" }
const total = 230
const movement = (n: number) => ({
  id: `m${n}`, period: "2026-10-12T09:30:00Z", quantity: n,
  recorder: { refType: "Order", refId: order }, recorderDisplay: { id: order, name: `Заказ №${n}` },
})

async function setup(page: Page, permissions: string[], conflict = false) {
  await installSession(page)
  const calls = { pages: [] as string[], changes: [] as ChangeRegisterRecordRequest[] }
  let stored: JsonObject[] = [rate]
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: permissions })
    if (path === "/meta/entities") return json(route, [stock, rates, hidden, document])
    if (path === "/meta/stock") return json(route, { ...stock, fields: stockFields })
    if (path === "/meta/rates") return json(route, { ...rates, editable: true, fields: rateFields })
    if (path === "/meta/stock/filters" || path === "/meta/rates/filters") return json(route, [])
    if (path === "/registers/stock/records/count") return json(route, { totalCount: total })
    if (path === "/registers/stock/records") {
      const after = searchParams.get("after")
      calls.pages.push(after ?? "")
      const from = after ? Number(after.slice(1)) + 1 : 1
      const to = Math.min(from + 99, total)
      return json(route, {
        items: Array.from({ length: to - from + 1 }, (_, i) => movement(from + i)),
        hasMore: to < total, hasPrev: from > 1, nextCursor: `m${to}`, prevCursor: `m${from}`, totalCount: null,
      })
    }
    if (path === "/registers/rates/records/count") return json(route, { totalCount: stored.length })
    if (path === "/registers/rates/records") return json(route, { items: stored, hasMore: false, hasPrev: false, totalCount: null })
    if (path === "/registers/rates/records/changes") {
      const change = request.postDataJSON() as ChangeRegisterRecordRequest
      calls.changes.push(change)
      if (conflict) return json(route, { code: "CONCURRENT_MODIFICATION", message: "Запись уже изменена или удалена." }, 409)
      stored = change.record ? [{ ...(change.record as JsonObject), id: "k2" }] : []
      return route.fulfill({ status: 204 })
    }
    return json(route, commonAPIResponse(pathname, erpUser) ?? { items: [] })
  })
  return calls
}

const main = (page: Page) => page.locator("#main-content")

test("the menu leads to the registers the person may read, by kind", async ({ page }) => {
  await setup(page, ["register:stock:read", "register:rates:read"])
  await page.goto("/")
  await page.getByRole("button", { name: "Администрирование", exact: true }).click()
  await page.getByRole("dialog", { name: "Администрирование" }).getByRole("link", { name: "Регистры" }).click()
  await expect(page).toHaveURL("/registers")
  await expect(main(page).getByRole("heading", { level: 2 })).toHaveText(["Регистры накопления", "Регистры сведений"])
  await expect(main(page).getByRole("link")).toHaveText(["Запасы", "Ставки"])
  await main(page).getByRole("searchbox", { name: "Поиск регистров" }).fill("став")
  await expect(main(page).getByRole("link")).toHaveText(["Ставки"])
})

test("without a readable register there is no menu item, and a register is refused by its address", async ({ page }) => {
  await setup(page, ["event_log:read"])
  await page.goto("/")
  await page.getByRole("button", { name: "Администрирование", exact: true }).click()
  const panel = page.getByRole("dialog", { name: "Администрирование" })
  await expect(panel.getByRole("link", { name: "Журнал событий" })).toBeVisible()
  await expect(panel.getByRole("link", { name: "Регистры" })).toHaveCount(0)
  await page.goto("/registers/costs")
  await expect(main(page).getByRole("alert")).toContainText("Нет права на чтение регистра «Себестоимость»")
})

test("movements are read page after page while scrolling and open their document", async ({ page }) => {
  const calls = await setup(page, ["register:stock:read", "document:order:read"])
  await page.goto("/registers/stock")
  const table = main(page).getByRole("table")
  await expect(table.getByText("Заказ №1", { exact: true })).toBeVisible()
  await expect(main(page).getByRole("button", { name: "Создать" })).toHaveCount(0)
  expect(calls.pages).toEqual([""])
  await expect.poll(async () => {
    await table.hover()
    await page.mouse.wheel(0, 3000)
    return calls.pages
  }).toEqual(["", "m100", "m200"])
  await page.mouse.wheel(0, 30000)
  await expect(table.getByText("Заказ №230", { exact: true })).toBeInViewport()
  await table.getByText("Заказ №230", { exact: true }).dblclick({ delay: 50 })
  await expect(page).toHaveURL(`/documents/orders/${order}`)
})

test("a record of a register open to editing is changed by hand", async ({ page }) => {
  const calls = await setup(page, ["register:rates:read", "register:rates:update"])
  await page.goto("/registers/rates")
  await main(page).getByText("старая").dblclick({ delay: 50 })
  const dialog = page.getByRole("dialog", { name: "Изменение записи" })
  await dialog.getByLabel("Заметка").fill("новая")
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog).toHaveCount(0)
  await expect(main(page).getByText("новая")).toBeVisible()
  const { id: _id, ...original } = rate
  expect(calls.changes).toEqual([{ original, record: { ...original, note: "новая" } }])

  await main(page).getByText("новая").click({ button: "right" })
  await page.getByRole("menuitem", { name: "Удалить…" }).click()
  await page.getByRole("alertdialog").getByRole("button", { name: "Удалить" }).click()
  await expect(main(page).getByText("новая")).toHaveCount(0)
  expect(calls.changes[1]).toEqual({ original: { ...original, note: "новая" } })
})

test("without a search «Еще» stands at the right end of the line of the buttons", async ({ page }) => {
  await setup(page, ["register:rates:read", "register:rates:update"])
  await page.goto("/registers/rates")
  const toolbar = main(page).locator("[data-list-page] [data-material=workspace]").first()
  const more = toolbar.getByRole("button", { name: "Еще", exact: true })
  for (const width of [1280, 900, 375]) {
    await page.setViewportSize({ width, height: 700 })
    await expect.poll(async () => {
      const [create, menu, bar] = await Promise.all([toolbar.getByRole("button", { name: "Создать", exact: true }), more, toolbar].map((l) => l.boundingBox()))
      return !!create && !!menu && !!bar && Math.abs(create.y + create.height / 2 - menu.y - menu.height / 2) < 2
        && Math.round(bar.x + bar.width - menu.x - menu.width) === 16
    }, { message: `width ${width}` }).toBe(true)
  }
})

test("a new record names what is not filled, a refused one stays in the form", async ({ page }) => {
  const calls = await setup(page, ["register:rates:read", "register:rates:update"], true)
  await page.goto("/registers/rates")
  await main(page).getByRole("button", { name: "Создать" }).click()
  const dialog = page.getByRole("dialog", { name: "Новая запись" })
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog.getByRole("alert")).toHaveText("Заполните: Период, Название")
  expect(calls.changes).toEqual([])
  await page.keyboard.press("Escape")

  await main(page).getByText("старая").dblclick({ delay: 50 })
  const edit = page.getByRole("dialog", { name: "Изменение записи" })
  await edit.getByLabel("Заметка").fill("моя правка")
  await edit.getByRole("button", { name: "Сохранить" }).click()
  await expect(edit.getByRole("alert")).toContainText("Запись уже изменена или удалена.")
  await expect(edit.getByLabel("Заметка")).toHaveValue("моя правка")
})

test("without the right to change it a record is only shown", async ({ page }) => {
  await setup(page, ["register:rates:read"])
  await page.goto("/registers/rates")
  await main(page).getByText("старая").dblclick({ delay: 50 })
  const dialog = page.getByRole("dialog", { name: "Запись регистра" })
  await expect(dialog.getByRole("definition")).toHaveText(["12.10.2026", "Базовая", "старая"])
  await expect(dialog.getByRole("textbox")).toHaveCount(0)
  await expect(main(page).getByRole("button", { name: "Создать", includeHidden: true })).toHaveCount(0)
})
