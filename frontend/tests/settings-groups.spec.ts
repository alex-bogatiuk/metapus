import { expect, test, type Page } from "@playwright/test"
import type { SettingsGroupResponse, UpdateSettingsGroupRequest } from "../types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json, systemSettings } from "./helpers"

const group: SettingsGroupResponse = {
  key: "orders", label: "Заказы", description: "Что подставляется в новые заказы", version: 0,
  fields: [
    { name: "days", label: "Срок, дней", type: "integer", required: true },
    { name: "remind", label: "Напоминать", type: "boolean" },
  ],
  values: { days: 3, remind: false },
}

async function setup(page: Page, path = "/settings") {
  const admin = { ...erpUser, isAdmin: true }
  const server = { group, saved: [] as { key: string; body: UpdateSettingsGroupRequest }[] }
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/settings/configuration") return json(route, [server.group])
    if (path.startsWith("/api/v1/settings/configuration/") && request.method() === "PUT") {
      const body: UpdateSettingsGroupRequest = request.postDataJSON()
      server.saved.push({ key: path.split("/").at(-1) ?? "", body })
      if (body.version !== server.group.version) return json(route, { code: "CONCURRENT_MODIFICATION", message: "conflict" }, 409)
      server.group = { ...server.group, values: body.values, version: body.version + 1 }
      return json(route, server.group)
    }
    if (path === "/api/v1/settings") return json(route, systemSettings)
    return json(route, commonAPIResponse(path, admin) ?? { items: [] })
  })
  await page.goto(path)
  await page.getByRole("navigation", { name: "Конфигурация" }).getByRole("button", { name: /Заказы/ }).click()
  return server
}

const save = (page: Page) => page.getByRole("button", { name: "Сохранить", exact: true })
const unsavedTab = (page: Page) => page.locator("[data-dirty=true]")

test("a group the configuration declares is edited by its metadata and saved whole", async ({ page }) => {
  const server = await setup(page)
  await expect(page.getByRole("heading", { name: "Заказы" })).toBeVisible()
  await expect(save(page)).toBeDisabled()
  await page.getByLabel("Срок, дней").fill("5")
  await expect(unsavedTab(page)).toHaveCount(1)
  await page.getByLabel("Срок, дней").fill("3")
  await expect(unsavedTab(page)).toHaveCount(0)
  await page.getByLabel("Напоминать").click()
  await page.locator('[data-tab-id="/"]').click()
  await expect(page).toHaveURL(/\/$/)
  await page.locator('[data-tab-id="/settings"]').click()
  await expect(page.getByLabel("Напоминать")).toBeChecked()
  await save(page).click()
  await expect(unsavedTab(page)).toHaveCount(0)
  expect(server.saved).toEqual([{ key: "orders", body: { version: 0, values: { days: 3, remind: true } } }])
  await expect(page.getByLabel("Напоминать")).toBeChecked()
})

test("values another user saved are not overwritten", async ({ page }) => {
  const server = await setup(page)
  await page.getByLabel("Срок, дней").fill("5")
  server.group = { ...group, version: 1, values: { days: 7, remind: true } }
  await save(page).click()
  await expect(page.getByText("Настройки изменил другой пользователь")).toBeVisible()
  await expect(page.getByLabel("Срок, дней")).toHaveValue("5")
  await expect(save(page)).toBeDisabled()
  await page.getByRole("button", { name: "Загрузить без моих правок" }).click()
  await expect(page.getByLabel("Срок, дней")).toHaveValue("7")
  await expect(unsavedTab(page)).toHaveCount(0)
})
