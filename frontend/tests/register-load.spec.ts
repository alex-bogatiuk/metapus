import { createHash } from "node:crypto"
import { expect, test, type Page, type Route } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type {
    CreateFileRequest,
    ProcessingErrorsResponse,
    ProcessingJobResponse,
    ProcessingMetadataResponse,
    PutFileChunkRequest,
} from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const url = "/processings/load_register"
const fileID = "20000000-0000-4000-8000-000000000001"
const checkID = "20000000-0000-4000-8000-000000000002"
const loadID = "20000000-0000-4000-8000-000000000003"
const offers = {
    key: "offers", label: "Предложения поставщиков", periodicity: "none", columns: [
        { column: "supplier_id", label: "Поставщик", type: "ref", dimension: true, required: true, refKey: "supplier" },
        { column: "article", label: "Артикул", type: "string", dimension: true, required: true },
        { column: "price", label: "Цена", type: "money", dimension: false, required: false, currency: "currency_id" },
    ],
}
const rates = {
    key: "rates", label: "Курсы поставщиков", periodicity: "day", columns: [
        { column: "period", label: "Период", type: "date", dimension: false, required: true },
        { column: "rate", label: "Курс", type: "decimal", dimension: false, required: true },
    ],
}
const text = (name: string, label: string) => ({ name, label, type: "string" })
const meta: ProcessingMetadataResponse = {
    key: "load_register", label: "Загрузка регистров сведений", description: "", subsystem: "Регистры", url,
    permission: "processing:load_register:run", type: "processing",
    fields: [text("register", "Регистр"), { name: "file", label: "Файл", type: "file" }, text("mode", "Режим"), text("period", "Период")],
    tableParts: [
        { name: "columns", label: "Колонки файла", columns: [text("header", "Колонка файла"), text("column", "Реквизит регистра")] },
        { name: "scope", label: "Область замещения", columns: [text("column", "Измерение"), text("value", "Значение")] },
    ],
    commands: [
        { key: "registers", label: "Показать регистры", mode: "view", permission: "", preview: true, sensitive: false },
        { key: "columns", label: "Прочитать колонки", mode: "view", permission: "", preview: true, sensitive: false },
        { key: "check", label: "Проверить", mode: "atomic", permission: "", preview: false, sensitive: false },
        { key: "load", label: "Загрузить", mode: "atomic", permission: "", preview: false, sensitive: false },
    ],
}
const csv = "Поставщик;Артикул;Стоимость\nSUP;A-1;100\nSUP;A-2;200\n"
const chunkSize = 16
const sha = (data: Buffer) => createHash("sha256").update(data).digest("hex")

function job(id: string, over: Partial<ProcessingJobResponse> = {}): ProcessingJobResponse {
    return {
        id, status: "completed", checkpoint: 0, errorCode: "", errorMessage: "", fileName: "offers.csv", fileSize: Buffer.byteLength(csv),
        progress: { phase: "", bytesRead: 0, rows: 2, applied: 0, errorCount: 0 }, result: { message: "" },
        ...over,
    }
}

type Setup = { permissions?: string[]; registers?: object[]; check?: ProcessingJobResponse; load?: ProcessingJobResponse; errors?: ProcessingErrorsResponse }

