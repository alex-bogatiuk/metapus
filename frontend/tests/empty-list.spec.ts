import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// A list without a single record says what it is for and offers the first one,
// as far as the user's rights go.
const about = "Покупатели, поставщики и другие компании."
const counterparty = {
  key: "counterparty", name: "Counterparty", type: "catalog", routePrefix: "counterparties", readPermission: "catalog:counterparty:read",
  presentation: { singular: "Контрагент", plural: "Контрагенты", genitivePlural: "контрагентов", description: about },
  fields: [{ name: "name", label: "Наименование", type: "string" }],
}
const invoice = {
  key: "crypto_invoice", name: "CryptoInvoice", type: "document", routePrefix: "crypto-invoice", readPermission: "document:crypto_invoice:read",
  presentation: { singular: "Инвойс", plural: "Инвойсы", genitivePlural: "инвойсов", description: "Счета на оплату криптовалютой." },
  fields: [{ name: "number", label: "Номер", type: "string" }],
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true, post: true, unpost: true, repost: false, copy: false,
    batchAction: false, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
}

async function open(page: Page, meta: typeof counterparty | typeof invoice, url: string, permissions?: string[]) {
  const user = { ...erpUser, isAdmin: !permissions }
  await installSession(page, user)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: permissions ?? [] })
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path === `/api/v1/meta/${meta.key}` || path === `/api/v1/meta/${meta.name}`) return json(route, meta)
    if (/^\/api\/v1\/meta\/.+\/filters$/.test(path) || path.startsWith("/api/v1/me/list-views/")) return json(route, [])
    return json(route, commonAPIResponse(path, user) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(url)
}

const list = (page: Page) => page.locator("[data-list-page] [data-radix-scroll-area-viewport]").first()
const nothing = (page: Page) => list(page).getByText("Здесь пока нет контрагентов", { exact: true })
const create = (page: Page) => list(page).getByRole("link", { name: "Создать", exact: true })
const load = (page: Page) => list(page).getByRole("button", { name: "Загрузить из файла", exact: true })

test("an empty catalog says what it is for, opens a new record and loads a file", async ({ page }) => {
  await open(page, counterparty, "/catalogs/counterparties")
  await expect(nothing(page)).toBeVisible()
  await expect(list(page).getByText(about)).toBeVisible()
  await load(page).click()
  await expect(page.getByRole("dialog")).toContainText("Контрагенты")
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await create(page).click()
  await expect(page).toHaveURL("/catalogs/counterparties/new")
})

test("a search that finds nothing offers to drop it, not to create", async ({ page }) => {
  await open(page, counterparty, "/catalogs/counterparties")
  await expect(create(page)).toBeVisible()
  await page.getByPlaceholder(/^Поиск/).fill("нет такого")
  await expect(list(page).getByText("По этим условиям ничего не найдено")).toBeVisible()
  await expect(create(page)).toHaveCount(0)
  await expect(load(page)).toHaveCount(0)
  await expect(list(page).getByText(about)).toHaveCount(0)
  await list(page).getByRole("button", { name: "Сбросить поиск и отбор" }).click()
  await expect(create(page)).toBeVisible()
})

test("an empty document list has nothing to load from a file", async ({ page }) => {
  await open(page, invoice, "/documents/crypto-invoices")
  await expect(list(page).getByText("Здесь пока нет инвойсов", { exact: true })).toBeVisible()
  await expect(list(page).getByText("Счета на оплату криптовалютой.")).toBeVisible()
  await expect(create(page)).toBeVisible()
  await expect(load(page)).toHaveCount(0)
})

for (const { rights, creates } of [{ rights: ["read"], creates: 0 }, { rights: ["read", "create"], creates: 1 }]) {
  test(`with the rights ${rights.join(" and ")} an empty list offers only what they allow`, async ({ page }) => {
    await open(page, counterparty, "/catalogs/counterparties", rights.map((action) => `catalog:counterparty:${action}`))
    await expect(list(page).getByText(about)).toBeVisible()
    await expect(create(page)).toHaveCount(creates)
    await expect(load(page)).toHaveCount(0)
    // A load creates and updates: without both rights the menu has no such command either.
    await page.getByRole("button", { name: "Еще", exact: true }).click()
    await expect(page.getByRole("menuitem", { name: "Настройка списка" })).toBeVisible()
    await expect(page.getByRole("menuitem", { name: /Загрузить из файла/ })).toHaveCount(0)
  })
}

test("on a phone the explanation and both buttons fit the screen", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 740 })
  await open(page, counterparty, "/catalogs/counterparties")
  for (const item of [list(page).getByText(about), create(page), load(page)]) await expect(item).toBeInViewport({ ratio: 1 })
})
