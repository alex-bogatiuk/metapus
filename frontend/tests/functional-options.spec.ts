import { expect, test, type Page, type Route } from "@playwright/test"
import type {
  CounterpartyResponse, CurrencyResponse, EntityMetadataResponse, EntitySummaryResponse, ImportCatalogRequest,
  MetadataDocumentCapabilities, OptionResponse, RelatedDocumentsResponse, SystemSettingsResponse,
} from "@/types/generated/http-contracts"
import type { CryptoInvoiceCursorResponse, CryptoInvoiceResponse, UpdateCryptoInvoiceRequest } from "@/configuration/crypto/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const fleet: OptionResponse = {
  key: "fleet", label: "Автопарк", layer: "base", enabled: false, enabledByDefault: false, dependsOn: [],
}
const service: OptionResponse = {
  key: "fleet_service", label: "Обслуживание", layer: "addon",
  enabled: false, enabledByDefault: false, dependsOn: [fleet.key],
}
const independent: OptionResponse = {
  key: "delivery", label: "Доставка", layer: "base", enabled: false, enabledByDefault: false, dependsOn: [],
}
const currency: CurrencyResponse = {
  id: ids.token, name: "Доллар США", code: "USD", version: 1, deletionMark: false,
  isoCode: "USD", symbol: "$", decimalPlaces: 2, isBase: false,
}
const counterparty: CounterpartyResponse = {
  id: ids.merchant, name: "Контрагент А", code: "A", version: 1, deletionMark: false,
  isFolder: false, type: "supplier", legalForm: "legal", fullName: null, inn: null,
}
type EntityFixture = EntityMetadataResponse & Pick<EntitySummaryResponse, "readPermission">

const currencyMeta: EntityFixture = {
  key: "currency", name: "Currency", type: "catalog", routePrefix: "currencies", option: fleet.key,
  readPermission: "catalog:currency:read", presentation: { singular: "Валюта", plural: "Валюты" },
  fields: [{ name: "code", label: "Код", type: "string" }, { name: "name", label: "Наименование", type: "string", required: true }],
}
const counterpartyMeta: EntityFixture = {
  key: "counterparty", name: "Counterparty", type: "catalog", routePrefix: "counterparties", option: fleet.key,
  readPermission: "catalog:counterparty:read", presentation: { singular: "Контрагент", plural: "Контрагенты" },
  fields: currencyMeta.fields,
}
const organizationMeta: EntityMetadataResponse = {
  key: "organization", name: "Organization", type: "catalog", routePrefix: "organizations",
  presentation: { singular: "Организация", plural: "Организации" }, fields: [],
}
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: true, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: true, movements: false,
}
const blockedTarget = {
  target: "crypto_withdrawal", routePrefix: "crypto-withdrawal", label: "Вывод из автопарка",
  permission: "crypto_withdrawal:create", option: fleet.key,
}
const allowedTarget = {
  target: "crypto_resource_rental", routePrefix: "crypto-resource-rental",
  label: "Аренда ресурса", permission: "crypto_resource_rental:create",
}
const invoiceMeta: EntityMetadataResponse = {
  key: "crypto_invoice", name: "CryptoInvoice", type: "document", routePrefix: "crypto-invoice", option: fleet.key,
  presentation: { singular: "Инвойс", plural: "Инвойсы" }, capabilities,
  fields: [{ name: "description", type: "string", label: "Комментарий" }, { name: "number", type: "string" }],
  createBasedOn: [blockedTarget, allowedTarget],
}
const flatMeta: EntityMetadataResponse = {
  ...invoiceMeta, key: "crypto_payment", name: "CryptoPayment", routePrefix: "crypto-payment",
  presentation: { singular: "Платёж", plural: "Платежи" },
  createBasedOn: [{ ...blockedTarget, label: "Вывод из платежа" }, { ...allowedTarget, label: "Аренда из платежа" }],
}
const documents: EntityMetadataResponse[] = [
  invoiceMeta, flatMeta,
  { ...invoiceMeta, key: blockedTarget.target, name: "CryptoWithdrawal", routePrefix: blockedTarget.routePrefix, createBasedOn: [] },
  { ...invoiceMeta, key: allowedTarget.target, name: "CryptoResourceRental", routePrefix: allowedTarget.routePrefix, option: undefined, createBasedOn: [] },
]
const now = "2026-09-20T12:00:00Z"
const invoice: CryptoInvoiceResponse = {
  id: ids.adjustment, number: "INV-020", date: now, posted: false, merchantId: ids.merchant, tokenId: ids.token,
  expectedAmount: "0", receivedAmount: "0", overpaidAmount: "0", status: "new", statusName: "Новый",
  expiresAt: now, version: 1, deletionMark: false, createdAt: now, updatedAt: now, description: "Исходный инвойс",
}
const related: RelatedDocumentsResponse = {
  total: 2,
  tree: {
    id: invoice.id, presentation: "Инвойс в дереве", number: invoice.number, date: now, posted: false,
    deletionMark: false, entityName: invoiceMeta.name, entityType: "document", routePrefix: "crypto-invoice", isCurrent: true,
  },
  flatGroups: [{
    entityName: flatMeta.name, entityType: "document", presentation: "Платежи", routePrefix: "crypto-payment", totalCount: 1,
    items: [{ id: ids.outflow, presentation: "Платёж в списке", number: "PAY-020", date: now, posted: true, deletionMark: false }],
  }],
}
const settings: SystemSettingsResponse = {
  general: { timezone: "UTC" }, performance: { batchConcurrency: 1 }, periodLock: { date: "" },
  exchangeRates: { sourceId: null }, version: 1, updatedAt: now,
}
const currencies = "/catalogs/currencies"
const counterparties = "/catalogs/counterparties"
const settingsHref = "/settings?section=functional-options"
const sectionTitle = "Функциональные опции"
const disabledMessage = "Опция «Автопарк» выключена."
const invoices = "/documents/crypto-invoices"
const invoicePath = `${invoices}/${invoice.id}`
const invoiceList: CryptoInvoiceCursorResponse = { items: [invoice], totalCount: 1, hasMore: false, hasPrev: false }
const currencyName = (page: Page) => page.locator('[data-field="name"] input')

