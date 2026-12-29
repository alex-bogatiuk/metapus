import { expect, test, type Page } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type { DocumentCapabilities } from "../types/metadata"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const id = (n: number) => `20000000-0000-4000-8000-${String(n).padStart(12, "0")}`
const day = "2026-01-02T10:00:00Z"
const none: DocumentCapabilities = {
  list: true, read: true, create: false, update: false, delete: false, setDeletionMark: false,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const all: DocumentCapabilities = { ...none, create: true, update: true, setDeletionMark: true, post: true, unpost: true, batchAction: true, batchActionByFilter: true }
const invoiceMeta = {
  key: "crypto_invoice", name: "CryptoInvoice", type: "document", routePrefix: "crypto-invoice", readPermission: "document:crypto_invoice:read",
  presentation: { singular: "Инвойс", plural: "Инвойсы" },
  fields: [{ name: "number", label: "Номер", type: "string" }, { name: "description", label: "Комментарий", type: "string" }],
}
const contractMeta = {
  key: "contract", name: "Contract", type: "catalog", routePrefix: "contracts", readPermission: "catalog:contract:read",
  presentation: { singular: "Договор", plural: "Договоры" },
  fields: [{ name: "code", label: "Код", type: "string" }, { name: "name", label: "Наименование", type: "string", required: true }],
}
const invoice = (n: number, state: { posted?: boolean; deletionMark?: boolean } = {}) => ({
  id: id(n), number: `INV-${n}`, date: day, posted: false, deletionMark: false, merchantId: ids.merchant, tokenId: ids.token,
  expectedAmount: "100", receivedAmount: "0", overpaidAmount: "0", status: "pending", statusName: "Ожидает",
  expiresAt: day, description: `Комментарий ${n}`, version: 1, createdAt: day, updatedAt: day, ...state,
})

interface Options {
  capabilities?: DocumentCapabilities
  permissions?: string[]
  hasMore?: boolean
}

async function open(page: Page, url: string, rows: JsonObject[], options: Options = {}) {
  const admin = !options.permissions
  const user = { ...erpUser, isAdmin: admin }
  await installSession(page, user)
  const sent: { path: string; body: JsonObject }[] = []
  const filters: JsonObject[][] = []
  let items = rows
  const meta = { ...invoiceMeta, capabilities: options.capabilities ?? all }
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions" && options.permissions) return json(route, { items: options.permissions })
    if (path === "/meta/entities") return json(route, [meta, contractMeta])
    if (/^\/meta\/.+\/filters$/.test(path)) return json(route, [
      { key: "number", label: "Номер", fieldType: "string" }, { key: "name", label: "Наименование", fieldType: "string" }])
    if (path === "/meta/CryptoInvoice" || path === "/meta/crypto_invoice") return json(route, meta)
    if (/^\/meta\/contract$/i.test(path)) return json(route, contractMeta)
    if (path.startsWith("/me/list-views/")) return json(route, [])
    if (request.method() === "POST" && (path.endsWith("/batch-action") || path.endsWith("/deletion-mark"))) {
      const body = request.postDataJSON() as JsonObject
      sent.push({ path, body })
      if (path.endsWith("/deletion-mark")) {
        items = items.filter((row) => !path.includes(String(row.id)))
        return json(route, { success: true, message: "deletion mark updated" })
      }
      const results = (body.ids as string[]).map((rowId) => ({ id: rowId, success: true }))
      return json(route, { results, total: results.length, success: results.length, failed: 0 })
    }
    if (path === "/document/crypto-invoice" || path === "/catalog/contracts") {
      filters.push(JSON.parse(searchParams.get("filter") ?? "[]") as JsonObject[])
      return json(route, { items, hasMore: !!options.hasMore, hasPrev: false, totalCount: options.hasMore ? null : items.length, ...(options.hasMore ? { nextCursor: "c1" } : {}) })
    }
    return json(route, commonAPIResponse(pathname, user) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(url)
  await expect(page.locator("tr[data-row-id]").first()).toBeVisible()
  return { sent, filters }
}

const invoices = "/documents/crypto-invoices"
const bar = (page: Page) => page.getByRole("toolbar", { name: "Команды для выбранных строк" })
const tick = (page: Page, n: number) => page.locator(`tr[data-row-id="${id(n)}"]`).getByRole("checkbox").click()
const names = (page: Page) => bar(page).getByRole("button").evaluateAll((buttons) => buttons.map((b) => b.getAttribute("aria-label") ?? ""))

test("ticked documents bring up their commands in place of the list's buttons", async ({ page }) => {
  const { sent } = await open(page, invoices, [invoice(1), invoice(2, { posted: true }), invoice(3)])
  await expect(bar(page)).toHaveCount(0)
  const first = page.locator("tr[data-row-id]").first()
  const top = (await first.boundingBox())?.y

  await tick(page, 1)
  await expect(bar(page)).toContainText("Выбрано: 1")
  expect(await names(page)).toEqual(["", "Провести", "Пометить на удаление"])
  await expect(page.getByRole("link", { name: "Создать", exact: true })).toHaveCount(0)
  // The rows stay under the pointer.
  expect((await first.boundingBox())?.y).toBe(top)

  // A command that concerns only some of the ticked rows says how many.
  await tick(page, 2)
  expect(await names(page)).toEqual(["", "Провести", "Отменить проведение (1)", "Пометить на удаление"])
  await bar(page).getByRole("button", { name: "Провести", exact: true }).click()
  await expect.poll(() => sent).toEqual([{ path: "/document/crypto-invoice/batch-action", body: { ids: [id(1), id(2)], action: "post" } }])
  await expect(page.getByText("Проведено: 2", { exact: true })).toBeVisible()

  await bar(page).getByRole("button", { name: /Очистить выбор/ }).click()
  await expect(bar(page)).toHaveCount(0)
  await expect(page.getByRole("link", { name: "Создать", exact: true })).toBeVisible()
})

test("the tab alone names the list, and ticking a row moves nothing at any width", async ({ page }) => {
  await open(page, invoices, [invoice(1), invoice(2, { posted: true })])
  const heading = page.getByRole("heading", { level: 1 })
  await expect(heading).toHaveText(invoiceMeta.presentation.plural)
  // On a phone the rows are cards: phone-cards.spec.ts.
  for (const width of [1440, 1100, 900, 768]) {
    await page.setViewportSize({ width, height: 800 })
    // Kept for a screen reader; the commands start at the left edge.
    expect((await heading.boundingBox())!.width, `${width}`).toBe(1)
    const toolbar = page.locator("[data-list-page] [data-material=workspace]").first()
    const create = page.getByRole("link", { name: "Создать", exact: true })
    expect((await create.boundingBox())!.x - (await toolbar.boundingBox())!.x, `${width}`).toBe(16)
    if (width > 768) expect(await toolbar.evaluate((el) => el.scrollWidth <= el.clientWidth), `${width}`).toBe(true)
    const first = page.locator("tr[data-row-id]").first()
    const top = (await first.boundingBox())?.y
    await tick(page, 1)
    await expect(bar(page)).toBeVisible()
    expect((await first.boundingBox())?.y, `${width}`).toBe(top)
    await tick(page, 1)
    await expect(bar(page)).toHaveCount(0)
  }
  // The tab of a phone is too narrow for a long name.
  await page.setViewportSize({ width: 375, height: 700 })
  await expect.poll(async () => (await heading.boundingBox())!.width).toBeGreaterThan(300)
  expect(await heading.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
})

test("the bar offers only what the person may do", async ({ page }) => {
  await open(page, invoices, [invoice(1), invoice(2, { posted: true })], { permissions: ["document:crypto_invoice:read", "document:crypto_invoice:post"] })
  await tick(page, 1)
  await tick(page, 2)
  await expect(bar(page)).toBeVisible()
  expect(await names(page)).toEqual(["", "Провести"])
  await page.getByRole("cell", { name: "INV-2", exact: true }).click({ button: "right" })
  await expect(page.getByRole("menuitem", { name: "Провести (2)" })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: /удален|Отменить/ })).toHaveCount(0)
})

test("a selection without commands leaves the list's buttons alone", async ({ page }) => {
  await open(page, invoices, [invoice(1)], { capabilities: { ...none, create: true } })
  await tick(page, 1)
  await expect(page.getByText(/^Выбрано 1$/)).toBeVisible()
  await expect(bar(page)).toHaveCount(0)
  await expect(page.getByRole("link", { name: "Создать", exact: true })).toBeVisible()
})

test("everything matching the filter is ticked: the commands ask before they run", async ({ page }) => {
  const { sent } = await open(page, invoices, Array.from({ length: 100 }, (_, i) => invoice(i + 1)), { hasMore: true })
  const asked: string[] = []
  page.on("dialog", (dialog) => { asked.push(dialog.message()); void dialog.dismiss() })
  await page.getByRole("checkbox", { name: "Выбрать все строки" }).click()
  await page.getByRole("button", { name: "Выбрать все по отбору", exact: true }).click()
  await expect(bar(page)).toContainText("Все: по отбору")
  expect(await names(page)).toEqual(["", "Провести", "Отменить проведение", "Пометить на удаление", "Снять пометку удаления"])
  await bar(page).getByRole("button", { name: "Провести", exact: true }).click()
  expect(asked).toEqual([expect.stringContaining("все доступные документы по текущему отбору")])
  expect(sent).toEqual([])
})

test("catalog items marked from the bar leave the list and the selection", async ({ page }) => {
  const rows = [1, 2, 3].map((n) => ({ id: id(n), code: `CT-${n}`, name: `Договор ${n}`, version: 1, deletionMark: false, attributes: {} }))
  const { sent } = await open(page, "/catalogs/contracts", rows)
  await tick(page, 1)
  await tick(page, 3)
  await bar(page).getByRole("button", { name: "Пометить на удаление", exact: true }).click()
  await expect.poll(() => sent.map((s) => s.path).sort()).toEqual([1, 3].map((n) => `/catalog/contracts/${id(n)}/deletion-mark`))
  await expect(page.locator("tr[data-row-id]")).toHaveCount(1)
  await expect(bar(page)).toHaveCount(0)
  await expect(page.getByText(/^Выбрано/)).toHaveCount(0)
})

test("the cell's menu filters the list by its value", async ({ page }) => {
  const { filters } = await open(page, invoices, [invoice(1), invoice(2)])
  await page.getByRole("cell", { name: "INV-2", exact: true }).click({ button: "right" })
  await page.getByRole("menuitem", { name: "Отобрать: Номер — INV-2" }).click()
  await expect.poll(() => filters.at(-1)).toEqual([{ field: "number", fieldType: "string", operator: "eq", value: "INV-2" }])
  // The condition is in the filter panel, where it can be changed or removed.
  await expect(page.getByRole("textbox").and(page.locator('input[value="INV-2"]'))).toBeVisible()

  // A column that has no filter field offers none.
  await page.getByRole("cell", { name: "Ожидает", exact: true }).first().click({ button: "right" })
  await expect(page.getByRole("menuitem", { name: /Провести/ })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: /^Отобрать/ })).toHaveCount(0)
})

