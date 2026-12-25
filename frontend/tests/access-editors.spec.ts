import { expect, test, type Page } from "@playwright/test"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const buyer = { id: "01900000-0000-7000-8000-000000000001", code: "buyer", name: "Закупщик", isSystem: false, userCount: 1 }
const clerk = { id: "01900000-0000-7000-8000-000000000002", code: "clerk", name: "Оператор", isSystem: false, userCount: 1 }
const read = { id: "01900000-0000-7000-8000-000000000011", code: "catalog:probe:read", name: "Пробы: чтение", resource: "probe", action: "read" }

/** The permissions of `buyer`, or of every role, answer 500 while the switch is on. */
async function setup(page: Page) {
  const broken = { role: true, all: false }
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    const fail = () => json(route, { code: "INTERNAL", message: "boom" }, 500)
    if (path === "/api/v1/auth/roles") return json(route, { items: [buyer, clerk], total: 2 })
    if (path === "/api/v1/auth/permissions") return broken.all ? fail() : json(route, { items: [read], total: 1 })
    if (path === `/api/v1/auth/roles/${buyer.id}/permissions` && broken.role) return fail()
    if (/^\/api\/v1\/auth\/roles\/[^/]+\/permissions$/.test(path)) return json(route, { items: [read], total: 1 })
    if (path === `/api/v1/auth/roles/${buyer.id}`) return json(route, buyer)
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  return broken
}

test("a role whose permissions did not load is not shown as having none", async ({ page }) => {
  const broken = await setup(page)
  await page.goto("/admin/access-matrix")
  const main = page.locator("#main-content")
  const error = main.getByRole("alert")
  await expect(error).toContainText("Не удалось загрузить права ролей: Закупщик.")
  await main.getByText("Администрирование", { exact: true }).click()
  const cells = main.getByRole("row").filter({ hasText: "Пробы" }).getByRole("cell")
  await expect(cells.nth(1)).toContainText("Нет данных")
  await expect(cells.nth(2)).toHaveText("R")

  // The editor would save the empty set over the role's real permissions.
  await main.getByRole("columnheader", { name: "Закупщик" }).click()
  await expect(page.getByRole("dialog", { name: "Закупщик" })).toHaveCount(0)

  broken.role = false
  await error.getByRole("button", { name: "Повторить" }).click()
  await expect(main.getByRole("columnheader", { name: "Закупщик" })).toBeVisible()
  await expect(error).toHaveCount(0)
  await main.getByRole("columnheader", { name: "Закупщик" }).click()
  await expect(page.getByRole("dialog", { name: "Закупщик" })).toContainText("1 разрешений")
})

test("the matrix that did not load can be loaded again", async ({ page }) => {
  const broken = await setup(page)
  broken.all = true
  await page.goto("/admin/access-matrix")
  const main = page.locator("#main-content")
  await expect(main.getByRole("alert")).toContainText("Не удалось загрузить матрицу доступа.")
  broken.all = broken.role = false
  await main.getByRole("button", { name: "Повторить" }).click()
  await expect(main.getByRole("columnheader", { name: "Оператор" })).toBeVisible()
})

test("the list of roles does not open the editor without the role's permissions", async ({ page }) => {
  const broken = await setup(page)
  await page.goto("/admin/users")
  await page.getByRole("tab", { name: "Роли" }).click()
  const row = page.locator("#main-content").getByText("Закупщик", { exact: true })
  await row.click()
  await expect(page.getByText("Не удалось загрузить права роли «Закупщик»")).toBeVisible()
  await expect(page.getByRole("dialog", { name: "Закупщик" })).toHaveCount(0)
  broken.role = false
  await row.click()
  await expect(page.getByRole("dialog", { name: "Закупщик" })).toContainText("1 разрешений")
})

