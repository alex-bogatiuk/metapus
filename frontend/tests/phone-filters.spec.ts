import { expect, test, type Page } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const STORAGE_KEY = "metapus-filter-sidebar-collapsed"
const contractMeta = {
  key: "contract", name: "Contract", type: "catalog", routePrefix: "contracts", readPermission: "catalog:contract:read",
  presentation: { singular: "Договор", plural: "Договоры" },
  fields: [{ name: "code", label: "Код", type: "string" }, { name: "name", label: "Наименование", type: "string", required: true }],
}
const contract = { id: "20000000-0000-4000-8000-000000000001", code: "D-1", name: "Договор поставки", version: 1, deletionMark: false }
const invoiceMeta = {
  key: "crypto_invoice", name: "CryptoInvoice", type: "document", routePrefix: "crypto-invoice", readPermission: "document:crypto_invoice:read",
  presentation: { singular: "Инвойс", plural: "Инвойсы" },
  fields: [{ name: "number", label: "Номер", type: "string" }],
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: true, unpost: true, repost: false, copy: true, batchAction: true, batchActionByFilter: true,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
}
const day = "2026-01-02T10:00:00Z"
const invoice = {
  id: "20000000-0000-4000-8000-000000000002", number: "INV-1", date: day, posted: false, deletionMark: false, merchantId: ids.merchant, tokenId: ids.token,
  expectedAmount: "100", receivedAmount: "0", overpaidAmount: "0", status: "pending", statusName: "Ожидает",
  expiresAt: day, description: "", version: 1, createdAt: day, updatedAt: day,
}

