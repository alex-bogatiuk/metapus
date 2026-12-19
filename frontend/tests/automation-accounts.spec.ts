import { expect, test, type Page } from "@playwright/test"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import type { AccountType } from "@/types/automation"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const timestamp = "2026-01-01T00:00:00Z"
const account = (id: string, name: string, accountType: AccountType, config: JsonObject, isActive = true) => ({
  id, name, accountType, config, isActive, status: isActive ? "active" : "disabled",
  channelCount: 0, deletionMark: false, version: 3, createdAt: timestamp, updatedAt: timestamp,
})
const fixtures = [
  account(ids.user, "Slack example", "slack", {}),
  account(ids.merchant, "Rocket example", "rocketchat", { base_url: "https://chat.example.com", user_id: "user" }),
  account(ids.wallet, "Disabled webhook", "webhook", { auth_type: "header", header_name: "X-Secret", headers: { "X-Custom": "value" }, retryLimit: 7 }, false),
  account(ids.network, "Telegram example", "telegram", { parse_mode: "Markdown" }),
]
const existingChannel = {
  id: ids.address, name: "Existing Slack", accountId: ids.user, accountName: "Slack example", accountType: "slack",
  destination: { channel_id: "C123", headers: { "X-Custom": "value" }, retries: 3 },
  isActive: false, deletionMark: false, version: 2, ruleCount: 0, createdAt: timestamp, updatedAt: timestamp,
}

async function setup(page: Page) {
  await installSession(page, admin)
  const writes: { path: string; body: JsonObject }[] = []
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    const method = route.request().method()
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin"] })
    if (path === "/api/v1/system/automation-accounts" && method === "GET") return json(route, fixtures)
    if (path === "/api/v1/system/automation-channels" && method === "GET") return json(route, [existingChannel])
    if (path === "/api/v1/system/automation-rules") return json(route, [])
    if (path.includes("/system/automation-") && ["POST", "PUT"].includes(method)) {
      const body = jsonObjectSchema.parse(route.request().postDataJSON())
      writes.push({ path, body })
      if (method === "POST") return json(route, { id: ids.token }, 201)
      if (path.includes("automation-accounts")) {
        const original = fixtures.find(item => path.endsWith(item.id))
        return json(route, { ...original, ...body, organizationId: undefined, version: 4 })
      }
      return json(route, { ...existingChannel, ...body, version: 3 })
    }
    const common = commonAPIResponse(path, admin)
    return json(route, common ?? { items: [] })
  })
  await page.goto("/admin", { waitUntil: "domcontentloaded" })
  await page.getByRole("button", { name: /Интеграции и автоматизации/ }).click()
  return writes
}

async function openAccount(page: Page, type: string, name: string) {
  await page.getByRole("button", { name: "Добавить аккаунт", exact: true }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByLabel("Наименование").fill(name)
  await dialog.getByLabel("Тип аккаунта").click()
  await page.getByRole("option", { name: type, exact: true }).click()
  return dialog
}

test("creates Slack, Rocket.Chat and SMTP accounts with required settings", async ({ page }) => {
  const writes = await setup(page)
  await page.getByRole("tab", { name: /Аккаунты/ }).click()

  let dialog = await openAccount(page, "Slack", "Slack new")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog.getByLabel("Bot User OAuth Token")).toBeFocused()
  await expect(dialog.getByLabel("Bot User OAuth Token")).toHaveAttribute("aria-describedby", "account-credentials-error")
  expect(writes).toHaveLength(0)
  await dialog.getByLabel("Bot User OAuth Token").fill("xoxb-fake")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes[0].body).toEqual({ name: "Slack new", accountType: "slack", config: {}, isActive: true, credentials: "xoxb-fake" })

  dialog = await openAccount(page, "Rocket.Chat", "Rocket new")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog.getByLabel(/Адрес сервера/)).toBeFocused()
  await expect(dialog.getByLabel(/Адрес сервера/)).toHaveAttribute("aria-describedby", "account-base_url-error")
  expect(writes).toHaveLength(1)
  await dialog.getByLabel(/Адрес сервера/).fill("https://chat.example.com")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog.getByLabel(/ID пользователя/)).toBeFocused()
  expect(writes).toHaveLength(1)
  await dialog.getByLabel(/ID пользователя/).fill("user-id")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog.getByLabel("Personal Access Token")).toBeFocused()
  expect(writes).toHaveLength(1)
  await dialog.getByLabel("Personal Access Token").fill("fake-pat")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes[1].body).toEqual({ name: "Rocket new", accountType: "rocketchat", config: { base_url: "https://chat.example.com", user_id: "user-id" }, isActive: true, credentials: "fake-pat" })

  dialog = await openAccount(page, "Email SMTP", "Email new")
  await dialog.getByLabel(/SMTP Host/).fill("smtp.example.com")
  await dialog.getByLabel("SMTP Port").fill("465")
  await dialog.getByLabel(/From \(email\)/).fill("from@example.com")
  await dialog.getByLabel("SMTP Password").fill("fake-password")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes[2].body).toEqual({ name: "Email new", accountType: "email", config: { smtp_host: "smtp.example.com", smtp_port: "465", from: "from@example.com" }, isActive: true, credentials: "fake-password" })
})