async function fixture(page: Page, config: {
  entities?: EntityFixture[]; options?: OptionResponse[]; admin?: boolean; mfaEnabled?: boolean; hold?: string;
  permissions?: string[]; invoiceOptionField?: boolean;
} = {}) {
  const user = { ...erpUser, isAdmin: config.admin ?? true, mfaEnabled: config.mfaEnabled ?? erpUser.mfaEnabled }
  await installSession(page, user)
  await page.addInitScript(({ currencies, counterparties, id, now }) => {
    localStorage.setItem("metapus-recent", JSON.stringify({ state: { items: [
      { url: `${currencies}/new?copyFrom=${id}`, title: "Недавняя копия", entityType: "currency", visitedAt: now },
      { url: `${currencies}/${id}`, title: "Недавняя карточка", entityType: "currency", visitedAt: now },
      { url: currencies, title: "Недавний список валют", entityType: "currency", visitedAt: now },
      { url: "/documents/crypto-adjustments", title: "Недавний список корректировок", visitedAt: now },
      { url: "/crypto/wallet-fundings/?offset=50", title: "Недавний журнал пополнений", visitedAt: now },
    ] }, version: 0 }))
    // The form stores write scoped values via Map.set(pathname, value).
    // Watch those writes without exporting either store from the application.
    const original = Map.prototype.set
    Map.prototype.set = function (key, value) {
      if ((key === `${currencies}/new` || key === `${counterparties}/new` || key === "/documents/crypto-withdrawals/new")
        && value && typeof value === "object" && (Object.hasOwn(value, "draft") || Object.hasOwn(value, "name"))) {
        const counter = document.documentElement.dataset
        counter.optionDraftWrites = String(Number(counter.optionDraftWrites ?? "0") + 1)
      }
      return original.call(this, key, value)
    }
  }, { currencies, counterparties, id: currency.id, now })

  const entities: EntityFixture[] = config.entities ?? [currencyMeta, counterpartyMeta, organizationMeta]
  const requests: string[] = []
  const mutations: { path: string; enabled: boolean }[] = []
  const invoiceUpdates: UpdateCryptoInvoiceRequest[] = []
  const imports: ImportCatalogRequest[] = []
  const challenges: object[] = []
  const response = Promise.withResolvers<void>()
  const putResponse = Promise.withResolvers<void>()
  let current = config.options ?? [fleet, service]
  let failList = false
  let failMetadata = false
  let failPut = false
  let stepUp = false
  let confirmed = false
  let holdPut = false

  await page.route("**/api/v1/**", async (route: Route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    const path = pathname.slice("/api/v1".length)
    requests.push(path)
    if (path === config.hold) await response.promise
    if (path === "/options") {
      return failList ? json(route, { code: "INTERNAL", message: "Недоступно" }, 500) : json(route, current)
    }
    if (path.startsWith("/options/") && request.method() === "PUT") {
      const body = request.postDataJSON()
      expect(body).toEqual({ enabled: expect.any(Boolean) })
      mutations.push({ path, enabled: body.enabled })
      if (holdPut) await putResponse.promise
      if (failPut) return json(route, { code: "OPTION_DEPENDENCY_DISABLED", message: "Зависимость изменилась" }, 422)
      if (stepUp && !confirmed) return json(route, {
        code: "STEP_UP_REQUIRED", message: "Требуется подтверждение", details: { actionCode: "system.options.update" },
      }, 403)
      current = current.map((option) => option.key === path.split("/").at(-1) ? { ...option, enabled: body.enabled } : option)
      return json(route, current)
    }
    if (path === "/auth/step-up") {
      challenges.push(request.postDataJSON())
      confirmed = true
      return json(route, { expiresAt: "2099-01-01T00:00:00Z" })
    }
    if (path === "/auth/mfa/enroll/start-session") {
      return json(route, {
        challengeId: "20000000-0000-4000-8000-000000000001",
        otpauthUrl: "otpauth://totp/Metapus:test?secret=JBSWY3DPEHPK3PXP&issuer=Metapus",
        manualSecret: "JBSWY3DPEHPK3PXP",
        qrCodeDataUrl: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
        expiresAt: "2099-01-01T00:00:00Z",
      })
    }
    if (path === "/auth/mfa/enroll/confirm") {
      const enrolledUser = { ...user, mfaEnabled: true, mfaPending: false }
      return json(route, {
        user: enrolledUser,
        tokens: {
          accessToken: "e2e-access-token-mfa",
          expiresAt: "2099-01-01T00:00:00Z",
          tokenType: "Bearer",
          cacheScope: { tenantId: "e2e-tenant", principalId: enrolledUser.id, sessionId: "10000000-0000-4000-8000-000000000099", userVersion: "1", policyVersion: "1" },
        },
      })
    }
    if (path === "/auth/me/permissions") return json(route, { items: config.permissions ?? ["catalog:currency:read", "catalog:counterparty:read"] })
    if (path === "/settings") return json(route, settings)
    if (path === "/meta/entities") {
      if (failMetadata) return json(route, { code: "INTERNAL", message: "Недоступно" }, 500)
      return json(route, entities.map(({ fields: _fields, createBasedOn: _targets, ...summary }) => summary))
    }
    if (path.startsWith("/meta/")) {
      const name = decodeURIComponent(path.split("/")[2])
      const meta = entities.find((item) => item.key === name || item.name === name)
      if (path.endsWith("/filters")) return json(route, [])
      if (meta) {
        const { readPermission: _permission, ...full } = meta
        const option = current.find(item => item.key === independent.key)
        if (meta.key === "currency" && option) {
          return json(route, option.enabled
            ? { ...full, fields: [...full.fields, { name: "isoCode", label: "ISO", type: "string" }] }
            : { ...full, disabledFields: ["isoCode"] })
        }
        if (meta.key === "crypto_invoice" && config.invoiceOptionField && option) {
          return json(route, option.enabled
            ? { ...full, fields: [...full.fields, { name: "externalId", label: "Внешний код", type: "string" }] }
            : { ...full, disabledFields: ["externalId"] })
        }
        return json(route, full)
      }
    }
    if (path === "/catalog/currencies") return json(route, { items: [currency], totalCount: 1, hasMore: false, hasPrev: false })
    if (path === `/catalog/currencies/${currency.id}`) return json(route, currency)
    if (path === `/catalog/counterparties/${counterparty.id}`) return json(route, counterparty)
    if (path === "/catalog/currencies/import/preview") return json(route, {
      columns: [{ header: "Код", field: "code" }], fields: [{ name: "code", label: "Код", required: true, reference: false }],
      rows: [["USD"], ["NEW"], ["ANOTHER"]], total: 3,
    })
    if (path === "/catalog/currencies/import") {
      const body: ImportCatalogRequest = request.postDataJSON()
      imports.push(body)
      return json(route, {
        created: 0, updated: 1, dryRun: body.dryRun, applied: false,
        errors: [{ code: "OPTION_DISABLED", line: body.dryRun ? 3 : 4, column: "Код", message: "Опция «Автопарк» выключена" }],
      })
    }
    if (path === "/document/crypto-invoice") return json(route, invoiceList)
    if (path === `/document/crypto-invoice/${invoice.id}`) {
      if (request.method() === "PUT") {
        const body = request.postDataJSON() as UpdateCryptoInvoiceRequest
        invoiceUpdates.push(body)
        return json(route, { ...invoice, ...body, version: invoice.version + 1 })
      }
      return json(route, invoice)
    }
    if (path === `/document/crypto-invoice/${invoice.id}/related-documents`) return json(route, related)
    if (path.startsWith("/me/list-views/")) return json(route, [])
    return json(route, commonAPIResponse(pathname, user) ?? { items: [], totalCount: 0, hasMore: false, hasPrev: false })
  })
  return {
    requests, mutations, invoiceUpdates, imports, challenges,
    release: response.resolve, releasePut: putResponse.resolve,
    holdPut: () => { holdPut = true },
    failList: (fail: boolean) => { failList = fail },
    failMetadata: (fail: boolean) => { failMetadata = fail },
    failPut: () => { failPut = true },
    requireStepUp: () => { stepUp = true },
    setOptions: (options: OptionResponse[]) => { current = options },
  }
}

