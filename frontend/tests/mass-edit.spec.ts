import { expect, test, type Page } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const id = (n: number) => `20000000-0000-4000-8000-00000000000${n}`
const jobId = id(9)
const url = "/processings/change_catalog"
const run = "processing:change_catalog:run"
const update = "catalog:contract:update"
const names = ["Первый", "Второй", "Третий"]

const meta: ProcessingMetadataResponse = {
    key: "change_catalog", label: "Групповое изменение справочников", description: "", subsystem: "Справочники", url, permission: run, type: "processing",
    fields: [{ name: "catalog", label: "Справочник", type: "string", required: true }],
    tableParts: [
        { name: "items", label: "Объекты", columns: ["id", "version", "name"].map(name => ({ name, type: "string" })) },
        { name: "fields", label: "Новые значения", columns: ["field", "value"].map(name => ({ name, type: "string" })) },
    ],
    commands: [{ key: "run", label: "Изменить", mode: "batched", permission: "", preview: true, sensitive: false }],
}
const contract = {
    key: "contract", name: "Contract", type: "catalog", routePrefix: "contracts", readPermission: "catalog:contract:read",
    presentation: { singular: "Договор", plural: "Договоры" },
    fields: [
        { name: "code", label: "Код", type: "string" },
        { name: "name", label: "Наименование", type: "string", required: true },
        { name: "paymentTermDays", label: "Отсрочка, дней", type: "integer", massEdit: true },
        { name: "validTo", label: "Действует до", type: "date", massEdit: true },
    ],
}

