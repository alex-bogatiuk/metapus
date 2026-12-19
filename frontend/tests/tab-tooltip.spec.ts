import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, installSession, json } from "./helpers"

const meta = {
  key: "currency", name: "Currency", type: "catalog", routePrefix: "currencies",
  presentation: { singular: "Валюта", plural: "Валюты" },
  fields: [{ name: "name", label: "Наименование", type: "string" }],
}
const listPath = "/catalogs/currencies"
const tab = (page: Page, id: string) => page.locator(`[data-tab-id="${id}"]`)

test.beforeEach(async ({ page }) => {
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path.startsWith("/api/v1/meta/")) return json(route, path.endsWith("/filters") ? [] : meta)
    if (path.includes("list-views")) return json(route, [])
    return json(route, commonAPIResponse(path) ?? { items: [], totalCount: 0, hasMore: false, hasPrev: false })
  })
  await page.goto(listPath)
  await expect(tab(page, listPath)).toHaveAttribute("aria-current", "page")
})

test("clicking a tab before its tooltip appears keeps the tooltip away", async ({ page }) => {
  const tooltip = page.getByRole("tooltip")
  await tab(page, "/").click()
  await expect(tab(page, "/")).toHaveAttribute("aria-current", "page")
  await tab(page, listPath).click()
  await expect(tab(page, listPath)).toHaveAttribute("aria-current", "page")
  // The tooltip's delay is 400 ms; the pointer stays on the clicked tab past it.
  await page.waitForTimeout(800)
  await expect(tooltip).toHaveCount(0)
})

test("a tab's tooltip closes once the pointer moves down to the toolbar it covers", async ({ page }) => {
  const tooltip = page.getByRole("tooltip")
  await tab(page, listPath).hover()
  await expect(tooltip).toHaveText("Валюты")
  const box = (await page.locator('[data-material="floating"]').filter({ has: tooltip }).boundingBox())!
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 5 })
  await expect(tooltip).toHaveCount(0)
})