async function palette(page: Page) {
  await page.getByRole("button", { name: "Поиск и команды", exact: true }).click()
  const dialog = page.getByRole("dialog", { name: "Командная строка" })
  await expect(dialog).toBeVisible()
  await dialog.getByRole("combobox").fill("")
  return dialog
}

async function openViaPalette(page: Page, url: string) {
  const dialog = await palette(page)
  await dialog.getByRole("combobox").fill(url)
  await dialog.getByRole("option", { name: /Открыть страницу/ }).click()
  await expect(page).toHaveURL(url)
}

for (const held of ["/meta/entities", "/options"]) {
  test(`navigation waits for ${held} when the other response has arrived`, async ({ page }) => {
    const server = await fixture(page, { hold: held, options: [{ ...fleet, enabled: true }, service] })
    const arrived = page.waitForResponse((response) =>
      new URL(response.url()).pathname === `/api/v1${held === "/options" ? "/meta/entities" : "/options"}`,
    )
    await page.goto("/settings")
    await arrived
    await expect.poll(() => server.requests).toContain(held)
    const section = page.getByRole("button", { name: "Справочники", exact: true })
    const sectionPanel = page.getByRole("dialog", { name: "Справочники" })
    await section.click()
    await expect(sectionPanel.getByRole("link", { name: held === "/options" ? "Организации" : "Курсы валют" })).toBeVisible()
    await expect(sectionPanel.getByRole("link", { name: "Валюты" })).toHaveCount(0)
    await expect(sectionPanel.getByRole("link", { name: "Контрагенты" })).toHaveCount(0)
    await sectionPanel.getByRole("button", { name: "Закрыть" }).click()
    const dialog = await palette(page)
    await expect(dialog.getByRole("option", { name: "Настройки системы", exact: true })).toBeVisible()
    await expect(dialog.getByRole("option", { name: "Валюты", exact: true })).toHaveCount(0)
    await expect(dialog.getByRole("option", { name: "Создать контрагента" })).toHaveCount(0)
    server.release()
    await expect(dialog.getByRole("option", { name: "Валюты", exact: true })).toBeVisible()
    await expect(dialog.getByRole("option", { name: "Создать контрагента" })).toBeVisible()
    await page.keyboard.press("Escape")
    await section.click()
    await expect(sectionPanel.getByRole("link", { name: "Валюты" })).toBeVisible()
  })
}

