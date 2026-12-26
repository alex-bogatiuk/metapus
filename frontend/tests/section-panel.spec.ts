import { expect, test, type Locator, type Page } from "@playwright/test"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// The panel with the pages of a menu section closes after a choice, unless the
// user pins it beside the page. «Деньги» come from the trade.
const user = { ...erpUser, isAdmin: true }
const entities = [
  ["cash_receipt", "document", "cash-receipt", "Приходный кассовый ордер", "Приходные кассовые ордера"],
  ["cash_payment", "document", "cash-payment", "Расходный кассовый ордер", "Расходные кассовые ордера"],
].map(([key, type, routePrefix, singular, plural]) => ({
  key, name: key, type, routePrefix, readPermission: `${type}:${key}:read`, presentation: { singular, plural },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true, post: true, unpost: true, repost: true, copy: false,
    batchAction: true, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
}))

async function open(page: Page, url = "/", saved: JsonObject = {}) {
  const prefs = { interface: saved }
  await installSession(page, user)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, entities)
    if (path === "/api/v1/me/preferences") {
      return json(route, { userId: user.id, interface: prefs.interface, listFilters: {}, listColumns: {}, dashboardLayout: null, favorites: [], updatedAt: "2026-12-25T00:00:00Z" })
    }
    if (path === "/api/v1/me/preferences/interface") {
      prefs.interface = jsonObjectSchema.parse(route.request().postDataJSON())
      return json(route, {})
    }
    if (/^\/api\/v1\/meta\/.+\/filters$/.test(path) || path.startsWith("/api/v1/me/list-views/") || path === "/api/v1/processings") return json(route, [])
    if (path === "/api/v1/system/event-log/stats") return json(route, { total: 0, info: 0, warning: 0, error: 0, critical: 0 })
    return json(route, commonAPIResponse(path, user) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(url)
  return prefs
}

const section = (page: Page, name: string) => page.locator('[data-sidebar="menu-button"]').filter({ hasText: new RegExp(`^${name}$`) })
const over = (page: Page, name: string) => page.getByRole("dialog", { name, exact: true })
const beside = (page: Page, name: string) => page.getByRole("navigation", { name, exact: true })
const pinButton = (page: Page) => page.getByRole("button", { name: "Закрепить панель" })

test("a pinned panel stays beside the page, and the next page is one click away", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  const prefs = await open(page)
  await section(page, "Деньги").click()
  await expect(pinButton(page)).toHaveAttribute("aria-pressed", "false")
  await pinButton(page).click()

  const panel = beside(page, "Деньги")
  await expect(panel).toBeVisible()
  await expect(pinButton(page)).toBeFocused()
  await expect(pinButton(page)).toHaveAttribute("aria-pressed", "true")
  await expect.poll(() => prefs.interface.sectionPanelPinned).toBe(true)

  await panel.getByRole("link", { name: "Приходные кассовые ордера", exact: true }).click()
  await expect(page).toHaveURL("/documents/cash-receipts")
  await panel.getByRole("link", { name: "Расходные кассовые ордера", exact: true }).click()
  await expect(page).toHaveURL("/documents/cash-payments")
  await expect(panel.locator('[aria-current="page"]')).toHaveText("Расходные кассовые ордера")
  // Nothing lies over the page, and Escape belongs to it.
  await page.keyboard.press("Escape")
  await expect(panel).toBeVisible()
  const [column, sheet] = await Promise.all([panel.boundingBox(), page.getByRole("main").boundingBox()])
  expect(column!.x + column!.width).toBeLessThanOrEqual(sheet!.x)
  expect(sheet!.x + sheet!.width).toBeLessThanOrEqual(1280)

  await page.reload()
  await expect(panel).toBeVisible()

  // Let go, it closes and the page has the width again.
  await pinButton(page).click()
  await expect(panel).toHaveCount(0)
  await expect(over(page, "Деньги")).toBeHidden()
  await expect.poll(() => prefs.interface.sectionPanelPinned).toBe(false)
  await section(page, "Деньги").click()
  await over(page, "Деньги").getByRole("link", { name: "Приходные кассовые ордера", exact: true }).click()
  await expect(page).toHaveURL("/documents/cash-receipts")
  await expect(over(page, "Деньги")).toBeHidden()
})

