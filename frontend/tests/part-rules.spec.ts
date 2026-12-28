import { expect, test, type Page } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, ids, installSession, json } from "./helpers"

const lookup = "/processings/part_lookup"
const load = "/processings/load_part_rules"
const read = ["catalog:part_brand:read", "catalog:part_brand_synonym:read", "catalog:vehicle_model:read", "catalog:vehicle_trim:read",
  "register:part_crosses:read", "register:part_fitments:read", "processing:part_lookup:run"]
const write = [...read, "register:part_crosses:update", "register:part_fitments:update", "processing:load_part_rules:run"]
const permission = "processing:load_part_rules:load"
const command = (key: string, label: string, preview = false) => ({
  key, label, mode: preview ? "view" : "atomic", preview, sensitive: false, permission: key === "load" ? permission : "",
})

async function setup(page: Page, permissions: string[], service = false) {
  const calls: JsonObject[] = []
  const errors: string[] = []
  page.on("pageerror", e => errors.push(e.message))
  page.on("console", message => { if (message.type() === "error") errors.push(message.text()) })
  const meta: ProcessingMetadataResponse[] = [
    { key: "part_lookup", label: "Проверка замен", url: lookup, subsystem: "Продажи", permission: "processing:part_lookup:run",
      description: "", type: "processing", tableParts: [], fields: [], commands: [command("find", "Проверить замены", true)] },
    { key: "load_part_rules", label: "Загрузка кроссов и применяемости", url: load, subsystem: "Закупки и склад", permission: "processing:load_part_rules:run",
      description: "", type: "processing", tableParts: [], fields: [{ name: "file", label: "Файл правил", type: "file", required: true }],
      commands: [command("check", "Проверить файл"), ...(permissions.includes(permission) ? [command("load", "Загрузить")] : [])] },
  ]
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: permissions })
    if (path === "/options") return json(route, [{ key: "auto_service", label: "Автосервис", layer: "addon", enabled: service, enabledByDefault: false, dependsOn: [] }])
    if (path === "/processings") return json(route, meta.filter(m => permissions.includes(m.permission)))
    const form = meta.find(m => m.url === path)
    if (form) return json(route, form)
    if (path === "/catalog/vehicle-models/lookup") return json(route, { items: [{ id: ids.token, name: "Golf", code: "G" }], hasMore: false })
    if (path === "/catalog/vehicle-trims/lookup") return json(route, { items: [{ id: ids.wallet, name: "TDI", code: "D" }], hasMore: false })
    if (path === lookup + "/commands/find/preview") {
      const params = req.postDataJSON()
      calls.push(params)
      const part = { brand: "Bosch", article: "OC90", source: "", kind: "", priority: 0, bilateral: false, reverse: false, fitment: { status: "check", note: "" } }
      const other = { ...part, brand: "Mann", article: "W71275", source: "Завод", kind: "Прямой дубликат", priority: 1,
        fitment: params.trimId ? { status: "fits", note: "Передняя ось" } : part.fitment }
      return json(route, { message: "Проверено", data: params.brand === "MANN" ? [other] : [part, other] })
    }
    if (path === load + "/jobs") return json(route, [])
    if (path === load + "/files") return json(route, { id: ids.address, chunkSize: 1024, chunks: 1 }, 201)
    if (path.includes("/chunks/")) return route.fulfill({ status: 204 })
    if (path.endsWith("/run")) {
      calls.push(req.postDataJSON())
      return json(route, { jobId: path.includes("/check/") ? ids.network : ids.outflow }, 202)
    }
    if (path.endsWith("/parameters")) return json(route, { file: ids.address })
    if (path.includes("/jobs/")) {
      const check = path.includes("/check/")
      return json(route, { id: check ? ids.network : ids.outflow, status: "completed", checkpoint: 0, fileName: "rules.csv", fileSize: 50,
        progress: { phase: "", rows: 1, applied: check ? 0 : 1, bytesRead: 50, errorCount: 0 }, errorCode: "", errorMessage: "",
        result: { message: check ? "Проверено строк — 1" : "Загружено строк — 1" } })
    }
    return json(route, commonAPIResponse(pathname) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  return { calls, errors }
}

for (const service of [false, true]) {
  test("manager checks a substitution and changes trim, service " + service, async ({ page }) => {
    const { calls, errors } = await setup(page, read, service)
    await page.goto(lookup)
    await page.locator('[data-sidebar="menu-button"]').filter({ hasText: /^Продажи$/ }).click()
    await expect(page.getByRole("dialog", { name: "Продажи" }).getByText("Проверка замен")).toBeVisible()
    await page.keyboard.press("Escape")
    const brand = page.getByLabel("Бренд", { exact: true })
    await brand.fill("Bosch")
    await brand.press("Tab")
    await page.keyboard.type("OC-90")
    await page.keyboard.press("Enter")
    const match = page.getByRole("row").filter({ hasText: "Завод" })
    await expect(match).toContainText("Нужна проверка")
    await expect(page.getByRole("combobox", { name: "Комплектация" })).toBeDisabled()
    await page.getByRole("combobox", { name: "Модель" }).click()
    await page.getByRole("option", { name: /Golf/ }).first().click()
    await expect(match).toHaveCount(0)
    await page.getByRole("combobox", { name: "Комплектация" }).click()
    await page.getByRole("option", { name: /TDI/ }).first().click()
    await page.getByRole("button", { name: "Проверить замены" }).click()
    await expect(match).toContainText("Подходит")
    await expect(match).toContainText("Передняя ось")
    expect(calls[1]).toEqual({ brand: "Bosch", article: "OC-90", modelId: ids.token, trimId: ids.wallet })
    await brand.fill("MANN")
    await page.getByLabel("Артикул", { exact: true }).fill("W71275")
    await page.keyboard.press("Enter")
    await expect(page.getByText("Для этого артикула нет направленных замен.")).toBeVisible()
    await page.setViewportSize({ width: 420, height: 780 })
    await expect(page.getByRole("button", { name: "Проверить замены" })).toBeInViewport()
    expect(errors).toEqual([])
  })
}

