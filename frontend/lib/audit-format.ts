import type { JsonObject, JsonValue } from "@/lib/json-value"
/**
 * Human-readable audit log formatting for security profiles.
 *
 * Translates raw audit change diffs (field keys, old/new values)
 * into business-friendly Russian event descriptions.
 */

import { useMetadataStore } from "@/stores/useMetadataStore"

// ── Field key → Russian label mapping ───────────────────────────────────

const FIELD_LABELS: Record<string, string> = {
  code: "Код",
  name: "Название",
  description: "Описание",
  dimensions: "Доступ к данным",
  entityDimensions: "Доступ к данным по объектам",
  fieldPolicies: "Скрытие полей",
  userId: "Пользователь",
  enabled: "Активность",
  expression: "CEL-выражение",
  effect: "Эффект",
  priority: "Приоритет",
  entityName: "Сущность",
  actions: "Действия",
  userEmails: "Профиль снят с пользователей",
}

// ── Action → human-readable description ─────────────────────────────────

const ACTION_LABELS: Record<string, string> = {
  create: "Создание профиля",
  update: "Изменение профиля",
  delete: "Удаление профиля",
  assign_user: "Назначен пользователь",
  remove_user: "Снят пользователь",
  add_rule: "Добавлено условие",
  delete_rule: "Удалено условие",
  update_rule: "Изменено условие",
}

// ── Dimension key → Russian label ───────────────────────────────────────

const DIM_LABELS: Record<string, string> = {
  organization: "организации",
  counterparty: "контрагенты",
}

// ── Entity name → Russian label (metadata-driven) ────────────────────────

const ENTITY_LABELS_FALLBACK: Record<string, string> = {
  "*": "Все сущности",
}

function resolveEntityLabel(nameOrKey: string): string {
  if (ENTITY_LABELS_FALLBACK[nameOrKey]) return ENTITY_LABELS_FALLBACK[nameOrKey]
  const store = useMetadataStore.getState()
  // Try by key first (snake_case), then by PascalCase name
  const entity = store.getEntity(nameOrKey) ?? store.getEntityByName(nameOrKey)
  if (entity) return entity.presentation.singular ?? nameOrKey
  return nameOrKey
}

export function getActionLabel(action: string): string {
  return ACTION_LABELS[action] ?? action
}

export function getFieldLabel(key: string): string {
  return FIELD_LABELS[key] ?? key
}

// ── Event-based formatting ──────────────────────────────────────────────

export interface AuditEventLine {
  /** Human-readable event sentence */
  text: string
  /** Visual style hint */
  variant: "neutral" | "added" | "removed" | "changed"
}

/**
 * Build human-readable event descriptions for an audit entry.
 * Returns narrative phrases like «Добавлено условие "Запрет проведения"»
 * instead of raw field diffs.
 */
export function formatAuditChanges(
  action: string,
  changes?: JsonObject
): AuditEventLine[] {
  if (!changes || Object.keys(changes).length === 0) return []

  // ── Special action handlers ───────────────────────────────────────────

  const text = (key: string) => String(changes[key] ?? "")

  if (action === "assign_user") {
    const previous = changes["previousProfile"] ? ` вместо профиля «${text("previousProfile")}»` : ""
    return [{ text: `Назначен пользователь «${text("userEmail")}»${previous}`, variant: "added" }]
  }

  if (action === "remove_user") {
    const next = changes["newProfile"] ? `: назначен профиль «${text("newProfile")}»` : ""
    return [{ text: `Снят пользователь «${text("userEmail")}»${next}`, variant: "removed" }]
  }

  const lines: AuditEventLine[] = []
  switch (action) {
    case "create":
      lines.push({ text: `Создан профиль «${text("name")}»`, variant: "added" })
      break
    case "delete":
      lines.push({ text: `Удалён профиль «${text("name")}»`, variant: "removed" })
      break
    case "add_rule":
      lines.push({ text: `Добавлено условие «${text("ruleName")}»`, variant: "added" })
      break
    case "update_rule":
      lines.push({ text: `Изменено условие «${text("ruleName")}»`, variant: "changed" })
      break
    case "delete_rule":
      lines.push({ text: `Удалено условие «${text("ruleName")}»`, variant: "removed" })
      break
  }
  const isUpdate = action === "update" || action === "update_rule"
  // The heading of the other records already gives the name.
  appendFieldLines(changes, lines, ["ruleId", "ruleName", ...(isUpdate ? [] : ["name"])])
  return lines
}

/** Append a line for each recorded field: a {old, new} pair or a plain value */
function appendFieldLines(
  changes: JsonObject,
  lines: AuditEventLine[],
  skipKeys: string[],
) {
  for (const [key, val] of Object.entries(changes)) {
    if (skipKeys.includes(key)) continue

    const label = getFieldLabel(key)

    // Diff format: { old: ..., new: ... }
    if (val && typeof val === "object" && "old" in val && "new" in val) {
      const diff = val as { old?: JsonValue; new?: JsonValue }
      const oldStr = formatValue(key, diff.old)
      const newStr = formatValue(key, diff.new)

      if (oldStr === "—" && newStr !== "—") {
        lines.push({ text: `${label}: установлено «${newStr}»`, variant: "added" })
      } else if (oldStr !== "—" && newStr === "—") {
        lines.push({ text: `${label}: убрано (было «${oldStr}»)`, variant: "removed" })
      } else if (oldStr === newStr) {
        // Lists are summed up by their size, which one swapped item keeps.
        lines.push({ text: `${label}: изменён состав («${newStr}»)`, variant: "changed" })
      } else {
        lines.push({ text: `${label}: «${oldStr}» → «${newStr}»`, variant: "changed" })
      }
      continue
    }

    // Plain value
    lines.push({ text: `${label}: ${formatValue(key, val)}`, variant: "neutral" })
  }
}

/** Format a single value into a short human-readable string */
function formatValue(key: string, value: JsonValue | undefined): string {
  if (value === null || value === undefined || value === "") return "—"

  // Boolean-like
  if (key === "enabled") return value ? "Включено" : "Отключено"
  if (key === "effect") return value === "deny" ? "Запретить" : "Разрешить"

  if (key === "dimensions") return formatDimensions(value)
  if (key === "entityDimensions") {
    return Object.entries(value).map(([entity, dimensions]) => `${resolveEntityLabel(entity)} (${formatDimensions(dimensions)})`).join("; ")
  }
  if (key === "fieldPolicies") return formatPolicies(value)
  if (Array.isArray(value)) return value.length > 0 ? value.join(", ") : "—"

  // Entity name
  if (key === "entityName" && typeof value === "string") {
    return resolveEntityLabel(value)
  }

  return String(value)
}

/** Dimension → number of allowed records. */
function formatDimensions(value: JsonValue): string {
  return Object.entries(value ?? {}).map(([key, ids]) => {
    const label = DIM_LABELS[key] ?? useMetadataStore.getState().getEntity(key)?.presentation.plural.toLowerCase() ?? key
    return `${label}: ${Array.isArray(ids) ? ids.length : 0}`
  }).join(", ")
}

/** "entity:action" → allowed fields, table parts. */
function formatPolicies(value: JsonValue): string {
  const keys = Object.keys(value ?? {})
  const entities = [...new Set(keys.map((key) => resolveEntityLabel(key.slice(0, key.lastIndexOf(":")))))]
  return `${keys.length} ${pluralPolicies(keys.length)} (${entities.join(", ")})`
}

function pluralPolicies(n: number): string {
  const form = new Intl.PluralRules("ru").select(n)
  return form === "one" ? "ограничение" : form === "few" ? "ограничения" : "ограничений"
}
