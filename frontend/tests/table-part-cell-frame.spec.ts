import { expect, test, type Locator, type Page } from "@playwright/test"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, installSession, json } from "./helpers"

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

async function open(page: Page, tablePartCellMode: boolean, compactMode = false) {
  await page.setViewportSize({ width: 1700, height: 800 })
  await installSession(page)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: [meta.permission] })
    if (pathname === "/api/v1/me/preferences") return json(route, { ...commonAPIResponse(pathname), interface: { tablePartCellMode, compactMode } })
    if (pathname === "/api/v1/meta/entities") return json(route, [
      entity("counterparty", "Counterparty", "counterparties", "Контрагент"), entity("contract", "Contract", "contracts", "Договор")])
    if (pathname === "/api/v1/processings") return json(route, [meta])
    if (pathname === "/api/v1/processings/probe") return json(route, meta)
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
      await target.dblclick()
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
  await target.dblclick()
  await target.locator("input").fill("12")
  await page.keyboard.press("Enter")
  await target.click()
  await expect(target).toHaveText("12")
  const right = await target.evaluate((td) => {
    const range = document.createRange()
    range.selectNodeContents(td)
    return range.getBoundingClientRect().right
  })
  await target.dblclick()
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
