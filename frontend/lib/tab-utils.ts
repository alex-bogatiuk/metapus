import { getNavigation } from "@/lib/navigation"
import { useMetadataStore } from "@/stores/useMetadataStore"

/**
 * What tells an unsaved record's tab from a saved one's, in the gender of its
 * type: «новый» for «Новый контрагент», «новая» for «Новая касса».
 */
export function newRecordMark(newLabel: string | undefined, copy = false): string {
  if (copy) return "копия"
  return newLabel?.match(/^нов(?:ый|ая|ое)(?=\s)/i)?.[0].toLowerCase() ?? "создание"
}

/** «Контрагент (новый)»; with a name, «Ромашка (Контрагент, новый)». The type goes first: a narrow tab cuts the end. */
export function newRecordTitle(typeLabel: string, mark: string, name?: string): string {
  return name ? `${name} (${typeLabel}, ${mark})` : `${typeLabel} (${mark})`
}

/** Static section labels — navigation groups that are NOT entities */
const sectionLabels: Record<string, string> = {
  catalogs: "Справочники",
  processings: "Обработки",
  registers: "Регистры",
  documents: "Документы",
  finance: "Деньги",
  "exchange-rates": "Курсы валют",
  company: "Компания",
  settings: "Настройки",
  notifications: "Уведомления",
  admin: "Администрирование",
  "security-profiles": "Профили безопасности",
  "find-references": "Поиск ссылок на объект",
  "marked-objects": "Удаление помеченных объектов",
  "automation-rules": "Правила автоматизации",
  equipment: "Подключаемое оборудование",
  jobs: "Задание оборудования",
  crm: "CRM",
  help: "Помощь",
  related: "Связанные документы",
  movements: "Движения документа",
  history: "История изменений",
}

/** Static fallback for entity route segments when metadata has not loaded yet */
const staticEntityPluralLabels: Record<string, string> = {
  counterparties: "Контрагенты",
  counterparty: "Контрагенты",
  contracts: "Договоры",
  contract: "Договоры",
  currencies: "Валюты",
  currency: "Валюты",
  organizations: "Организации",
  organization: "Организации",
  "rate-sources": "Источники курсов",
  "rate-source": "Источники курсов",
}

/**
 * Adds a configuration's tab labels: `sections` for route segments that are
 * not entities, `entities` for entity route segments before metadata loads.
 */
export function registerRouteLabels(labels: { sections?: Record<string, string>; entities?: Record<string, string> }): void {
  Object.assign(sectionLabels, labels.sections)
  Object.assign(staticEntityPluralLabels, labels.entities)
}

/**
 * Resolve a URL segment to a human-readable label.
 * Priority: metadata store (entity routePrefix) → static entity labels → static section label → undefined.
 *
 * NOTE: calls useMetadataStore.getState() directly (not a hook).
 * Safe in event handlers and utility functions.
 * If metadata hasn't loaded yet, gracefully falls back to static labels.
 */
export function resolveSegmentLabel(segment: string): string | undefined {
  // 1. Try entity metadata (e.g. "currencies" → "Валюты")
  const entityLabel = entityLabelForSegment(segment)
  if (entityLabel) return entityLabel

  // 2. Static entity plural fallback (available synchronously before metadata fetch)
  const staticEntity = staticEntityPluralLabels[segment]
  if (staticEntity) return staticEntity

  // 3. Static section label
  return sectionLabels[segment]
}

function entityLabelForSegment(segment: string): string | undefined {
  const metaState = useMetadataStore.getState()
  const entity =
    metaState.getEntityByRoute(segment) ??
    (segment.endsWith("s") ? metaState.getEntityByRoute(segment.slice(0, -1)) : undefined)
  if (entity) return entity.presentation.plural
  // The page of a register is named by its key.
  const register = metaState.getEntity(segment)
  return register?.type === "register" ? register.presentation.plural : undefined
}

/**
 * The label the navigation gives a page: a palette entry or a sidebar item
 * with a URL, matched exactly. A sidebar entity item matches the
 * list route its key spells (integration_pool → /catalogs/integration-pools),
 * so the label is known before metadata loads.
 */
