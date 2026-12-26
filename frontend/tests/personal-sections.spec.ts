import { expect, test, type Page } from "@playwright/test"
import type { CounterpartyResponse } from "../types/generated/http-contracts"
import type { FavoriteItem } from "../types/user-prefs"
import { commonAPIResponse, counterpartyMeta, erpUser, ids, installSession, json } from "./helpers"

// «Недавнее» and «Избранное» at the bottom of the menu open in the panel of the sections.
const list = "/catalogs/counterparties"
const card = `${list}/${ids.token}`
const record: CounterpartyResponse = {
  id: ids.token, code: "CP", name: "Ромашка", type: "customer", legalForm: "company", fullName: null, inn: null,
  isFolder: false, deletionMark: false, version: 1,
}
const bookmark = (url: string, title: string, day: number, pinned?: boolean): FavoriteItem => ({
  url, title, addedAt: `2026-12-0${day}T00:00:00Z`, ...(pinned && { pinned }),
})
const three = [bookmark("/settings", "Настройки", 3), bookmark(list, "Контрагенты", 2), bookmark("/admin/event-log", "Журнал событий", 1)]

async function setup(page: Page, options: { favorites?: FavoriteItem[]; pinnedPanel?: boolean; admin?: boolean; failSave?: boolean; failPreferences?: boolean } = {}) {
  const user = { ...erpUser, isAdmin: options.admin ?? true }
  await installSession(page, user)
  const state = { favorites: options.favorites ?? [], failSave: options.failSave ?? false }
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/me/preferences/favorites") {
      if (state.failSave) return json(route, { code: "INTERNAL_ERROR", message: "Сбой" }, 500)
      state.favorites = request.postDataJSON() as FavoriteItem[]
      return route.fulfill({ status: 204 })
    }
    if (pathname === "/api/v1/me/preferences") {
      if (options.failPreferences) return json(route, { code: "INTERNAL_ERROR", message: "Сбой" }, 500)
      return json(route, {
        userId: user.id, interface: { sectionPanelPinned: options.pinnedPanel ?? false }, listFilters: {}, listColumns: {},
        dashboardLayout: null, favorites: state.favorites, updatedAt: "2026-12-26T00:00:00Z",
      })
    }
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: [] })
    if (pathname === "/api/v1/meta/entities") return json(route, [{ ...counterpartyMeta, readPermission: "catalog:counterparty:read" }])
    if (pathname === "/api/v1/meta/counterparty/filters" || pathname === "/api/v1/processings") return json(route, [])
    if (pathname.startsWith("/api/v1/meta/")) return json(route, counterpartyMeta)
    if (pathname === `/api/v1/catalog/counterparties/${ids.token}`) return json(route, record)
    if (pathname === "/api/v1/catalog/counterparties") return json(route, { items: [record], totalCount: 1, hasMore: false, hasPrev: false })
    const body = commonAPIResponse(pathname, user)
    return body === undefined ? json(route, { code: "NOT_FOUND", message: "not found" }, 404) : json(route, body)
  })
  return state
}

const menu = (page: Page, name: string) => page.locator('[data-sidebar="menu-button"]').filter({ hasText: new RegExp(`^${name}$`) })
const over = (page: Page, name: string) => page.getByRole("dialog", { name, exact: true })
const beside = (page: Page, name: string) => page.getByRole("navigation", { name, exact: true })
const tab = (page: Page, url: string) => page.locator(`[data-tab-id="${url}"]`)
const actions = (page: Page, title: string) => page.getByRole("button", { name: `Действия: ${title}` })
const command = (page: Page, name: string) => page.getByRole("menuitem", { name })

test("a record opened from its list is the first recent page, once", async ({ page }) => {
  await setup(page)
  await page.goto(`${list}?sort=name`)
  await page.getByText("Ромашка").first().dblclick({ delay: 50 })
  await expect(page).toHaveURL(new RegExp(`${card}$`))
  await expect(tab(page, card)).toContainText("Ромашка (Контрагент)")

  await menu(page, "Недавнее").click()
  const panel = over(page, "Недавнее")
  await expect(panel.getByRole("heading", { name: "Сегодня" })).toBeVisible()
  await expect(panel.getByRole("link")).toHaveText(["Ромашка (Контрагент)", "Контрагенты"])
  await expect(panel.locator('[aria-current="page"]')).toHaveText("Ромашка (Контрагент)")

  // The list opens as it was left.
  await panel.getByRole("link", { name: "Контрагенты" }).click()
  await expect(page).toHaveURL(new RegExp(`${list}\\?.*sort=name`))
  await expect(panel).toBeHidden()
  await page.goto(`${list}/new`)
  await expect(tab(page, `${list}/new`)).toBeVisible()
  await menu(page, "Недавнее").click()
  await expect(panel.getByRole("link")).toHaveText(["Контрагенты", "Ромашка (Контрагент)"])
})

test("the star of a recent page changes the favourites", async ({ page }) => {
  const state = await setup(page)
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")
  await menu(page, "Избранное").click()
  await expect(over(page, "Избранное")).toContainText("В избранном пока пусто")
  await menu(page, "Недавнее").click()
  await page.getByRole("button", { name: "Добавить «Контрагенты» в избранное" }).click()
  await expect(page.getByRole("button", { name: "Убрать «Контрагенты» из избранного" })).toBeVisible()
  await expect.poll(() => state.favorites.map((f) => f.url)).toEqual([list])
  await menu(page, "Избранное").click()
  await expect(over(page, "Избранное").getByRole("link")).toHaveText(["Контрагенты"])
  await expect(over(page, "Избранное").getByRole("heading", { level: 3 })).toHaveCount(0)
})

