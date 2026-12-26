import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, installSession, json } from "./helpers"

const meta = {
  key: "currency", name: "Currency", type: "catalog", routePrefix: "currencies",
  presentation: { singular: "Валюта", plural: "Валюты" },
  fields: [{ name: "name", label: "Наименование", type: "string" }],
}
const listPath = "/catalogs/currencies"
const tab = (page: Page, id: string) => page.locator(`[data-tab-id="${id}"]`)

test.beforeEach(async ({ page }) => {
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path.startsWith("/api/v1/meta/")) return json(route, path.endsWith("/filters") ? [] : meta)
    if (path.includes("list-views")) return json(route, [])
    return json(route, commonAPIResponse(path) ?? { items: [], totalCount: 0, hasMore: false, hasPrev: false })
  })
  await page.goto(listPath)
  await expect(tab(page, listPath)).toHaveAttribute("aria-current", "page")
})

test("clicking a tab before its tooltip appears keeps the tooltip away", async ({ page }) => {
  const tooltip = page.getByRole("tooltip")
  await tab(page, "/").click()
  await expect(tab(page, "/")).toHaveAttribute("aria-current", "page")
  await tab(page, listPath).click()
  await expect(tab(page, listPath)).toHaveAttribute("aria-current", "page")
  // The tooltip's delay is 400 ms; the pointer stays on the clicked tab past it.
  await page.waitForTimeout(800)
  await expect(tooltip).toHaveCount(0)
})

test("a tab's tooltip closes once the pointer moves down to the toolbar it covers", async ({ page }) => {
  const tooltip = page.getByRole("tooltip")
  await tab(page, listPath).hover()
  await expect(tooltip).toHaveText("Валюты")
  const box = (await page.locator('[data-material="floating"]').filter({ has: tooltip }).boundingBox())!
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 5 })
  await expect(tooltip).toHaveCount(0)
})

const record = (n: number) => `/catalogs/currencies/${n}`
const box = async (page: Page, id: string) => (await tab(page, id).boundingBox())!
const clipped = (page: Page, id: string) => tab(page, id).locator("[data-overflow]")

/** Opens tabs of records with the given titles beside the home page and the open list. */
async function openTabs(page: Page, titles: string[]) {
  await page.evaluate((names) => {
    const key = Object.keys(localStorage).find((name) => name.includes("tabs"))!
    const saved = JSON.parse(localStorage.getItem(key)!)
    saved.state.tabs.push(...names.map((title, i) => ({ id: `/catalogs/currencies/${i}`, url: `/catalogs/currencies/${i}`, title })))
    localStorage.setItem(key, JSON.stringify(saved))
  }, titles)
  await page.reload()
  await expect(tab(page, record(titles.length - 1))).toHaveText(titles.at(-1)!)
  await expect(tab(page, listPath)).toHaveAttribute("aria-current", "page")
  // Widths settle at once; only their later changes are animated.
  await page.waitForTimeout(400)
}

const order = "ЗП-2026-00002 (Заказ покупателя)"
const prices = "Установки цен номенклатуры"
const receipts = "Приходные кассовые ордера"

test("while there is room the tabs are equal, and opening one moves nothing", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 700 })
  await openTabs(page, ["Кассы", receipts])
  const ids = ["/", listPath, record(0), record(1)]
  const places = () => Promise.all(ids.map((id) => box(page, id)))
  const before = await places()
  expect(before.map(({ width }) => width)).toEqual([236, 236, 236, 236])
  for (const id of ids) await expect(clipped(page, id)).toHaveCount(0)

  await tab(page, "/").click()
  await expect(tab(page, "/")).toHaveAttribute("aria-current", "page")
  await tab(page, record(0)).hover()
  await page.waitForTimeout(400)
  expect(await places()).toEqual(before)
})

test("as the room runs out the short tabs give up their empty space first", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 700 })
  await openTabs(page, ["Кассы", receipts, prices, order])
  const width = async (id: string) => (await box(page, id)).width
  const short = await width(record(0))
  // Narrower than the long ones, yet wider than the title needs, and equal among themselves.
  expect(short).toBeGreaterThan(115)
  expect(short).toBeLessThan(220)
  expect([await width("/"), await width(listPath)]).toEqual([short, short])
  expect([await width(record(1)), await width(record(2)), await width(record(3))]).toEqual([236, 236, 236])
  for (const id of ["/", listPath, record(0), record(1), record(2)]) await expect(clipped(page, id)).toHaveCount(0)
  // A document with its number may be cut: the widest tab is for the names of lists.
  await expect(clipped(page, record(3))).toHaveCount(1)
})

