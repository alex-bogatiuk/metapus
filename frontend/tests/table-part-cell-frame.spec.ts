import { expect, test, type Locator, type Page } from "@playwright/test"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, installSession, json, press } from "./helpers"

// A cell being edited is the field, as in Excel: one square frame on the cell,
// none on the editor inside it, whatever the column holds.
const meta: ProcessingMetadataResponse = {
  key: "probe", label: "Проба", subsystem: "Склад", url: "/processings/probe", permission: "processing:probe:run", description: "", type: "processing",
  fields: [{ name: "name", label: "Название", type: "string" }],
  tableParts: [{ name: "items", label: "Строки", columns: [
    { name: "article", type: "string", label: "Артикул" },
    { name: "quantity", type: "integer", label: "Количество" },
    { name: "day", type: "date", label: "День" },
    { name: "moment", type: "datetime", label: "Время" },
    { name: "kind", type: "enum", label: "Вид", enumValues: [{ value: "a", label: "Первый" }, { value: "b", label: "Второй" }] },
    { name: "partner", type: "reference", referenceType: "counterparty", label: "Контрагент" },
    { name: "source", type: "typed_ref", allowedRefTypes: ["Counterparty", "Contract"], label: "Источник" },
  ] }],
  commands: [],
}
const entity = (key: string, name: string, routePrefix: string, label: string) =>
  ({ key, name, type: "catalog", routePrefix, presentation: { singular: label, plural: label } })
const columns = ["article", "quantity", "day", "moment", "kind", "partner", "source"]

async function open(page: Page, tablePartCellMode: boolean, compactMode = false, probe = meta) {
  await page.setViewportSize({ width: 1700, height: 800 })
  await installSession(page)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: [meta.permission] })
    if (pathname === "/api/v1/me/preferences") return json(route, { ...commonAPIResponse(pathname), interface: { tablePartCellMode, compactMode } })
    if (pathname === "/api/v1/meta/entities") return json(route, [
      entity("counterparty", "Counterparty", "counterparties", "Контрагент"), entity("contract", "Contract", "contracts", "Договор")])
    if (pathname === "/api/v1/processings") return json(route, [probe])
    if (pathname === "/api/v1/processings/probe") return json(route, probe)
    if (pathname === "/api/v1/processings/probe/jobs") return json(route, [])
    return json(route, commonAPIResponse(pathname) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(meta.url)
  await page.getByRole("button", { name: /Добавить строку/ }).first().click()
}

const cell = (page: Page, column: string) => page.locator(`td[data-field="items.0.${column}"]`)

/** The frame of the cell, and the editors inside it that still draw their own. */
const frame = (target: Locator) => target.evaluate((td) => {
  const visible = (color: string) => !/rgba\([^)]*,\s*0\)|transparent/.test(color)
  const own = [...td.querySelectorAll<HTMLElement>("input, button, [role=combobox], div")].filter((el) => {
    const style = getComputedStyle(el)
    const shadow = style.boxShadow !== "none" && style.boxShadow.split(/,(?![^(]*\))/).some((part) => visible(part) && !/ 0px 0px 0px 0px/.test(part))
    return (parseFloat(style.borderTopWidth) > 0 && visible(style.borderTopColor)) || shadow
  }).map((el) => el.outerHTML.slice(0, 80))
  const style = getComputedStyle(td)
  return { own, thick: / 0px 0px 0px 2px inset/.test(style.boxShadow), radius: style.borderRadius, height: td.getBoundingClientRect().height }
})

for (const compact of [false, true]) {
  test(`cell mode: an opened cell has one square frame for every type${compact ? ", compact" : ""}`, async ({ page }) => {
    await open(page, true, compact)
    await page.keyboard.press("Escape")
    for (const column of columns) {
      const target = cell(page, column)
      const before = (await frame(target)).height
      await target.dblclick({ delay: 50 })
      await expect(target).toHaveAttribute("data-editing", "true")
      await expect.poll(() => frame(target), column).toEqual({ own: [], thick: true, radius: "0px", height: before })
      // A picker closes first, then the cell.
      await expect(async () => {
        await page.keyboard.press("Escape")
        await expect(target).not.toHaveAttribute("data-editing", "true", { timeout: 300 })
      }).toPass()
      expect((await frame(target)).thick).toBe(false)
    }
  })
}

test("inputs in the cells: the focused one has the same single frame", async ({ page }) => {
  await open(page, false)
  for (const column of columns) {
    const target = cell(page, column)
    await target.locator("input, button").first().focus()
    await expect.poll(async () => (({ own, thick, radius }) => ({ own, thick, radius }))(await frame(target)), column).toEqual({ own: [], thick: true, radius: "0px" })
  }
})

test("a number stays in place when its cell opens and a wrong entry turns the frame red", async ({ page }) => {
  await open(page, true)
  const target = cell(page, "quantity")
  await target.dblclick({ delay: 50 })
  await target.locator("input").fill("12")
  await page.keyboard.press("Enter")
  await target.click()
  await expect(target).toHaveText("12")
  const right = await target.evaluate((td) => {
    const range = document.createRange()
    range.selectNodeContents(td)
    return range.getBoundingClientRect().right
  })
  await target.dblclick({ delay: 50 })
  const input = target.locator("input")
  expect(await input.evaluate((el) => el.getBoundingClientRect().right - parseFloat(getComputedStyle(el).paddingRight) - parseFloat(getComputedStyle(el).borderRightWidth))).toBeCloseTo(right, 0)

  const color = () => target.evaluate((td) => getComputedStyle(td).boxShadow)
  const usual = await color()
  await input.fill("12*")
  await expect(input).toHaveAttribute("aria-invalid", "false")
  await input.fill("12x")
  await expect(input).toHaveAttribute("aria-invalid", "true")
  await expect.poll(color).not.toBe(usual)
})

