import { test, expect, type Page } from "@playwright/test"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const at = "2026-12-22T10:00:00Z"
const event = (id: string, eventType: string, severity: string, extra: object = {}) =>
  ({ id, category: "session", severity, eventType, source: "api", message: eventType, createdAt: at, ...extra })
const login = event(ids.user, "session.login", "info", { userId: ids.user, userEmail: "anna@example.test" })
const failed = event(ids.wallet, "session.login_failed", "warning", { details: { email: "boris@example.test" } })
const refresh = event(ids.token, "session.token_refresh", "info", { userId: ids.user, userEmail: "anna@example.test" })

async function open(page: Page) {
  const lists: URLSearchParams[] = []
  const stats: URLSearchParams[] = []
  await installSession(page, { ...erpUser, isAdmin: true })
  await page.route("**/api/v1/**", (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin", "event_log:read"] })
    const asked = [login, failed, refresh].filter((e) => e.eventType !== searchParams.get("excludeEventType"))
    if (pathname === "/api/v1/system/event-log") {
      lists.push(searchParams)
      const items = asked.filter((e) => !searchParams.has("severity") || e.severity === searchParams.get("severity"))
      return json(route, { items, hasMore: false, hasPrev: false, totalCount: items.length })
    }
    if (pathname === "/api/v1/system/event-log/stats") {
      stats.push(searchParams)
      const count = (severity: string) => asked.filter((e) => e.severity === severity).length
      return json(route, { total: asked.length, info: count("info"), warning: count("warning"), error: 0, critical: 0 })
    }
    const body = commonAPIResponse(pathname)
    return body === undefined ? route.fulfill({ status: 404, json: { code: "NOT_FOUND", message: "not found" } }) : json(route, body)
  })
  await page.goto("/admin/event-log")
  return { lists, stats, rows: page.locator("tbody tr") }
}

test("the journal leaves token refreshes out, names who did it and what", async ({ page }) => {
  const { lists, stats, rows } = await open(page)
  await expect(rows).toHaveCount(2)
  await expect(rows.nth(0)).toContainText("Вход в систему")
  await expect(rows.nth(0)).toContainText("anna@example.test")
  await expect(rows.nth(1)).toContainText("Предупреждение")
  await expect(rows.nth(1)).toContainText("boris@example.test")
  expect(lists.at(-1)?.get("excludeEventType")).toBe("session.token_refresh")
  expect(stats.at(-1)?.get("excludeEventType")).toBe("session.token_refresh")

  await page.getByRole("button", { name: /Расширенные фильтры/ }).click()
  await page.getByRole("combobox", { name: "Тип события" }).click()
  await page.getByRole("option", { name: "Все типы", exact: true }).click()
  await expect(rows).toHaveCount(3)
  await expect(page.getByRole("button", { name: /^Все\s*3$/ })).toBeVisible()
  expect(lists.at(-1)?.has("excludeEventType")).toBe(false)
  expect(lists.at(-1)?.has("eventType")).toBe(false)

  await page.getByRole("combobox", { name: "Тип события" }).click()
  await page.getByRole("option", { name: "Обновление токена", exact: true }).click()
  await expect.poll(() => lists.at(-1)?.get("eventType")).toBe("session.token_refresh")
})

test("a counter filters the journal and keeps the other counts", async ({ page }) => {
  const { lists, stats, rows } = await open(page)
  const warnings = page.getByRole("button", { name: /^Предупреждения\s*1$/ })
  const all = page.getByRole("button", { name: /^Все\s*2$/ })
  await expect(all).toHaveAttribute("aria-pressed", "true")
  const counted = stats.length
  await warnings.click()
  await expect(warnings).toHaveAttribute("aria-pressed", "true")
  await expect(rows).toHaveCount(1)
  expect(lists.at(-1)?.get("severity")).toBe("warning")
  await expect(all).toBeVisible()
  expect(stats).toHaveLength(counted)
  await warnings.press("Enter")
  await expect(all).toHaveAttribute("aria-pressed", "true")
  await expect(rows).toHaveCount(2)
})
