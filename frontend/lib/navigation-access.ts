// frontend/lib/navigation-access.ts
/**
 * Permissions of navigation entries that open entities.
 *
 * The backend sends each entity's read permission in /meta/entities
 * (`readPermission`). A sidebar item or palette entry that opens an entity
 * without an explicit `permission` needs it: the user would only get 403
 * from the list otherwise. The new-record form of an entity needs its create
 * permission. Admins have every permission (usePermissions).
 */

import { buildEntityUrlByRoute, buildRegisterUrl } from "@/lib/entity-url"
import { getNavigation, type CommandNavItem } from "@/lib/navigation"
import type { EntityMeta } from "@/types/metadata"

/** The permission that opens the entity, if the backend declares one. */
export function entityReadPermission(entity: EntityMeta | undefined): string | undefined {
  return entity?.readPermission || undefined
}

/** The permission that opens the entity's new-record form. */
export function entityCreatePermission(entity: EntityMeta | undefined): string | undefined {
  const read = entityReadPermission(entity)
  return read?.endsWith(":read") ? read.slice(0, -":read".length) + ":create" : read
}

/** The permission of an action on the entity's records; undefined while its read permission is unknown. */
export function entityActionPermission(entity: EntityMeta | undefined, action: "update" | "post" | "unpost" | "delete"): string | undefined {
  const read = entityReadPermission(entity)
  return read?.endsWith(":read") ? `${read.slice(0, -":read".length)}:${action}` : undefined
}

/** The permission that changes the entity's records; undefined while its read permission is unknown. */
export function entityUpdatePermission(entity: EntityMeta | undefined): string | undefined {
  return entityActionPermission(entity, "update")
}

/** The permission that posts the document; undefined while its read permission is unknown. */
export function entityPostPermission(entity: EntityMeta | undefined): string | undefined {
  return entityActionPermission(entity, "post")
}

/**
 * The URLs of the entity's list: the canonical one, and the one with the
 * route prefix as declared, which palette entries also use
 * ("/documents/goods-receipt" next to "/documents/goods-receipts").
 */
function entityListUrls(entity: EntityMeta): string[] {
  if (entity.type === "processing") return []
  if (entity.type === "register") return [buildRegisterUrl(entity.key)]
  const prefix = entity.routePrefix ?? entity.key
  const section = entity.type === "document" ? "documents" : "catalogs"
  return [...new Set([buildEntityUrlByRoute(prefix, entity.type), `/${section}/${prefix}`])]
}

/** List and creation URLs are entry points. Record URLs keep their direct access. */
export function entityEntryRoute(url: string): string | undefined {
  return entryPath(url).match(/^\/(?:catalogs|documents)\/([^/]+)(?:\/new)?$/)?.[1]
}

export function entryPath(url: string): string {
  return url.split(/[?#]/, 1)[0].replace(/\/$/, "")
}

/**
 * Gives palette entries without a permission the one of the entity they
 * open: its list needs read, its "/new" form needs create. Entries with an
 * explicit permission keep it. A registered command applies its permission to
 * entries with the same normalized path.
 */
export function withEntityPermissions<T extends Pick<CommandNavItem, "url" | "permission">>(items: T[], entities: EntityMeta[]): (T & Pick<CommandNavItem, "permission">)[] {
  const byUrl = new Map<string, string | undefined>()
  for (const entity of entities) {
    for (const url of entityListUrls(entity)) {
      byUrl.set(url, entityReadPermission(entity))
      byUrl.set(url + "/new", entityCreatePermission(entity))
    }
  }
  for (const command of getNavigation().commands) {
    if (command.permission) {
      byUrl.set(entryPath(command.url), command.permission)
    }
  }
  return items.map((item) => {
    if (item.permission) return item
    const permission = byUrl.get(entryPath(item.url))
    return permission ? { ...item, permission } : item
  })
}

/** Whether the user may see a menu item or a palette entry. */
export function entryAllowed(item: Pick<CommandNavItem, "permission" | "lists">, entities: EntityMeta[], has: (code: string) => boolean): boolean {
  return allowed(item.permission, has)
    && (!item.lists || entities.some((entity) => entity.type === item.lists && allowed(entityReadPermission(entity), has)))
}

/** Whether the user may see an entry that requires `permission`. */
export function allowed(permission: string | undefined, has: (code: string) => boolean): boolean {
  return !permission || has(permission)
}