for (const hasPermission of [false, true]) {
  test(`standalone adjustments respect their permission with empty metadata and options (${hasPermission})`, async ({ page }) => {
    const permissions = ["crypto_receipt:read"]
    if (hasPermission) permissions.push("crypto_reconciliation:read")
    const server = await fixture(page, { admin: false, entities: [], options: [], permissions })
    const metadata = page.waitForResponse((response) => response.url().endsWith("/meta/entities") && response.ok())
    const options = page.waitForResponse((response) => response.url().endsWith("/options") && response.ok())
    await page.goto("/")
    await Promise.all([metadata, options])

    await page.getByRole("button", { name: "Документы", exact: true }).click()
    const menu = page.getByRole("dialog", { name: "Документы" })
    await expect(menu.getByRole("link", { name: "Невыясненные поступления" })).toBeVisible()
    await expect(menu.locator('a[href="/catalogs/crypto_invoices"]')).toHaveCount(0)
    const adjustmentLink = menu.getByRole("link", { name: "Криптокорректировки" })
    if (hasPermission) await expect(adjustmentLink).toHaveAttribute("href", "/documents/crypto-adjustments")
    else await expect(adjustmentLink).toHaveCount(0)
    await menu.getByRole("button", { name: "Закрыть" }).click()

    const dialog = await palette(page)
    await expect(dialog.getByRole("option", { name: "Невыясненные поступления" })).toBeVisible()
    const command = dialog.getByRole("option", { name: "Криптокорректировки", exact: true })
    const recent = dialog.getByRole("option", { name: /Недавний список корректировок/ })
    if (hasPermission) {
      await expect(command).toBeVisible()
      await expect(recent).toBeVisible()
    } else {
      await expect(command).toHaveCount(0)
      await expect(recent).toHaveCount(0)
    }
    expect(server.requests).toContain("/auth/me/permissions")
  })
}

test("an unknown generic creation route gives 404 after a successful empty metadata index", async ({ page }) => {
  await fixture(page, { entities: [], options: [] })
  await page.goto("/catalogs/nonexistent-options-probe/new")
  await expect(page.getByRole("heading", { name: "404", exact: true })).toBeVisible()
  await expect(page.getByRole("status", { name: "Загрузка формы" })).toHaveCount(0)
})

test("recent lists and drafts require their own permissions even when the option is enabled", async ({ page }) => {
  await fixture(page, { admin: false, options: [{ ...fleet, enabled: true }] })
  await page.goto(currencies)
  const dialog = await palette(page)
  await expect(dialog.getByRole("option", { name: "Валюты сейчас", exact: true })).toBeVisible()
  await expect(dialog.getByRole("option", { name: /Недавняя копия/ })).toHaveCount(0)
  await dialog.getByRole("option", { name: /Недавняя карточка/ }).click()
  await expect(page).toHaveURL(`${currencies}/${currency.id}`)
  await expect(currencyName(page)).toHaveValue(currency.name)
})

for (const hasPermission of [false, true]) {
  test(`recent wallet fundings use the registered path permission (${hasPermission})`, async ({ page }) => {
    const permissions = ["catalog:currency:read"]
    if (hasPermission) permissions.push("crypto_receipt:read")
    await fixture(page, { admin: false, options: [{ ...fleet, enabled: true }], permissions })
    await page.goto(currencies)
    const dialog = await palette(page)
    await expect(dialog.getByRole("option", { name: "Валюты сейчас", exact: true })).toBeVisible()
    const command = dialog.getByRole("option", { name: "Пополнения кошельков", exact: true })
    const recent = dialog.getByRole("option", { name: /Недавний журнал пополнений/ })
    if (hasPermission) {
      await expect(command).toBeVisible()
      await expect(recent).toBeVisible()
    } else {
      await expect(command).toHaveCount(0)
      await expect(recent).toHaveCount(0)
    }
    await dialog.getByRole("option", { name: /Недавняя карточка/ }).click()
    await expect(page).toHaveURL(`${currencies}/${currency.id}`)
    await expect(currencyName(page)).toHaveValue(currency.name)
  })
}

for (const hold of ["/meta/entities", "/options"]) {
  for (const listPath of [currencies, counterparties]) {
    test(`creation waits for ${hold} on ${listPath} before mounting the form`, async ({ page }) => {
      const universal = listPath === currencies
      const record = universal ? currency : counterparty
      const source = `/catalog/${listPath.split("/").at(-1)}/${record.id}`
      const server = await fixture(page, { hold, options: [{ ...fleet, enabled: universal }] })
      const arrived = page.waitForResponse((response) =>
        response.url().endsWith(hold === "/options" ? "/meta/entities" : "/options") && response.ok(),
      )
      try {
        await page.goto(`${listPath}/new?copyFrom=${record.id}`)
        await arrived
        await expect.poll(() => server.requests).toContain(hold)
        await expect(page.getByRole("status", { name: "Загрузка формы" })).toBeVisible()
        await expect(page.locator("#main-content").getByRole("textbox")).toHaveCount(0)
        await expect(page.locator("html")).not.toHaveAttribute("data-option-draft-writes", /[1-9]/)
        expect(server.requests).not.toContain(source)
      } finally {
        server.release()
      }
      if (universal) {
        await expect(currencyName(page)).toHaveValue(currency.name)
        expect(server.requests).toContain(source)
      } else {
        await expect(page.locator("#main-content").getByRole("alert")).toContainText(disabledMessage)
        await expect(page.locator("#main-content").getByRole("textbox")).toHaveCount(0)
        await expect(page.locator("html")).not.toHaveAttribute("data-option-draft-writes", /[1-9]/)
        expect(server.requests).not.toContain(source)
      }
    })
  }
}

