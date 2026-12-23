"use client"

import { PermissionGate } from "@/components/auth/permission-gate"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"
import { Badge } from "@/components/ui/badge"
import { CatalogListPage } from "@/components/shared/catalog-list-page"
import { createTabStateKey } from "@/stores/useTabStateStore"
import type { ListPageWindow } from "@/lib/list-window"

const windowState = createTabStateKey<ListPageWindow<import("@/types/automation").AutomationRule>>("automationRules.window")
import type { Column } from "@/components/shared/data-table"
import { api } from "@/lib/api"
import type { AutomationRule } from "@/types/automation"
import { describeSchedule } from "@/lib/cron-config"

function eventLabel(rule: AutomationRule): string {
  if (rule.triggerType === "incoming_webhook") return "Входящий webhook"
  if (rule.triggerType === "scheduled") return describeSchedule(rule.eventType.replace(/^cron:/, ""), rule.schedulePeriod)
  return rule.eventType
}

// ── Columns ─────────────────────────────────────────────────────────────

const ALL_COLUMNS: Column<AutomationRule>[] = [
  {
    key: "name",
    label: "Наименование",
    sortable: true,
    render: (item) => (
      <span className="font-medium text-foreground">{item.name}</span>
    ),
  },
  {
    key: "eventType",
    label: "Событие",
    sortable: true,
    render: (item) => (
      <span className="text-xs text-muted-foreground">{eventLabel(item)}</span>
    ),
  },
  {
    key: "reactionType",
    label: "Действие",
    sortable: true,
    render: (item) => (
      <span className="text-xs text-muted-foreground">{item.reactionType}</span>
    ),
  },
  {
    key: "isActive",
    label: "Статус",
    sortable: true,
    render: (item) => (
      <Badge variant={item.isActive ? "default" : "secondary"} className="text-[10px]">
        {item.isActive ? "Активно" : "Отключено"}
      </Badge>
    ),
  },
  {
    key: "createdAt",
    label: "Создано",
    sortable: true,
    render: (item) => (
      <span className="text-xs text-muted-foreground">
        {item.createdAt ? new Date(item.createdAt).toLocaleString() : "—"}
      </span>
    ),
  },
]

const DEFAULT_VISIBLE_KEYS = ["name", "eventType", "reactionType", "isActive", "createdAt"]

// ── Page ────────────────────────────────────────────────────────────────

function AutomationRulesListPageContent() {
  return (
    <CatalogListPage
      config={{
        windowState,
        title: "Правила автоматизации",
        entityKey: "automation_rule",
        createHref: "/admin/automation-rules/new",
        editHref: (item) => `/admin/automation-rules/${item.id}`,
        columns: ALL_COLUMNS,
        allColumns: ALL_COLUMNS,
        defaultVisibleKeys: DEFAULT_VISIBLE_KEYS,
        fetcher: async () => {
          const items = await api.automation.rules.list()
          return { items, totalCount: items.length, hasMore: false, hasPrev: false }
        },
        emptyMessage: "Нет правил автоматизации. Создайте первое правило.",
      }}
    />
  )
}

export default function AutomationRulesListPage() {
  return (
    <PermissionGate permission={SYSTEM_ADMIN} subject="правилам автоматизации">
      <AutomationRulesListPageContent />
    </PermissionGate>
  )
}
