/**
 * A new document filled from another one may be given references of its header
 * beforehand: a page opened with ?basis.warehouseId=… asks the server for a
 * draft that is filled for that warehouse.
 */
import { buildEntityUrlByRoute } from "./entity-url"

const PREFIX = "basis."

/** The query of the draft's request, from the page's own. */
export function basisChoiceQuery(page: { forEach(visit: (value: string, name: string) => void): void } | null | undefined): string {
  const query = new URLSearchParams()
  page?.forEach((value, name) => {
    if (name.startsWith(PREFIX) && value) query.set(name.slice(PREFIX.length), value)
  })
  return query.size ? `?${query}` : ""
}

/**
 * The page of a new document filled from the source. Every choice has a tab of
 * its own, so a draft begun for one warehouse is not shown for another.
 */
export function basedOnUrl(routePrefix: string, sourceKey: string, sourceId: string, choice: Record<string, string | undefined> = {}): string {
  const query = new URLSearchParams({ basisType: sourceKey, basisId: sourceId })
  const chosen = Object.entries(choice).filter((entry): entry is [string, string] => !!entry[1])
  for (const [name, value] of chosen) query.set(PREFIX + name, value)
  query.set("draft", [sourceId, ...chosen.map(([, value]) => value)].join("."))
  return `${buildEntityUrlByRoute(routePrefix, "document", undefined, "new")}?${query}`
}
