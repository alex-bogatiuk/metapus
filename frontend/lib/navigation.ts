// frontend/lib/navigation.ts
/**
 * Navigation registry: the sidebar sections and the command palette's static
 * entries. The platform declares its own navigation here; a configuration adds
 * its parts with registerNavigation at start-up.
 *
 * The platform groups pages by kind: documents, catalogs, reports. A
 * configuration may group them by area of work instead (sales, warehouse,
 * money); a page several areas need is then listed in each of them.
 *
 * Whatever the grouping:
 *  - what concerns only the signed-in user is in the user menu;
 *  - an action over data is a processing (navigation-areas.ts places them);
 *  - who works in the system, how it works and what happens in it is in
 *    «Администрирование».
 */

import type { LucideIcon } from "lucide-react"
import {
  BarChart3,
  BookOpen,
  FileText,
  Plus,
  ShieldCheck,
} from "lucide-react"
import type { EntityType } from "@/types/metadata"
import { EQUIPMENT_READ, EVENT_LOG_READ, SYSTEM_ADMIN, WORKER_JOB_READ } from "@/lib/system-permissions"

// ── Types ────────────────────────────────────────────────────────────────

export interface NavSectionItem {
  /** Stable entity key matching backend metadata.Key, e.g. "counterparty" */
  entityKey: string
  fallback: string
  description?: string
  /** Explicit URL overrides entityKey resolution */
  url?: string
  /** URL prefixes of pages opened from this one: they keep it marked as current */
  covers?: string[]
  /** Permission the user needs to see the item */
  permission?: string
  /** Functional option the page belongs to; an entity's list takes the entity's own */
  option?: string
  /** The page lists objects of this type: a user who may read none of them does not see the item */
  lists?: EntityType
  /**
   * A button in the item opens a new object, for a user who may create one.
   * Every catalog has it unless this says false, a document only when it says true:
   * many documents come from the work itself and are not entered by hand.
   */
  create?: boolean
}

export interface NavSectionGroup {
  label: string
  items: NavSectionItem[]
}

export interface NavSection {
  title: string
  icon: LucideIcon
  groups: NavSectionGroup[]
  /** Stays below the sections configurations add */
  last?: boolean
}

export interface CommandNavItem {
  /** Unique id for cmdk */
  id: string
  /** Display label */
  label: string
  /** URL to navigate to */
  url: string
  /** Lucide icon */
  icon: LucideIcon
  /** Search keywords (lowercase, space-separated) for fuzzy matching */
  keywords: string
  /** Section group label in the palette */
  section: "navigate" | "create" | "system" | "report"
  /** Permission the user needs to see the item */
  permission?: string
  /** Functional option the page belongs to; an entity's list takes the entity's own */
  option?: string
  /** The page lists objects of this type: a user who may read none of them does not see the item */
  lists?: EntityType
}

/** A palette entry whose icon defaults to the route icon of its URL. */
export type CommandNavEntry = Omit<CommandNavItem, "icon"> & { icon?: LucideIcon }

/**
 * Groups added to a sidebar section. A group whose label already exists
 * extends that group: its items go first with `prepend`, last otherwise. A new
 * group goes after the group labelled `after`, or at the end.
 */
export interface NavSectionContribution {
  section: string
  /** Icon of the section when the contribution creates it */
  icon?: LucideIcon
  groups: (NavSectionGroup & { after?: string; prepend?: boolean })[]
}

/** The group of a section that takes the processings no section lists by `processing:<key>`. */
export interface ProcessingsPlace {
  section: string
  group: string
}

export interface NavigationContribution {
  /**
   * Sections registered so far that the contribution arranges anew: they are
   * dropped, and it lists their pages in its own sections. A page it forgets
   * is caught by navigation-registry.spec.ts.
   */
  replaces?: string[]
  sections?: NavSectionContribution[]
  commands?: CommandNavEntry[]
  /** Without a place the processings have a section of their own. */
  processings?: ProcessingsPlace
}

export interface Navigation {
  sections: NavSection[]
  commands: CommandNavEntry[]
  processings?: ProcessingsPlace
}

// ── Platform navigation ──────────────────────────────────────────────────