async function setup(page: Page, flags: Setup = {}) {
    await installSession(page)
    const calls = {
        create: [] as CreateFileRequest[],
        chunks: new Map<number, PutFileChunkRequest>(),
        columns: [] as JsonObject[],
        runs: [] as { command: string; params: JsonObject }[],
        cancelled: false,
    }
    const jobs = {
        check: flags.check ?? job(checkID, { result: { message: "«Предложения поставщиков», offers.csv: будет записано 2, удалено 1", data: { wouldWrite: 2, wouldDelete: 1 } } }),
        load: flags.load ?? job(loadID, { result: { message: "«Предложения поставщиков», offers.csv: записано 2, удалено 1", data: { written: 2, deleted: 1 } } }),
    }
    await page.route("**/api/v1/**", async (route: Route) => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
        const path = pathname.slice("/api/v1".length)
        if (path === "/auth/me/permissions") return json(route, { items: flags.permissions ?? [meta.permission, "register:offers:import", "register:rates:import"] })
        if (path === url) return json(route, meta)
        if (path === `${url}/jobs`) return json(route, [])
        if (path === `${url}/commands/registers/preview`) return json(route, { message: "", data: flags.registers ?? [offers, rates] })
        if (path === `${url}/files`) {
            const body: CreateFileRequest = request.postDataJSON()
            calls.create.push(body)
            return json(route, { id: fileID, chunkSize, chunks: Math.ceil(body.size / chunkSize) }, 201)
        }
        const chunk = path.match(/\/files\/[^/]+\/chunks\/(\d+)$/)
        if (chunk) {
            calls.chunks.set(Number(chunk[1]), request.postDataJSON())
            return route.fulfill({ status: 204 })
        }
        if (path === `${url}/commands/columns/preview`) {
            const params: JsonObject = request.postDataJSON()
            calls.columns.push(params)
            return json(route, { message: "", data: params.register === offers.key
                ? { headers: ["Поставщик", "Артикул", "Стоимость"], rows: [["SUP", "A-1", "100"], ["SUP", "A-2", "200"]],
                    columns: [{ header: "Поставщик", column: "supplier_id" }, { header: "Артикул", column: "article" }] }
                : { headers: ["Курс"], rows: [["3"]], columns: [{ header: "Курс", column: "rate" }] } })
        }
        const command = path.match(/\/commands\/(check|load)\/(run|jobs\/[^/]+)(\/\w+)?$/)
        if (command) {
            const name = command[1] === "check" ? "check" : "load"
            if (command[2] === "run") {
                calls.runs.push({ command: name, params: request.postDataJSON() })
                return json(route, { jobId: jobs[name].id }, 202)
            }
            if (command[3] === "/parameters") return json(route, calls.runs.findLast(run => run.command === name)?.params ?? {})
            if (command[3] === "/errors") {
                const after = Number(searchParams.get("after"))
                return json(route, (flags.errors ?? []).filter(row => row.seq > after).slice(0, 100))
            }
            if (command[3] === "/cancel") {
                calls.cancelled = true
                return route.fulfill({ status: 204 })
            }
            return json(route, calls.cancelled ? { ...jobs[name], status: "cancelled" } : jobs[name])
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

async function chooseRegister(page: Page, label: string) {
    await page.getByRole("combobox", { name: "Регистр" }).click()
    await page.getByRole("option", { name: label }).click()
}

const chooseFile = (page: Page, name = "offers.csv") =>
    page.getByLabel("Файл для загрузки").setInputFiles({ name, mimeType: "text/csv", buffer: Buffer.from(csv) })

test("a file goes up in checked parts, is checked and then loaded with the same parameters", async ({ page }) => {
    const calls = await setup(page)
    await page.goto(url)
    await expect(page.getByRole("heading", { name: meta.label })).toBeVisible()
    await chooseRegister(page, offers.label)
    await chooseFile(page)
    const price = page.getByRole("combobox", { name: "Поле для колонки «Стоимость»" })
    await expect(price).toHaveText("Не загружать")
    await expect(page.getByRole("combobox", { name: "Поле для колонки «Артикул»" })).toHaveText("Артикул *")
    expect(calls.columns).toEqual([{ register: offers.key, file: fileID }])

    const file = Buffer.from(csv)
    expect(calls.create).toEqual([{ fileName: "offers.csv", size: file.length, sha256: sha(file) }])
    const numbers = Array.from({ length: Math.ceil(file.length / chunkSize) }, (_, n) => n)
    expect(numbers.length).toBeGreaterThan(2)
    expect([...calls.chunks.keys()].sort((a, b) => a - b)).toEqual(numbers)
    const parts = numbers.map(n => Buffer.from(calls.chunks.get(n)!.content, "base64"))
    expect(Buffer.concat(parts).equals(file)).toBe(true)
    parts.forEach((part, n) => expect(calls.chunks.get(n)!.sha256).toBe(sha(part)))

    await price.click()
    await page.getByRole("option", { name: "Цена" }).click()
    await page.getByRole("radio", { name: "Заместить в области" }).click()
    const check = page.getByRole("button", { name: "Проверить", exact: true })
    await expect(check).toBeDisabled()
    await expect(page.getByText("Укажите хотя бы одно измерение области замещения.")).toBeVisible()
    await page.getByLabel("Поставщик", { exact: true }).fill(" SUP ")
    await check.click()

    await expect(page).toHaveURL(`${url}?command=check&job=${checkID}`)
    const params = {
        register: offers.key, file: fileID, mode: "replace", period: "", scope: [{ column: "supplier_id", value: "SUP" }],
        columns: [{ header: "Поставщик", column: "supplier_id" }, { header: "Артикул", column: "article" }, { header: "Стоимость", column: "price" }],
    }
    expect(calls.runs).toEqual([{ command: "check", params }])
    await expect(page.getByText("Файл offers.csv", { exact: false })).toBeVisible()
    await expect(page.getByText("Будет записано", { exact: true })).toBeVisible()

    await page.getByRole("button", { name: "Загрузить", exact: true }).click()
    await expect(page).toHaveURL(`${url}?command=load&job=${loadID}`)
    expect(calls.runs.at(-1)).toEqual({ command: "load", params })
    await expect(page.getByText("Записано", { exact: true })).toBeVisible()
    await expect(page.getByRole("button", { name: "Загрузить", exact: true })).toHaveCount(0)

    // The form keeps what was loaded.
    await page.getByRole("link", { name: "Вернуться к параметрам" }).click()
    await expect(price).toHaveText("Цена")
    await expect(page.getByLabel("Поставщик", { exact: true })).toHaveValue("SUP")
})

test("another register reads the same file anew and asks for its period", async ({ page }) => {
    const calls = await setup(page)
    await page.goto(url)
    await chooseRegister(page, offers.label)
    await chooseFile(page)
    await expect(page.getByRole("combobox", { name: "Поле для колонки «Стоимость»" })).toBeVisible()
    await chooseRegister(page, rates.label)
    await expect(page.getByRole("combobox", { name: "Поле для колонки «Курс»" })).toHaveText("Курс *")
    expect(calls.create).toHaveLength(1)
    await expect(page.getByRole("radio", { name: "Заместить в области" })).toBeDisabled()
    const load = page.getByRole("button", { name: "Загрузить", exact: true })
    await expect(load).toBeDisabled()
    await expect(page.getByText("Выберите колонки для обязательных полей: Период.")).toBeVisible()
    await page.getByLabel("Период", { exact: true }).fill("02.12.2026")
    await load.click()
    await expect(page).toHaveURL(`${url}?command=load&job=${loadID}`)
    expect(calls.runs).toEqual([{ command: "load", params: {
        register: rates.key, file: fileID, mode: "upsert", period: "02.12.2026", scope: [], columns: [{ header: "Курс", column: "rate" }],
    } }])
})

test("a file the server would refuse is not sent", async ({ page }) => {
    const calls = await setup(page, { registers: [offers] })
    await page.goto(url)
    // The only register needs no choice.
    await expect(page.getByRole("combobox", { name: "Регистр" })).toHaveText(offers.label)
    await chooseFile(page, "offers.xls")
    await expect(page.getByText("Загрузить можно файл XLSX или CSV")).toBeVisible()
    expect(calls.create).toEqual([])
})

test("a failed load shows its row errors page by page", async ({ page }) => {
    const errors = Array.from({ length: 130 }, (_, i): ProcessingErrorsResponse[number] =>
        ({ seq: i + 1, line: i + 2, column: "Цена", code: "INVALID_NUMBER", message: `Не число в строке ${i + 2}` }))
    await setup(page, { errors, load: job(loadID, {
        status: "failed", errorCode: "ROW_ERRORS", errorMessage: "«Предложения поставщиков», offers.csv: в файле есть ошибки",
        progress: { phase: "", bytesRead: 0, rows: 130, applied: 0, errorCount: 130 },
    }) })
    await page.goto(`${url}?command=load&job=${loadID}`)
    await expect(page.getByText("offers.csv: в файле есть ошибки")).toBeVisible()
    await expect(page.getByText("Строка 2 Цена — Не число в строке 2", { exact: true })).toBeVisible()
    await expect(page.getByText("Не число в строке 102")).toHaveCount(0)
    await page.getByRole("button", { name: "Далее" }).click()
    await expect(page.getByText("Не число в строке 131")).toBeVisible()
    await expect(page.getByRole("button", { name: "Далее" })).toHaveCount(0)
})

test("a running load shows how much of the file is read and can be cancelled", async ({ page }) => {
    const calls = await setup(page, { load: job(loadID, { status: "running", progress: { phase: "Чтение файла", bytesRead: 23, rows: 0, applied: 0, errorCount: 0 } }) })
    await page.goto(`${url}?command=load&job=${loadID}`)
    await expect(page.getByText("Чтение файла", { exact: true })).toBeVisible()
    await expect(page.getByText(`Прочитано 23 Б из ${Buffer.byteLength(csv)} Б`)).toBeVisible()
    await page.getByRole("button", { name: "Отменить задание" }).click()
    await expect(page.getByText("Загрузить — Отменено")).toBeVisible()
    expect(calls.cancelled).toBe(true)
})

test("without a register to load the form says so", async ({ page }) => {
    await setup(page, { registers: [] })
    await page.goto(url)
    await expect(page.getByText("Нет регистров, которые вы можете загружать из файла.")).toBeVisible()
    await expect(page.getByLabel("Файл для загрузки")).toHaveCount(0)
})

test("find references summarizes information register records", async ({ page }) => {
    await setup(page, { permissions: ["system:admin"] })
    await page.goto(`/admin/find-references?entityName=Supplier&entityId=${fileID}`)
    const table = page.getByRole("table", { name: "Записи регистров сведений и настройки" })
    await expect(table.getByRole("row", { name: `${offers.label} Поставщик 1250` })).toBeVisible()
    await expect(page.getByText("Ссылки на данный объект не найдены.")).toHaveCount(0)
})
