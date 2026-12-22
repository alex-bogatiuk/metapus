import { expect, test } from "@playwright/test"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }

test("the profile history names what changed and can be loaded again after an error", async ({ page }) => {
  await installSession(page, admin)
  const createdAt = "2026-10-03T10:00:00Z"
  const entry = (id: string, action: string, changes: object) => ({ id, action, userId: ids.wallet, userEmail: "admin@example.test", createdAt, changes })
  let failing = true
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    const common = commonAPIResponse(path, admin)
    if (common !== undefined) return json(route, common)
    if (path === `/api/v1/security/profiles/${ids.wallet}`) return json(route, {
      id: ids.wallet, code: "STORE", name: "Склад", isSystem: false, createdAt, updatedAt: createdAt, userCount: 0,
      dimensions: {}, fieldPolicies: [], policyRules: [],
    })
    if (path === `/api/v1/security/profiles/${ids.wallet}/audit`) {
      if (failing) return route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ code: "INTERNAL", message: "x" }) })
      return json(route, {
        items: [
          entry("10000000-0000-4000-8000-0000000000a3", "remove_user", { userId: ids.token, userEmail: "clerk@example.test", newProfile: "Офис" }),
          entry("10000000-0000-4000-8000-0000000000a2", "update_rule", { ruleId: ids.token, ruleName: "Запрет удаления", enabled: { old: true, new: false } }),
          entry("10000000-0000-4000-8000-0000000000a1", "update", { dimensions: { old: { organization: ["a"] }, new: { organization: ["b"] } } }),
        ],
      })
    }
    return json(route, { items: [], unreadCount: 0 })
  })
  await page.goto(`/admin/security-profiles/${ids.wallet}`)
  await page.getByRole("tab", { name: "История", exact: true }).click()
  await expect(page.getByText("Не удалось загрузить журнал изменений.")).toBeVisible()
  await expect(page.getByText("Нет записей в журнале изменений")).toHaveCount(0)
  failing = false
  await page.getByRole("button", { name: "Повторить", exact: true }).click()
  await expect(page.getByText("Снят пользователь «clerk@example.test»: назначен профиль «Офис»")).toBeVisible()
  await expect(page.getByText("Изменено условие «Запрет удаления»")).toBeVisible()
  await expect(page.getByText("Активность: «Включено» → «Отключено»")).toBeVisible()
  await expect(page.getByText("Доступ к данным: изменён состав («организации: 1»)")).toBeVisible()
})
