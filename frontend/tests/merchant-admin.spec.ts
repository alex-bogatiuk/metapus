import { expect, test, type Page } from "@playwright/test"
import type { MerchantResponse } from "@/configuration/crypto/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json, tokenRecord } from "./helpers"

const merchant: MerchantResponse = {
  id: ids.merchant, code: "M01", name: "Acme", legalName: "Acme", isActive: true,
  kybStatus: "pending", kybStatusName: "Проверка", deletionMark: false, version: 1,
}
const meta = {
  key: "merchant", name: "Merchant", type: "catalog", routePrefix: "merchants",
  presentation: { singular: "Мерчант", plural: "Мерчанты" },
  fields: [{ name: "name", label: "Наименование", type: "string", required: true }],
}

async function setup(page: Page) {
  const user = { ...erpUser, isAdmin: true }
  await installSession(page, user)
  const requests: string[] = []
  await page.route("**/api/v1/**", route => {
    const { pathname, searchParams } = new URL(route.request().url())
    const path = pathname.slice("/api/v1".length)
    requests.push(path)
    if (path === "/meta/entities") return json(route, [meta])
    if (path === "/meta/merchant" || path === "/meta/Merchant") return json(route, meta)
    if (path === "/auth/me/permissions") return json(route, { items: ["catalog:merchant:read", "catalog:merchant:create"] })
    const common = commonAPIResponse(pathname, user)
    if (common !== undefined) return json(route, common)
    if (path === "/catalog/merchants/" + ids.merchant) return json(route, merchant)
    if (path === "/catalog/merchants") {
      const after = searchParams.get("after") === "next"
      const search = searchParams.get("search")
      const other = { ...merchant, id: ids.address, code: "M02", name: "Second" }
      return json(route, {
        items: [after ? other : merchant], totalCount: search ? 1 : 2,
        hasMore: !after && !search, nextCursor: "next", hasPrev: after, prevCursor: "prev",
      })
    }
    if (path === "/catalog/tokens") return json(route, { items: [], totalCount: 0, hasMore: false, hasPrev: false })
    return json(route, { items: [], total: 0 })
  })
  return requests
}

test("merchant access uses the server cursor and resets it when searching", async ({ page }) => {
  await setup(page)
  await page.goto("/admin/merchants")
  await page.getByRole("button", { name: "Далее", exact: true }).click()
  await expect(page.getByRole("button", { name: /Second/ })).toBeVisible()
  await page.getByPlaceholder("Поиск по названию или коду…").fill("Acme")
  await expect(page.getByRole("button", { name: /Acme/ })).toBeVisible()
  await expect(page.getByRole("button", { name: "Далее", exact: true })).toHaveCount(0)
})

test("fee token search reaches entries outside the initial catalog page", async ({ page }) => {
  await setup(page)
  await page.route("**/api/v1/catalog/tokens/lookup?*", route => {
    const search = new URL(route.request().url()).searchParams.get("search")
    const items = search === "TKN" ? [{ id: tokenRecord.id, name: tokenRecord.name, code: tokenRecord.code }] : []
    return json(route, { items, hasMore: false })
  })
  await page.goto("/catalogs/merchants/" + ids.merchant)
  await page.getByRole("button", { name: "Добавить", exact: true }).first().click()
  const token = page.locator("#fee-token")
  await token.click()
  await page.getByPlaceholder("Поиск…", { exact: true }).last().fill("TKN")
  await page.getByRole("option", { name: /Token/ }).click()
  await expect(token).toContainText(tokenRecord.name)
})

test("the standard merchant form loads management panels only for a saved merchant", async ({ page }) => {
  const requests = await setup(page)
  await page.goto("/catalogs/merchants/new")
  await expect(page.getByText("Наименование", { exact: false }).first()).toBeVisible()
  await expect(page.getByText("Тарифы комиссий", { exact: true })).toHaveCount(0)
  expect(requests.some(path => path.startsWith("/merchant-admin/"))).toBe(false)
  await page.goto("/catalogs/merchants/" + ids.merchant)
  for (const label of ["Тарифы комиссий", "Лимиты платежных адресов", "API-ключи мерчанта", "Управление пользователями"]) {
    await expect(page.getByText(label, { exact: true }).first()).toBeVisible()
  }
})
