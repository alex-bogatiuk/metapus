import { expect, test } from "@playwright/test"
import type { BlockchainNetworkResponse, CryptoProviderAccountResponse, UpdateCryptoProviderAccountRequest } from "@/configuration/crypto/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json, tokenRecord } from "./helpers"

test("a provider account saves credentials once and preserves the new version on the next edit", async ({ page }) => {
  const user = { ...erpUser, isAdmin: true }
  await installSession(page, user)
  const account: CryptoProviderAccountResponse = {
    id: ids.address, code: "ITRX", name: "Energy", provider: "itrx", networkId: ids.network, balanceTokenId: ids.token,
    isActive: true, externalAccountRef: "", hasCredentials: true, maskedApiKey: "abcd…", credentialsVersion: 1,
    version: 3, deletionMark: false,
  }
  const writes: UpdateCryptoProviderAccountRequest[] = []
  await page.route("**/api/v1/**", route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [{
      key: "crypto_provider_account", name: "CryptoProviderAccount", type: "catalog",
      routePrefix: "crypto-provider-accounts", presentation: { singular: "Аккаунт", plural: "Аккаунты" },
    }])
    const common = commonAPIResponse(path, user)
    if (common !== undefined) return json(route, common)
    if (path === "/api/v1/catalog/crypto-provider-accounts/" + account.id) {
      if (route.request().method() === "PUT") {
        writes.push(route.request().postDataJSON())
        account.version++
      }
      return json(route, account)
    }
    if (path === "/api/v1/catalog/tokens/" + ids.token) return json(route, tokenRecord)
    if (path === "/api/v1/catalog/blockchain-networks/" + ids.network) return json(route, {
      id: ids.network, code: "NILE", name: "Nile", chainFamily: "tron", networkIdentifier: "1",
      nativeTokenSymbol: "TRX", nativeDecimals: 6, confirmationsNeeded: 10, blockTimeSeconds: 3,
      color: "#FF0000", isActive: true, deletionMark: false, version: 1, rpcConfigSource: "database",
    } satisfies BlockchainNetworkResponse)
    return json(route, { items: [] })
  })
  await page.goto("/catalogs/crypto-provider-accounts/" + account.id)
  const secret = page.getByLabel("API Secret", { exact: false })
  await expect(secret).toHaveValue("")
  await secret.fill("replacement")
  await page.getByLabel("API Key", { exact: false }).fill("new-key")
  const save = page.getByRole("button", { name: "Записать", exact: true })
  await save.click()
  await expect(secret).toHaveValue("")
  expect(writes[0]).toMatchObject({ version: 3, apiKey: "new-key", apiSecret: "replacement" })
  await page.getByLabel("Наименование").fill("Energy 2")
  await save.click()
  await expect.poll(() => writes.length).toBe(2)
  expect(writes[1]).toMatchObject({ version: 4, name: "Energy 2" })
  expect(writes[1]).not.toHaveProperty("apiKey")
  expect(writes[1]).not.toHaveProperty("apiSecret")
})
