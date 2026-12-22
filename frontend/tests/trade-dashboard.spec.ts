import { minorUnitsSchema } from "@/lib/money"
import { expect, test, type Page } from "@playwright/test"
import type { CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { JsonValue } from "@/lib/json-value"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

// The dashboard is for everyone who may see one of its widgets, not only
// the administrator: each widget is shown by its right. The trade widgets
// count on the server (review #40): «Заказы в работе» is the server's count
// of open and working orders, and opens them as a board.
const order = (n: number, status: string): CustomerOrderResponse => ({
  id: `20000000-0000-4000-8000-${String(n).padStart(12, "0")}`, version: 1, deletionMark: false, posted: true, postedVersion: 1,
  number: `ЗК-${String(n).padStart(3, "0")}`, date: "2026-12-10T09:00:00Z", customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", totalAmount: minorUnitsSchema.parse("0"), status,
})

async function open(page: Page, permissions: string[], count: number | null = 7) {
  const lists: URL[] = []
  await installSession(page, erpUser)
  await page.route("**/api/v1/**", (route) => {
    const url = new URL(route.request().url())
    if (url.pathname === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
    if (url.pathname === "/api/v1/me/preferences") return json(route, { ...commonAPIResponse(url.pathname, erpUser), dashboardLayout: null })
    if (url.pathname === "/api/v1/document/customer-order") {
      lists.push(url)
      const filtered = url.searchParams.has("filter")
      const items = filtered ? [order(1, "in_progress")] : [order(3, "completed"), order(2, "in_progress"), order(1, "open")]
      return json(route, { items, hasMore: filtered, hasPrev: false, totalCount: filtered ? count : 3, ...(filtered ? { nextCursor: "c" } : {}) })
    }
    return json(route, commonAPIResponse(url.pathname, erpUser) ?? [])
  })
  await page.goto("/")
  return { lists }
}

const widget = (page: Page, type: string) => page.locator(`[data-widget-type="${type}"]`)

test("a manager sees the orders the server counts and opens them as a board", async ({ page }) => {
  const { lists } = await open(page, ["document:customer_order:read"])
  const kpi = widget(page, "trade-orders-kpi")
  await expect(kpi).toContainText("Заказы в работе")
  await expect(kpi).toContainText("7")
  const counted = lists.find((url) => url.searchParams.has("filter"))!
  expect(JSON.parse(counted.searchParams.get("filter")!)).toEqual([{ field: "status", operator: "in", value: ["open", "in_progress"] }])
  expect(counted.searchParams.get("limit")).toBe("1")
  await expect(widget(page, "trade-recent-orders")).toContainText("ЗК-003")
  await expect(page.getByText("Обзор доступен администратору системы")).toHaveCount(0)

  // «Обновить» reads every widget again, not only the administrator's.
  const before = lists.length
  await page.getByRole("button", { name: "Обновить", exact: true }).click()
  await expect.poll(() => lists.length).toBeGreaterThanOrEqual(before + 2)

  await kpi.getByRole("link", { name: /Открыть: Заказы в работе/ }).click()
  await expect(page).toHaveURL(/\/documents\/customer-orders\?view=kanban$/, { timeout: 30_000 })
})

test("an order count the server does not give is not shown as one", async ({ page }) => {
  await open(page, ["document:customer_order:read"], null)
  const kpi = widget(page, "trade-orders-kpi")
  await expect(kpi).toContainText("Заказы в работе")
  await expect(kpi).not.toContainText(/\b1\b/)
})

test("a user who may see no widget has no dashboard and reads nothing", async ({ page }) => {
  const { lists } = await open(page, ["catalog:item:read"])
  await expect(page.getByText("Нет доступных виджетов")).toBeVisible()
  await expect(page.locator("[data-widget-type]")).toHaveCount(0)
  expect(lists).toEqual([])
})
