import { test, expect } from "@playwright/test"
import { installSession, erpUser, commonAPIResponse, json } from "./helpers"

const path = "/processings/invoice_payments"
const user = { ...erpUser, isAdmin: false }
test("СБП и выписка через API на отдельной БД", async ({ page, request }) => {
  const host = process.env.METAPUS_BILL_HOST
  const id = process.env.METAPUS_BILL_ID
  const file = process.env.METAPUS_BILL_STATEMENT
  const manual = process.env.METAPUS_INVOICE_MANUAL === "1"
  test.skip(!host, "Требуется TestInvoiceBrowser")
  if (!id || !file || !host || !/^http:\/\/127\.0\.0\.1:\d+\/[0-9a-f-]+$/.test(host)) throw Error("Нет тестовой базы")
  test.setTimeout(120000)
  const errors: string[] = []
  page.on("pageerror", e => errors.push(e.message))
  let manager = true
  await installSession(page, user)
  await page.route("**/api/v1/**", async route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: [
      "processing:invoice_payments:run", "processing:invoice_payments:sbp", "document:payment_invoice:read",
      ...(manager ? [] : ["document:bank_receipt:create", "document:bank_receipt:post", "processing:invoice_payments:settle"]),
    ] })
    if (pathname.startsWith("/api/v1" + path)) {
      const response = await request.fetch(host + pathname.slice(7), {
        method: req.method(), data: req.postData() ?? undefined, headers: { "X-Fixture-Role": manager ? "manager" : "accountant", "Content-Type": "application/json", "Idempotency-Key": req.headers()["idempotency-key"] ?? "" },
      })
      expect(response.ok(), pathname).toBeTruthy()
      return route.fulfill({ response })
    }
    if (pathname.startsWith("/api/v1/document/payment-invoice")) {
      const invoice = { id, number: "СО-123", date: "2026-11-25T10:00:00Z", posted: true }
      return json(route, pathname.endsWith(id) ? invoice : { items: [invoice], hasMore: false })
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  async function visit() {
    await page.goto(path)
    await page.locator("#invoice-select").click({ timeout: 30000 })
    await page.getByText("СО-123", { exact: false }).first().click()
    await expect(page.getByText("Обновить расчёты")).toBeVisible()
  }
  const click = (name: string) => page.getByRole("button", { name, exact: true }).click({ timeout: 15000 })
  try {
    await visit()
    await expect(page.getByLabel("Банковская выписка")).toHaveCount(0)
    await click("Создать ссылку СБП · DEMO")
    await expect(page.getByAltText("QR для тестовой оплаты СБП")).toBeVisible()
    await expect(page.getByRole("link", { name: /qr.nspk.ru/ })).toHaveAttribute("href", /^https:\/\/qr.nspk.ru\//)
    await click("Проверить СБП в банке")
    await expect(page.getByText("Банк подтвердил оплату")).toBeVisible()
    await expect(page.getByRole("button", { name: "Провести поступление" })).toHaveCount(0)
    manager = false
    await visit()
    await click("Провести поступление")
    await page.keyboard.press("Escape")
    await click("Провести поступление")
    await click("Подтвердить")
    await expect(page.getByText("Ждём выписку")).toBeVisible()
    const upload = (buffer: Buffer) => page.getByLabel("Банковская выписка").setInputFiles({ name: "bank.txt", mimeType: "text/plain", buffer })
    const original = Buffer.from(file, "base64")
    await upload(Buffer.from(original.toString("latin1").replace("12.00", "12.01"), "latin1"))
    await expect(page.getByText("Расхождение", { exact: true })).toBeVisible()
    await expect(page.getByRole("button", { name: /Сверить/ })).toHaveCount(0)
    await upload(original)
    await click(manual ? "Сверить вручную" : "Сверить")
    await click("Подтвердить")
    await expect(page.getByText(manual ? "Сверено вручную" : "Сверено", { exact: true })).toHaveCount(manual ? 1 : 2)
    await upload(original)
    await expect(page.getByRole("cell", { name: "Сверено", exact: true })).toBeVisible()
    await expect(page.getByRole("link", { name: /Поступление №/ })).toHaveCount(1)
    expect(errors).toEqual([])
  } finally { await request.post(host + "/done") }
})