test("metadata error can retry the index on a creation page", async ({ page }) => {
  const server = await fixture(page, { options: [], entities: [{ ...counterpartyMeta, option: undefined }] })
  server.failMetadata(true)
  await page.goto(`${counterparties}/new`)
  const main = page.locator("#main-content")
  await expect(main.getByRole("alert")).toContainText("Не удалось загрузить метаданные.")
  await expect(main.getByRole("textbox")).toHaveCount(0)
  await expect(page.locator("html")).not.toHaveAttribute("data-option-draft-writes", /[1-9]/)
  expect(server.requests.filter((path) => path === "/meta/entities")).toHaveLength(1)

  server.failMetadata(false)
  const refreshed = page.waitForResponse((response) => response.url().endsWith("/meta/entities") && response.ok())
  await main.getByRole("button", { name: "Повторить" }).click()
  await refreshed
  await expect(main.getByRole("textbox", { name: /Наименование \*/ })).toBeEditable()
  expect(server.requests.filter((path) => path === "/meta/entities")).toHaveLength(2)
  expect(server.requests.filter((path) => path === "/options")).toHaveLength(1)
})

const metadataRetryPages = [
  { url: currencies, apiPath: "/catalog/currencies", record: currency.name },
  { url: `${currencies}/${currency.id}`, apiPath: `/catalog/currencies/${currency.id}`, record: currency.name, field: "name" },
  { url: invoices, apiPath: "/document/crypto-invoice", record: invoice.number },
  { url: invoicePath, apiPath: `/document/crypto-invoice/${invoice.id}`, record: invoice.description ?? "", field: "description" },
]

for (const target of metadataRetryPages) {
  test(`metadata retry opens the original route ${target.url} after an index error`, async ({ page }) => {
    const server = await fixture(page, { entities: [currencyMeta, invoiceMeta] })
    server.failMetadata(true)
    const navigationRequests: string[] = []
    page.on("request", (request) => {
      if (request.isNavigationRequest() && request.resourceType() === "document") {
        navigationRequests.push(new URL(request.url()).pathname)
      }
    })
    const failed = page.waitForResponse((response) =>
      response.url().endsWith("/meta/entities") && response.status() === 500,
    )
    await page.goto(target.url)
    await failed

    const main = page.locator("#main-content")
    const alert = main.getByRole("alert").filter({ hasText: "Не удалось загрузить метаданные." })
    await expect(alert).toBeVisible()
    expect(server.requests.filter((path) => path === "/meta/entities")).toHaveLength(1)
    expect(server.requests).not.toContain(target.apiPath)

    server.failMetadata(false)
    const refreshed = page.waitForResponse((response) => response.url().endsWith("/meta/entities") && response.ok())
    await alert.getByRole("button", { name: "Повторить" }).click()
    await refreshed

    if (target.field) {
      await expect(main.locator(`[data-field="${target.field}"] input`)).toHaveValue(target.record)
    } else {
      await expect(main.getByRole("row").filter({ hasText: target.record })).toBeVisible()
    }
    await expect(alert).toHaveCount(0)
    await expect(page).toHaveURL(target.url)
    expect(server.requests).toContain(target.apiPath)
    expect(server.requests.filter((path) => path === "/meta/entities")).toHaveLength(2)
    expect(navigationRequests).toEqual([target.url])
  })
}

test("disabled navigation, list commands and all creation URLs leave records readable and new tabs clean", async ({ page }) => {
  const server = await fixture(page, { entities: [currencyMeta, counterpartyMeta, organizationMeta, ...documents] })
  await page.goto(currencies)
  const list = page.locator("[data-list-page]")
  const row = list.locator(`[data-row-id="${currency.id}"]`)
  await expect(row).toContainText(currency.name)
  await expect(list.getByRole("alert")).toHaveText(`${disabledMessage} Новые объекты создать нельзя.`)
  await page.getByRole("button", { name: "Справочники", exact: true }).click()
  const section = page.getByRole("dialog", { name: "Справочники" })
  await expect(section.getByRole("link", { name: "Организации" })).toBeVisible()
  await expect(section.getByRole("link", { name: "Валюты" })).toHaveCount(0)
  await expect(section.getByRole("link", { name: "Контрагенты" })).toHaveCount(0)
  await section.getByRole("button", { name: "Закрыть" }).click()

  const dialog = await palette(page)
  await expect(dialog.getByRole("option", { name: /Недавняя карточка/ })).toBeVisible()
  await expect(dialog.getByRole("option", { name: /Недавняя копия|^Валюты|^Контрагенты|Создать контрагента/ })).toHaveCount(0)
  await page.keyboard.press("Escape")
  await row.click()
  await expect(row).toHaveAttribute("data-focused", "true")
  await expect(list.getByRole("link", { name: "Создать", exact: true })).toHaveCount(0)
  await expect(list.locator("button").filter({ has: page.locator("svg.lucide-copy") })).toHaveCount(0)
  await row.click({ button: "right" })
  const menu = page.getByRole("menu")
  await expect(menu.getByRole("menuitem", { name: /Изменить/ })).toBeVisible()
  await expect(menu.getByRole("menuitem", { name: /Создать|Копировать/ })).toHaveCount(0)
  await page.keyboard.press("Escape")
  await row.focus()
  await page.keyboard.press("Insert")
  await page.keyboard.press("F9")
  await expect(page).toHaveURL(currencies)
  await expect(page.locator('[data-tab-id$="/new"]')).toHaveCount(0)

  for (const url of [
    `${currencies}/new`, `${currencies}/new?copyFrom=${currency.id}`,
    `${counterparties}/new`, `${counterparties}/new?copyFrom=${counterparty.id}`,
    `/documents/crypto-withdrawals/new?basisType=crypto_invoice&basisId=${invoice.id}`,
  ]) {
    await openViaPalette(page, url)
    await expect(page.locator("#main-content").getByRole("alert")).toContainText(disabledMessage)
    await expect(page.getByRole("link", { name: sectionTitle })).toHaveAttribute("href", settingsHref)
    await expect(page.getByLabel("Наименование", { exact: false })).toHaveCount(0)
    await expect(page.locator('[data-tab-id$="/new"][data-dirty="true"]')).toHaveCount(0)
  }
  expect(server.requests).not.toContain(`/catalog/currencies/${currency.id}`)
  expect(server.requests).not.toContain(`/catalog/counterparties/${counterparty.id}`)
  expect(server.requests.filter((path) => path.includes("/based-on/"))).toEqual([])
  await expect(page.locator("html")).not.toHaveAttribute("data-option-draft-writes", /[1-9]/)
  await openViaPalette(page, `${currencies}/${currency.id}`)
  await expect(currencyName(page)).toHaveValue(currency.name)
})

