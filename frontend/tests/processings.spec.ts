import { expect, test, type Page } from "@playwright/test"
import type { ProcessingMetadataResponse, ProcessingSummary } from "@/types/generated/http-contracts"
import { commonAPIResponse, installSession, json } from "./helpers"

const item: ProcessingSummary = {
    key: "probe", label: "Проверка артикулов", subsystem: "Склад", url: "/processings/probe",
    permission: "processing:probe:run", description: "Найти совпадения",
}
const meta: ProcessingMetadataResponse = {
    ...item, type: "processing",
    fields: [{ name: "name", label: "Название", type: "string", required: true }],
    tableParts: [{ name: "items", label: "Строки", columns: [{ name: "article", type: "string", label: "Артикул" }] }],
    commands: [
        { key: "check", label: "Проверить", mode: "sync", permission: "", preview: true, sensitive: false },
        { key: "apply", label: "Применить", mode: "batched", permission: "", preview: false, sensitive: false },
    ],
}
const id = "20000000-0000-4000-8000-000000000001"
async function setup(page: Page) {
    await installSession(page)
    let cancelled = false
    await page.route("**/api/v1/**", route => {
        const { pathname } = new URL(route.request().url())
        const path = pathname.slice("/api/v1".length)
        if (path === "/auth/me/permissions") return json(route, { items: [item.permission] })
        if (path === "/processings") return json(route, [item])
        if (path === item.url) return json(route, meta)
        if (path === `${item.url}/jobs`) return json(route, cancelled ? [
            { id, command: "apply", authorId: id, authorName: "", status: "cancelled", fileName: "", message: "",
                progress: { phase: "", rows: 4, applied: 3, bytesRead: 0, errorCount: 1 }, createdAt: "2026-12-22T10:00:00Z", finishedAt: "2026-12-22T10:01:00Z" },
        ] : [])
        if (path.endsWith("/check/preview")) return json(route, { message: "Совпадений нет" })
        if (path.endsWith("/check/run")) return json(route, { result: { message: "Проверка завершена" } })
        if (path.endsWith("/apply/run")) return json(route, { jobId: id }, 202)
        if (path.endsWith("/cancel")) {
            cancelled = true
            return route.fulfill({ status: 204 })
        }
        if (path.endsWith("/jobs/" + id)) return json(route, {
            id, status: cancelled ? "cancelled" : "running", checkpoint: 3, fileName: "", fileSize: 0, errorCode: "", errorMessage: "",
            progress: { phase: "", rows: 4, applied: 3, bytesRead: 0, errorCount: 1 }, result: { message: "" },
        })
        if (path.endsWith("/errors")) return json(route, [{ seq: 1, line: 4, column: "Артикул", code: "missing", message: "Нет артикула" }])
        return json(route, commonAPIResponse(pathname) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    })
}

test("Список, параметры, временная строка, предпросмотр и запуск", async ({ page }) => {
    await setup(page)
    await page.goto("/processings")
    const search = page.getByRole("searchbox", { name: "Поиск обработок" })
    await search.fill("чужая")
    await expect(page.getByText("Ничего не найдено")).toBeVisible()
    await search.fill("склад")
    await page.getByRole("link", { name: /Проверка артикулов/ }).click()
    await page.getByLabel("Название", { exact: false }).first().fill("Тест")
    await page.getByRole("button", { name: /Добавить строку/ }).first().click()
    await page.locator("main input#article").first().fill("A-1")
    await page.getByRole("button", { name: /Предпросмотр/ }).click()
    await expect(page.getByText("Совпадений нет")).toBeVisible()
    const run = page.waitForRequest("**/check/run")
    await page.getByRole("button", { name: "Проверить", exact: true }).click()
    const request = await run
    expect(request.headers()["idempotency-key"]).toBeTruthy()
    expect(request.postDataJSON()).toEqual({ name: "Тест", items: [{ article: "A-1" }] })
    await expect(page.getByText("Проверка завершена")).toBeVisible()
})

test("Статус после перезагрузки, ошибки и отмена фонового задания", async ({ page }) => {
    await setup(page)
    await page.goto(item.url)
    await page.getByRole("button", { name: "Применить" }).click()
    await expect(page.getByText(/Применить — В работе/)).toBeVisible()
    await page.reload()
    await expect(page.getByText(/Нет артикула/)).toBeVisible()
    await page.getByRole("button", { name: "Отменить задание" }).click()
    await expect(page.getByText(/Применить — Отменено/)).toBeVisible()
    // The run stays in the list after its page is left.
    await page.getByRole("link", { name: "Вернуться к параметрам" }).click()
    const runs = page.getByRole("region", { name: "Мои запуски" })
    await expect(runs.getByRole("cell", { name: "Отменено" })).toBeVisible()
    await runs.getByRole("link").click()
    await expect(page.getByText(/Применить — Отменено/)).toBeVisible()
})

test("Доступная обработка открывается из меню и палитры", async ({ page }) => {
    await setup(page)
    await page.goto("/processings")
    const menu = page.getByRole("button", { name: "Обработки", exact: true })
    await menu.click()
    const section = page.getByRole("dialog", { name: "Обработки" })
    await expect(section.getByRole("link", { name: /Проверка артикулов/ })).toHaveAttribute("href", item.url)
    await expect(section.getByText("Удаление помеченных объектов")).toHaveCount(0)
    await menu.click()
    await page.getByRole("button", { name: "Поиск и команды" }).click()
    await page.getByPlaceholder("Раздел, запись, команда, ссылка или выражение…").fill("Проверка артикулов")
    await page.getByRole("option", { name: item.label }).click()
    await expect(page.getByRole("heading", { name: item.label })).toBeVisible()
})

test("Обработка занимает всю ширину, а команды остаются на виду при прокрутке", async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 500 })
    await setup(page)
    const fields = Array.from({ length: 60 }, (_, index) => ({ name: `field${index}`, label: `Поле ${index}`, type: "string" }))
    await page.route(`**/api/v1${item.url}`, route => json(route, { ...meta, fields: [...meta.fields, ...fields] }))
    await page.goto(item.url)
    const content = page.locator("#main-content")
    await expect(content.getByRole("link", { name: "Все обработки" })).toHaveCount(0)

    const area = (await content.boundingBox())!
    const form = (await content.locator("main").boundingBox())!
    expect(form.width).toBeGreaterThan(area.width - 20)
    const rows = (await content.getByRole("button", { name: /Добавить строку/ }).first().boundingBox())!
    expect(rows.x - area.x).toBeLessThan(40)

    const command = content.getByRole("button", { name: "Проверить", exact: true })
    const before = (await command.boundingBox())!
    await content.hover()
    await page.mouse.wheel(0, 10_000)
    await expect(content.getByRole("button", { name: /Добавить строку/ }).first()).toBeInViewport()
    expect((await command.boundingBox())!.y).toBeCloseTo(before.y, 0)

    // The answer is in sight although the command is at the top and the page is long.
    await page.route("**/check/run", route => json(route, { code: "VALIDATION_ERROR", message: "Укажите артикул" }, 422))
    await page.mouse.wheel(0, -10_000)
    await command.click()
    await expect(content.getByRole("alert")).toBeInViewport({ ratio: 1 })

    await content.getByRole("button", { name: "Описание обработки" }).click()
    await expect(page.getByRole("dialog").getByText(item.description)).toBeVisible()
})

