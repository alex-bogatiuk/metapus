import { test, expect, type Page, type APIRequestContext } from "@playwright/test"
import { installSession, erpUser, commonAPIResponse, json } from "./helpers"

test("кладовщик проверяет код масла на реальном API и отклоняет повреждённый код", async ({ page, request }) => {
  const input = await traceForm(page, request, process.env.D01_BROWSER_URL)
  const cis = "0104601234567893215AbC123456789"
  await input.fill(cis)
  await input.press("Control+BracketRight")
  await page.keyboard.type("93abcd")
  await input.press("Enter")
  await expect(page.getByText("Масло 5W-30", { exact: true })).toBeVisible()
  await expect(page.getByRole("cell", { name: "20", exact: true })).toHaveCount(2)
  await input.fill(cis.replace("5A", "5B") + "\x1d93abcd")
  await input.press("Enter")
  await expect(page.getByRole("cell", { name: "Зал", exact: true })).toBeVisible()
  await expect(page.getByRole("cell", { name: "20", exact: true })).toHaveCount(4)
  await input.fill(cis + "93abcd")
  await input.press("Enter")
  await expect(page.getByText(/Проверьте GTIN/)).toBeVisible()
  await expect(page.getByText("Масло 5W-30", { exact: true })).toHaveCount(0)
})

test("кладовщик видит остаток после вскрытия и двух расходов", async ({ page, request }) => {
  const input = await traceForm(page, request, process.env.D01_OPEN_URL)
  await input.fill("0104601234567893215AbC123456789\x1d93abcd")
  await input.press("Enter")
  await expect(page.getByRole("cell", { name: "12,25", exact: true })).toBeVisible()
  await expect(page.getByRole("cell", { name: "Вскрыта", exact: true })).toHaveCount(3)
  await expect(page.getByText("…6789 · 12,25 л")).toBeVisible()
  await expect(page.getByRole("row")).toHaveCount(5)
})

async function traceForm(page: Page, request: APIRequestContext, host?: string) {
  test.skip(!host, "Требуется изолированное API D01")
  if (!host || !/^http:\/\/127\.0\.0\.1:\d+\/[0-9a-f-]+$/.test(host)) throw Error("Нет тестовой базы")
  test.setTimeout(120000)
  const user = { ...erpUser, isAdmin: false }
  await installSession(page, user)
  await page.route("**/api/v1/**", async route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: ["processing:marking_trace:run", "catalog:item:read", "document:goods_receipt:read"] })
    if (pathname.startsWith("/api/v1/processings/marking_trace")) {
      const response = await request.fetch(host + pathname.slice(7), {
        method: req.method(), data: req.postData() ?? undefined, headers: { "Content-Type": "application/json" },
      })
      expect(response.status(), pathname).toBe(200)
      return route.fulfill({ response })
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  await page.goto("/processings/marking_trace")
  const input = page.getByLabel("Data Matrix")
  await expect(input).toBeVisible({timeout:60000})
  return input
}
