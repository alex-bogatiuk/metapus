import { expect, test } from "@playwright/test"
import { commonAPIResponse, ids, installSession, json } from "./helpers"
import { makeRoute, modelRoute } from "./fixtures/subordinate-contracts"

test("typed reference preserves an unavailable object and clears only on user action", async ({ page }) => {
    await installSession(page)
    const metadata = { key: "typed_pair", name: "TypedPair", type: "catalog", routePrefix: "typed-pairs",
        presentation: { singular: "Ссылка", plural: "Ссылки" },
        fields: [{ name: "name", type: "string", label: "Название" }, { name: "code", type: "string" },
            { name: "target", label: "Объект", type: "typed_ref", allowedRefTypes: ["Make", "Model"] },
            { name: "single", label: "Марка", type: "typed_ref", allowedRefTypes: ["Make"] }] }
    const pair = { refType: "Make", refId: ids.merchant }
    const row = { id: ids.token, name: "Форма", code: "1", version: 1, deletionMark: false, target: pair, single: pair }
    const writes: (typeof row)[] = []
    await page.route("**/api/v1/**", async route => {
        const path = new URL(route.request().url()).pathname.slice(7)
        if (path === "/auth/me/permissions") return json(route, { items: ["catalog:typed_pair:read", "catalog:typed_pair:update", "catalog:make:read", "catalog:model:read"] })
        if (path === `/catalog/${makeRoute}`) return json(route, { items: [
            { id: ids.network, name: "Новая марка", version: 1, deletionMark: false, code: "M" },
        ], totalCount: 1, hasMore: false, hasPrev: false })
        if (path === "/meta/entities") return json(route, [metadata,
            { key: "make", name: "Make", type: "catalog", routePrefix: makeRoute, presentation: { singular: "Марка", plural: "Марки" } },
            { key: "model", name: "Model", type: "catalog", routePrefix: modelRoute, presentation: { singular: "Модель", plural: "Модели" } }])
        if (path.startsWith("/meta/")) return json(route, metadata)
        if (path === "/resolve-refs") return json(route, [])
        if (path === `/catalog/typed-pairs/${ids.token}`) {
            if (route.request().method() === "PUT") {
                writes.push(route.request().postDataJSON())
                Object.assign(row, writes.at(-1), { version: row.version + 1 })
            }
            return json(route, row)
        }
        return json(route, commonAPIResponse("/api/v1" + path) ?? { items: [], totalCount: 0, hasMore: false, hasPrev: false })
    })
    await page.goto(`/catalogs/typed-pairs/${ids.token}`)
    const target = page.locator('[data-field="target"]')
    await expect(target).toContainText("Объект недоступен")
    await expect(page.locator('[data-field="single"] [data-slot="select-trigger"]')).toHaveCount(0)
    await page.locator('[data-field="name"] input').fill("Изменено")
    const save = page.getByRole("button", { name: "Записать", exact: true })
    await save.click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].target).toEqual(pair)
    await target.getByRole("combobox").first().click()
    await page.getByRole("option", { name: "Модель" }).click()
    await save.click()
    await expect.poll(() => writes.length).toBe(2)
    expect(writes[1].target).toBeNull()
    await target.getByRole("combobox").first().click()
    await page.getByRole("option", { name: "Марка" }).click()
    const suggestions = page.waitForRequest((req) => new URL(req.url()).pathname === `/api/v1/catalog/${makeRoute}`)
    await target.getByRole("combobox").last().click()
    expect(new URL((await suggestions).url()).searchParams.get("skipCount")).toBe("true")
    await page.getByRole("option", { name: /Новая марка/ }).click()
    await save.click()
    await expect.poll(() => writes.length).toBe(3)
    expect(writes[2].target).toEqual({ refType: "Make", refId: ids.network })
    await target.getByRole("combobox").last().getByRole("button").last().click()
    await save.click()
    await expect.poll(() => writes.length).toBe(4)
    expect(writes[3].target).toBeNull()
})

