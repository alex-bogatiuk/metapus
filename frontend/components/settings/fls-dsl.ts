/**
 * The field-policy DSL of the security profile editor (FlsFieldMatrix).
 * Fields are named as the server's field checks name them (policyKey).
 */
import type { FieldPolicyItem } from "@/types/security"

export interface FieldMeta {
  name: string
  /** The identifier the server's field checks use (metadata.FieldDef.PolicyKey). */
  policyKey?: string
  label?: string
  type: string
}

export interface TablePartMeta {
  name: string
  label?: string
  columns: FieldMeta[]
}

export interface EntityMeta {
  name: string
  label?: string
  type: string
  fields: FieldMeta[]
  tableParts?: TablePartMeta[]
  /** Files are kept with the object. */
  attachments?: boolean
}

/** The files of an object are checked like one more of its fields (metadata.AttachmentsField). */
export function withAttachments(meta: EntityMeta): EntityMeta {
  if (!meta.attachments) return meta
  return { ...meta, fields: [...meta.fields, { name: "attachments", label: "Файлы", type: "string" }] }
}

/**
 * The identifier the server's field checks compare against, as /meta gives
 * it: the field's DB column (an add-on's column for an add-on field), else
 * its JSON name. A policy naming fields by their JSON names is refused on save.
 */
export function policyKey(field: FieldMeta): string {
  return field.policyKey || field.name
}

/** The envelope fields the matrix does not offer. */
export function isEnvelope(field: FieldMeta): boolean {
  return field.name === "id" || field.name === "version"
}

function parseDsl(dsl: string[]): { allAllowed: boolean; excluded: Set<string>; included: Set<string> } {
  const hasWildcard = dsl.includes("*")
  const excluded = new Set<string>()
  const included = new Set<string>()

  for (const token of dsl) {
    if (token === "*") continue
    if (token.startsWith("-")) {
      excluded.add(token.slice(1))
    } else {
      included.add(token)
    }
  }

  return { allAllowed: hasWildcard, excluded, included }
}

export function buildDsl(allFields: string[], checkedFields: Set<string>): string[] {
  if (checkedFields.size === allFields.length) return ["*"]
  if (checkedFields.size === 0) return []

  const unchecked = allFields.filter((f) => !checkedFields.has(f))
  if (checkedFields.size > allFields.length / 2) {
    return ["*", ...unchecked.map((f) => `-${f}`)]
  }
  return [...checkedFields]
}

/**
 * The header list for the checked header fields (policy keys). A whitelist
 * also keeps what the matrix does not offer: the envelope (id, version) and
 * the table-part names, which gate whole parts in the header list (report
 * fields such as "lines.amount" need "lines") while the parts' own lists
 * decide their columns.
 */
export function headerDsl(meta: EntityMeta, checked: Set<string>): string[] {
  const keys = meta.fields.filter((f) => !isEnvelope(f)).map(policyKey)
  const dsl = buildDsl(keys, checked)
  if (dsl.includes("*")) return dsl
  const implicit = [...meta.fields.filter(isEnvelope).map(policyKey), ...(meta.tableParts ?? []).map((tp) => tp.name)]
  return [...dsl, ...implicit]
}

export function isChecked(dsl: string[] | undefined, fieldKey: string): boolean {
  if (!dsl || dsl.length === 0) return true // no policy = all allowed
  const { allAllowed, excluded, included } = parseDsl(dsl)
  if (allAllowed) return !excluded.has(fieldKey)
  return included.has(fieldKey)
}

export function isCheckedTp(policy: FieldPolicyItem | undefined, partName: string, colKey: string): boolean {
  const partDsl = policy?.tableParts?.[partName] ?? ["*"]
  return isChecked(partDsl, colKey)
}