test("non-admin sees the creation block without the settings link", async ({ page }) => {
  await fixture(page, { admin: false })
  await page.goto(`${counterparties}/new`)
  await expect(page.locator("#main-content").getByRole("alert")).toContainText(disabledMessage)
  await expect(page.getByRole("link", { name: sectionTitle })).toHaveCount(0)
  await expect(page.getByLabel("Наименование", { exact: false })).toHaveCount(0)
})

test("failed options load shows retry and recovers the form in the same page", async ({ page }) => {
  const server = await fixture(page, { options: [{ ...fleet, enabled: true }] })
  server.failList(true)
  await page.goto(`${currencies}/new`)
  await expect(page.locator("#main-content").getByRole("alert")).toContainText("Не удалось загрузить функциональные опции.")
  await expect(currencyName(page)).toHaveCount(0)
  server.failList(false)
  await page.getByRole("button", { name: "Повторить" }).click()
  await expect(currencyName(page)).toBeEditable()
  expect(server.requests.filter((path) => path === "/options")).toHaveLength(2)
})

test("settings toggle refreshes an open section, enforces dependencies and preserves a hidden draft", async ({ page }) => {
  const server = await fixture(page, { options: [fleet, service, independent] })
  await page.goto("/settings")
  await expect(page.getByRole("button", { name: sectionTitle })).toBeVisible()
  await page.getByRole("button", { name: /Дата запрета изменения/ }).click()
  await expect(page.getByRole("heading", { name: "Дата запрета изменения", level: 2 })).toBeVisible()
  await openViaPalette(page, settingsHref)
  const parent = page.getByRole("switch", { name: fleet.label })
  const child = page.getByRole("switch", { name: service.label })
  const delivery = page.getByRole("switch", { name: independent.label })
  const navigation = page.getByRole("button", { name: "Справочники", exact: true })
  const section = page.getByRole("dialog", { name: "Справочники" })
  await expect(child).toBeDisabled()
  await expect(child).toHaveAccessibleDescription("Сначала включите «Автопарк»")
  await expect(page.getByText("Требует: Автопарк")).toBeVisible()

  await page.setViewportSize({ width: 650, height: 900 })
  const select = page.getByRole("combobox", { name: "Раздел настроек" })
  await expect(select).toBeVisible()
  await expect(select).toHaveValue("functional-options")
  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(parent).toBeVisible()
  await expect(delivery).toBeEnabled()
  server.holdPut()
  await parent.click()
  await expect.poll(() => server.mutations).toEqual([{ path: "/options/fleet", enabled: true }])
  await expect(parent).toBeDisabled()
  await expect(child).toBeDisabled()
  await expect(parent).not.toBeChecked()
  await expect(delivery).toBeDisabled()
  await expect(page.getByRole("status", { name: "Сохранение" })).toBeVisible()
  await navigation.click()
  await expect(section.getByRole("link", { name: "Валюты" })).toHaveCount(0)
  server.releasePut()
  await expect(section.getByRole("link", { name: "Валюты" })).toBeVisible()
  await section.getByRole("button", { name: "Закрыть" }).click()
  await expect(parent).toBeChecked()
  await expect(child).toBeEnabled()
  await expect(delivery).toBeEnabled()
  await child.click()
  await expect(child).toBeChecked()
  await expect(parent).toBeDisabled()
  await expect(parent).toHaveAccessibleDescription("Сначала выключите «Обслуживание»")
  await child.click()
  await expect(parent).toBeEnabled()

  await openViaPalette(page, `${currencies}/new`)
  await currencyName(page).fill("Черновик валюты")
  await expect(page.locator(`[data-tab-id="${currencies}/new"]`)).toHaveAttribute("data-dirty", "true")
  await expect(page.locator("html")).toHaveAttribute("data-option-draft-writes", /[1-9]/)
  await openViaPalette(page, settingsHref)
  await navigation.click()
  await expect(section.getByRole("link", { name: "Валюты" })).toBeVisible()
  // The navigation overlay leaves the settings controls reachable from the keyboard.
  await parent.focus()
  await page.keyboard.press("Space")
  await expect(section.getByRole("link", { name: "Валюты" })).toHaveCount(0)
  await expect(section.getByRole("link", { name: "Организации" })).toBeVisible()
  await section.getByRole("button", { name: "Закрыть" }).click()
  await expect(parent).not.toBeChecked()

  await page.locator(`[data-tab-id="${currencies}/new"]`).click()
  await expect(page.locator("#main-content").getByRole("alert")).toContainText(disabledMessage)
  await expect(currencyName(page)).toHaveCount(0)
  await page.getByRole("link", { name: sectionTitle }).click()
  await parent.click()
  await expect(parent).toBeChecked()
  await page.locator(`[data-tab-id="${currencies}/new"]`).click()
  await expect(currencyName(page)).toHaveValue("Черновик валюты")
  await openViaPalette(page, `${counterparties}/new`)
  await expect(page.getByRole("textbox", { name: /Наименование \*/ })).toBeEditable()
  expect(server.requests.filter((path) => path === "/options")).toHaveLength(1)
})