async function setup(page: Page, permissions = ["catalog:contract:read", update, run]) {
    await installSession(page)
    const sent: Record<"preview" | "run", JsonObject[]> = { preview: [], run: [] }
    let status = "running"
    await page.route("**/api/v1/**", route => {
        const request = route.request()
        const { pathname } = new URL(request.url())
        const path = pathname.slice("/api/v1".length)
        if (path === "/auth/me/permissions") return json(route, { items: permissions })
        if (path === "/meta/entities") {
            const { fields: _fields, ...summary } = contract
            return json(route, [summary])
        }
        if (/^\/meta\/contract\/filters$/i.test(path) || path.startsWith("/me/list-views/")) return json(route, [])
        if (/^\/meta\/contract$/i.test(path)) return json(route, contract)
        if (path === "/catalog/contracts") return json(route, {
            items: names.map((name, i) => ({ id: id(i + 1), code: `CT-${i + 1}`, name, version: 1, deletionMark: false, paymentTermDays: 10, attributes: {} })),
            hasMore: false, hasPrev: false, totalCount: names.length,
        })
        if (path === url) return json(route, meta)
        if (path === `${url}/jobs`) return json(route, [])
        if (path === `${url}/commands/run/preview`) {
            sent.preview.push(request.postDataJSON())
            return json(route, { message: "Будет изменено объектов: 2 из 3", data: {
                fields: [{ field: "paymentTermDays", label: "Отсрочка, дней", value: 45 }],
                rows: names.map((name, i) => ({ id: id(i + 1), version: 4 + i, code: `CT-${i + 1}`, name, old: [{ value: i === 1 ? 45 : 10 }], state: i === 1 ? "unchanged" : "change" })),
            } })
        }
        if (path === `${url}/commands/run/run`) {
            sent.run.push(request.postDataJSON())
            return json(route, { jobId }, 202)
        }
        const job = `${url}/commands/run/jobs/${jobId}`
        if (path === `${job}/parameters`) return json(route, sent.run[0])
        if (path === `${job}/errors`) return json(route, [{ seq: 1, line: 1, column: "", code: "CONCURRENT_MODIFICATION", message: "Объект изменён после предпросмотра" }])
        if (path === `${job}/cancel`) {
            status = "cancelled"
            return route.fulfill({ status: 204 })
        }
        if (path === job) return json(route, {
            id: jobId, status, checkpoint: 1, fileName: "", fileSize: 0, errorCode: "", errorMessage: "", result: { message: "" },
            progress: { phase: "running", rows: 1, applied: 0, bytesRead: 0, errorCount: 1 },
        })
        return json(route, commonAPIResponse(pathname, { ...erpUser, isAdmin: false }) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    })
    return sent
}

const more = (page: Page) => page.getByRole("button", { name: /^Еще/ })

test("Выбранные в списке договоры проверяются, меняются с версиями предпросмотра и получают итог", async ({ page }) => {
    const sent = await setup(page)
    await page.goto("/catalogs/contracts")
    await expect(page.getByRole("cell", { name: "Первый", exact: true })).toBeVisible()
    await page.getByRole("checkbox", { name: "Выбрать все строки" }).click()
    await more(page).click()
    await page.getByRole("menuitem", { name: "Изменить реквизиты… (3)" }).click()
    await expect(page).toHaveURL(new RegExp(url))
    await expect(page.getByText("Договоры: выбрано объектов 3.")).toBeVisible()

    const apply = page.getByRole("button", { name: /^Изменить/ })
    await expect(page.getByRole("checkbox")).toHaveCount(2)
    await expect(apply).toBeDisabled()
    await page.getByRole("checkbox", { name: "Изменить «Отсрочка, дней»" }).click()
    await page.getByRole("group", { name: "Новое значение «Отсрочка, дней»" }).getByRole("spinbutton").fill("45")
    await expect(apply).toBeDisabled()
    await page.getByRole("button", { name: "Проверить изменения" }).click()
    const preview = page.getByRole("region", { name: "Предпросмотр изменений" })
    await expect(preview.getByRole("row", { name: /Первый/ })).toContainText("10 → 45")
    await expect(preview.getByRole("row", { name: /Второй/ })).toContainText("Уже такое")
    expect(sent.preview).toEqual([{
        catalog: "contract", fields: [{ field: "paymentTermDays", value: 45 }],
        items: names.map((name, i) => ({ id: id(i + 1), name, version: 0 })),
    }])

    await page.getByRole("button", { name: "Изменить (2)" }).click()
    const outcome = page.getByRole("region", { name: "Итог по объектам" })
    await expect(outcome.getByRole("row", { name: /Первый/ })).toContainText("Пропущен: Объект изменён после предпросмотра")
    await expect(outcome.getByRole("row", { name: /Третий/ })).toContainText("Ожидает")
    expect(sent.run).toEqual([{
        catalog: "contract", fields: [{ field: "paymentTermDays", value: 45 }],
        items: [{ id: id(1), name: "Первый", version: 4 }, { id: id(3), name: "Третий", version: 6 }],
    }])
    await page.getByRole("button", { name: "Отменить задание" }).click()
    await expect(outcome.getByRole("row", { name: /Третий/ })).toContainText("Не обработан")
    await expect(page.getByText("running")).toHaveCount(0)
})

test("Новое значение после проверки требует проверить снова", async ({ page }) => {
    await setup(page)
    await page.goto("/catalogs/contracts")
    await page.getByRole("cell", { name: "Первый", exact: true }).click({ button: "right" })
    await page.getByRole("menuitem", { name: "Изменить реквизиты…" }).click()
    await expect(page.getByText("Договоры: выбрано объектов 1.")).toBeVisible()
    await page.getByRole("checkbox", { name: "Изменить «Отсрочка, дней»" }).click()
    await page.getByRole("spinbutton").fill("45")
    await page.getByRole("button", { name: "Проверить изменения" }).click()
    await expect(page.getByRole("button", { name: "Изменить (2)" })).toBeEnabled()
    await page.getByRole("spinbutton").fill("60")
    await expect(page.getByRole("button", { name: "Изменить", exact: true })).toBeDisabled()
    await expect(page.getByRole("region", { name: "Предпросмотр изменений" })).toHaveCount(0)
})

test("Без права на изменение действия нет, а обработка без выбора объясняет, что делать", async ({ page }) => {
    await setup(page, ["catalog:contract:read", run])
    await page.goto("/catalogs/contracts")
    await expect(page.getByRole("cell", { name: "Первый", exact: true })).toBeVisible()
    await more(page).click()
    await expect(page.getByRole("menuitem", { name: "Настройка списка" })).toBeVisible()
    await expect(page.getByRole("menuitem", { name: /Изменить реквизиты/ })).toHaveCount(0)
    await page.goto(url)
    await expect(page.getByText(/Объекты не выбраны/)).toBeVisible()
})
