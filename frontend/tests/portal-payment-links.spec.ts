import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, ids, installPortalSession, json, portalOwner } from "./helpers"
import type { CreatePaymentLinkRequest, PortalCurrencyItem, PortalPaymentLinkItem } from "../configuration/crypto/types/generated/http-contracts"

const daiToken = "10000000-0000-4000-8000-000000000098"

function currency(tokenId: string, symbol: string, decimalPlaces: number): PortalCurrencyItem {
  return { tokenId, symbol, networkId: ids.network, network: "TRON Nile", count: 0, totalMinor: "0", invoiceSharePct: "0.00", decimalPlaces }
}

function link(description: string, amount: string, symbol: string, decimalPlaces: number): PortalPaymentLinkItem {
  return {
    id: `link-${description}`, publicRef: `pl_${description}`, amount, symbol, network: "TRON Nile", decimalPlaces, description,
    reusable: false, maxUses: 1, currentUses: 0, status: "active", ttlMinutes: 60, payUrl: `https://pay.example/${description}`,
    createdAt: "2026-12-25T10:00:00Z",
  }
}

async function setup(page: Page, role: number) {
  await installPortalSession(page)
  const sent: CreatePaymentLinkRequest[] = []
  await page.route("**/api/v1/**", route => json(route, commonAPIResponse(new URL(route.request().url()).pathname, portalOwner) ?? { items: [] }))
  await page.route("**/portal/v1/**", route => {
    const { pathname } = new URL(route.request().url())
    if (pathname.endsWith("/merchants")) return json(route, { items: [{ id: ids.merchant, name: "Acme", code: "ACME", role, networkAccess: "allow" }] })
    if (pathname.endsWith("/currencies")) return json(route, { items: [currency(ids.token, "USDT", 6), currency(daiToken, "DAI", 18)] })
    if (pathname.endsWith("/payment-links")) {
      if (route.request().method() === "POST") {
        sent.push(route.request().postDataJSON())
        return json(route, { object: "payment_link", id: ids.adjustment, publicRef: "pl_new", payUrl: "https://pay.example/new" }, 201)
      }
      return json(route, { items: [link("usdt", "50000000", "USDT", 6), link("dai", "50000000000000000001", "DAI", 18)], total: 2 })
    }
    return json(route, { items: [] })
  })
  return sent
}

async function pick(page: Page, index: number, option: RegExp) {
  await page.getByRole("dialog").getByRole("combobox").nth(index).click()
  await page.getByRole("option", { name: option }).click()
}

test("payment links show and take amounts in units of the token", async ({ page }) => {
  const sent = await setup(page, 1)
  await page.goto("/portal/payment-links")

  await expect(page.getByRole("row").filter({ hasText: "pl_usdt" }).getByRole("cell").nth(1)).toHaveText("50 USDT")
  await expect(page.getByRole("row").filter({ hasText: "pl_dai" }).getByRole("cell").nth(1)).toHaveText("50.000000000000000001 DAI")

  await page.getByRole("button", { name: "Создать ссылку" }).click()
  const dialog = page.getByRole("dialog")
  const amount = dialog.getByLabel("Сумма", { exact: true })
  const create = dialog.getByRole("button", { name: "Создать", exact: true })
  await amount.fill("10,1234567")
  await expect(create).toBeDisabled()
  await pick(page, 0, /TRON Nile/)

  // The same amount is fine for a token of 18 decimal places and too precise for one of 6.
  await pick(page, 1, /DAI/)
  await expect(create).toBeEnabled()
  await pick(page, 1, /USDT/)
  await expect(amount).toHaveAccessibleDescription("Знаков после запятой должно быть не больше 6")
  await expect(create).toBeDisabled()
  await amount.fill("0")
  await expect(amount).toHaveAccessibleDescription("Сумма должна быть больше нуля")
  await amount.fill("1e5")
  await expect(amount).toHaveAccessibleDescription("Введите сумму числом, например 10.50")

  await amount.fill("50,5")
  await expect(amount).toHaveAccessibleDescription("Точность USDT: 6 знаков после запятой")
  await create.click()
  await expect(page.getByText("https://pay.example/new")).toBeVisible()
  expect(sent).toEqual([expect.objectContaining({ tokenId: ids.token, amount: "50.5" })])
})

test("API keys page explains who can open it", async ({ page }) => {
  await setup(page, 2)
  await page.goto("/portal/developers/keys")
  await expect(page.getByText("API-ключи доступны только владельцу мерчанта", { exact: true })).toBeVisible()
})
