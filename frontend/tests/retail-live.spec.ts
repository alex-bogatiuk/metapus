import { test, expect } from "@playwright/test"
import { installSession, erpUser, commonAPIResponse, json } from "./helpers"

test("РМК через API и тестовые ККТ и банк", async ({ page, request }) => {
  const host = process.env.METAPUS_RETAIL_FIXTURE
  test.skip(!host, "требуется тестовая БД")
  if (!process.env.METAPUS_RETAIL_ITEM || !host || !/^http:\/\/127\.0\.0\.1:\d+\/[0-9a-f-]+$/.test(host)) throw Error("Нет тестовой кассы")
  test.setTimeout(110000)
  const user = { ...erpUser, isAdmin: false }
  let manager = false
  await installSession(page, user)
  await page.route("**/api/v1/**", async route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: ["processing:retail_pos:run","document:retail_receipt:read","catalog:item:read","catalog:pos_register:read"] })
    if (pathname === "/api/v1/options") return json(route, [{key: "retail", label: "Розница", enabled: true, enabledByDefault: false, layer: "base", dependsOn: []}])
    if (pathname.startsWith("/api/v1/processings/retail_pos")) {
      const response = await request.fetch(host + (manager ? "/manager" : "") + pathname.slice(7), {
        method: req.method(), data: req.postData() ?? undefined, headers: { "Content-Type": "application/json", "Idempotency-Key": req.headers()["idempotency-key"] ?? "" },
      })
      expect(response.ok(), pathname).toBeTruthy()
      return route.fulfill({ response })
    }
    if (pathname.startsWith("/api/v1/catalog/items")) {
      const item = {id: process.env.METAPUS_RETAIL_ITEM, name: "Колодки", code: "TEST"}
      return json(route, pathname.endsWith("/items") || pathname.endsWith("/lookup") ? {items:[item],hasMore:false} : item)
    }
    return json(route, commonAPIResponse(pathname,user) ?? [])
  })
  const visit = async () => {
    await page.goto("/processings/retail_pos")
    const pos = page.locator("#pos-register-select")
    await expect(pos).toBeEnabled({timeout:15000})
    if (!(await pos.innerText()).includes("Облачная касса")) {
      await pos.click()
      await page.getByRole("option",{name:/Облачная касса/}).click()
    }
  }
  const click = async (name:string) => page.getByRole("button",{name,exact:true}).click({timeout:15000})
  try {
    await visit()
    await page.locator("#pos-item-0").click({timeout:10000})
    await page.getByText("Колодки").click()
    await page.getByLabel("Цена строка 1").fill("200")
    await page.getByLabel("Наличные").fill("50")
    await page.getByLabel("Карта").fill("150")
    await click("Подготовить расчёт")
    await click("Оформить оплату картой")
    await click("Списать с карты")
    await click("Пробить чек")
    await expect(page.getByText(/Передайте чек ответственному/)).toBeVisible()
    await expect(page.getByRole("button",{name:"Списать с карты"})).toHaveCount(0)
    manager = true
    await page.goto("about:blank")
    await visit()
    await page.locator("#provider-id").fill("cloud-1",{timeout:12000})
    await click("Найти чек")
    await click("Отразить в учёте")
    await expect(page.getByText(/ФД 1/).first()).toBeVisible()
    await click("История сверки")
    await expect(page.getByText(/Ручной поиск у провайдера/)).toBeVisible()
    await page.keyboard.press("Escape")
    await click("Закрыть смену")
    await click("Подтвердить закрытие смены")
    await expect(page.getByText("Смена не открыта")).toBeVisible()
  } finally { await request.post(host+"/done") }
})
