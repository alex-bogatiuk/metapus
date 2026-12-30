import { test, expect, type Page } from "@playwright/test"
import { installSession, erpUser, commonAPIResponse, ids, json } from "./helpers"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"

const key = "customer_events"
const path = "/processings/" + key
const permission = "processing:" + key + ":"
const meta: ProcessingMetadataResponse = {
  key,
  label: "Обращения клиентов",
  description: "Регистрация",
  subsystem: "Продажи",
  url: path,
  fields: [],
  tableParts: [],
  type: "processing",
  permission: permission + "run",
  commands: ["list", "open", "find", "change", "register", "contacts"].map((name) => ({
    key: name,
    label: name,
    mode: ["list", "open", "find"].includes(name) ? "view" : "sync",
    preview: name !== "register" && name !== "change",
    sensitive: false,
    permission: permission + (["list", "open", "find"].includes(name) ? "run" : name),
  })),
}
const at = "2026-06-02T06:00:00Z"

async function open(page: Page, role: "manager" | "accountant", service: boolean) {
  const permissions =
    role === "manager" ? ["run", "register", "change", "contacts"].map((code) => permission + code) : []
  const user = { ...erpUser, isAdmin: false, roles: [{ id: ids.user, name: role, isSystem: true, code: role }] }
  const writes: JsonObject[] = []
  const errors: string[] = []
  page.on("pageerror", (e) => errors.push(e.message))
  await installSession(page, user)
  const history: JsonObject[] = []
  const row: JsonObject = {
    id: ids.wallet,
    organizationId: ids.user,
    organization: "Магазин",
    createdAt: at,
    channel: "phone",
    caller: "",
    customer: "",
    phone: "5551122",
    email: "",
    subject: "Подбор",
    goal: "",
    employee: "",
    person: "",
    state: "open",
    version: 0,
    result: "",
    refusal: "",
    history,
  }
  await page.route("**/api/v1/**", (route) => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname.endsWith("/auth/me/permissions")) return json(route, { items: permissions })
    if (pathname.endsWith("/options"))
      return json(
        route,
        ["work_orders", "auto_service"].map((key) => ({ key, label: key, enabled: service })),
      )
    if (pathname === "/api/v1/processings") return json(route, permissions.length ? [meta] : [])
    if (pathname.startsWith("/api/v1" + path)) {
      if (!permissions.length) {
        errors.push(pathname)
        return json(route, { message: "Доступ запрещён" }, 403)
      }
      if (pathname.endsWith(path)) return json(route, meta)
      const cmd = pathname.split("/").at(-2)
      const p: JsonObject = req.postDataJSON()
      if (pathname.endsWith("/run")) {
        if (!req.headers()["idempotency-key"]) errors.push("Нет ключа записи")
        writes.push(p)
        if (p.action === "link") {
          row.customerId = p.customerId
          row.customer = "Анна"
        }
        history.push({ at, actor: ids.user, action: p.action || "register", detail: p.note || "" })
        row.version = history.length
        return json(route, { result: { message: "Записано", data: { id: row.id } } })
      }
      const data =
        cmd === "list"
          ? { items: writes.length ? [row] : [] }
          : cmd === "open"
            ? row
            : cmd === "contacts"
              ? []
              : p.action === "organization"
                ? [{ id: ids.user, name: "Магазин", code: "1" }]
                : [
                    { id: ids.merchant, name: "Анна", code: "C1" },
                    { id: ids.address, name: "Алексей", code: "C2" },
                  ]
      return json(route, { message: "Готово", data })
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  await page.goto("/")
  return { writes, errors }
}

for (const service of [false, true]) {
  test("Обращение без карточки и явный выбор клиента · сервис " + service, async ({ page }) => {
    test.setTimeout(120000)
    const { writes, errors } = await open(page, "manager", service)
    await page
      .locator('[data-sidebar="menu-button"]')
      .filter({ hasText: /^Продажи$/ })
      .click()
    await page.getByRole("link", { name: "Обращения клиентов" }).click()
    const click = (name: string) => page.getByRole("button", { name, exact: true }).click()
    await click("Новое обращение")
    await page.getByLabel("Телефон", { exact: true }).fill("5551122")
    await expect(page.getByRole("combobox", { name: "Организация" })).toContainText("Магазин")
    await click("Зарегистрировать")
    await click("Добавить заметку")
    await page.getByLabel("Заметка", { exact: true }).fill("Важная заметка")
    await page.keyboard.press("Control+s")
    await expect(page.getByText("Важная заметка")).toBeVisible()
    await click("К списку")
    await click("5551122")
    await click("Связать с клиентом")
    await page.getByRole("combobox", { name: "Клиент", exact: true }).click()
    await expect(page.getByRole("option")).toHaveCount(2)
    expect(writes).toHaveLength(2)
    await page.getByRole("option", { name: "Анна · C1" }).click()
    await click("Связать")
    await expect(page.getByRole("heading", { name: "Анна" })).toBeVisible()
    await expect(page.getByText("Важная заметка")).toBeVisible()
    expect(page.url()).not.toContain("5551122")
    await click("Добавить заметку")
    await page.getByLabel("Заметка", { exact: true }).fill("Черновик")
    await page.goBack()
    await expect(page.getByRole("dialog")).toHaveCount(0)
    await expect(page.getByLabel("Поиск обращений")).toBeVisible()
    await page.goForward()
    await expect(page.getByRole("heading", { name: "Анна" })).toBeVisible()
    await expect(page.getByText("Черновик")).toHaveCount(0)
    expect(writes).toHaveLength(3)
    expect(writes[0].customerId).toBeUndefined()
    expect(writes[2]).toMatchObject({ customerId: ids.merchant, eventId: ids.wallet, version: 2, action: "link" })
    expect(errors).toEqual([])
  })
}

test("У бухгалтера нет пункта обращений", async ({ page }) => {
  const { errors } = await open(page, "accountant", true)
  await expect(page.getByText("Навигация", { exact: true })).toBeVisible()
  await expect(page.locator('[data-sidebar="menu-button"]').filter({ hasText: /^Продажи$/ })).toHaveCount(0)
  expect(errors).toEqual([])
})
