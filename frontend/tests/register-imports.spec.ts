import { createHash } from "node:crypto"
import { expect, test, type Page, type Route } from "@playwright/test"
import type {
    CreateRegisterImportRequest,
    PutRegisterImportChunkRequest,
    RegisterImportFieldsResponse,
    RegisterImportResponse,
    RegisterimportRegister,
    RegisterImportErrorsResponse,
    StartRegisterImportRequest,
} from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const jobID = "20000000-0000-4000-8000-000000000001"
const offers: RegisterimportRegister = { key: "offers", label: "Предложения поставщиков", periodicity: "none" }
const rates: RegisterimportRegister = { key: "rates", label: "Курсы поставщиков", periodicity: "day" }
const fields: RegisterImportFieldsResponse = {
    periodicity: "none",
    columns: [
        { column: "supplier_id", label: "Поставщик", type: "ref", dimension: true, required: true, refKey: "supplier", refTable: "cat_suppliers" },
        { column: "article", label: "Артикул", type: "string", dimension: true, required: true },
        { column: "price", label: "Цена", type: "money", dimension: false, required: false, currency: "currency_id" },
    ],
}
const csv = "Поставщик;Артикул;Стоимость\nSUP;A-1;100\nSUP;A-2;200\n"
const chunkSize = 16
const sha = (data: Buffer) => createHash("sha256").update(data).digest("hex")

function job(over: Partial<RegisterImportResponse> = {}): RegisterImportResponse {
    return {
        id: jobID, register: offers.key, author: erpUser.id, status: "queued", mode: "replace", run: 0, failures: 0,
        createdAt: "2026-12-09T10:00:00Z", lastActivityAt: "2026-12-09T10:00:00Z", queuedAt: "2026-12-09T10:00:01Z",
        startedAt: null, finishedAt: null, phase: "", bytesRead: 0, rows: 0, applied: 0, errorCount: 0,
        written: 0, deleted: 0, wouldWrite: 0, wouldDelete: 0,
        fileName: "offers.csv", fileSize: Buffer.byteLength(csv), mapping: {}, scope: {}, period: "", dryRun: false, errorCode: "", errorMessage: "",
        ...over,
    }
}

type Setup = {
    permissions?: string[]
    /** Successive answers of GET /register-imports/:id; the last one repeats. */
    states?: RegisterImportResponse[]
    /** The answer once the job was cancelled. */
    cancelled?: RegisterImportResponse
    errors?: RegisterImportErrorsResponse
}

async function setup(page: Page, flags: Setup = {}) {
    await installSession(page)
    const calls = {
        create: [] as CreateRegisterImportRequest[],
        chunks: new Map<number, PutRegisterImportChunkRequest>(),
        start: [] as StartRegisterImportRequest[],
        cancel: 0,
        errorPages: [] as string[],
    }
    const states = flags.states ?? [job()]
    let polled = 0
    await page.route("**/api/v1/**", async (route: Route) => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
        const path = pathname.slice("/api/v1".length)
        const method = request.method()
        if (path === "/auth/me/permissions") return json(route, { items: flags.permissions ?? ["register:offers:import", "register:rates:import"] })
        if (path === "/registers/information") return json(route, [offers, rates])
        if (path === `/registers/information/${offers.key}/import/fields`) return json(route, fields)
        if (path === `/registers/information/${offers.key}/imports` && method === "POST") {
            const body: CreateRegisterImportRequest = request.postDataJSON()
            calls.create.push(body)
            return json(route, { id: jobID, chunkSize, chunks: Math.ceil(body.size / chunkSize) }, 201)
        }
        if (path === `/registers/information/${offers.key}/imports`) return json(route, [states.at(-1)])
        if (path === `/registers/information/${rates.key}/imports`) return json(route, [])
        const chunk = path.match(/^\/register-imports\/[^/]+\/chunks\/(\d+)$/)
        if (chunk && method === "PUT") {
            calls.chunks.set(Number(chunk[1]), request.postDataJSON())
            return route.fulfill({ status: 204 })
        }
        if (path === `/register-imports/${jobID}/preview`) {
            return json(route, { headers: ["Поставщик", "Артикул", "Стоимость"], mapping: { "Поставщик": "supplier_id", "Артикул": "article" }, rows: [["SUP", "A-1", "100"], ["SUP", "A-2", "200"]] })
        }
        if (path === `/register-imports/${jobID}/start`) {
            calls.start.push(request.postDataJSON())
            return route.fulfill({ status: 202, headers: { "content-length": "0" } })
        }
        if (path === `/register-imports/${jobID}/cancel`) {
            calls.cancel++
            return route.fulfill({ status: 204 })
        }
        if (path === `/register-imports/${jobID}/errors`) {
            calls.errorPages.push(searchParams.get("after") ?? "")
            const after = Number(searchParams.get("after") ?? 0)
            return json(route, (flags.errors ?? []).filter((e) => e.seq > after).slice(0, Number(searchParams.get("limit") ?? 100)))
        }
        if (path === `/register-imports/${jobID}`) {
            if (flags.cancelled && calls.cancel > 0) return json(route, flags.cancelled)
            return json(route, states[Math.min(polled++, states.length - 1)])
        }
        if (path === "/system/find-references") {
            return json(route, { items: [], total: 0, registers: [
                { registerKey: offers.key, registerLabel: offers.label, field: "supplier_id", fieldLabel: "Поставщик", count: 1250 },
            ] })
        }
        return json(route, commonAPIResponse(pathname, erpUser) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    })
    return calls
}

