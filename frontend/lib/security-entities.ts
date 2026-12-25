/**
 * Entities a security profile restricts, grouped as the profile editor
 * shows them. Registers are read-only: their field policies, RLS overrides
 * and rules apply to reading their movements, records and reports.
 */

import { entityGroupId, groupEntities, type EntityGroup, type EntityGroupId } from "@/lib/entity-groups"
import type { EntityMeta } from "@/types/metadata"

export interface SecurityEntityOption {
  value: string
  label: string
  group: EntityGroupId
}

export type SecurityEntityGroup = EntityGroup<SecurityEntityOption>

export interface SecurityEntities {
  groups: SecurityEntityGroup[]
  registerKeys: Set<string>
  labels: Record<string, string>
}

type EntityLike = Pick<EntityMeta, "key" | "name" | "type" | "registerKind"> & { presentation: { singular?: string } }

export function securityEntities(entities: readonly EntityLike[]): SecurityEntities {
  const options = entities.map((e) => ({ value: e.key, label: e.presentation.singular || e.name, group: entityGroupId(e) }))
  return {
    groups: groupEntities(options),
    registerKeys: new Set(entities.filter((e) => e.type === "register").map((e) => e.key)),
    labels: Object.fromEntries(options.map((e) => [e.value, e.label])),
  }
}

/** The groups without the entities that are already chosen. */
export function withoutEntities(groups: SecurityEntityGroup[], chosen: readonly string[]): SecurityEntityGroup[] {
  return groups
    .map((group) => ({ ...group, items: group.items.filter((e) => !chosen.includes(e.value)) }))
    .filter((group) => group.items.length > 0)
}
