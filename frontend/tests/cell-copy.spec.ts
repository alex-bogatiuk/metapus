import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, counterpartyMeta, ids, installSession, json } from "./helpers"

const meta = {
  key: "currency", name: "Currency", type: "catalog", routePrefix: "currencies",
  presentation: { singular: "Валюта", plural: "Валюты" },
  fields: [
    { name: "name", label: "Наименование", type: "string" },
    { name: "code", label: "Код", type: "string" },
    { name: "version", type: "integer", readOnly: true },
  ],
}
const row = { id: ids.token, name: "PayPal USD", code: "PYUSD", isoCode: "PYUSD", symbol: "$", decimalPlaces: 6, isBase: false, isFolder: false, deletionMark: false, version: 1 }

async function setup(page: Page) {
  await installSession(page)
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"])
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path.startsWith("/api/v1/meta/") && path.endsWith("/filters")) return json(route, [])
    if (path.startsWith("/api/v1/meta/")) return json(route, meta)
    const common = commonAPIResponse(path)
    if (common !== undefined) return json(route, common)
    if (path === "/api/v1/catalog/currencies") return json(route, { items: [row], totalCount: 1, hasMore: false, hasPrev: false })
    if (path.includes("list-views")) return json(route, [])
    return json(route, { items: [], total: 0 })
  })
  await page.goto("/catalogs/currencies")
  await page.evaluate(() => navigator.clipboard.writeText("before"))
}

const clipboard = (page: Page) => page.evaluate(() => navigator.clipboard.readText())
const nameCell = (page: Page) => page.locator(`[data-row-id="${ids.token}"] td[data-column-key="name"]`)

test("Cmd/Ctrl+C copies the current list cell like 1C", async ({ page }) => {
  await setup(page)
  await nameCell(page).click()
  await expect(nameCell(page)).toHaveAttribute("data-current-cell", "true")
  await page.keyboard.press("ControlOrMeta+c")
  await expect.poll(() => clipboard(page)).toBe("PayPal USD")
})

test("a text selection keeps the native copy", async ({ page }) => {
  await setup(page)
  await nameCell(page).click()
  await nameCell(page).locator("span").evaluate(span => {
    const range = document.createRange()
    range.setStart(span.firstChild!, 0)
    range.setEnd(span.firstChild!, 6)
    document.getSelection()!.removeAllRanges()
    document.getSelection()!.addRange(range)
  })
  await page.keyboard.press("ControlOrMeta+c")
  await expect.poll(() => clipboard(page)).toBe("PayPal")
})

test("copying inside a search field is not taken over by the list", async ({ page }) => {
  await setup(page)
  await nameCell(page).click()
  const search = page.getByPlaceholder("Поиск (Ctrl+F)")
  await search.fill("query")
  await search.selectText()
  await page.keyboard.press("ControlOrMeta+c")
  await expect.poll(() => clipboard(page)).toBe("query")
})

test("a catalog's enum values are plain text that fits its column and hints when the column cuts it", async ({ page }) => {
  await installSession(page)
  const partner = { id: ids.merchant, name: "АО Партнёр", code: "CP", type: "both", legalForm: "company", inn: "7700000202", isFolder: false, deletionMark: false, version: 1 }
  const filters = counterpartyMeta.fields.map(({ name, type, ...field }) => ({ ...field, key: name, fieldType: type }))
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [counterpartyMeta])
    if (path.startsWith("/api/v1/meta/")) return json(route, path.endsWith("/filters") ? filters : counterpartyMeta)
    const common = commonAPIResponse(path)
    if (common !== undefined) return json(route, common)
    if (path === "/api/v1/catalog/counterparties") return json(route, { items: [partner], totalCount: 1, hasMore: false, hasPrev: false })
    if (path.includes("list-views")) return json(route, [])
    return json(route, { items: [], total: 0 })
  })
  await page.goto("/catalogs/counterparties")
  const cell = page.locator(`[data-row-id="${partner.id}"] td[data-column-key="type"]`)
  const text = cell.getByText("Покупатель и Поставщик", { exact: true })
  await expect(text).toHaveCSS("border-top-width", "0px")
  await expect(text).not.toHaveAttribute("data-overflow")
  await text.hover()
  await expect(text).toHaveAttribute("title", "")

  const edge = page.locator('th:has-text("Тип") .cursor-col-resize')
  const box = (await edge.boundingBox())!
  await page.mouse.move(box.x + 2, box.y + 10)
  await page.mouse.down()
  await page.mouse.move(box.x - 78, box.y + 10, { steps: 4 })
  await page.mouse.up()
  await expect(text).toHaveAttribute("data-overflow", "true")
  await text.hover()
  await expect(text).toHaveAttribute("title", "Покупатель и Поставщик")
})