test("a page is pinned above the others by keyboard and stays there after a reload", async ({ page }) => {
  const state = await setup(page, { favorites: three })
  await page.goto("/settings")
  await menu(page, "Избранное").click()
  const panel = over(page, "Избранное")
  await expect(panel.getByRole("link")).toHaveText(["Настройки", "Контрагенты", "Журнал событий"])

  await actions(page, "Журнал событий").focus()
  await page.keyboard.press("Enter")
  await expect(command(page, "Закрепить сверху")).toBeFocused()
  // Escape closes the menu, and only then the panel.
  await page.keyboard.press("Escape")
  await expect(command(page, "Закрепить сверху")).toHaveCount(0)
  await expect(panel).toBeVisible()
  await expect(actions(page, "Журнал событий")).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(command(page, "Закрепить сверху")).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(panel.getByRole("link")).toHaveText(["Журнал событий", "Настройки", "Контрагенты"])
  await expect(panel.getByRole("heading", { level: 3 })).toHaveText(["Закреплённые", "Остальные"])
  await expect(actions(page, "Журнал событий")).toBeFocused()
  await expect.poll(() => state.favorites[0]).toMatchObject({ url: "/admin/event-log", pinned: true })
  await page.keyboard.press("Escape")
  await expect(panel).toBeHidden()

  await page.reload()
  await menu(page, "Избранное").click()
  await expect(panel.getByRole("link")).toHaveText(["Журнал событий", "Настройки", "Контрагенты"])
  await actions(page, "Журнал событий").click()
  await command(page, "Открепить").click()
  await expect(panel.getByRole("link")).toHaveText(["Настройки", "Контрагенты", "Журнал событий"])

  // The focus takes the next row when its own goes away.
  await actions(page, "Настройки").click()
  await command(page, "Убрать из избранного").click()
  await expect(panel.getByRole("link")).toHaveText(["Контрагенты", "Журнал событий"])
  await expect(actions(page, "Контрагенты")).toBeFocused()
})

test("pinned pages come first in the palette", async ({ page }) => {
  await setup(page, { favorites: [bookmark("/admin/event-log", "Журнал событий", 1, true), bookmark("/settings", "Настройки", 3)] })
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")
  await page.locator("#command-palette-trigger").click()
  await expect(page.locator("[cmdk-item][data-selected=true]")).toHaveText("Журнал событий")
})

test("pinning that is not saved is taken back with a message", async ({ page }) => {
  await setup(page, { favorites: three, failSave: true })
  await page.goto("/settings")
  await menu(page, "Избранное").click()
  await actions(page, "Контрагенты").click()
  await command(page, "Закрепить сверху").click()
  await expect(page.getByText("Не удалось сохранить избранное. Изменение отменено.")).toBeVisible()
  await expect(over(page, "Избранное").getByRole("link")).toHaveText(["Настройки", "Контрагенты", "Журнал событий"])
})

test("favourites that failed to load are not called empty", async ({ page }) => {
  await setup(page, { failPreferences: true })
  await page.goto(list)
  await menu(page, "Избранное").click()
  await expect(over(page, "Избранное")).toContainText("Не удалось загрузить избранное")
})

test("a list the user may not open is in neither section", async ({ page }) => {
  await setup(page, { admin: false, favorites: three })
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")
  await page.goto("/notifications")
  await menu(page, "Недавнее").click()
  await expect(over(page, "Недавнее").getByRole("link", { name: "Уведомления" })).toBeVisible()
  await expect(over(page, "Недавнее").getByRole("link", { name: "Контрагенты" })).toHaveCount(0)
  await menu(page, "Избранное").click()
  await expect(over(page, "Избранное").getByRole("link", { name: "Контрагенты" })).toHaveCount(0)
})

test("a panel pinned beside the page keeps the section and the order of its rows", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await setup(page, { favorites: three, pinnedPanel: true })
  await page.goto("/settings")
  await expect(tab(page, "/settings")).toHaveAttribute("aria-current", "page")
  await page.goto(list)
  await expect(tab(page, list)).toHaveAttribute("aria-current", "page")
  await menu(page, "Недавнее").click()
  const rows = beside(page, "Недавнее").getByRole("link")
  await expect(rows).toHaveText(["Контрагенты", "Настройки системы"])
  await rows.nth(1).click()
  await expect(page).toHaveURL(/\/settings/)
  await expect(beside(page, "Недавнее").locator('[aria-current="page"]')).toHaveText("Настройки системы")
  await expect(rows).toHaveText(["Контрагенты", "Настройки системы"])
  await menu(page, "Недавнее").click()
  await expect(rows).toHaveText(["Настройки системы", "Контрагенты"])

  await menu(page, "Избранное").click()
  await beside(page, "Избранное").getByRole("link", { name: "Контрагенты" }).click()
  await expect(page).toHaveURL(new RegExp(list))
  await expect(beside(page, "Избранное")).toBeVisible()
})

test("on a phone both sections open inside the menu", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await setup(page, { favorites: three })
  await page.goto("/settings")
  await page.getByRole("button", { name: /меню/i }).first().click()
  await menu(page, "Избранное").click()
  const box = await actions(page, "Контрагенты").boundingBox()
  expect(Math.min(box!.width, box!.height)).toBeGreaterThanOrEqual(44)
  await actions(page, "Контрагенты").click()
  await command(page, "Закрепить сверху").click()
  await expect(page.getByRole("heading", { name: "Закреплённые" })).toBeVisible()
  await page.getByRole("button", { name: "Меню", exact: true }).click()
  await menu(page, "Недавнее").click()
  await expect(page.getByRole("link", { name: "Настройки" })).toBeVisible()
})
