import { expect, test, type Page, type Route } from "@playwright/test"
import type { AdvancedFilterItem } from "@/types/common"
import type { JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// A catalog of groups and items: groups А ⊃ Б and В, item Э in В.
const api = "/catalog/counterparties"
const groupA = "20000000-0000-4000-8000-00000000000a"
const groupB = "20000000-0000-4000-8000-00000000000b"
const groupC = "20000000-0000-4000-8000-00000000000c"
const item = "20000000-0000-4000-8000-00000000000e"
const foldersOnly: AdvancedFilterItem[] = [{ field: "is_folder", operator: "eq", value: true }]

type Row = { id: string; code: string; name: string; isFolder: boolean; parentId?: string }
const rows: Row[] = [
    { id: groupA, code: "G-A", name: "Группа А", isFolder: true },
    { id: groupB, code: "G-B", name: "Подгруппа Б", isFolder: true, parentId: groupA },
    { id: groupC, code: "G-C", name: "Группа В", isFolder: true },
    { id: item, code: "I-E", name: "Элемент Э", isFolder: false, parentId: groupC },
]

const enumOf = (...values: string[]) => values.map((value) => ({ value, label: value }))
const metadata = {
    key: "counterparty", name: "Counterparty", type: "catalog", routePrefix: "counterparties",
    presentation: { singular: "Контрагент", plural: "Контрагенты" },
    readPermission: "catalog:counterparty:read",
    hierarchy: { type: "groups_and_items", folderParentOnly: true },
    fields: [
        { name: "code", label: "Код", type: "string" },
        { name: "name", label: "Наименование", type: "string", required: true },
        { name: "parentId", label: "Родитель", type: "reference", referenceType: "parent" },
        { name: "isFolder", label: "Группа", type: "boolean" },
        { name: "type", label: "Тип", type: "enum", required: true, enumValues: enumOf("supplier") },
        { name: "legalForm", label: "Юр. форма", type: "enum", required: true, enumValues: enumOf("company") },
    ],
}

/** The subtree of a row: the row and every row below it. */
function subtree(id: string): Set<string> {
    const found = new Set([id])
    for (let grew = true; grew;) {
        grew = false
        for (const row of rows) {
            if (row.parentId && found.has(row.parentId) && !found.has(row.id)) {
                found.add(row.id)
                grew = true
            }
        }
    }
    return found
}

function response(row: Row, version = 1): JsonObject {
    const parent = rows.find((candidate) => candidate.id === row.parentId)
    return {
        id: row.id, code: row.code, name: row.name, version, deletionMark: false, isFolder: row.isFolder,
        ...(row.parentId ? { parentId: row.parentId } : {}),
        ...(parent ? { parent: { id: parent.id, name: parent.name, code: parent.code } } : {}),
        type: "supplier", legalForm: "company", fullName: null, inn: null, attributes: {},
    }
}

async function serve(page: Page) {
    await installSession(page)
    const lists: { filter: AdvancedFilterItem[]; orderBy: string | null }[] = []
    const writes: JsonObject[] = []
    await page.route("**/api/v1/**", async (route: Route) => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
        const path = pathname.slice("/api/v1".length)
        if (path === "/auth/me/permissions") return json(route, { items: ["catalog:counterparty:read", "catalog:counterparty:create", "catalog:counterparty:update"] })
        if (path === "/meta/entities") {
            const { fields: _fields, ...summary } = metadata
            return json(route, [summary])
        }
        if (path === "/meta/Counterparty/filters" || path === "/meta/counterparty/filters") return json(route, [
            { key: "parentId", label: "Родитель", fieldType: "reference", refEndpoint: api, refEntityName: "Counterparty", refHierarchy: metadata.hierarchy },
        ])
        if (path === "/meta/Counterparty" || path === "/meta/counterparty") return json(route, metadata)
        if ((path === api || path === api + "/lookup") && request.method() === "GET") {
            const filter: AdvancedFilterItem[] = JSON.parse(searchParams.get("filter") ?? "[]")
            lists.push({ filter, orderBy: searchParams.get("orderBy") })
            let found = rows
            for (const condition of filter) {
                if (condition.field === "is_folder") found = found.filter((row) => row.isFolder === condition.value)
                if (condition.field === "id" && condition.operator === "nin_hierarchy") {
                    const excluded = subtree(String(condition.value))
                    found = found.filter((row) => !excluded.has(row.id))
                }
                if (condition.field === "parent_id" && condition.operator === "in_hierarchy") {
                    const group = subtree(String(condition.value))
                    found = found.filter((row) => row.parentId && group.has(row.parentId))
                }
            }
            if (path === api + "/lookup") return json(route, { items: found, hasMore: false })
            return json(route, { items: found.map((row) => response(row)), hasMore: false, hasPrev: false, totalCount: found.length })
        }
        if (path === api && request.method() === "POST") {
            const body = request.postDataJSON() as JsonObject
            writes.push(body)
            return json(route, response({ id: "20000000-0000-4000-8000-0000000000ff", code: "NEW", name: String(body.name), isFolder: body.isFolder === true }), 201)
        }
        const row = rows.find((candidate) => path === `${api}/${candidate.id}`)
        if (row && request.method() === "PUT") {
            const body = request.postDataJSON() as JsonObject
            writes.push(body)
            const parentId = typeof body.parentId === "string" ? body.parentId : undefined
            return json(route, response({ ...row, name: String(body.name), parentId }, 2))
        }
        if (row) return json(route, response(row))
        if (path.startsWith("/me/list-views/")) return json(route, [])
        return json(route, commonAPIResponse(pathname, erpUser) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    })
    return { lists, writes }
}

const parentField = (page: Page) => page.locator('[data-field="parentId"]').getByRole("combobox")
const offered = (page: Page) => page.getByRole("option")

test("a new record picks its parent among the groups and chooses to be a group", async ({ page }) => {
    await serve(page)
    await page.goto("/catalogs/counterparties/new")
    await expect(page.locator('[data-field="isFolder"]').getByRole("switch")).toBeEnabled()
    await parentField(page).click()
    await expect(offered(page)).toHaveText([/Группа А/, /Подгруппа Б/, /Группа В/])
})

test("a stored group offers neither itself nor its subtree, even from recent selections", async ({ page }) => {
    const fixture = await serve(page)
    await page.goto(`/catalogs/counterparties/${groupA}`)
    await expect(page.locator('[data-field="name"] input')).toHaveValue("Группа А")
    // Both the group and its child were previously selected elsewhere.
    await page.evaluate(([key, value]) => localStorage.setItem(`metapus-scoped-ref-recent:${localStorage.getItem("metapus-cache-scope")}:${key}`, value), [
        `${api}::${JSON.stringify(foldersOnly)}`, JSON.stringify([rows[0], rows[1]].map(({ id, name, code }) => ({ id, name, code }))),
    ])
    // A stored group shows a badge, not the switch.
    await expect(page.locator('[data-field="isFolder"]')).toHaveCount(0)
    await expect(page.getByText("Группа", { exact: true })).toBeVisible()

    await parentField(page).click()
    await expect(offered(page)).toHaveText([/Группа В/])
    expect(fixture.lists.at(-1)?.filter).toEqual([...foldersOnly, { field: "id", operator: "nin_hierarchy", value: groupA }])
    await page.keyboard.press("Escape")

    // «Show all» asks with the same exclusion and does not sort by a reference.
    await parentField(page).click()
    await page.getByText("Показать все…").click()
    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText("Группа В")).toBeVisible()
    await expect(dialog.getByText("Подгруппа Б")).toHaveCount(0)
    const requests = fixture.lists.length
    await dialog.getByRole("columnheader", { name: "Родитель" }).click()
    await expect(dialog.getByText("Группа В")).toBeVisible()
    expect(fixture.lists.slice(requests).every((list) => list.orderBy !== "parent")).toBe(true)
    await page.keyboard.press("Escape")

    // Saving the group keeps isFolder in the request.
    await page.locator('[data-field="name"] input').fill("Группа А (опт)")
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => fixture.writes.length).toBe(1)
    expect(fixture.writes[0]).toMatchObject({ name: "Группа А (опт)", isFolder: true })
    await expect(page.getByText("Группа", { exact: true })).toBeVisible()
})