const platformNavigation: Navigation = {
  sections: [
    { title: "Документы", icon: FileText, groups: [] },
    {
      title: "Справочники",
      icon: BookOpen,
      groups: [
        {
          label: "Бизнес и контрагенты",
          items: [
            { entityKey: "counterparty", fallback: "Контрагенты" },
            { entityKey: "contract", fallback: "Договоры" },
            { entityKey: "organization", fallback: "Организации" },
          ],
        },
        {
          label: "Интеграции",
          items: [
            { entityKey: "integration_account", fallback: "Аккаунты интеграций" },
            { entityKey: "integration_pool", fallback: "Пулы аккаунтов" },
          ],
        },
        {
          label: "Финансы и валюты",
          items: [
            { entityKey: "currency", fallback: "Валюты" },
            { entityKey: "exchange-rate", fallback: "Курсы валют", url: "/finance/exchange-rates", permission: "register:exchange_rate:read" },
            { entityKey: "rate_source", fallback: "Источники курсов" },
          ],
        },
      ],
    },
    {
      title: "Отчёты",
      icon: BarChart3,
      groups: [],
    },
    {
      title: "Администрирование",
      icon: ShieldCheck,
      last: true,
      groups: [
        {
          label: "Доступ",
          items: [
            { entityKey: "admin-users", fallback: "Пользователи и роли", url: "/admin/users", permission: SYSTEM_ADMIN },
            { entityKey: "admin-security-profiles", fallback: "Профили безопасности", url: "/admin/security-profiles", permission: SYSTEM_ADMIN },
            { entityKey: "admin-access-matrix", fallback: "Матрица доступа", url: "/admin/access-matrix", permission: SYSTEM_ADMIN },
          ],
        },
        {
          label: "Настройка",
          items: [
            { entityKey: "admin-settings", fallback: "Настройки системы", url: "/settings", permission: SYSTEM_ADMIN },
            { entityKey: "admin-integrations", fallback: "Интеграции и автоматизации", url: "/admin/integrations", covers: ["/admin/automation-rules"], permission: SYSTEM_ADMIN },
            { entityKey: "admin-print-templates", fallback: "Шаблоны печатных форм", url: "/admin/print-templates", permission: SYSTEM_ADMIN },
            { entityKey: "admin-equipment", fallback: "Подключаемое оборудование", url: "/admin/equipment", covers: ["/admin/equipment/jobs"], permission: EQUIPMENT_READ, option: "equipment" },
          ],
        },
        {
          label: "Контроль",
          items: [
            { entityKey: "admin-event-log", fallback: "Журнал событий", url: "/admin/event-log", permission: EVENT_LOG_READ },
            { entityKey: "admin-registers", fallback: "Регистры", url: "/registers", lists: "register" },
            { entityKey: "admin-worker-jobs", fallback: "Фоновые задания", url: "/admin/worker-jobs", permission: WORKER_JOB_READ },
            { entityKey: "admin-maintenance", fallback: "Диагностика и обслуживание", url: "/admin/maintenance", permission: SYSTEM_ADMIN },
            { entityKey: "admin-tenants", fallback: "Тенанты", url: "/admin/tenants", permission: SYSTEM_ADMIN },
            { entityKey: "admin-about", fallback: "О системе", url: "/admin/about", permission: SYSTEM_ADMIN },
          ],
        },
      ],
    },
  ],
  commands: [
    // Navigate
    { id: "nav:exchange-rates", label: "Курсы валют", url: "/finance/exchange-rates", keywords: "курсы валют CoinGecko exchange rates", section: "navigate", permission: "register:exchange_rate:read" },
    { id: "nav:home", label: "Главное", url: "/", keywords: "главное дашборд dashboard home", section: "navigate" },
    { id: "nav:counterparties", label: "Контрагенты", url: "/catalogs/counterparties", keywords: "контрагенты поставщики покупатели counterparty", section: "navigate" },
    { id: "nav:organizations", label: "Организации", url: "/catalogs/organizations", keywords: "организации фирмы organization", section: "navigate" },
    { id: "nav:currencies", label: "Валюты", url: "/catalogs/currencies", keywords: "валюты currency", section: "navigate" },
    { id: "nav:contracts", label: "Договоры", url: "/catalogs/contracts", keywords: "договоры contract", section: "navigate" },
    { id: "nav:rate-sources", label: "Источники курсов", url: "/catalogs/rate-sources", keywords: "источники курсов rate sources coingecko", section: "navigate" },

    // Create (quick actions)
    { id: "create:counterparty", label: "Создать контрагента", url: "/catalogs/counterparties/new", icon: Plus, keywords: "создать новый контрагент", section: "create" },

    // System
    { id: "sys:users", label: "Пользователи и роли", url: "/admin/users", keywords: "пользователи роли права доступ управление администрирование users roles", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:security-profiles", label: "Профили безопасности", url: "/admin/security-profiles", keywords: "профили безопасности доступ rls fls cel ограничения security profiles", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:access-matrix", label: "Матрица доступа", url: "/admin/access-matrix", keywords: "матрица доступа права разрешения роли rbac access matrix", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:settings", label: "Настройки системы", url: "/settings", keywords: "настройки системные settings system", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:integrations", label: "Интеграции и автоматизации", url: "/admin/integrations", keywords: "интеграции автоматизация каналы доставки аккаунты integrations", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:automation-rules", label: "Правила автоматизации", url: "/admin/automation-rules", keywords: "автоматизация правила события уведомления расписание automation rules", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:event-log", label: "Журнал событий", url: "/admin/event-log", keywords: "журнал событий лог event log", section: "system", permission: EVENT_LOG_READ },
    { id: "sys:registers", label: "Регистры", url: "/registers", keywords: "регистры накопления сведений записи движения registers", section: "system", lists: "register" },
    { id: "sys:worker-jobs", label: "Фоновые задания", url: "/admin/worker-jobs", keywords: "фоновые задания задачи воркер worker jobs background", section: "system", permission: WORKER_JOB_READ },
    { id: "sys:maintenance", label: "Диагностика и обслуживание", url: "/admin/maintenance", keywords: "диагностика обслуживание процессы блокировки запросы регистры остатки сверка пересчёт maintenance", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:print-templates", label: "Шаблоны печатных форм", url: "/admin/print-templates", keywords: "печать печатные формы шаблоны накладная счёт html pdf print templates", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:equipment", label: "Подключаемое оборудование", url: "/admin/equipment", keywords: "оборудование агент рабочие места ккт принтер диагностика проверка связи equipment agent device", section: "system", permission: EQUIPMENT_READ, option: "equipment" },
    { id: "sys:tenants", label: "Тенанты", url: "/admin/tenants", keywords: "тенанты базы версии схем tenants", section: "system", permission: SYSTEM_ADMIN },
    { id: "sys:about", label: "О системе", url: "/admin/about", keywords: "о системе версия сборка about version", section: "system", permission: SYSTEM_ADMIN },
  ],
}