test("Открытое меню закрывает собой верхнюю полосу обработки", async ({ page }) => {
    await setup(page)
    await page.goto(item.url)
    const box = (await page.locator("#main-content").getByRole("button", { name: "Проверить", exact: true }).boundingBox())!
    const onTop = () => page.evaluate(([x, y]) => !!document.elementFromPoint(x, y)?.closest('[role="dialog"]'),
        [box.x + box.width / 2, box.y + box.height / 2])
    expect(await onTop()).toBe(false)
    await page.getByRole("button", { name: "Обработки", exact: true }).click()
    await expect(page.getByRole("dialog", { name: "Обработки" })).toBeVisible()
    await expect.poll(onTop).toBe(true)
})

const tab = (page: Page, id: string) => page.locator(`[data-tab-id="${id}"]`)
const nameField = (page: Page) => page.getByLabel("Название", { exact: false }).first()

async function visitHome(page: Page) {
    await tab(page, "/").click()
    await expect(page).toHaveURL(/\/$/)
    await expect(page.getByRole("heading", { name: item.label })).toHaveCount(0)
}

test("Параметры, строки и результат переживают смену вкладки, но не её закрытие", async ({ page }) => {
    await setup(page)
    await page.goto("/")
    await page.goto(item.url)
    await nameField(page).fill("Тест")
    await page.getByRole("button", { name: /Добавить строку/ }).first().click()
    await page.locator("main input#article").first().fill("A-1")
    await page.getByRole("button", { name: /Предпросмотр/ }).click()
    await expect(page.getByText("Совпадений нет")).toBeVisible()

    await visitHome(page)
    await tab(page, item.url).click()
    await expect(nameField(page)).toHaveValue("Тест")
    await expect(page.locator("main input#article").first()).toHaveValue("A-1")
    await expect(page.getByText("Совпадений нет")).toBeVisible()

    await visitHome(page)
    await tab(page, item.url).getByRole("button").click()
    await expect(tab(page, item.url)).toHaveCount(0)
    await page.getByRole("button", { name: "Обработки", exact: true }).click()
    await page.getByRole("dialog", { name: "Обработки" }).getByRole("link", { name: /Проверка артикулов/ }).click()
    await expect(nameField(page)).toHaveValue("")
})