test("a pinned panel shows the chosen section and follows the page to its own", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await open(page, "/documents/cash-receipts", { sectionPanelPinned: true })
  await expect(beside(page, "Деньги")).toBeVisible()
  // Another section opens in place, and a second press does not close it.
  await section(page, "Администрирование").click()
  await section(page, "Администрирование").click()
  await expect(beside(page, "Администрирование")).toBeVisible()
  await expect(page).toHaveURL("/documents/cash-receipts")
  await beside(page, "Администрирование").getByRole("link", { name: "Журнал событий", exact: true }).click()
  await expect(page).toHaveURL("/admin/event-log")
  await expect(beside(page, "Администрирование")).toBeVisible()

  await page.goBack()
  await expect(page).toHaveURL("/documents/cash-receipts")
  await expect(beside(page, "Деньги")).toBeVisible()
  // «Главное» belongs to no section: the panel stays as it was.
  await page.locator('[data-sidebar="menu-button"]').filter({ hasText: /^Главное$/ }).click()
  await expect(page).toHaveURL("/")
  await expect(beside(page, "Деньги")).toBeVisible()
})

test("the edge before the page folds the menu whether a panel is pinned or not", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 800 })
  await open(page, "/documents/cash-receipts", { sectionPanelPinned: true })
  await expect(beside(page, "Деньги")).toBeVisible()
  const menu = page.locator("[data-state][data-collapsible]").first()
  /** Rests on the border of the page and clicks the edge that wakes up there. */
  const clickEdge = async () => {
    await page.mouse.move(900, 600)
    let edge = -1
    await expect.poll(async () => {
      const previous = edge
      edge = (await page.getByRole("main").boundingBox())!.x
      return edge === previous
    }).toBe(true)
    await page.mouse.move(edge, 400, { steps: 4 })
    await expect(page.locator('[data-sidebar="rail"]')).toHaveAttribute("data-active", "true")
    await page.mouse.click(edge, 400)
  }
  for (const state of ["collapsed", "expanded"]) {
    await clickEdge()
    await expect(menu).toHaveAttribute("data-state", state)
    await expect(beside(page, "Деньги")).toBeVisible()
  }
  await pinButton(page).click()
  await expect(beside(page, "Деньги")).toHaveCount(0)
  await clickEdge()
  await expect(menu).toHaveAttribute("data-state", "collapsed")
})

test("the line under the panel's heading continues the line under the tabs", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await open(page)
  await section(page, "Деньги").click()
  const bottom = async (locator: Locator) => {
    const box = (await locator.boundingBox())!
    return box.y + box.height
  }
  const tabs = page.getByRole("main").locator("header").first()
  const heading = (panel: Locator) => panel.getByRole("heading", { name: "Деньги", exact: true }).locator("..")
  await expect(over(page, "Деньги")).toBeVisible()
  expect(await bottom(heading(over(page, "Деньги")))).toBe(await bottom(tabs))
  await pinButton(page).click()
  await expect(beside(page, "Деньги")).toBeVisible()
  expect(await bottom(heading(beside(page, "Деньги")))).toBe(await bottom(tabs))
})

test("a window without room for a pinned panel opens it over the page", async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 800 })
  await open(page, "/documents/cash-receipts", { sectionPanelPinned: true })
  await expect(section(page, "Деньги")).toBeVisible()
  await expect(beside(page, "Деньги")).toHaveCount(0)
  await section(page, "Деньги").click()
  await expect(over(page, "Деньги")).toBeVisible()
  await expect(pinButton(page)).toHaveCount(0)
  await over(page, "Деньги").getByRole("link", { name: "Расходные кассовые ордера", exact: true }).click()
  await expect(over(page, "Деньги")).toBeHidden()

  // The collapsed menu gives the panel its room in the same window.
  await page.setViewportSize({ width: 1100, height: 800 })
  await expect(beside(page, "Деньги")).toHaveCount(0)
  await page.getByRole("button", { name: "Свернуть меню" }).press("Enter")
  await expect(beside(page, "Деньги")).toBeVisible()
  await expect.poll(async () => (await page.getByRole("main").boundingBox())!.width).toBeGreaterThanOrEqual(690)
  await page.getByRole("button", { name: "Развернуть меню" }).press("Enter")
  await expect(beside(page, "Деньги")).toHaveCount(0)
  await page.setViewportSize({ width: 1280, height: 800 })
  await expect(beside(page, "Деньги")).toBeVisible()
})

test("on a phone a pinned panel changes nothing", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await open(page, "/documents/cash-receipts", { sectionPanelPinned: true })
  const sheet = await page.getByRole("main").boundingBox()
  expect(sheet).toMatchObject({ x: 0, width: 375 })
  await page.getByRole("button", { name: /меню/i }).first().click()
  await section(page, "Деньги").click()
  await expect(page.getByRole("link", { name: "Расходные кассовые ордера", exact: true })).toBeVisible()
  await expect(pinButton(page)).toHaveCount(0)
})
