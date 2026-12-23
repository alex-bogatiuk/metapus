import type { z } from "zod"
import type { automationRuleSchema } from "@/lib/schemas/automation"
import type { JsonObject } from "@/lib/json-value"
// ── Automation Accounts ──────────────────────────────────────────────────
// Synced with Go: internal/domain/automations/account.go

export type AccountType = "telegram" | "email" | "webhook" | "rocketchat" | "slack"

export type AccountStatus = "active" | "error" | "disabled"

export interface AutomationAccount {
  id: string
  name: string
  accountType: AccountType
  config: JsonObject
  organizationId: string | null
  isActive: boolean
  status: AccountStatus
  lastError: string | null
  lastSuccessAt: string | null
  channelCount: number
  deletionMark: boolean
  version: number
  createdAt: string
  updatedAt: string
}

export interface CreateAccountRequest {
  name: string
  accountType: AccountType
  config: JsonObject
  organizationId?: string | null
  isActive: boolean
  credentials?: string
}

export interface UpdateAccountRequest {
  name: string
  config: JsonObject
  organizationId?: string | null
  isActive: boolean
  version: number
}

// ── Automation Channels ─────────────────────────────────────────────────
// Synced with Go: internal/domain/automations/channel.go

export interface AutomationChannel {
  id: string
  name: string
  accountId: string
  destination: JsonObject
  isActive: boolean
  deletionMark: boolean
  version: number
  createdAt: string
  updatedAt: string
  // Denormalized from Account
  accountName?: string
  accountType?: AccountType
  // Stats
  ruleCount: number
}

export interface CreateChannelRequest {
  name: string
  accountId: string
  destination: JsonObject
  isActive: boolean
}

export interface UpdateChannelRequest {
  name: string
  accountId: string
  destination: JsonObject
  isActive: boolean
  version: number
}

// ── Automation Subscribers ──────────────────────────────────────────────
// Synced with Go: internal/domain/automations/subscriber.go

export type SubscriberType = AutomationRule["subscribers"][number]["subscriberType"]

export interface SubscriberInput {
  subscriberType: SubscriberType
  channelId?: string | null
  userId?: string | null
  roleName?: string | null
  docFieldPath?: string | null
  deliveryMethod: string
  idx: number
}

// ── Automation Rules ────────────────────────────────────────────────────
// Synced with Go: internal/domain/automations/rule.go

export type AutomationRule = z.infer<typeof automationRuleSchema>
export type TriggerType = AutomationRule["triggerType"]
export type ReactionType = AutomationRule["reactionType"]
/** The days a schedule is limited to; synced with internal/domain/automations/schedule.go. */
export type SchedulePeriod = NonNullable<AutomationRule["schedulePeriod"]>
export type MessageFormat = AutomationRule["messageFormat"]

export interface CreateRuleRequest {
  name: string
  description?: string | null
  triggerType: TriggerType
  eventType: string
  targetEntities: string[]
  conditionCel?: string | null
  reactionType: ReactionType
  notifSeverity?: string
  messageFormat: MessageFormat
  actionTemplate: string
  priority: number
  maxRetries: number
  cooldownSeconds: number
  organizationId?: string | null
  isActive: boolean
  subscribers: SubscriberInput[]
  reportConfig?: ReportActionInput | null
  schedulePeriod?: SchedulePeriod | null
}

export interface UpdateRuleRequest extends CreateRuleRequest {
  version: number
}

// ── Report Action Config ────────────────────────────────────────────────
// Synced with Go: internal/domain/automations/report_config.go

type ReportActionConfig = NonNullable<AutomationRule["reportConfig"]>
export type PeriodType = ReportActionConfig["periodType"]

// The server binds executorUserId to the authenticated user on every save.
type ReportActionInput = Omit<ReportActionConfig, "executorUserId">

// ── Test Rule ───────────────────────────────────────────────────────────

export interface TestRuleRequest {
  conditionCel?: string | null
  actionTemplate: string
  payload: JsonObject
}

export interface TestRuleResponse {
  conditionMatched: boolean
  conditionError?: string
  renderedPayload?: string
  renderError?: string
}

// ── Automation History ──────────────────────────────────────────────────
// Synced with Go: internal/domain/automations/history.go

export type HistoryStatus = "success" | "error" | "condition_false" | "skipped" | "pending"

export interface AutomationHistoryEntry {
  id: string
  ruleId: string
  ruleName: string
  eventType: string
  aggregateId: string | null
  aggregateName: string | null
  status: HistoryStatus
  channelId: string | null
  channelName: string | null
  accountName: string | null
  renderedPayload: string | null
  errorText: string | null
  durationMs: number | null
  createdAt: string
}

export interface HistoryStatsResponse {
  total: number
  byStatus: Partial<Record<HistoryStatus, number>>
}