test("missing register rights close both forms", async ({ page }) => {
  const { calls } = await setup(page, ["processing:part_lookup:run", "processing:load_part_rules:run"])
  await page.goto(lookup)
  await expect(page.getByText(/Для проверки нужны права/)).toBeVisible()
  await page.goto(load)
  await expect(page.getByText(/Для загрузки нужны права/)).toBeVisible()
  await expect(page.getByLabel("Файл правил")).toHaveCount(0)
  expect(calls).toEqual([])
})

for (const allowed of [false, true]) {
  test("purchaser checks before loading, permission " + allowed, async ({ page }) => {
    const { calls, errors } = await setup(page, allowed ? [...write, permission] : write)
    await page.goto(load)
    await page.getByLabel("Файл правил").setInputFiles({ name: "rules.csv", mimeType: "text/csv", buffer: Buffer.from("Бренд;Артикул;Модель;Комплектация;Подходит;Примечание\nBosch;OC90;Golf;TDI;Да;Ось") })
    await page.getByRole("button", { name: "Проверить файл" }).click()
    await expect(page.getByText("Проверено строк — 1")).toBeVisible()
    const apply = page.getByRole("button", { name: "Загрузить проверенный файл" })
    if (allowed) {
      await apply.click()
      await expect(page.getByText("Загружено строк — 1")).toBeVisible()
    } else await expect(apply).toHaveCount(0)
    expect(calls).toEqual(Array(allowed ? 2 : 1).fill({ file: ids.address }))
    expect(errors).toEqual([])
  })
}

for (const editable of [false, true]) {
  test("cross register protects editing, update permission " + editable, async ({ page }) => {
    const { errors } = await setup(page, editable ? write : read)
    const register = { key: "part_crosses", name: "part_crosses", type: "register", registerKind: "information",
      presentation: { singular: "Кросс артикулов", plural: "Кроссы артикулов" }, readPermission: "register:part_crosses:read" }
    const fields = [
      { name: "brandId", type: "reference", label: "Бренд", referenceType: "part_brand", required: true },
      { name: "article", type: "string", label: "Артикул", required: true },
      { name: "targetBrandId", type: "reference", label: "Бренд аналога", referenceType: "part_brand", required: true },
      { name: "targetArticle", type: "string", label: "Артикул аналога", required: true },
      { name: "source", type: "string", label: "Источник", required: true }, { name: "kind", type: "string", label: "Тип аналога" },
      { name: "bilateral", type: "boolean", label: "Двусторонняя замена" }, { name: "priority", type: "number", label: "Приоритет" },
    ]
    const record = { brandId: ids.token, article: "OC90", targetBrandId: ids.wallet, targetArticle: "W71275",
      source: "Завод", kind: "Эконом", bilateral: false, priority: 2 }
    const changes: JsonObject[] = []
    await page.route("**/api/v1/**", route => {
      const req = route.request()
      const path = new URL(req.url()).pathname.slice("/api/v1".length)
      if (path === "/meta/entities") return json(route, [register])
      if (path === "/meta/part_crosses") return json(route, { ...register, editable: true, fields })
      if (path === "/meta/part_crosses/filters" || path.startsWith("/me/list-views/")) return json(route, [])
      if (path === "/registers/part_crosses/records/count") return json(route, { totalCount: 1 })
      if (path === "/registers/part_crosses/records") return json(route, { items: [{ id: "r1", ...record, brand: { id: ids.token, name: "Bosch" },
        targetBrand: { id: ids.wallet, name: "Mann" } }], hasMore: false, hasPrev: false, totalCount: null })
      if (path === "/registers/part_crosses/records/changes") {
        changes.push(req.postDataJSON())
        return route.fulfill({ status: 204 })
      }
      return route.fallback()
    })
    await page.goto("/registers/part_crosses")
    await page.locator("#main-content").getByText("W71275").dblclick({ delay: 50 })
    const dialog = page.getByRole("dialog", { name: editable ? "Изменение записи" : "Запись регистра" })
    await expect(dialog).toBeVisible()
    if (editable) {
      await dialog.getByLabel("Источник").fill("Каталог")
      await dialog.getByRole("button", { name: "Сохранить" }).click()
      await expect(dialog).toHaveCount(0)
      expect(changes).toEqual([{ original: record, record: { ...record, source: "Каталог" } }])
    } else {
      await expect(dialog.getByRole("textbox")).toHaveCount(0)
      await expect(dialog.getByRole("button", { name: "Сохранить" })).toHaveCount(0)
      expect(changes).toEqual([])
    }
    expect(errors).toEqual([])
  })
}