test("a file goes up in checked parts and starts a replace with the chosen mapping", async ({ page }) => {
    const calls = await setup(page, {
        states: [
            job({ status: "running", phase: "reading", bytesRead: 20, rows: 1, startedAt: "2026-12-09T10:00:02Z" }),
            job({ status: "completed", phase: "applying", bytesRead: 46, rows: 2, applied: 2, written: 2, deleted: 1,
                startedAt: "2026-12-09T10:00:02Z", finishedAt: "2026-12-09T10:00:05Z", mapping: { "Поставщик": "supplier_id", "Артикул": "article", "Стоимость": "price" }, scope: { supplier_id: "SUP" } }),
        ],
    })
    await page.goto("/registers/imports")
    await expect(page.getByRole("heading", { name: "Загрузка регистров сведений" })).toBeVisible()
    await expect(page.getByRole("combobox", { name: "Регистр" })).toHaveText(offers.label)
    await page.getByRole("button", { name: "Загрузить из файла" }).click()

    const dialog = page.getByRole("dialog")
    await dialog.getByLabel("Файл для загрузки").setInputFiles({ name: "offers.csv", mimeType: "text/csv", buffer: Buffer.from(csv) })
    await expect(dialog.getByRole("combobox", { name: "Поле для колонки «Стоимость»" })).toHaveText("Не загружать")

    const file = Buffer.from(csv)
    expect(calls.create).toEqual([{ fileName: "offers.csv", size: file.length, sha256: sha(file) }])
    const numbers = Array.from({ length: Math.ceil(file.length / chunkSize) }, (_, n) => n)
    expect(numbers.length).toBeGreaterThan(2)
    expect([...calls.chunks.keys()].sort((a, b) => a - b)).toEqual(numbers)
    const parts = numbers.map((n) => Buffer.from(calls.chunks.get(n)!.content, "base64"))
    expect(Buffer.concat(parts).equals(file)).toBe(true)
    parts.forEach((part, n) => expect(calls.chunks.get(n)!.sha256).toBe(sha(part)))

    await dialog.getByRole("combobox", { name: "Поле для колонки «Стоимость»" }).click()
    await page.getByRole("option", { name: "Цена" }).click()
    await dialog.getByLabel("Заместить в области").click()
    const load = dialog.getByRole("button", { name: "Загрузить", exact: true })
    await expect(load).toBeDisabled()
    await expect(dialog.getByText("Укажите хотя бы одно измерение области замещения.")).toBeVisible()
    await dialog.getByLabel("Поставщик", { exact: true }).fill(" SUP ")
    await load.click()

    await expect(page).toHaveURL(`/registers/imports/${jobID}`)
    expect(calls.start).toEqual([{ mapping: { "Поставщик": "supplier_id", "Артикул": "article", "Стоимость": "price" }, mode: "replace", scope: { supplier_id: "SUP" } }])
    expect(calls.cancel).toBe(0)
    await expect(page.getByRole("heading", { name: `Загрузка: ${offers.label}` })).toBeVisible()
    await expect(page.getByText("Загружено", { exact: true })).toBeVisible()
    await expect(page.getByText("Записано", { exact: true })).toBeVisible()
    await expect(page.getByText("Поставщик: SUP")).toBeVisible()
})

