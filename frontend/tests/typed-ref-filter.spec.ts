import { expect, test } from "@playwright/test"
import { commonAPIResponse, ids, installSession, json } from "./helpers"
import { makeRoute, modelRoute } from "./fixtures/subordinate-contracts"
import type { AdvancedFilterItem } from "@/types/common"
import type { JsonObject } from "@/lib/json-value"

const pair = { refType: "Make", refId: ids.token }
const options = [
    { name: "Make", label: "Марка", category: "catalog", route: makeRoute },
    { name: "Model", label: "Модель", category: "catalog", route: modelRoute },
]
const date = "2026-03-01T00:00:00Z"
const field = { key: "target", label: "Объект", fieldType: "typed_ref", allowedRefTypes: options }
const row = {
    id: ids.outflow,
    version: 1,
    deletionMark: false,
    code: "1",
    name: "Заказ",
    target: pair,
    targetDisplay: { id: pair.refId, name: "Марка А", typeLabel: "Марка" },
    single: null,
}

test("typed filter saves the pair and restores it after a type change", async ({ page }) => {
    await installSession(page)
    await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
    const meta = {
        key: "typed_pair",
        name: "TypedPair",
        type: "catalog",
        routePrefix: "typed-pairs",
        presentation: { singular: "Ссылка", plural: "Ссылки" },
        fields: [
            { name: "name", type: "string", label: "Название" },
            { name: "target", type: "typed_ref", label: "Объект", allowedRefTypes: ["Make", "Model"] },
        ],
    }
    const queries: AdvancedFilterItem[][] = []
    const views: JsonObject[] = []
    const list = (items: object[]) => ({ items, totalCount: items.length, hasMore: false, hasPrev: false })
    await page.route("**/api/v1/**", async route => {
        const request = route.request()
        const url = new URL(request.url())
        const path = url.pathname.slice(7)
        if (path === "/auth/me/permissions")
            return json(route, { items: ["catalog:typed_pair:read", "catalog:make:read", "catalog:model:read"] })
        if (path === "/meta/entities")
            return json(route, [
                meta,
                ...options.map(o => ({
                    name: o.name,
                    key: o.name.toLowerCase(),
                    routePrefix: o.route,
                    type: o.category,
                    presentation: { singular: o.label, plural: o.label },
                })),
            ])
        if (path.endsWith("/filters")) return json(route, [field])
        if (path.startsWith("/meta/")) return json(route, meta)
        if (path === "/catalog/typed-pairs") {
            queries.push(JSON.parse(url.searchParams.get("filter") ?? "[]"))
            return json(route, list([row]))
        }
        if (path === "/catalog/" + makeRoute)
            return json(
                route,
                list([{ id: ids.token, code: "A", name: "Марка А", version: 1, deletionMark: false }]),
            )
        if (path === "/resolve-refs")
            return json(route, [
                {
                    ...pair,
                    presentation: "Марка А",
                    number: "1",
                    date,
                    entityType: "catalog",
                    posted: false,
                    deletionMark: false,
                },
            ])
        if (path === "/me/list-views" && request.method() === "POST") {
            const saved = {
                ...request.postDataJSON(),
                id: ids.wallet,
                authorId: ids.user,
                version: 1,
                sortOrder: 0,
                createdAt: date,
                updatedAt: date,
            }
            if (!saved.config.sortColumn) delete saved.config.sortColumn
            views.push(saved)
            return json(route, saved)
        }
        if (path.startsWith("/me/list-views/")) return json(route, views)
        return json(route, commonAPIResponse(url.pathname) ?? list([]))
    })
    await page.goto("/catalogs/typed-pairs")
    await page.getByRole("button", { name: "Добавить фильтр" }).click()
    await page.getByRole("dialog").getByText("Объект", { exact: true }).dblclick()
    await page.getByRole("button", { name: "Завершить редактирование" }).click()
    const kind = page.getByRole("combobox", { name: "Вид объекта" })
    await kind.click()
    await page.getByRole("option", { name: "Марка", exact: true }).click()
    const apply = page.getByRole("button", { name: "Применить фильтры" })
    await apply.click()
    await expect.poll(() => queries.at(-1)).toEqual([{ field: "target_type", operator: "eq", value: "Make" }])
    await page.getByText("Любой объект вида", { exact: true }).click()
    await page.getByRole("option", { name: /Марка А/ }).click()
    await apply.click()
    await expect.poll(() => queries.at(-1)).toEqual([{ field: "target", operator: "eq", value: pair }])
    await page.getByRole("button", { name: "Действия с видом" }).click()
    await page.getByText("Сохранить как новый вид").click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("textbox").fill("Только А")
    await dialog.getByRole("button", { name: "Сохранить", exact: true }).click()
    await expect.poll(() => views.length).toBe(1)
    await expect(dialog).toBeHidden()
    await kind.click()
    await page.getByRole("option", { name: "Модель" }).click()
    await apply.click()
    await expect.poll(() => queries.at(-1)).toEqual([{ field: "target_type", operator: "eq", value: "Model" }])
    const view = page.locator("button[role=combobox]").filter({ hasText: /Без вида|Только А/ })
    if ((await view.innerText()).includes("Только А")) {
        await view.click()
        await page.getByRole("option", { name: "Без вида" }).click()
    }
    await view.click()
    await page.getByRole("option", { name: "Только А" }).click()
    await expect(kind).toContainText("Марка")
    await expect(page.getByRole("combobox").filter({ hasText: "Марка А" })).toBeVisible()
    await expect.poll(() => queries.at(-1)).toEqual([{ field: "target", operator: "eq", value: pair }])
})

test("report links to the typed object and switches saved variants", async ({ page }) => {
    await installSession(page)
    await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
    const column = { key: "target", label: "Объект", type: "typed_ref", allowedRefTypes: options }
    const variants = options.map((o, i) => ({
        id: i ? ids.wallet : ids.token,
        datasetKey: "document-journal",
        name: "Вид " + o.label,
        authorId: ids.user,
        visibility: "personal",
        isDefault: false,
        version: 1,
        createdAt: date,
        updatedAt: date,
        config: {
            selectedFields: ["target"],
            visibleColumns: ["target"],
            groupBy: [],
            sortColumn: null,
            sortDirection: "asc",
            filters: { __advancedState: { target_type: { operator: "eq", value: o.name } } },
            advancedFilters: [{ field: "target_type", operator: "eq", value: o.name }],
        },
    }))
    await page.route("**/api/v1/**", async route => {
        const path = new URL(route.request().url()).pathname
        if (path.endsWith("/metadata"))
            return json(route, {
                key: "document-journal",
                name: "Журнал",
                filters: [],
                columns: [column],
                availableFields: [{ ...column, name: "target", kind: "dimension" }],
            })
        if (path.endsWith("/variants")) return json(route, variants)
        return json(route, commonAPIResponse(path) ?? { items: [row], totalItems: 1, truncated: false })
    })
    await page.goto("/reports/document-journal")
    await page.getByRole("button", { name: "Сформировать", exact: true }).click()
    await expect(page.getByRole("link", { name: "Марка А" })).toHaveAttribute(
        "href",
        "/catalogs/" + makeRoute + "/" + ids.token,
    )
    for (const option of options) {
        await page.getByRole("button", { name: /Варианты/ }).click()
        await page.getByRole("menuitem", { name: "Вид " + option.label }).click()
        await expect(page.getByRole("combobox", { name: "Вид объекта" })).toContainText(option.label)
    }
})
