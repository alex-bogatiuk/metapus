import { expect, test, type Page } from "@playwright/test"
import type {
  UpdateCryptoNetworkPolicyRequest as CryptoNetworkPolicyPatch,
} from "../configuration/crypto/types/generated/http-contracts"
import { networkState } from "./fixtures/crypto-network"
import { commonAPIResponse, erpUser, ids, installSession, json, tokenRecord } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const network = networkState(new Date().toISOString())

// The floating copy lives beside the form, which needs an `xl` wide screen; short enough that the footer starts off screen.
test.use({ viewport: { width: 1440, height: 760 } })

async function setup(page: Page, initial = network) {
  await installSession(page, admin)
  let current = structuredClone(initial)
  const patches: CryptoNetworkPolicyPatch[] = []
  await page.route("**/api/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["crypto_network:read", "crypto_network:update"] })
    const common = commonAPIResponse(path, admin)
    if (common !== undefined) return json(route, common)
    if (path === "/api/v1/catalog/tokens" || path === "/api/v1/catalog/crypto-provider-accounts") {
      const items = path.endsWith("/tokens") ? [tokenRecord] : []
      return json(route, { items, totalCount: items.length, hasMore: false, hasPrev: false })
    }
    if (path === "/api/v1/admin/crypto/networks") return json(route, { items: [current] })
    if (path === `/api/v1/admin/crypto/networks/${ids.network}/policy` && route.request().method() === "PATCH") {
      const patch: CryptoNetworkPolicyPatch = route.request().postDataJSON()
      patches.push(patch)
      current = { ...current, policy: { ...current.policy, enabled: patch.enabled ?? current.policy.enabled, version: current.policy.version + 1 } }
      return json(route, current)
    }
    return json(route, { items: [] })
  })
  await page.goto("/admin/crypto-networks")
  await expect(page.getByRole("switch", { name: "Обработка операций", exact: true })).toBeEnabled()
  return { patches }
}

test("cancelling the provider dialog discards credentials and restores defaults on reopen", async ({ page }) => {
  const tron = networkState(new Date().toISOString())
  tron.network.family = tron.capabilities.family = "tron"
  tron.network.code = "TRON-NILE"
  tron.capabilities.externalResourceMode = "optional"
  await setup(page, tron)
  const create = page.getByRole("button", { name: "Создать аккаунт провайдера" })
  await create.click()
  const dialog = page.getByRole("dialog")
  const secret = dialog.getByLabel("API Secret", { exact: false })
  await dialog.getByLabel("Наименование").fill("Unsaved")
  await secret.fill("temporary")
  await expect(dialog.getByRole("combobox").filter({ hasText: tokenRecord.name })).toBeVisible()
  await dialog.getByRole("button", { name: "Отмена" }).click()
  await expect(dialog).toHaveCount(0)
  await create.click()
  await expect(secret).toHaveValue("")
  await expect(dialog.getByLabel("Наименование")).toHaveValue("")
  await expect(dialog.getByLabel("Базовый URL API")).toHaveValue("https://api.itrx.io")
})

const railState = (page: Page) => page.locator("[data-floating-save]")
const floatingSave = (page: Page) => page.getByRole("button", { name: "Сохранить настройки сети ETHEREUM-SEPOLIA", exact: true })
const footerSave = (page: Page) => page.getByRole("button", { name: "Сохранить настройки", exact: true })

test("an unsaved change brings a save action beside the form that follows the pointer lazily", async ({ page }) => {
  const state = await setup(page)
  await expect(footerSave(page)).not.toBeInViewport()
  await expect(railState(page)).toHaveAttribute("data-floating-save", "hidden")

  await page.getByRole("switch", { name: "Обработка операций", exact: true }).click()
  await expect(railState(page)).toHaveAttribute("data-floating-save", "shown")

  await page.mouse.move(400, 520)
  await expect.poll(async () => {
    const box = await floatingSave(page).boundingBox()
    return box ? Math.round(box.y + box.height / 2) : null
  }).toBe(520)

  // Working near the button does not move it.
  const center = async () => {
    const box = await floatingSave(page).boundingBox()
    return box ? Math.round(box.y + box.height / 2) : null
  }
  await page.mouse.move(400, 560)
  await page.waitForTimeout(700)
  expect(await center()).toBe(520)

  // Heading for the rail at another height leaves the target where it is, so it can be hit.
  const rail = (await page.locator("[data-floating-save]").boundingBox())!
  await page.mouse.move(rail.x + 20, 300, { steps: 4 })
  await page.waitForTimeout(700)
  expect(await center()).toBe(520)

  await floatingSave(page).click()
  await expect.poll(() => state.patches.length).toBe(1)
  expect(state.patches[0]).toMatchObject({ enabled: true })
  await expect(railState(page)).toHaveAttribute("data-floating-save", "hidden")
})

test("the copy steps aside once the form's own save button is on screen", async ({ page }) => {
  await setup(page)
  await page.getByRole("switch", { name: "Обработка операций", exact: true }).click()
  await expect(railState(page)).toHaveAttribute("data-floating-save", "shown")

  await footerSave(page).scrollIntoViewIfNeeded()
  await expect(footerSave(page)).toBeEnabled()
  await expect(railState(page)).toHaveAttribute("data-floating-save", "hidden")
  await expect(floatingSave(page)).toBeHidden()
})
