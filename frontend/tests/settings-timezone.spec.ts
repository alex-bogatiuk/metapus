import { expect, test } from "@playwright/test"
import type { UpdateGeneralSettingsRequest } from "../types/generated/http-contracts"
import { defaultSystemSettings, type SystemSettings } from "../types/settings"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

test("an administrator sets the tenant's timezone, and saving clears the tab's unsaved mark", async ({ page }) => {
  const admin = { ...erpUser, isAdmin: true }
  let settings: SystemSettings = { ...defaultSystemSettings(), version: 7 }
  const saved: UpdateGeneralSettingsRequest[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/settings/general") {
      const body = request.postDataJSON()
      saved.push(body)
      settings = { ...settings, general: { timezone: body.data.timezone }, version: 8 }
      return json(route, settings)
    }
    if (path === "/api/v1/settings") return json(route, settings)
    return json(route, commonAPIResponse(path, admin) ?? { items: [] })
  })

  await page.goto("/settings")
  await page.getByRole("navigation", { name: "Общие настройки" }).getByRole("button", { name: /Часовой пояс/ }).click()
  await page.getByRole("combobox", { name: "Часовой пояс: UTC" }).click()
  await page.getByRole("combobox", { name: "Поиск часового пояса" }).fill("shangh")
  await page.getByRole("option", { name: "Asia/Shanghai" }).click()
  const unsavedTab = page.locator("[data-dirty=true]")
  await expect(unsavedTab).toHaveCount(1)
  await page.getByRole("button", { name: "Сохранить" }).click()

  await expect.poll(() => saved).toEqual([{ data: { timezone: "Asia/Shanghai" }, version: 7 }])
  await expect(unsavedTab).toHaveCount(0)
  await page.reload()
  await page.getByRole("navigation", { name: "Общие настройки" }).getByRole("button", { name: /Часовой пояс/ }).click()
  await expect(page.getByRole("combobox", { name: "Часовой пояс: Asia/Shanghai" })).toBeVisible()
})
