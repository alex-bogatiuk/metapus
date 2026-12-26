import { expect, test } from "@playwright/test"
import { api } from "../../lib/api"
import { groupRecentByDay, takeVisitSnapshot } from "../../lib/recent-visits"
import { preferencesSchema } from "../../lib/schemas/preferences"
import { useFavoritesStore } from "../../stores/useFavoritesStore"
import { useRecentStore } from "../../stores/useRecentStore"
import type { FavoriteItem } from "../../types/user-prefs"

test.describe.configure({ mode: "serial" })

const visit = (url: string, at: Date) => ({ url, title: url, visitedAt: at.toISOString() })
const favorite = (url: string, day: number, pinned?: boolean): FavoriteItem => ({
  url, title: url, addedAt: `2026-12-0${day}T00:00:00Z`, ...(pinned && { pinned }),
})
const recent = () => useRecentStore.getState().items.map(({ url, title }) => [url, title])
const order = () => useFavoritesStore.getState().items.map((f) => f.url)
const settle = () => new Promise((resolve) => setImmediate(resolve))

test.beforeEach(() => useRecentStore.setState({ items: [] }))

test("a page is listed once with the filters it was left with", () => {
  const { addRecent } = useRecentStore.getState()
  addRecent({ url: "/catalogs/items?sort=name", title: "Номенклатура" })
  addRecent({ url: "/settings", title: "Настройки" })
  addRecent({ url: "/catalogs/items?sort=-name", title: "Номенклатура" })
  expect(recent()).toEqual([["/catalogs/items?sort=-name", "Номенклатура"], ["/settings", "Настройки"]])
})

test("the home page, unsaved records and pages without a name are not listed", () => {
  const { addRecent } = useRecentStore.getState()
  addRecent({ url: "/", title: "Главное" })
  addRecent({ url: "/catalogs/items/new?copyFrom=1", title: "Номенклатура (копия)" })
  addRecent({ url: "/catalogs/items/1" })
  expect(recent()).toEqual([])
  addRecent({ url: "/catalogs/items/1", title: "Болт" })
  addRecent({ url: "/catalogs/items/1" })
  expect(recent()).toEqual([["/catalogs/items/1", "Болт"]])
})

test("recent pages are grouped by calendar day and keep their places while the list is open", () => {
  const now = new Date(2026, 11, 26, 0, 30)
  const items = [
    visit("/today", new Date(2026, 11, 26, 0, 5)),
    visit("/yesterday", new Date(2026, 11, 25, 23, 55)),
    visit("/earlier", new Date(2026, 11, 24, 23, 59)),
  ]
  const snapshot = takeVisitSnapshot(items, now)
  const shown = (list: typeof items) => groupRecentByDay(list, snapshot).map((g) => [g.label, g.items.map((i) => i.url)])
  expect(shown(items)).toEqual([["Сегодня", ["/today"]], ["Вчера", ["/yesterday"]], ["Ранее", ["/earlier"]]])

  const later = new Date(2026, 11, 26, 0, 40)
  expect(shown([visit("/new-page", later), visit("/earlier?sort=name", later), items[0], items[1]])).toEqual([
    ["Сегодня", ["/new-page", "/today"]], ["Вчера", ["/yesterday"]], ["Ранее", ["/earlier?sort=name"]],
  ])
  expect(groupRecentByDay([], snapshot)).toEqual([])
})

test("pinned pages stand first in the order of pinning, and an unpinned one returns to its place", async () => {
  const original = api.preferences.saveFavorites
  const saved: FavoriteItem[][] = []
  api.preferences.saveFavorites = async (items) => { saved.push(items) }
  try {
    const { load, setPinned, addFavorite } = useFavoritesStore.getState()
    load([favorite("/c", 3), favorite("/b", 2), favorite("/a", 1)])
    setPinned("/a", true)
    setPinned("/c", true)
    expect(order()).toEqual(["/a", "/c", "/b"])
    addFavorite({ url: "/d", title: "/d" })
    expect(order()).toEqual(["/a", "/c", "/d", "/b"])
    setPinned("/c", false)
    expect(order()).toEqual(["/a", "/d", "/c", "/b"])
    await settle()
    expect(saved.at(-1)?.map((f) => [f.url, f.pinned])).toEqual([["/a", true], ["/d", undefined], ["/c", undefined], ["/b", undefined]])
  } finally { api.preferences.saveFavorites = original }
})

test("a change that is not saved is taken back, a newer one is not", async () => {
  const original = api.preferences.saveFavorites
  const requests: { items: FavoriteItem[]; resolve: () => void; reject: (e: Error) => void }[] = []
  api.preferences.saveFavorites = (items) => new Promise<void>((resolve, reject) => { requests.push({ items, resolve, reject }) })
  try {
    const { load, setPinned } = useFavoritesStore.getState()
    load([favorite("/b", 2), favorite("/a", 1)])
    setPinned("/a", true)
    await settle()
    requests[0].reject(new Error("offline"))
    await settle()
    expect(order()).toEqual(["/b", "/a"])

    setPinned("/a", true)
    await settle()
    setPinned("/b", true)
    await settle()
    expect(requests).toHaveLength(2)
    requests[1].reject(new Error("offline"))
    await settle()
    expect(order()).toEqual(["/a", "/b"])
    expect(requests[2].items.map((f) => f.pinned)).toEqual([true, true])
    requests[2].resolve()
    await settle()
    expect(order()).toEqual(["/a", "/b"])
  } finally { api.preferences.saveFavorites = original }
})

test("pinning survives the check of the server's answer", () => {
  const prefs = preferencesSchema.parse({
    userId: "10000000-0000-4000-8000-000000000001", interface: {}, listFilters: {}, listColumns: {}, dashboardLayout: null,
    favorites: [favorite("/a", 1, true)], updatedAt: "2026-12-26T00:00:00Z",
  })
  expect(prefs.favorites[0].pinned).toBe(true)
})