/** The list with the panel left open on a computer, and the filters it asked the server for. */
async function open(page: Page, documents = false) {
  const user = { ...erpUser, isAdmin: true }
  await installSession(page, user)
  await page.addInitScript((key) => { if (!localStorage.getItem(key)) localStorage.setItem(key, "false") }, STORAGE_KEY)
  const filters: JsonObject[][] = []
  await page.route("**/api/v1/**", (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/meta/entities") return json(route, [contractMeta, invoiceMeta])
    if (/^\/meta\/.+\/filters$/.test(path)) return json(route, [{ key: "name", label: "Наименование", fieldType: "string" }])
    if (/^\/meta\/contract$/i.test(path)) return json(route, contractMeta)
    if (/^\/meta\/(CryptoInvoice|crypto_invoice)$/.test(path)) return json(route, invoiceMeta)
    if (path === "/document/crypto-invoice") return json(route, { items: [invoice], hasMore: false, hasPrev: false, totalCount: 1 })
    if (path.startsWith("/me/list-views/")) return json(route, [])
    if (path === "/catalog/contracts") {
      filters.push(JSON.parse(searchParams.get("filter") ?? "[]") as JsonObject[])
      return json(route, { items: [contract], hasMore: false, hasPrev: false, totalCount: 1 })
    }
    return json(route, commonAPIResponse(pathname, user) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(documents ? "/documents/crypto-invoices" : "/catalogs/contracts")
  await expect(page.locator("tr[data-row-id]").first()).toBeVisible()
  return filters
}

const panel = (page: Page) => page.getByRole("dialog", { name: "Фильтры", exact: true })
const listWidth = async (page: Page) => (await page.locator("tr[data-row-id]").first().locator("xpath=ancestor::table/..").boundingBox())?.width ?? 0
const stored = (page: Page) => page.evaluate((key) => localStorage.getItem(key), STORAGE_KEY)

test.describe("on a phone", () => {
  test.use({ viewport: { width: 375, height: 760 } })

  test("the filters open over the list and leave it when applied", async ({ page }) => {
    const filters = await open(page)
    // The panel left open on a computer does not take the list's place here.
    await expect(panel(page)).toHaveCount(0)
    const width = await listWidth(page)
    expect(width).toBeGreaterThan(300)

    await page.getByRole("button", { name: "Развернуть панель" }).click()
    await expect(panel(page)).toBeInViewport({ ratio: 1 })
    expect(await listWidth(page)).toBe(width)

    // The dialogs of the panel work from inside it.
    await panel(page).getByRole("button", { name: "Добавить фильтр" }).click()
    const config = page.getByRole("dialog").filter({ hasText: "Наименование" }).last()
    await config.getByText("Наименование", { exact: true }).first().dblclick({ delay: 50 })
    await config.getByRole("button", { name: "Завершить редактирование" }).click()
    await panel(page).getByRole("textbox").fill("постав")
    await panel(page).getByRole("button", { name: "Применить фильтры" }).click()

    await expect(panel(page)).toHaveCount(0)
    await expect.poll(() => JSON.stringify(filters.at(-1))).toContain("постав")
    // The strip beside the list tells that it is filtered.
    await expect(page.getByRole("button", { name: "Развернуть панель" })).toHaveText("1")
    expect(await stored(page)).toBe("false")
  })

  for (const { list, documents } of [{ list: "documents", documents: true }, { list: "a catalog", documents: false }]) {
    test(`the buttons and the search of ${list} fit the screen`, async ({ page }) => {
      await open(page, documents)
      const toolbar = page.locator("[data-list-page] [data-material=workspace]").first()
      const more = toolbar.getByRole("button", { name: "Еще", exact: true })
      const row = page.locator("tr[data-row-id]").first()
      for (const width of [360, 375, 430]) {
        await page.setViewportSize({ width, height: 760 })
        for (const control of [toolbar.getByRole("button", { name: "Обновить", exact: true }), more, toolbar.getByPlaceholder(/^Поиск/)]) {
          await expect(control).toBeInViewport({ ratio: 1 })
        }
        expect(await toolbar.evaluate((el) => el.scrollWidth <= el.clientWidth), `${width}`).toBe(true)
        // Ticking a row brings up its commands and leaves the rows where they are.
        const top = (await row.boundingBox())?.y
        await row.getByRole("checkbox").click()
        await expect(page.getByRole("toolbar", { name: "Команды для выбранных строк" })).toBeInViewport({ ratio: 1 })
        await expect(more).toBeInViewport({ ratio: 1 })
        expect((await row.boundingBox())?.y, `${width}`).toBe(top)
        await row.getByRole("checkbox").click()
      }
      await more.click()
      await expect(page.getByRole("menuitem", { name: "Настройка списка" })).toBeInViewport({ ratio: 1 })
    })
  }

  test("the period picker fits the screen", async ({ page }) => {
    await open(page, true)
    await page.getByRole("button", { name: "Развернуть панель" }).click()
    await panel(page).getByRole("button", { name: "Выбрать период" }).click()
    const picker = page.getByRole("dialog").filter({ hasText: "Прошлый месяц" }).last()
    for (const name of ["Отменить", "Этот год", "Дек"]) await expect(picker.getByRole("button", { name, exact: true })).toBeInViewport({ ratio: 1 })
    await picker.getByRole("button", { name: "Янв", exact: true }).click()
    await picker.getByRole("button", { name: "Мар", exact: true }).click()
    await picker.getByRole("button", { name: "Выбрать", exact: true }).click()
    await expect(picker).toHaveCount(0)
    await expect(panel(page).getByRole("button", { name: /01\.01\.\d{4} – 31\.03\.\d{4}/ })).toBeVisible()
  })

  test("Escape closes the filters, and they stay closed on the next visit", async ({ page }) => {
    await open(page)
    const row = page.locator("tr[data-row-id]").first()
    await row.getByText(contract.name).click()
    const button = page.getByRole("button", { name: "Развернуть панель" })
    await button.click()
    await expect(panel(page)).toBeVisible()
    await page.keyboard.press("Escape")
    await expect(panel(page)).toHaveCount(0)
    // As after any window of the list, the keyboard is back on the current row.
    await expect(row).toBeFocused()
    await button.click()
    await expect(panel(page)).toBeVisible()
    await page.reload()
    await expect(page.locator("tr[data-row-id]").first()).toBeVisible()
    await expect(panel(page)).toHaveCount(0)
  })
})

test("on a computer the panel stays beside the list as it was left", async ({ page }) => {
  await open(page)
  await expect(panel(page)).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Добавить фильтр" })).toBeVisible()
  await page.getByRole("button", { name: "Скрыть панель" }).click()
  expect(await stored(page)).toBe("true")
  await page.reload()
  await expect(page.getByRole("button", { name: "Показать панель" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Развернуть панель" })).toBeVisible()
})
