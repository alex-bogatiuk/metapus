import { expect, test, type Page, type Route } from "@playwright/test"
import type { EntityMetadataResponse, EntitySummaryResponse, OptionResponse } from "@/types/generated/http-contracts"
import type { AdvancedFilterItem } from "@/types/common"
import { commonAPIResponse, erpUser, ids, installSession, json, press } from "./helpers"
import { makeRoute, modelRoute } from "./fixtures/subordinate-contracts"
import ownerFilter from "./fixtures/subordinate-owner-filter.json"

const makeKey = "subordinate_test_make"
const modelKey = "subordinate_test_model"
const makePath = `/catalogs/${makeRoute}`
const modelPath = `/catalogs/${modelRoute}`
const makeAPI = `/catalog/${makeRoute}`
const modelAPI = `/catalog/${modelRoute}`
const groupTitle = "Модели"
const named = (id: string, code: string, name: string) => ({ id, code, name, version: 1, deletionMark: false })
const a = named(ids.token, "A", "Марка А")
const b = named(ids.merchant, "B", "Марка Б")
const modelA = { ...named(ids.outflow, "M1", "Модель А"), ownerId: a.id, owner: a }
const modelB = { ...named(ids.adjustment, "M1", "Модель Б"), ownerId: b.id, owner: b }
const option: OptionResponse = { key: "subordinate_test", label: "Модели", layer: "base", enabled: true, enabledByDefault: true, dependsOn: [] }

type CatalogMeta = EntityMetadataResponse & Pick<EntitySummaryResponse, "readPermission">
const makeMeta: CatalogMeta = {
    key: makeKey, name: "SubordinateTestMake", type: "catalog", routePrefix: makeRoute,
    presentation: { singular: "Марка", plural: "Марки" }, readPermission: `catalog:${makeKey}:read`,
    fields: [{ name: "code", label: "Код", type: "string" }, { name: "name", label: "Наименование", type: "string", required: true }],
}
const modelMeta: CatalogMeta = {
    key: modelKey, name: "SubordinateTestModel", type: "catalog", routePrefix: modelRoute, owner: makeKey,
    presentation: { singular: "Модель", plural: groupTitle }, readPermission: `catalog:${modelKey}:read`,
    fields: [...makeMeta.fields, { name: "ownerId", label: "Марка", type: "reference", referenceType: makeKey, required: true }],
}

// «Марка → Завод → Страна → Наименование»: the references behind the first one load by path.
const plantField = { key: "plantId", label: "Завод", fieldType: "reference", refEndpoint: makeAPI, refEntityName: "Plant", hasRefFields: true }
const nestedFields: Record<string, object[]> = {
    "ownerId.plantId": [
        { key: "city", label: "Город", fieldType: "string" },
        { key: "countryId", label: "Страна", fieldType: "reference", refEndpoint: makeAPI, refEntityName: "Country", hasRefFields: true },
    ],
    "ownerId.plantId.countryId": [{ key: "title", label: "Название страны", fieldType: "string" }],
}

type Setup = {
    option?: "free" | "enabled" | "disabled" | "pending" | "error"
    read?: boolean
    create?: boolean
    filter?: boolean
    saved?: Record<string, object>
    nested?: { fail: boolean }
}

