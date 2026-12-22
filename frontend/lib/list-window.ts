/**
 * Bounded page window for cursor-paginated lists.
 *
 * Keeps at most `maxPages` contiguous pages in tab state, preserving the
 * boundary cursors of each page so an evicted front or tail page can be
 * re-fetched in the opposite direction without rebuilding an ID set over the
 * entire scroll history.
 */

export const MAX_LIST_WINDOW_PAGES = 5

export interface ListPage<T extends { id: string }> {
  items: T[]
  prevCursor?: string
  nextCursor?: string
}

export interface ListPageWindow<T extends { id: string }> {
  pages: ListPage<T>[]
  /** Flattened items of all pages currently in the window. */
  items: T[]
  /** IDs currently present in the window (bounded by window size). */
  idSet: ReadonlySet<string>
  hasPrev: boolean
  hasMore: boolean
  prevCursor?: string
  nextCursor?: string
}

export interface InitialPageInput<T extends { id: string }> {
  items: T[]
  prevCursor?: string
  nextCursor?: string
  hasPrev?: boolean
  hasMore?: boolean
}

export interface ForwardPageInput<T extends { id: string }> {
  items: T[]
  prevCursor?: string
  nextCursor?: string
  hasMore?: boolean
}

export interface BackwardPageInput<T extends { id: string }> {
  items: T[]
  prevCursor?: string
  nextCursor?: string
  hasPrev?: boolean
}

function flattenPages<T extends { id: string }>(pages: readonly ListPage<T>[]): T[] {
  let total = 0
  for (const page of pages) total += page.items.length
  const out = new Array<T>(total)
  let offset = 0
  for (const page of pages) {
    for (let i = 0; i < page.items.length; i++) {
      out[offset++] = page.items[i]
    }
  }
  return out
}

export function createEmptyWindow<T extends { id: string }>(): ListPageWindow<T> {
  return {
    pages: [],
    items: [],
    idSet: new Set<string>(),
    hasPrev: false,
    hasMore: false,
  }
}

export function createWindowFromPage<T extends { id: string }>(
  input: InitialPageInput<T>,
): ListPageWindow<T> {
  const idSet = new Set<string>()
  const unique: T[] = []
  for (const item of input.items) {
    if (idSet.has(item.id)) continue
    idSet.add(item.id)
    unique.push(item)
  }
  const pages: ListPage<T>[] =
    unique.length > 0
      ? [{ items: unique, prevCursor: input.prevCursor, nextCursor: input.nextCursor }]
      : []
  return {
    pages,
    items: unique,
    idSet,
    hasPrev: Boolean(input.hasPrev),
    hasMore: Boolean(input.hasMore),
    prevCursor: input.prevCursor,
    nextCursor: input.nextCursor,
  }
}

export function appendWindowPage<T extends { id: string }>(
  win: ListPageWindow<T>,
  input: ForwardPageInput<T>,
  maxPages = MAX_LIST_WINDOW_PAGES,
): ListPageWindow<T> {
  const incoming: T[] = []
  const seenIncoming = new Set<string>()
  for (const item of input.items) {
    if (win.idSet.has(item.id) || seenIncoming.has(item.id)) continue
    seenIncoming.add(item.id)
    incoming.push(item)
  }

  // Empty page (for example, every candidate filtered out by CEL): advance
  // boundary cursors without consuming a window slot or evicting live rows.
  if (incoming.length === 0) {
    return {
      ...win,
      hasMore: Boolean(input.hasMore),
      nextCursor: input.nextCursor,
    }
  }

  const nextIdSet = new Set(win.idSet)
  for (const item of incoming) nextIdSet.add(item.id)

  const appended: ListPage<T> = {
    items: incoming,
    prevCursor: input.prevCursor,
    nextCursor: input.nextCursor,
  }
  const pages = [...win.pages, appended]

  let hasPrev = win.hasPrev
  let prevCursor = win.prevCursor

  // Evict the oldest front page only when the next page has a prevCursor so
  // scrolling back up can re-read the evicted page cleanly.
  while (pages.length > maxPages && pages.length > 1 && pages[1].prevCursor) {
    const evicted = pages.shift()!
    for (const item of evicted.items) nextIdSet.delete(item.id)
    hasPrev = true
    prevCursor = pages[0].prevCursor
  }

  if (!prevCursor && pages.length > 0) {
    prevCursor = pages[0].prevCursor
  }

  return {
    pages,
    items: flattenPages(pages),
    idSet: nextIdSet,
    hasPrev,
    hasMore: Boolean(input.hasMore),
    prevCursor,
    nextCursor: input.nextCursor,
  }
}

export function prependWindowPage<T extends { id: string }>(
  win: ListPageWindow<T>,
  input: BackwardPageInput<T>,
  maxPages = MAX_LIST_WINDOW_PAGES,
): ListPageWindow<T> {
  const incoming: T[] = []
  const seenIncoming = new Set<string>()
  for (const item of input.items) {
    if (win.idSet.has(item.id) || seenIncoming.has(item.id)) continue
    seenIncoming.add(item.id)
    incoming.push(item)
  }

  // Empty backward page (CEL-filtered): advance prev cursor without eviction.
  if (incoming.length === 0) {
    return {
      ...win,
      hasPrev: Boolean(input.hasPrev),
      prevCursor: input.prevCursor,
    }
  }

  const nextIdSet = new Set(win.idSet)
  for (const item of incoming) nextIdSet.add(item.id)

  const prepended: ListPage<T> = {
    items: incoming,
    prevCursor: input.prevCursor,
    nextCursor: input.nextCursor,
  }
  const pages = [prepended, ...win.pages]

  let hasMore = win.hasMore
  let nextCursor = win.nextCursor

  // Evict the farthest tail page only when the new last page has a nextCursor
  // so scrolling back down can re-read it cleanly.
  while (pages.length > maxPages && pages.length > 1 && pages[pages.length - 2].nextCursor) {
    const evicted = pages.pop()!
    for (const item of evicted.items) nextIdSet.delete(item.id)
    hasMore = true
    nextCursor = pages[pages.length - 1].nextCursor
  }

  if (!nextCursor && pages.length > 0) {
    nextCursor = pages[pages.length - 1].nextCursor
  }

  return {
    pages,
    items: flattenPages(pages),
    idSet: nextIdSet,
    hasPrev: Boolean(input.hasPrev),
    hasMore,
    prevCursor: input.prevCursor,
    nextCursor,
  }
}

export function replaceWindowItems<T extends { id: string }>(
  win: ListPageWindow<T>,
  updated: readonly T[],
): ListPageWindow<T> {
  if (updated.length === 0 || win.pages.length === 0) return win
  const byId = new Map<string, T>()
  for (const item of updated) {
    if (win.idSet.has(item.id)) byId.set(item.id, item)
  }
  if (byId.size === 0) return win

  const pages = win.pages.map((page) => {
    let changed = false
    const nextItems = page.items.map((item) => {
      const replacement = byId.get(item.id)
      if (!replacement) return item
      changed = true
      return replacement
    })
    return changed ? { ...page, items: nextItems } : page
  })

  return {
    ...win,
    pages,
    items: flattenPages(pages),
  }
}