test("settings report 422 and replace the dependency state from a fresh read", async ({ page }) => {
  const server = await fixture(page, { options: [{ ...fleet, enabled: true }, service] })
  await page.goto(settingsHref)
  const child = page.getByRole("switch", { name: service.label })
  await expect(child).toBeEnabled()
  server.setOptions([fleet, service])
  server.failPut()
  await child.click()
  await expect(page.getByText("Зависимость изменилась", { exact: true })).toBeVisible()
  await expect(child).toHaveAccessibleDescription("Сначала включите «Автопарк»")
  await expect(child).toBeDisabled()
  expect(server.requests.filter((path) => path === "/options")).toHaveLength(2)
})

test("step-up cancellation leaves settings unchanged and confirmation applies the retry response", async ({ page }) => {
  const server = await fixture(page, { options: [fleet, service, independent] })
  server.requireStepUp()
  await page.goto(settingsHref)
  const parent = page.getByRole("switch", { name: fleet.label, includeHidden: true })
  const child = page.getByRole("switch", { name: service.label, includeHidden: true })
  const delivery = page.getByRole("switch", { name: independent.label, includeHidden: true })
  const dialog = page.getByRole("dialog", { name: "Подтверждение действия" })
  await expect(delivery).toBeEnabled()
  await parent.click()
  await expect(dialog).toBeVisible()
  await expect(parent).toBeDisabled()
  await expect(child).toBeDisabled()
  await expect(delivery).toBeDisabled()
  await dialog.getByRole("button", { name: "Отмена" }).click()
  await expect(parent).toBeEnabled()
  await expect(parent).not.toBeChecked()
  expect(server.mutations).toHaveLength(1)
  await expect(delivery).toBeEnabled()
  await parent.click()
  await expect(dialog).toBeVisible()
  await expect(delivery).toBeDisabled()
  await dialog.getByLabel("Пароль").fill("test-password")
  await dialog.getByLabel("Код TOTP").fill("123456")
  await dialog.getByRole("button", { name: "Подтвердить" }).click()
  await expect(dialog).toBeHidden()
  await expect(parent).toBeChecked()
  await expect(child).toBeEnabled()
  await expect(delivery).toBeEnabled()
  expect(server.challenges).toEqual([{ actionCode: "system.options.update", password: "test-password", code: "123456" }])
  expect(server.mutations).toEqual(Array(3).fill({ path: "/options/fleet", enabled: true }))
})

test("step-up immediately offers MFA enrollment when the signed-in user has not enrolled MFA", async ({ page }) => {
  const server = await fixture(page, { options: [fleet, service], mfaEnabled: false })
  server.requireStepUp()
  await page.goto(settingsHref)
  const parent = page.getByRole("switch", { name: fleet.label, includeHidden: true })
  await parent.click()

  const enrollDialog = page.getByRole("dialog", { name: "Настройка MFA" })
  await expect(enrollDialog).toBeVisible()
  await expect(enrollDialog.getByRole("button", { name: "Настроить MFA" })).toBeVisible()
  await expect(enrollDialog.getByLabel("Код TOTP")).toHaveCount(0)

  await enrollDialog.getByRole("button", { name: "Настроить MFA" }).click()
  await expect(enrollDialog.getByText("JBSWY3DPEHPK3PXP")).toBeVisible()
  await enrollDialog.getByLabel("Код TOTP").fill("111111")
  await enrollDialog.getByRole("button", { name: "Подключить" }).click()

  const confirmDialog = page.getByRole("dialog", { name: "Подтверждение действия" })
  await expect(confirmDialog).toBeVisible()
  await confirmDialog.getByLabel("Пароль").fill("test-password")
  await confirmDialog.getByLabel("Код TOTP").fill("222222")
  await confirmDialog.getByRole("button", { name: "Подтвердить" }).click()
  await expect(confirmDialog).toBeHidden()
  await expect(parent).toBeChecked()
  expect(server.challenges).toEqual([{ actionCode: "system.options.update", password: "test-password", code: "222222" }])
})

test("settings hide the section for an empty answer and show retry for an error", async ({ page }) => {
  const server = await fixture(page, { options: [] })
  server.failList(true)
  await page.goto(settingsHref)
  await expect(page.getByRole("heading", { name: sectionTitle })).toBeVisible()
  await expect(page.getByText("Не удалось загрузить функциональные опции.")).toBeVisible()
  server.failList(false)
  await page.getByRole("button", { name: "Повторить" }).click()
  await expect(page.getByRole("heading", { name: "Производительность" })).toBeVisible()
  await expect(page.getByRole("button", { name: sectionTitle })).toHaveCount(0)
  await page.setViewportSize({ width: 650, height: 900 })
  await expect(page.getByRole("combobox", { name: "Раздел настроек" }).locator('option[value="functional-options"]')).toHaveCount(0)
})

test("form, related tree and related list offer only allowed basis targets from full source metadata", async ({ page }) => {
  const server = await fixture(page, { entities: [currencyMeta, counterpartyMeta, organizationMeta, ...documents] })
  await page.goto(invoicePath)
  await expect(page.locator('[data-field="description"] input')).toHaveValue(invoice.description ?? "")
  await page.getByRole("button", { name: "Создать на основании", exact: true }).click()
  await expect(page.getByRole("menuitem", { name: "Аренда ресурса", exact: true })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: /Вывод из автопарка/ })).toHaveCount(0)
  await page.keyboard.press("Escape")

  await openViaPalette(page, `${invoicePath}/related`)
  await page.getByRole("link", { name: "Инвойс в дереве" }).click({ button: "right" })
  await expect(page.getByRole("menuitem", { name: "Аренда ресурса" })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: "Вывод из автопарка" })).toHaveCount(0)
  await page.keyboard.press("Escape")
  await page.getByRole("link", { name: "Платёж в списке" }).click({ button: "right" })
  await expect(page.getByRole("menuitem", { name: "Аренда из платежа" })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: "Вывод из платежа" })).toHaveCount(0)
  expect(server.requests).toContain("/meta/crypto_payment")
  await page.keyboard.press("Escape")
})