test("a security profile that did not load offers no empty form to save", async ({ page }) => {
  const id = "01900000-0000-7000-8000-000000000021"
  let broken = true
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === `/api/v1/security/profiles/${id}`) {
      return broken ? json(route, { code: "INTERNAL", message: "boom" }, 500) : json(route, {
        id, code: "limited", name: "Ограниченный", description: "", isSystem: false,
        dimensions: { organization: [buyer.id] }, fieldPolicies: [], policyRules: [], userCount: 0,
        createdAt: "2026-12-01T10:00:00Z", updatedAt: "2026-12-01T10:00:00Z",
      })
    }
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto(`/admin/security-profiles/${id}`)
  const main = page.locator("#main-content")
  await expect(main.getByRole("alert")).toContainText("Не удалось загрузить профиль безопасности.")
  await expect(main.getByRole("button", { name: "Сохранить" })).toHaveCount(0)
  broken = false
  await main.getByRole("button", { name: "Повторить" }).click()
  await expect(main.getByRole("heading", { name: "Ограниченный" })).toBeVisible()
  await expect(main.getByRole("tab", { name: /Доступ к данным/ })).toContainText("1")
})

test("the copy of a security profile is made by the server from the whole source", async ({ page }) => {
  const source = {
    id: "01900000-0000-7000-8000-000000000021", code: "limited", name: "Ограниченный", isSystem: false, userCount: 0,
    dimensions: {}, fieldPolicies: [], policyRules: [], createdAt: "2026-12-01T10:00:00Z", updatedAt: "2026-12-01T10:00:00Z",
  }
  const posts: { path: string; body: JsonObject }[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (route.request().method() === "POST" && path.startsWith("/api/v1/security/")) {
      posts.push({ path, body: jsonObjectSchema.parse(route.request().postDataJSON()) })
      return json(route, { ...source, id: buyer.id, code: "limited_copy" }, 201)
    }
    if (path === "/api/v1/security/profiles") return json(route, { items: [source] })
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto("/admin/security-profiles")
  const card = page.locator("#main-content").getByRole("heading", { name: "Ограниченный" })
  await card.hover()
  await page.locator("#main-content button[aria-haspopup=menu]").click()
  await page.getByRole("menuitem", { name: "Дублировать" }).click()
  await expect(page.getByText("Профиль скопирован")).toBeVisible()
  expect(posts).toEqual([{ path: `/api/v1/security/profiles/${source.id}/copy`, body: { code: "limited_copy", name: "Ограниченный (копия)" } }])
})

test("the user card tells a failed load from an empty list", async ({ page }) => {
  let broken = true
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/users") return json(route, { items: [{ ...admin, roles: [] }], total: 1 })
    if (path === "/api/v1/auth/roles" || path === "/api/v1/security/profiles") {
      return broken ? json(route, { code: "INTERNAL", message: "boom" }, 500) : json(route, { items: path.endsWith("roles") ? [buyer] : [] })
    }
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto("/admin/users")
  await page.locator("#main-content").getByText(admin.email).first().click()
  const card = page.getByRole("dialog")
  await expect(card.getByText("Не удалось загрузить роли.")).toBeVisible()
  await expect(card.getByText("Не удалось загрузить профили безопасности.")).toBeVisible()
  await expect(card.getByText("Нет доступных ролей")).toHaveCount(0)
  broken = false
  await card.getByRole("button", { name: "Повторить" }).first().click()
  await expect(card.getByText("Закупщик")).toBeVisible()
})

test("the users of a security profile that did not load are not shown as none", async ({ page }) => {
  const id = "01900000-0000-7000-8000-000000000021"
  let broken = true
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === `/api/v1/security/profiles/${id}`) return json(route, {
      id, code: "limited", name: "Ограниченный", isSystem: false, dimensions: {}, fieldPolicies: [], policyRules: [], userCount: 1,
      createdAt: "2026-12-01T10:00:00Z", updatedAt: "2026-12-01T10:00:00Z",
    })
    if (path === `/api/v1/security/profiles/${id}/users`) {
      return broken ? json(route, { code: "INTERNAL", message: "boom" }, 500) : json(route, { items: [{ id: buyer.id, email: "clerk@example.test", fullName: "Кладовщик" }] })
    }
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto(`/admin/security-profiles/${id}`)
  await page.getByRole("tab", { name: /Пользователи/ }).click()
  const main = page.locator("#main-content")
  await expect(main.getByText("Не удалось загрузить пользователей профиля.")).toBeVisible()
  await expect(main.getByText("Нет привязанных пользователей")).toHaveCount(0)
  broken = false
  await main.getByRole("button", { name: "Повторить" }).click()
  await expect(main.getByText("clerk@example.test")).toBeVisible()
})