test("document pair in list, draft, line request, read mode and movements", async ({ page }) => {
    await installSession(page)
    const api = "/document/typed-order"
    const path = "/documents/typed-orders"
    const card = path + "/" + ids.outflow
    const make = { refType: "Make", refId: ids.token }
    const model = { refType: "Model", refId: ids.token }
    const target = { name: "target", type: "typed_ref", label: "Объект", allowedRefTypes: ["Make", "Model"] }
    const meta = { key: "typed_order", name: "TypedOrder", type: "document", routePrefix: "typed-order",
        presentation: { singular: "Заказ", plural: "Заказы" },
        fields: [target, { name: "description", label: "Описание", type: "string" }],
        tableParts: [{ name: "lines", label: "Строки", columns: [target] }] }
    const capabilities = { list: true, read: true, create: false, update: true, delete: false, setDeletionMark: false,
        post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
        exportList: false, printForms: false, relatedDocuments: false, movements: true }
    const date = "2026-01-02T10:00:00Z"
    const names: Record<string, string> = { Make: "Марка А", Model: "Модель Б" }
    const display = (ref: typeof make) => ({ id: ref.refId, name: names[ref.refType], typeLabel: ref.refType })
    const item = { id: ids.outflow, version: 1, deletionMark: false, number: "T-1", posted: false, date, description: "Заказ",
        target: make, targetDisplay: display(make), lines: [{ lineId: ids.wallet, lineNo: 1, target: model, targetDisplay: display(model) }] }
    const link = "/catalogs/" + makeRoute + "/" + ids.token
    const writes: { lines: { target: typeof make | null }[] }[] = []
    const list = (items: object[]) => ({ items, hasMore: false, hasPrev: false, totalCount: items.length })
    await page.route("**/api/v1/**", async route => {
        const request = route.request()
        const url = new URL(request.url()).pathname.slice(7)
        if (url === "/auth/me/permissions") return json(route, { items: ["document:typed_order:read", "document:typed_order:update", "catalog:make:read", "catalog:model:read"] })
        if (url === "/meta/entities") return json(route, [{ ...meta, capabilities },
            { key: "make", name: "Make", type: "catalog", routePrefix: makeRoute, presentation: { singular: "Марка", plural: "Марки" } },
            { key: "model", name: "Model", type: "catalog", routePrefix: modelRoute, presentation: { singular: "Модель", plural: "Модели" } }])
        if (url.endsWith("/filters")) return json(route, [])
        if (url.startsWith("/meta/")) return json(route, { ...meta, capabilities })
        if (url === "/resolve-refs") {
            const refs: (typeof make)[] = request.postDataJSON().refs
            return json(route, refs.map(ref => ({ ...ref, presentation: names[ref.refType], number: "1", date,
                entityType: "catalog", posted: false, deletionMark: false })))
        }
        if (url === "/catalog/" + makeRoute) return json(route, list([{ id: ids.token, name: names.Make, code: "A", version: 1, deletionMark: false }]))
        if (url === api) return json(route, list([item]))
        if (url === api + "/" + item.id) {
            if (request.method() === "PUT") {
                const body = request.postDataJSON()
                writes.push(body)
                const pair = body.lines[0].target
                Object.assign(item, body, { version: item.version + 1,
                    lines: [{ ...body.lines[0], lineNo: 1, targetDisplay: pair ? display(pair) : undefined }] })
            }
            return json(route, item)
        }
        if (url.endsWith("/movements")) return json(route, { count: 1, movements: [{ registerName: "Пары", period: date,
            recordType: "receipt", columns: [{ key: "target", type: "typed_ref", label: "Объект" }],
            data: { target: { ...make, ...display(make), url: link } } }] })
        return json(route, commonAPIResponse("/api/v1" + url) ?? list([]))
    })
    await page.goto(path)
    await expect(page.getByText(names.Make, { exact: true }).first()).toBeVisible()
    await page.goto(card)
    const header = page.locator('[data-field="target"]').first()
    const cell = page.locator('td[data-field="lines.0.target"]')
    await expect(header).toContainText(names.Make)
    await expect(cell).toContainText(names.Model)
    await cell.evaluate(element => {
        const clipboardData = new DataTransfer()
        clipboardData.setData("text/plain", "Ошибка-вставки")
        element.dispatchEvent(new ClipboardEvent("paste", { bubbles: true, cancelable: true, clipboardData }))
    })
    await expect(page.getByText(/Не распознано:.*Ошибка-вставки/).first()).toBeVisible()
    await expect(cell).toContainText(names.Model)
    const edit = async () => {
        if (!await cell.getByRole("combobox").count()) await cell.dblclick({ delay: 50 })
        await expect(cell.getByRole("combobox").first()).toBeVisible()
    }
    await edit()
    await cell.getByRole("combobox").first().click()
    await page.getByRole("option", { name: "Марка" }).click()
    await cell.getByRole("combobox").last().click()
    await page.getByRole("option", { name: /Марка А/ }).click()
    await expect(cell).toContainText(names.Make)
    await page.locator('[data-tab-id="/"]').click()
    await expect(page).toHaveURL(/\/$/)
    await page.locator(`[data-tab-id="${card}"]`).click()
    await expect(cell).toContainText(names.Make)
    const save = page.getByRole("button", { name: "Записать", exact: true })
    await save.click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].lines[0].target).toEqual(make)
    await edit()
    await cell.getByRole("combobox").last().getByRole("button").last().click()
    await save.click()
    await expect.poll(() => writes.length).toBe(2)
    expect(writes[1].lines[0]).toHaveProperty("target", null)
    capabilities.update = false
    await page.reload()
    await expect(header).toContainText(names.Make)
    await expect(header.getByRole("combobox").first()).toBeDisabled()
    await page.goto(card + "/movements")
    const movement = page.getByRole("link", { name: names.Make, exact: true }).first()
    await expect(movement).toHaveAttribute("href", link)
    await movement.click()
    await expect(page).toHaveURL(link)
})

