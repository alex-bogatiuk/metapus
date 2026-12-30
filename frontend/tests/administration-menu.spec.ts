import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

async function setup(page: Page, permissions: string[], isAdmin = false) {
  const user = { ...erpUser, isAdmin }
  await installSession(page, user)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
    if (path === "/api/v1/system/event-log") return json(route, { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    if (path === "/api/v1/system/event-log/stats") return json(route, { total: 0, info: 0, warning: 0, error: 0, critical: 0 })
    if (path.startsWith("/api/v1/system/automation-")) return json(route, [])
    return json(route, commonAPIResponse(path, user) ?? { items: [] })
  })
}

const section = (page: Page) => page.getByRole("button", { name: "Администрирование", exact: true })
const panel = (page: Page) => page.getByRole("dialog", { name: "Администрирование" })
const current = (page: Page) => page.locator('[data-sidebar="menu-button"][data-active="true"]')

test("a user who may only read the event log finds just it in the section", async ({ page }) => {
  await setup(page, ["event_log:read"])
  await page.goto("/")
  await section(page).click()
  await expect(panel(page).getByRole("link")).toHaveText(["Журнал событий"])
  await panel(page).getByRole("link").click()
  await expect(page).toHaveURL("/admin/event-log")
  await expect(page.getByRole("heading", { name: "Журнал событий" })).toBeVisible()
  await expect(current(page)).toHaveText(["Администрирование"])
})

test("the section holds administration only, below the others, and marks where the user is", async ({ page }) => {
  await setup(page, ["system:admin", "event_log:read", "worker_job:read"], true)
  await page.goto("/admin/automation-rules/new")
  await expect(current(page)).toHaveText(["Администрирование"])
  await section(page).click()
  await expect(panel(page).getByRole("link", { name: "Интеграции и автоматизации" })).toHaveAttribute("aria-current", "page")
  for (const name of ["Пользователи и роли", "Настройки системы", "Шаблоны печатных форм", "Фоновые задания", "О системе"]) {
    await expect(panel(page).getByRole("link", { name })).toBeVisible()
  }
  await panel(page).getByRole("link", { name: "Матрица доступа" }).click()
  await expect(page).toHaveURL("/admin/access-matrix")
  await expect(page.getByRole("heading", { name: "Матрица доступа" })).toBeVisible()

  const sections = page.locator('[data-sidebar="menu-button"]')
  const names = (await sections.allInnerTexts()).map((text) => text.trim())
  expect(names.indexOf("Администрирование")).toBeGreaterThan(names.indexOf("Справочники"))
  expect(names[names.indexOf("Администрирование") + 1]).toMatch(/^(Недавнее|Расширения)/)
})

test("the section opens along the edge of the page, whether the menu is expanded or collapsed", async ({ page }) => {
  await setup(page, ["system:admin"], true)
  await page.goto("/")
  const left = (selector: string) => page.locator(selector).evaluate((el) => el.getBoundingClientRect().left)
  const gap = async () => (await left('[role="dialog"][aria-label="Администрирование"]')) - (await left("main"))
  const sidebar = page.locator("[data-state][data-collapsible]").first()

  await section(page).click()
  await expect.poll(gap).toBe(0)
  await page.keyboard.press("Escape")

  await page.getByRole("button", { name: "Свернуть меню" }).press("Enter")
  await expect(sidebar).toHaveAttribute("data-state", "collapsed")
  await section(page).click()
  await expect.poll(gap).toBe(0)
})

test("an equipment operator without system:admin sees Equipment in Administration only when the option is enabled", async ({ page }) => {
  const user = { ...erpUser, isAdmin: false }
  let optionEnabled = true
  await installSession(page, user)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["equipment:read", "equipment:diagnose", "catalog:organization:read"] })
    if (path === "/api/v1/options") {
      return json(route, [{
        key: "equipment",
        label: "Подключаемое оборудование",
        layer: "platform",
        enabled: optionEnabled,
        enabledByDefault: false,
        dependsOn: [],
      }])
    }
    if (path === "/api/v1/equipment/workplaces") return json(route, [])
    if (path === "/api/v1/catalog/organizations") return json(route, { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    return json(route, commonAPIResponse(path, user) ?? { items: [] })
  })

  await page.goto("/")
  await section(page).click()
  await expect(panel(page).getByRole("link")).toHaveText(["Подключаемое оборудование"])
  await panel(page).getByRole("link", { name: "Подключаемое оборудование" }).click()
  await expect(page).toHaveURL("/admin/equipment")
  await expect(page.getByRole("heading", { name: "Подключаемое оборудование" })).toBeVisible()

  // With the equipment option turned off, the operator does not see Administration at all.
  optionEnabled = false
  await page.goto("/")
  await expect(section(page)).toHaveCount(0)
})
