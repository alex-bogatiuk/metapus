import { expect, test, type Page } from "@playwright/test"
import type { PrintTemplateForm, PrintTemplateResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// The administrator replaces the page of a print form with a template of
// their own. The page a template prints keeps the content security policy in
// its own head, which a srcdoc frame obeys where the response's header does
// not reach: nothing in it may load from the network.
const admin = { ...erpUser, isAdmin: true }
const csp = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; form-action 'none'; base-uri 'none'"
const defaultBody = `{{template "styles"}}\n<div class="page">\n  {{template "table_form" .}}\n</div>\n`

const form = (over: Partial<PrintTemplateForm> = {}): PrintTemplateForm => ({
  entityKey: "goods_issue", entityLabel: "Расходная накладная", formName: "standard", label: "Расходная накладная",
  paperSize: "A4", customized: false, version: 0, updatedBy: null, updatedAt: null, ...over,
})

async function open(page: Page) {
  const calls: { method: string; path: string; body: string | null }[] = []
  let current: PrintTemplateResponse = { form: form(), body: defaultBody }
  let conflict = false
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace("/api/v1", "")
    if (path.startsWith("/system/print-templates")) calls.push({ method: request.method(), path, body: request.postData() })
    if (path === "/system/print-templates") {
      return json(route, { items: [current.form, form({ entityKey: "customer_order", entityLabel: "Заказ покупателя", label: "Заказ покупателя" })] })
    }
    if (path === "/system/print-templates/goods_issue/standard" && request.method() === "GET") return json(route, current)
    if (path === "/system/print-templates/goods_issue/standard" && request.method() === "PUT") {
      if (conflict) return json(route, { code: "CONFLICT", message: "Шаблон формы «Расходная накладная» уже изменили. Откройте его заново" }, 409)
      const body = request.postDataJSON() as { body: string }
      current = { form: form({ customized: true, version: current.form.version + 1, updatedAt: "2026-12-21T10:00:00Z" }), body: body.body }
      return json(route, current)
    }
    if (path === "/system/print-templates/goods_issue/standard/reset") {
      current = { form: form(), body: defaultBody }
      return json(route, current)
    }
    if (path === "/system/print-templates/goods_issue/standard/preview") {
      // What the server writes: its head with the policy, then the body. The
      // body tries every way out a template could have.
      return json(route, { html: `<!DOCTYPE html><html lang="ru"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}"><title>Расходная накладная</title></head><body>`
        + `<p class="own">Своя накладная</p><img src="https://evil.example/pixel.png"><div style="background:url(https://evil.example/bg.png);height:10px"></div>`
        + `<link rel="stylesheet" href="https://evil.example/s.css"><style>@import url("https://evil.example/i.css");</style></body></html>` })
    }
    return json(route, commonAPIResponse(url.pathname, admin) ?? [])
  })
  // A request out that the browser lets through reaches this route; one the
  // policy of the page stops fails with "csp" before any network.
  const external: string[] = []
  const blocked: string[] = []
  await page.route("https://evil.example/**", (route) => { external.push(route.request().url()); return route.abort() })
  page.on("requestfailed", (request) => { if (request.failure()?.errorText === "csp") blocked.push(new URL(request.url()).pathname) })
  await page.goto("/admin/print-templates")
  return { calls, external, blocked, setConflict: (v: boolean) => { conflict = v } }
}

