import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, counterpartyMeta, erpUser, ids, installSession, json } from "./helpers"

const record = (title: string) => ({
  entityType: "catalog", entityName: "Counterparty", entityKey: "counterparty", entityId: ids.token,
  title, subtitle: "CP-082", url: `/catalogs/counterparties/${ids.token}`,
})

/** Opens the palette; `answer` gives the records found for a query. */
async function open(page: Page, answer: (query: string) => object[] | Promise<object[]>) {
  await installSession(page, { ...erpUser, isAdmin: true })
  const queries: string[] = []
  await page.route("**/api/v1/**", async (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    if (pathname === "/api/v1/search") {
      const query = searchParams.get("q") ?? ""
      queries.push(query)
      return json(route, { query, results: await answer(query) })
    }
    if (pathname === "/api/v1/meta/entities") return json(route, [counterpartyMeta])
    if (pathname.startsWith("/api/v1/meta/")) return json(route, counterpartyMeta)
    return json(route, commonAPIResponse(pathname, { ...erpUser, isAdmin: true }) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto("/")
  await page.locator("#command-palette-trigger").click()
  return { queries, input: page.getByPlaceholder("Раздел, запись, команда, ссылка или выражение…"), options: page.getByRole("option") }
}

test("a record is found by its name without a prefix and Enter opens it", async ({ page }) => {
  const { input, options, queries } = await open(page, (query) => query === "Бета Инвест" ? [record("Бета Инвест Столица")] : [])
  await input.fill("Бета Инвест")
  await expect(options).toHaveText([/Бета Инвест Столица/])
  await expect(options.first()).toHaveAttribute("aria-selected", "true")
  expect(queries).toEqual(["Бета Инвест"])
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(new RegExp(`/catalogs/counterparties/${ids.token}$`))
})

test("records come after the pages and do not take the selection", async ({ page }) => {
  let release = () => {}
  const held = new Promise<void>((resolve) => { release = resolve })
  const { input, options } = await open(page, async () => { await held; return [record("Контрагенты Плюс")] })
  await input.fill("контрагенты")
  await expect(options.first()).toHaveAttribute("aria-selected", "true")
  const selected = await options.first().innerText()
  await expect(options.filter({ hasText: "Контрагенты Плюс" })).toHaveCount(0)
  release()
  await expect(options.last()).toContainText("Контрагенты Плюс")
  await expect(options.first()).toHaveText(selected)
  await expect(options.first()).toHaveAttribute("aria-selected", "true")
})

test("records found for an earlier text are not offered for the current one", async ({ page }) => {
  const { input, options } = await open(page, (query) => query === "Ромашка" ? [record("Ромашка")] : [])
  await input.fill("Ромашка")
  await expect(options).toHaveText([/Ромашка/])
  await input.fill("Ромашка xyz")
  await expect(options).toHaveCount(0)
  await expect(page.getByText("Ничего не найдено")).toBeVisible()
})

test("an expression, a link and a couple of letters are not sent to the server", async ({ page }) => {
  const { input, queries } = await open(page, () => [])
  for (const text of ["2+2", "http://localhost/catalogs/counterparties", "ко"]) {
    await input.fill(text)
    await page.waitForTimeout(500)
  }
  expect(queries).toEqual([])
  await input.fill(">ко")
  await expect.poll(() => queries).toEqual(["ко"])
})