test("empty Telegram parse mode and edits preserve unknown typed config and activity", async ({ page }) => {
  const errors: string[] = []
  page.on("pageerror", error => errors.push(error.message))
  const writes = await setup(page)
  await page.getByRole("tab", { name: /Аккаунты/ }).click()
  let dialog = await openAccount(page, "Telegram Bot", "Telegram new")
  await dialog.getByRole("button", { name: "Создать" }).click()
  await expect(dialog.getByLabel("Bot Token")).toBeFocused()
  expect(writes).toHaveLength(0)
  await dialog.getByRole("button", { name: "Отменить" }).click()
  dialog = page.getByRole("dialog")
  await page.getByRole("button", { name: "Изменить Telegram example" }).click()
  await dialog.getByLabel("Parse Mode").click()
  await page.getByRole("option", { name: "Не задан" }).click()
  await expect(dialog.getByLabel("Parse Mode")).toHaveText("Не задан")
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes[0].body.config).toEqual({})
  await page.getByRole("button", { name: "Изменить Disabled webhook" }).click()
  await dialog.getByLabel("Header Name").fill("")
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes[1].body).toMatchObject({ isActive: false, config: { auth_type: "header", headers: { "X-Custom": "value" }, retryLimit: 7 } })
  expect(writes[1].body.config).toEqual({ auth_type: "header", headers: { "X-Custom": "value" }, retryLimit: 7 })
  expect(errors).toEqual([])
})

test("Slack and Rocket.Chat destinations are validated and unknown channel config survives edits", async ({ page }) => {
  const writes = await setup(page)
  await page.getByRole("tab", { name: /Каналы/ }).click()
  const dialog = page.getByRole("dialog")
  for (const data of [
    { name: "Slack new", account: "Slack example", label: /ID канала/, value: "C0123", destination: { channel_id: "C0123" } },
    { name: "Rocket new", account: "Rocket example", label: /ID комнаты/, value: "room-id", destination: { room_id: "room-id" } },
  ]) {
    await page.getByRole("button", { name: "Добавить канал", exact: true }).click()
    await dialog.getByLabel("Наименование").fill(data.name)
    await dialog.getByLabel("Аккаунт").click()
    await page.getByRole("option", { name: new RegExp(data.account) }).click()
    const before = writes.length
    await dialog.getByRole("button", { name: "Создать" }).click()
    await expect(dialog.getByLabel(data.label)).toBeFocused()
    await expect(dialog.getByLabel(data.label)).toHaveAttribute("aria-invalid", "true")
    expect(writes).toHaveLength(before)
    await dialog.getByLabel(data.label).fill(data.value)
    await dialog.getByRole("button", { name: "Создать" }).click()
    await expect(dialog).toHaveCount(0)
    expect(writes[before].body.destination).toEqual(data.destination)
  }
  await page.getByRole("button", { name: "Изменить Existing Slack" }).click()
  await dialog.getByLabel(/ID канала/).fill("C456")
  await dialog.getByRole("button", { name: "Сохранить" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes[2].body.destination).toEqual({ channel_id: "C456", headers: { "X-Custom": "value" }, retries: 3 })
  expect(writes[2].body.isActive).toBe(false)
})