async function setup(page: Page, flags: Setup = {}) {
    await installSession(page)
    await page.addInitScript(() => localStorage.setItem("metapus-filter-sidebar-collapsed", "false"))
    const releaseOption = Promise.withResolvers<void>()
    const queries: AdvancedFilterItem[][] = []
    const opened: string[] = []
    const writes: { name: string; ownerId: string; code?: string }[] = []
    const entities = [makeMeta, { ...modelMeta, option: flags.option && flags.option !== "free" ? option.key : undefined }]
    const models = [modelA, modelB]
    const list = (items: object[]) => ({ items, hasMore: false, hasPrev: false, totalCount: items.length })
    const permissions = [`catalog:${makeKey}:read`, `catalog:${makeKey}:create`]
    if (flags.read !== false) permissions.push(`catalog:${modelKey}:read`)
    if (flags.create !== false) permissions.push(`catalog:${modelKey}:create`)
    await page.route("**/api/v1/**", async (route: Route) => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
        const path = pathname.slice("/api/v1".length)
        if (path === "/auth/me/permissions") return json(route, { items: permissions })
        if (path === "/options") {
            if (flags.option === "pending") await releaseOption.promise
            if (flags.option === "error") return json(route, { code: "INTERNAL_ERROR", message: "Недоступно" }, 500)
            return json(route, [{ ...option, enabled: flags.option !== "disabled" }])
        }
        if (path === "/meta/entities") return json(route, entities.map(({ fields: _fields, ...summary }) => summary))
        if (path.startsWith("/meta/")) {
            const name = decodeURIComponent(path.split("/")[2])
            const entity = entities.find((entry) => entry.key === name || entry.name === name)
            const behind = searchParams.get("path")
            if (behind) {
                opened.push(behind)
                if (flags.nested?.fail) return json(route, { code: "INTERNAL_ERROR", message: "Недоступно" }, 500)
                return json(route, nestedFields[behind] ?? [])
            }
            if (entity && path.endsWith("/filters")) return json(route, entity.owner && flags.filter !== false
                ? [{ ...ownerFilter, refEndpoint: makeAPI, refFields: [...ownerFilter.refFields, ...(flags.nested ? [plantField] : [])] }] : [])
            if (entity) {
                const { readPermission: _readPermission, ...body } = entity
                return json(route, body)
            }
        }
        if (path === makeAPI) return json(route, list([a, b]))
        if (path === `${makeAPI}/${a.id}`) return json(route, a)
        if (path === `${makeAPI}/${b.id}`) return json(route, b)
        if (path === modelAPI && request.method() === "POST") {
            const draft: typeof writes[number] = request.postDataJSON()
            writes.push(draft)
            const item = { ...draft, ...named(ids.wallet, draft.code ?? "NEW", draft.name), ownerId: draft.ownerId, owner: draft.ownerId === a.id ? a : b }
            models.push(item)
            return json(route, item, 201)
        }
        if (path === modelAPI) {
            const filters: AdvancedFilterItem[] = JSON.parse(searchParams.get("filter") ?? "[]")
            queries.push(filters)
            const owner = filters.find((filter) => filter.field === "ownerId" && filter.operator === "eq")?.value
            return json(route, list(owner ? models.filter((item) => item.ownerId === owner) : models))
        }
        if (path.startsWith(`${modelAPI}/`)) {
            const item = models.find(({ id }) => path === `${modelAPI}/${id}`)
            if (item) return json(route, item)
        }
        if (path.startsWith("/me/list-views/")) return json(route, [])
        if (path === "/me/preferences" && flags.saved) return json(route, {
            ...commonAPIResponse(pathname, erpUser) as object, listFilters: { [modelKey]: flags.saved },
        })
        return json(route, commonAPIResponse(pathname, erpUser) ?? list([]))
    })
    return { queries, opened, writes, releaseOption: releaseOption.resolve }
}

const section = (page: Page) => page.getByRole("region", { name: groupTitle, exact: true })
const nameField = (page: Page) => page.locator('[data-field="name"] input')
const ownerField = (page: Page) => page.locator('[data-field="ownerId"]').getByRole("combobox")
const tab = (page: Page, path: string) => page.locator(`[data-tab-id="${path}"]`)