test("disabled-option import fixes matchByCode and reports the rejected new row", async ({ page }) => {
  const server = await fixture(page)
  await page.goto(currencies)
  await expect(page.locator("#main-content").getByRole("alert")).toContainText(disabledMessage)
  await page.getByRole("button", { name: "Еще", exact: true }).click()
  await page.getByRole("menuitem", { name: "Загрузить из файла…" }).click()
  const dialog = page.getByRole("dialog", { name: /Загрузка из файла/ })
  await expect(dialog.getByText("Опция «Автопарк» выключена: загрузка только обновляет существующие объекты по коду")).toBeVisible()
  await dialog.locator('input[type="file"]').setInputFiles({
    name: "currencies.csv", mimeType: "text/csv", buffer: Buffer.from("Код\nUSD\nNEW\nANOTHER\n"),
  })
  const matchByCode = dialog.getByRole("checkbox", { name: "Обновлять элементы с тем же кодом" })
  await expect(matchByCode).toBeChecked()
  await expect(matchByCode).toBeDisabled()
  for (const [action, line] of [["Проверить", 3], ["Загрузить", 4]] as const) {
    await dialog.getByRole("button", { name: action, exact: true }).click()
    await expect(dialog.getByText(`Строка ${line}, «Код»: Опция «Автопарк» выключена`)).toBeVisible()
    await expect(dialog.getByText("Файл не загружен", { exact: true })).toBeVisible()
  }
  expect(server.imports.map(({ matchByCode, dryRun }) => ({ matchByCode, dryRun }))).toEqual([
    { matchByCode: true, dryRun: true }, { matchByCode: true, dryRun: false },
  ])
})

test("changing a field option refreshes an open form and preserves the draft", async ({ page }) => {
  await fixture(page, { options: [{ ...fleet, enabled: true }, independent] })
  await page.goto(`${currencies}/new`)
  await currencyName(page).fill("Черновик")
  const field = page.locator('[data-field="isoCode"] input')
  await expect(field).toHaveCount(0)
  for (const enabled of [true, false]) {
    await openViaPalette(page, settingsHref)
    const toggle = page.getByRole("switch", { name: independent.label })
    await toggle.click()
    await expect(toggle).toBeChecked({ checked: enabled })
    await page.locator(`[data-tab-id="${currencies}/new"]`).click()
    await expect(currencyName(page)).toHaveValue("Черновик")
    if (enabled) await expect(field).toBeVisible()
    else await expect(field).toHaveCount(0)
  }
})

test("hiding a report dimension discards previously grouped rows and updates the next query", async ({ page }) => {
  const server = await fixture(page, { options: [{ ...independent, enabled: true }] })
  const report = "/reports/document-journal"
  const selections: string[][] = []
  await page.route("**/api/v1/reports/document-journal**", async route => {
    const path = new URL(route.request().url()).pathname
    const detailed = server.mutations.at(-1)?.enabled ?? true
    if (path.endsWith("/metadata")) {
      const columns = [{ key: "number", label: "Документ", type: "string" }]
      if (detailed) columns.push({ key: "lot", label: "Партия", type: "string" })
      return json(route, {
        key: "document-journal", name: "Проверка детализации", filters: [], columns,
        availableFields: columns.map(col => ({ ...col, name: col.key, kind: "dimension" })),
      })
    }
    if (path.includes("variants")) return json(route, [])
    selections.push(route.request().postDataJSON().select)
    const row = detailed ? { number: "Старая строка", lot: "L1" } : { number: "Новая строка" }
    return json(route, { items: [row], totalItems: 1, truncated: false })
  })
  await page.goto(report)
  const generate = page.getByRole("button", { name: "Сформировать", exact: true })
  await generate.click()
  await expect(page.getByText("Старая строка")).toBeVisible()
  await openViaPalette(page, settingsHref)
  const toggle = page.getByRole("switch", { name: independent.label })
  await toggle.click()
  await expect(toggle).not.toBeChecked()
  await page.locator(`[data-tab-id="${report}"]`).click()
  await expect(page.getByText("Старая строка")).toHaveCount(0)
  await generate.click()
  await expect(page.getByText("Новая строка")).toBeVisible()
  expect(selections).toEqual([["number", "lot"], ["number"]])
})

test("disabling a field option on a dirty form strips the hidden field and saves cleanly", async ({ page }) => {
  const server = await fixture(page, {
    entities: [currencyMeta, counterpartyMeta, organizationMeta, ...documents],
    options: [{ ...fleet, enabled: true }, { ...independent, enabled: true }],
    invoiceOptionField: true,
  })
  await page.goto(invoicePath)
  const description = page.locator('[data-field="description"] input')
  const externalId = page.locator('[data-field="externalId"] input')
  await expect(externalId).toBeVisible()
  await description.fill("Обновлённый инвойс")
  await externalId.fill("EXT-99")

  await openViaPalette(page, settingsHref)
  const toggle = page.getByRole("switch", { name: independent.label })
  await expect(toggle).toBeChecked()
  await toggle.click()
  await expect(toggle).not.toBeChecked()

  await page.locator(`[data-tab-id="${invoicePath}"]`).click()
  await expect(externalId).toHaveCount(0)
  await expect(description).toHaveValue("Обновлённый инвойс")

  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => server.invoiceUpdates).toHaveLength(1)
  expect(server.invoiceUpdates[0]).toMatchObject({ description: "Обновлённый инвойс" })
  expect(server.invoiceUpdates[0]).not.toHaveProperty("externalId")
})