test("the administrator edits a form's template, sees it without a request out and saves it over its version", async ({ page }) => {
  const { calls, external, blocked, setConflict } = await open(page)
  const list = page.getByRole("list", { name: "Печатные формы" })
  await expect(list.getByRole("button")).toHaveCount(2)
  await list.getByRole("button", { name: /Расходная накладная/ }).click()

  const editor = page.getByLabel("Шаблон (Go html/template)")
  await expect(editor).toHaveValue(defaultBody)
  await expect(page.getByRole("button", { name: "Сохранить шаблон" })).toBeDisabled()
  await editor.fill(`<p class="own">{{.FormLabel}}</p>`)

  await editor.press("Control+Enter")
  const frame = page.frameLocator('iframe[title="Предпросмотр печатной формы"]')
  await expect(frame.locator("p.own")).toHaveText("Своя накладная")
  await expect(page.locator('iframe[title="Предпросмотр печатной формы"]')).toHaveAttribute("sandbox", "")
  expect(JSON.parse(calls.find((c) => c.path.endsWith("/preview"))!.body!)).toEqual({ body: `<p class="own">{{.FormLabel}}</p>`, documentId: null })
  await expect.poll(() => [...blocked].sort()).toEqual(["/bg.png", "/i.css", "/pixel.png", "/s.css"])
  expect(external, "the page of a template loads nothing from outside").toEqual([])

  await page.getByLabel("Документ для предпросмотра").fill("01a29808-33fe-754f-bfb8-17ac7519ef98")
  await page.getByRole("button", { name: "Показать на документе" }).click()
  await expect.poll(() => calls.filter((c) => c.path.endsWith("/preview")).length).toBe(2)
  expect(JSON.parse(calls.filter((c) => c.path.endsWith("/preview"))[1].body!).documentId).toBe("01a29808-33fe-754f-bfb8-17ac7519ef98")

  await page.getByRole("button", { name: "Сохранить шаблон" }).click()
  await expect(page.getByText("Свой шаблон, версия 1")).toBeVisible()
  expect(JSON.parse(calls.find((c) => c.method === "PUT")!.body!)).toEqual({ body: `<p class="own">{{.FormLabel}}</p>`, version: 0 })
  await expect(list.getByRole("button", { name: /Расходная накладная/ })).toContainText("Свой шаблон")

  setConflict(true)
  await editor.fill(`<p>{{.FormLabel}}</p>`)
  await page.getByRole("button", { name: "Сохранить шаблон" }).click()
  await expect(page.getByRole("alert").filter({ hasText: "уже изменили" })).toBeVisible()
  expect(JSON.parse(calls.filter((c) => c.method === "PUT")[1].body!).version).toBe(1)
})

test("resetting asks first and brings the built-in page back", async ({ page }) => {
  const { calls } = await open(page)
  await page.getByRole("list", { name: "Печатные формы" }).getByRole("button", { name: /Расходная накладная/ }).click()
  const editor = page.getByLabel("Шаблон (Go html/template)")
  await editor.fill(`<p>{{.FormLabel}}</p>`)
  await page.getByRole("button", { name: "Сохранить шаблон" }).click()
  await expect(page.getByText("Свой шаблон, версия 1")).toBeVisible()

  await page.getByRole("button", { name: "Вернуть стандартный" }).click()
  const dialog = page.getByRole("alertdialog")
  await expect(dialog).toContainText("все пользователи будут печатать её по стандартному шаблону")
  await dialog.getByRole("button", { name: "Отмена" }).click()
  await expect(dialog).toBeHidden()
  expect(calls.some((c) => c.path.endsWith("/reset"))).toBe(false)

  await page.getByRole("button", { name: "Вернуть стандартный" }).click()
  await page.getByRole("alertdialog").getByRole("button", { name: "Вернуть стандартный" }).click()
  await expect(page.getByRole("region", { name: "Шаблон формы" }).getByText("Печатается по стандартному шаблону")).toBeVisible()
  await expect(editor).toHaveValue(defaultBody)
  expect(JSON.parse(calls.find((c) => c.path.endsWith("/reset"))!.body!)).toEqual({ version: 1 })
})

test("a granted system:admin without the administrator's role is told who edits templates", async ({ page }) => {
  await installSession(page, { ...erpUser, isAdmin: false })
  await page.route("**/api/v1/**", (route) => json(route, commonAPIResponse(new URL(route.request().url()).pathname, erpUser) ?? []))
  await page.goto("/admin/print-templates")
  await expect(page.getByText(/меняет администратор системы|Нет доступа/)).toBeVisible()
})
