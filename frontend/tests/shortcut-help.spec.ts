import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, installSession, json } from "./helpers"

async function setup(page: Page, platform: "macOS" | "Windows") {
  await installSession(page)
  await page.addInitScript((name) => {
    Object.defineProperty(navigator, "userAgentData", { configurable: true, value: { platform: name } })
  }, platform)
  await page.route("**/api/v1/**", async (route) => {
    const body = commonAPIResponse(new URL(route.request().url()).pathname)
    return body === undefined ? route.fulfill({ status: 404, json: { code: "NOT_FOUND", message: "not found" } }) : json(route, body)
  })
  await page.goto("/settings")
}

const help = (page: Page) => page.getByRole("dialog", { name: "Горячие клавиши" })

for (const { platform, helpKeys, paletteKeys, press } of [
  { platform: "macOS", helpKeys: "⌘/", paletteKeys: "⌘K", press: "Meta+Slash" },
  { platform: "Windows", helpKeys: "Ctrl+/", paletteKeys: "Ctrl+K", press: "Control+Slash" },
] as const) {
  test(`the sidebar shows the ${platform} keys of the shortcut list and opens it`, async ({ page }) => {
    await setup(page, platform)
    const item = page.getByRole("button", { name: `Горячие клавиши ${helpKeys}`, exact: true })
    await expect(item).toBeVisible()
    await expect(item.locator('[data-overflow="true"]')).toHaveCount(0)
    await expect(page.getByRole("link", { name: "Помощь" })).toHaveCount(0)
    await expect(page.locator("#command-palette-trigger")).toHaveText(paletteKeys)

    await item.click()
    await expect(help(page)).toBeVisible()
    await expect(page).toHaveURL("/settings")
    await page.keyboard.press("Escape")
    await expect(help(page)).toHaveCount(0)
    await expect(item).toBeFocused()

    await page.keyboard.press(press)
    await expect(help(page)).toBeVisible()
  })
}

for (const { platform, hint, press } of [
  { platform: "macOS", hint: "Поиск (⌘F)", press: "Meta+f" },
  { platform: "Windows", hint: "Поиск (Ctrl+F)", press: "Control+f" },
] as const) {
  test(`a list's search names the ${platform} keys that open it`, async ({ page }) => {
    await setup(page, platform)
    await page.route("**/api/v1/system/automation-rules**", (route) => json(route, []))
    await page.route("**/api/v1/auth/me/permissions", (route) => json(route, { items: ["system:admin"] }))
    await page.goto("/admin/automation-rules")
    const search = page.getByPlaceholder(hint, { exact: true })
    await expect(search).toBeVisible()
    await page.keyboard.press(press)
    await expect(search).toBeFocused()
  })
}

test("the command palette finds the shortcut list by the word help", async ({ page }) => {
  await setup(page, "macOS")
  await page.getByRole("button", { name: "Поиск и команды" }).click()
  await page.keyboard.type("помощь")
  await page.getByRole("option", { name: /Горячие клавиши/ }).click()
  await expect(help(page)).toBeVisible()
  await expect(page).toHaveURL("/settings")
})

test("a phone's menu has no shortcut list", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 })
  await setup(page, "macOS")
  await page.getByRole("button", { name: /Меню/ }).first().click()
  await expect(page.getByRole("link", { name: "Главное" })).toBeVisible()
  await expect(page.getByRole("button", { name: /Горячие клавиши/ })).toHaveCount(0)
  // This user may open no administration page: the section is not shown.
  await expect(page.getByRole("button", { name: "Администрирование" })).toHaveCount(0)
})
