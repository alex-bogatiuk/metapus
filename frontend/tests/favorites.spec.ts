import { expect, test, type Page } from "@playwright/test"
import type { CounterpartyResponse, ProcessingMetadataResponse, ProcessingSummary } from "../types/generated/http-contracts"
import type { FavoriteItem } from "../types/user-prefs"
import { commonAPIResponse, counterpartyMeta, erpUser, ids, installSession, json, press } from "./helpers"

const list = "/catalogs/counterparties"
const card = `${list}/${ids.token}`
const record: CounterpartyResponse = {
  id: ids.token, code: "CP", name: "Ромашка", type: "customer", legalForm: "company", fullName: null, inn: null,
  isFolder: false, deletionMark: false, version: 1,
}
const processing: ProcessingSummary = {
  key: "reprice", label: "Пересчёт цен", subsystem: "Продажи", url: "/processings/reprice",
  permission: "processing:reprice:run", description: "",
}
const processingMeta: ProcessingMetadataResponse = { ...processing, type: "processing", fields: [], tableParts: [], commands: [] }

async function setup(page: Page, options: { favorites?: object[]; failPreferences?: boolean } = {}) {
  await installSession(page, { ...erpUser, isAdmin: true })
  let favorites = options.favorites ?? []
  const saved: FavoriteItem[][] = []
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/me/preferences/favorites") {
      favorites = request.postDataJSON() as FavoriteItem[]
      saved.push(favorites as FavoriteItem[])
      return route.fulfill({ status: 204 })
    }
    if (pathname === "/api/v1/me/preferences") {
      if (options.failPreferences) return json(route, { code: "INTERNAL_ERROR", message: "Сбой" }, 500)
      return json(route, { userId: erpUser.id, interface: {}, listFilters: {}, listColumns: {}, dashboardLayout: null, favorites, updatedAt: "2026-12-24T00:00:00Z" })
    }
    if (pathname === "/api/v1/meta/entities") return json(route, [counterpartyMeta])
    if (pathname === "/api/v1/meta/counterparty/filters") return json(route, [])
    if (pathname.startsWith("/api/v1/meta/")) return json(route, counterpartyMeta)
    if (pathname === "/api/v1/processings") return json(route, [processing])
    if (pathname === "/api/v1/processings/reprice") return json(route, processingMeta)
    if (pathname === `/api/v1/catalog/counterparties/${ids.token}`) return json(route, record)
    if (pathname === "/api/v1/catalog/counterparties") return json(route, { items: [], totalCount: 0, hasMore: false, hasPrev: false })
    const body = commonAPIResponse(pathname, { ...erpUser, isAdmin: true })
    return body === undefined ? json(route, { code: "NOT_FOUND", message: "not found" }, 404) : json(route, body)
  })
  return { saved }
}

const tab = (page: Page, url: string) => page.locator(`[data-tab-id="${url}"]`)
const mark = (page: Page, url: string) => tab(page, url).locator("[data-favorite-mark]")
const add = (page: Page) => page.getByRole("menuitem", { name: "Добавить в избранное" })
const remove = (page: Page) => page.getByRole("menuitem", { name: "Убрать из избранного" })
const bookmarks = (count: number) => Array.from({ length: count }, (_, i) => ({
  url: `/reports/report-${i + 1}`, title: `Отчёт номер ${i + 1}`, addedAt: "2026-12-01T00:00:00Z",
}))

test("a list, a processing and a record are bookmarked by address and open from the palette", async ({ page }) => {
  const { saved } = await setup(page)

  await page.goto(`${list}?sort=name`)
  await tab(page, list).click({ button: "right" })
  await add(page).click()
  await expect(mark(page, list)).toBeVisible()
  await expect(tab(page, list)).toHaveAccessibleName("Вкладка: Контрагенты, в избранном")
  expect(saved.at(-1)).toEqual([{ url: list, title: "Контрагенты", addedAt: expect.any(String) }])

  // The list's bookmark is not the record's.
  await page.goto(card)
  await expect(tab(page, card)).toContainText("Ромашка (Контрагент)")
  await expect(mark(page, card)).toHaveCount(0)
  await tab(page, card).click({ button: "right" })
  await add(page).click()
  await expect.poll(() => saved.at(-1)?.map((f) => [f.url, f.title])).toEqual([[card, "Ромашка (Контрагент)"], [list, "Контрагенты"]])

  // The menu bookmarks the tab it was opened on, not the active one.
  await page.goto(processing.url)
  await expect(tab(page, processing.url)).toContainText("Пересчёт цен (Обработка)")
  await tab(page, card).click({ button: "right" })
  await remove(page).click()
  await expect(mark(page, card)).toHaveCount(0)
  expect(saved.at(-1)?.map((f) => f.url)).toEqual([list])
  await expect(page).toHaveURL(processing.url)

  await page.reload()
  await expect(mark(page, list)).toBeVisible()
  await tab(page, list).hover()
  await expect(page.getByRole("tooltip")).toHaveText("КонтрагентыВ избранном")
  await page.locator("#command-palette-trigger").click()
  await page.getByRole("option", { name: "Контрагенты" }).first().click()
  await expect(page).toHaveURL(new RegExp(`${list}$`))
})

