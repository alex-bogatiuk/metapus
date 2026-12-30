import type { Locator, Page, Route } from "@playwright/test"
import type { EntityMetadata } from "../lib/schemas/metadata"
import type { AuthUserResponse } from "../types/auth"
import type { SystemSettings } from "../types/settings"

export const systemSettings: SystemSettings = {
  general: { timezone: "UTC" },
  exchangeRates: { sourceId: null },
  performance: { batchConcurrency: 5 },
  periodLock: { date: "" },
  version: 1,
  updatedAt: "2026-01-01T00:00:00Z",
}

export const ids = {
  user: "10000000-0000-4000-8000-000000000001",
  merchant: "10000000-0000-4000-8000-000000000002",
  token: "10000000-0000-4000-8000-000000000003",
  network: "10000000-0000-4000-8000-000000000004",
  wallet: "10000000-0000-4000-8000-000000000005",
  address: "10000000-0000-4000-8000-000000000006",
  outflow: "10000000-0000-4000-8000-000000000007",
  adjustment: "10000000-0000-4000-8000-000000000008",
}

export const erpUser: AuthUserResponse = {
  id: ids.user,
  email: "reconciliation@example.test",
  fullName: "Reconciliation Checker",
  isActive: true,
  isAdmin: false,
  emailVerified: true,
  roles: [{ id: "10000000-0000-4000-8000-000000000009", code: "reconciliation", name: "Reconciliation", isSystem: false }],
  mfaEnabled: true,
  mfaPending: false,
  mfaRequired: false,
  createdAt: "2026-01-01T00:00:00Z",
}

export const portalOwner: AuthUserResponse = {
  ...erpUser,
  email: "owner@example.test",
  fullName: "Merchant Owner",
  roles: [],
  accessScopes: { merchant: [ids.merchant] },
}

export const portalRoles = {
  owner: 1,
  manager: 2,
  viewer: 3,
} as const

export async function installSession(page: Page, user: AuthUserResponse = erpUser) {
  await page.addInitScript(({ persistedUser }) => {
    const cacheScope = { tenantId: "e2e-tenant", principalId: persistedUser.id, sessionId: "10000000-0000-4000-8000-000000000010", userVersion: "1", policyVersion: "1" }
    localStorage.setItem("metapus-cache-scope", JSON.stringify(Object.values(cacheScope)))
    localStorage.setItem("metapus-auth", JSON.stringify({
      state: {
        tokens: { accessToken: "e2e-access-token", expiresAt: "2099-01-01T00:00:00Z", tokenType: "Bearer", cacheScope },
        cacheScope,
        user: persistedUser,
        isAuthenticated: true,
        originalSession: null,
        isImpersonating: false,
      },
      version: 0,
    }))
  }, { persistedUser: user })
}

export async function installPortalSession(page: Page) {
  await installSession(page, portalOwner)
  await page.addInitScript(({ merchantId }) => {
    localStorage.setItem("metapus-scoped-portal", JSON.stringify({
      state: { activeMerchantId: merchantId },
      version: 0,
    }))
  }, { merchantId: ids.merchant })
}

export function json<T>(route: Route, body: T, status = 200) {
  return route.fulfill({
    status,
    contentType: "application/json",
    body: JSON.stringify(body),
  })
}

export function commonAPIResponse(pathname: string, user: AuthUserResponse = erpUser) {
  if (pathname === "/api/v1/processings") return []
  if (pathname === "/api/v1/auth/me") return user
  if (pathname === "/api/v1/me/preferences") {
    return { userId: user.id, interface: {}, listFilters: {}, listColumns: {}, dashboardLayout: null, favorites: [], updatedAt: "2026-09-12T00:00:00Z" }
  }
  if (pathname === "/api/v1/meta/entities" || pathname === "/api/v1/options" || pathname === "/api/v1/settings/configuration") return []
  if (pathname === "/api/v1/settings/general") return { timezone: "UTC" }
  // Every authenticated page asks for these in the background. A body that fails their schema
  // makes the stores log console.error, which the Next.js dev overlay counts as issues.
  // An empty ticket is valid and keeps the client from opening a socket to a server that is not there.
  if (pathname === "/api/v1/auth/ws-ticket") return { ticket: "" }
  if (pathname === "/api/v1/system/notifications") return { items: [], unreadCount: 0 }
  return undefined
}

