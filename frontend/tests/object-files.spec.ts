import { minorUnitsSchema } from "@/lib/money"
import { expect, test, type Page } from "@playwright/test"
import type { CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { AttachmentListResponse, AttachmentResponse, EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const order: CustomerOrderResponse = {
  id: ids.adjustment, number: "ЗК-021", date: "2026-09-20T12:00:00Z", posted: true, postedVersion: 5, deletionMark: false, version: 5,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, status: "completed", vatMode: "none", totalAmount: minorUnitsSchema.parse("0"), description: "",
}
const meta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order", attachments: true,
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [{ name: "description", type: "string", label: "Комментарий" }, { name: "number", type: "string" }],
}
const orderPath = `/api/v1/document/customer-order/${order.id}`
const pixel = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64")
const file = (n: number, name: string, rest: Partial<AttachmentResponse> = {}): AttachmentResponse =>
  ({ id: `20000000-0000-4000-8000-00000000000${n}`, name, size: 2048, createdAt: "2026-09-21T10:00:00Z", author: "Мария Котова", ...rest })

interface Server {
  list: AttachmentListResponse
  /** Requests that changed something. */
  calls: string[]
  /** Refuses the upload of a file with this name. */
  refuse?: string
}

/** Serves the order and its files the way the server keeps them. */
async function openOrder(page: Page, files: Partial<AttachmentListResponse> | null, refuse?: string): Promise<Server> {
  const server: Server = { list: { items: [], removed: [], canChange: true, maxSize: 4096, maxFiles: 100, ...files }, calls: [], refuse }
  const uploads: string[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, ...summary } = meta
      return json(route, [summary])
    }
    if ([meta.key, meta.name].some((name) => pathname === `/api/v1/meta/${name}`)) return json(route, meta)
    if (pathname === orderPath) return json(route, order)
    if (pathname.startsWith(`${orderPath}/files`)) {
      if (!files) return json(route, { error: { code: "FORBIDDEN", message: "Нет доступа" } }, 403)
      const { list } = server
      const [, second, action] = pathname.slice(orderPath.length + 1).split("/")
      if (request.method() !== "GET") server.calls.push(`${request.method()} ${pathname.slice(orderPath.length)}`)
      if (action === "content") return route.fulfill({ status: 200, contentType: "image/png", body: pixel })
      if (second === "uploads" && request.method() === "POST") {
        const { fileName } = request.postDataJSON()
        if (fileName === server.refuse) return json(route, { code: "VALIDATION_ERROR", message: "Файлы .exe прикреплять нельзя: это программа или сценарий" }, 422)
        uploads.push(fileName)
        return json(route, { id: file(uploads.length + 4, "").id, chunkSize: 4 << 20, chunks: 1 }, 201)
      }
      if (second === "uploads") return route.fulfill({ status: 204 })
      if (!second && request.method() === "POST") {
        const { uploadId } = request.postDataJSON()
        const added = { ...file(0, uploads[Number(uploadId.slice(-1)) - 5]), id: uploadId }
        list.items.push(added)
        return json(route, added)
      }
      if (request.method() === "DELETE") {
        const [taken] = list.items.splice(list.items.findIndex(({ id }) => id === second), 1)
        const removed = { ...taken, removedAt: "2026-09-22T10:00:00Z", removedBy: "Мария Котова", keptUntil: "2026-10-22T10:00:00Z" }
        list.removed.push(removed)
        return json(route, removed)
      }
      if (action === "restore") {
        const [{ id, name, size, createdAt, author }] = list.removed.splice(list.removed.findIndex((item) => item.id === second), 1)
        list.items.push({ id, name, size, createdAt, author })
        return json(route, list.items.at(-1))
      }
      return json(route, list)
    }
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/customer-orders/${order.id}`)
  return server
}

const opener = (page: Page) => page.getByRole("button", { name: /^Файлы/ })
const panel = (page: Page) => page.getByRole("dialog", { name: "Файлы" })
const names = (page: Page) => panel(page).getByRole("list", { name: "Файлы" }).getByRole("listitem")

test("a file a signed document keeps shows why it stays and cannot be removed", async ({ page }) => {
  await openOrder(page, { items: [file(1, "Вмятина.jpg", { preview: "image", protected: "Файл приложен к подписанному акту" }), file(2, "Скан.pdf")] })
  await opener(page).click()
  await expect(names(page).filter({ hasText: "Вмятина.jpg" })).toContainText("Файл приложен к подписанному акту")
  await expect(panel(page).getByRole("button", { name: "Удалить Вмятина.jpg" })).toHaveCount(0)
  await expect(panel(page).getByRole("button", { name: "Скачать Вмятина.jpg" })).toBeVisible()
  await expect(panel(page).getByRole("button", { name: "Удалить Скан.pdf" })).toBeVisible()
})

test("files are added one after another, removed and brought back", async ({ page }) => {
  const server = await openOrder(page, {}, "setup.exe")
  await opener(page).click()
  await expect(panel(page).getByText("Файлов пока нет")).toBeVisible()
  await panel(page).getByLabel("Добавить файлы").setInputFiles([
    { name: "Вмятина.jpg", mimeType: "image/jpeg", buffer: Buffer.from("one") },
    { name: "setup.exe", mimeType: "application/octet-stream", buffer: Buffer.from("two") },
    { name: "Видео.mp4", mimeType: "video/mp4", buffer: Buffer.alloc(5000) },
    { name: "Акт.pdf", mimeType: "application/pdf", buffer: Buffer.from("three") },
  ])
  await expect(names(page)).toHaveCount(2)
  await expect(names(page)).toContainText(["Вмятина.jpg", "Акт.pdf"])
  // A refused file says why and does not stop the rest; one too large is not sent at all.
  await expect(panel(page).getByRole("alert")).toHaveText(["Файлы .exe прикреплять нельзя: это программа или сценарий", "Файл больше 4.0 КБ"])
  expect(server.calls.filter((call) => call === "POST /files/uploads")).toHaveLength(3)
  await panel(page).getByRole("button", { name: "Скрыть setup.exe" }).click()
  await expect(panel(page).getByRole("alert")).toHaveCount(1)

  await panel(page).getByRole("button", { name: "Удалить Акт.pdf" }).click()
  await expect(names(page)).toHaveCount(1)
  await page.getByRole("button", { name: "Вернуть", exact: true }).click()
  await expect(names(page)).toHaveCount(2)
  await panel(page).getByRole("button", { name: "Удалить Вмятина.jpg" }).click()
  await panel(page).getByText("Удалённые: 1").click()
  await expect(panel(page).getByText(/^Можно вернуть до 22\.10\.2026 · кто удалил: Мария Котова$/)).toBeVisible()
  await panel(page).getByRole("button", { name: "Вернуть Вмятина.jpg" }).click()
  await expect(names(page)).toHaveCount(2)
  await page.keyboard.press("Escape")
  await expect(opener(page)).toHaveText("Файлы2")
  await expect(opener(page)).toBeFocused()
})

test("pictures open one by one, other files are saved", async ({ page }) => {
  await openOrder(page, { items: [file(1, "Спереди.png", { preview: "image" }), file(2, "Смета.xlsx"), file(3, "Сзади.png", { preview: "image" })] })
  await opener(page).click()
  await panel(page).getByRole("button", { name: "Спереди.png" }).first().click()
  const first = page.getByRole("dialog", { name: "Спереди.png" })
  await expect(first.getByRole("img", { name: "Спереди.png" })).toBeVisible()
  await expect(first.getByText("1 из 2")).toBeVisible()
  await expect(first.getByRole("button", { name: "Предыдущий файл" })).toBeDisabled()
  await page.keyboard.press("ArrowRight")
  const second = page.getByRole("dialog", { name: "Сзади.png" })
  await expect(second.getByRole("img", { name: "Сзади.png" })).toBeVisible()
  await expect(second.getByRole("button", { name: "Следующий файл" })).toBeDisabled()
  let download = page.waitForEvent("download")
  await second.getByRole("button", { name: "Скачать" }).click()
  expect((await download).suggestedFilename()).toBe("Сзади.png")
  await page.keyboard.press("Escape")
  await expect(names(page).filter({ hasText: "Спереди" }).getByRole("button").first()).toBeFocused()
  download = page.waitForEvent("download")
  await names(page).filter({ hasText: "Смета" }).getByRole("button").first().click()
  expect((await download).suggestedFilename()).toBe("Смета.xlsx")
})

test("whoever may only read the files changes nothing, and closed files have no button", async ({ page }) => {
  await openOrder(page, { canChange: false, items: [file(1, "Акт.pdf", { preview: "pdf" })] })
  await opener(page).click()
  await expect(names(page)).toHaveCount(1)
  await expect(panel(page).getByRole("button", { name: "Скачать Акт.pdf" })).toBeVisible()
  await expect(panel(page).getByLabel("Добавить файлы")).toHaveCount(0)
  await expect(panel(page).getByRole("button", { name: /^Удалить/ })).toHaveCount(0)

  await page.unrouteAll({ behavior: "ignoreErrors" })
  await openOrder(page, null)
  await expect(page.locator('input[value="ЗК-021"]')).toBeVisible()
  await expect(opener(page)).toHaveCount(0)
})

test("the panel fits a phone", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 700 })
  await openOrder(page, { items: [file(1, `Очень длинное имя файла ${"с подробностями ".repeat(8)}.png`, { preview: "image" })] })
  await opener(page).click()
  await expect(names(page)).toHaveCount(1)
  const remove = panel(page).getByRole("button", { name: /^Удалить/ })
  await expect(remove).toBeInViewport({ ratio: 1 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
})
