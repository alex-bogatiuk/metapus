/**
 * Pure helpers for client-side list field projection (?fields=a,b,c).
 *
 * Key properties:
 * - Deterministic sorted order so reordering columns never changes the query
 *   key or triggers a redundant HTTP request.
 * - Accepts only valid top-level public JSON keys (never SQL or dotted paths).
 * - Dotted display keys such as "attributes.foo" project to their top-level
 *   owner key ("attributes").
 */

const PUBLIC_FIELD_KEY_RE = /^[a-zA-Z][a-zA-Z0-9_]{0,63}$/

export const MAX_LIST_URL_LENGTH = 6000

function topLevelFieldKey(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  const root = trimmed.includes(".") ? trimmed.slice(0, trimmed.indexOf(".")) : trimmed
  return PUBLIC_FIELD_KEY_RE.test(root) ? root : null
}

/**
 * Normalizes a list of field keys into a deduplicated, deterministically sorted
 * array of valid public JSON keys. Returns undefined when empty.
 */
export function normalizeListFields(fields?: readonly string[] | null): string[] | undefined {
  if (!fields || fields.length === 0) return undefined
  const unique = new Set<string>()
  for (const raw of fields) {
    const key = topLevelFieldKey(raw)
    if (key) unique.add(key)
  }
  if (unique.size === 0) return undefined
  return [...unique].sort()
}

export interface ProjectableColumn {
  key: string
  type?: string
  requiredFields?: readonly string[]
}

/**
 * Collects the normalized server projection fields required by a set of
 * visible table columns and any additional view/command dependencies.
 */
export function collectTableFields(
  columns: readonly ProjectableColumn[],
  extra?: readonly string[],
): string[] | undefined {
  const collected: string[] = []
  for (const col of columns) {
    if (col.requiredFields && col.requiredFields.length > 0) {
      collected.push(...col.requiredFields)
    } else {
      collected.push(col.key)
    }
    if (col.type === "money") {
      collected.push("currency")
    }
  }
  if (extra) {
    collected.push(...extra)
  }
  return normalizeListFields(collected)
}

/**
 * Collects the normalized projection fields for multi-column reference pickers
 * (ReferencePickerDialog, TablePartPickDialog, TablePartInlinePicker).
 */
export function collectPickerFields(
  columns: readonly ProjectableColumn[],
  options: { isDocument: boolean; hasGroups?: boolean; extra?: readonly string[] },
): string[] | undefined {
  const extra: string[] = options.isDocument ? ["number", "date"] : ["name", "code"]
  if (options.hasGroups) extra.push("isFolder", "parentId")
  if (options.extra) extra.push(...options.extra)
  return collectTableFields(columns, extra)
}
