/**
 * Entities a security profile restricts, grouped as the profile editor
 * shows them. Registers are read-only: their field policies, RLS overrides
 * and rules apply to reading their movements and reports.
 */

export interface SecurityEntityOption {
  value: string
  label: string
}

export interface SecurityEntityGroups {
  catalogs: SecurityEntityOption[]
  documents: SecurityEntityOption[]
  registers: SecurityEntityOption[]
  labels: Record<string, string>
}

interface EntityLike {
  key: string
  name: string
  type: string
  presentation: { singular?: string }
}

export function groupSecurityEntities(entities: readonly EntityLike[]): SecurityEntityGroups {
  const groups: SecurityEntityGroups = { catalogs: [], documents: [], registers: [], labels: {} }
  for (const e of entities) {
    const label = e.presentation.singular || e.name
    const item = { value: e.key, label }
    groups.labels[e.key] = label
    if (e.type === "catalog") groups.catalogs.push(item)
    else if (e.type === "register") groups.registers.push(item)
    else groups.documents.push(item)
  }
  const byLabel = (a: SecurityEntityOption, b: SecurityEntityOption) => a.label.localeCompare(b.label, "ru")
  groups.catalogs.sort(byLabel)
  groups.documents.sort(byLabel)
  groups.registers.sort(byLabel)
  return groups
}
