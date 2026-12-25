import { expect, test, type Locator, type Page } from "@playwright/test"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, installSession, json } from "./helpers"

// A date is typed by a mask, as in 1C: what is left to type stays in sight.
const meta: ProcessingMetadataResponse = {
  key: "probe", label: "Проба", subsystem: "Склад", url: "/processings/probe", permission: "processing:probe:run", description: "", type: "processing",
  fields: [{ name: "day", label: "Дата", type: "date" }],
  tableParts: [{ name: "items", label: "Строки", columns: [{ name: "due", type: "date", label: "Срок" }, { name: "note", type: "string", label: "Заметка" }] }],
  commands: [],
}

async function open(page: Page, dateFormat = "dd.MM.yyyy") {
  await installSession(page)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: [meta.permission] })
    if (pathname === "/api/v1/me/preferences") return json(route, { ...commonAPIResponse(pathname), interface: { dateFormat, tablePartCellMode: true } })
    if (pathname === "/api/v1/processings") return json(route, [meta])
    if (pathname === "/api/v1/processings/probe") return json(route, meta)
    if (pathname === "/api/v1/processings/probe/jobs") return json(route, [])
    return json(route, commonAPIResponse(pathname) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(meta.url)
}

/** What the mask still shows, and how far its start is from the end of the typed text. */
const rest = (field: Locator) => field.evaluate((input: HTMLInputElement) => {
  const mask = input.parentElement!.querySelector<HTMLElement>("[data-date-mask]")!
  if (getComputedStyle(mask).display === "none") return null
  const [typed, left] = mask.firstElementChild!.childNodes
  const style = getComputedStyle(input)
  const context = document.createElement("canvas").getContext("2d")!
  context.font = style.font
  const end = input.getBoundingClientRect().left + parseFloat(style.borderLeftWidth) + parseFloat(style.paddingLeft) + context.measureText(input.value).width - input.scrollLeft
  return { text: left?.textContent ?? "", aligned: Math.abs((typed as HTMLElement).getBoundingClientRect().right - end) < 1.5 }
})

test("the mask shows what is left to type in a form", async ({ page }) => {
  await open(page)
  const day = page.getByRole("textbox", { name: "Дата" })
  await expect(day).toHaveAttribute("placeholder", "дд.мм.гггг")
  expect(await rest(day)).toBeNull()

  await day.focus()
  expect(await rest(day)).toEqual({ text: "дд.мм.гггг", aligned: true })
  await page.keyboard.type("101")
  await expect(day).toHaveValue("10.1")
  expect(await rest(day)).toEqual({ text: "м.гггг", aligned: true })
  await page.keyboard.type("22026")
  await expect(day).toHaveValue("10.12.2026")
  expect((await rest(day))?.text).toBe("")

  // The month is retyped in place, the year stays.
  await day.evaluate((input: HTMLInputElement) => input.setSelectionRange(3, 5))
  await page.keyboard.type("05")
  await expect(day).toHaveValue("10.05.2026")
  // Typing into a full date goes over its digits.
  await page.keyboard.press("Home")
  await page.keyboard.type("2111")
  await expect(day).toHaveValue("21.11.2026")
  await page.keyboard.press("Tab")
  await expect(day).toHaveValue("21.11.2026")
  expect(await rest(day)).toBeNull()
})

test("the mask follows the user's date format", async ({ page }) => {
  await open(page, "yyyy-MM-dd")
  const day = page.getByRole("textbox", { name: "Дата" })
  await day.focus()
  await page.keyboard.type("20261")
  await expect(day).toHaveValue("2026-1")
  expect(await rest(day)).toEqual({ text: "м-дд", aligned: true })
})

test("the mask lies over the text of a table cell, and the date fits the column", async ({ page }) => {
  await open(page)
  await page.getByRole("button", { name: /Добавить строку/ }).first().click()
  await page.keyboard.press("Escape")
  const cell = page.locator('td[data-field="items.0.due"]')
  await cell.dblclick({ delay: 50 })
  const due = cell.locator("input")
  await page.keyboard.type("1012")
  expect(await rest(due)).toEqual({ text: ".гггг", aligned: true })
  await page.keyboard.type("2026")
  expect(await due.evaluate((input) => input.scrollWidth <= input.clientWidth)).toBe(true)
  await page.keyboard.press("Enter")
  await expect(cell).toHaveText("10.12.2026")
})