export function navigationTitleForUrl(pathname: string): string | undefined {
  const { sections, commands } = getNavigation()
  const command = commands.find((c) => c.url === pathname && c.section !== "create")
  if (command) return command.label
  const [, area, segment, ...rest] = pathname.split("/")
  const listRoute = (area === "catalogs" || area === "documents") && segment && rest.length === 0
  for (const section of sections) {
    for (const group of section.groups) {
      for (const item of group.items) {
        if (item.url ? item.url === pathname : listRoute && entityRouteSegment(item.entityKey) === segment) return item.fallback
      }
    }
  }
  return undefined
}

function entityRouteSegment(entityKey: string): string {
  const prefix = entityKey.replace(/_/g, "-")
  return prefix.endsWith("s") ? prefix : `${prefix}s`
}

/**
 * Resolve a pathname to a human-readable tab title.
 * Used when opening tabs automatically (RouteSync, open-by-URL).
 *
 * Titles are temporary — useTabTitle hook updates them once entity data loads.
 */
export function resolveTitleFromUrl(pathname: string): string {
  pathname = pathname.split("?", 1)[0]
  if (pathname === "/") return "Главное"
  const segments = pathname.split("/").filter(Boolean)
  const lastSegment = segments[segments.length - 1]

  // /…/new → "Type (new)" using entity metadata
  if (lastSegment === "new" && segments.length >= 2) {
    const parentSegment = segments[segments.length - 2]
    const entity = useMetadataStore.getState().getEntityByRoute(parentSegment)
    if (entity) return newRecordTitle(entity.presentation.singular, newRecordMark(entity.presentation.new))
    const sectionLabel = sectionLabels[parentSegment]
    if (sectionLabel) return newRecordTitle(sectionLabel, newRecordMark(undefined))
    return "Создание"
  }

  // A page the navigation names; entity metadata, once loaded, names it as the sidebar does
  if (!entityLabelForSegment(lastSegment)) {
    const navTitle = navigationTitleForUrl(pathname)
    if (navTitle) return navTitle
  }

  // Known segment → list page title
  const label = resolveSegmentLabel(lastSegment)
  if (label) {
    // For sub-pages like /documents/goods-receipts/{uuid}/movements,
    // include the parent entity type so the tab is identifiable before data loads.
    const prefix = { movements: "Движения", related: "Связанные", history: "История" }[lastSegment]
    if (prefix && segments.length >= 3) {
      const entitySegment = segments[segments.length - 3]
      const entityLabel = resolveSegmentLabel(entitySegment)
      if (entityLabel) {
        return `${prefix}: ${entityLabel}…`
      }
    }
    return label
  }

  // UUID ([id] page) — temporary title until useTabTitle updates it
  if (segments.length >= 2) {
    const parentSegment = segments[segments.length - 2]
    const parentPath = `/${segments.slice(0, -1).join("/")}`
    const parentLabel = entityLabelForSegment(parentSegment) ?? navigationTitleForUrl(parentPath) ?? resolveSegmentLabel(parentSegment)
    if (parentLabel) return `${parentLabel}…`
  }

  return lastSegment
}

/** The token of the reference field a new record is created for (lib/reference-create). */
export const REFERENCE_REQUEST_PARAM = "for"

/** Keep drafts started from different records apart, including the plain new record. */
export function tabIdForLocation(pathname: string, search: Pick<URLSearchParams, "get">): string {
  if (/^\/documents\/[^/]+\/new$/.test(pathname)) {
    const draft = search.get("draft")
    return draft ? `${pathname}?${new URLSearchParams({ draft })}` : pathname
  }
  if (!/^\/catalogs\/[^/]+\/new$/.test(pathname)) return pathname
  const own = new URLSearchParams()
  for (const name of ["ownerId", REFERENCE_REQUEST_PARAM]) {
    const value = search.get(name)
    if (value) own.set(name, value)
  }
  return own.size ? `${pathname}?${own}` : pathname
}