test("where the titles do not fit the longest give way first", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 700 })
  await openTabs(page, [order, "Кассы", prices, "Организации", receipts])
  for (const id of ["/", record(1), record(3)]) await expect(clipped(page, id)).toHaveCount(0)
  for (const id of [record(0), record(2), record(4)]) await expect(clipped(page, id)).toHaveCount(1)
  const [short, first, second] = [await box(page, record(1)), await box(page, record(0)), await box(page, record(2))]
  expect(short.width).toBeLessThan(110)
  expect(Math.abs(first.width - second.width)).toBeLessThan(1)
  await expect(page.getByRole("button", { name: "Прокрутить вправо" })).toHaveCount(0)
})

test("the narrowest tab shows the number of a document and gives the close button its place", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 700 })
  await openTabs(page, Array.from({ length: 10 }, (_, i) => i % 2 ? prices : order))
  await expect(page.getByRole("button", { name: "Прокрутить вправо" })).toBeVisible()
  const long = tab(page, record(0))
  const text = clipped(page, record(0))
  const close = long.getByRole("button")
  const room = async () => {
    const [outer, inner] = [await box(page, record(0)), await text.boundingBox()]
    return { width: Math.round(outer.width), free: Math.round(outer.x + outer.width - inner!.x - inner!.width) }
  }
  expect(await room()).toEqual({ width: 152, free: 18 })
  expect(await text.evaluate((el) => {
    const range = document.createRange()
    range.setStart(el.firstChild!, 0)
    range.setEnd(el.firstChild!, "ЗП-2026-00002".length)
    return range.getBoundingClientRect().right <= el.getBoundingClientRect().right
  })).toBe(true)
  await expect(close).toHaveCSS("opacity", "0")

  await long.hover()
  await expect(close).toHaveCSS("opacity", "1")
  await expect.poll(room).toEqual({ width: 152, free: 30 })
  await page.mouse.move(0, 400)
  await expect.poll(room).toEqual({ width: 152, free: 18 })
  // From the keyboard the button is seen before it is reached.
  await tab(page, listPath).focus()
  await page.keyboard.press("Tab")
  await page.keyboard.press("Tab")
  await expect(long).toBeFocused()
  await expect(close).toHaveCSS("opacity", "1")
})

test("tabs of any width are closed one after another without moving the pointer", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 700 })
  await openTabs(page, [prices, "Кассы", receipts, "Организации"])
  const start = await box(page, record(0))
  expect((await box(page, record(1))).width).toBeLessThan(start.width)
  const close = (await tab(page, record(0)).getByRole("button").boundingBox())!
  await page.mouse.move(close.x + close.width / 2, close.y + close.height / 2)
  for (const n of [0, 1, 2]) {
    await page.mouse.down()
    await page.mouse.up()
    await expect(tab(page, record(n))).toHaveCount(0)
    const next = await box(page, record(n + 1))
    expect(Math.abs(next.x - start.x)).toBeLessThan(1)
    expect(Math.abs(next.width - start.width)).toBeLessThan(1)
  }
  await expect(tab(page, record(3))).toHaveCount(1)
  // Once the pointer is away the room is shared anew.
  await page.mouse.move(400, 400)
  await expect.poll(() => Promise.all(["/", listPath, record(3)].map(async (id) => (await box(page, id)).width))).toEqual([236, 236, 236])
})

test("a new tab grows while the others make room for it, without a flash of the scroll buttons", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 700 })
  await openTabs(page, ["Кассы", receipts, "Организации"])
  // Every frame of the first 600 ms: the widths, and whether the strip offers to scroll.
  const recording = page.evaluate(() => new Promise<{ widths: number[]; scroll: boolean }[]>((resolve) => {
    const frames: { widths: number[]; scroll: boolean }[] = []
    let opened = 0
    const record = (now: number) => {
      const tabs = [...document.querySelectorAll("[data-tab-id]")]
      if (tabs.length > 5) {
        opened ||= now
        frames.push({
          widths: tabs.map((el) => el.getBoundingClientRect().width),
          scroll: document.querySelector('[aria-label="Прокрутить вправо"]') !== null,
        })
      }
      if (opened && now - opened > 600) resolve(frames)
      else requestAnimationFrame(record)
    }
    requestAnimationFrame(record)
  }))
  await page.locator("#command-palette-trigger").click()
  await page.getByRole("option", { name: "Контрагенты" }).first().click()
  const frames = await recording
  expect(frames.some(({ scroll }) => scroll)).toBe(false)
  const [first, last] = [frames[0].widths, frames.at(-1)!.widths]
  expect(first[5]).toBeLessThan(last[5] - 40)
  expect(frames.some(({ widths }) => widths[5] > first[5] + 5 && widths[5] < last[5] - 5)).toBe(true)
  // The room comes from the short tabs, the long one stays whole.
  expect(last[0]).toBeLessThan(236)
  expect(last[3]).toBe(236)
})
