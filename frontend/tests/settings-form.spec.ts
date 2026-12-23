import { expect, test, type Page } from "@playwright/test"
import type { JsonObject } from "../lib/json-value"
import type { SystemSettings } from "../types/settings"
import { commonAPIResponse, erpUser, installSession, json, systemSettings } from "./helpers"

interface SavedSection { section: string; body: { data: JsonObject; version: number } }

async function setup(page: Page) {
  const admin = { ...erpUser, isAdmin: true }
  const server: { settings: SystemSettings; saved: SavedSection[] } = { settings: { ...systemSettings, version: 7 }, saved: [] }
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path.startsWith("/api/v1/settings/") && request.method() === "PATCH") {
      const section = path.split("/").at(-1) ?? ""
      const body: SavedSection["body"] = request.postDataJSON()
      server.saved.push({ section, body })
      if (body.version !== server.settings.version) return json(route, { code: "CONCURRENT_MODIFICATION", message: "conflict" }, 409)
      server.settings = { ...server.settings, [section]: body.data, version: body.version + 1 }
      return json(route, server.settings)
    }
    if (path === "/api/v1/settings") return json(route, server.settings)
    return json(route, commonAPIResponse(path, admin) ?? { items: [] })
  })
  await page.goto("/settings")
  return server
}

const openSection = (page: Page, name: RegExp) =>
  page.getByRole("navigation", { name: "Общие настройки" }).getByRole("button", { name }).click()
const timezone = (page: Page, value: string) => page.getByRole("combobox", { name: `Часовой пояс: ${value}` })
const tab = (page: Page, id: string) => page.locator(`[data-tab-id="${id}"]`)
const unsavedTab = (page: Page) => page.locator("[data-dirty=true]")
const saveButton = (page: Page) => page.getByRole("button", { name: "Сохранить", exact: true })

async function pickShanghai(page: Page) {
  await openSection(page, /Часовой пояс/)
  await timezone(page, "UTC").click()
  await page.getByRole("combobox", { name: "Поиск часового пояса" }).fill("shangh")
  await page.getByRole("option", { name: "Asia/Shanghai" }).click()
  await expect(timezone(page, "Asia/Shanghai")).toBeVisible()
}

async function visitHomeAndReturn(page: Page) {
  await tab(page, "/").click()
  await expect(page).toHaveURL(/\/$/)
  await expect(timezone(page, "Asia/Shanghai")).toHaveCount(0)
  const reread = page.waitForResponse((response) => new URL(response.url()).pathname === "/api/v1/settings")
  await tab(page, "/settings").click()
  await reread
}

test("an administrator sets the tenant's timezone, and saving clears the tab's unsaved mark", async ({ page }) => {
  const server = await setup(page)
  await pickShanghai(page)
  await expect(unsavedTab(page)).toHaveCount(1)
  await saveButton(page).click()
  await expect.poll(() => server.saved).toEqual([{ section: "general", body: { data: { timezone: "Asia/Shanghai" }, version: 7 } }])
  await expect(unsavedTab(page)).toHaveCount(0)
  await page.reload()
  await openSection(page, /Часовой пояс/)
  await expect(timezone(page, "Asia/Shanghai")).toBeVisible()
})

test("edits of several sections survive another tab and are saved one by one", async ({ page }) => {
  const server = await setup(page)
  await page.getByRole("spinbutton").fill("8")
  await pickShanghai(page)
  await visitHomeAndReturn(page)
  await expect(timezone(page, "Asia/Shanghai")).toBeVisible()
  await expect(unsavedTab(page)).toHaveCount(1)

  await saveButton(page).click()
  await expect.poll(() => server.saved.length).toBe(1)
  await openSection(page, /Производительность/)
  await expect(page.getByRole("spinbutton")).toHaveValue("8")
  await expect(unsavedTab(page)).toHaveCount(1)
  await saveButton(page).click()
  await expect.poll(() => server.saved.at(-1)).toEqual({ section: "performance", body: { data: { batchConcurrency: 8 }, version: 8 } })
  await expect(unsavedTab(page)).toHaveCount(0)
})

test("closing the tab drops its edits", async ({ page }) => {
  const server = await setup(page)
  await tab(page, "/").click()
  await tab(page, "/settings").click()
  await pickShanghai(page)
  await tab(page, "/settings").click({ button: "middle" })
  await page.getByRole("button", { name: "Закрыть без сохранения" }).click()
  await expect(tab(page, "/settings")).toHaveCount(0)
  await page.getByRole("button", { name: "Администрирование", exact: true }).click()
  await page.getByRole("dialog", { name: "Администрирование" }).getByRole("link", { name: "Настройки системы" }).click()
  await openSection(page, /Часовой пояс/)
  await expect(timezone(page, "UTC")).toBeVisible()
  await expect(unsavedTab(page)).toHaveCount(0)
  expect(server.saved).toEqual([])
})

test("settings reopened before the closed tab left the screen are read again", async ({ page }) => {
  await setup(page)
  await tab(page, "/").click()
  await tab(page, "/settings").click()
  await pickShanghai(page)
  // The page the closed tab goes to takes as long as it likes.
  let leave = () => {}
  const left = new Promise<void>((resolve) => { leave = resolve })
  await page.route((url) => url.pathname === "/" && url.searchParams.has("_rsc"), async (route) => {
    await left
    await route.abort()
  })
  await tab(page, "/settings").click({ button: "middle" })
  await page.getByRole("button", { name: "Закрыть без сохранения" }).click()
  await expect(tab(page, "/settings")).toHaveCount(0)
  await expect(page).toHaveURL(/\/settings$/)
  // Until the next page is ready the closed one stays as it was.
  await expect(timezone(page, "Asia/Shanghai")).toBeVisible()
  await page.getByRole("button", { name: "Администрирование", exact: true }).click()
  await page.getByRole("dialog", { name: "Администрирование" }).getByRole("link", { name: "Настройки системы" }).click()
  await expect(tab(page, "/settings")).toHaveCount(1)
  await expect(page.getByRole("spinbutton")).toHaveValue("5")
  await expect(unsavedTab(page)).toHaveCount(0)
  leave()
})

test("settings another user changed meanwhile are not overwritten by the draft", async ({ page }) => {
  const server = await setup(page)
  await pickShanghai(page)
  server.settings = { ...server.settings, general: { timezone: "Europe/Berlin" }, version: 8 }
  await visitHomeAndReturn(page)
  await expect(page.getByText("Настройки изменил другой пользователь")).toBeVisible()
  await expect(timezone(page, "Asia/Shanghai")).toBeVisible()
  await expect(saveButton(page)).toBeDisabled()
  await page.getByRole("button", { name: "Загрузить без моих правок" }).click()
  await expect(timezone(page, "Europe/Berlin")).toBeVisible()
  await expect(unsavedTab(page)).toHaveCount(0)
  expect(server.saved).toEqual([])
})

test("a refused save shows the conflict and keeps the edit", async ({ page }) => {
  const server = await setup(page)
  await pickShanghai(page)
  server.settings = { ...server.settings, performance: { batchConcurrency: 3 }, version: 8 }
  await saveButton(page).click()
  await expect(page.getByText("Настройки изменил другой пользователь")).toBeVisible()
  await expect(timezone(page, "Asia/Shanghai")).toBeVisible()
  await expect(unsavedTab(page)).toHaveCount(1)
})