for (const state of [
    { title: "without read", flags: { read: false } },
    { title: "hidden owner filter", flags: { filter: false } },
    { title: "disabled option", flags: { option: "disabled" } },
    { title: "failed option", flags: { option: "error" } },
] satisfies { title: string; flags: Setup }[]) {
    test(`owner card hides the list ${state.title}`, async ({ page }) => {
        const fixture = await setup(page, state.flags)
        const options = page.waitForResponse((response) => response.url().endsWith("/api/v1/options"))
        const filters = state.flags.filter === false
            ? page.waitForResponse((response) => response.url().endsWith(`/meta/${modelKey}/filters`)) : null
        await page.goto(`${makePath}/${a.id}`)
        await expect(nameField(page)).toHaveValue(a.name)
        await options
        await filters
        await expect(section(page)).toHaveCount(0)
        expect(fixture.queries).toHaveLength(0)
    })
}

test("owner card waits for the option and lists only its children with read permission", async ({ page }) => {
    const fixture = await setup(page, { option: "pending", create: false })
    const request = page.waitForRequest((req) => req.url().endsWith("/api/v1/options"))
    await page.goto(`${makePath}/${a.id}`)
    await expect(nameField(page)).toHaveValue(a.name)
    await request
    await expect(section(page)).toHaveCount(0)
    expect(fixture.queries).toHaveLength(0)
    fixture.releaseOption()
    await expect(section(page).getByRole("link", { name: modelA.name })).toBeVisible()
    await expect(section(page).getByRole("link", { name: modelB.name })).toHaveCount(0)
    await expect(section(page).getByRole("link", { name: "Создать" })).toHaveCount(0)
    expect(fixture.queries).toContainEqual([{ field: "ownerId", operator: "eq", value: a.id }])
})

test("new owner card shows a hint without loading children", async ({ page }) => {
    const fixture = await setup(page)
    await page.goto(`${makePath}/new`)
    await expect(page.getByText("Сначала запишите «Марка»")).toBeVisible()
    await expect(section(page)).toHaveCount(0)
    expect(fixture.queries).toHaveLength(0)
})

test("creating from two owner cards keeps separate drafts and submits the selected owner", async ({ page }) => {
    const fixture = await setup(page, { option: "enabled" })
    await page.goto(makePath)
    const open = async (item: typeof a) => {
        await page.getByRole("cell", { name: item.name, exact: true }).dblclick({ delay: 50 })
        await expect(nameField(page)).toHaveValue(item.name)
        await section(page).getByRole("link", { name: "Создать" }).click()
        await expect(page).toHaveURL(new RegExp(`/new\\?ownerId=${item.id}$`))
        await expect(ownerField(page)).toContainText(item.name)
        await expect(nameField(page)).toHaveValue("")
    }
    await open(a)
    await nameField(page).fill("Черновик марки А")
    const draftA = `${modelPath}/new?ownerId=${a.id}`
    await expect(tab(page, draftA)).toHaveAttribute("data-dirty", "true")
    await tab(page, makePath).click()
    await open(b)
    await nameField(page).fill("Новая модель Б")
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => fixture.writes).toEqual([{ name: "Новая модель Б", ownerId: b.id }])
    await expect(page).toHaveURL(new RegExp(`${modelPath}/${ids.wallet}$`))
    await tab(page, draftA).click()
    await expect(nameField(page)).toHaveValue("Черновик марки А")
    await expect(ownerField(page)).toContainText(a.name)
})

test("the picker takes a record only when both clicks land on it", async ({ page }) => {
    await setup(page)
    await page.goto(`${modelPath}/new`)
    await ownerField(page).click()
    await page.getByText("Показать все…").click()
    const dialog = page.getByRole("dialog")
    const record = (item: typeof a) => dialog.locator(`tr[data-row-id="${item.id}"]`)
    const current = /(^| )ring-1( |$)/

    await press(page, record(a), 1)
    await expect(record(a)).toHaveClass(current)
    await press(page, record(b), 2)
    await expect(record(b)).toHaveClass(current)
    await expect(page.locator('[data-field="ownerId"]')).not.toContainText(b.name)

    // The first click only activated the window, so the page has the second one alone.
    await page.evaluate(() => window.dispatchEvent(new Event("blur")))
    await press(page, record(b), 2)
    await expect(dialog).toHaveAttribute("data-state", "open")

    await record(b).dblclick({ delay: 50 })
    await expect(dialog).toBeHidden()
    await expect(ownerField(page)).toContainText(b.name)
})

