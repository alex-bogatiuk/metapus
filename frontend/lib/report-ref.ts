/**
 * References in reports: a reference field is shown by its target's
 * presentation (a catalog's name, a document's number) and opens the
 * target's page. The server names the target's kind in the metadata.
 */

import { buildEntityUrlByRoute } from "@/lib/entity-url"

const NIL_UUID = "00000000-0000-0000-0000-000000000000"

interface RefTarget {
  refCategory?: string
  refPresentation?: string
}

/** The field of the target that presents a reference: "name" or "number". */
export function refPresentationField(node?: RefTarget): string {
  return node?.refPresentation || "name"
}

/** The selection path that shows the reference fieldKey. */
export function refPresentationPath(fieldKey: string, node?: RefTarget): string {
  return `${fieldKey}.${refPresentationField(node)}`
}

/** The page of the referenced object, or undefined for an empty reference. */
export function refPagePath(route: string | undefined, uuid: string | undefined, category?: string): string | undefined {
  if (!route || !uuid || uuid === NIL_UUID) return undefined
  return buildEntityUrlByRoute(route, category === "document" ? "document" : "catalog", uuid)
}

/** The list endpoint of the referenced entity for pickers. */
export function refListEndpoint(route: string, category?: string): string {
  return `/${category === "document" ? "document" : "catalog"}/${route}`
}
