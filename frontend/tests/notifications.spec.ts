import { expect, test, type Page, type WebSocketRoute } from "@playwright/test"
import type { NotificationResponse } from "../types/notification"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const notification = (id: string, title: string): NotificationResponse => ({
  id, userId: ids.user, title, message: "Подробности", severity: "info", isRead: false,
  version: 1, deletionMark: false, attributes: {}, createdAt: "2026-12-01T10:00:00Z", updatedAt: "2026-12-01T10:00:00Z",
} as NotificationResponse)

async function setup(page: Page, unread: number) {
  await installSession(page)
  let items = Array.from({ length: unread }, (_, i) => notification(`10000000-0000-4000-8000-0000000001${String(i).padStart(2, "0")}`, `Уведомление ${i + 1}`))
  let socket: WebSocketRoute | undefined
  await page.routeWebSocket(/\/api\/v1\/ws/, ws => { socket = ws })
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: [] })
    if (path === "/api/v1/auth/ws-ticket") return json(route, { ticket: "e2e-ticket" })
    if (path === "/api/v1/system/notifications") return json(route, { items, unreadCount: items.filter(n => !n.isRead).length })
    if (path.startsWith("/api/v1/system/notifications/")) { items = items.map(n => ({ ...n, isRead: true })); return json(route, {}) }
    const common = commonAPIResponse(path)
    return json(route, common ?? { items: [], nextCursor: null })
  })
  await page.goto("/notifications")
  return {
    connected: () => socket !== undefined,
    push: (item: NotificationResponse) => { items = [item, ...items]; socket!.send(JSON.stringify({ type: "notification", payload: item, time: 1 })) },
  }
}

test("the user menu shows the unread number, a new message raises it and reading clears it", async ({ page }) => {
  const server = await setup(page, 2)
  const user = page.getByRole("button", { name: new RegExp(erpUser.fullName) })
  const badge = page.locator("[data-unread-badge]").filter({ visible: true })
  await expect(badge).toHaveText("2")
  await expect(user).toHaveAccessibleName(/непрочитанных уведомлений: 2/)
  await expect(page.locator("header").getByRole("button", { name: /^Уведомления/ })).toHaveCount(0)

  await expect.poll(server.connected).toBe(true)
  server.push(notification(ids.outflow, "Новое сообщение"))
  await expect(badge).toHaveText("3")

  await user.click()
  await page.getByRole("menuitem", { name: /Уведомления/ }).click()
  const panel = page.getByRole("dialog", { name: "Уведомления" })
  await expect(panel.getByText("Новое сообщение")).toBeVisible()
  await panel.getByRole("button", { name: "Прочитать все" }).click()
  await expect(badge).toHaveCount(0)
  await page.keyboard.press("Escape")
  await expect(panel).toHaveCount(0)
  await expect(user).toHaveAccessibleName(/^(?!.*непрочитанных)/)
})

test("on a phone the menu button carries the number and the panel replaces the menu", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await setup(page, 2)
  const menu = page.getByRole("button", { name: "Меню, непрочитанных уведомлений: 2" })
  await expect(menu).toBeVisible()
  await expect(page.locator("header [data-unread-badge]")).toHaveText("2")

  await menu.click()
  await page.getByRole("button", { name: new RegExp(erpUser.fullName) }).click()
  await page.getByRole("menuitem", { name: /Уведомления/ }).click()
  await expect(page.getByRole("dialog", { name: "Уведомления" })).toBeVisible()
  await expect(page.getByRole("dialog")).toHaveCount(1)
  await expect(page.getByRole("dialog").getByText("Уведомление 1")).toBeVisible()
})