test("compound reference does not poison sibling reference field cache while resolving", async ({ page }) => {
    await installSession(page)
    const metadata = {
        key: "typed_pair", name: "TypedPair", type: "catalog", routePrefix: "typed-pairs",
        presentation: { singular: "Ссылка", plural: "Ссылки" },
        fields: [
            { name: "name", type: "string", label: "Название" },
            { name: "code", type: "string", label: "Код" },
            { name: "target", label: "Основание", type: "typed_ref", allowedRefTypes: ["Make"] },
            { name: "refId", label: "Марка", type: "reference", referenceType: "make" },
        ],
    }
    const pair = { refType: "Make", refId: ids.merchant }
    const row = { id: ids.token, name: "Форма", code: "1", version: 1, deletionMark: false, target: pair, single: null, refId: ids.merchant }
    await page.route("**/api/v1/**", async route => {
        const path = new URL(route.request().url()).pathname.slice(7)
        if (path === "/auth/me/permissions") return json(route, { items: ["catalog:typed_pair:read", "catalog:typed_pair:update", "catalog:make:read"] })
        if (path === "/meta/entities") return json(route, [metadata,
            { key: "make", name: "Make", type: "catalog", routePrefix: makeRoute, presentation: { singular: "Марка", plural: "Марки" } }])
        if (path.startsWith("/meta/")) return json(route, metadata)
        if (path === "/resolve-refs") {
            await new Promise((r) => setTimeout(r, 80))
            return json(route, [{
                ...pair, presentation: "Марка А", number: "1", date: "2026-01-02T10:00:00Z",
                entityType: "catalog", posted: false, deletionMark: false,
            }])
        }
        if (path === `/catalog/${makeRoute}/${ids.merchant}`) {
            return json(route, { id: ids.merchant, name: "Марка А", code: "M-1", version: 1, deletionMark: false })
        }
        if (path === `/catalog/typed-pairs/${ids.token}`) return json(route, row)
        return json(route, commonAPIResponse("/api/v1" + path) ?? { items: [], totalCount: 0, hasMore: false, hasPrev: false })
    })
    await page.goto(`/catalogs/typed-pairs/${ids.token}`)
    await expect(page.locator('[data-field="target"]')).toContainText("Марка А")
    await expect(page.locator('[data-field="refId"]')).toContainText("Марка А")
    await expect(page.locator('[data-field="refId"]')).not.toContainText("Объект недоступен")
})