test("a double click on the open tab adds and removes its bookmark", async ({ page }) => {
  const { saved } = await setup(page)
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")
  await tab(page, list).click()
  await expect(mark(page, list)).toHaveCount(0)

  await tab(page, list).dblclick({ delay: 50 })
  await expect(page.getByText("Добавлено в избранное")).toBeVisible()
  await expect(mark(page, list)).toBeVisible()
  await tab(page, list).dblclick({ delay: 50 })
  await expect(page.getByText("Убрано из избранного")).toBeVisible()
  await expect(mark(page, list)).toHaveCount(0)
  expect(saved.map((items) => items.map((f) => f.url))).toEqual([[list], []])
})

test("a double click changes no bookmark on a background tab, the home page or after a click elsewhere", async ({ page }) => {
  const { saved } = await setup(page)
  await page.goto("/settings")
  await expect(tab(page, "/settings")).toHaveAttribute("aria-current", "page")
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")

  await press(page, tab(page, list), 1)
  await press(page, page.getByPlaceholder(/Поиск/).first(), 1)
  await press(page, tab(page, list), 2)

  await tab(page, "/settings").dblclick({ delay: 50 })
  await expect(tab(page, "/settings")).toHaveAttribute("aria-current", "page")
  await tab(page, "/").click()
  await expect(tab(page, "/")).toHaveAttribute("aria-current", "page")
  await page.waitForTimeout(600)
  await tab(page, "/").dblclick({ delay: 50 })
  await page.waitForTimeout(300)
  await expect(page.locator("[data-favorite-mark]")).toHaveCount(0)
  expect(saved).toEqual([])
})

test("the palette bookmarks the open page, never as its first row", async ({ page }) => {
  const { saved } = await setup(page)
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")
  await page.locator("#command-palette-trigger").click()
  const command = page.getByRole("option", { name: "Добавить «Контрагенты» в избранное" })
  await expect(command).toHaveCount(1)
  await expect(page.locator("[cmdk-item][data-selected=true]")).not.toContainText("избранное")

  // A search for a page does not bring the command up.
  await page.keyboard.type("контрагенты")
  await expect(page.getByRole("option").first()).toBeVisible()
  await expect(command).toHaveCount(0)
  await page.getByRole("combobox").fill("избранное")
  await command.click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(mark(page, list)).toBeVisible()
  expect(saved.at(-1)?.map((f) => f.url)).toEqual([list])

  await page.locator("#command-palette-trigger").click()
  await expect(page.locator("[cmdk-item][data-selected=true]")).toHaveText("Контрагенты")
  await page.getByRole("option", { name: "Убрать «Контрагенты» из избранного" }).click()
  await expect(mark(page, list)).toHaveCount(0)
  expect(saved.at(-1)).toEqual([])
})

test("the palette shows seven bookmarks and finds the others by title", async ({ page }) => {
  await setup(page, { favorites: bookmarks(10) })
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")
  await page.locator("#command-palette-trigger").click()
  await expect(page.getByRole("option", { name: "Отчёт номер" })).toHaveCount(7)
  await page.keyboard.type("номер 10")
  await expect(page.getByRole("option", { name: "Отчёт номер" })).toHaveText(["Отчёт номер 10"])
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/reports\/report-10$/)
})

test("opening a bookmarked page renews its title", async ({ page }) => {
  const { saved } = await setup(page, { favorites: [{ url: card, title: "Старое имя", addedAt: "2026-12-01T00:00:00Z" }] })
  await page.goto(card)
  await expect.poll(() => saved.at(-1)?.[0].title).toBe("Ромашка (Контрагент)")
  // The title guessed from the address before the record loaded was never saved.
  expect(saved).toHaveLength(1)
})

test("a name typed but not saved does not rename the bookmark", async ({ page }) => {
  const { saved } = await setup(page, { favorites: [{ url: card, title: "Ромашка (Контрагент)", addedAt: "2026-12-01T00:00:00Z" }] })
  await page.goto(card)
  await expect(tab(page, card)).toContainText("Ромашка (Контрагент)")
  await page.locator("#main-content").getByRole("textbox").and(page.locator('[value="Ромашка"]')).pressSequentially("Новая ")
  await expect(tab(page, card)).toHaveAttribute("data-dirty", "true")
  await expect(tab(page, card)).toContainText("Новая Ромашка")
  await page.waitForTimeout(300)
  expect(saved).toEqual([])
})

test("the home page and an unsaved record have no bookmark", async ({ page }) => {
  await setup(page)
  await page.goto("/settings")
  await tab(page, "/settings").click({ button: "right" })
  await expect(add(page)).toBeEnabled()
  await page.keyboard.press("Escape")
  await tab(page, "/").click({ button: "right" })
  await expect(add(page)).toBeDisabled()
  await page.goto(`${list}/new`)
  await tab(page, `${list}/new`).click({ button: "right" })
  await expect(add(page)).toBeDisabled()
  await page.keyboard.press("Escape")
  await page.locator("#command-palette-trigger").click()
  await expect(page.getByRole("option").first()).toBeVisible()
  await expect(page.getByRole("option", { name: /избранное/ })).toHaveCount(0)
})

test("nothing is saved over bookmarks that failed to load", async ({ page }) => {
  await setup(page, { failPreferences: true })
  const failed = page.waitForResponse((r) => r.url().endsWith("/me/preferences") && r.status() === 500)
  await page.goto(list)
  await failed
  await tab(page, list).click({ button: "right" })
  await expect(add(page)).toBeDisabled()
})