test("Фоновый запуск не уводит из другой вкладки, а его вкладка открывает задание", async ({ page }) => {
    await setup(page)
    let answer = () => {}
    const held = new Promise<void>(resolve => { answer = resolve })
    await page.route("**/apply/run", async route => {
        await held
        await json(route, { jobId: id }, 202)
    })
    await page.goto("/")
    await page.goto(item.url)
    const sent = page.waitForRequest("**/apply/run")
    await page.getByRole("button", { name: "Применить" }).click()
    await sent
    await visitHome(page)
    await tab(page, item.url).click()
    await expect(page.getByRole("button", { name: "Применить" })).toBeDisabled()
    await visitHome(page)
    const answered = page.waitForResponse("**/apply/run")
    answer()
    await answered
    await expect(page).toHaveURL(/\/$/)
    await tab(page, item.url).click()
    await expect(page.getByText(/Применить — В работе/)).toBeVisible()
})

test("Повтор после ответа «уже выполняется» идёт с тем же ключом", async ({ page }) => {
    await setup(page)
    const keys: (string | undefined)[] = []
    await page.route("**/check/run", route => {
        keys.push(route.request().headers()["idempotency-key"])
        return keys.length === 1
            ? json(route, { code: "IDEMPOTENCY_IN_PROGRESS", message: "Операция уже выполняется или завершена." }, 409)
            : json(route, { result: { message: "Проверка завершена" } })
    })
    await page.goto(item.url)
    const run = page.getByRole("button", { name: "Проверить", exact: true })
    await run.click()
    await expect(page.getByText("Операция уже выполняется или завершена.")).toBeVisible()
    await run.click()
    await expect(page.getByText("Проверка завершена")).toBeVisible()
    expect(keys[0]).toBeTruthy()
    expect(keys[1]).toBe(keys[0])
})