test("cell mode: a cell or a line opens only when both clicks land on it", async ({ page }) => {
  await open(page, true)
  await page.keyboard.press("Escape")
  const target = cell(page, "quantity")
  const number = page.locator("tr[data-row-key]").first().locator("td").first()
  await press(page, cell(page, "article"), 1)
  await press(page, target, 2)
  await expect(target).toHaveAttribute("data-current-cell", "true")
  await expect(page.locator('td[data-editing="true"]')).toHaveCount(0)
  await press(page, target, 1)
  await press(page, number, 2)
  await expect(page.getByRole("button", { name: "Предыдущая строка" })).toHaveCount(0)
  await target.dblclick({ delay: 50 })
  await expect(target).toHaveAttribute("data-editing", "true")
})

test("cell mode: a double click opens the cell that showed the totals of the selected lines", async ({ page }) => {
  await open(page, true)
  await page.keyboard.press("Escape")
  const quantity = (line: number) => page.locator(`td[data-field="items.${line}.quantity"]`)
  for (const line of [0, 1]) {
    await quantity(line).dblclick({ delay: 50 })
    await quantity(line).locator("input").fill(String(line + 1))
    await page.keyboard.press("Enter")
    await expect(quantity(line)).toHaveText(String(line + 1))
  }
  await quantity(0).click()
  await quantity(1).click({ modifiers: ["Shift"] })
  await expect(page.getByText(/Сумма/).first()).toBeVisible()
  await quantity(1).dblclick({ delay: 50 })
  await expect(quantity(1)).toHaveAttribute("data-editing", "true")
})

test("cell mode: Enter goes on to the next cell, Escape stays", async ({ page }) => {
  await open(page, true)
  await page.keyboard.press("Escape")
  const at = (line: number, column: string) => page.locator(`td[data-field="items.${line}.${column}"]`)
  const current = (line: number, column: string) => expect(at(line, column)).toHaveAttribute("data-current-cell", "true")
  await at(0, "article").click()
  await page.keyboard.type("A-1")
  await page.keyboard.press("Enter")
  await current(0, "quantity")
  await expect(page.locator('td[data-editing="true"]')).toHaveCount(0)
  await page.keyboard.type("5")
  await page.keyboard.press("Enter")
  await expect(at(0, "article")).toHaveText("A-1")
  await expect(at(0, "quantity")).toHaveText("5")
  await current(0, "day")

  // Escape stays where it is.
  await at(0, "quantity").dblclick({ delay: 50 })
  await page.keyboard.press("Escape")
  await current(0, "quantity")
})

test("cell mode: a picked reference leads to the next cell", async ({ page }) => {
  await open(page, true)
  await page.route("**/api/v1/catalog/counterparties**", (route) => json(route, {
    items: [{ id: "00000000-0000-4000-8000-000000000001", code: "CP", name: "Ромашка" }], hasMore: false, hasPrev: false, totalCount: 1 }))
  await page.keyboard.press("Escape")
  await cell(page, "partner").click()
  await page.keyboard.press("Enter")
  await page.getByRole("option", { name: /Ромашка/ }).click()
  await expect(cell(page, "partner")).not.toHaveText("")
  await expect(cell(page, "source")).toHaveAttribute("data-current-cell", "true")
  await expect(page.locator('td[data-editing="true"]')).toHaveCount(0)
  await expect(page.locator("[data-cell-mode]")).toBeFocused()
})

test("cell mode: a value picked from a list leads to the next cell with the keyboard alone", async ({ page }) => {
  await open(page, true)
  await page.keyboard.press("Escape")
  await cell(page, "kind").click()
  await page.keyboard.press("Enter")
  await expect(cell(page, "kind")).toHaveAttribute("data-editing", "true")
  if (!await page.getByRole("option", { name: "Второй" }).isVisible()) await page.keyboard.press("Enter")
  await page.getByRole("option", { name: "Второй" }).press("Enter")
  await expect(cell(page, "kind")).toHaveText("Второй")
  await expect(cell(page, "partner")).toHaveAttribute("data-current-cell", "true")
  await expect(page.locator("[data-cell-mode]")).toBeFocused()
})

test("cell mode: Enter in the last column leads to the first cell of the next line", async ({ page }) => {
  const [part] = meta.tableParts
  await open(page, true, false, { ...meta, tableParts: [{ ...part, columns: part.columns.slice(0, 2) }] })
  await page.keyboard.press("Escape")
  await cell(page, "article").click()
  for (const [article, quantity] of [["A-1", "5"], ["A-2", "7"]]) {
    await page.keyboard.type(article)
    await page.keyboard.press("Enter")
    await page.keyboard.type(quantity)
    await page.keyboard.press("Enter")
  }
  const text = (line: number) => page.locator(`td[data-field^="items.${line}."]`)
  await expect(text(0)).toHaveText(["A-1", "5"])
  await expect(text(1)).toHaveText(["A-2", "7"])
  await expect(page.locator('td[data-field="items.2.article"]')).toHaveAttribute("data-current-cell", "true")
})
