import { expect, test } from "@playwright/test"
import type { EntityMetadata } from "@/lib/schemas/metadata"
import type { ProcessingMetadataResponse, ProcessingSummary } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// The shell clips what does not fit, so every page has to scroll its own content.
const numbers = Array.from({ length: 30 }, (_, index) => String(index + 1).padStart(2, "0"))
const processings: ProcessingSummary[] = numbers.map(number => ({
    key: `probe_${number}`, label: `Обработка ${number}`, subsystem: "Склад", url: `/processings/probe_${number}`,
    permission: "processing:probe:run", description: "",
}))
const processing: ProcessingMetadataResponse = {
    ...processings[0], type: "processing",
    fields: numbers.map(number => ({ name: `field${number}`, label: `Поле ${number}`, type: "string" })),
    tableParts: [],
    commands: [{ key: "check", label: "Проверить", mode: "sync", permission: "", preview: false, sensitive: false }],
}
const registers: EntityMetadata[] = numbers.map(number => ({
    key: `register_${number}`, name: `Register${number}`, type: "register",
    presentation: { singular: `Регистр ${number}`, plural: `Регистр ${number}` }, fields: [],
}))

test.use({ viewport: { width: 1280, height: 400 } })

test.beforeEach(async ({ page }) => {
    const user = { ...erpUser, isAdmin: true }
    await installSession(page, user)
    await page.route("**/api/v1/**", route => {
        const { pathname } = new URL(route.request().url())
        const path = pathname.slice("/api/v1".length)
        if (path === "/auth/me/permissions") return json(route, { items: [processings[0].permission] })
        if (path === "/meta/entities") return json(route, registers)
        if (path === "/processings") return json(route, processings)
        if (path === processing.url) return json(route, processing)
        if (path === `${processing.url}/jobs`) return json(route, [])
        return json(route, commonAPIResponse(pathname, user) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
    })
})

for (const { title, url, heading, last } of [
    { title: "Список обработок", url: "/processings", heading: "Обработки", last: "Обработка 30" },
    { title: "Страница обработки", url: processing.url, heading: processing.label, last: "Поле 30" },
    { title: "Список регистров", url: "/registers", heading: "Регистры", last: "Регистр 30" },
]) {
    test(`${title} прокручивается колесом до конца`, async ({ page }) => {
        await page.goto(url)
        const content = page.locator("#main-content")
        const end = content.getByText(last, { exact: true })
        await expect(end).toBeAttached()
        await expect(end).not.toBeInViewport()
        await expect(content.getByRole("heading", { name: heading, level: 1 })).toBeAttached()
        await content.hover()
        await page.mouse.wheel(0, 10_000)
        await expect(end).toBeInViewport({ ratio: 1 })
    })
}