test("the last restriction and the description taken off a security profile are saved", async ({ page }) => {
  const profile = {
    id: "01900000-0000-7000-8000-000000000021", code: "limited", name: "Ограниченный", description: "Только свой склад", isSystem: false, userCount: 0,
    dimensions: {}, entityDimensions: { probe: { organization: [buyer.id] } }, fieldPolicies: [], policyRules: [],
    createdAt: "2026-12-01T10:00:00Z", updatedAt: "2026-12-01T10:00:00Z",
  }
  const saved: JsonObject[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === `/api/v1/security/profiles/${profile.id}`) {
      if (route.request().method() === "PUT") saved.push(jsonObjectSchema.parse(route.request().postDataJSON()))
      return json(route, profile)
    }
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto(`/admin/security-profiles/${profile.id}`)
  await page.getByPlaceholder("Описание профиля безопасности...").fill("")
  await page.getByRole("tab", { name: /Доступ к данным/ }).click()
  await page.getByRole("heading", { name: "probe" }).locator("xpath=../..").getByRole("button").click()
  await page.getByRole("button", { name: "Сохранить" }).click()
  await expect(page.getByText("Профиль сохранён")).toBeVisible()
  expect(saved).toEqual([{ code: "limited", name: "Ограниченный", description: "", dimensions: {}, entityDimensions: {}, fieldPolicies: [] }])
})

test("a special right has its own badge and the name given by the server", async ({ page }) => {
  const permission = (code: string, name: string, resource: string, action: string, n: number) =>
    ({ id: `01900000-0000-7000-8000-0000000000${n}`, code, name, resource, action })
  const items = [
    permission("document:order:read", "Заказы: чтение", "order", "read", 31),
    permission("document:order:reopen", "Заказы: возобновление закрытого заказа", "order", "reopen", 32),
    permission("processing:labels:run", "Печать этикеток: запуск", "processing_labels", "run", 33),
  ]
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/roles") return json(route, { items: [buyer], total: 1 })
    if (path === "/api/v1/auth/permissions" || path === `/api/v1/auth/roles/${buyer.id}/permissions`) return json(route, { items, total: items.length })
    if (path === `/api/v1/auth/roles/${buyer.id}`) return json(route, buyer)
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto("/admin/access-matrix")
  const main = page.locator("#main-content")
  await main.getByText("Администрирование", { exact: true }).click()
  await main.getByText("Обработки", { exact: true }).click()
  const cell = main.getByRole("row").filter({ hasText: "Заказы" }).getByRole("cell").nth(1)
  await expect(cell).toHaveText("R+")
  await cell.getByText("+").hover()
  await expect(page.getByRole("tooltip")).toHaveText("Возобновление закрытого заказа: Разрешено")
  // Moving slowly along the top edge, under the open hint, names the badge the pointer is on,
  // also when it soon comes back to the badge it has left.
  const hint = page.locator("[data-state$=open] > [role=tooltip]")
  const [from, to] = [(await cell.getByText("R", { exact: true }).boundingBox())!, (await cell.getByText("+").boundingBox())!]
  await page.mouse.move(from.x + 3, from.y + 3)
  await expect(hint).toHaveText("Чтение: Разрешено")
  await page.mouse.move(to.x + 3, to.y + 3, { steps: 12 })
  await expect(hint).toHaveText("Возобновление закрытого заказа: Разрешено")
  await expect(main.getByRole("row").filter({ hasText: "Печать этикеток" }).getByRole("cell").nth(1)).toHaveText("+")

  // The legend names what the table has and nothing else.
  await expect(main.getByText("Особое право, название — при наведении")).toBeVisible()
  await expect(main.getByText("RЧтение", { exact: true })).toBeVisible()
  await expect(main.getByText("Управление")).toHaveCount(0)

  await main.getByRole("columnheader", { name: "Закупщик" }).click()
  await expect(page.getByRole("dialog", { name: "Закупщик" }).getByText("Возобновление закрытого заказа")).toBeVisible()
})

