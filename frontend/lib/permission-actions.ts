/** Names of permission objects, names and order of actions, shared by the role editor and the access matrix. */

import { getResourceLabel } from "@/lib/security-registry"
import type { PermissionResponse } from "@/types/security"

const ACTION_LABELS: Record<string, string> = {
  run: "Запуск",
  list: "Список",
  read: "Чтение",
  create: "Создание",
  update: "Изменение",
  delete: "Удаление",
  post: "Проведение",
  unpost: "Отмена проведения",
  manage: "Управление",
  users: "Пользователи",
  roles: "Роли",
}

const ACTION_ORDER = Object.keys(ACTION_LABELS)

/** Standard actions first, in the order of work; the others after them. */
export function comparePermissionActions(a: { action: string }, b: { action: string }): number {
  const ai = ACTION_ORDER.indexOf(a.action)
  const bi = ACTION_ORDER.indexOf(b.action)
  return (ai === -1 ? ACTION_ORDER.length : ai) - (bi === -1 ? ACTION_ORDER.length : bi)
}

/**
 * What the permission allows, without its object. An action of a
 * configuration is named by the server: "<object>: <action>", or the action
 * alone when it has no object.
 */
export function permissionActionLabel({ action, name }: Pick<PermissionResponse, "action" | "name">, resourceLabel?: string): string {
  if (Object.hasOwn(ACTION_LABELS, action)) return ACTION_LABELS[action]
  const prefix = `${resourceLabel}: `
  const label = (resourceLabel && name.startsWith(prefix) ? name.slice(prefix.length) : name.replace(/^.*: /, "")).trim()
  return label ? label[0].toUpperCase() + label.slice(1) : action
}

/**
 * The object the permissions of one resource are for. An object without
 * metadata is named by the registry, or by the server in the permission
 * itself: "<object>: <action>".
 */
export function permissionResourceLabel(
  resource: string,
  permissions: Iterable<Pick<PermissionResponse, "action" | "name">>,
  metadataLabel?: (resource: string) => string,
): string {
  const known = metadataLabel?.(resource)
  if (known && known !== resource) return known
  const registered = getResourceLabel(resource)
  if (registered) return registered
  // The name of a standard action has no colon of its own after the object.
  const [first] = [...permissions].filter((p) => p.name.includes(": ")).sort(comparePermissionActions)
  return first ? first.name.slice(0, first.name.lastIndexOf(": ")) : resource
}
