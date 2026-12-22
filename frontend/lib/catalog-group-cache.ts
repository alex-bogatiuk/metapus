import { onScopeReset } from "./auth-scope"
import type { GroupFolder } from "./group-tree"

export type GroupPage = { folders: GroupFolder[]; after?: string }

const entries = new Map<string, { page: GroupPage; expires: number }>()
const subscribers = new Set<() => void>()
let generation = 0

export function groupGeneration() { return generation }

export function subscribeGroups(callback: () => void) {
    subscribers.add(callback)
    return () => { subscribers.delete(callback) }
}

// A mutation can move a folder across multiple owner and filter scopes.
export function invalidateCatalogGroups() {
    generation++
    entries.clear()
    subscribers.forEach((notify) => notify())
}
onScopeReset(invalidateCatalogGroups)

export function cachedGroups(key: string) {
    const entry = entries.get(key)
    if (entry && entry.expires > Date.now()) return entry.page
    entries.delete(key)
}

export function cacheGroups(key: string, version: number, page: GroupPage) {
    if (generation !== version) return
    entries.delete(key)
    if (entries.size >= 16) entries.delete(entries.keys().next().value!)
    entries.set(key, { page, expires: Date.now() + 60_000 })
}
