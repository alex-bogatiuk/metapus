import { test, expect } from "@playwright/test"
import {
  MAX_LIST_WINDOW_PAGES,
  appendWindowPage,
  createEmptyWindow,
  createWindowFromPage,
  prependWindowPage,
  replaceWindowItems,
} from "../../lib/list-window"

interface Row {
  id: string
  label: string
}

function makePage(pageIndex: number, size = 100): {
  items: Row[]
  prevCursor: string
  nextCursor: string
} {
  const start = pageIndex * size
  const items = Array.from({ length: size }, (_, i) => ({
    id: `row-${start + i + 1}`,
    label: `Row ${start + i + 1}`,
  }))
  return {
    items,
    prevCursor: `prev:${pageIndex}`,
    nextCursor: `next:${pageIndex}`,
  }
}

test("initial empty and single-page window preserve boundary cursors and deduplicate IDs", () => {
  const empty = createEmptyWindow<Row>()
  expect(empty.pages).toEqual([])
  expect(empty.items).toEqual([])
  expect(empty.idSet.size).toBe(0)
  expect(empty.hasPrev).toBe(false)
  expect(empty.hasMore).toBe(false)

  const win = createWindowFromPage<Row>({
    items: [
      { id: "a", label: "A1" },
      { id: "b", label: "B" },
      { id: "a", label: "A2" },
    ],
    prevCursor: "p0",
    nextCursor: "n0",
    hasPrev: true,
    hasMore: true,
  })
  expect(win.pages).toHaveLength(1)
  expect(win.items.map((r) => r.id)).toEqual(["a", "b"])
  expect(win.idSet.size).toBe(2)
  expect(win.prevCursor).toBe("p0")
  expect(win.nextCursor).toBe("n0")
  expect(win.hasPrev).toBe(true)
  expect(win.hasMore).toBe(true)
})

test("append evicts oldest front page beyond maxPages and keeps backward re-read cursor", () => {
  let win = createWindowFromPage({ ...makePage(0), hasPrev: false, hasMore: true })
  for (let p = 1; p < MAX_LIST_WINDOW_PAGES; p++) {
    win = appendWindowPage(win, { ...makePage(p), hasMore: true })
  }
  expect(win.pages).toHaveLength(MAX_LIST_WINDOW_PAGES)
  expect(win.items).toHaveLength(500)
  expect(win.idSet.size).toBe(500)
  expect(win.hasPrev).toBe(false)

  // Page 5 evicts page 0 and exposes page 1's prevCursor so page 0 can be re-read.
  win = appendWindowPage(win, { ...makePage(5), hasMore: true })
  expect(win.pages).toHaveLength(MAX_LIST_WINDOW_PAGES)
  expect(win.items).toHaveLength(500)
  expect(win.idSet.size).toBe(500)
  expect(win.items[0].id).toBe("row-101")
  expect(win.items[win.items.length - 1].id).toBe("row-600")
  expect(win.idSet.has("row-1")).toBe(false)
  expect(win.idSet.has("row-101")).toBe(true)
  expect(win.idSet.has("row-600")).toBe(true)
  expect(win.hasPrev).toBe(true)
  expect(win.prevCursor).toBe("prev:1")
  expect(win.nextCursor).toBe("next:5")
})

test("prepend re-reads evicted page, evicts farthest tail page, and restores forward cursor", () => {
  let win = createWindowFromPage({ ...makePage(0), hasPrev: false, hasMore: true })
  for (let p = 1; p <= 6; p++) {
    win = appendWindowPage(win, { ...makePage(p), hasMore: p < 6 })
  }
  // Window now holds pages 2..6 (rows 201..700), hasMore=false, hasPrev=true
  expect(win.items[0].id).toBe("row-201")
  expect(win.items[win.items.length - 1].id).toBe("row-700")
  expect(win.hasMore).toBe(false)
  expect(win.hasPrev).toBe(true)
  expect(win.prevCursor).toBe("prev:2")

  // Scroll back up to re-read page 1 -> evicts page 6, sets hasMore=true & nextCursor="next:5"
  win = prependWindowPage(win, { ...makePage(1), hasPrev: true })
  expect(win.pages).toHaveLength(MAX_LIST_WINDOW_PAGES)
  expect(win.items).toHaveLength(500)
  expect(win.idSet.size).toBe(500)
  expect(win.items[0].id).toBe("row-101")
  expect(win.items[win.items.length - 1].id).toBe("row-600")
  expect(win.idSet.has("row-700")).toBe(false)
  expect(win.idSet.has("row-101")).toBe(true)
  expect(win.hasPrev).toBe(true)
  expect(win.prevCursor).toBe("prev:1")
  expect(win.hasMore).toBe(true)
  expect(win.nextCursor).toBe("next:5")

  // Scroll back up to page 0 -> evicts page 5, reaches start (hasPrev=false)
  win = prependWindowPage(win, { ...makePage(0), hasPrev: false })
  expect(win.items[0].id).toBe("row-1")
  expect(win.items[win.items.length - 1].id).toBe("row-500")
  expect(win.hasPrev).toBe(false)
  expect(win.hasMore).toBe(true)
  expect(win.nextCursor).toBe("next:4")
})

test("empty CEL pages advance boundary cursors without consuming window slots or evicting", () => {
  let win = createWindowFromPage({ ...makePage(0, 10), hasPrev: false, hasMore: true })
  win = appendWindowPage(win, { items: [], prevCursor: "empty-prev", nextCursor: "empty-next", hasMore: true })
  expect(win.pages).toHaveLength(1)
  expect(win.items).toHaveLength(10)
  expect(win.nextCursor).toBe("empty-next")
  expect(win.hasMore).toBe(true)

  win = prependWindowPage(win, { items: [], prevCursor: "empty-back", nextCursor: "ignored", hasPrev: false })
  expect(win.pages).toHaveLength(1)
  expect(win.prevCursor).toBe("empty-back")
  expect(win.hasPrev).toBe(false)
})

test("eviction is skipped when the boundary page lacks a reverse cursor", () => {
  let win = createWindowFromPage({ items: makePage(0, 10).items, nextCursor: "c0", hasMore: true })
  for (let p = 1; p <= 6; p++) {
    win = appendWindowPage(win, { items: makePage(p, 10).items, nextCursor: `c${p}`, hasMore: true })
  }
  expect(win.pages).toHaveLength(7)
  expect(win.items).toHaveLength(70)
  expect(win.hasPrev).toBe(false)
})

test("replaceWindowItems updates matching rows in place and ignores off-window IDs", () => {
  let win = createWindowFromPage({ ...makePage(0, 5), hasPrev: false, hasMore: true })
  win = appendWindowPage(win, { ...makePage(1, 5), hasMore: false })

  const unchanged = replaceWindowItems(win, [{ id: "row-999", label: "Off-window" }])
  expect(unchanged).toBe(win)

  const updated = replaceWindowItems(win, [
    { id: "row-2", label: "Updated 2" },
    { id: "row-8", label: "Updated 8" },
    { id: "row-999", label: "Off-window" },
  ])
  expect(updated.items.find((r) => r.id === "row-2")?.label).toBe("Updated 2")
  expect(updated.items.find((r) => r.id === "row-8")?.label).toBe("Updated 8")
  expect(updated.pages[0].items[1].label).toBe("Updated 2")
  expect(updated.pages[1].items[2].label).toBe("Updated 8")
})