test("closing the dialog after the upload cancels the job that was not started", async ({ page }) => {
    const calls = await setup(page)
    await page.goto("/registers/imports")
    await page.getByRole("button", { name: "Загрузить из файла" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByLabel("Файл для загрузки").setInputFiles({ name: "offers.csv", mimeType: "text/csv", buffer: Buffer.from(csv) })
    await expect(dialog.getByRole("combobox", { name: "Поле для колонки «Стоимость»" })).toBeVisible()
    await dialog.getByRole("button", { name: "Отмена" }).click()
    await expect.poll(() => calls.cancel).toBe(1)
    expect(calls.start).toEqual([])
})

test("a file the server would refuse is not sent", async ({ page }) => {
    const calls = await setup(page)
    await page.goto("/registers/imports")
    await page.getByRole("button", { name: "Загрузить из файла" }).click()
    await page.getByRole("dialog").getByLabel("Файл для загрузки").setInputFiles({ name: "offers.xls", mimeType: "application/vnd.ms-excel", buffer: Buffer.from("x") })
    await expect(page.getByText("Загрузить можно файл XLSX или CSV")).toBeVisible()
    expect(calls.create).toEqual([])
})

test("a failed job shows its row errors page by page", async ({ page }) => {
    const errors = Array.from({ length: 130 }, (_, i): RegisterImportErrorsResponse[number] =>
        ({ seq: i + 1, line: i + 2, column: "price", code: "INVALID_NUMBER", message: `Не число в строке ${i + 2}` }))
    const calls = await setup(page, { states: [job({ status: "failed", errorCount: 130, errorMessage: "В файле есть ошибки", finishedAt: "2026-12-09T10:00:05Z" })], errors })
    await page.goto(`/registers/imports/${jobID}`)
    await expect(page.getByText("В файле есть ошибки")).toBeVisible()
    await expect(page.getByText("Не число в строке 101", { exact: true })).toBeVisible()
    await expect(page.getByRole("row", { name: "2 Цена Не число в строке 2", exact: true })).toBeVisible()
    await expect(page.getByText("Не число в строке 102", { exact: true })).toHaveCount(0)
    await page.getByRole("button", { name: "Показать ещё" }).click()
    await expect(page.getByText("Не число в строке 131", { exact: true })).toBeVisible()
    expect(calls.errorPages.at(-1)).toBe("100")
    await expect(page.getByRole("button", { name: "Показать ещё" })).toHaveCount(0)
    await expect(page.getByRole("button", { name: "Отменить" })).toHaveCount(0)
})

test("a running job shows how much of the file is read and can be cancelled", async ({ page }) => {
    const calls = await setup(page, { states: [job({ status: "running", phase: "reading", bytesRead: 23 })], cancelled: job({ status: "cancelled" }) })
    await page.goto(`/registers/imports/${jobID}`)
    await expect(page.getByRole("progressbar", { name: "Прочитано из файла" })).toBeVisible()
    await expect(page.getByText("Этап: чтение файла")).toBeVisible()
    await page.getByRole("button", { name: "Отменить" }).click()
    await expect(page.getByText("Отменено", { exact: true })).toBeVisible()
    expect(calls.cancel).toBe(1)
})

test("another user's job shows no file, options or errors", async ({ page }) => {
    const calls = await setup(page, { states: [job({
        status: "failed", errorCount: 3, author: "30000000-0000-4000-8000-000000000001",
        fileName: undefined, fileSize: undefined, mapping: undefined, scope: undefined, period: undefined, dryRun: undefined, errorCode: undefined, errorMessage: undefined,
    })] })
    await page.goto(`/registers/imports/${jobID}`)
    await expect(page.getByText("Файл другого пользователя")).toBeVisible()
    await expect(page.getByText("Ошибки в строках")).toHaveCount(0)
    await expect(page.getByRole("button", { name: "Отменить" })).toHaveCount(0)
    expect(calls.errorPages).toEqual([])
})

test("the loading screen is linked for a user with some register's import right", async ({ page }) => {
    await setup(page, { permissions: ["register:rates:import"] })
    await page.goto("/")
    await expect(page.getByRole("link", { name: "Загрузка регистров" })).toBeVisible()
})

test("the loading screen is closed without an import right", async ({ page }) => {
    await setup(page, { permissions: ["register:rates:read"] })
    await page.goto("/registers/imports")
    await expect(page.getByText("Нет доступа к загрузке регистров")).toBeVisible()
    await expect(page.getByRole("link", { name: "Загрузка регистров" })).toHaveCount(0)
})

test("find references summarizes information register records", async ({ page }) => {
    await setup(page, { permissions: ["system:admin"] })
    await page.goto(`/admin/find-references?entityName=Supplier&entityId=${jobID}`)
    const table = page.getByRole("table", { name: "Записи регистров сведений и настройки" })
    await expect(table.getByRole("row", { name: `${offers.label} Поставщик 1250` })).toBeVisible()
    await expect(page.getByText("Ссылки на данный объект не найдены.")).toHaveCount(0)
})
