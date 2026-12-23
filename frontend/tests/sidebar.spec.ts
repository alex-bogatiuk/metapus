import { expect, test } from "@playwright/test"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// The panel's button saves the choice with the user's preferences: a reload,
// or another device, opens the panel as it was left.
test("the side panel stays as the user left it", async ({ page }) => {
  let saved: JsonObject = { sidebarCollapsed: true }
  await installSession(page, { ...erpUser, isAdmin: true })
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/me/preferences") {
      return json(route, { userId: erpUser.id, interface: saved, listFilters: {}, listColumns: {}, dashboardLayout: null, favorites: [], updatedAt: "2026-09-12T00:00:00Z" })
    }
    if (path === "/api/v1/me/preferences/interface") {
      saved = jsonObjectSchema.parse(route.request().postDataJSON())
      return json(route, {})
    }
    return json(route, commonAPIResponse(path, { ...erpUser, isAdmin: true }) ?? [])
  })
  await page.goto("/settings")
  const panel = page.locator("[data-state][data-collapsible]").first()
  await expect(panel).toHaveAttribute("data-state", "collapsed")

  await page.getByRole("button", { name: "Развернуть меню" }).press("Enter")
  await expect(panel).toHaveAttribute("data-state", "expanded")
  await expect.poll(() => saved.sidebarCollapsed).toBe(false)

  await page.reload()
  await expect(panel).toHaveAttribute("data-state", "expanded")
  expect((await page.context().cookies()).map((c) => c.name)).not.toContain("sidebar:state")
})