test("a list without commands still has the filter by value, and no empty menu", async ({ page }) => {
  await open(page, invoices, [invoice(1)], { capabilities: none })
  await page.getByRole("cell", { name: "Ожидает", exact: true }).click({ button: "right" })
  await expect(page.getByRole("menu")).toHaveCount(0)
  await page.getByRole("cell", { name: "INV-1", exact: true }).click({ button: "right" })
  await expect(page.getByRole("menuitem")).toHaveText(["Отобрать: Номер — INV-1"])
})

test("the commands fit the toolbar at any width and the arrows still work after clearing", async ({ page }) => {
  await open(page, invoices, [invoice(1), invoice(2, { posted: true }), invoice(3, { deletionMark: true })])
  await page.getByRole("checkbox", { name: "Выбрать все строки" }).click()
  await expect(bar(page).getByRole("button")).toHaveCount(5)
  const search = page.getByPlaceholder(/^Поиск/)
  let labelled = 0
  for (const width of [900, 1024, 1180, 1280, 1366, 1440, 1600, 1920]) {
    await page.setViewportSize({ width, height: 800 })
    const more = page.getByRole("button", { name: "Еще", exact: true })
    await expect.poll(async () => {
      const [last, menu, input] = [await bar(page).getByRole("button").last().boundingBox(), await more.boundingBox(), await search.boundingBox()]
      if (!last || !menu || !input) return false
      // In a narrow window the search has the line under the commands to itself.
      const clear = width === 900 ? last.y + last.height <= input.y && last.x + last.width <= width : last.x + last.width <= input.x
      return clear && input.x + input.width <= menu.x && menu.x + menu.width <= width
    }, { message: `width ${width}` }).toBe(true)
    labelled = await bar(page).locator("button > span:not(.sr-only):visible").count()
  }
  // On a wide screen every command shows its label.
  expect(labelled).toBe(4)

  await bar(page).getByRole("button", { name: /Очистить выбор/ }).click()
  await page.keyboard.press("ArrowDown")
  await expect(page.locator('tr[data-focused="true"]')).toHaveCount(1)
})