test("a copy of a group is written as a new group and may still be made an item", async ({ page }) => {
    const fixture = await serve(page)
    await page.goto(`/catalogs/counterparties/new?copyFrom=${groupC}`)
    const folder = page.locator('[data-field="isFolder"]').getByRole("switch")
    await expect(folder).toBeChecked()
    await folder.click()
    await expect(folder).not.toBeChecked()
    await folder.click()
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => fixture.writes.length).toBe(1)
    expect(fixture.writes[0]).toMatchObject({ isFolder: true })
    expect(fixture.writes[0]).not.toHaveProperty("id")
})

test("clearing the parent writes null", async ({ page }) => {
    const fixture = await serve(page)
    await page.goto(`/catalogs/counterparties/${item}`)
    await expect(parentField(page)).toContainText("Группа В")
    await page.locator('[data-field="parentId"]').getByRole("button", { name: /Очистить/ }).click()
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => fixture.writes.length).toBe(1)
    expect(fixture.writes[0].parentId).toBeNull()
    expect(fixture.writes[0].isFolder).toBe(false)
})

test("event log filters by catalog key, then record, and clears them independently", async ({ page }) => {
    await serve(page)
    await page.route("**/api/v1/auth/me/permissions", route => json(route, { items: ["event_log:read", "catalog:counterparty:read"] }))
    const filters: (string | null)[][] = []
    await page.route("**/api/v1/system/event-log**", route => {
        const { pathname, searchParams } = new URL(route.request().url())
        if (pathname.endsWith("/stats")) return json(route, { total: 0, info: 0, warning: 0, error: 0, critical: 0 })
        filters.push([searchParams.get("entityType"), searchParams.get("entityId")])
        return json(route, { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    })
    await page.goto("/admin/event-log")
    await page.getByText("Расширенные фильтры").click()
    await page.getByRole("combobox", { name: "Тип объекта" }).click()
    await page.getByRole("option", { name: "Контрагент" }).click()
    await expect.poll(() => filters.at(-1)).toEqual([metadata.key, null])
    await page.getByText("Выберите запись…").click()
    await page.getByRole("option", { name: /Элемент Э/ }).click()
    await expect.poll(() => filters.at(-1)).toEqual([metadata.key, item])
    await page.getByRole("button", { name: "Очистить", exact: true }).click()
    await expect.poll(() => filters.at(-1)).toEqual([metadata.key, null])
    await page.getByRole("button", { name: "Очистить фильтр объекта" }).click()
    await expect.poll(() => filters.at(-1)).toEqual([null, null])
})

test("parent suggestions use lookup and display an allowed code when the name is hidden", async ({ page }) => {
    await serve(page)
    await page.route("**/api/v1/catalog/counterparties/lookup?*", (route) =>
        json(route, { items: [{ id: groupC, code: "ONLY-CODE", isFolder: true }], hasMore: false }))
    await page.goto("/catalogs/counterparties/new")
    await parentField(page).click()
    await expect(offered(page)).toHaveText(["ONLY-CODE"])
    await offered(page).click()
    await expect(parentField(page)).toContainText("ONLY-CODE")
})

test("the list is filtered by a group, chosen among the groups", async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
    const fixture = await serve(page)
    await page.goto("/catalogs/counterparties")
    await page.getByRole("button", { name: "Добавить фильтр", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Настройка фильтров" })
    await dialog.getByText("Родитель", { exact: true }).dblclick({ delay: 50 })
    await dialog.getByRole("button", { name: "Завершить редактирование" }).click()

    const panel = page.getByRole("tabpanel", { name: "Фильтры" })
    const operator = (label: string) => panel.getByRole("combobox").filter({ hasText: new RegExp(`^${label}$`) })
    await operator("Равно").click()
    await page.getByRole("option", { name: "В группе", exact: true }).click()
    await panel.getByRole("combobox").filter({ hasText: "Выберите группу…" }).click()
    await expect(offered(page)).toHaveText([/Группа А/, /Подгруппа Б/, /Группа В/])
    expect(fixture.lists.at(-1)?.filter).toEqual(foldersOnly)
    await offered(page).filter({ hasText: "Группа В" }).click()
    await page.getByRole("button", { name: "Применить фильтры", exact: true }).click()
    await expect.poll(() => fixture.lists.at(-1)?.filter).toEqual([{ field: "parent_id", fieldType: "reference", operator: "in_hierarchy", value: groupC }])
    await expect(page.getByRole("cell", { name: "Элемент Э", exact: true })).toBeVisible()
    await expect(page.getByRole("cell", { name: "Подгруппа Б", exact: true })).toHaveCount(0)

    // The opposite condition keeps the group, a plain comparison takes any item instead.
    await operator("В группе").click()
    await page.getByRole("option", { name: "Не в группе", exact: true }).click()
    await expect(panel.getByRole("combobox").filter({ hasText: "Группа В" })).toBeVisible()
    await operator("Не в группе").click()
    await page.getByRole("option", { name: "Равно", exact: true }).click()
    await expect(panel.getByRole("combobox").filter({ hasText: "Группа В" })).toHaveCount(0)
})