// ── Registry ─────────────────────────────────────────────────────────────

const contributions: NavigationContribution[] = []
let cached: Navigation | null = null

/** Adds a configuration's navigation. Call at start-up, before the UI renders. */
export function registerNavigation(contribution: NavigationContribution): void {
  contributions.push(contribution)
  cached = null
}

function mergeSection(sections: NavSection[], contribution: NavSectionContribution): void {
  let section = sections.find((s) => s.title === contribution.section)
  if (!section) {
    section = { title: contribution.section, icon: contribution.icon ?? FileText, groups: [] }
    sections.push(section)
  }
  for (const { after, prepend, ...group } of contribution.groups) {
    const existing = section.groups.find((g) => g.label === group.label)
    if (existing) {
      existing.items = prepend ? [...group.items, ...existing.items] : [...existing.items, ...group.items]
      continue
    }
    const anchor = after === undefined ? -1 : section.groups.findIndex((g) => g.label === after)
    const copy = { label: group.label, items: [...group.items] }
    if (anchor < 0) section.groups.push(copy)
    else section.groups.splice(anchor + 1, 0, copy)
  }
}

/** The platform navigation with the contributions applied in order. */
export function buildNavigation(applied: readonly NavigationContribution[]): Navigation {
  let sections: NavSection[] = platformNavigation.sections.map((s) => ({ ...s, groups: s.groups.map((g) => ({ ...g, items: [...g.items] })) }))
  const commands = [...platformNavigation.commands]
  let processings: ProcessingsPlace | undefined
  for (const contribution of applied) {
    sections = sections.filter((s) => !contribution.replaces?.includes(s.title))
    for (const section of contribution.sections ?? []) mergeSection(sections, section)
    commands.push(...(contribution.commands ?? []))
    processings = contribution.processings ?? processings
  }
  return { sections, commands, processings }
}

/** The platform navigation with every registered contribution applied. */
export function getNavigation(): Navigation {
  return (cached ??= buildNavigation(contributions))
}