test("the filter settings move a field only when both clicks land on it", async ({ page }) => {
    await setup(page)
    await page.goto(modelPath)
    await page.getByRole("button", { name: "Добавить фильтр", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Настройка фильтров" })
    const elsewhere = dialog.getByRole("heading", { name: "Настройка фильтров" })
    const none = dialog.getByText("Нет выбранных фильтров")
    const field = dialog.getByRole("button").filter({ hasText: /Марка$/ })
    await press(page, elsewhere, 1)
    await press(page, field, 2)
    await expect(none).toBeVisible()
    await field.dblclick({ delay: 50 })
    await expect(none).toHaveCount(0)
    await press(page, elsewhere, 1)
    await press(page, field.last(), 2)
    await expect(none).toHaveCount(0)
    await field.last().dblclick({ delay: 50 })
    await expect(none).toBeVisible()
})

test("the list is filtered by a field of the referenced object", async ({ page }) => {
    const fixture = await setup(page)
    await page.goto(modelPath)
    await page.getByRole("button", { name: "Добавить фильтр", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Настройка фильтров" })
    const field = dialog.getByText("Марка", { exact: true })
    const plate = dialog.getByText("Госномер", { exact: true })
    const search = dialog.getByRole("textbox")
    await search.fill("марка")
    await expect(field).toBeVisible()
    await expect(plate).toHaveCount(0)
    await search.fill("госномер")
    await expect(field).toBeVisible()
    await expect(plate).toBeVisible()
    await search.fill("")
    await expect(plate).toHaveCount(0)

    await dialog.getByTitle("Добавить все", { exact: true }).click()
    await expect(dialog.getByText("Марка → Госномер")).toHaveCount(0)
    await dialog.getByTitle("Убрать все", { exact: true }).click()

    await search.fill("госномер")
    await plate.dblclick({ delay: 50 })
    await expect(dialog.getByText("Марка → Госномер", { exact: true })).toBeVisible()
    await dialog.getByRole("button", { name: "Завершить редактирование" }).click()
    const panel = page.getByRole("tabpanel", { name: "Фильтры" })
    await expect(panel.getByText("Марка → Госномер", { exact: true })).toBeVisible()
    await panel.getByRole("textbox").fill("А001")
    await page.getByRole("button", { name: "Применить фильтры", exact: true }).click()
    await expect.poll(() => fixture.queries.at(-1)).toMatchObject([{ fieldType: "string", value: "А001" }])
    expect(String(fixture.queries.at(-1)?.[0]?.field)).toMatch(/^owner_?id\.plate$/i)
})

test("the list is filtered through three references, each opened on demand", async ({ page }) => {
    const nested = { fail: true }
    const fixture = await setup(page, { nested })
    await page.goto(modelPath)
    await page.getByRole("button", { name: "Добавить фильтр", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Настройка фильтров" })
    const expand = (label: string) => dialog.getByText(label, { exact: true }).locator("xpath=../..").getByTitle("Развернуть", { exact: true }).click()
    await expand("Марка")
    expect(fixture.opened).toEqual([])
    await expand("Завод")
    await expect(page.getByText("Не удалось загрузить реквизиты поля «Завод». Раскройте его ещё раз.")).toBeVisible()
    nested.fail = false
    await expand("Завод")
    await expect(dialog.getByText("Город", { exact: true })).toBeVisible()

    // What the search finds can be expanded further; what is not loaded is not searched.
    const search = dialog.getByRole("textbox")
    await search.fill("название страны")
    await expect(dialog.getByText("Реквизиты нераскрытых ссылок в поиске не участвуют")).toBeVisible()
    await search.fill("страна")
    await expand("Страна")
    await dialog.getByText("Название страны", { exact: true }).dblclick({ delay: 50 })
    const label = "Марка → Завод → Страна → Название страны"
    await expect(dialog.getByText(label, { exact: true })).toBeVisible()
    expect(fixture.opened).toEqual(["ownerId.plantId", "ownerId.plantId", "ownerId.plantId.countryId"])

    await dialog.getByRole("button", { name: "Завершить редактирование" }).click()
    const panel = page.getByRole("tabpanel", { name: "Фильтры" })
    await expect(panel.getByText(label, { exact: true })).toBeVisible()
    await panel.getByPlaceholder("Название страны", { exact: true }).fill("Япон")
    await page.getByRole("button", { name: "Применить фильтры", exact: true }).click()
    await expect.poll(() => fixture.queries.at(-1)).toEqual([{ field: "owner_id.plant_id.country_id.title", fieldType: "string", operator: "contains", value: "Япон" }])
})

test("a saved filter behind nested references opens them before the first request", async ({ page }) => {
    const fixture = await setup(page, { nested: { fail: false }, saved: { "ownerId.plantId.countryId.title": { operator: "contains", value: "Япон" } } })
    await page.goto(modelPath)
    await expect(page.getByRole("tabpanel", { name: "Фильтры" }).getByText("Марка → Завод → Страна → Название страны", { exact: true })).toBeVisible()
    await expect.poll(() => fixture.queries).not.toHaveLength(0)
    expect(new Set(fixture.queries.map((query) => query.map((item) => item.field).join()))).toEqual(new Set(["owner_id.plant_id.country_id.title"]))
    expect(fixture.opened.toSorted()).toEqual(["ownerId.plantId", "ownerId.plantId.countryId"])
})

test("copy preserves the owner in the POST body", async ({ page }) => {
    const fixture = await setup(page)
    await page.goto(`${modelPath}/new?copyFrom=${modelA.id}`)
    await expect(nameField(page)).toHaveValue(modelA.name)
    await expect(ownerField(page)).toContainText(a.name)
    await nameField(page).fill("Копия модели")
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => fixture.writes).toEqual([{ name: "Копия модели", ownerId: a.id }])
})

test("standalone list displays the owner column and applies and clears the owner filter", async ({ page }) => {
    const fixture = await setup(page)
    await page.goto(modelPath)
    await expect(page.getByRole("columnheader", { name: "Марка", exact: true })).toBeVisible()
    await expect(page.getByRole("row").filter({ hasText: modelA.name })).toContainText(a.name)
    await expect(page.getByRole("row").filter({ hasText: modelB.name })).toContainText(b.name)
    await page.getByRole("button", { name: "Добавить фильтр", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Настройка фильтров" })
    await dialog.getByText("Марка", { exact: true }).dblclick({ delay: 50 })
    await dialog.getByRole("button", { name: "Завершить редактирование" }).click()
    await page.getByRole("tabpanel", { name: "Фильтры" }).getByRole("combobox").filter({ hasText: /^Марка$/ }).click()
    await page.getByRole("option", { name: /Марка А/ }).click()
    await page.getByRole("button", { name: "Применить фильтры", exact: true }).click()
    await expect.poll(() => fixture.queries.at(-1)).toEqual([{ field: "ownerId", fieldType: "reference", operator: "eq", value: a.id }])
    await expect(page.getByRole("cell", { name: modelB.name, exact: true })).toHaveCount(0)
    await expect(page.getByRole("cell", { name: modelA.name, exact: true })).toBeVisible()
    await page.getByTitle("Убрать фильтр", { exact: true }).click()
    await expect.poll(() => fixture.queries.at(-1)).toEqual([])
    await expect(page.getByRole("cell", { name: modelA.name, exact: true })).toBeVisible()
    await expect(page.getByRole("cell", { name: modelB.name, exact: true })).toBeVisible()
})
