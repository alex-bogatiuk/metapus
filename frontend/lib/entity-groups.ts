/**
 * The groups objects are listed in wherever rights are set: the access
 * matrix, the role editor and the security profile.
 */

import { BarChart3, BookOpen, Database, FileText, Settings, Table2, Workflow, type LucideIcon } from "lucide-react"
import type { EntityMeta } from "@/types/metadata"

/** In the order they are shown. */
const GROUPS = {
  catalog: { label: "Справочники", icon: BookOpen },
  document: { label: "Документы", icon: FileText },
  accumulation: { label: "Регистры накопления", icon: Database },
  information: { label: "Регистры сведений", icon: Table2 },
  report: { label: "Отчёты", icon: BarChart3 },
  processing: { label: "Обработки", icon: Workflow },
  admin: { label: "Администрирование", icon: Settings },
} satisfies Record<string, { label: string; icon: LucideIcon }>

export type EntityGroupId = keyof typeof GROUPS
export interface EntityGroup<T> { id: EntityGroupId; label: string; icon: LucideIcon; items: T[] }

/** The group of an object of metadata. */
export function entityGroupId(entity: Pick<EntityMeta, "type" | "registerKind">): EntityGroupId {
  if (entity.type !== "register") return entity.type
  return entity.registerKind === "accumulation" ? "accumulation" : "information"
}

/** The group the rights of an object are in: that of its metadata or, without metadata, what the permission code says it is. */
export function permissionGroupId(code: string, entity?: Pick<EntityMeta, "type" | "registerKind">): EntityGroupId {
  if (entity) return entityGroupId(entity)
  const [kind] = code.split(":")
  return kind === "report" || kind === "processing" ? kind : "admin"
}

/** The groups that have items, in order, the items sorted by label. */
export function groupEntities<T extends { label: string; group: EntityGroupId }>(items: Iterable<T>): EntityGroup<T>[] {
  const byGroup = new Map<EntityGroupId, T[]>()
  for (const item of items) {
    byGroup.set(item.group, [...(byGroup.get(item.group) ?? []), item])
  }
  return (Object.keys(GROUPS) as EntityGroupId[]).flatMap((id) => {
    const members = byGroup.get(id)
    return members ? [{ id, ...GROUPS[id], items: members.sort((a, b) => a.label.localeCompare(b.label, "ru")) }] : []
  })
}
