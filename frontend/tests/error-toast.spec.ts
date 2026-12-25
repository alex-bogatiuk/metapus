import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const meta = {
  key: "currency", name: "Currency", type: "catalog", routePrefix: "currencies",
  presentation: { singular: "Валюта", plural: "Валюты" },
  fields: [
    { name: "name", label: "Наименование", type: "string" }, { name: "code", label: "Код", type: "string" },
    { name: "isoCode", label: "ISO Код", type: "string" }, { name: "symbol", label: "Символ", type: "string" },
    { name: "version", type: "integer", readOnly: true },
  ],
}
const record = { id: ids.token, name: "Рубль", code: "RUB", isoCode: "RUB", symbol: "₽", decimalPlaces: 2, isBase: false, isFolder: false, deletionMark: false, version: 1 }

const errors = (page: Page) => page.locator('[data-sonner-toast][data-type="error"]')
const close = (page: Page) => page.getByRole("button", { name: "Закрыть уведомление" })

test("a notification about an error stays long enough to read, the others leave soon", async ({ page }) => {
  await installSession(page)
  let refused = true
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/meta/entities") return json(route, [meta])
    if (pathname.startsWith("/api/v1/meta/")) return json(route, meta)
    if (pathname === `/api/v1/catalog/currencies/${record.id}`) {
      if (route.request().method() === "GET") return json(route, record)
      return refused
        ? json(route, { code: "VALIDATION_ERROR", message: "Код валюты уже занят. Укажите другой" }, 400)
        : json(route, { ...record, name: "Рубль РФ", version: 2 })
    }
    return json(route, commonAPIResponse(pathname) ?? [])
  })
  await page.goto(`/catalogs/currencies/${record.id}`)
  const save = page.getByRole("button", { name: "Записать", exact: true })
  const failure = errors(page)
  const success = page.locator('[data-sonner-toast][data-type="success"]')

  await page.getByLabel("Наименование").fill("Рубль РФ")
  await save.click()
  await expect(failure).toHaveText("Код валюты уже занят. Укажите другой")
  await page.waitForTimeout(4000)
  await expect(failure).toBeVisible()
  await expect(failure).toHaveCount(0, { timeout: 5000 })

  // The button closes the error sooner; the others have none.
  await save.click()
  await expect(failure).toBeVisible()
  await close(page).click()
  await expect(failure).toHaveCount(0, { timeout: 1500 })

  refused = false
  await save.click()
  await expect(success).toBeVisible()
  await expect(close(page)).toHaveCount(0)
  await expect(success).toHaveCount(0, { timeout: 3000 })
})

/** Opens the import of an empty list and sends it a file the server refuses. */
async function refusedImport(page: Page) {
  await installSession(page)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/meta/entities") return json(route, [meta])
    if (pathname.startsWith("/api/v1/meta/")) return json(route, pathname.endsWith("/filters") ? [] : meta)
    if (pathname.endsWith("/import/preview")) return json(route, { code: "VALIDATION_ERROR", message: "Файл не прочитан" }, 400)
    if (pathname === "/api/v1/catalog/currencies") return json(route, { items: [], totalCount: 0, hasMore: false, hasPrev: false })
    return json(route, commonAPIResponse(pathname) ?? [])
  })
  await page.goto("/catalogs/currencies")
  await page.getByRole("button", { name: "Загрузить из файла", exact: true }).click()
  const dialog = page.getByRole("dialog", { name: /Загрузка из файла/ })
  await dialog.locator('input[type="file"]').setInputFiles({ name: "rates.csv", mimeType: "text/csv", buffer: Buffer.from("x") })
  await expect(errors(page)).toHaveText("Файл не прочитан")
  return dialog
}

test("closing an error over a dialog leaves the dialog open", async ({ page }) => {
  const dialog = await refusedImport(page)
  await close(page).click()
  await expect(errors(page)).toHaveCount(0, { timeout: 1500 })
  await expect(dialog).toBeVisible()
  // A press outside still closes it.
  await page.mouse.click(5, 300)
  await expect(dialog).toHaveCount(0)
})

test.describe("on a phone", () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true })
  test("a tap closes the error and leaves the dialog open", async ({ page }) => {
    const dialog = await refusedImport(page)
    await expect(close(page)).toBeInViewport({ ratio: 1 })
    await close(page).tap()
    await expect(errors(page)).toHaveCount(0, { timeout: 1500 })
    await expect(dialog).toBeVisible()
  })
})

test("closing an error over a side panel leaves the panel open", async ({ page }) => {
  const admin = { ...erpUser, isAdmin: true }
  const role = { id: ids.token, code: "buyer", name: "Закупщик", isSystem: false, userCount: 1 }
  const read = { id: ids.wallet, code: "catalog:probe:read", name: "Пробы: чтение", resource: "probe", action: "read" }
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (route.request().method() !== "GET" && pathname.startsWith("/api/v1/auth/roles")) return json(route, { code: "CONFLICT", message: "Роль изменена" }, 409)
    if (pathname === "/api/v1/auth/roles") return json(route, { items: [role], total: 1 })
    if (pathname === `/api/v1/auth/roles/${role.id}`) return json(route, role)
    if (pathname === "/api/v1/auth/permissions" || pathname.endsWith("/permissions")) return json(route, { items: [read], total: 1 })
    return json(route, commonAPIResponse(pathname, admin) ?? { items: [], total: 0 })
  })
  await page.goto("/admin/access-matrix")
  await page.locator("#main-content").getByRole("columnheader", { name: "Закупщик" }).click()
  const panel = page.getByRole("dialog", { name: "Закупщик" })
  const name = panel.getByPlaceholder("Название роли")
  await name.fill("Закупщик Юг")
  await panel.getByRole("button", { name: /Сохранить|Записать/ }).click()
  await expect(errors(page)).toBeVisible()
  await close(page).click()
  await expect(errors(page)).toHaveCount(0, { timeout: 1500 })
  await expect(name).toHaveValue("Закупщик Юг")
})