test("the groups of the matrix stay at the left edge when it scrolls sideways", async ({ page }) => {
  const roles = Array.from({ length: 20 }, (_, n) => ({ ...clerk, id: `01900000-0000-7000-8000-0000000001${n + 10}`, code: `clerk_${n}`, name: `Оператор ${n}` }))
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/roles") return json(route, { items: roles, total: roles.length })
    if (path === "/api/v1/auth/permissions" || /^\/api\/v1\/auth\/roles\/[^/]+\/permissions$/.test(path)) return json(route, { items: [read], total: 1 })
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto("/admin/access-matrix")
  const main = page.locator("#main-content")
  const group = main.getByText("Администрирование", { exact: true })
  await group.click()
  const name = main.getByRole("row").filter({ hasText: "Пробы" }).getByRole("cell").first()
  const role = main.getByRole("columnheader", { name: "Оператор 0", exact: false }).first()
  const left = async (target: typeof group) => (await target.boundingBox())!.x
  const [groupLeft, nameLeft, roleLeft] = [await left(group), await left(name), await left(role)]
  await main.getByRole("table").evaluate((table) => { table.closest("[data-radix-scroll-area-viewport]")!.scrollLeft = 300 })
  await expect.poll(() => left(role)).toBeCloseTo(roleLeft - 300, 0)
  expect(await left(name)).toBeCloseTo(nameLeft, 0)
  expect(await left(group)).toBeCloseTo(groupLeft, 0)
})

test("accumulation and information registers are separate groups wherever rights are set", async ({ page }) => {
  const register = (key: string, label: string, registerKind: string, n: number) => ({
    entity: { key, name: key, type: "register", registerKind, presentation: { singular: label, plural: label }, readPermission: `register:${key}:read` },
    permission: { id: `01900000-0000-7000-8000-0000000000${n}`, code: `register:${key}:read`, name: `${label}: чтение`, resource: key, action: "read" },
  })
  const registers = [register("stock", "Запасы", "accumulation", 41), register("item_prices", "Цены номенклатуры", "information", 42)]
  const items = registers.map((r) => r.permission)
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, registers.map((r) => r.entity))
    if (path === "/api/v1/auth/roles") return json(route, { items: [buyer], total: 1 })
    if (path === "/api/v1/auth/permissions" || path === `/api/v1/auth/roles/${buyer.id}/permissions`) return json(route, { items, total: items.length })
    if (path === `/api/v1/auth/roles/${buyer.id}`) return json(route, buyer)
    return json(route, commonAPIResponse(path, admin) ?? { items: [], total: 0 })
  })
  await page.goto("/admin/access-matrix")
  const main = page.locator("#main-content")
  await main.getByText("Регистры накопления", { exact: true }).click()
  await main.getByText("Регистры сведений", { exact: true }).click()
  await expect(main.locator("tbody").getByRole("row")).toHaveText([/^Регистры накопления1$/, /^ЗапасыR$/, /^Регистры сведений1$/, /^Цены номенклатурыR$/])

  await main.getByRole("columnheader", { name: "Закупщик" }).click()
  const editor = page.getByRole("dialog", { name: "Закупщик" })
  await expect(editor.getByRole("button", { name: /Регистры накопления/ })).toBeVisible()
  await expect(editor.getByRole("button", { name: /Регистры сведений/ })).toBeVisible()

  await page.goto("/admin/security-profiles/new")
  await page.getByRole("tab", { name: /Доступность полей/ }).click()
  await expect(main.getByText("Регистры накопления", { exact: true }).locator("xpath=..").getByRole("button")).toHaveText(["Запасы"])
  await expect(main.getByText("Регистры сведений", { exact: true }).locator("xpath=..").getByRole("button")).toHaveText(["Цены номенклатуры"])
})