// What the server publishes for a counterparty, limited to the fields the scenarios use: the form is built from it.
export const counterpartyMeta = {
  key: "counterparty", name: "Counterparty", type: "catalog", routePrefix: "counterparties",
  presentation: { singular: "Контрагент", plural: "Контрагенты" },
  hierarchy: { type: "groups_and_items", folderParentOnly: true },
  fields: [
    { name: "code", label: "Код", type: "string" },
    { name: "name", label: "Наименование", type: "string", required: true },
    { name: "isFolder", label: "Группа", type: "boolean" },
    { name: "type", label: "Тип", type: "enum", required: true, enumValues: [{ value: "customer", label: "Покупатель" }, { value: "supplier", label: "Поставщик" }, { value: "both", label: "Покупатель и Поставщик" }, { value: "other", label: "Прочие" }] },
    { name: "legalForm", label: "Юр. форма", type: "enum", required: true, default: "company", enumValues: [{ value: "individual", label: "Физлицо" }, { value: "sole_trader", label: "ИП" }, { value: "company", label: "Юрлицо" }, { value: "government", label: "Гос. орган" }] },
    { name: "fullName", label: "Полное наименование", type: "string" },
    { name: "inn", label: "ИНН", type: "string", group: "Реквизиты" },
  ],
} satisfies EntityMetadata

/** Picks an option of a labelled select. */
/**
 * One press with the click count the system gives it. The system counts by time and pointer position,
 * so a quick second click comes as 2 even when the first one landed on something else or never reached the page.
 * The pause before the second one is a person's: a shorter one is a bouncing button, see `bouncingPress`.
 */
export async function press(page: Page, target: Locator, clickCount: 1 | 2) {
  await target.hover()
  if (clickCount === 2) await page.waitForTimeout(50)
  await page.mouse.down({ clickCount })
  await page.mouse.up({ clickCount })
}

/** One press of a worn mouse button that reaches the page as two, a few milliseconds apart. */
export async function bouncingPress(page: Page, target: Locator, clickCount: 1 | 3) {
  await target.hover()
  await Promise.all([clickCount, clickCount + 1].flatMap((count) => [
    page.mouse.down({ clickCount: count }),
    page.mouse.up({ clickCount: count }),
  ]))
}

export async function choose(page: Page, label: string, option: string) {
  await page.getByLabel(label, { exact: true }).click()
  await page.getByRole("option", { name: option, exact: true }).click()
}

// Complete generic Token response; fake partial records hide wire-contract regressions.
export const tokenRecord = {
 id: ids.token, code: "TOKEN", name: "Token", networkId: ids.network, contractAddress: "",
 symbol: "TKN", decimalPlaces: 9, tokenStandard: "native", isActive: true,
 sweepThreshold: "0", sweepMaxAgeHours: 24, sweepRetainAmount: "0",
 deletionMark: false, version: 1,
} satisfies import("../configuration/crypto/types/generated/http-contracts").CryptoTokenResponse
export const tokenRequiredFields = [
 { name: "networkId", type: "string" }, { name: "symbol", type: "string" }, { name: "tokenStandard", type: "string" },
]

export function unvaluedPortalBalance(assets: { tokenId: string; symbol: string }[]): import("../configuration/crypto/types/generated/http-contracts").PortalBalanceResponse {
  const bucket = { amount: null, coverage: "none", unvaluedCount: assets.length }
  return {
    baseCurrency: { id: ids.network, code: "USD", name: "US Dollar", decimalPlaces: 2 },
    source: null, evaluatedAt: "2026-09-20T12:00:00Z", freshUntil: null,
    valuation: { total: bucket, pending: bucket, available: bucket },
    byToken: assets.map(asset => ({
      tokenId: asset.tokenId, tokenSymbol: asset.symbol, currencyCode: asset.symbol, decimalPlaces: 6,
      rawAmount: "100000000", humanAmount: "100", pendingRaw: "0", pendingHuman: "0", availableRaw: "100000000", availableHuman: "100",
      valuation: { status: "unavailable", reason: "no_rate", selectedQuote: null, lastKnownQuote: null, freshUntil: null, total: null, pending: null, available: null },
    })),
  }
}

/** «Обновить» of a record's form is in the «Ещё» menu. */
export async function refreshForm(page: Page) {
  await page.getByRole("button", { name: "Ещё", exact: true }).click()
  await page.getByRole("menuitem", { name: "Обновить", exact: true }).click()
}

/** Reads a list anew by «Обновить» in its menu. */
export async function refreshList(page: Page) {
  await page.getByRole("button", { name: "Еще", exact: true }).click()
  await page.getByRole("menuitem", { name: "Обновить", exact: true }).click()
}
