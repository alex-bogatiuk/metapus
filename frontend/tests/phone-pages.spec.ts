import { expect, test } from "@playwright/test"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

test.use({ viewport: { width: 390, height: 760 } })

for (const { path, button } of [
  { path: "/admin/users", button: "Создать пользователя" },
  { path: "/admin/event-log", button: "Обновить" },
  { path: "/admin/worker-jobs", button: "Обновить" },
  { path: "/admin/marked-objects", button: "Удалить (0)" },
  { path: "/admin/find-references", button: "Найти" },
]) {
  test(`${path} keeps «${button}» on the screen of a phone`, async ({ page }) => {
    await installSession(page, { ...erpUser, isAdmin: true })
    await page.route("**/api/v1/**", (route) => {
      const url = new URL(route.request().url()).pathname
      if (url === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin", "event_log:read", "worker_job:read"] })
      if (url.startsWith("/api/v1/system/marked-objects")) return json(route, { items: [], total: 0, selected: 0, deletable: 0, blocked: 0, truncated: false })
      if (url === "/api/v1/system/event-log") return json(route, { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
      if (url === "/api/v1/system/event-log/stats") return json(route, { total: 0, info: 0, warning: 0, error: 0, critical: 0 })
      if (url === "/api/v1/system/worker-jobs") return json(route, { items: [], hasMore: false, totalCount: 0 })
      if (url === "/api/v1/system/worker-jobs/stats") return json(route, { total: 0, success: 0, error: 0, avgDuration: 0 })
      const body = commonAPIResponse(url)
      return body === undefined ? route.fulfill({ status: 404, json: { code: "NOT_FOUND", message: "not found" } }) : json(route, body)
    })
    await page.goto(path)
    await expect(page.locator("#main-content").getByRole("button", { name: button, exact: true })).toBeInViewport({ ratio: 1 })
  })
}