test("Макет ценников показывается без запуска и уходит на печать", async ({ page }) => {
    await setup(page)
    await page.route("**/api/v1/processings/probe", route => json(route, {
        ...meta, fields: [],
        tableParts: [{ name: "items", label: "Товары", columns: [
            { name: "itemId", type: "reference", label: "Номенклатура", referenceType: "item", required: true },
            { name: "quantity", type: "integer", label: "Экземпляров", default: "1", required: true },
        ] }],
        commands: [{ key: "layout", label: "Показать макет", mode: "view", permission: "", preview: true, sensitive: false }],
    } satisfies ProcessingMetadataResponse))
    await page.route("**/commands/layout/preview", route => json(route, {
        message: "Ценники: 1.", page: "<!DOCTYPE html><title>Ценники</title><script>document.title='ran'</script><p>Масло 5W-30</p>",
    }))
    await page.goto(item.url)
    await expect(page.getByRole("button", { name: /Предпросмотр/ })).toHaveCount(0)
    await expect(page.getByRole("region", { name: "Мои запуски" })).toHaveCount(0)
    await page.getByRole("button", { name: /Добавить строку/ }).first().click()
    const sent = page.waitForRequest("**/commands/layout/preview")
    await page.getByRole("button", { name: "Показать макет" }).click()
    expect((await sent).postDataJSON()).toMatchObject({ items: [{ quantity: 1 }] })
    await expect(page.getByText("Ценники: 1.")).toBeVisible()
    const layout = page.getByTitle("Макет для печати")
    await expect(layout).toHaveAttribute("sandbox", "")
    await expect(layout.contentFrame().getByText("Масло 5W-30")).toBeVisible()
    // The printing frame leaves as soon as printing ends, so it is noted when it appears.
    const printed = await page.evaluateHandle(() => {
        const frames: { title: string; sandbox: string | null; html: string }[] = []
        new MutationObserver(changes => changes.forEach(change => change.addedNodes.forEach(node => {
            if (node instanceof HTMLIFrameElement) frames.push({ title: node.title, sandbox: node.getAttribute("sandbox"), html: node.srcdoc })
        }))).observe(document.body, { childList: true })
        return frames
    })
    await page.getByRole("button", { name: "Печать", exact: true }).click()
    await expect.poll(() => printed.jsonValue()).toEqual([
        { title: "Печатная форма", sandbox: "allow-same-origin allow-modals", html: expect.stringContaining("Масло 5W-30") },
    ])
})

test("Обработка выключенной функциональной опции скрыта в меню, на странице «Все обработки» и в палитре команд", async ({ page }) => {
    const gated: ProcessingSummary = {
        key: "vehicle_handover", label: "Выдача автомобиля", subsystem: "Продажи",
        url: "/processings/vehicle_handover", permission: "processing:vehicle_handover:run",
        description: "Выдача из заказ-наряда", option: "auto_service",
    }
    await installSession(page)
    await page.route("**/api/v1/**", route => {
        const { pathname } = new URL(route.request().url())
        const path = pathname.slice("/api/v1".length)
        if (path === "/auth/me/permissions") return json(route, { items: [item.permission, gated.permission] })
        if (path === "/options") {
            return json(route, [{ key: "auto_service", label: "Автосервис", enabled: false, enabledByDefault: false, layer: "addon", dependsOn: ["work_orders"] }])
        }
        if (path === "/processings") return json(route, [item, gated])
        return json(route, commonAPIResponse(pathname) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    })
    await page.goto("/processings")
    await expect(page.getByRole("link", { name: /Проверка артикулов/ })).toBeVisible()
    await expect(page.getByRole("link", { name: /Выдача автомобиля/ })).toHaveCount(0)

    const menu = page.getByRole("button", { name: "Обработки", exact: true })
    await menu.click()
    const section = page.getByRole("dialog", { name: "Обработки" })
    await expect(section.getByRole("link", { name: /Проверка артикулов/ })).toBeVisible()
    await expect(section.getByRole("link", { name: /Выдача автомобиля/ })).toHaveCount(0)
    await menu.click()

    await page.getByRole("button", { name: "Поиск и команды" }).click()
    await page.getByPlaceholder("Раздел, запись, команда, ссылка или выражение…").fill("Выдача автомобиля")
    await expect(page.getByRole("option", { name: /Выдача автомобиля/ })).toHaveCount(0)
})
