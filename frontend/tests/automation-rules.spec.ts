import { expect, test } from "@playwright/test"
import type { AutomationRuleResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const rule = (id: string, name: string, day: number, isActive = true): AutomationRuleResponse => ({
  id, name, triggerType: "entity_event", eventType: "posted", targetEntities: [],
  reactionType: "notify", messageFormat: "text", notifSeverity: "info", actionTemplate: "x",
  priority: 50, maxRetries: 3, cooldownSeconds: 0, isActive, executionCount: 0, errorCount: 0,
  deletionMark: false, version: 1, createdAt: `2026-12-0${day}T10:00:00Z`, updatedAt: "2026-12-09T10:00:00Z", subscribers: [],
})

test("the rule list is searched and sorted and asks for no entity filters", async ({ page }) => {
  await installSession(page, admin)
  const metadata: string[] = []
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path.endsWith("/filters")) metadata.push(path)
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin"] })
    if (path === "/api/v1/system/automation-rules") {
      return json(route, [rule(ids.user, "Бета", 2), rule(ids.wallet, "Альфа", 3, false), rule(ids.token, "Гамма", 1)])
    }
    return json(route, commonAPIResponse(path, admin) ?? { items: [] })
  })
  await page.goto("/admin/automation-rules", { waitUntil: "domcontentloaded" })

  const names = page.locator("[data-list-page]").getByText(/^(Альфа|Бета|Гамма)$/)
  await expect(names).toHaveText(["Бета", "Альфа", "Гамма"])

  await page.getByText("Наименование", { exact: true }).click()
  await expect(names).toHaveText(["Альфа", "Бета", "Гамма"])
  await page.getByText("Создано", { exact: true }).click()
  await expect(names).toHaveText(["Гамма", "Бета", "Альфа"])

  const search = page.getByPlaceholder(/Поиск/)
  await search.fill("гам")
  await expect(names).toHaveText(["Гамма"])
  await search.fill("отключено")
  await expect(names).toHaveText(["Альфа"])
  await search.fill("нет такого")
  await expect(page.getByText("По этим условиям ничего не найдено.")).toBeVisible()
  await page.getByRole("button", { name: "Сбросить поиск и отбор" }).click()
  await expect(names).toHaveText(["Гамма", "Бета", "Альфа"])

  await page.getByRole("button", { name: /Еще/ }).click()
  await expect(page.getByRole("menuitem").first()).toBeVisible()
  await expect(page.getByText("Помеченные на удаление")).toHaveCount(0)
  expect(metadata).toEqual([])
})
