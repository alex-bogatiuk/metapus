import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { resolveEntityFromEndpoint } from "@/lib/reference-utils"
import { REFERENCE_REQUEST_PARAM, tabIdForLocation } from "@/lib/tab-utils"
import { createTabStateKey, useTabStateStore } from "@/stores/useTabStateStore"
import { useTabsStore } from "@/stores/useTabsStore"

/**
 * Creating a record from a reference field: the picker opens the new-record
 * form in a tab of its own, and once the record is written it goes into the
 * field that asked for it. The form that asked is unmounted meanwhile, so the
 * request waits in the state of its tab, together with its draft, and goes
 * away with the tab. The URL of the new record's tab carries only the token.
 */

/** The field that asked: a field of the form, or a cell of a table part (line null: the entry line). */
export interface ReferenceTarget {
  field: string
  part?: { name: string; line: string | null }
}

export interface ReferenceRequest {
  target: ReferenceTarget
  endpoint: string
  /** The owner of the new record, when the field picks the records of one. */
  ownerId?: string
  /** What the user typed in the picker: the new record's name. */
  name: string
  /** The written record, waiting for the form that asked to come back on screen. */
  created?: { id: string; name: string }
}

/** On the tab that asked: its requests by token. */
export const REFERENCE_REQUESTS = createTabStateKey<Record<string, ReferenceRequest>>("referenceRequests")
/** On the tab of a record written but not closed yet: the token its URL no longer carries. */
export const REFERENCE_TOKEN = createTabStateKey<string>("referenceToken")

function setRequests(tabId: string, requests: Record<string, ReferenceRequest>) {
  const state = useTabStateStore.getState()
  if (Object.keys(requests).length) state.set(tabId, REFERENCE_REQUESTS, requests)
  else state.clearKey(tabId, REFERENCE_REQUESTS)
}

/** Records the request of a field and returns the URL of the new record's form. */
export function requestReference(tabId: string, request: ReferenceRequest): string | null {
  const resolved = resolveEntityFromEndpoint(request.endpoint)
  if (!resolved) return null
  const path = buildEntityUrlByRoute(resolved.entity.routePrefix ?? resolved.entity.key, "catalog", undefined, "new")
  const paramsFor = (token: string) => new URLSearchParams({ ...(request.ownerId ? { ownerId: request.ownerId } : {}), [REFERENCE_REQUEST_PARAM]: token })
  const urlFor = (token: string) => `${path}?${paramsFor(token)}`
  const requests = useTabStateStore.getState().get(tabId, REFERENCE_REQUESTS) ?? {}
  const target = JSON.stringify(request.target)
  const same = Object.entries(requests).find(([, other]) => JSON.stringify(other.target) === target)
  // Asked again for the same thing: back to the form already being filled.
  if (same && same[1].endpoint === request.endpoint && same[1].name === request.name && same[1].ownerId === request.ownerId
    && useTabsStore.getState().tabs.some((tab) => tab.id === tabIdForLocation(path, paramsFor(same[0])))) {
    return urlFor(same[0])
  }
  // A field takes one record: its latest request replaces the one before.
  const rest = Object.fromEntries(Object.entries(requests).filter(([token]) => token !== same?.[0]))
  const token = globalThis.crypto.randomUUID()
  setRequests(tabId, { ...rest, [token]: request })
  return urlFor(token)
}

/** The open tab whose field waits for the record, with its request; undefined once it is closed or served. */
export function findReferenceRequest(token: string | null | undefined): { tabId: string; request: ReferenceRequest } | undefined {
  if (!token) return undefined
  const state = useTabStateStore.getState()
  for (const { id } of useTabsStore.getState().tabs) {
    const request = state.get(id, REFERENCE_REQUESTS)?.[token]
    if (request && !request.created) return { tabId: id, request }
  }
  return undefined
}

/** Hands the written record to the field that asked; returns the tab to go back to. */
export function deliverReference(token: string | null | undefined, created: { id: string; name: string }): string | undefined {
  const found = findReferenceRequest(token)
  if (!found || !token) return undefined
  const requests = useTabStateStore.getState().get(found.tabId, REFERENCE_REQUESTS) ?? {}
  setRequests(found.tabId, { ...requests, [token]: { ...found.request, created } })
  return found.tabId
}

/** Removes a served request; undefined when it is already taken. */
export function takeReference(tabId: string, token: string): ReferenceRequest | undefined {
  const { [token]: request, ...rest } = useTabStateStore.getState().get(tabId, REFERENCE_REQUESTS) ?? {}
  if (request) setRequests(tabId, rest)
  return request
}

/** A new record written without closing goes on in the tab of the stored one, both as asker and as asked. */
export function moveReferenceState(fromTab: string, toTab: string, token: string | null | undefined) {
  const state = useTabStateStore.getState()
  const requests = state.get(fromTab, REFERENCE_REQUESTS)
  if (requests) {
    state.set(toTab, REFERENCE_REQUESTS, requests)
    state.clearKey(fromTab, REFERENCE_REQUESTS)
  }
  if (token) state.set(toTab, REFERENCE_TOKEN, token)
}
